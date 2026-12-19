package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Qreepex/show-mapper/internal/safe"
)

const (
	// clientSendBuffer is the per-client outbound queue. A client that falls
	// this far behind is disconnected (the UI shows a reconnect state) instead
	// of slowing down dispatch for the whole show.
	clientSendBuffer = 128
	// writeTimeout bounds one frame write, so a wedged socket cannot pin a
	// goroutine forever.
	writeTimeout = 5 * time.Second
	// pingInterval / pingTimeout detect half-open connections (laptop lid
	// closed, wifi drop) that never deliver a FIN. Without this, dead clients
	// accumulate in the hub for the whole show.
	pingInterval = 30 * time.Second
	pingTimeout  = 10 * time.Second
)

// Hub fans out Envelopes to all connected web clients.
// It implements core.Sink so the conductor can broadcast without importing
// the HTTP layer.
type Hub struct {
	mu            sync.Mutex
	clients       map[*wsClient]struct{}
	snapshotFn    func() Envelope
	clientHandler ClientHandler
}

// NewHub creates a Hub. Call SetSnapshot before serving clients.
func NewHub() *Hub {
	return &Hub{clients: map[*wsClient]struct{}{}}
}

// SetSnapshot registers the producer for the initial "state.snapshot"
// message every new client receives right after connecting.
func (h *Hub) SetSnapshot(fn func() Envelope) {
	h.mu.Lock()
	h.snapshotFn = fn
	h.mu.Unlock()
}

// SetClientHandler registers the handler for inbound "client.*" messages.
func (h *Hub) SetClientHandler(fn ClientHandler) {
	h.mu.Lock()
	h.clientHandler = fn
	h.mu.Unlock()
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
	// removed is guarded by Hub.mu. Removal must be idempotent: a client can
	// be dropped by Broadcast (slow consumer) AND by its own reader loop
	// (socket closed) in any order - the loser must find the entry already
	// gone. Closing send twice used to panic the HTTP goroutine.
	removed bool
}

// ClientHandler receives application-level messages from web clients
// ("client.*" types, see docs/protocols.md). Set via SetClientHandler.
type ClientHandler func(env Envelope)

// Broadcast implements core.Sink. Slow clients that can't keep up
// (full buffer) are dropped - the UI shows a reconnect state anyway.
func (h *Hub) Broadcast(msgType string, data any) {
	// Marshal outside the lock: the payload is shared by all clients, and a
	// slow Marshal must not stall connects/disconnects.
	payload, err := marshalEnvelope(msgType, data)
	if err != nil {
		slog.Error("hub: marshal failed", "type", msgType, "err", err)
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if !h.enqueueLocked(c, payload) {
			slog.Warn("hub: dropping slow client")
			h.removeLocked(c)
		}
	}
}

// enqueueLocked queues one frame without ever blocking and without ever
// sending on a closed channel (a client may have been dropped already).
// Returns false when the client is gone or its queue is full.
func (h *Hub) enqueueLocked(c *wsClient, payload []byte) bool {
	if c.removed {
		return false
	}
	select {
	case c.send <- payload:
		return true
	default:
		return false
	}
}

// ClientCount returns connected client count (used by /api/health).
func (h *Hub) ClientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// removeLocked unregisters and closes a client. Safe to call repeatedly and
// from any goroutine that holds h.mu - including from Broadcast while it
// ranges over h.clients (deleting during range is well defined in Go).
func (h *Hub) removeLocked(c *wsClient) {
	if c == nil || c.removed {
		return
	}
	if _, registered := h.clients[c]; !registered {
		// Never registered (or removed by someone else): nothing to close.
		// close(c.send) on an unregistered client would be the exact
		// double-close this function exists to prevent.
		c.removed = true
		return
	}
	c.removed = true
	delete(h.clients, c)
	close(c.send) // wakes the writer loop; exactly once, guaranteed by c.removed
	// CloseNow, not Close: Close performs a close handshake and can wait up to
	// 5 s, which would block every Broadcast while we hold h.mu.
	if c.conn != nil {
		if err := c.conn.CloseNow(); err != nil {
			slog.Debug("hub: close client", "err", err)
		}
	}
}

