package gma3

import (
	"strconv"
	"testing"

	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/core"

	// Import the MIDI connector for its built-in board profiles: these tests
	// verify that the shipped preconfigured mappings actually fit the boards we
	// ship. Importing it here keeps the profiles in the test binary only.
	_ "github.com/Qreepex/show-mapper/internal/sources/midi"
)

// testBoard returns the control inventory of a built-in MIDI board, exactly as
// the server hands it to template expansion. Skips when the MIDI connector is
// not linked into the test binary (it is linked via cmd/show-mapper, not here).
func testBoard(t *testing.T, profile string) []core.Control {
	t.Helper()
	info, ok := core.SourceType("midi")
	if !ok {
		t.Fatal("midi connector not registered (import missing?)")
	}
	for _, p := range info.Profiles {
		if p.ID == profile {
			return p.Controls
		}
	}
	t.Fatalf("profile %q not found (have %d)", profile, len(info.Profiles))
	return nil
}

func expandFor(t *testing.T, id, profile string, controls []core.Control) ([]config.Binding, error) {
	t.Helper()
	return core.ExpandBindingTemplate(id, core.TemplateExpandContext{
		Source: "board", Target: "ma3", TargetType: targetGMA3,
		Profile: profile, Controls: controls,
		Params: map[string]string{"page": "1", "executor": "201", "step": "1", "count": "0"},
	})
}

// Each preconfigured mapping must produce bindings for the boards we ship, on
// the control kinds that board actually exposes. This is the regression test
// for profiles whose controls were mis-kinded (e.g. MPK pads as buttons, so no
// pad template matched).
func TestTemplatesCoverBuiltinBoards(t *testing.T) {
	allButtons := []string{
		"gma3.pads-buttons-to-keys", "gma3.pads-to-keys", "gma3.buttons-to-keys",
	}
	boards := map[string][]string{
		"apc-mini-mk2": append(allButtons, "gma3.faders-to-executors"),
		"apc-mini":     append(allButtons, "gma3.faders-to-executors"),
		"akai-mpd32":   append(allButtons, "gma3.faders-to-executors", "gma3.encoders-to-faders"),
		"mpk-mini-mk3": append(allButtons, "gma3.encoders-to-faders"),
	}
	for profile, templates := range boards {
		controls := testBoard(t, profile)
		for _, id := range templates {
			bs, err := expandFor(t, id, profile, controls)
			if err != nil {
				t.Errorf("%s on %s: %v", id, profile, err)
				continue
			}
			if len(bs) == 0 {
				t.Errorf("%s on %s produced no bindings", id, profile)
			}
		}
	}
}

// The master fader is not part of the channel fader bank.
func TestFaderTemplateExcludesMaster(t *testing.T) {
	controls := testBoard(t, "apc-mini-mk2")
	bs, err := expandFor(t, "gma3.faders-to-executors", "apc-mini-mk2", controls)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if len(bs) != 8 {
		t.Errorf("want 8 channel faders, got %d", len(bs))
	}
	for _, b := range bs {
		if b.Control == "fader-master" {
			t.Error("fader-master must not be mapped by the fader bank template")
		}
	}
	if got := bs[0].Action.Params["executor"]; got != "201" {
		t.Errorf("first executor = %v, want 201", got)
	}
	if got := bs[7].Action.Params["executor"]; got != "208" {
		t.Errorf("last executor = %v, want 208", got)
	}
}

// There is no encoder on the APC family, so that template must fail cleanly
// (not silently produce bindings for the wrong controls).
func TestEncoderTemplateRejectsAPC(t *testing.T) {
	controls := testBoard(t, "apc-mini-mk2")
	if _, err := expandFor(t, "gma3.encoders-to-faders", "apc-mini-mk2", controls); err == nil {
		t.Error("expected an error for a board without encoders")
	}
}

// APC button count: 8 track + 8 scene + shift.
func TestButtonsTemplateCoversAPC(t *testing.T) {
	for _, profile := range []string{"apc-mini-mk2", "apc-mini"} {
		controls := testBoard(t, profile)
		bs, err := expandFor(t, "gma3.buttons-to-keys", profile, controls)
		if err != nil {
			t.Fatalf("%s expand: %v", profile, err)
		}
		if len(bs) != 17 {
			t.Errorf("%s: want 17 buttons, got %d", profile, len(bs))
		}
	}
}

