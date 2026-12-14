package core

import (
	"context"
	"testing"
	"time"

	"github.com/Qreepex/show-mapper/internal/config"
)

// newTestConductor starts a conductor with the given config and returns it
// plus a cancel func. Sources of type "fake" are created by the init() in
// binding_test.go.
func newTestConductor(t *testing.T, cfg config.Config) (*Conductor, context.CancelFunc) {
	t.Helper()
	resetFakes()
	c := NewConductor(cfg, NopSink{})
	ctx, cancel := context.WithCancel(context.Background())
	go c.Run(ctx)
	t.Cleanup(cancel)
	return c, cancel
}

func mustSource(t *testing.T, id string) *fakeSource {
	t.Helper()
	src, err := waitFor(func() (*fakeSource, bool) { s := fakeSrc(id); return s, s != nil })
	if err != nil {
		t.Fatal("source not started:", err)
	}
	return src
}

func drain(t *testing.T, target string) []Action {
	t.Helper()
	var got []Action
	tgt := fakeTgt(target)
	if tgt == nil {
		return got
	}
	for {
		select {
		case a := <-tgt.sent:
			got = append(got, a)
			continue
		default:
		}
		return got
	}
}

func baseCfg(bindings []config.Binding, pages ...string) config.Config {
	return config.Config{
		Version:  1,
		HTTP:     config.HTTPConfig{Listen: "127.0.0.1:0"},
		Sources:  []config.SourceConfig{{ID: "pad", Type: "fake", Pages: pages}},
		Targets:  []config.TargetConfig{{ID: "out", Type: "fake"}},
		Bindings: bindings,
	}
}

func cmdBinding(control, cmd string) config.Binding {
	return config.Binding{
		Source: "pad", Control: control, Trigger: config.TriggerPressed,
		Target: "out",
		Action: config.ActionConfig{Type: config.ActionCommand, Address: "/cmd", Command: cmd},
	}
}

