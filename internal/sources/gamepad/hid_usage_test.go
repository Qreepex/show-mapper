package gamepad

import (
	"testing"
)

// decodeHID is the platform-independent half of any HID backend (macOS IOKit
// today, Windows Raw Input later). Its output must match the evdev backend's
// control IDs exactly, otherwise a config would not move between platforms.

func TestDecodeHIDButtons(t *testing.T) {
	cases := []struct {
		usage uint32
		want  string
	}{
		{1, "btn-a"}, {2, "btn-b"}, {3, "btn-x"}, {4, "btn-y"},
		{5, "btn-lb"}, {6, "btn-rb"}, {7, "btn-back"}, {8, "btn-start"},
		{9, "btn-l3"}, {10, "btn-r3"}, {11, "btn-guide"},
	}
	for _, c := range cases {
		evs := decodeHID(hidPageButton, c.usage, 1)
		if len(evs) != 1 {
			t.Fatalf("usage %d: want 1 event, got %d", c.usage, len(evs))
		}
		if got := buttonControlID(evs[0].Code); got != c.want {
			t.Errorf("usage %d -> %q, want %q", c.usage, got, c.want)
		}
		if evs[0].Value != 1 {
			t.Errorf("usage %d press value = %v", c.usage, evs[0].Value)
		}
	}

	// Release.
	evs := decodeHID(hidPageButton, 1, 0)
	if evs[0].Value != 0 {
		t.Errorf("release value = %v, want 0", evs[0].Value)
	}

	// Unknown high usages (device-specific paddles) stay addressable.
	if got := buttonControlID(decodeHID(hidPageButton, 20, 1)[0].Code); got == "btn-0" {
		t.Errorf("unknown usage dropped to a zero code")
	}
}

func TestDecodeHIDAxes(t *testing.T) {
	cases := []struct {
		usage    uint32
		want     string
		min, max int32
	}{
		{usageX, "axis-lx", -32768, 32767},
		{usageY, "axis-ly", -32768, 32767},
		{usageRx, "axis-rx", -32768, 32767},
		{usageRy, "axis-ry", -32768, 32767},
		// Triggers are one-sided: min 0 so rest maps to 0%, like evdev.
		{usageZ, "axis-lt", 0, 255},
		{usageRz, "axis-rt", 0, 255},
	}
	for _, c := range cases {
		evs := decodeHID(hidPageGenericDesktop, c.usage, 10)
		if len(evs) != 1 {
			t.Fatalf("usage %#x: want 1 event, got %d", c.usage, len(evs))
		}
		if got := axisControlID(evs[0].Code); got != c.want {
			t.Errorf("usage %#x -> %q, want %q", c.usage, got, c.want)
		}
		if evs[0].Min != c.min || evs[0].Max != c.max {
			t.Errorf("usage %#x range = %d..%d, want %d..%d",
				c.usage, evs[0].Min, evs[0].Max, c.min, c.max)
		}
	}
}

// The hat switch is state-based: every direction reports all four buttons.
func TestDecodeHIDHat(t *testing.T) {
	// 0 = up, then clockwise around the compass, 8+ = centred.
	want := map[int32]map[string]int32{
		0: {"btn-up": 1, "btn-down": 0, "btn-left": 0, "btn-right": 0},
		2: {"btn-up": 0, "btn-down": 0, "btn-left": 0, "btn-right": 1},
		4: {"btn-up": 0, "btn-down": 1, "btn-left": 0, "btn-right": 0},
		6: {"btn-up": 0, "btn-down": 0, "btn-left": 1, "btn-right": 0},
		1: {"btn-up": 1, "btn-right": 1, "btn-down": 0, "btn-left": 0},
		8: {"btn-up": 0, "btn-down": 0, "btn-left": 0, "btn-right": 0},
	}
	for value, exp := range want {
		evs := decodeHID(hidPageGenericDesktop, usageHat, value)
		if len(evs) != 4 {
			t.Fatalf("hat %d: want 4 events, got %d", value, len(evs))
		}
		got := map[string]int32{}
		for _, ev := range evs {
			got[buttonControlID(ev.Code)] = ev.Value
		}
		for id, v := range exp {
			if got[id] != v {
				t.Errorf("hat %d: %s = %d, want %d", value, id, got[id], v)
			}
		}
	}
}

// Control IDs must be identical across backends: a config written on one
// platform has to work on the others.
func TestCrossPlatformControlIDsMatch(t *testing.T) {
	// evdev codes (Linux) vs HID usages (macOS/Windows):
	pairs := []struct {
		evdev uint16
		usage uint32
	}{
		{btnSouth, 1}, {btnEast, 2}, {btnWest, 3}, {btnNorth, 4},
		{btnTL, 5}, {btnTR, 6}, {btnSelect, 7}, {btnStart, 8},
		{btnThumbL, 9}, {btnThumbR, 10}, {btnMode, 11},
	}
	for _, p := range pairs {
		linux := buttonControlID(p.evdev)
		hid := buttonControlID(decodeHID(hidPageButton, p.usage, 1)[0].Code)
		if linux != hid {
			t.Errorf("button id mismatch: evdev %#x -> %q, HID usage %d -> %q", p.evdev, linux, p.usage, hid)
		}
	}
	axes := []struct {
		evdev uint16
		usage uint32
	}{
		{absX, usageX}, {absY, usageY}, {absRX, usageRx}, {absRY, usageRy},
		{absZ, usageZ}, {absRZ, usageRz},
	}
	for _, p := range axes {
		linux := axisControlID(p.evdev)
		hid := axisControlID(decodeHID(hidPageGenericDesktop, p.usage, 1)[0].Code)
		if linux != hid {
			t.Errorf("axis id mismatch: evdev %#x -> %q, HID usage %#x -> %q", p.evdev, linux, p.usage, hid)
		}
	}
}
