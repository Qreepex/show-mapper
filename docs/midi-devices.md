# MIDI devices: drivers, profiles, adding boards

## Q: Do I need a driver per MIDI board?

**No.** The APC family (APC mini, mini mk2, APC 20, APC 40) and virtually all
USB MIDI controllers are **USB-MIDI class-compliant**. The operating system
exposes them through its built-in MIDI stack:

| OS | Stack used by show-mapper (via RtMidi) | Notes |
| --- | --- | --- |
| Windows | WinMM (Windows Multimedia) | Zero install. **Caveat:** WinMM allows only **one process** to open a port at a time - close DAWs/other tools if a device seems "dead". |
| macOS | CoreMIDI | Zero install. |
| Linux | ALSA sequencer | Kernel handles everything; your user needs access to `/dev/snd/*` - typically add yourself to the `audio` group (`sudo usermod -aG audio $USER`, re-login). |

What each board **does** need inside show-mapper is a **profile**: the map of
hardware notes/CCs to named controls (plus LED capabilities). Built-in
profiles ship for confirmed boards; anything else can be described as a
**custom board** in config or the UI - no recompilation, no drivers.

## Built-in profiles

### `mpk-mini-mk3` — Akai MPK mini MK3 (✅ VERIFIED on hardware)

Measured with `show-mapper midi monitor` on a real unit (factory program):

- **Touch pads**: notes **16–23** (bank A) and **32–39** (bank B), press 127 /
  release 0 → `pad-a-1..8` / `pad-b-1..8` (kind `pad`, no grid position).
- **Knobs K1–K8**: CC **16–23** (absolute) → `knob-1..8` (kind `encoder`).
- **Joystick**: X = CC **80** → `joystick-x`, Y = CC **81** → `joystick-y`.
- **Keyboard** (25 keys): notes **48–72** (C3–C5) → `key-c3`, `key-cs3`, …
  `key-c5` (kind `button`, no LED). Handy as a trigger surface when the MPK is
  used for show control rather than playing; map them with the
  "buttons -> executor keys" preconfigured mapping.
- **Sustain pedal**: CC **64** → raw `cc:64` (not modelled), bind with
  `trigger: value`.
- Bank/Arp/Octave keys are internal functions (no MIDI output).
- Pad LEDs are not host-addressable → no LED feedback.

### `akai-mpd32` - Akai MPD32 (factory default / LiveLite preset, **verify before showtime**)

Numbers follow Akai's *MPD32 Factory Preset Documentation* plus the Ableton
remote-script constants that ship with the unit (knobs 22–29, faders 12–19,
switches 32–39, transport 115–119). Marked `TODO(hardware)` in code - please
confirm with `show-mapper midi monitor` and report corrections.

- **Pads** (4×4, 4 banks): notes **36–51** = bank A, **52–67** = B,
  **68–83** = C, **84–99** = D. Pad 1 is **bottom-left**, row-major upward;
  IDs are `pad-<bank>-<row>-<col>` (e.g. `pad-a-0-0`, `pad-d-3-3`).
- **Knobs K1–K8**: CC **22–29** (absolute) → `knob-1..8` (kind `encoder`).
- **Faders F1–F8**: CC **12–19** → `fader-1..8`.
- **Switches S1–S8** (below the faders, CC 127/0): CC **32–39** → `button-s1..s8`,
  decoded as press/release edges.
- **Transport**: CC **115** (`<<`), **116** (`>>`), **117** Stop, **118** Play,
  **119** Rec → `button-rewind/-forward/-stop/-play/-record`. Only emitted when
  the preset's transport mode is **CTRL** (factory default is MMC/MIDI, which
  sends no CCs - switch it in Edit Mode → transport button → Format `CTRL`).
- **[CONTROL BANK] A/B/C** is hardware-only: switches/knobs/faders in banks B
  and C reuse the same physical CCs with *different* numbers, so they surface
  as raw `cc:NN` on the Dashboard ticker - bind those directly, or describe a
  second custom profile for the bank you perform on.
