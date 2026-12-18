package gamepad

import (
	"math"
	"testing"

	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/core"
)

// Control IDs are the contract with stored bindings: whatever the driver
// derives from capability bits must be stable and readable.
func TestControlsFromCaps(t *testing.T) {
	keys := []uint16{btnSouth, btnEast, btnWest, btnNorth, btnTL, btnTR, btnStart}
	axes := []uint16{absX, absY, absRX, absRY, absZ, absRZ}

	got := ControlsFromCaps(keys, axes)
	byID := map[string]core.Control{}
	for _, c := range got {
		byID[c.ID] = c
	}

	for _, want := range []string{
		"btn-a", "btn-b", "btn-x", "btn-y", "btn-lb", "btn-rb", "btn-start",
		"axis-lx", "axis-ly", "axis-rx", "axis-ry", "axis-lt", "axis-rt",
	} {
		if _, ok := byID[want]; !ok {
			t.Errorf("missing control %q (got %v)", want, controlIDs(got))
		}
	}
	if _, ok := byID["btn-up"]; ok {
		t.Error("d-pad buttons must only exist when a hat axis is reported")
	}

	// Triggers are faders, sticks are continuous (encoder) kind - the UI groups
	// by kind and the fader form only makes sense for one-sided axes.
	if byID["axis-rt"].Kind != core.ControlFader {
		t.Errorf("trigger axis kind = %q, want fader", byID["axis-rt"].Kind)
	}
	if byID["axis-lx"].Kind != core.ControlEncoder {
		t.Errorf("stick axis kind = %q, want encoder", byID["axis-lx"].Kind)
	}
	if byID["btn-a"].Kind != core.ControlButton {
		t.Errorf("button kind = %q, want button", byID["btn-a"].Kind)
	}
	// Labels are human-readable, not raw IDs.
	if byID["btn-a"].Label != "A" {
		t.Errorf("btn-a label = %q, want %q", byID["btn-a"].Label, "A")
	}
}

// A d-pad hat produces four synthetic direction buttons.
func TestControlsFromCapsHat(t *testing.T) {
	got := ControlsFromCaps([]uint16{btnSouth}, []uint16{absHat0X, absHat0Y})
	byID := map[string]bool{}
	for _, c := range got {
		byID[c.ID] = true
	}
	for _, want := range []string{"btn-up", "btn-down", "btn-left", "btn-right"} {
		if !byID[want] {
			t.Errorf("missing d-pad control %q (got %v)", want, controlIDs(got))
		}
	}
	if byID["axis-hat0x"] || byID["axis-hat0y"] {
		t.Error("hat axes must be decoded into direction buttons, not exposed as axes")
	}
}

// The standard inventory (shown before a device is opened) must be a usable
// subset of what a real pad reports, so bindings created early still resolve.
func TestStandardControlsAreStable(t *testing.T) {
	std := standardControls()
	if len(std) == 0 {
		t.Fatal("standardControls must not be empty")
	}
	byID := map[string]bool{}
	for _, c := range std {
		byID[c.ID] = true
	}
	for _, want := range []string{"btn-a", "btn-b", "btn-x", "btn-y", "axis-lx", "axis-ly", "axis-rx", "axis-ry"} {
		if !byID[want] {
			t.Errorf("standard inventory missing %q", want)
		}
	}
	// IDs must be unique (the UI keys option lists by control ID).
	seen := map[string]bool{}
	for _, c := range std {
		if seen[c.ID] {
			t.Errorf("duplicate control id %q", c.ID)
		}
		seen[c.ID] = true
	}
}

