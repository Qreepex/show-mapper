# helper module: grandMA3 (gma3)

This module provides everything grandMA3-flavored in show-mapper:

1. **Target type `gma3`** - OSC/UDP to a grandMA3 console or onPC station
   (`target.go`). Same transport knobs as generic OSC (host/port/prefix/
   localAddress) with MA-appropriate labels/defaults.
2. **Action presets** (`gma3.go`, `gma3.goback`, `gma3.pause`, `gma3.flash`,
   `gma3.temp`, `gma3.on`, `gma3.off`, `gma3.key`, `gma3.fader`, `gma3.cmd`) -
   scoped to `gma3` targets, so the Mappings UI shows them automatically when
   a binding points at a `gma3` instance. Presets are *stored* in the binding
   (`type: preset` + `params`) and resolved at dispatch time - editing params
   re-resolves without touching anything else.
3. **Preconfigured mappings** (`templates.go`) - whole blocks of bindings in
   one go: pads → executor keys, pads → flash, faders → executor faders,
   knobs → executor faders, buttons → executor keys. They select controls
   generically (kind + count), so the same templates work for APC mini mk2,
   Akai MPD32, MPK mini, the virtual `sim` surface and custom boards. The
   Mappings page exposes them as **⚡ Preconfigured mapping…**; the backend
   expands them via `POST /api/templates/expand` and returns plain bindings.

Per project rule, all grandMA3-specific code AND docs live in this directory;
core stays console-agnostic and the binary works with or without this module.

## Console-side setup (Menu → In & Out → OSC)

1. Set **Preferred IP** / pick the right **Interface** (facing this machine).
2. Add/enable an OSC row:
   - **Mode:** UDP · **Port:** e.g. `8000` - must match the target's
     `options.port` (MA3 uses one port for send AND receive per row).
   - **Receive:** Yes · **Receive Command:** Yes (needed for all keyword
     presets: go/goback/pause/temp/on/off/flash/cmd - everything via /cmd).
   - **Prefix** (optional): token like `lights` - must equal `options.prefix`.
   - Address tokens Page/Fader/ExecutorKnob/Key defaults are used by the
     presets (case-sensitive). **FaderRange** maps the fader preset's range
     to 0–100 %.
3. Firewall/Windows: allow inbound UDP `<port>`.

## What presets generate

| preset | OSC message |
| --- | --- |
| `gma3.go` / `goback` / `pause` / `on` / `off` | `/cmd` + string, e.g. `Go+ Page 1.201` |
| `gma3.flash` (momentary) | `/cmd` + string, `Flash On Page 1.201` (press) / `Flash Off Page 1.201` (release) |
| `gma3.temp` (momentary) | `/cmd` + string, `Temp On Page 1.201` (press) / `Temp Off Page 1.201` (release) |
| `gma3.cmd` | `/cmd` + your keyword line |
| `gma3.key` (toggle/momentary) | `/Page<P>/Key<E>` int 1 (press) / 0 (release) |
| `gma3.fader` | `/Page<P>/Fader<E>` int mapped through `range` (default 0..100) |

Press/release semantics matter for **toggle**: `gma3.key` sends 1 on press and
0 on release, and show-mapper's toggle mode only sends the on-payload on the
odd press, so pads/buttons stay latched on the console while the LED (where
the board has one) mirrors it.

MA facts (official docs, grandMA3 2.x): executors always need a page
(`/PageBlue/…` names work too); addresses case-sensitive & customizable per
row; **no OSC bundles**; `SendOSC 1 "/Page1/Fader201,i,50"` from the console
is a good loopback test.

## Preconfigured mappings

| template | what it maps | fields |
| --- | --- | --- |
| `gma3.pads-buttons-to-keys` | **every pad and button** → consecutive executor keys | page, first executor, step, max controls |
| `gma3.pads-to-keys` | pads only → executor keys | same |
| `gma3.buttons-to-keys` | buttons only → executor keys | same |
| `gma3.faders-to-executors` | fader bank → consecutive executor faders | same |
| `gma3.encoders-to-faders` | knob/encoder bank → executor faders | same |

Pads and buttons use the **executor key press/release** action (`gma3.key`,
the *"grandMA3: executor key (press/release)"* action also available per
binding): value **1 on press, 0 on release**, exactly like the physical key on
the desk. That is intentional - the console then applies whatever key function
the executor has configured:

| executor key function | what a pad/button does |
| --- | --- |
| Go+ / Go- | advances/rewinds on each press |
| Toggle | latches on the console; pressing again releases |
| Flash | flashes while the pad is held (needs the release half) |
| Temp | temps while held |
| On / Off | switches |

So "the function configured in grandMA3" is what you get; nothing has to be
duplicated in show-mapper. Two consequences:

- **Momentary, not local toggle.** A local latch would fight the console: it
  would swallow the release edge (Flash/Temp stay on) and toggle a Toggle
  executor twice per press.
- If you want a *different* function than the executor's, choose it in the
  binding (any of the other grandMA3 presets: Go, Flash, Temp, On/Off, ...).

Defaults (`page 1`, `executor 201`, `step 1`, `count 0` = **all** matching
controls) produce a usable block immediately: pad 1 → 201, pad 2 → 202, …
Controls are selected by **kind** (`pad`/`fader`/`encoder`/`button`) in profile
order, so a source without a board profile has nothing to map; pick one in the
Sources tab.

Which templates apply to the shipped boards (verified by
`templates_test.go`, which expands every template against every built-in
profile):

| board | pads | faders | knobs | buttons |
| --- | --- | --- | --- | --- |
| APC mini mk2 / mk1 | 64 | 8 (`fader-master` excluded) | - | 17 |
| Akai MPD32 | 64 | 8 | 8 | 13 |
| MPK mini MK3 | 16 | - | 8 | 25 (keys) |
| `sim` virtual board | 64 | 8 (`fader-master` separate) | - | 8 |

The fader template skips `fader-master` via `excludeIds` so the master fader
does not consume a channel slot; boards without a control kind are not offered
that template at all (the Mappings UI filters on the selected board's
controls).

## Config example

```yaml
targets:
  - id: ma3
    type: gma3
    options: { host: 192.168.1.100, port: 8000 }

bindings:
  - source: wing
    control: pad-0-0
    trigger: pressed
    mode: toggle
    target: ma3
    action: { type: preset, preset: gma3.key, params: { page: "1", executor: "201" } }
    led: { color: green }
```

Troubleshooting: Dashboard shows `target.action ok:true` → MA3 System Monitor
(EchoInput) shows packets → Receive/Receive Command flags → case-sensitivity →
FaderRange mapping. Everything else (raw addresses etc.) is available via the
binding action "- generic / raw OSC -" option, or a plain `type: osc` target.

**Feedback direction (planned):** an OSC row with *Send* back to show-mapper
can later drive board LEDs from console state.