- Pad/switch **LEDs are not host-addressable** (unlike the APC family): toggle
  bindings keep their state but cannot light anything.
- Pad and switch **play modes**: set the preset's pads to `MTY` (momentary),
  otherwise a toggle-mode pad sends Note On/Off alternately and double-toggles
  the binding.

### `apc-mini-mk2` — verified against the official Akai protocol doc

Source: "APC mini mk2 Communications Protocol v1.0" (Akai/inMusic PDF).

- **Pads** (8×8 RGB): notes **0–63**, note = row·8 + col, **row 0 = bottom
  left** (`pad-<row>-<col>`). Modes send on different channels (we accept all).
- **Track buttons** (bottom row): notes **100–107** → `button-track-1..8`, red LEDs.
- **Scene Launch** (right column): notes **112–119** → `button-scene-1..8`, green LEDs.
- **Shift**: note **122** → `button-shift`, no LED.
- **Faders 1–8**: CC **48–55** → `fader-1..8`; **Master**: CC 56 → `fader-master`.
- **Handshake**: on connect we send the "Introduction" SysEx
  (`F0 47 7F 4F 60 00 04 00 <verH><verL><bugfix> F7`).
- **LEDs**:
  - Pads: Note On where **channel = behavior** (ch 6 = solid 100%, 7–10 = pulse
    speeds, 11–15 = blink speeds) and **velocity = one of 128 palette colors**.
    Palette names exposed in config: white 3, red 5, orange 9, yellow 13,
    green 21, cyan 36, blue 45, purple 48, pink 52.
  - Buttons: Note On ch 0, velocity 0/1/2 = off/on/blink (fixed hardware colors).
  - Bulk update + full custom RGB via SysEx (`0x24` message) exist in the
    protocol - candidates for a later "paint" feature.

### `apc-mini` (mk1) - community-documented, **verify before showtime**

Pads 0–63; bottom buttons 64–71; right column 82–89; shift 122; faders
CC 48–56. LED velocity colors (0=off, 1=green, 2=green blink, 3=red,
4=red blink, 5=yellow, 6=yellow blink). Marked `TODO(hardware)` in code -
please verify with `show-mapper midi monitor` and report corrections.

### `apc-20` / `apc-40` / `apc-40-mk2`

**Not contributed yet** - they're class-compliant and will work the moment a
profile exists (own the hardware? → CONTRIBUTING.md; verify with
`midi monitor`, add a constructor in `internal/sources/midi/profile_akai.go`).
Until then they can already run as **custom boards** (below).

## Custom boards (user-defined)

Describe any board in `show-mapper.yaml`:

```yaml
profiles:
  - id: my-nano
    type: midi
    name: Korg nanoKontrol2 (example)
    match: ["nanoKONTROL"]         # port-name substrings → auto-detect
    led: { style: onOff }          # none | onOff | velocity | apc2-rgb
    controls:
      - { id: fader-1, kind: fader,  label: "Fader 1", cc: 0 }
      - { id: knopf-1, kind: button, label: "S 1",      note: 32, hasLED: true }
```

LED styles: `onOff` (NoteOn 127 / off 0, `onVelocity` adjustable),
`velocity` (color name → velocity table, `colors:` configurable; defaults to
the mk1 scheme), `apc2-rgb` (mk2 native behavior), `none`.
`ledNote` on a control overrides the LED note when it differs from the input note.

**Discovery workflow ("poor man's MIDI learn"):**

1. Open Dashboard → press buttons / move faders.
2. Unmapped controls appear as `note:36` / `cc:10` in the live ticker.
3. Either bind them directly (`control: note:36`) or copy them into a custom
   profile (Settings → Custom boards) for permanent labels/LEDs.
4. CLI equivalent: `show-mapper midi list` + `show-mapper midi monitor <substr>`.

## Preconfigured mappings (binding templates)

Besides individual bindings and **Bulk assign**, the Mappings page offers
**⚡ Preconfigured mapping…**: pick a source (board), a target and a ready-made
mapping, then preview and apply. The result is ordinary bindings you can edit
and save like any other; nothing magic is stored.

