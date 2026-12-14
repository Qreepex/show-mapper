// Package gamepad implements a game-controller source connector: it reads any
// attached controller - an 8BitDo pad on its 2.4 GHz dongle, an Xbox or
// DualSense pad, a flight stick, a pedal set - and maps its buttons and analog
// axes onto core.Events.
//
// One connector, three platform backends behind the HW interface (selected by
// build constraints, so a platform build only carries its own code):
//
//   - driver_linux.go    evdev (/dev/input/eventN): pure Go, no CGO.
//   - driver_windows.go  XInput, dynamically loaded from xinput1_4.dll
//     (no CGO, no import library, works on Win8+).
//   - driver_darwin.go   IOKit HIDManager via CGO (no header install needed:
//     the framework is part of the SDK).
//
// Only the build is platform-specific; everything else - control IDs, axis
// normalization, detection/matching, config handling - is shared and identical
// on all platforms, so a config moves between machines unchanged.
//
// Design notes:
//   - Axes are published as normalized 0..1 EventValue events, so they work as
//     faders AND, with `trigger: threshold`, as buttons (see the config docs).
//   - Buttons are pressed/released events. D-pads are decoded into four
//     button-like controls (up/down/left/right) on every platform.
//   - Control IDs are stable and readable (btn-a, axis-lx, btn-up, ...), and
//     follow the Xbox layout labels most pads are printed with.
//
// See internal/sources/gamepad/README.md for setup and mapping recipes.
package gamepad

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/core"
)

func init() {
	core.RegisterSource("gamepad", core.TypeInfo{
		Name: "Game controller / gamepad (8BitDo, Xbox, DualSense; evdev/XInput/IOKit)",
		Options: []core.FieldSpec{
			{
				Name:  "device",
				Label: "Device name",
				Type:  "text",
				Help:  "Case-insensitive substring of the device name, e.g. \"8BitDo\" or \"Ultimate 2C\". Leave empty to take the first controller found. List with GET /api/sources/gamepad/inspect or `show-mapper gamepad list`.",
			},
			{
				Name:  "path",
				Label: "Device path / slot",
				Type:  "text",
				Help:  "Exact device identifier: an evdev node (/dev/input/event7) on Linux or a controller slot (e.g. xinput-0) on Windows. Overrides the name match.",
			},
			{
				Name:    "axisRange",
				Label:   "Axis range",
				Type:    "select",
				Default: "auto",
				Help:    "How raw axis values are normalized to 0..1. auto detects sticks (centered, -1..1) and triggers (0..255); centred maps a stick to 0..1 with 0.5 at rest; absolute maps min..max straight to 0..1.",
			},
		},
		Profiles: Profiles(),
	}, NewSource)
	core.RegisterInspector("gamepad", InspectDevices)
}

// Source is a connector instance bound to one controller.
type Source struct {
	id      string
	hw      HW
	name    string
	path    string
	axisFmt string // auto | centred | absolute

	events chan core.Event

	mu     sync.Mutex
	st     core.Status
	conn   Conn
	closed bool
	// pack carries the capability-derived control inventory once connected.
	controls []core.Control
	// normalizers are per-axis latching state (auto-detection + centres).
	axes map[string]*axisState
}

// axisState tracks what we learned about one raw axis, so `auto` can tell a
// centred stick from a one-sided trigger and map it to a stable 0..1 range.
type axisState struct {
	min, max  int32
	seenLow   bool
	seenHigh  bool
	hasCentre bool
}

// NewSource builds the connector from config. No device is opened here.
func NewSource(cfg config.SourceConfig, _ core.SourceBuildContext) (core.Source, error) {
	return &Source{
		id:      cfg.ID,
		name:    config.OptionString(cfg.Options, "device", ""),
		path:    config.OptionString(cfg.Options, "path", ""),
		axisFmt: config.OptionString(cfg.Options, "axisRange", "auto"),
		events:  make(chan core.Event, 256),
		st:      core.Status{State: core.StateDisconnected},
		axes:    map[string]*axisState{},
	}, nil
}

func (s *Source) ID() string                { return s.id }
func (s *Source) Type() string              { return "gamepad" }
func (s *Source) Events() <-chan core.Event { return s.events }

// Controls returns the capability-derived inventory (empty until connected).
func (s *Source) Controls() []core.Control {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.controls) > 0 {
		return s.controls
	}
	// Before the first connect we cannot know the layout; advertise the
	// standard set so the UI can already offer dropdowns.
	return standardControls()
}