// MPK: pads (16) and knobs (8) resolve, and the 25 keyboard keys stay buttons.
func TestTemplatesCoverMPK(t *testing.T) {
	controls := testBoard(t, "mpk-mini-mk3")

	pads, err := expandFor(t, "gma3.pads-to-keys", "mpk-mini-mk3", controls)
	if err != nil {
		t.Fatalf("pads: %v", err)
	}
	if len(pads) != 16 {
		t.Errorf("want 16 MPK pads, got %d", len(pads))
	}

	knobs, err := expandFor(t, "gma3.encoders-to-faders", "mpk-mini-mk3", controls)
	if err != nil {
		t.Fatalf("knobs: %v", err)
	}
	if len(knobs) != 8 {
		t.Errorf("want 8 MPK knobs, got %d", len(knobs))
	}
}

// MPD32: four pad banks, 8 faders, 8 knobs, 8 switches + 5 transport.
func TestTemplatesCoverMPD32(t *testing.T) {
	controls := testBoard(t, "akai-mpd32")
	for _, tc := range []struct {
		tpl  string
		want int
	}{
		{"gma3.pads-to-keys", 64},
		{"gma3.faders-to-executors", 8},
		{"gma3.encoders-to-faders", 8},
		{"gma3.buttons-to-keys", 13},
	} {
		bs, err := expandFor(t, tc.tpl, "akai-mpd32", controls)
		if err != nil {
			t.Errorf("%s: %v", tc.tpl, err)
			continue
		}
		if len(bs) != tc.want {
			t.Errorf("%s: want %d bindings, got %d", tc.tpl, tc.want, len(bs))
		}
	}
}

// "All pads and buttons must have a mapping": with the default count (0 = all)
// every pad and every button of every shipped board is covered, with no
// duplicates, and the executor numbers run consecutively without gaps.
func TestAllPadsAndButtonsAreMapped(t *testing.T) {
	defaults := map[string]string{"page": "1", "executor": "201", "step": "1", "count": "0"}
	for _, profile := range []string{"apc-mini-mk2", "apc-mini", "akai-mpd32", "mpk-mini-mk3"} {
		controls := testBoard(t, profile)
		want := 0
		for _, c := range controls {
			if c.Kind == core.ControlPad || c.Kind == core.ControlButton {
				want++
			}
		}

		bs, err := core.ExpandBindingTemplate("gma3.pads-buttons-to-keys", core.TemplateExpandContext{
			Source: "board", Target: "ma3", TargetType: targetGMA3,
			Profile: profile, Controls: controls, Params: defaults,
		})
		if err != nil {
			t.Fatalf("%s: %v", profile, err)
		}
		if len(bs) != want {
			t.Errorf("%s: mapped %d controls, want all %d pads+buttons", profile, len(bs), want)
		}

		seen := map[string]bool{}
		for i, b := range bs {
			if seen[b.Control] {
				t.Errorf("%s: control %q mapped twice", profile, b.Control)
			}
			seen[b.Control] = true
			// consecutive executor numbers, no gaps
			if got, wantExec := b.Action.Params["executor"], strconv.Itoa(201+i); got != wantExec {
				t.Errorf("%s: %s executor = %v, want %s", profile, b.Control, got, wantExec)
			}
			if b.Action.Preset != "gma3.key" {
				t.Errorf("%s: %s preset = %q, want gma3.key", profile, b.Control, b.Action.Preset)
			}
			if b.Mode != config.ModeMomentary {
				t.Errorf("%s: %s mode = %q, want momentary (follow the console key function)", profile, b.Control, b.Mode)
			}
		}
	}
}

// Key emulation must send 1 on press and 0 on release so MA3 sees a real key
// press (that is what makes Flash/Temp/Toggle executors behave).
func TestKeyMappingSendsPressAndRelease(t *testing.T) {
	controls := testBoard(t, "apc-mini-mk2")
	bs, err := expandFor(t, "gma3.pads-to-keys", "apc-mini-mk2", controls)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if len(bs) == 0 {
		t.Fatal("no bindings")
	}
	b := bs[0]
	if b.Trigger != config.TriggerPressed || b.Mode != config.ModeMomentary {
		t.Errorf("trigger/mode = %s/%s, want pressed/momentary", b.Trigger, b.Mode)
	}
	// Resolve the stored preset the way the conductor does at dispatch time.
	press, err := core.ResolveActionPreset(b.Action.Preset, b.Action.Params)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if press.Type != config.ActionValue || press.PressValue == nil || *press.PressValue != 1 {
		t.Errorf("press payload = %+v, want value 1", press)
	}
	if press.ReleaseValue == nil || *press.ReleaseValue != 0 {
		t.Errorf("release payload = %+v, want value 0", press)
	}
	if press.Address != "/Page1/Key201" {
		t.Errorf("address = %q", press.Address)
	}
}