Templates come from helper modules (`core.RegisterBindingTemplate`), exactly
like action presets, so core stays vendor-neutral. Shipped by
`internal/helpers/gma3`:

| template | maps |
| --- | --- |
| `gma3.pads-buttons-to-keys` | **every pad and button** of the board to consecutive executor keys |
| `gma3.pads-to-keys` / `gma3.buttons-to-keys` | the same, restricted to one control kind |
| `gma3.faders-to-executors` | fader bank to consecutive executor faders |
| `gma3.encoders-to-faders` | knob/encoder bank to executor faders |

Pads and buttons use the **executor key press/release** action (the same
"grandMA3: executor key (press/release)" action you can pick per binding):
value `1` on press, `0` on release. That mirrors a physical key on the desk, so
**the key function configured on the executor decides the behaviour** - Go+
advances, Toggle latches, Flash flashes while held, Temp temps, On/Off
switches. Nothing needs to be duplicated in show-mapper, and that is why the
default is momentary: a local latch would swallow the release (breaking
Flash/Temp) and double-toggle a Toggle executor.

`count` defaults to `0` = **all** matching controls, so "map my whole surface"
is one click (all pad banks, all buttons). Executor numbers count up per
control (`step`): pad 1 → 201, pad 2 → 202…

Control selection is by **kind + ID prefix**, so a template works for every
profile that follows the naming conventions (`pad-*`, `fader-N`, `knob-N`,
`button-*`) - built-in boards, custom boards and the virtual `sim` surface
alike. A source without a board profile has no controls to map; pick one on
the Sources tab (or rely on `match` auto-detection).

The Mappings UI only lists templates whose controls actually exist on the
selected board (a board without encoders is not offered the knob mapping).
What that means for the built-in profiles:

| board profile | pads | faders | knobs | buttons |
| --- | --- | --- | --- | --- |
| `apc-mini-mk2` | 64 (8×8) | 8 (`fader-master` excluded from the bank) | - | 17 (8 track, 8 scene, shift) |
| `apc-mini` | 64 (8×8) | 8 (`fader-master` excluded) | - | 17 (8 bottom, 8 scene, shift) |
| `akai-mpd32` | 64 (4 banks × 16) | 8 | 8 | 13 (S1–S8 + 5 transport) |
| `mpk-mini-mk3` | 16 (bank A/B) | - | 8 | 25 (keyboard C3–C5) |
| `sim` (virtual) | 64 | 8 (`fader-master` is a separate 9th fader) | - | 8 |

Notes on the conventions the templates rely on:

- A board's **pads** must be kind `pad`, even when they are addressed by note
  and have no grid position (the MPK's 8+8 touch pads) - otherwise the pad
  mappings and the bindings UI treat them as plain buttons.
- **Knobs/encoders** should be kind `encoder`, so "knobs -> executor faders" and
  "faders -> executor faders" do not fight over the same controls (the MPK's
  K1–K8 are encoders, not faders).
- Controls that are *not* part of a bank can be excluded per template
  (`excludeIds`), which is how `fader-master` stays out of the 8-channel fader
  mapping. Custom boards using `fader-master` get the same behaviour.

## Layout conventions

Control ids are stable, kebab-case, and hardware-oriented. Pads are
zero-based `pad-<row>-<col>` with **row 0 at the bottom** (following Akai's
note numbering - if your board numbers from the top, encode that in its
profile). Multi-bank surfaces prefix the bank: `pad-<bank>-<row>-<col>
(MPD32: `pad-a-0-0` … `pad-d-3-3`). Continuous controls are `fader-N` (kind
`fader`) or `knob-N` (kind `encoder`), buttons `button-<name>`; those
prefixes are what the preconfigured mappings match on, so keep them when
describing your own board. Everything UI-facing displays `label` instead.

## Hot-plug & port numbering

RtMidi enumerates ports at open-time; the conductor re-tries failed connects
every 5 s, so plugging in a board "just works" shortly after. Index-based port
identity may shift when devices are added/removed - the config therefore
matches **by name substring**, which survives re-enumeration.