func (s *Source) Connect(_ context.Context) error {
	s.setStatus(core.Status{State: core.StateConnecting, Detail: "opening " + s.targetDescription()})

	hw, err := NewHW()
	if err != nil {
		s.setStatus(core.Status{State: core.StateError, Detail: err.Error()})
		return core.PermanentError(err.Error())
	}

	conn, err := hw.Open(OpenRequest{Name: s.name, Path: s.path}, s.onEvent)
	if err != nil {
		// Device unplugged / dongle asleep: retryable.
		s.setStatus(core.Status{State: core.StateError, Detail: err.Error()})
		return err
	}

	ctrls := conn.Controls()
	s.mu.Lock()
	s.conn = conn
	s.closed = false
	s.controls = ctrls
	s.axes = map[string]*axisState{}
	s.mu.Unlock()

	// Count by control family, not by Kind: sticks are exposed as `encoder`
	// (continuous) while triggers are `fader`, but both are axes.
	buttons, axes := countKinds(ctrls)
	s.setStatus(core.Status{
		State:  core.StateConnected,
		Detail: fmt.Sprintf("%s (%s) — %d buttons, %d axes", conn.Name(), conn.Path(), buttons, axes),
	})
	return nil
}

func (s *Source) targetDescription() string {
	switch {
	case s.path != "":
		return s.path
	case s.name != "":
		return fmt.Sprintf("controller matching %q", s.name)
	default:
		return "the first available controller"
	}
}

func (s *Source) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.conn != nil {
		_ = s.conn.Close()
		s.conn = nil
	}
	s.st = core.Status{State: core.StateDisconnected}
	return nil
}

func (s *Source) Status() core.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *Source) setStatus(st core.Status) {
	s.mu.Lock()
	s.st = st
	s.mu.Unlock()
}

// onEvent is the driver callback: it converts raw device events into
// core.Events and pushes them onto the events channel.
func (s *Source) onEvent(ev RawEvent) {
	var out core.Event
	switch ev.Type {
	case evTypeKey:
		kind := core.EventPressed
		val := 1.0
		if ev.Value == 0 {
			kind = core.EventReleased
			val = 0
		}
		out = core.Event{Kind: kind, Control: buttonControlID(ev.Code), Value: val, Raw: uint8(minInt32(ev.Value, 255))}
	case evTypeAbs:
		s.mu.Lock()
		st := s.axes[axisControlID(ev.Code)]
		if st == nil {
			st = &axisState{}
			s.axes[axisControlID(ev.Code)] = st
		}
		norm := s.normalizeLocked(st, ev)
		s.mu.Unlock()
		out = core.Event{
			Kind:    core.EventValue,
			Control: axisControlID(ev.Code),
			Value:   norm,
			Raw:     uint8(minInt32(int32(norm*255), 255)),
		}
	default:
		return
	}
	out.SourceID = s.id
	out.When = ev.When

	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	select {
	case s.events <- out:
	default: // flooded / consumer gone: never block the device reader
	}
}

// normalizeLocked maps a raw axis value to 0..1 based on the configured mode.
//
// Device axes rest in one of two places, and both map correctly with the
// default linear rule:
//
//   - triggers rest at their minimum (0..255, rest 0) -> 0%,
//   - sticks rest in the middle (-32768..32767, rest 0) -> 50%.
//
// `centred` is for the awkward case: an axis whose rest position is neither
// the minimum nor the midpoint of the reported range (older DirectInput
// sticks, some IOKit pads report 0..255 with rest 128 but a dead zone that
// shifts the usable middle). It re-centres on the observed rest value, so
// "stick untouched" is always exactly 50%.
func (s *Source) normalizeLocked(st *axisState, ev RawEvent) float64 {
	min, max := ev.Min, ev.Max
	if max <= min {
		return 0
	}
	st.min, st.max = min, max

	// Learn where this axis rests: near a range end = one-sided (trigger),
	// near the middle = centred (stick). Only used by the `centred` mode.
	span := max - min
	rest := min + span/2
	atRest := absInt(ev.Value-rest) <= span/20
	if atRest {
		st.hasCentre = true
		rest = ev.Value
	}
	if ev.Value <= min+span/8 {
		st.seenLow = true
		rest = min
	}
	if ev.Value >= max-span/8 {
		st.seenHigh = true
	}

	if s.axisFmt == "centred" {
		// Map the learned rest point to 50% and scale by the reach on either
		// side, so an off-centre rest still yields a usable full travel.
		up := float64(max - rest)
		down := float64(rest - min)
		if up <= 0 || down <= 0 {
			return clamp01(float64(ev.Value-min) / float64(span))
		}
		if ev.Value >= rest {
			return clamp01(0.5 + 0.5*(float64(ev.Value-rest)/up))
		}
		return clamp01(0.5 - 0.5*(float64(rest-ev.Value)/down))
	}
	// auto (default) and "absolute": linear across the reported range.
	return clamp01(float64(ev.Value-min) / float64(span))
}

