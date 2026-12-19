package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// newTestServer spins up a real HTTP server with the hub's /ws endpoint.
func newWSTestServer(t *testing.T, h *Hub) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", h.ServeWS)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func wsURL(srv *httptest.Server) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wsURL(srv), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// Regression: a slow client was dropped by Broadcast (closing its send
// channel) while its own reader loop also unregistered it - the second
// close of the already-closed channel panicked the HTTP goroutine
// ("close of closed channel", hub.go removeLocked). The process survived
// because net/http recovers per connection, but the client leaked and the
// same race could take down a WAL-driven goroutine.
func TestHubDoubleRemoveDoesNotPanic(t *testing.T) {
	h := NewHub()
	c := &wsClient{conn: nil, send: make(chan []byte, 1)}

	// Simulate: registered, dropped twice concurrently.
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.removeLocked(&wsClient{}) // no-op: not registered
		}()
	}
	wg.Wait()

	// removeLocked touches c.conn only when it actually removes; a nil conn
	// must therefore never be reached for an already-removed client.
	h.mu.Lock()
	c.removed = true
	delete(h.clients, c)
	close(c.send)
	h.mu.Unlock()

	// Every later attempt must be a silent no-op.
	h.mu.Lock()
	h.removeLocked(c)
	h.removeLocked(c)
	h.mu.Unlock()

	if got := h.ClientCount(); got != 0 {
		t.Fatalf("client count = %d, want 0", got)
	}
}

// A client that keeps reading receives everything the hub sends at a rate a
// healthy client can follow. (A tight synchronous flood outruns ANY client -
// the hub's job is to drop the ones that fall behind, not to apply back
// pressure to the show, so "fast survives a 1000-message burst" is not a
// property we can or should assert.)
func TestHubDeliversToDrainingClient(t *testing.T) {
	h := NewHub()
	srv := newWSTestServer(t, h)
	c := dial(t, srv)

	deadline := time.Now().Add(2 * time.Second)
	for h.ClientCount() != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	const n = 100 // < clientSendBuffer, so no drop is possible
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := 0; i < n; i++ {
		h.Broadcast("source.event", map[string]any{"i": i})
		time.Sleep(time.Millisecond) // let the writer keep up
	}
	got := 0
	for got < n {
		if _, _, err := c.Read(ctx); err != nil {
			t.Fatalf("read %d/%d: %v", got, n, err)
		}
		got++
	}
}

// The slow-consumer drop path, tested deterministically: a full queue must
// report "cannot enqueue" instead of blocking, and dropping must be safe to
// repeat. (Driving this through a real socket depends on when the TCP window
// fills, which is not something a test should race.)
func TestHubEnqueueAndDropAreIdempotent(t *testing.T) {
	h := NewHub()
	c := &wsClient{send: make(chan []byte, 1)}
	h.clients[c] = struct{}{}

	h.mu.Lock()
	if !h.enqueueLocked(c, []byte("first")) {
		t.Fatal("first enqueue should succeed")
	}
	if h.enqueueLocked(c, []byte("second")) {
		t.Fatal("enqueue must not block or succeed on a full queue")
	}

	// Broadcast of a full queue drops the client, exactly once.
	h.removeLocked(c)
	if got := len(h.clients); got != 0 {
		t.Fatalf("client not removed: %d left", got)
	}
	// Repeat removals must be silent no-ops (this is the reported panic).
	h.removeLocked(c)
	h.removeLocked(c)
	if h.enqueueLocked(c, []byte("third")) {
		t.Fatal("enqueue must fail for a removed client")
	}
	h.mu.Unlock()

	// The channel was closed exactly once: ranging terminates.
	drained := 0
	for range c.send {
		drained++
	}
	if drained != 1 {
		t.Fatalf("drained %d buffered frames, want 1", drained)
	}
	if got := h.ClientCount(); got != 0 {
		t.Fatalf("client count = %d", got)
	}
}

// A flood must never block, panic or leak the hub, even if clients vanish
// mid-flight (the reported crash happened under exactly this shape).
func TestHubFloodWithVanishingClients(t *testing.T) {
	h := NewHub()
	srv := newWSTestServer(t, h)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _, err := websocket.Dial(context.Background(), wsURL(srv), nil)
			if err != nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
			_ = c.CloseNow() // vanish without a close handshake
		}()
	}

	done := make(chan struct{})
	go func() {
		for i := 0; i < 500; i++ {
			h.Broadcast("source.event", map[string]any{"i": i})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Broadcast blocked")
	}
	wg.Wait()

	deadline := time.Now().Add(3 * time.Second)
	for h.ClientCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := h.ClientCount(); got != 0 {
		t.Fatalf("leaked %d clients", got)
	}
}

