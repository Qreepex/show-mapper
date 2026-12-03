// Package gma3 preconfigured mappings (binding templates).
//
// A template turns "a board + a grandMA3 target" into a ready-made block of
// bindings: pads/buttons -> executor keys, faders -> executor faders. The user
// picks the template in the Mappings UI, fills in page/executor/step/count,
// and gets editable bindings - plain source/control/action triples, exactly as
// if hand-written.
//
// Pads and buttons map to the **executor key** (preset `gma3.key`, the same
// "grandMA3: executor key (press/release)" action available per binding). That
// sends value 1 on press and 0 on release, i.e. exactly what a physical key on
// the desk does, so the executor's own key function decides the behaviour:
// a Go+ executor advances, a Toggle executor latches, a Flash executor
// flashes while held, a Temp executor temps. Nothing has to be reconfigured
// here - the function configured in grandMA3 is the function you get.
//
// Control selection is expressed generically (control kind + ID prefix), so
// one template works for every board profile: APC mini mk2, Akai MPD32, MPK
// mini, the virtual `sim` surface, and custom boards that follow the naming
// conventions (pad-*, fader-N, knob-N, button-*).
package gma3

import (
	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/core"
)

func init() {
	// Which board controls feed a template: all controls of the source types
	// this module knows how to drive.
	sources := []string{"midi", "sim"}
	targets := []string{targetGMA3}
	fields := []core.FieldSpec{fieldMappingPage, fieldMappingExecutor, fieldStep, fieldCount}

	// keysEntry maps each selected control onto one executor key, using the
	// per-binding action "grandMA3: executor key (press/release)".
	keysEntry := func(kinds ...core.ControlKind) core.BindingTemplateEntry {
		return core.BindingTemplateEntry{
			Kinds:      kinds,
			LimitField: fieldCount.Name,
			Trigger:    config.TriggerPressed,
			Mode:       config.ModeMomentary,
			Label:      "each control -> one executor key (press/release)",
			Preset:     "gma3.key",
			Params: map[string]string{
				"page":     "{" + fieldPage.Name + "}",
				"executor": "{" + fieldExecutor.Name + "+}",
			},
		}
	}

	core.RegisterBindingTemplate(core.BindingTemplate{
		ID:          "gma3.pads-buttons-to-keys",
		Source:      targetGMA3,
		Priority:    10,
		Label:       "grandMA3: pads + buttons -> executor keys (everything)",
		Help:        "Maps every pad and every button of the board onto consecutive executor keys, using the executor key press/release action. The behaviour comes from the key function configured on the console: Go+ advances, Toggle latches, Flash flashes while held, Temp temps.",
		SourceTypes: sources,
		TargetTypes: targets,
		Fields:      fields,
		Entries:     []core.BindingTemplateEntry{keysEntry(core.ControlPad, core.ControlButton)},
	})

	core.RegisterBindingTemplate(core.BindingTemplate{
		ID:          "gma3.pads-to-keys",
		Source:      targetGMA3,
		Priority:    9,
		Label:       "grandMA3: pads -> executor keys",
		Help:        "Same as the combined mapping, restricted to pads. The executor's configured key function (Go+/Toggle/Flash/Temp) decides what the pad does.",
		SourceTypes: sources,
		TargetTypes: targets,
		Fields:      fields,
		Entries:     []core.BindingTemplateEntry{keysEntry(core.ControlPad)},
	})

	core.RegisterBindingTemplate(core.BindingTemplate{
		ID:          "gma3.buttons-to-keys",
		Source:      targetGMA3,
		Priority:    8,
		Label:       "grandMA3: buttons -> executor keys",
		Help:        "Same as the combined mapping, restricted to buttons/switches (MPD32 S1-S8 + transport, APC track/scene buttons, MPK keyboard keys).",
		SourceTypes: sources,
		TargetTypes: targets,
		Fields:      fields,
		Entries:     []core.BindingTemplateEntry{keysEntry(core.ControlButton)},
	})

	core.RegisterBindingTemplate(core.BindingTemplate{
		ID:          "gma3.faders-to-executors",
		Source:      targetGMA3,
		Priority:    7,
		Label:       "grandMA3: faders -> executor faders",
		Help:        "Maps the fader bank onto consecutive executor faders of one page (0..100 range, like MA3's default fader range).",
		SourceTypes: sources,
		TargetTypes: targets,
		Fields:      fields,
		Entries: []core.BindingTemplateEntry{{
			Kinds:         []core.ControlKind{core.ControlFader},
			ControlPrefix: "fader-",
			// The master fader is not part of the channel fader bank.
			ExcludeIDs: []string{"fader-master"},
			LimitField: fieldCount.Name,
			Trigger:    config.TriggerValue,
			Mode:       config.ModeMomentary,
			Label:      "each fader -> one executor fader",
			Preset:     "gma3.fader",
			Params: map[string]string{
				"page":     "{" + fieldPage.Name + "}",
				"executor": "{" + fieldExecutor.Name + "+}",
			},
		}},
	})

	core.RegisterBindingTemplate(core.BindingTemplate{
		ID:          "gma3.encoders-to-faders",
		Source:      targetGMA3,
		Priority:    6,
		Label:       "grandMA3: knobs -> executor faders",
		Help:        "Maps rotary controls (knobs / encoders) onto consecutive executor faders.",
		SourceTypes: sources,
		TargetTypes: targets,
		Fields:      fields,
		Entries: []core.BindingTemplateEntry{{
			Kinds:         []core.ControlKind{core.ControlEncoder},
			ControlPrefix: "knob-",
			LimitField:    fieldCount.Name,
			Trigger:       config.TriggerValue,
			Mode:          config.ModeMomentary,
			Label:         "each knob -> one executor fader",
			Preset:        "gma3.fader",
			Params: map[string]string{
				"page":     "{" + fieldPage.Name + "}",
				"executor": "{" + fieldExecutor.Name + "+}",
			},
		}},
	})
}

// The mapping fields are preset-field twins with usable defaults: a
// preconfigured mapping should produce a valid binding block the moment it is
// opened, not a form full of empty required fields.
var (
	fieldMappingPage = core.FieldSpec{
		Name: "page", Label: "Page", Type: "text", Required: true, Default: "1",
		Help: "First page of the mapped executors.",
	}
	fieldMappingExecutor = core.FieldSpec{
		Name: "executor", Label: "First executor", Type: "text", Required: true, Default: "201",
		Help: "Executor of the first selected control; the rest count up.",
	}
)

// fieldCount caps how many controls a template maps. Default 0 = every matching
// control, so "map my whole surface" needs no fiddling (all pads of all banks,
// all buttons). Set it to e.g. 8 to map only the first row.
var fieldCount = core.FieldSpec{
	Name: "count", Label: "Max controls", Type: "number", Default: 0,
	Help: "How many matching controls to map, in profile order (0 = all).",
}

// fieldStep is the per-binding increment of the executor number. An entry
// param may reference "{<field>+}" (e.g. "{executor+}"): it expands to
// field value + index × step, which is what turns a block of pads into
// executors 201, 202, 203 …
var fieldStep = core.FieldSpec{
	Name: "step", Label: "Executor step", Type: "number", Default: 1,
	Help: "Added per selected control (1 -> 201, 202, 203...; 100 -> 201, 301...).",
}
