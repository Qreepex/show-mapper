package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse([]byte(minimalYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.HTTP.Listen != "127.0.0.1:8484" {
		t.Errorf("default listen not applied: %q", cfg.HTTP.Listen)
	}
	if got := cfg.Bindings[0].Mode; got != ModeMomentary {
		t.Errorf("default mode = %q, want momentary", got)
	}
	if got := cfg.Bindings[0].Action.ValueType; got != ValueTypeInt {
		t.Errorf("default valueType = %q, want int", got)
	}
}

func TestValidateDuplicateIDs(t *testing.T) {
	bad := strings.Replace(minimalYAML,
		"sources:\n  - id: wing\n    type: midi",
		"sources:\n  - id: wing\n    type: midi\n  - id: wing\n    type: midi",
		1)
	if bad == minimalYAML {
		t.Fatal("test setup failed: replacement did not apply")
	}
	_, err := Parse([]byte(bad))
	if err == nil || !strings.Contains(err.Error(), "duplicate source id") {
		t.Fatalf("expected duplicate source id error, got %v", err)
	}
}

func TestValidateBindingRules(t *testing.T) {
	bad := strings.Replace(minimalYAML, "address: /cmd", "address: cmd", 1)
	if _, err := Parse([]byte(bad)); err == nil {
		t.Fatal("expected error for address not starting with /")
	}

	badTrigger := strings.Replace(minimalYAML, "trigger: pressed", "trigger: yeeted", 1)
	if _, err := Parse([]byte(badTrigger)); err == nil {
		t.Fatal("expected error for invalid trigger")
	}

	missingCmd := strings.Replace(minimalYAML, "command: Go+ Page 1.201", "", 1)
	if _, err := Parse([]byte(missingCmd)); err == nil {
		t.Fatal("expected error for command action without command")
	}
}

func TestValidateCustomProfile(t *testing.T) {
	good := minimalYAML + profileYAML
	if _, err := Parse([]byte(good)); err != nil {
		t.Fatalf("custom profile rejected: %v", err)
	}

	bad := strings.Replace(good, "note: 36", "note: 200", 1)
	if _, err := Parse([]byte(bad)); err == nil {
		t.Fatal("expected MIDI range error for note 200")
	}

	badBoth := strings.Replace(good, "note: 36", "note: 36\n        cc: 5", 1)
	if _, err := Parse([]byte(badBoth)); err == nil {
		t.Fatal("expected error when both note+cc set")
	}
}

func TestAutoCreate(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "show-mapper.yaml")
	f, err := CreateDefault(p)
	if err != nil {
		t.Fatalf("CreateDefault: %v", err)
	}
	if f.Path != p || f.Get().HTTP.Listen == "" {
		t.Fatalf("bad File: %+v", f)
	}
	back, err := LoadPath(p)
	if err != nil {
		t.Fatalf("LoadPath(created): %v", err)
	}
	if back.Get().HTTP.Listen != "127.0.0.1:8484" {
		t.Errorf("defaults lost: %+v", back.Get().HTTP)
	}

	// Setenv drives the SHOWMAPPER_CONFIG branch of PreferredCreatePath
	t.Setenv("SHOWMAPPER_CONFIG", p)
	if got := PreferredCreatePath(); got != p {
		t.Errorf("PreferredCreatePath = %q, want %q", got, p)
	}
}

func TestLoadErrNotFound(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SHOWMAPPER_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
	_, err := Load()
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestIDRule(t *testing.T) {
	for _, ok := range []string{"ma3", "wing-left", "apc-mini-mk2", "a"} {
		if !idRule.MatchString(ok) {
			t.Errorf("id %q should be valid", ok)
		}
	}
	for _, bad := range []string{"MA3", "wing_left", "-x", "", "a b"} {
		if idRule.MatchString(bad) {
			t.Errorf("id %q should be invalid", bad)
		}
	}
}

const minimalYAML = `
version: 1
sources:
  - id: wing
    type: midi
    profile: apc-mini-mk2
targets:
  - id: ma3
    type: osc
    options:
      host: 192.168.1.100
bindings:
  - source: wing
    control: pad-0-0
    trigger: pressed
    target: ma3
    action:
      type: command
      address: /cmd
      command: Go+ Page 1.201
`

const profileYAML = `
profiles:
  - id: my-board
    type: midi
    name: My Custom Board
    match: ["MYBOARD"]
    led: { style: onOff }
    controls:
      - { id: pad-1, kind: pad, label: "Pad 1", note: 36, hasLED: true }
      - { id: fader-1, kind: fader, label: "Fader 1", cc: 1 }
`

// A binding pointing at a renamed/deleted instance must NOT make the config
// unsavable: an in-progress edit has to be storable, otherwise the UI is stuck
// (the reported bug: 16 preconfigured bindings + a renamed source).
func TestValidateToleratesDanglingReferences(t *testing.T) {
	yaml := `
version: 1
sources:
  - id: pad
    type: midi
targets:
  - id: ma3
    type: osc
    options: { host: 192.168.1.100 }
bindings:
  - source: mpd
    control: pad-a-0-0
    trigger: pressed
    target: ma3
    action: { type: command, address: /cmd, command: Go }
  - source: pad
    control: pad-a-0-1
    trigger: pressed
    target: gone
    action: { type: command, address: /cmd, command: Go }
`
	cfg, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("dangling references must not be fatal: %v", err)
	}
	warns := cfg.Warnings()
	if len(warns) != 2 {
		t.Fatalf("want 2 warnings, got %d: %v", len(warns), warns)
	}
	joined := strings.Join(warns, "\n")
	for _, want := range []string{`missing source "mpd"`, `missing target "gone"`, "1 binding(s)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q: %v", want, warns)
		}
	}
}

// One warning line per missing id, counting the affected bindings (a
// preconfigured mapping adds a whole block at once).
func TestWarningsGroupByIDs(t *testing.T) {
	c := Config{
		HTTP:    HTTPConfig{Listen: "127.0.0.1:8484"},
		Targets: []TargetConfig{{ID: "ma3", Type: "osc"}},
	}
	for i := 0; i < 16; i++ {
		c.Bindings = append(c.Bindings, Binding{
			Source: "mpd", Control: fmt.Sprintf("pad-a-0-%d", i), Trigger: TriggerPressed, Target: "ma3",
			Action: ActionConfig{Type: ActionCommand, Address: "/cmd", Command: "Go"},
		})
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	warns := c.Warnings()
	if len(warns) != 1 {
		t.Fatalf("want 1 grouped warning, got %d: %v", len(warns), warns)
	}
	if !strings.Contains(warns[0], "16 binding(s)") {
		t.Errorf("warning should count 16 bindings: %q", warns[0])
	}
}

// Missing (empty) source/target is still a hard structural error.
func TestValidateEmptyReferencesAreErrors(t *testing.T) {
	c := Config{
		HTTP: HTTPConfig{Listen: "127.0.0.1:8484"},
		Bindings: []Binding{{
			Control: "pad-0-0", Trigger: TriggerPressed,
			Action: ActionConfig{Type: ActionCommand, Address: "/cmd", Command: "Go"},
		}},
	}
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "source is required") {
		t.Fatalf("expected missing source error, got %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "target is required") {
		t.Fatalf("expected missing target error, got %v", err)
	}
}

func TestWarningsEmptyForHealthyConfig(t *testing.T) {
	cfg, err := Parse([]byte(minimalYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if warns := cfg.Warnings(); len(warns) != 0 {
		t.Errorf("healthy config has warnings: %v", warns)
	}
}
