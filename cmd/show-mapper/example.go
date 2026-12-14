package main

// exampleConfig is written by `show-mapper config init`.
// Keep it in sync with show-mapper.example.yaml at the repo root and with
// config struct field names (both are YAML-marshaled from config.Config).
const exampleConfig = `# show-mapper configuration — full annotated version: show-mapper.example.yaml (repo root)
# Docs: docs/architecture.md • MIDI boards: docs/midi-devices.md • grandMA3: internal/helpers/gma3/README.md

version: 1

http:
  # Web UI + API + WebSocket. No auth yet — keep on localhost or a trusted show network.
  listen: 127.0.0.1:8484

# --- Sources: where events come from ----------------------------------------
sources:
  - id: wing                  # your instance name ([a-z0-9-])
    type: midi
    profile: apc-mini-mk2     # built-in board layout; see docs/midi-devices.md
    options:
      device: APC mini mk2    # substring of the OS port name (show-mapper midi list)

  # Game controller (Linux). "show-mapper gamepad list" / "gamepad monitor"
  # show device names and control IDs. See internal/sources/gamepad/README.md.
  # - id: pad
  #   type: gamepad
  #   pages: [main, fx]       # optional virtual pages (first = start page)
  #   options:
  #     device: 8BitDo        # substring of the kernel device name

# --- Targets: where actions go ------------------------------------------------
targets:
  - id: ma3
    type: gma3                # grandMA3 over OSC/UDP (module: internal/helpers/gma3)
    options:
      host: 192.168.1.100     # grandMA3 console/onPC IP — TODO: change me
      port: 8000              # must match the OSC row's Port in MA3 (Menu > In & Out > OSC)
      # prefix: ""            # optional; must match the MA3 OSC row Prefix

# --- Bindings: control -> action ----------------------------------------------
bindings:
  # Pad (row 0 = bottom) toggles executor 201 on page 1 (LED follows state).
  - source: wing
    control: pad-0-0
    trigger: pressed
    mode: toggle
    target: ma3
    action:
      type: preset
      preset: gma3.key
      params: { page: "1", executor: "201" }
    led: { color: green }

  # Momentary "Go" for executor 1.202.
  - source: wing
    control: pad-0-1
    trigger: pressed
    target: ma3
    action:
      type: preset
      preset: gma3.go
      params: { page: "1", executor: "202" }

  # Gamepad axis -> executor fader, or as a button above 60% (trigger: threshold).
  # - source: pad
  #   control: axis-rt
  #   trigger: value
  #   target: ma3
  #   action: { type: fader, address: /pad, range: [0, 100] }

  # Virtual page switch: no target needed. Bindings can set "page: main|fx".
  # - source: pad
  #   control: btn-rb
  #   trigger: pressed
  #   action: { type: page, pageDelta: 1 }

  # Hardware fader -> executor fader (0..100).
  - source: wing
    control: fader-1
    trigger: value
    target: ma3
    action:
      type: preset
      preset: gma3.fader
      params: { page: "1", executor: "201" }
`
