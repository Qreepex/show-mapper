package core

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Qreepex/show-mapper/internal/config"
)

// ---------------------------------------------------------------------------
// Binding templates ("preconfigured mappings"): authoring-time helpers that
// turn a board layout plus a target into a ready-made set of bindings.
//
// They are pure sugar, exactly like action presets: a template expands
// server-side into plain config.Binding values that the user then edits/saves
// as usual. Like presets, templates are provided by helper modules
// (internal/helpers/<name>) so core stays free of console vocabulary; the
// control selection is expressed in generic terms (control kind + ID prefix),
// which makes one template usable for every board profile of that source type.
// ---------------------------------------------------------------------------

// BindingTemplate describes one preconfigured mapping for the UI.
type BindingTemplate struct {
	ID     string `json:"id"`     // namespaced, e.g. "gma3.surface"
	Source string `json:"source"` // providing module, e.g. "gma3"
	Label  string `json:"label"`
	Help   string `json:"help,omitempty"`
	// SourceTypes scopes the template to source connector types (e.g. ["midi"]);
	// empty = any source type.
	SourceTypes []string `json:"sourceTypes,omitempty"`
	// SourceProfiles scopes it to specific board profiles; empty = any profile
	// with matching controls.
	SourceProfiles []string `json:"sourceProfiles,omitempty"`
	// TargetTypes scopes it to target connector types (e.g. ["gma3"]).
	TargetTypes []string `json:"targetTypes,omitempty"`
	// Priority orders the templates offered in the UI (higher first, then by
	// ID) - so the most idiomatic mapping is preselected.
	Priority int `json:"priority,omitempty"`
	// Fields are user-editable parameters referenced from entry params as
	// {name} (plus {n} = 1-based control index and {i} = 0-based).
	Fields  []FieldSpec            `json:"fields"`
	Entries []BindingTemplateEntry `json:"entries"`
}

// BindingTemplateEntry generates one binding per selected control.
type BindingTemplateEntry struct {
	// Kinds selects controls by kind (empty = any kind).
	Kinds []ControlKind `json:"kinds,omitempty"`
	// ControlPrefix further narrows the selection, e.g. "pad-a" or "fader-".
	ControlPrefix string `json:"controlPrefix,omitempty"`
	// ExcludeIDs drops specific controls (e.g. "fader-master", which is not
	// part of the channel fader bank and must not consume an executor slot).
	ExcludeIDs []string `json:"excludeIds,omitempty"`
	// Limit caps how many controls this entry consumes (0 = all).
	Limit int `json:"limit,omitempty"`
	// LimitField, if set, reads the limit from that template field instead
	// (lets the user decide how many pads become executors).
	LimitField string `json:"limitField,omitempty"`

	Trigger string            `json:"trigger"` // pressed | released | hold | value
	Mode    string            `json:"mode"`    // momentary | toggle
	HoldMs  int               `json:"holdMs,omitempty"`
	Label   string            `json:"label,omitempty"` // human note for the UI preview
	LED     *config.LEDConfig `json:"led,omitempty"`

	// Preset action (helper-module preset id + params, resolved at dispatch).
	Preset string            `json:"preset,omitempty"`
	Params map[string]string `json:"params,omitempty"`

	// Raw action (used when Preset is empty).
	ActionType string      `json:"actionType,omitempty"` // command | value | fader
	Address    string      `json:"address,omitempty"`
	Command    string      `json:"command,omitempty"`
	ValueType  string      `json:"valueType,omitempty"`
	Range      *[2]float64 `json:"range,omitempty"`
}

type templateEntry struct {
	info BindingTemplate
}

// bindTemplateEntry is the API-facing variant of an entry. tygo cannot express
// *[2]float64, so the range is flattened to a two-element slice here.
type bindTemplateEntry struct {
	Kinds         []ControlKind     `json:"kinds,omitempty"`
	ControlPrefix string            `json:"controlPrefix,omitempty"`
	ExcludeIDs    []string          `json:"excludeIds,omitempty"`
	Limit         int               `json:"limit,omitempty"`
	LimitField    string            `json:"limitField,omitempty"`
	Trigger       string            `json:"trigger"`
	Mode          string            `json:"mode"`
	HoldMs        int               `json:"holdMs,omitempty"`
	Label         string            `json:"label,omitempty"`
	LED           *config.LEDConfig `json:"led,omitempty"`
	Preset        string            `json:"preset,omitempty"`
	Params        map[string]string `json:"params,omitempty"`
	ActionType    string            `json:"actionType,omitempty"`
	Address       string            `json:"address,omitempty"`
	Command       string            `json:"command,omitempty"`
	ValueType     string            `json:"valueType,omitempty"`
	Range         []float64         `json:"range,omitempty"` // [min, max]
}

