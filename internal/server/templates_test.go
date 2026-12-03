package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/core"
)

func TestMatchProfileID(t *testing.T) {
	profiles := []core.ProfileSummary{
		{ID: "apc-mini-mk2", Match: []string{"APC mini mk2"}},
		{ID: "apc-mini", Match: []string{"APC mini"}},
		{ID: "akai-mpd32", Match: []string{"MPD32", "MPD 32"}},
	}
	cases := map[string]string{
		"APC mini mk2":    "apc-mini-mk2", // order matters: substring of the mk2 name
		"2- APC mini mk2": "apc-mini-mk2",
		"APC mini":        "apc-mini",
		"Akai MPD32":      "akai-mpd32",
		"mpd 32":          "akai-mpd32",
		"nanokontrol2":    "",
		"":                "",
	}
	for device, want := range cases {
		if got := matchProfileID(profiles, device); got != want {
			t.Errorf("matchProfileID(%q) = %q, want %q", device, got, want)
		}
	}
}

// The connector packages are imported by cmd/show-mapper, not by this test
// binary - register a stand-in source type so profile resolution is testable.
func init() {
	core.RegisterSource("testfake", core.TypeInfo{
		Name: "fake source",
		Profiles: []core.ProfileSummary{
			{ID: "builtin-board", Name: "Built-in board", Match: []string{"FAKEBOARD"},
				Controls: []core.Control{{ID: "pad-1", Kind: core.ControlPad, Label: "Pad 1"}}},
			{ID: "second-board", Name: "Second board", Match: []string{"OTHERBOARD"},
				Controls: []core.Control{{ID: "fader-1", Kind: core.ControlFader, Label: "Fader 1"}}},
		},
	}, func(config.SourceConfig, core.SourceBuildContext) (core.Source, error) {
		return nil, nil
	})
	core.RegisterSource("testsingle", core.TypeInfo{
		Name:     "single profile source",
		Profiles: []core.ProfileSummary{{ID: "only-board", Controls: []core.Control{{ID: "fader-1", Kind: core.ControlFader}}}},
	}, func(config.SourceConfig, core.SourceBuildContext) (core.Source, error) {
		return nil, nil
	})
}

func TestControlsForSourceCustomProfile(t *testing.T) {
	row := 2
	cfg := config.Config{
		Profiles: []config.ProfileConfig{{
			ID: "my-board", Type: "testfake", Name: "Mine",
			Controls: []config.ProfileControl{
				{ID: "pad-x", Kind: "pad", Note: intp(36), Row: &row},
				{ID: "fader-1", Kind: "fader", CC: intp(1)},
			},
		}},
	}
	s := newTestServer()
	profile, controls, err := s.controlsForSource(cfg, config.SourceConfig{ID: "b", Type: "testfake", Profile: "my-board"})
	if err != nil {
		t.Fatalf("controlsForSource: %v", err)
	}
	if profile != "my-board" {
		t.Errorf("profile = %q, want my-board", profile)
	}
	if len(controls) != 2 {
		t.Fatalf("want 2 controls, got %d (%v)", len(controls), controls)
	}
	// Labels fall back to the control ID, rows/cols are carried over.
	if controls[0].Label != "pad-x" {
		t.Errorf("label fallback failed: %+v", controls[0])
	}
	if controls[0].Row != 2 {
		t.Errorf("row lost: %+v", controls[0])
	}
	if controls[1].Kind != core.ControlFader {
		t.Errorf("kind = %q, want fader", controls[1].Kind)
	}
}

func TestControlsForSourceResolutionOrder(t *testing.T) {
	s := newTestServer()

	// (1) explicit built-in profile id
	profile, controls, err := s.controlsForSource(config.Config{},
		config.SourceConfig{ID: "f", Type: "testfake", Profile: "builtin-board"})
	if err != nil || profile != "builtin-board" || len(controls) != 1 {
		t.Fatalf("explicit profile: %q %v %v", profile, controls, err)
	}

	// (2) auto-detection from the device name
	profile, controls, err = s.controlsForSource(config.Config{},
		config.SourceConfig{ID: "f", Type: "testfake",
			Options: map[string]any{"device": "3- FakeBoard MIDI 1"}})
	if err != nil || profile != "builtin-board" || len(controls) != 1 {
		t.Fatalf("auto-detect: %q %v %v", profile, controls, err)
	}

	// (4) single-profile connector needs no profile at all
	profile, controls, err = s.controlsForSource(config.Config{},
		config.SourceConfig{ID: "s", Type: "testsingle"})
	if err != nil || profile != "only-board" || len(controls) != 1 {
		t.Fatalf("single profile: %q %v %v", profile, controls, err)
	}

	// (3) unknown profile on a multi-profile connector is an error
	if _, _, err := s.controlsForSource(config.Config{},
		config.SourceConfig{ID: "f", Type: "testfake", Profile: "nope"}); err == nil {
		t.Error("unknown profile should fail")
	}
	// ... and so is a source with no profile and no matching device name.
	if _, _, err := s.controlsForSource(config.Config{},
		config.SourceConfig{ID: "f", Type: "testfake"}); err == nil {
		t.Error("unresolvable source should fail")
	}
}

func TestControlsForSourceUnknownType(t *testing.T) {
	s := newTestServer()
	if _, _, err := s.controlsForSource(config.Config{}, config.SourceConfig{ID: "x", Type: "nope"}); err == nil {
		t.Error("unknown source type should fail")
	}
}

func intp(v int) *int { return &v }

// newTestServer is a Server with an (empty) live conductor for the fallback
// path of controlsForSource.
func newTestServer() *Server {
	return &Server{cond: core.NewConductor(config.Default(), nil)}
}

// /api/config/warnings surfaces dangling references without blocking writes.
func TestConfigWarningsHandler(t *testing.T) {
	cfg := config.Default()
	cfg.Targets = []config.TargetConfig{{ID: "ma3", Type: "osc"}}
	for i := 0; i < 3; i++ {
		cfg.Bindings = append(cfg.Bindings, config.Binding{
			Source: "gone", Control: fmt.Sprintf("pad-a-0-%d", i), Trigger: config.TriggerPressed,
			Target: "ma3", Action: config.ActionConfig{Type: config.ActionCommand, Address: "/cmd", Command: "Go"},
		})
	}
	s := newTestServer()
	s.cfgFile = &config.File{}
	s.cfgFile.Set(cfg)

	rec := httptest.NewRecorder()
	s.handleConfigWarnings(rec, httptest.NewRequest(http.MethodGet, "/api/config/warnings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var body struct {
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (body %s)", err, rec.Body)
	}
	if len(body.Warnings) != 1 {
		t.Fatalf("want 1 grouped warning, got %v", body.Warnings)
	}
	if !strings.Contains(body.Warnings[0], `missing source "gone"`) {
		t.Errorf("warning = %q", body.Warnings[0])
	}
}

// A healthy config reports an empty array (not null) so the UI can map over it.
func TestConfigWarningsHandlerEmpty(t *testing.T) {
	s := newTestServer()
	s.cfgFile = &config.File{}
	s.cfgFile.Set(config.Default())

	rec := httptest.NewRecorder()
	s.handleConfigWarnings(rec, httptest.NewRequest(http.MethodGet, "/api/config/warnings", nil))
	if got := strings.TrimSpace(rec.Body.String()); !strings.Contains(got, `"warnings":[]`) {
		t.Errorf("empty warnings should serialize as []: %s", got)
	}
}
