package core

import (
	"testing"

	"github.com/Qreepex/show-mapper/internal/config"
)

func init() {
	// Unscoped template: every pad becomes a toggling preset with counting
	// executors (exercises the {field+} placeholder).
	RegisterBindingTemplate(BindingTemplate{
		ID: "test.pads", Source: "test", Label: "pads",
		Fields: []FieldSpec{
			{Name: "page", Default: "1"},
			{Name: "executor", Default: 201},
			{Name: "step", Default: 1},
		},
		Entries: []BindingTemplateEntry{{
			Kinds: []ControlKind{ControlPad}, Trigger: config.TriggerPressed, Mode: config.ModeToggle,
			Preset: "test.key",
			Params: map[string]string{"page": "{page}", "executor": "{executor+}"},
			LED:    &config.LEDConfig{Color: "green"},
		}},
	})

	// Scoped template: only valid for a specific board profile + target type.
	RegisterBindingTemplate(BindingTemplate{
		ID: "test.scoped", Source: "test", Label: "scoped",
		SourceProfiles: []string{"akai-mpd32"},
		TargetTypes:    []string{"gma3"},
		Entries:        []BindingTemplateEntry{{Kinds: []ControlKind{ControlPad}, Trigger: config.TriggerPressed}},
	})
}

func TestExpandBindingTemplate(t *testing.T) {
	controls := []Control{
		{ID: "pad-0-0", Kind: ControlPad},
		{ID: "pad-0-1", Kind: ControlPad},
		{ID: "fader-1", Kind: ControlFader},
		{ID: "knob-1", Kind: ControlEncoder},
	}
	bs, err := ExpandBindingTemplate("test.pads", TemplateExpandContext{
		Source: "board", Target: "ma3", TargetType: "gma3", Profile: "p", Controls: controls,
		Params: map[string]string{"page": "4", "executor": "201", "step": "10"},
	})
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if len(bs) != 2 {
		t.Fatalf("want 2 pad bindings, got %d", len(bs))
	}
	if got := bs[0].Action.Params["executor"]; got != "201" {
		t.Errorf("first executor = %v, want 201", got)
	}
	if got := bs[1].Action.Params["executor"]; got != "211" {
		t.Errorf("second executor = %v, want 211 (step 10)", got)
	}
	if got := bs[0].Action.Params["page"]; got != "4" {
		t.Errorf("page = %v, want 4", got)
	}
	if bs[0].Source != "board" || bs[0].Target != "ma3" || bs[0].Control != "pad-0-0" {
		t.Errorf("binding identity wrong: %+v", bs[0])
	}
	if bs[0].Mode != config.ModeToggle || bs[0].Trigger != config.TriggerPressed {
		t.Errorf("behavior wrong: %+v", bs[0])
	}
	if bs[0].LED == nil || bs[0].LED.Color != "green" {
		t.Errorf("led not copied: %+v", bs[0].LED)
	}
	// Bindings must be independent values (no shared LED pointer).
	if bs[0].LED == bs[1].LED {
		t.Error("LED pointer shared between generated bindings")
	}
}

func TestExpandBindingTemplateErrors(t *testing.T) {
	controls := []Control{{ID: "pad-0-0", Kind: ControlPad}}
	if _, err := ExpandBindingTemplate("nope", TemplateExpandContext{Source: "s", Target: "t"}); err == nil {
		t.Error("unknown template should fail")
	}
	if _, err := ExpandBindingTemplate("test.pads", TemplateExpandContext{Source: "s", Target: "t"}); err == nil {
		t.Error("empty control list should fail")
	}
	if _, err := ExpandBindingTemplate("test.pads", TemplateExpandContext{
		Source: "", Target: "t", Controls: controls,
	}); err == nil {
		t.Error("missing source should fail")
	}
	if _, err := ExpandBindingTemplate("test.pads", TemplateExpandContext{
		Source: "s", Target: "t", Controls: []Control{{ID: "fader-1", Kind: ControlFader}},
	}); err == nil {
		t.Error("no matching controls should fail")
	}
}

func TestExpandBindingTemplateScoping(t *testing.T) {
	controls := []Control{{ID: "pad-a-0-0", Kind: ControlPad}}
	if _, err := ExpandBindingTemplate("test.scoped", TemplateExpandContext{
		Source: "s", Target: "t", TargetType: "gma3", Profile: "akai-mpd32", Controls: controls,
	}); err != nil {
		t.Fatalf("matching scope should expand: %v", err)
	}
	if _, err := ExpandBindingTemplate("test.scoped", TemplateExpandContext{
		Source: "s", Target: "t", TargetType: "gma3", Profile: "apc-mini-mk2", Controls: controls,
	}); err == nil {
		t.Error("foreign board profile should be rejected")
	}
	if _, err := ExpandBindingTemplate("test.scoped", TemplateExpandContext{
		Source: "s", Target: "t", TargetType: "osc", Profile: "akai-mpd32", Controls: controls,
	}); err == nil {
		t.Error("foreign target type should be rejected")
	}
}

func TestExpandBindingTemplateLimitField(t *testing.T) {
	controls := []Control{}
	for i := 0; i < 5; i++ {
		controls = append(controls, Control{ID: "pad-" + string(rune('a'+i)), Kind: ControlPad})
	}
	RegisterBindingTemplate(BindingTemplate{
		ID: "test.limit", Source: "test", Label: "limit",
		Fields: []FieldSpec{{Name: "count", Default: 2}},
		Entries: []BindingTemplateEntry{{
			Kinds: []ControlKind{ControlPad}, Trigger: config.TriggerPressed, LimitField: "count",
		}},
	})
	ctx := TemplateExpandContext{Source: "s", Target: "t", Profile: "p", Controls: controls}

	bs, err := ExpandBindingTemplate("test.limit", ctx)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if len(bs) != 2 {
		t.Errorf("default count → %d bindings, want 2", len(bs))
	}

	ctx.Params = map[string]string{"count": "0"}
	bs, err = ExpandBindingTemplate("test.limit", ctx)
	if err != nil {
		t.Fatalf("expand (count 0): %v", err)
	}
	if len(bs) != 5 {
		t.Errorf("count 0 → %d bindings, want all 5", len(bs))
	}
}

func TestSubstitute(t *testing.T) {
	p := map[string]string{"page": "1", "executor": "201", "step": "5"}
	cases := []struct {
		in   string
		idx  int
		want string
	}{
		{"fixed", 0, "fixed"},
		{"/Page{page}/Key{n}", 2, "/Page1/Key3"},
		{"{i}", 4, "4"},
		{"{executor+}", 3, "216"}, // 201 + 3*5
		{"{step+}", 1, "10"},      // step counts up with itself (5 + 1*5)
		{"{missing}", 0, "{missing}"},
		{"{missing+}", 0, "{missing+}"},
	}
	for _, c := range cases {
		if got := substitute(c.in, p, c.idx); got != c.want {
			t.Errorf("substitute(%q,%d) = %q, want %q", c.in, c.idx, got, c.want)
		}
	}
}