// bindTemplate is the API-facing variant of a template.
type bindTemplate struct {
	ID             string              `json:"id"`
	Source         string              `json:"source"`
	Label          string              `json:"label"`
	Help           string              `json:"help,omitempty"`
	SourceTypes    []string            `json:"sourceTypes,omitempty"`
	SourceProfiles []string            `json:"sourceProfiles,omitempty"`
	TargetTypes    []string            `json:"targetTypes,omitempty"`
	Priority       int                 `json:"priority,omitempty"`
	Fields         []FieldSpec         `json:"fields"`
	Entries        []bindTemplateEntry `json:"entries"`
}

var (
	templateMu sync.RWMutex
	templates  = map[string]templateEntry{}
)

// RegisterBindingTemplate is called from init() of helper modules.
func RegisterBindingTemplate(tpl BindingTemplate) {
	templateMu.Lock()
	defer templateMu.Unlock()
	if tpl.ID == "" {
		panic("core: binding template without id")
	}
	if _, dup := templates[tpl.ID]; dup {
		panic("core: duplicate binding template " + tpl.ID)
	}
	templates[tpl.ID] = templateEntry{info: tpl}
}

// BindingTemplateInfos lists all templates (sorted by ID) for /api/meta.
func BindingTemplateInfos() []BindingTemplate {
	templateMu.RLock()
	defer templateMu.RUnlock()
	out := make([]BindingTemplate, 0, len(templates))
	for _, e := range templates {
		out = append(out, e.info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// BindingTemplateWireInfos lists all templates in their API shape.
func BindingTemplateWireInfos() []bindTemplate {
	infos := BindingTemplateInfos()
	out := make([]bindTemplate, 0, len(infos))
	for _, t := range infos {
		w := bindTemplate{
			ID: t.ID, Source: t.Source, Label: t.Label, Help: t.Help,
			SourceTypes: t.SourceTypes, SourceProfiles: t.SourceProfiles,
			TargetTypes: t.TargetTypes, Priority: t.Priority, Fields: t.Fields,
			Entries: make([]bindTemplateEntry, 0, len(t.Entries)),
		}
		for _, e := range t.Entries {
			we := bindTemplateEntry{
				Kinds: e.Kinds, ControlPrefix: e.ControlPrefix, ExcludeIDs: e.ExcludeIDs,
				Limit: e.Limit, LimitField: e.LimitField,
				Trigger: e.Trigger, Mode: e.Mode, HoldMs: e.HoldMs, Label: e.Label,
				LED: e.LED, Preset: e.Preset, Params: e.Params,
				ActionType: e.ActionType, Address: e.Address, Command: e.Command,
				ValueType: e.ValueType,
			}
			if e.Range != nil {
				we.Range = []float64{e.Range[0], e.Range[1]}
			}
			w.Entries = append(w.Entries, we)
		}
		out = append(out, w)
	}
	return out
}

// BindingTemplateByID returns one template.
func BindingTemplateByID(id string) (BindingTemplate, bool) {
	templateMu.RLock()
	defer templateMu.RUnlock()
	e, ok := templates[id]
	return e.info, ok
}

// TemplateExpandContext is everything expansion needs from the caller.
type TemplateExpandContext struct {
	Source     string            // source instance id (bindings reference it)
	Target     string            // target instance id
	TargetType string            // e.g. "gma3"
	Profile    string            // resolved profile id (informational)
	Controls   []Control         // the source's control inventory, in order
	Params     map[string]string // user-filled template fields
}

// ExpandBindingTemplate builds the bindings a template produces for one
// source/target pair. Existing bindings are not considered here (the UI
// de-duplicates against the draft config).
func ExpandBindingTemplate(id string, ctx TemplateExpandContext) ([]config.Binding, error) {
	tpl, ok := BindingTemplateByID(id)
	if !ok {
		return nil, fmt.Errorf("unknown binding template %q", id)
	}
	if ctx.Source == "" || ctx.Target == "" {
		return nil, fmt.Errorf("binding template %q: source and target are required", id)
	}
	if len(ctx.Controls) == 0 {
		return nil, fmt.Errorf("binding template %q: source has no known controls (pick a board profile)", id)
	}
	if len(tpl.SourceProfiles) > 0 && !containsString(tpl.SourceProfiles, ctx.Profile) {
		return nil, fmt.Errorf("binding template %q is not available for board profile %q (it supports %s)",
			id, ctx.Profile, strings.Join(tpl.SourceProfiles, ", "))
	}
	if len(tpl.TargetTypes) > 0 && !containsString(tpl.TargetTypes, ctx.TargetType) {
		return nil, fmt.Errorf("binding template %q is not available for target type %q (it supports %s)",
			id, ctx.TargetType, strings.Join(tpl.TargetTypes, ", "))
	}

	params := map[string]string{}
	for _, f := range tpl.Fields {
		params[f.Name] = fmt.Sprint(f.Default)
	}
	for k, v := range ctx.Params {
		params[k] = v
	}

	out := []config.Binding{}
	for _, e := range tpl.Entries {
		selected := selectControls(ctx.Controls, e, params)
		for i, c := range selected {
			b := config.Binding{
				Source:  ctx.Source,
				Control: c.ID,
				Trigger: e.Trigger,
				Mode:    e.Mode,
				Target:  ctx.Target,
			}
			if b.Trigger == "" {
				b.Trigger = config.TriggerPressed
			}
			if e.HoldMs > 0 {
				b.HoldMs = e.HoldMs
			}
			if e.LED != nil {
				led := *e.LED
				b.LED = &led
			}
			b.Action = expandAction(e, params, i)
			out = append(out, b)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("binding template %q matches none of the source's controls (profile %q)", id, ctx.Profile)
	}
	return out, nil
}

// selectControls filters the inventory by kind + ID prefix and applies Limit.
func selectControls(controls []Control, e BindingTemplateEntry, params map[string]string) []Control {
	limit := e.Limit
	if e.LimitField != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(params[e.LimitField])); err == nil {
			limit = v
		}
	}
	out := []Control{}
	for _, c := range controls {
		if len(e.Kinds) > 0 && !containsKind(e.Kinds, c.Kind) {
			continue
		}
		if e.ControlPrefix != "" && !strings.HasPrefix(c.ID, e.ControlPrefix) {
			continue
		}
		if containsString(e.ExcludeIDs, c.ID) {
			continue
		}
		out = append(out, c)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func containsKind(list []ControlKind, k ControlKind) bool {
	for _, v := range list {
		if v == k {
			return true
		}
	}
	return false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// expandAction renders an entry's action template for control index i.
func expandAction(e BindingTemplateEntry, params map[string]string, i int) config.ActionConfig {
	sub := func(s string) string { return substitute(s, params, i) }
	if e.Preset != "" {
		p := map[string]any{}
		for k, v := range e.Params {
			p[k] = sub(v)
		}
		return config.ActionConfig{
			Type:      config.ActionTypePreset,
			Preset:    e.Preset,
			Params:    p,
			ValueType: config.ValueTypeInt,
		}
	}
	at := config.ActionCommand
	if e.ActionType != "" {
		at = e.ActionType
	}
	ac := config.ActionConfig{
		Type:      at,
		Address:   sub(e.Address),
		Command:   sub(e.Command),
		ValueType: sub(e.ValueType),
	}
	if ac.Address == "" {
		ac.Address = "/cmd"
	}
	if e.Range != nil {
		r := *e.Range
		ac.Range = &r
	}
	return ac
}

// substitute replaces the placeholders of an action template:
//
//	{n}         1-based control index
//	{i}         0-based control index
//	{field}     a template field value
//	{field+}    field value + index × ("step" field value, default 1)
//
// Substitution is single-pass, so substituted text is never re-scanned.
func substitute(s string, params map[string]string, i int) string {
	if !strings.Contains(s, "{") {
		return s
	}
	step := 1
	if v, err := strconv.Atoi(strings.TrimSpace(params["step"])); err == nil {
		step = v
	}
	var b strings.Builder
	for {
		open := strings.IndexByte(s, '{')
		if open < 0 {
			b.WriteString(s)
			break
		}
		end := strings.IndexByte(s[open:], '}')
		if end < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:open])
		key := s[open+1 : open+end]
		s = s[open+end+1:]
		switch key {
		case "n":
			b.WriteString(strconv.Itoa(i + 1))
		case "i":
			b.WriteString(strconv.Itoa(i))
		default:
			if base, ok := strings.CutSuffix(key, "+"); ok {
				start, err := strconv.Atoi(strings.TrimSpace(params[base]))
				if err != nil {
					// Not numeric: leave the placeholder visible instead of
					// silently generating wrong addresses.
					b.WriteString("{" + key + "}")
					continue
				}
				b.WriteString(strconv.Itoa(start + i*step))
				continue
			}
			if v, ok := params[key]; ok {
				b.WriteString(v)
			} else {
				b.WriteString("{" + key + "}") // leave unknown placeholders visible
			}
		}
	}
	return b.String()
}