// A binding limited to a page only fires while that page is active.
func TestConductorPageScoping(t *testing.T) {
	pageA := cmdBinding("btn-a", "page-a-command")
	pageA.Page = "a"
	pageB := cmdBinding("btn-a", "page-b-command")
	pageB.Page = "b"

	c, _ := newTestConductor(t, baseCfg([]config.Binding{pageA, pageB}, "a", "b"))
	src := mustSource(t, "pad")

	if got := c.ActivePage("pad"); got != "a" {
		t.Fatalf("initial page = %q, want %q (first declared page)", got, "a")
	}

	src.events <- Event{SourceID: "pad", Control: "btn-a", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(50 * time.Millisecond)
	got := drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != "page-a-command" {
		t.Fatalf("page a: got %+v, want exactly the page-a command", got)
	}
}

// A page-switch action changes the active page and makes other bindings live.
func TestConductorPageSwitchAction(t *testing.T) {
	switchToB := config.Binding{
		Source: "pad", Control: "btn-l1", Trigger: config.TriggerPressed,
		Action: config.ActionConfig{Type: config.ActionPage, Page: "b"},
	}
	pageB := cmdBinding("btn-a", "page-b-command")
	pageB.Page = "b"

	c, _ := newTestConductor(t, baseCfg([]config.Binding{switchToB, pageB}, "a", "b"))
	src := mustSource(t, "pad")

	// On page "a" the page-b binding is inert.
	src.events <- Event{SourceID: "pad", Control: "btn-a", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(40 * time.Millisecond)
	if got := drain(t, "out"); len(got) != 0 {
		t.Fatalf("page-b binding must not fire on page a, got %+v", got)
	}

	src.events <- Event{SourceID: "pad", Control: "btn-l1", Kind: EventPressed, Value: 1, When: time.Now()}
	src.events <- Event{SourceID: "pad", Control: "btn-l1", Kind: EventReleased, Value: 0, When: time.Now()}
	time.Sleep(40 * time.Millisecond)
	if got := c.ActivePage("pad"); got != "b" {
		t.Fatalf("page after switch = %q, want b", got)
	}

	src.events <- Event{SourceID: "pad", Control: "btn-a", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(50 * time.Millisecond)
	got := drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != "page-b-command" {
		t.Fatalf("after switch: got %+v, want the page-b command", got)
	}
}

// pageDelta steps relative to the active page and wraps around.
func TestConductorPageDeltaWraps(t *testing.T) {
	next := config.Binding{
		Source: "pad", Control: "btn-r1", Trigger: config.TriggerPressed,
		Action: config.ActionConfig{Type: config.ActionPage, PageDelta: 1},
	}
	prev := config.Binding{
		Source: "pad", Control: "btn-l1", Trigger: config.TriggerPressed,
		Action: config.ActionConfig{Type: config.ActionPage, PageDelta: -1},
	}
	c, _ := newTestConductor(t, baseCfg([]config.Binding{next, prev}, "a", "b", "c"))
	src := mustSource(t, "pad")

	press := func(control string) {
		src.events <- Event{SourceID: "pad", Control: control, Kind: EventPressed, Value: 1, When: time.Now()}
		time.Sleep(30 * time.Millisecond)
	}

	press("btn-r1") // a -> b
	if got := c.ActivePage("pad"); got != "b" {
		t.Fatalf("after next: %q, want b", got)
	}
	press("btn-r1") // b -> c
	press("btn-r1") // c -> wraps to a
	if got := c.ActivePage("pad"); got != "a" {
		t.Fatalf("after wrap: %q, want a", got)
	}
	press("btn-l1") // a -> wraps back to c
	if got := c.ActivePage("pad"); got != "c" {
		t.Fatalf("after previous wrap: %q, want c", got)
	}
}

// A page-specific binding shadows a global one for the same control/trigger.
func TestConductorPageOverridesGlobal(t *testing.T) {
	global := cmdBinding("btn-a", "global")
	onB := cmdBinding("btn-a", "only-on-b")
	onB.Page = "b"

	_, _ = newTestConductor(t, baseCfg([]config.Binding{global, onB}, "a", "b"))
	src := mustSource(t, "pad")

	src.events <- Event{SourceID: "pad", Control: "btn-a", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(50 * time.Millisecond)
	got := drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != "global" {
		t.Fatalf("on page a the global binding must fire alone, got %+v", got)
	}
}

// ---------------------------------------------------------------------------
// axis-as-button (threshold trigger)
// ---------------------------------------------------------------------------

// The threshold trigger produces one press edge when crossing the level and one
// release edge when falling back below level-hysteresis, with no chatter.
func TestConductorThresholdEdges(t *testing.T) {
	pressV, relV := 1.0, 0.0
	b := config.Binding{
		Source: "pad", Control: "axis-rt", Trigger: config.TriggerThreshold,
		Target: "out",
		Action: config.ActionConfig{Type: config.ActionValue, Address: "/trig",
			PressValue: &pressV, ReleaseValue: &relV},
		Threshold: &config.ThresholdConfig{Level: 0.5, Hysteresis: 0.1},
	}
	_, _ = newTestConductor(t, baseCfg([]config.Binding{b}))
	src := mustSource(t, "pad")

	move := func(v float64) {
		src.events <- Event{SourceID: "pad", Control: "axis-rt", Kind: EventValue, Value: v, When: time.Now()}
		time.Sleep(20 * time.Millisecond)
	}

	move(0.2) // below level: nothing
	if got := drain(t, "out"); len(got) != 0 {
		t.Fatalf("value below level must not fire, got %+v", got)
	}

	move(0.6) // crossing up -> press
	got := drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != int32(1) {
		t.Fatalf("crossing up: got %+v, want press value", got)
	}

	move(0.45) // inside the hysteresis band: still pressed, no release
	if got := drain(t, "out"); len(got) != 0 {
		t.Fatalf("hysteresis band must not produce an edge, got %+v", got)
	}

	move(0.9) // stays down, no extra press
	if got := drain(t, "out"); len(got) != 0 {
		t.Fatalf("re-crossing up while pressed must not re-fire, got %+v", got)
	}

	move(0.3) // below level-hysteresis -> release
	got = drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != int32(0) {
		t.Fatalf("crossing down: got %+v, want release value", got)
	}
}

// ---------------------------------------------------------------------------
// combinations (requires)
// ---------------------------------------------------------------------------

// "A does X, but while L1 is held A does Y": the combination wins, the plain
// binding does not also fire.
func TestConductorRequiresCombination(t *testing.T) {
	plain := cmdBinding("btn-a", "a-alone")
	combo := cmdBinding("btn-a", "a-with-l1")
	combo.Requires = []string{"btn-l1"}

	_, _ = newTestConductor(t, baseCfg([]config.Binding{plain, combo}))
	src := mustSource(t, "pad")

	press := func(control string) {
		src.events <- Event{SourceID: "pad", Control: control, Kind: EventPressed, Value: 1, When: time.Now()}
		time.Sleep(30 * time.Millisecond)
	}
	release := func(control string) {
		src.events <- Event{SourceID: "pad", Control: control, Kind: EventReleased, Value: 0, When: time.Now()}
		time.Sleep(30 * time.Millisecond)
	}

	// A alone: the plain binding fires.
	press("btn-a")
	release("btn-a")
	got := drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != "a-alone" {
		t.Fatalf("A alone: got %+v, want a-alone", got)
	}

	// L1 held, then A: only the combination fires.
	press("btn-l1")
	press("btn-a")
	release("btn-a")
	release("btn-l1")
	got = drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != "a-with-l1" {
		t.Fatalf("A while L1: got %+v, want exactly a-with-l1", got)
	}
}

// A threshold-held analog control satisfies `requires` of other bindings,
// which is what lets a trigger double as a modifier.
func TestConductorRequiresSatisfiedByThreshold(t *testing.T) {
	ge := func(f float64) *float64 { return &f }
	axis := config.Binding{
		Source: "pad", Control: "axis-rt", Trigger: config.TriggerThreshold,
		Target: "out",
		Action: config.ActionConfig{Type: config.ActionValue, Address: "/trig",
			PressValue: ge(1), ReleaseValue: ge(0)},
		Threshold: &config.ThresholdConfig{Level: 0.5},
	}
	combo := cmdBinding("btn-a", "a-with-rt")
	combo.Requires = []string{"axis-rt"}

	_, _ = newTestConductor(t, baseCfg([]config.Binding{axis, combo}))
	src := mustSource(t, "pad")

	src.events <- Event{SourceID: "pad", Control: "axis-rt", Kind: EventValue, Value: 0.8, When: time.Now()}
	time.Sleep(30 * time.Millisecond)
	drain(t, "out") // the axis trigger itself

	src.events <- Event{SourceID: "pad", Control: "btn-a", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(40 * time.Millisecond)
	got := drain(t, "out")
	if len(got) != 1 || got[0].Args[0] != "a-with-rt" {
		t.Fatalf("trigger used as modifier: got %+v, want a-with-rt", got)
	}
}

// Requires that are not held simply make the binding inert.
func TestConductorRequiresUnsatisfied(t *testing.T) {
	combo := cmdBinding("btn-a", "a-with-l1")
	combo.Requires = []string{"btn-l1"}

	_, _ = newTestConductor(t, baseCfg([]config.Binding{combo}))
	src := mustSource(t, "pad")

	src.events <- Event{SourceID: "pad", Control: "btn-a", Kind: EventPressed, Value: 1, When: time.Now()}
	time.Sleep(40 * time.Millisecond)
	if got := drain(t, "out"); len(got) != 0 {
		t.Fatalf("binding must not fire without its required control, got %+v", got)
	}
}

// The page-switch action must not require (or send to) a target.
func TestPageSwitchWithoutTarget(t *testing.T) {
	cfg := baseCfg([]config.Binding{{
		Source: "pad", Control: "btn-l1", Trigger: config.TriggerPressed,
		Action: config.ActionConfig{Type: config.ActionPage, Page: "b"},
	}}, "a", "b")
	if err := cfg.Validate(); err != nil {
		t.Fatalf("page-switch binding without target must validate: %v", err)
	}
}
