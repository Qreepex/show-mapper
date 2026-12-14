package config

import (
	"strings"
	"testing"
)

// Pages are part of the generic source model: declared on the source, matched
// by binding.page, switched by a target-less `type: page` action.
func TestPagesValidation(t *testing.T) {
	base := `
version: 1
sources:
  - id: pad
    type: gamepad
    pages: [main, fx]
targets: []
bindings: []
`
	cfg, err := Parse([]byte(base))
	if err != nil {
		t.Fatalf("valid pages rejected: %v", err)
	}
	if got := strings.Join(cfg.Sources[0].Pages, ","); got != "main,fx" {
		t.Errorf("pages = %q, want main,fx (order preserved)", got)
	}

	// Invalid page ids (must match the id rule, like instance ids).
	badID := strings.Replace(base, "pages: [main, fx]", "pages: [Main, fx]", 1)
	if _, err := Parse([]byte(badID)); err == nil || !strings.Contains(err.Error(), "page") {
		t.Errorf("expected page id error, got %v", err)
	}

	// Duplicates are ambiguous (which page wins?) and rejected.
	dup := strings.Replace(base, "pages: [main, fx]", "pages: [main, fx, main]", 1)
	if _, err := Parse([]byte(dup)); err == nil || !strings.Contains(err.Error(), "duplicate page") {
		t.Errorf("expected duplicate page error, got %v", err)
	}
}

// A page-switch action is conductor-local: it must validate without a target.
func TestPageActionNeedsNoTarget(t *testing.T) {
	cfg, err := Parse([]byte(`
version: 1
sources:
  - id: pad
    type: gamepad
    pages: [main, fx]
bindings:
  - source: pad
    control: btn-rb
    trigger: pressed
    action: { type: page, pageDelta: 1 }
`))
	if err != nil {
		t.Fatalf("target-less page action rejected: %v", err)
	}
	if cfg.Bindings[0].Action.Type != ActionPage {
		t.Errorf("action type = %q", cfg.Bindings[0].Action.Type)
	}

	// A page action must say where to go.
	if _, err := Parse([]byte(`
version: 1
sources:
  - id: pad
    type: gamepad
    pages: [main, fx]
bindings:
  - source: pad
    control: btn-rb
    trigger: pressed
    action: { type: page }
`)); err == nil {
		t.Error("page action without page/pageDelta must be rejected")
	}

	// pageDelta is limited to -1/0/1 (use `page` for absolute jumps).
	if _, err := Parse([]byte(`
version: 1
sources:
  - id: pad
    type: gamepad
bindings:
  - source: pad
    control: btn-rb
    trigger: pressed
    action: { type: page, pageDelta: 5 }
`)); err == nil || !strings.Contains(err.Error(), "pageDelta") {
		t.Errorf("expected pageDelta range error, got %v", err)
	}
}

// Threshold is only meaningful for the threshold trigger, with sane bounds.
func TestThresholdValidation(t *testing.T) {
	ok := `
version: 1
sources:
  - id: pad
    type: gamepad
targets:
  - id: t
    type: osc
bindings:
  - source: pad
    control: axis-rt
    trigger: threshold
    target: t
    threshold: { level: 0.6, hysteresis: 0.1 }
    action: { type: command, address: /cmd, command: x }
`
	cfg, err := Parse([]byte(ok))
	if err != nil {
		t.Fatalf("valid threshold rejected: %v", err)
	}
	if cfg.Bindings[0].Threshold == nil || cfg.Bindings[0].Threshold.Level != 0.6 {
		t.Errorf("threshold not parsed: %+v", cfg.Bindings[0].Threshold)
	}

	// Defaults are applied so a bare `trigger: threshold` just works.
	cfg, err = Parse([]byte(`
version: 1
sources:
  - id: pad
    type: gamepad
targets:
  - id: t
    type: osc
bindings:
  - source: pad
    control: axis-rt
    trigger: threshold
    target: t
    action: { type: command, address: /cmd, command: x }
`))
	if err != nil {
		t.Fatalf("bare threshold rejected: %v", err)
	}
	if th := cfg.Bindings[0].Threshold; th == nil || th.LevelOrDefault() != 0.5 || th.HysteresisOrDefault() != 0.05 {
		t.Errorf("threshold defaults = %+v", cfg.Bindings[0].Threshold)
	}

	// On a non-analog trigger a threshold is a config mistake.
	if _, err := Parse([]byte(strings.Replace(ok, "trigger: threshold", "trigger: pressed", 1))); err == nil ||
		!strings.Contains(err.Error(), "threshold is only valid") {
		t.Errorf("expected threshold/trigger mismatch error, got %v", err)
	}

	// Out-of-range level.
	if _, err := Parse([]byte(strings.Replace(ok, "level: 0.6", "level: 1.6", 1))); err == nil ||
		!strings.Contains(err.Error(), "between 0 and 1") {
		t.Errorf("expected level range error, got %v", err)
	}
}