// SetControlFeedback implements core.FeedbackSink as a no-op: gamepads have no
// host-addressable LEDs on Linux (rumble is a separate channel).
func (s *Source) SetControlFeedback(string, core.ControlFeedback) error { return nil }

// ---------------------------------------------------------------------------
// control inventory
// ---------------------------------------------------------------------------

// axisControlID maps an evdev ABS code to a stable control ID.
func axisControlID(code uint16) string {
	if name, ok := axisNames[code]; ok {
		return "axis-" + name
	}
	return fmt.Sprintf("axis-%d", code)
}

// buttonControlID maps an evdev KEY/BTN code to a stable control ID.
func buttonControlID(code uint16) string {
	if name, ok := buttonNames[code]; ok {
		return "btn-" + name
	}
	return fmt.Sprintf("btn-%d", code)
}

// standardControls is the fallback inventory (before a device is connected):
// the common Xbox-style layout every modern pad exposes on Linux.
func standardControls() []core.Control {
	out := []core.Control{}
	for _, code := range standardButtonCodes {
		out = append(out, buttonControl(code))
	}
	for _, code := range standardAxisCodes {
		out = append(out, axisControl(code))
	}
	for _, dir := range []string{"up", "down", "left", "right"} {
		out = append(out, hatControl(dir))
	}
	return out
}

var standardButtonCodes = []uint16{
	btnSouth, btnEast, btnWest, btnNorth,
	btnTL, btnTR, btnSelect, btnStart, btnMode,
	btnThumbL, btnThumbR,
}

var standardAxisCodes = []uint16{
	absX, absY, absRX, absRY, absZ, absRZ, absGas, absBrake,
}

func buttonControl(code uint16) core.Control {
	label := buttonControlID(code)
	if l, ok := buttonLabels[code]; ok {
		label = l
	}
	return core.Control{ID: buttonControlID(code), Label: label, Kind: core.ControlButton}
}

func axisControl(code uint16) core.Control {
	id := axisControlID(code)
	label := id
	if l, ok := axisLabels[code]; ok {
		label = l
	}
	// Triggers are one-sided and behave like faders; sticks are continuous
	// and behave like encoders/knobs. The distinction only affects grouping
	// in the UI - any axis can be bound as a fader or a threshold button.
	kind := core.ControlFader
	if !isTriggerAxis(code) {
		kind = core.ControlEncoder
	}
	return core.Control{ID: id, Label: label, Kind: kind}
}

// isTriggerAxis reports whether an ABS code is a one-sided trigger axis.
func isTriggerAxis(code uint16) bool {
	switch code {
	case absZ, absRZ, absGas, absBrake:
		return true
	}
	return false
}

func hatControl(dir string) core.Control {
	label := "D-Pad " + dir
	if l, ok := buttonLabels[hatCode(dir)]; ok {
		label = l
	}
	return core.Control{ID: "btn-" + dir, Label: label, Kind: core.ControlButton}
}

// ControlsFromCaps builds the inventory from what the device actually reports.
func ControlsFromCaps(keys, abs []uint16) []core.Control {
	out := []core.Control{}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, code := range keys {
		if _, ok := buttonNames[code]; !ok && code < btnMisc {
			continue // e.g. keyboard keys of a combo device: ignore
		}
		out = append(out, buttonControl(code))
	}
	sort.Slice(abs, func(i, j int) bool { return abs[i] < abs[j] })
	for _, code := range abs {
		if code == absHat0X || code == absHat0Y {
			continue // decoded into four d-pad buttons below
		}
		out = append(out, axisControl(code))
	}
	if containsCode(abs, absHat0X) || containsCode(abs, absHat0Y) {
		for _, dir := range []string{"up", "down", "left", "right"} {
			out = append(out, hatControl(dir))
		}
	}
	return out
}

func containsCode(list []uint16, code uint16) bool {
	for _, c := range list {
		if c == code {
			return true
		}
	}
	return false
}

// Profiles advertises the standard layout so the UI can render binding
// dropdowns before the device is opened.
func Profiles() []core.ProfileSummary {
	return []core.ProfileSummary{{
		ID:       "generic-gamepad",
		Name:     "Generic game controller (Xbox/8BitDo layout; auto-detected at connect)",
		LED:      "none",
		Match:    []string{"gamepad", "8bitdo", "xbox", "controller", "ultimate", "dualsense", "dualshock"},
		Controls: standardControls(),
	}}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func absInt(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func minInt32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}
