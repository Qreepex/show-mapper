package midi

import (
	"testing"

	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/core"
)

func TestProfileForDeviceOrdering(t *testing.T) {
	// "APC mini" is a substring of the mk2 port name — mk2 must win.
	if p := ProfileForDevice("APC mini mk2"); p == nil || p.ID != "apc-mini-mk2" {
		t.Fatalf("APC mini mk2 → %v", p)
	}
	if p := ProfileForDevice("2- APC mini mk2 [1]"); p == nil || p.ID != "apc-mini-mk2" {
		t.Fatalf("windows-style suffix → %v", p)
	}
	if p := ProfileForDevice("APC mini"); p == nil || p.ID != "apc-mini" {
		t.Fatalf("APC mini → %v", p)
	}
	if p := ProfileForDevice("nanokontrol2"); p != nil {
		t.Fatalf("unknown board should not match, got %v", p.ID)
	}
}

func TestMk2Mapping(t *testing.T) {
	p, ok := ProfileByID("apc-mini-mk2")
	if !ok {
		t.Fatal("apc-mini-mk2 profile missing")
	}

	// pads: note 0 = pad-0-0, note 63 = pad-7-7
	if got := p.Notes[0]; got != "pad-0-0" {
		t.Errorf("note 0 → %q, want pad-0-0", got)
	}
	if got := p.Notes[63]; got != "pad-7-7" {
		t.Errorf("note 63 → %q, want pad-7-7", got)
	}
	// faders: CC 48 = fader-1, CC 56 = fader-master
	if got := p.CCs[48]; got != "fader-1" {
		t.Errorf("cc 48 → %q, want fader-1", got)
	}
	if got := p.CCs[56]; got != "fader-master" {
		t.Errorf("cc 56 → %q, want fader-master", got)
	}
	// shift = note 122, track 1 = 100, scene 8 = 119
	for note, want := range map[uint8]string{122: "button-shift", 100: "button-track-1", 119: "button-scene-8"} {
		if got := p.Notes[note]; got != want {
			t.Errorf("note %d → %q, want %q", note, got, want)
		}
	}
	// round trip: every NoteOf target exists in Notes
	for ctrl, note := range p.NoteOf {
		if _, ok := p.Notes[note]; !ok {
			t.Errorf("NoteOf[%s]=%d has no Notes entry", ctrl, note)
		}
	}
}

func TestMk2LEDMessages(t *testing.T) {
	p, _ := ProfileByID("apc-mini-mk2")

	// pad 7, solid 100% green: {0x96, 7, 21}
	got := p.LED.Messages(7, core.LEDState{Mode: "on", Color: "green"})
	want := [][]byte{{0x96, 7, 21}}
	assertMsgs(t, got, want)

	// pad 7 blink red: channel 13 (blink 1/8), velocity 5
	got = p.LED.Messages(7, core.LEDState{Mode: "blink", Color: "red"})
	assertMsgs(t, got, [][]byte{{0x90 | 13, 7, 5}})

	// pad off: velocity 0
	got = p.LED.Messages(7, core.LEDState{Mode: "off"})
	if len(got) != 1 || got[0][2] != 0 {
		t.Errorf("pad off → %v", got)
	}

	// button (note 100) blink: ch 0, vel 2
	got = p.LED.Messages(100, core.LEDState{Mode: "blink", Color: "red"})
	assertMsgs(t, got, [][]byte{{0x90, 100, 2}})
}

func TestProfileFromConfig(t *testing.T) {
	note, cc := 36, 1
	pc := config.ProfileConfig{
		ID: "my-board", Type: "midi", Name: "My Board", Match: []string{"MYBOARD"},
		LED: config.ProfileLED{Style: "onOff"},
		Controls: []config.ProfileControl{
			{ID: "pad-1", Kind: "pad", Label: "Pad 1", Note: &note, HasLED: true},
			{ID: "fader-1", Kind: "fader", Label: "Fader 1", CC: &cc},
		},
	}
	p, err := ProfileFromConfig(pc)
	if err != nil {
		t.Fatalf("ProfileFromConfig: %v", err)
	}
	if p.Notes[36] != "pad-1" || p.CCs[1] != "fader-1" {
		t.Errorf("maps wrong: notes=%v ccs=%v", p.Notes, p.CCs)
	}
	if _, ok := p.NoteOf["pad-1"]; !ok {
		t.Error("pad-1 should be LED-addressable")
	}
	got := p.LED.Messages(36, core.LEDState{Mode: "on"})
	assertMsgs(t, [][]byte{{0x90, 36, 127}}, got)

	// collision with a built-in id must fail
	pc.ID = "apc-mini-mk2"
	if _, err := ProfileFromConfig(pc); err == nil {
		t.Error("expected collision error for built-in id")
	}
}