// Axis normalization is what makes an axis usable both as a fader and as a
// threshold button; it must be resilient to a device that reports no range.
func TestNormalize(t *testing.T) {
	s := &Source{axisFmt: "auto", axes: map[string]*axisState{}}

	raw := func(v, min, max int32) RawEvent {
		return RawEvent{Type: evTypeAbs, Code: absRZ, Value: v, Min: min, Max: max}
	}
	norm := func(v, min, max int32) float64 {
		st := s.axes[axisControlID(absRZ)]
		if st == nil {
			st = &axisState{}
			s.axes[axisControlID(absRZ)] = st
		}
		return s.normalizeLocked(st, raw(v, min, max))
	}

	// A trigger: 0..255 with rest at 0.
	if got := norm(0, 0, 255); got != 0 {
		t.Errorf("resting trigger = %v, want 0", got)
	}
	if got := norm(255, 0, 255); got != 1 {
		t.Errorf("pressed trigger = %v, want 1", got)
	}
	if got := norm(128, 0, 255); got < 0.49 || got > 0.51 {
		t.Errorf("half trigger = %v, want ~0.5", got)
	}

	// A stick: -32768..32767, rest at the centre.
	s.axes = map[string]*axisState{}
	if got := norm(-32768, -32768, 32767); got > 0.001 {
		t.Errorf("stick at min = %v, want ~0", got)
	}
	if got := norm(0, -32768, 32767); got < 0.49 || got > 0.51 {
		t.Errorf("stick at rest = %v, want ~0.5", got)
	}
	if got := norm(32767, -32768, 32767); got < 0.999 {
		t.Errorf("stick at max = %v, want ~1", got)
	}

	// Degenerate range must not panic or produce NaN.
	s.axes = map[string]*axisState{}
	if got := norm(5, 5, 5); got != 0 {
		t.Errorf("degenerate range = %v, want 0", got)
	}
}

// Buttons map press -> value 1, release -> 0 (the same contract the MIDI
// connector uses, so the conductor needs no special case).
func TestOnEventButtonAndAxis(t *testing.T) {
	s := &Source{id: "pad", events: make(chan core.Event, 8), axes: map[string]*axisState{}}

	s.onEvent(RawEvent{Type: evTypeKey, Code: btnSouth, Value: 1})
	s.onEvent(RawEvent{Type: evTypeKey, Code: btnSouth, Value: 0})
	s.onEvent(RawEvent{Type: evTypeAbs, Code: absX, Value: 0, Min: -32768, Max: 32767})

	press := <-s.events
	if press.Control != "btn-a" || press.Kind != core.EventPressed || press.Value != 1 {
		t.Errorf("press event = %+v", press)
	}
	release := <-s.events
	if release.Control != "btn-a" || release.Kind != core.EventReleased || release.Value != 0 {
		t.Errorf("release event = %+v", release)
	}
	axis := <-s.events
	// Raw 0 on a -32768..32767 stick is its centre -> 0.5.
	if axis.Control != "axis-lx" || axis.Kind != core.EventValue {
		t.Errorf("axis event = %+v", axis)
	}
	if axis.Value < 0.499 || axis.Value > 0.501 {
		t.Errorf("centred stick value = %v, want ~0.5", axis.Value)
	}
	if axis.SourceID != "pad" {
		t.Errorf("SourceID = %q, want pad", axis.SourceID)
	}
}

// Unknown/synthetic event types are ignored instead of producing garbage.
func TestOnEventIgnoresNonInput(t *testing.T) {
	s := &Source{id: "pad", events: make(chan core.Event, 4), axes: map[string]*axisState{}}
	s.onEvent(RawEvent{Type: evTypeSync, Code: 0, Value: 0})
	if len(s.events) != 0 {
		t.Errorf("sync events must be ignored, got %d queued", len(s.events))
	}
}

// A real stick is noisy: an untouched stick wanders around the centre, and
// pushing it fully along one axis also nudges the other. The dead zone plus the
// jitter threshold must turn that into silence on the unaffected axis - that is
// exactly the "left also triggers up/down" bug.
func TestDeadZoneAndJitter(t *testing.T) {
	const lo, hi int32 = -32768, 32767

	newSource := func() (*Source, chan core.Event) {
		ev := make(chan core.Event, 256)
		s := &Source{id: "pad", axisFmt: "auto", deadZone: defaultDeadZone,
			jitter: defaultJitter, events: ev, axes: map[string]*axisState{}}
		return s, ev
	}
	absFor := func(s *Source, code uint16, v int32) {
		s.onEvent(RawEvent{Type: evTypeAbs, Code: code, Value: v, Min: lo, Max: hi})
	}
	drain := func(ev chan core.Event) []core.Event {
		out := []core.Event{}
		for {
			select {
			case e := <-ev:
				out = append(out, e)
			default:
				return out
			}
		}
	}

	// A noisy rest state: the pad reports tiny deviations around the centre.
	s, ev := newSource()
	absFor(s, absX, 0)   // exactly centre -> 0.5, establishes the baseline
	absFor(s, absX, 300) // 0.5046
	absFor(s, absX, -450)
	absFor(s, absX, 120)
	if got := drain(ev); len(got) != 1 {
		t.Fatalf("noisy rest produced %d events, want 1 (baseline only): %+v", len(got), got)
	}

	// Move X fully left while Y picks up cross-axis noise - the reported
	// symptom. Y must be silent, X must publish its real travel.
	s, ev = newSource()
	absFor(s, absX, 0)
	absFor(s, absY, 0)
	_ = drain(ev) // baselines
	absFor(s, absX, lo)
	absFor(s, absX, lo/2)
	for _, y := range []int32{620, -880, 410, 150, -95, 240} { // all within 3% of centre
		absFor(s, absY, y)
	}
	got := drain(ev)
	var sawLeft bool
	for _, e := range got {
		switch {
		case e.Control == "axis-ly":
			t.Errorf("cross-axis noise leaked: axis-ly value %v", e.Value)
		case e.Control == "axis-lx" && e.Value == 0:
			sawLeft = true
		}
	}
	if !sawLeft {
		t.Errorf("full-left stick did not publish axis-lx = 0 (got %+v)", got)
	}

	// Crossing the dead zone back to centre reports rest exactly once.
	s, ev = newSource()
	absFor(s, absX, lo)
	_ = drain(ev)
	absFor(s, absX, 0)
	absFor(s, absX, 200)
	absFor(s, absX, -300)
	got = drain(ev)
	if len(got) != 1 || got[0].Value != 0.5 {
		t.Errorf("return to centre = %+v, want exactly one 0.5 event", got)
	}
}

