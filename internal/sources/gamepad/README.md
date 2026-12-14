# Game controllers as control surfaces

Any Linux game controller works as a show-mapper source: an 8BitDo pad on its
2.4 GHz USB dongle, an Xbox controller, a DualSense, a flight stick, a racing
pedal set — if the kernel turns it into an input device, show-mapper can read
it. No vendor driver, no C/C++ toolchain, no CGO.

`internal/sources/gamepad` reads **evdev** (`/dev/input/eventN`), the same
interface every game and tool uses on Linux. Everything is pure Go: the ioctls
that describe a device and the event read loop go through `syscall` directly,
so `make build-nocgo` works and the CI matrix stays green.

---

## 1. Why evdev (and not hidraw)

A 2.4 GHz dongle in its idle state often enumerates as a vendor-defined HID
device with no gamepad collection — that is what `2dc8:301c` ("8BitDo IDLE")
looks like while the pad is asleep. Once the pad wakes and pairs, the kernel
picks the correct driver and publishes a normal input device.

Reading **evdev** instead of raw HID means:

- no per-model report parsing (SDL, Steam and the kernel already did that),
- correct button/axis mapping for every pad the kernel knows,
- no CGO, so the pure-Go build and the test matrix keep working,
- d-pad hats, triggers and sticks all arrive in one uniform event stream.

The trade-off: the connector is Linux-only today. Windows/macOS need a
different backend behind the same `HW` interface (planned).

---

## 2. Setup

### Prerequisites

1. **Kernel joydev/evdev** (default on every distro).
2. Your user must be able to read `/dev/input/event*`. The reliable way is the
   `input` group:

   ```bash
   sudo usermod -aG input "$USER"
   # log out and back in (group changes need a new session)
   ```

   Verify: `ls -l /dev/input/event*` shows `input` as group owner.

### Wake the controller first

A wireless pad sleeps aggressively. **Press a button before starting or
inspecting** — otherwise the dongle reports no gamepad and the connector says
`no controller found`.

### Verify

```bash
show-mapper gamepad list      # what the kernel exposes right now
show-mapper gamepad monitor   # decoded events, one line per change
```

`gamepad monitor` prints the exact control IDs to use in bindings:

```
btn-a          pressed
axis-lx         52.3%  raw= -1420 (range -32768..32767)
axis-rt         86.5%  raw=   221 (range 0..255)
btn-up         pressed
```

The same information is live in the web UI: the **Surface** tab renders the
connected pad and shows every button and axis as you use them, including the
control IDs. The **Sources** tab has a **Detect devices** button that lists
what is attached and fills in the options for you.

### Configure a source

```yaml
sources:
  - id: pad
    type: gamepad
    pages: [main, rgb, fx]     # optional virtual pages (see §4)
    options:
      device: 8BitDo           # case-insensitive substring of the kernel name
      # path: /dev/input/event26   # exact node; overrides `device`
      # axisRange: auto        # auto (default) | centred | absolute
```

`device` and `path` are alternatives: `path` wins when both are set. Leave both
empty to take the first controller the kernel reports.

---

## 3. Controls

The inventory is generated from the device's capability bits, so it always
matches the hardware in front of you. IDs are stable and readable:

| Kind | IDs | Notes |
| --- | --- | --- |
| Buttons | `btn-a`, `btn-b`, `btn-x`, `btn-y`, `btn-lb`, `btn-rb`, `btn-back`, `btn-start`, `btn-guide`, `btn-l3`, `btn-r3` | Face/shoulder/system buttons |
| D-pad | `btn-up`, `btn-down`, `btn-left`, `btn-right` | The hat axis is decoded into four buttons |
| Sticks | `axis-lx`, `axis-ly`, `axis-rx`, `axis-ry` | Centred: rest is 50% |
| Triggers | `axis-lt`, `axis-rt` | One-sided: rest is 0% |

Trigger axes may also appear as `btn-lt`/`btn-rt` on pads that report them as
digital buttons — both styles can be bound.

Axes are normalized to **0..1** (the UI shows 0–100%). That single range makes
an axis usable two ways:

- as a **fader** (`trigger: value`), scaled into the action range, or
- as a **button** (`trigger: threshold`), firing above a level.

---

## 4. Axis as a button (threshold)

Any analog control can behave like a button with hysteresis:

```yaml
bindings:
  - source: pad
    control: axis-rt
    trigger: threshold
    threshold: { level: 0.6, hysteresis: 0.1 }
    target: ma3
    action: { type: preset, preset: gma3.key, params: { page: "1", executor: "201" } }
```

- The **press** edge fires when the value rises to `level`.
- The **release** edge fires when it falls to `level − hysteresis`.
- `hysteresis` (default `0.05`) prevents chatter when the value hovers.

In the UI: pick the trigger **“threshold (axis as button)”** on a binding whose
control is an axis; a slider shows the press zone and the release zone.

The same binding can also *hold* other bindings down — see §6.

---

## 5. Virtual pages

Pages let one physical button do different things depending on the active
“layer”, the way a lighting desk has pages of executors. Pages are a **generic**
source feature (they work for MIDI boards and the virtual surface too).

Declare pages on the source — **the first entry is the page it starts on**:

```yaml
sources:
  - id: pad
    type: gamepad
    pages: [main, rgb, fx]
```

