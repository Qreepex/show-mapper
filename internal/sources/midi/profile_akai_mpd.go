package midi

import (
	"fmt"

	"github.com/Qreepex/show-mapper/internal/core"
)

// ---------------------------------------------------------------------------
// Akai MPD32 - data follows the *factory default* (preset 1 "LiveLite", which
// is what an unmodified unit boots into) and the Ableton/Generic controller
// template that ships with it. TODO(hardware): verify with
// `show-mapper midi monitor` on a real unit; the numbers below come from
// Akai's "MPD32 Factory Preset Documentation" + the MPD32 remote-script
// constants (knobs 22–29, faders 12–19, switches 32–39, transport 115–119).
//
//   pads          bank A: notes 36–51   (4×4, pad 1 = bottom-left, row-major up)
//                 bank B: notes 52–67
//                 bank C: notes 68–83
//                 bank D: notes 84–99
//   knobs K1–K8   CC 22–29   (absolute 0..127)   → knob-1..8
//   faders F1–F8  CC 12–19   (absolute 0..127)   → fader-1..8
//   switches S1–S8 CC 32–39  (127 = on / 0 = off) → button-s1..s8
//   transport     CC 115 (<<), 116 (>>), 117 (Stop), 118 (Play), 119 (Rec)
//                 - only emitted when the preset's transport mode is "CTRL"
//                 (the factory default is MMC/MIDI, which sends no CCs).
//
// Not modelled (they emit no host-addressable events):
//   - [CONTROL BANK] A/B/C (faders/knobs/switches bank switch, hardware-only;
//     use a second profile or the source's raw `cc:NN` IDs for banks B/C),
//   - [PAD BANK] A–D buttons and the other front-panel buttons (EDIT, PREVIEW,
//     NOTE REPEAT, TIME DIVISION, TAP TEMPO, FULL LEVEL, 16 LEVEL),
//   - aftertouch (one channel-pressure stream, not attributable to a pad),
//   - expression pedal / footswitch inputs (bind raw `cc:NN` if you plug one in).
//
// Pad and switch LEDs are NOT host-addressable on the MPD32 (unlike the APC
// family) - the profile therefore has no LED backend; toggle bindings still
// keep their state, they just cannot light anything up.
// ---------------------------------------------------------------------------

func akaiMPD32() *Profile {
	p := newProfile(
		"akai-mpd32", "Akai MPD32 (factory default / LiveLite preset)",
		[]string{"MPD32", "MPD 32"},
		ledNone{}, nil,
	)

	// 16 pads × 4 pad banks. Akai numbering: pad 1 = bottom-left,
	// left-to-right, then the next row up.
	for bank := 0; bank < 4; bank++ {
		bankName := string(rune('a' + bank))
		for i := uint8(0); i < 16; i++ {
			note := 36 + uint8(bank)*16 + i
			row, col := int(i)/4, int(i)%4
			p.addBankPad(note, bankName, row, col, int(i)+1)
		}
	}

	// Switch row beneath the faders (S1–S8): CC 32–39, 127 = on / 0 = off.
	// Decoded as press/release edges by the source (see ccButtonEvent).
	for i := uint8(1); i <= 8; i++ {
		p.addCCButton(31+i, fmt.Sprintf("button-s%d", i), fmt.Sprintf("Switch %d", i))
	}

	// Knobs K1–K8: CC 22–29 (absolute; endless encoders in absolute mode).
	for i := uint8(1); i <= 8; i++ {
		p.addEncoder(21+i, fmt.Sprintf("knob-%d", i), fmt.Sprintf("Knob %d", i))
	}

	// Faders F1–F8: CC 12–19.
	for i := uint8(1); i <= 8; i++ {
		p.addFader(11+i, fmt.Sprintf("fader-%d", i), fmt.Sprintf("Fader %d", i))
	}

	// Transport (only in the preset's "CTRL" transport mode).
	for cc, c := range map[uint8][2]string{
		115: {"button-rewind", "Rewind (<<)"},
		116: {"button-forward", "Forward (>>)"},
		117: {"button-stop", "Stop"},
		118: {"button-play", "Play"},
		119: {"button-record", "Record"},
	} {
		p.addCCButton(cc, c[0], c[1])
	}

	return p
}

// addBankPad registers one pad of a multi-bank surface:
// note -> "pad-<bank>-<row>-<col>" with row 0 = bottom row.
func (p *Profile) addBankPad(note uint8, bank string, row, col, number int) {
	id := fmt.Sprintf("pad-%s-%d-%d", bank, row, col)
	p.addControl(core.Control{
		ID: id, Kind: core.ControlPad, Row: row, Col: col,
		Label: fmt.Sprintf("Pad %s%d", bankLabel(bank), number),
	})
	p.Notes[note] = id
}

// addEncoder registers a continuous (absolute) controller that behaves like a
// knob rather than a fader - same message path, different UI kind.
func (p *Profile) addEncoder(cc uint8, id, label string) {
	p.addControl(core.Control{ID: id, Kind: core.ControlEncoder, Label: label})
	p.CCs[cc] = id
}

// addCCButton registers a momentary button that is addressed by a CC instead
// of a note (e.g. the MPD32 switch row + transport). The source
// threshold-decodes these into press/release edges (see ccButtonEvent).
func (p *Profile) addCCButton(cc uint8, id, label string) {
	p.addControl(core.Control{ID: id, Kind: core.ControlButton, Label: label})
	p.CCs[cc] = id
}

// bankLabel upper-cases a single bank letter ("a" -> "A").
func bankLabel(bank string) string {
	if bank == "" {
		return ""
	}
	return string(rune(bank[0] - 'a' + 'A'))
}
