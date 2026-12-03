package core

import (
	"fmt"
	"log/slog"
	"math"

	"github.com/Qreepex/show-mapper/internal/config"
)

// This file resolves config.Bindings into concrete Actions.
// It lives in core (not in config) because the Action type lives here and
// config may not import core (import cycle). All trigger/mode *matching*
// happens in conductor.go; these helpers only resolve payloads.

// PressAction resolves the payload for a "press" (or hold-fire, toggle-on).
// ok == false means "configured to do nothing".
func pressAction(b config.Binding) (Action, bool) {
	if b.Action.Type == config.ActionTypePreset {
		b2, err := resolvePreset(b)
		if err != nil {
			slog.Warn("preset resolve failed", "binding", b.Key(), "preset", b.Action.Preset, "err", err)
			return Action{}, false
		}
		return pressAction(b2)
	}
	base := Action{BindingID: b.Key(), TargetID: b.Target, Kind: ActionKind(b.Action.Type), Address: b.Action.Address}
	switch b.Action.Type {
	case config.ActionCommand:
		if b.Action.Command == "" {
			return Action{}, false
		}
		base.Args = []any{b.Action.Command}
		return base, true
	case config.ActionValue:
		if b.Action.PressValue == nil {
			return Action{}, false
		}
		base.Args = []any{numericArg(*b.Action.PressValue, b.Action.ValueType)}
		return base, true
	}
	// fader bindings react to "value" triggers only
	return Action{}, false
}

// ReleaseAction resolves the payload for a "release" (toggle-off / momentary
// pair side / released-trigger edge).
//
// For a "pressed" binding the release edge is the *second half of the same
// gesture*, so it must never re-send the press payload: a one-shot command
// (gma3.go "Go+ Page 1.201", Pause, ...) would otherwise fire twice per press.
// A release payload is used only when it is explicitly configured (Flash Off,
// Temp Off, Key 0). Bindings with `trigger: released` fire their press payload
// on the release edge by design (see releaseOnlyAction).
func releaseAction(b config.Binding) (Action, bool) {
	if b.Action.Type == config.ActionTypePreset {
		b2, err := resolvePreset(b)
		if err != nil {
			slog.Warn("preset resolve failed", "binding", b.Key(), "preset", b.Action.Preset, "err", err)
			return Action{}, false
		}
		return releaseAction(b2)
	}
	base := Action{BindingID: b.Key(), TargetID: b.Target, Kind: ActionKind(b.Action.Type), Address: b.Action.Address}
	switch b.Action.Type {
	case config.ActionCommand:
		if b.Action.ReleaseCommand == "" {
			return Action{}, false // no release side: nothing to send
		}
		base.Args = []any{b.Action.ReleaseCommand}
		return base, true
	case config.ActionValue:
		if b.Action.ReleaseValue == nil {
			return Action{}, false
		}
		base.Args = []any{numericArg(*b.Action.ReleaseValue, b.Action.ValueType)}
		return base, true
	}
	return Action{}, false
}

// releaseOnlyAction resolves the payload for a `trigger: released` binding: the
// release edge is the binding's *only* edge, so it falls back to the press
// payload when no release-specific value is configured.
func releaseOnlyAction(b config.Binding) (Action, bool) {
	if b.Action.Type == config.ActionTypePreset {
		b2, err := resolvePreset(b)
		if err != nil {
			slog.Warn("preset resolve failed", "binding", b.Key(), "preset", b.Action.Preset, "err", err)
			return Action{}, false
		}
		return releaseOnlyAction(b2)
	}
	switch b.Action.Type {
	case config.ActionCommand:
		cmd := b.Action.ReleaseCommand
		if cmd == "" {
			cmd = b.Action.Command
		}
		if cmd == "" {
			return Action{}, false
		}
		return Action{
			BindingID: b.Key(), TargetID: b.Target, Kind: ActionKindCommand,
			Address: b.Action.Address, Args: []any{cmd},
		}, true
	case config.ActionValue:
		v := b.Action.ReleaseValue
		if v == nil {
			v = b.Action.PressValue
		}
		if v == nil {
			return Action{}, false
		}
		return Action{
			BindingID: b.Key(), TargetID: b.Target, Kind: ActionKindValue,
			Address: b.Action.Address, Args: []any{numericArg(*v, b.Action.ValueType)},
		}, true
	}
	return Action{}, false
}

// ValueAction resolves the payload for an analog "value" trigger:
// the normalized source value (0..1) is scaled into the configured range.
func valueAction(b config.Binding, v float64) (Action, bool) {
	if b.Action.Type == config.ActionTypePreset {
		b2, err := resolvePreset(b)
		if err != nil {
			slog.Warn("preset resolve failed", "binding", b.Key(), "preset", b.Action.Preset, "err", err)
			return Action{}, false
		}
		return valueAction(b2, v)
	}
	if b.Action.Type != config.ActionFader || b.Action.Range == nil {
		return Action{}, false
	}
	scaled := ScaleFader(v, b.Action.Range[0], b.Action.Range[1])
	return Action{
		BindingID: b.Key(),
		TargetID:  b.Target,
		Kind:      ActionKindFader,
		Address:   b.Action.Address,
		Args:      []any{numericArg(scaled, b.Action.ValueType)},
	}, true
}

// numericArg converts a float to the wire type: int32 (rounded) or float32.
// grandMA3 expects ints for executor faders (see internal/helpers/gma3/README.md).
func numericArg(v float64, valueType string) any {
	if valueType == config.ValueTypeFloat {
		return float32(v)
	}
	return int32(int64(math.Round(v)))
}

// resolvePreset swaps a preset-typed action for its resolved concrete
// ActionConfig (helper modules register presets in the core registry).
func resolvePreset(b config.Binding) (config.Binding, error) {
	ac, err := ResolveActionPreset(b.Action.Preset, b.Action.Params)
	if err != nil {
		return b, err
	}
	if ac.Type == config.ActionTypePreset {
		return b, fmt.Errorf("preset %q resolved to another preset — loop", b.Action.Preset)
	}
	if ac.ValueType == "" {
		ac.ValueType = b.Action.ValueType
	}
	b.Action = ac
	return b, nil
}
