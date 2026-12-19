package core

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Qreepex/show-mapper/internal/config"
)

// Regression: a UI save (PUT /api/config -> Reload) racing the fs-watcher
// reload could run WaitGroup.Add concurrently with WaitGroup.Wait. Go panics
// on that ("sync: WaitGroup misuse: Add called concurrently with Wait"), and
// an unrecovered panic in an HTTP or timer goroutine kills the process - i.e.
// a live show. Concurrent Reloads must be serialized instead.
func TestConcurrentReloadsDoNotPanic(t *testing.T) {
	resetFakes()
	base := config.Config{
		Version: 1,
		HTTP:    config.HTTPConfig{Listen: "127.0.0.1:0"},
		Sources: []config.SourceConfig{{ID: "wing", Type: "fake"}},
		Targets: []config.TargetConfig{{ID: "out", Type: "fake"}},
	}
	c := NewConductor(base, NopSink{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)

	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cfg := base
			cfg.Targets = []config.TargetConfig{{ID: "out", Type: "fake"}}
			if err := c.Reload(cfg); err != nil {
				t.Errorf("reload %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	// Still alive and able to dispatch afterwards.
	src, err := waitFor(func() (*fakeSource, bool) { s := fakeSrc("wing"); return s, s != nil })
	if err != nil {
		t.Fatal("source gone after concurrent reloads:", err)
	}
	src.events <- Event{SourceID: "wing", Control: "pad-0-0", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(30 * time.Millisecond)
}

// A connector that panics in Send must not stop dispatch for other bindings.
func TestPanickingTargetSendIsContained(t *testing.T) {
	resetFakes()
	cfg := config.Config{
		Version: 1,
		HTTP:    config.HTTPConfig{Listen: "127.0.0.1:0"},
		Sources: []config.SourceConfig{{ID: "wing", Type: "fake"}},
		Targets: []config.TargetConfig{{ID: "boom", Type: "panicky"}},
		Bindings: []config.Binding{{
			Source: "wing", Control: "pad-0-0", Trigger: config.TriggerPressed, Target: "boom",
			Action: config.ActionConfig{Type: config.ActionCommand, Address: "/cmd", Command: "Go+"},
		}},
	}
	c := NewConductor(cfg, NopSink{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)

	src, err := waitFor(func() (*fakeSource, bool) { s := fakeSrc("wing"); return s, s != nil })
	if err != nil {
		t.Fatal("source not started:", err)
	}
	// 50 panicking dispatches: the pump must survive all of them.
	for i := 0; i < 50; i++ {
		src.events <- Event{SourceID: "wing", Control: "pad-0-0", Kind: EventPressed, Value: 1, When: time.Now()}
	}
	time.Sleep(100 * time.Millisecond)
	if got := atomic.LoadInt32(&panickySends); got != 50 {
		t.Fatalf("expected 50 dispatched (panicking) sends, got %d", got)
	}
}

// A connector panicking in Close must not leave the conductor half-shut, and
// mutexes must still be usable afterwards.
func TestPanickingConnectorCloseIsContained(t *testing.T) {
	cfg := config.Config{
		Version: 1,
		HTTP:    config.HTTPConfig{Listen: "127.0.0.1:0"},
		Sources: []config.SourceConfig{{ID: "boom", Type: "closer"}},
	}
	c := NewConductor(cfg, NopSink{})
	ctx, cancel := context.WithCancel(context.Background())
	go c.Run(ctx)
	time.Sleep(50 * time.Millisecond)
	cancel()

	done := make(chan struct{})
	go func() { c.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop blocked after a panicking connector Close (possible deadlock)")
	}
	// Reload must still work (no lock left held).
	if err := c.Reload(cfg); err != nil {
		t.Fatalf("reload after panicking close: %v", err)
	}
}

// A panicking hold timer must not kill the process (timers run unattended).
func TestPanickingHoldTimerIsContained(t *testing.T) {
	resetFakes()
	cfg := config.Config{
		Version: 1,
		HTTP:    config.HTTPConfig{Listen: "127.0.0.1:0"},
		Sources: []config.SourceConfig{{ID: "wing", Type: "fake"}},
		Targets: []config.TargetConfig{{ID: "boom", Type: "panicky"}},
		Bindings: []config.Binding{{
			Source: "wing", Control: "pad-0-0", Trigger: config.TriggerHold, HoldMs: 10, Target: "boom",
			Action: config.ActionConfig{Type: config.ActionCommand, Address: "/cmd", Command: "Go+"},
		}},
	}
	c := NewConductor(cfg, NopSink{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)

	src, err := waitFor(func() (*fakeSource, bool) { s := fakeSrc("wing"); return s, s != nil })
	if err != nil {
		t.Fatal("source not started:", err)
	}
	src.events <- Event{SourceID: "wing", Control: "pad-0-0", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(200 * time.Millisecond)
	if atomic.LoadInt32(&panickySends) == 0 {
		t.Fatal("hold timer never fired")
	}
}

// --- test doubles: connector implementations that panic on purpose ---------

type panickyTarget struct{ cfg config.TargetConfig }

var panickySends int32

func (p *panickyTarget) Connect(context.Context) error { return nil }
func (p *panickyTarget) Close() error                  { return nil }
func (p *panickyTarget) Status() Status                { return Status{State: StateConnected} }
func (p *panickyTarget) ID() string                    { return p.cfg.ID }
func (p *panickyTarget) Type() string                  { return "panicky" }
func (p *panickyTarget) Send(Action) error {
	atomic.AddInt32(&panickySends, 1)
	panic("target send boom")
}

type closingSource struct{ cfg config.SourceConfig }

func (s *closingSource) Connect(context.Context) error { return nil }
func (s *closingSource) Close() error                  { panic("close boom") }
func (s *closingSource) Events() <-chan Event          { return nil }
func (s *closingSource) Status() Status                { return Status{State: StateConnected} }
func (s *closingSource) ID() string                    { return s.cfg.ID }
func (s *closingSource) Type() string                  { return "closer" }
func (s *closingSource) Controls() []Control           { return nil }

func init() {
	RegisterTarget("panicky", TypeInfo{Name: "panicking target"}, func(cfg config.TargetConfig) (Target, error) {
		return &panickyTarget{cfg: cfg}, nil
	})
	RegisterSource("closer", TypeInfo{Name: "panicking closer"}, func(cfg config.SourceConfig, _ SourceBuildContext) (Source, error) {
		return &closingSource{cfg: cfg}, nil
	})
}

// Instances must still start normally after Run(), and a Reload before Run()
// must not orphan goroutines (it would make shutdown wait forever).
func TestReloadBeforeRunDoesNotOrphanInstances(t *testing.T) {
	resetFakes()
	cfg := config.Config{
		Version: 1,
		HTTP:    config.HTTPConfig{Listen: "127.0.0.1:0"},
		Sources: []config.SourceConfig{{ID: "wing", Type: "fake"}},
		Targets: []config.TargetConfig{{ID: "out", Type: "fake"}},
	}
	c := NewConductor(cfg, NopSink{})
	// Config edited before serve (e.g. UI save during startup).
	if err := c.Reload(cfg); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()

	// Run() must start the instance after the early Reload.
	if _, err := waitFor(func() (*fakeSource, bool) { s := fakeSrc("wing"); return s, s != nil }); err != nil {
		t.Fatal("source never started after pre-Run reload:", err)
	}

	// Shutdown must complete (no orphaned goroutine blocking wg.Wait).
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop: orphaned instance goroutines")
	}
}