func TestBuiltinProfilesUniqueControlIDs(t *testing.T) {
	// The UI keys option lists by control ID — duplicates crash the
	// bindings editor (Svelte each_key_duplicate). Custom profiles are
	// guarded by config.Validate() ("duplicate control id"); built-ins
	// must be guarded here.
	for _, p := range profiles {
		seen := map[string]bool{}
		for _, c := range p.Controls {
			if seen[c.ID] {
				t.Errorf("profile %s: duplicate control id %q", p.ID, c.ID)
			}
			seen[c.ID] = true
		}
	}
}

func TestMpkMiniMk3Mapping(t *testing.T) {
	p, ok := ProfileByID("mpk-mini-mk3")
	if !ok {
		t.Fatal("mpk-mini-mk3 profile missing")
	}
	// Touch pads are notes (measured on hardware, factory program):
	// bank A = 16–23, bank B = 32–39; press=127 / release=0.
	for note, want := range map[uint8]string{16: "pad-a-1", 23: "pad-a-8", 32: "pad-b-1", 39: "pad-b-8"} {
		ctrl, ok := p.Notes[note]
		if !ok || ctrl != want {
			t.Errorf("note %d → %q, want %q", note, p.Notes[note], want)
		}
		cctl, _ := p.ControlByID(ctrl)
		if cctl.Kind != core.ControlPad {
			t.Errorf("pad %q kind %q, want pad", ctrl, cctl.Kind)
		}
	}
	if got := p.CCs[16]; got != "knob-1" {
		t.Errorf("cc 16 → %q, want knob-1", got)
	}
	if got := p.CCs[23]; got != "knob-8" {
		t.Errorf("cc 23 → %q, want knob-8", got)
	}
	if got := p.CCs[80]; got != "joystick-x" {
		t.Errorf("cc 80 → %q, want joystick-x", got)
	}
	if got := p.CCs[81]; got != "joystick-y" {
		t.Errorf("cc 81 → %q, want joystick-y", got)
	}
	if p.PitchBend != "" {
		t.Errorf("pitch bend must be unmapped on the mpk, got %q", p.PitchBend)
	}
	if found := ProfileForDevice("MPK mini 3"); found == nil || found.ID != "mpk-mini-mk3" {
		t.Errorf("device auto-detect → %v", found)
	}
}

func assertMsgs(t *testing.T, a, b [][]byte) {
	t.Helper()
	if len(a) != len(b) {
		t.Fatalf("message count %d ≠ %d (%v vs %v)", len(a), len(b), a, b)
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			t.Fatalf("msg %d length %d ≠ %d", i, len(a[i]), len(b[i]))
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				t.Fatalf("msg %d byte %d: %02x ≠ %02x (got % X want % X)", i, j, a[i][j], b[i][j], a, b)
			}
		}
	}
}

func TestCCButtonThreshold(t *testing.T) {
	p, ok := ProfileByID("mpk-mini-mk3")
	if !ok {
		t.Fatal("profile missing")
	}
	src := &Source{profile: p, ccEdge: map[uint8]bool{}}

	on1, handled := src.ccButtonEvent(32, "pad-a-1", 127)
	if !handled || on1 == nil || on1.Kind != core.EventPressed {
		t.Fatalf("press edge: %+v handled=%v", on1, handled)
	}
	repeat, _ := src.ccButtonEvent(32, "pad-a-1", 100)
	if repeat != nil {
		t.Fatal("repeat above threshold must be dropped")
	}
	off, _ := src.ccButtonEvent(32, "pad-a-1", 0)
	if off == nil || off.Kind != core.EventReleased {
		t.Fatalf("release edge: %+v", off)
	}
	// analog knob stays analog:
	ev, handled := src.ccButtonEvent(16, "knob-1", 64)
	if handled || ev != nil {
		t.Fatal("knob CC must NOT be threshold-decoded")
	}
}

func TestBuiltinProfileControlKinds(t *testing.T) {
	// board profile -> kinds that board actually has
	want := map[string][]core.ControlKind{
		"apc-mini-mk2": {core.ControlPad, core.ControlFader, core.ControlButton},
		"apc-mini":     {core.ControlPad, core.ControlFader, core.ControlButton},
		"akai-mpd32":   {core.ControlPad, core.ControlFader, core.ControlEncoder, core.ControlButton},
		"mpk-mini-mk3": {core.ControlPad, core.ControlEncoder, core.ControlButton},
	}
	for id, kinds := range want {
		p, ok := ProfileByID(id)
		if !ok {
			t.Fatalf("profile %q missing", id)
		}
		have := map[core.ControlKind]int{}
		for _, c := range p.Controls {
			have[c.Kind]++
		}
		for _, k := range kinds {
			if have[k] == 0 {
				t.Errorf("profile %q has no %q controls (templates select on kind)", id, k)
			}
		}
	}
}