// A one-sided trigger keeps its full travel: the dead zone must not swallow
// light pulls, and the jitter threshold still applies.
func TestTriggerKeepsFullTravel(t *testing.T) {
	s := &Source{axisFmt: "auto", deadZone: defaultDeadZone, jitter: defaultJitter,
		events: make(chan core.Event, 64), axes: map[string]*axisState{}}
	s.onEvent(RawEvent{Type: evTypeAbs, Code: absRZ, Value: 0, Min: 0, Max: 255})
	s.onEvent(RawEvent{Type: evTypeAbs, Code: absRZ, Value: 5, Min: 0, Max: 255}) // ~2%: real pull
	s.onEvent(RawEvent{Type: evTypeAbs, Code: absRZ, Value: 6, Min: 0, Max: 255}) // jitter
	got := []core.Event{}
	for len(s.events) > 0 {
		got = append(got, <-s.events)
	}
	if len(got) != 2 {
		t.Fatalf("trigger events = %d, want 2 (rest + the 2%% pull): %+v", len(got), got)
	}
	if got[1].Value <= 0 || got[1].Value >= 0.04 {
		t.Errorf("light trigger pull = %v, want ~0.02", got[1].Value)
	}
}

// The dead zone is opt-out: 0 restores the raw behaviour for users who want
// every device value, and an unset config keeps the defaults.
func TestFilterDefaultsAndDisable(t *testing.T) {
	cfg := config.SourceConfig{ID: "pad", Type: "gamepad"}
	src, err := NewSource(cfg, core.SourceBuildContext{})
	if err != nil {
		t.Fatal(err)
	}
	s := src.(*Source)
	if s.deadZone != defaultDeadZone || s.jitter != defaultJitter {
		t.Errorf("defaults = (%v, %v)", s.deadZone, s.jitter)
	}

	off := config.SourceConfig{ID: "pad", Type: "gamepad", Options: map[string]any{
		"deadZone": 0, "stickJitter": 0,
	}}
	raw, err := NewSource(off, core.SourceBuildContext{})
	if err != nil {
		t.Fatal(err)
	}
	r := raw.(*Source)
	if r.deadZone != 0 || r.jitter != 0 {
		t.Errorf("disabled filters = (%v, %v), want 0/0", r.deadZone, r.jitter)
	}
}

// The dead zone rescales instead of clamping, so an axis leaving the dead zone
// continues from rest - no jump that would make a fader snap - and full
// deflection still reaches 0/1.
func TestDeadZoneIsContinuousAndRescaled(t *testing.T) {
	if got := applyDeadZone(0.5, 0.1); got != 0.5 {
		t.Errorf("inside the dead zone = %v, want 0.5", got)
	}
	if got := applyDeadZone(0.5999, 0.1); math.Abs(got-0.5) > 0.001 {
		t.Errorf("just outside the dead zone = %v, want ~0.5 (continuous)", got)
	}
	if got := applyDeadZone(0.0, 0.1); got != 0 {
		t.Errorf("full deflection = %v, want 0", got)
	}
	if got := applyDeadZone(1.0, 0.1); got != 1 {
		t.Errorf("full deflection = %v, want 1", got)
	}
	// Rescaling: the midpoint of the remaining travel (raw 0.8 with a 0.1
	// dead zone) maps back onto 0.75, i.e. half deflection.
	if got := applyDeadZone(0.8, 0.1); math.Abs(got-0.75) > 0.001 {
		t.Errorf("rescaled midpoint = %v, want 0.75", got)
	}
	// Linear in between: 0.75 raw is 82.5% of the remaining travel.
	if got := applyDeadZone(0.75, 0.1); math.Abs(got-0.6875) > 0.001 {
		t.Errorf("rescaled value = %v, want 0.6875", got)
	}
	// A nonsensical dead zone must not produce NaN or an inverted range.
	if got := applyDeadZone(0.9, 0.6); got != 0.5 {
		t.Errorf("oversized dead zone = %v, want 0.5", got)
	}
}