Limit a binding to a page with `page:`; leave it empty for a **global** binding
that is active on every page:

```yaml
bindings:
  - source: pad
    control: btn-a
    trigger: pressed
    page: main              # only live while "main" is the active page
    target: ma3
    action: { type: command, address: /cmd, command: "Page 1" }

  - source: pad
    control: btn-a
    trigger: pressed
    page: rgb               # same control, different page
    target: ma3
    action: { type: command, address: /cmd, command: "Colour 3" }
```

### Switching pages

A page switch is a conductor-local action, so it needs **no target**:

```yaml
bindings:
  # Cycle pages with RB (wraps after the last page).
  - source: pad
    control: btn-rb
    trigger: pressed
    action: { type: page, pageDelta: 1 }

  # Jump directly to "fx" with Y while LB is held.
  - source: pad
    control: btn-y
    trigger: pressed
    requires: [btn-lb]
    action: { type: page, page: fx }
```

`pageDelta: 1` / `-1` steps forward/back with wrap-around; `page: <id>` jumps
to an absolute page. Page switches can be combined with `requires` (§6), so you
get things like “hold LB + Y goes to the FX page”.

In the UI the **Mappings** and **Surface** tabs show a page bar per source; the
current live page is highlighted and clicking one switches it immediately. The
active page also streams over the WebSocket (`source.page`), so every open
browser stays in sync.

> **Precedence:** a page-specific binding shadows a global one for the same
> source/control/trigger. That is what lets you override a default action on
> one page while the rest of the layout stays shared.

---

## 6. Combinations (“while A is held, Y does something else”)

`requires` lists controls of the **same source** that must be held down for a
binding to fire. Holds may be digital buttons or axes above their threshold:

```yaml
bindings:
  # Plain Y.
  - source: pad
    control: btn-y
    trigger: pressed
    target: ma3
    action: { type: command, address: /cmd, command: "Clear" }

  # Y while LB is held: a different action.
  - source: pad
    control: btn-y
    trigger: pressed
    requires: [btn-lb]
    target: ma3
    action: { type: command, address: /cmd, command: "Delete" }
```

Rules:

- `requires` bindings **take precedence**: when their conditions are met the
  plain binding for the same control/trigger does *not* fire. When the
  conditions are not met, the plain binding fires normally — so Y always works,
  with or without LB.
- Conditions can be combined (`requires: [btn-lb, btn-rb]` = both).
- A control held via `trigger: threshold` satisfies `requires` too, so a
  squeezed trigger can act as a modifier.
- In the UI each binding has a **“Only while these are held”** section with an
  `and`-chain of control pickers.

---

## 7. Mapping recipes

| Goal | Binding |
| --- | --- |
| Trigger → executor fader | `axis-rt`, `trigger: value`, action `fader`, range `[0, 100]` |
| Trigger → button at 60% | `axis-rt`, `trigger: threshold`, level `0.6` |
| Stick X → pan | `axis-lx`, `trigger: value`, action `fader`, range `[-1, 1]`, `valueType: float` |
| Hold LB + press A | `btn-a` + `requires: [btn-lb]` |
| Cycle pages | `btn-rb`, action `type: page`, `pageDelta: 1` |
| Jump to page FX | `btn-y`, `requires: [btn-lb]`, action `type: page`, `page: fx` |

---

## 8. Troubleshooting

| Symptom | Cause / fix |
| --- | --- |
| `no controller found` | The pad is asleep. Press a button, then save/reload (connectors reconnect every 5 s). |
| `permission denied opening /dev/input/eventN` | Add the `input` group (§2), then start a new session. |
| Nothing on the Dashboard ticker | Try `show-mapper gamepad monitor` — if it is silent there too, the kernel sees no input (wrong device, or another process grabbed it exclusively). |
| Some buttons do nothing | Extra paddles/back buttons may be firmware features that send no evdev event. Check `gamepad monitor` while pressing them. |
| Axis sits at 50% at rest | Normal for a centred stick. Use `trigger: threshold` if you want it to behave like a button. |
| Axis sits at 30% at rest and drifts | Stick drift. Raise the threshold level, or calibrate the pad (`jstest`). |
| Pad disconnects mid-show | The instance shows `error` and reconnects every 5 s automatically, like any connector. |

---

## 9. Removing the module

This module is self-contained like every connector: delete the import in
`cmd/show-mapper/main.go` and the connector disappears (configs referencing
`type: gamepad` then degrade to a per-instance error, everything else keeps
running). The `gamepad list|monitor` subcommands are thin CLI helpers that
import the module the same way the `midi` helpers do, so drop them (or the
`case "gamepad"` branch) together with the import.

## 10. Internals

- `gamepad.go` — connector: config → controls, raw events → `core.Event`,
  axis normalization.
- `driver_linux.go` — evdev backend: enumeration via capability ioctls, a
  non-blocking event read loop driven by `select(2)`.
- `driver_other.go` — stub for non-Linux builds (permanent error, no retry).
- `codes.go` — evdev codes → stable control IDs/labels.

Two file handles are used per device on purpose: a short-lived `os.File` for the
ioctls that describe the device, and a separate `O_NONBLOCK` descriptor for the
event stream. `os.File.Fd()` flips a descriptor into blocking mode, which would
make it unpollable and hang `Close()`; the long-lived stream therefore never
goes through it.