// requires entries must be real control ids (non-empty).
func TestRequiresValidation(t *testing.T) {
	ok := `
version: 1
sources:
  - id: pad
    type: gamepad
targets:
  - id: t
    type: osc
bindings:
  - source: pad
    control: btn-a
    trigger: pressed
    target: t
    requires: [btn-lb, axis-rt]
    action: { type: command, address: /cmd, command: x }
`
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatalf("valid requires rejected: %v", err)
	}

	bad := strings.Replace(ok, "requires: [btn-lb, axis-rt]", "requires: [btn-lb, \"\"]", 1)
	if _, err := Parse([]byte(bad)); err == nil || !strings.Contains(err.Error(), "empty control ids") {
		t.Errorf("expected empty requires error, got %v", err)
	}
}

// Binding identity must distinguish page-limited and conditional variants of
// the same control/trigger - otherwise they collide as duplicate keys.
func TestBindingKeySpecificity(t *testing.T) {
	plain := Binding{Source: "pad", Control: "btn-a", Trigger: TriggerPressed}
	onPage := plain
	onPage.Page = "fx"
	withReq := plain
	withReq.Requires = []string{"btn-lb"}
	withReq2 := plain
	withReq2.Requires = []string{"btn-lb", "btn-rb"}

	keys := map[string]bool{}
	for _, b := range []Binding{plain, onPage, withReq, withReq2} {
		if keys[b.Key()] {
			t.Errorf("duplicate key %q", b.Key())
		}
		keys[b.Key()] = true
	}
	// All share the same KeyOf (overlap detection for the UI).
	for _, b := range []Binding{plain, onPage, withReq} {
		if b.KeyOf() != plain.KeyOf() {
			t.Errorf("KeyOf mismatch: %q vs %q", b.KeyOf(), plain.KeyOf())
		}
	}
	if !onPage.Specific() || !withReq.Specific() || plain.Specific() {
		t.Error("Specific() must only be true for page/requires bindings")
	}
}

// Warnings flag bindings that can never fire (undeclared page), so silent
// no-ops are visible before the show.
func TestPageWarnings(t *testing.T) {
	cfg := Config{
		Version: 1,
		HTTP:    HTTPConfig{Listen: "127.0.0.1:8484"},
		Sources: []SourceConfig{{ID: "pad", Type: "gamepad", Pages: []string{"main"}}},
		Bindings: []Binding{
			{Source: "pad", Control: "btn-a", Trigger: TriggerPressed, Page: "ghost",
				Target: "t", Action: ActionConfig{Type: ActionCommand, Address: "/cmd", Command: "x"}},
			{Source: "pad", Control: "btn-b", Trigger: TriggerPressed,
				Action: ActionConfig{Type: ActionPage, Page: "nowhere"}},
		},
	}
	warns := strings.Join(cfg.Warnings(), "\n")
	if !strings.Contains(warns, `"ghost"`) {
		t.Errorf("expected warning for undeclared page-limited binding, got:\n%s", warns)
	}
	if !strings.Contains(warns, `"nowhere"`) {
		t.Errorf("expected warning for page-switch to undeclared page, got:\n%s", warns)
	}
}
