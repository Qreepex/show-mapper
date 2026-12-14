package gamepad

import (
	"testing"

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

func controlIDs(list []core.Control) []string {
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.ID)
	}
	return out
}