// add registers a client.
func (h *Hub) add(c *wsClient) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

// ServeWS upgrades an HTTP connection and serves it until it dies.
// Origin policy: default (Origin header, if present, must match Host).
// The frontend is served same-origin; vite dev proxies /ws, so no CORS setup
// is required. Non-browser clients (wscat) send no Origin and are accepted.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		slog.Warn("ws accept failed", "err", err)
		return
	}
	conn.SetReadLimit(1 << 16) // clients send nothing large

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	c := &wsClient{conn: conn, send: make(chan []byte, clientSendBuffer)}
	h.add(c)
	// Registered before anything else can fail: every exit path unregisters
	// exactly once, even if this handler panics.
	defer h.remove(c)

	var wg sync.WaitGroup
	// writer goroutine: the only goroutine that writes data frames.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer safe.Recover(slog.Default(), "ws writer")
		for msg := range c.send {
			wctx, wcancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(wctx, websocket.MessageText, msg)
			wcancel()
			if err != nil {
				// Unblock the reader (which owns cleanup) instead of leaving it
				// waiting on a socket that cannot be written to.
				slog.Debug("ws write failed", "err", err)
				cancel()
				return
			}
		}
	}()

	// keepalive: detect half-open connections so dead clients don't linger.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer safe.Recover(slog.Default(), "ws keepalive")
		t := time.NewTicker(pingInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pctx, pcancel := context.WithTimeout(ctx, pingTimeout)
				err := conn.Ping(pctx)
				pcancel()
				if err != nil {
					slog.Debug("ws ping failed, dropping client", "err", err)
					cancel()
					return
				}
			}
		}
	}()

	h.sendSnapshot(c)

	// reader loop: app-level messages are dot-namespaced "client.*" and routed
	// to the registered handler; reading also keeps pongs flowing and detects
	// closure.
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			break
		}
		h.dispatchClient(data)
	}

	cancel()    // stops writer + keepalive
	h.remove(c) // idempotent: closes send so the writer loop ends
	wg.Wait()   // no goroutine may outlive this handler
}

// sendSnapshot delivers the initial "state.snapshot" message.
func (h *Hub) sendSnapshot(c *wsClient) {
	h.mu.Lock()
	fn := h.snapshotFn
	h.mu.Unlock()
	if fn == nil {
		return
	}
	snap, ok := safe.ValueOK(slog.Default(), "ws snapshot", fn)
	if !ok {
		return // the producer panicked; the client waits for the next broadcast
	}
	payload, err := marshalEnvelope(snap.Type, snap.Data)
	if err != nil {
		slog.Error("hub: snapshot marshal failed", "err", err)
		return
	}
	h.mu.Lock()
	h.enqueueLocked(c, payload)
	h.mu.Unlock()
}

func (h *Hub) remove(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(c)
}

// dispatchClient parses and routes one inbound message.
func (h *Hub) dispatchClient(data []byte) {
	h.mu.Lock()
	handler := h.clientHandler
	h.mu.Unlock()
	if handler == nil {
		return
	}
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return // garbage from a non-app client: ignore
	}
	if !strings.HasPrefix(env.Type, "client.") {
		return // inbound outside the client.* namespace is reserved
	}
	defer func() {
		if r := recover(); r != nil {
			safe.Report(slog.Default(), "client handler "+env.Type, r)
		}
	}()
	handler(env)
}

// marshalEnvelope builds one wire frame. A value from user config could make
// json.Marshal panic (unsupported type); that must not kill a show.
func marshalEnvelope(msgType string, data any) (payload []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			safe.Report(slog.Default(), "ws marshal "+msgType, r)
			payload, err = nil, errMarshalPanic
		}
	}()
	return json.Marshal(Envelope{Type: msgType, TS: time.Now(), Data: data})
}

var errMarshalPanic = errors.New("marshal panicked")
