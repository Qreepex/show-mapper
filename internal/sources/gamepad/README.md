# Game controllers as control surfaces

Any game controller works as a show-mapper source: an 8BitDo pad on its 2.4 GHz
USB dongle, an Xbox controller, a DualSense, a flight stick, a racing pedal set.
`internal/sources/gamepad` has one connector with a native backend per platform
behind a single `HW` interface, so **control IDs and configs are identical on
Linux, Windows and macOS** - a show config moves between machines unchanged.

| Platform | Backend | CGO? | Notes |
| --- | --- | --- | --- |
| Linux | **evdev** (`/dev/input/eventN`) | no | any pad the kernel knows; pure Go ioctls |
| Windows | **XInput** (`xinput1_4.dll`, loaded at runtime) | no | Xbox-compatible pads incl. 8BitDo in XInput mode, 4 slots |
| macOS | **IOKit HID** (`IOHIDManager`) | **yes** | needs Input Monitoring permission; frontmost-app caveat |

Only the build is platform-specific (see `docs/releasing.md` §Per-platform code
inclusion); matching, normalization, control IDs and the whole config surface
are shared, so behaviour does not drift between platforms.

---

## 1. How each backend sees a controller

**Linux / evdev.** The kernel turns every HID gamepad into a generic input
device. A 2.4 GHz dongle in its idle state often enumerates as a vendor-defined
HID device with no gamepad collection - that is what `2dc8:301c` ("8BitDo
IDLE") looks like while the pad is asleep. Once it wakes, the kernel publishes
a normal input device and the connector reads it with pure Go ioctls (no CGO,
no vendor driver). d-pad hats, triggers and sticks arrive in one uniform stream.

**Windows / XInput.** XInput is what games use, gives 4 pads with 2 sticks, 2
triggers, 14 buttons and a d-pad, and needs no CGO: the functions are resolved
from `xinput1_4.dll` with `syscall.NewLazyDLL` (falling back to 1.3 / 9.1.0).
XInput is state-based, so the backend polls (~250 Hz) and emits only changes.
It cannot see HID devices that are not XInput (some flight sticks and wheels);
Raw Input for those is a future addition behind the same `HW` interface.

**macOS / IOKit.** One `IOHIDManager` is created, opened and scheduled on its
own C thread; the IOKit callback only copies `(usagePage, usage, value)` into a
small ring buffer that Go drains. That keeps the C->Go boundary trivial (no Go
calls from the IOKit thread). macOS only delivers HID input to the **frontmost
application** unless the process has Input Monitoring permission
(System Settings > Privacy & Security > Input Monitoring), so with the web UI in
a browser the pad drives show-mapper while that window/tab is focused.

---

## 2. Setup

### Prerequisites

**Linux**

1. **Kernel joydev/evdev** (default on every distro).
2. Your user must be able to read `/dev/input/event*`. The reliable way is the
   `input` group:

   ```bash
   sudo usermod -aG input "$USER"
   # log out and back in (group changes need a new session)
   ```

   Verify: `ls -l /dev/input/event*` shows `input` as group owner.

**Windows**

Nothing to install: XInput ships with Windows 8+. Put the pad in **XInput mode**
(8BitDo pads: hold **X** + Start, or the mode switch on the back - labelled
X / D / S). In DirectInput ("D") mode the pad does not appear in XInput.

**macOS**

Grant show-mapper Input Monitoring under System Settings > Privacy & Security >
Input Monitoring (and keep the show-mapper window focused while playing, see
§1). Release builds are compiled with CGO for this backend.

### Wake the controller first

A wireless pad sleeps aggressively. **Press a button before starting or
inspecting** - otherwise the dongle reports no gamepad and the connector says
`no controller found`.

### Verify (all platforms)

```bash
show-mapper gamepad list      # what the OS exposes right now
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
      # deadZone: 8            # % around rest that snaps to rest (0 = off)
      # stickJitter: 1         # % minimum change to publish (0 = off)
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
digital buttons - both styles can be bound.

Axes are normalized to **0..1** (the UI shows 0–100%). That single range makes
an axis usable two ways:

- as a **fader** (`trigger: value`), scaled into the action range, or
- as a **button** (`trigger: threshold`), firing above a level.

### Axis filtering (dead zone + jitter threshold)

No pad reports clean analog values. Two artefacts matter in practice:

1. **Rest wander.** An untouched stick reports a few percent off-centre, so it
   streams events while nobody is touching it.
2. **Cross-axis chatter.** Pushing the stick fully left also nudges the other
   axis by ~1-3% (mechanical slop + sensor cross-talk). Without filtering that
   is a stream of `axis-ly` events while you only move `axis-lx`, which fires
   every binding that watches the other axis.

Both are handled by two options with sane defaults, so **nothing has to be
configured**:

| Option | Default | Meaning |
| --- | --- | --- |
| `deadZone` | `8` (%) | Values within 8% of the rest position collapse onto rest (sticks: exactly 50%); the remaining travel is rescaled, so there is no jump at the edge and full deflection still reaches 0/1. Removes rest wander and cross-axis chatter. |
| `stickJitter` | `1` (%) | Minimum change before a new value is published. Removes the tail of tiny fluctuations; a real move is never suppressed. |

Set either to `0` to disable it:

```yaml
sources:
  - id: pad
    type: gamepad
    options:
      deadZone: 12      # worn/cheap stick: widen the rest window
      stickJitter: 2
```

The dead zone applies to **centred** axes only: the stick controls (`axis-lx`,
`axis-ly`, `axis-rx`, `axis-ry`), `axis-wheel`/`axis-rudder`, and any axis
declared `axisRange: centred`. It is decided by the **control**, not by the
shape of its range: many pads report a perfectly centred stick as `0..255`
with the rest at 128, which a "range straddles zero" test misses. A one-sided
trigger resting at 0 keeps its full travel, so light pulls still register.

The jitter threshold applies to every axis, and both filters run in the shared
connector layer, so behaviour is identical on Linux, Windows and macOS.

`gamepad monitor` prints the **unfiltered** device values on purpose: it is the
tool you calibrate with. The Surface tab and the event stream show the filtered
values the conductor dispatches.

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

The same binding can also *hold* other bindings down - see §6.

---

## 5. Virtual pages

Pages let one physical button do different things depending on the active
“layer”, the way a lighting desk has pages of executors. Pages are a **generic**
source feature (they work for MIDI boards and the virtual surface too).

Declare pages on the source - **the first entry is the page it starts on**:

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
  conditions are not met, the plain binding fires normally - so Y always works,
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
| **Windows:** pad not listed | It is in DirectInput ("D") mode. Switch it to **XInput** (8BitDo: hold X + Start). Windows only maps XInput pads. |
| **macOS:** listed but no input | Input Monitoring permission is missing, or the show-mapper window/tab is not focused (§1). |
| **macOS:** `needs CGO` error | You built with `CGO_ENABLED=0`. Use a release binary or `make build`. |
| `permission denied opening /dev/input/eventN` | Linux: add the `input` group (§2), then start a new session. |
| Nothing on the Dashboard ticker | Try `show-mapper gamepad monitor` - if it is silent there too, the kernel sees no input (wrong device, or another process grabbed it exclusively). |
| Some buttons do nothing | Extra paddles/back buttons may be firmware features that send no evdev event. Check `gamepad monitor` while pressing them. |
| Axis sits at 50% at rest | Normal for a centred stick. Use `trigger: threshold` if you want it to behave like a button. |
| Axis sits at 30% at rest and drifts | Stick drift. Widen `deadZone` (e.g. `20`), or calibrate the pad (`jstest`). |
| Moving one stick leaks events on the other axis | Cross-axis chatter. Handled by `deadZone`/`stickJitter` by default; if it still shows, widen the dead zone. Note it is keyed to the stick controls, so it also covers pads that report sticks as a centred `0..255` axis. |
| A small deliberate stick move is ignored | `deadZone` (or a large `stickJitter`) is too wide. Lower it, or use `trigger: value` on the raw axis. |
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

| File | Role |
| --- | --- |
| `gamepad.go` | connector: config → controls, raw events → `core.Event`, axis normalization, dead zone/jitter filtering, `SetControlFeedback` |
| `detect.go` | shared device matching (`device` substring / exact `path`) + error messages, identical on every platform |
| `codes.go` | evdev codes → control IDs/labels (the canonical ID vocabulary) |
| `hid_usage.go` | HID usage decoding (`decodeHID`, hat → d-pad) shared by HID backends; unit-tested as *the* cross-platform ID contract |
| `driver.go` | the `HW`/`Conn`/`RawEvent` interfaces every backend implements |
| `driver_linux.go` | evdev: capability ioctls, `O_NONBLOCK` + `select(2)` read loop |
| `driver_windows.go` | XInput: lazy DLL load, state polling + diffing |
| `driver_darwin.go` | IOKit: C run-loop thread + ring buffer, Go drains and decodes |
| `driver_darwin_nocgo.go` | darwin without CGO: permanent error |
| `driver_other.go` | other OSes: permanent error |

Two file handles are used per Linux device on purpose: a short-lived `os.File`
for the ioctls that describe the device, and a separate `O_NONBLOCK` descriptor
for the event stream. `os.File.Fd()` flips a descriptor into blocking mode,
which would make it unpollable and hang `Close()`; the long-lived stream
therefore never goes through it.

**Control-ID contract.** `hid_usage_test.go` asserts that the HID usage mapping
(macOS/Windows) and the evdev mapping (Linux) produce the *same* IDs for the
same physical buttons and axes. That test is what keeps a config portable; keep
it green when adding controls.