func TestMpkPadsArePads(t *testing.T) {
	p, _ := ProfileByID("mpk-mini-mk3")
	for _, id := range []string{"pad-a-1", "pad-b-8"} {
		c, ok := p.ControlByID(id)
		if !ok {
			t.Fatalf("control %q missing", id)
		}
		if c.Kind != core.ControlPad {
			t.Errorf("%s kind = %q, want pad", id, c.Kind)
		}
	}
	if got := len(p.NoteOf); got == 0 {
		t.Error("mpk pads should keep note addressing")
	}
}

func TestAPCMasterFaderIsSeparate(t *testing.T) {
	for _, id := range []string{"apc-mini-mk2", "apc-mini"} {
		p, _ := ProfileByID(id)
		c, ok := p.ControlByID("fader-master")
		if !ok || c.Kind != core.ControlFader {
			t.Fatalf("%s: fader-master missing or wrong kind: %+v", id, c)
		}
		// ... and the channel bank really is fader-1..8
		for i := 1; i <= 8; i++ {
			if _, ok := p.ControlByID("fader-" + string(rune('0'+i))); !ok {
				t.Errorf("%s: fader-%d missing", id, i)
			}
		}
	}
}

func TestMPD32Mapping(t *testing.T) {
	p, ok := ProfileByID("akai-mpd32")
	if !ok {
		t.Fatal("akai-mpd32 profile missing")
	}

	// Pads: bank A starts at the classic MPC note 36 (pad 1 = bottom left),
	// each subsequent bank is 16 notes higher.
	for note, want := range map[uint8]string{
		36: "pad-a-0-0", 39: "pad-a-0-3", 40: "pad-a-1-0", 51: "pad-a-3-3",
		52: "pad-b-0-0", 67: "pad-b-3-3",
		68: "pad-c-0-0", 84: "pad-d-0-0", 99: "pad-d-3-3",
	} {
		if got := p.Notes[note]; got != want {
			t.Errorf("note %d → %q, want %q", note, got, want)
		}
	}
	if len(p.Notes) != 64 {
		t.Errorf("want 64 pad notes, got %d", len(p.Notes))
	}

	// Knobs 22–29, faders 12–19, switches 32–39, transport 115–119.
	if got := p.CCs[22]; got != "knob-1" {
		t.Errorf("cc 22 → %q, want knob-1", got)
	}
	if got := p.CCs[29]; got != "knob-8" {
		t.Errorf("cc 29 → %q, want knob-8", got)
	}
	if got := p.CCs[12]; got != "fader-1" {
		t.Errorf("cc 12 → %q, want fader-1", got)
	}
	if got := p.CCs[19]; got != "fader-8" {
		t.Errorf("cc 19 → %q, want fader-8", got)
	}
	if got := p.CCs[32]; got != "button-s1" {
		t.Errorf("cc 32 → %q, want button-s1", got)
	}
	if got := p.CCs[39]; got != "button-s8" {
		t.Errorf("cc 39 → %q, want button-s8", got)
	}
	if got := p.CCs[118]; got != "button-play" {
		t.Errorf("cc 118 → %q, want button-play", got)
	}

	// Kinds drive the UI lists and the preconfigured mappings.
	for cc, id := range map[uint8]string{22: "knob-1", 12: "fader-1", 32: "button-s1"} {
		ctl, ok := p.ControlByID(id)
		if !ok {
			t.Fatalf("control %q missing (cc %d)", id, cc)
		}
		want := map[string]core.ControlKind{
			"knob-1": core.ControlEncoder, "fader-1": core.ControlFader, "button-s1": core.ControlButton,
		}[id]
		if ctl.Kind != want {
			t.Errorf("control %q kind %q, want %q", id, ctl.Kind, want)
		}
	}

	// No host-addressable LEDs on the MPD32.
	if len(p.NoteOf) != 0 {
		t.Errorf("MPD32 has no LED notes, got %v", p.NoteOf)
	}

	// Port-name auto-detection.
	if found := ProfileForDevice("2- Akai MPD32 [1]"); found == nil || found.ID != "akai-mpd32" {
		t.Errorf("device auto-detect → %v", found)
	}
	if found := ProfileForDevice("Akai MPD 32"); found == nil || found.ID != "akai-mpd32" {
		t.Errorf("device auto-detect (spaced) → %v", found)
	}
}