// Plenty of pads report a centred stick as 0..255 with rest ~128 instead of
// -32768..32767. The dead zone must apply there too - classifying sticks by
// "range straddles zero" missed exactly this case and let the cross-axis
// chatter through (axis-ly firing while only axis-lx moves).
func TestDeadZoneOnCentredByteRangeStick(t *testing.T) {
	s := &Source{id: "pad", axisFmt: "auto", deadZone: defaultDeadZone,
		jitter: defaultJitter, events: make(chan core.Event, 256), axes: map[string]*axisState{}}
	absFor := func(code uint16, v int32) {
		s.onEvent(RawEvent{Type: evTypeAbs, Code: code, Value: v, Min: 0, Max: 255})
	}
	drain := func() []core.Event {
		out := []core.Event{}
		for len(s.events) > 0 {
			out = append(out, <-s.events)
		}
		return out
	}

	absFor(absX, 128) // both rest near the middle of 0..255
	absFor(absY, 128)
	_ = drain()

	// Push X, Y picks up the usual few-percent cross-axis noise.
	absFor(absX, 60)
	absFor(absX, 40)
	for _, y := range []int32{132, 118, 145, 121, 109} { // within ~8% of rest
		absFor(absY, y)
	}
	got := drain()
	var sawX bool
	for _, e := range got {
		if e.Control == "axis-ly" {
			t.Errorf("cross-axis noise leaked on a 0..255 centred stick: axis-ly %v", e.Value)
		}
		if e.Control == "axis-lx" {
			sawX = true
		}
	}
	if !sawX {
		t.Errorf("real X movement was swallowed (got %+v)", got)
	}

	// An untouched 0..255 stick must also be silent after its baseline.
	s2 := &Source{id: "pad", axisFmt: "auto", deadZone: defaultDeadZone,
		jitter: defaultJitter, events: make(chan core.Event, 64), axes: map[string]*axisState{}}
	s2.onEvent(RawEvent{Type: evTypeAbs, Code: absX, Value: 128, Min: 0, Max: 255})
	s2.onEvent(RawEvent{Type: evTypeAbs, Code: absY, Value: 128, Min: 0, Max: 255})
	for len(s2.events) > 0 {
		<-s2.events
	}
	for _, v := range []int32{131, 126, 134, 124, 129} {
		s2.onEvent(RawEvent{Type: evTypeAbs, Code: absY, Value: v, Min: 0, Max: 255})
	}
	if n := len(s2.events); n != 0 {
		t.Errorf("resting 0..255 stick published %d event(s), want 0", n)
	}
}

// A centred axis whose range does not straddle zero and that is not a known
// stick code still gets the dead zone once it was seen resting mid-range.
func TestDeadZoneForUnknownCentredAxis(t *testing.T) {
	const unknown uint16 = 0x20 // not in axisNames, not special-cased below
	st := &axisState{min: 0, max: 255, hasCentre: true}
	s := &Source{axisFmt: "auto", deadZone: defaultDeadZone, jitter: defaultJitter}
	if !s.deadZoneApplies(st, unknown) {
		t.Error("unknown axis with an observed mid-range rest should be treated as centred")
	}
	if s.deadZoneApplies(&axisState{min: 0, max: 255}, unknown) {
		t.Error("unknown one-sided axis must not get the dead zone")
	}
	// Known codes win over the range shape.
	if s.deadZoneApplies(&axisState{min: -32768, max: 32767}, absZ) {
		t.Error("a trigger code must never get a dead zone")
	}
	if !s.deadZoneApplies(&axisState{min: 0, max: 255}, absRX) {
		t.Error("a stick code must get the dead zone regardless of its range")
	}
}