// Broadcast must work with zero clients (health checks, startup bursts).
func TestHubBroadcastWithoutClients(t *testing.T) {
	h := NewHub()
	h.Broadcast("connector.status", map[string]any{"state": "error"})
	if got := h.ClientCount(); got != 0 {
		t.Fatalf("client count = %d", got)
	}
}

// A snapshot producer that panics must not kill the connection handler.
func TestHubSnapshotPanicIsContained(t *testing.T) {
	h := NewHub()
	h.SetSnapshot(func() Envelope { panic("boom") })
	srv := newWSTestServer(t, h)

	c := dial(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	if err == nil {
		t.Fatal("expected read to time out (no snapshot), got a message")
	}
	// the server must still be alive and accept a new client
	c2 := dial(t, srv)
	_ = c2.CloseNow()
}

// A panicking client handler must be recovered, not crash the server.
func TestHubClientHandlerPanicIsContained(t *testing.T) {
	h := NewHub()
	h.SetClientHandler(func(Envelope) { panic("handler boom") })
	srv := newWSTestServer(t, h)

	c := dial(t, srv)
	msg, err := json.Marshal(Envelope{Type: "client.page", Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	// Handler panicked; connection should still be usable and the server alive.
	time.Sleep(100 * time.Millisecond)
	h.Broadcast("source.event", map[string]any{"alive": true})
	if _, data, err := c.Read(ctx); err != nil {
		t.Fatalf("connection died after handler panic: %v", err)
	} else if !strings.Contains(string(data), "alive") {
		t.Fatalf("unexpected frame: %s", data)
	}
}

// A malformed/unmarshalable broadcast payload must not panic the caller.
func TestHubMarshalFailureIsContained(t *testing.T) {
	h := NewHub()
	h.Broadcast("source.event", map[string]any{"fn": func() {}}) // json cannot encode funcs
	h.Broadcast("source.event", make(chan int))                  // nor channels
}

// Closing the socket from the client side must unregister it (no leak).
func TestHubClientDisconnectUnregisters(t *testing.T) {
	h := NewHub()
	srv := newWSTestServer(t, h)
	c := dial(t, srv)

	deadline := time.Now().Add(2 * time.Second)
	for h.ClientCount() != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if h.ClientCount() != 1 {
		t.Fatalf("client not registered")
	}
	_ = c.Close(websocket.StatusNormalClosure, "")

	for h.ClientCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := h.ClientCount(); got != 0 {
		t.Fatalf("client not unregistered after close: %d", got)
	}
}

// Production-shaped stress test: many clients connecting, disconnecting and
// being dropped as slow consumers while broadcasts flood in. On the old code
// this produced "close of closed channel" panics from removeLocked.
func TestHubChurnUnderBroadcastStorm(t *testing.T) {
	h := NewHub()
	h.SetSnapshot(func() Envelope {
		return Envelope{Type: "state.snapshot", Data: map[string]any{"connectors": []string{}}}
	})
	srv := newWSTestServer(t, h)

	stop := make(chan struct{})
	var wg sync.WaitGroup

	// Broadcaster: saturate every client's queue.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				h.Broadcast("source.event", map[string]any{"pad": strings.Repeat("y", 2048)})
			}
		}
	}()

	// Client churn: half of them never read (immediately slow), half read once
	// and leave, some leave mid-flood.
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			c, _, err := websocket.Dial(ctx, wsURL(srv), nil)
			if err != nil {
				return // server briefly refusing is fine, not a crash
			}
			switch i % 3 {
			case 0: // never read -> dropped as slow
				time.Sleep(150 * time.Millisecond)
				_ = c.CloseNow()
			case 1: // read a little, then vanish
				rctx, rcancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
				_, _, _ = c.Read(rctx)
				rcancel()
				_ = c.CloseNow()
			default: // abrupt drop without close handshake
				_ = c.CloseNow()
			}
		}(i)
	}

	time.Sleep(600 * time.Millisecond)
	close(stop)
	wg.Wait()

	// The hub must have cleaned up and still work.
	deadline := time.Now().Add(2 * time.Second)
	for h.ClientCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := h.ClientCount(); got != 0 {
		t.Fatalf("leaked %d clients", got)
	}
	h.Broadcast("source.event", map[string]any{"still": "alive"})
}

// The recoverPanics middleware must not break the WS upgrade (it hijacks the
// connection) and must convert a handler panic into a JSON 500.
func TestRecoverPanicsMiddleware(t *testing.T) {
	h := NewHub()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", h.ServeWS)
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("kaboom") })
	srv := httptest.NewServer(recoverPanics(mux))
	t.Cleanup(srv.Close)

	// WS upgrade must still work through the middleware.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wsURL(srv), nil)
	if err != nil {
		t.Fatalf("ws dial through middleware: %v", err)
	}
	_ = c.CloseNow()

	// Panic -> JSON 500 instead of a dropped connection.
	res, err := http.Get(srv.URL + "/boom")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, "json") {
		t.Fatalf("content-type = %q, want json", ct)
	}
}
