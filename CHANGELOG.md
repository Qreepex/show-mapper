# Changelog

All notable changes to show-mapper. Format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); the project uses
[semantic versioning](https://semver.org/) (`vMAJOR.MINOR.PATCH`, pre-1.0:
minor = features, patch = fixes).

## [0.2.5] - 2026-12-19

A reliability release for live use: it fixes the reported WebSocket crash and
the crash/teardown bugs found while fixing it, and isolates every goroutine the
app starts. No config schema, wire-protocol or asset-naming change, so an
in-place self-update is safe.

The reported crash was a WebSocket client being unregistered twice ("`close of
closed channel`", recovered by net/http so the process survived but the
connection and its goroutines leaked). Fixing it turned up more
crash/teardown bugs in the same class, all fixed here.

### Fixed

- **WebSocket double-unregister panic** (`internal/server/hub.go`). A slow
  client dropped by `Broadcast` and the same client's reader loop both called
  `removeLocked`, which closed an already-closed channel. Client removal is now
  idempotent (membership check + `removed` flag), the queue is closed exactly
  once, and every enqueue checks the same flag while holding the hub lock.
  Reproduced against the previous code (identical stack, then a hang), covered
  by `TestHubEnqueueAndDropAreIdempotent`,
  `TestHubFloodWithVanishingClients` and `TestHubChurnUnderBroadcastStorm`.
- **`Broadcast` could block the whole hub.** Payload marshalling happened under
  the hub mutex and `Close()` (up to a 5 s handshake) was called while holding
  it. Marshalling moved out of the lock and dropping now uses `CloseNow`.
- **Dead WebSocket clients accumulated.** Half-open connections (lid closed,
  wifi drop) were never reaped; clients are now pinged every 30 s and dropped
  if they do not answer within 10 s. Writer and keepalive goroutines are joined
  before the handler returns, so nothing outlives a connection.
- **Concurrent config reloads could panic the process.** A UI save (`PUT
  /api/config`) racing the fs-watcher reload could run `WaitGroup.Add`
  concurrently with `Wait` ("sync: WaitGroup misuse"). `Reload` is now
  serialized by a dedicated mutex; instance goroutines receive their context as
  an argument instead of reading the (replaced) `c.ctx`.
- **`Reload` before `Run` orphaned instances forever**, hanging every later
  shutdown. A pre-`Run` reload now only swaps the config; instances start in
  `Run`. Covered by `TestReloadBeforeRunDoesNotOrphanInstances`.
- **A failed config save left runtime and file disagreeing.** Save order is now
  validate -> reload -> write -> broadcast, with a rollback of the runtime if
  the write fails.
- **A hold timer could fire after shutdown** and send into a closed instance; it
  now returns early once the conductor context is cancelled.
- **Teardown ran connector `Close()` while holding the config mutex**, and
  `shutdownInstancesLocked` silently unlocked/re-locked `c.mu` behind its
  caller's back. Teardown now snapshots what it needs, closes outside the lock,
  and the "caller holds `reloadMu`" contract is explicit.
- **`removeLocked` nil-dereferenced** on a client without a connection.

### Added

- `internal/safe`: tiny panic-containment helpers (`Recover`, `Go`, `Result`,
  `Value`, `ValueOK`) that log the panic together with a stack trace.
- Panic isolation for everything the app starts: HTTP handlers (now answer a
  JSON 500 instead of dropping the connection), the RtMidi native callback,
  gamepad read/poll/pump goroutines, config-reload timers, the startup update
  check, hold timers, `Target.Send`, LED feedback, connector `Close`, and the
  per-connector `Status`/`Controls` calls used by the UI snapshot.

### Documentation

- `docs/architecture.md` §8.1 documents the failure-containment model and the
  reload ordering guarantees; `docs/protocols.md` documents WS liveness pings
  and the JSON error shape for internal (500) failures.

## [0.2.4] - 2026-12-19

A process release: the project's contribution rules are now written down and
enforced by the PR template, instead of existing only as a one-line note in
`docs/releasing.md`. Documentation only - no code, schema or wire change, so an
in-place self-update is safe.

### Documentation

- **Feature-branch + PR workflow is now mandatory and documented for every
  audience.** All changes go through a typed feature branch
  (`feat/`, `fix/`, `docs/`, `chore/`, `deps/`), split into reasonable
  self-contained commits, then a PR that is squash-merged only when CI is
  green. Direct commits or pushes to `main` are not allowed; the sole exception
  is an urgent revert that cannot wait for review. Previously this lived in a
  single sentence under `docs/releasing.md` and was absent from the agent
  instructions entirely.
- **Releasing is a separate, explicitly requested step.** Merging a PR never
  implies a release: a tag push fires the five-platform release workflow and
  publishes publicly. `AGENTS.md`, `CONTRIBUTING.md` and
  `.github/PULL_REQUEST_TEMPLATE.md` now say so, and `docs/releasing.md` grew a
  step-by-step release checklist (verify, bump stale workflow pins, changelog
  commit, tag, then verify the published artifacts rather than trusting green
  CI).
- `docs/releasing.md`'s two-line Branching note was expanded into a full
  workflow section with a concrete command loop.

## [0.2.3] - 2026-12-19

A maintenance release: the whole web toolchain moved up a major generation,
and the dependency upgrades that could not land one-by-one (they were
mutually incompatible) went in together. No behaviour change - the UI, the
wire protocol, the config format and the release asset naming are untouched,
so an in-place self-update is safe.

### Changed

- **Web toolchain upgraded two majors: SvelteKit 2 → 3, Vite 6 → 8,
  `@sveltejs/adapter-static` 3 → 4, `@sveltejs/vite-plugin-svelte` 5 → 7,
  TypeScript 5.9 → 7.1** (plus Svelte 5.61.1 and svelte-check 4.8.1). These
  arrived as four separate dependency bumps that could not be merged on their
  own: Vite 8 needs vite-plugin-svelte 7, adapter-static 4 needs SvelteKit 3,
  and TypeScript 7 is outside SvelteKit 2's supported range. They are now one
  coordinated upgrade instead of a permanently red dependency queue.
- **SvelteKit 3 config moved out of `svelte.config.js`** into `vite.config.ts`
  via `sveltekit({ ... })`; the file is gone. Kit 3 also dropped the `$lib`
  alias, so the UI's internal imports use Node subpath imports (`#lib/*`,
  mapped in `web/package.json`) instead. Contributor-facing only: the built
  SPA and everything the backend serves are unchanged.
- **Node 22.17+ is now required to build the UI** (SvelteKit 3's minimum); CI
  and the release workflow use Node 24. Runtime users are unaffected - the
  built SPA ships inside the binary.

### Fixed

- **Clears the outstanding web dependency advisories, including a
  high-severity SvelteKit one** (untrusted-site open redirect via enhanced
  form submission, plus XSS/DoS/privacy advisories and a vulnerable `cookie`
  dependency). SvelteKit 2 could not pick these fixes up; `npm audit` now
  reports 0 vulnerabilities.

### Documentation

- `docs/architecture.md` §6 documents the SvelteKit 3 config location and the
  `#lib` subpath-import convention (including the explicit extensions the Node
  resolver requires), and the Node prerequisite is updated in `README.md`,
  `CONTRIBUTING.md` and the `Makefile`.

## [0.2.2] - 2026-12-18

Page switches were implemented end to end but could not be reached from the
Mappings editor as soon as the target shipped helper actions - which is the
normal case for a grandMA3 setup.

### Fixed

- **Page switches can now be bound for every source, including grandMA3
  targets.** The editor only offered `action.type: page` inside the raw action
  form, and that form is never rendered for a target that ships helper actions
  (`gma3`) - such a binding always stayed in the preset branch. The pages
  existed, the page bar switched them, but no controller button could. The
  action dropdown now lists **⇄ Page switch** next to the target's functions,
  and the page form offers next / previous / go-to. Switching back to a
  grandMA3 function works without re-picking a target.
- Switching a binding's action type no longer leaves stale fields behind
  (`preset`/`params`/`range` from the previous type were persisted to YAML and
  reappeared when switching back).
- The page-switch form now warns when the source declares no pages (the action
  would silently do nothing).

### Added

- **⇄ Add page switch** on the Mappings page creates a "next page" binding in
  one click. A page switch is handled by the conductor and needs no target, so
  the editor also stops blocking itself when only sources are configured (it
  previously demanded both a source and a target before showing anything).

## [0.2.1] - 2026-12-18

A gamepad fix: analog axes no longer fire bindings on axes you are not moving.

### Fixed

- **Gamepad stick noise no longer fires spurious bindings.** Pushing a stick
  along one axis also nudged the other by a few percent (mechanical slop plus
  sensor cross-talk), and an untouched stick wandered around its centre. Both
  produced a steady stream of axis events that triggered bindings on axes the
  user never moved. Axis values now pass a **dead zone** (`deadZone`, default
  8% around rest) and a **jitter threshold** (`stickJitter`, default 1% minimum
  change per event) before they are published. Both are per-source options and
  can be set to `0` for raw behaviour; one-sided triggers keep their full
  travel. The dead zone rescales the remaining travel instead of clamping, so
  there is no jump when the stick leaves it and full deflection still reaches
  0/1. Centring is decided by the **control** (`axis-lx/ly/rx/ry`, wheel,
  rudder), not by the shape of the value range, so pads that report a centred
  stick as `0..255` with the rest at 128 are covered too. Filtering lives in
  the shared connector layer, so all three backends behave identically.

### Changed

- The gamepad connector's status line now reports the effective axis filters
  (e.g. `11 buttons, 8 axes, dead zone 8%, jitter 1%`), so whether a running
  build filters its axes is visible in the UI instead of inferred from logs.

## [0.2.0] - 2026-12-14

Game controllers on all three platforms, and three generic mapping features
(virtual pages, axis-as-button thresholds, held-control combinations) that
every source benefits from.

### Added

- **Game controller source (`gamepad`) on Linux, Windows and macOS**: any
  controller - an 8BitDo pad on its 2.4 GHz dongle, an Xbox/DualSense pad, a
  flight stick or a pedal set - as a full event source. One connector, native
  backends per platform: **evdev** (Linux, pure Go), **XInput** (Windows, pure
  Go via runtime DLL loading) and **IOKit HID** (macOS, CGO). Buttons
  (`btn-a`, `btn-lb`, `btn-up`…), sticks and triggers as normalized axes
  (`axis-lx`, `axis-rt`…), d-pads decoded into four buttons, and a
  capability-derived inventory per device. `show-mapper gamepad list|monitor`,
  `GET /api/sources/gamepad/inspect` detection, and a live input view on the
  Surface tab. Control IDs are identical on every platform, so a config moves
  between machines unchanged. See
  [internal/sources/gamepad/README.md](internal/sources/gamepad/README.md).
- **Axis as a button (`trigger: threshold`)**: an analog control fires a press
  edge at `threshold.level` and a release edge at `level - hysteresis`, so
  triggers/sticks can drive key-style actions without chatter. Generic - works
  for MIDI faders and encoders too.
- **Virtual pages per source** (generic, any connector type): declare
  `pages: [main, fx, …]`, limit bindings with `page:`, and switch pages with
  the conductor-local `type: page` action (`page` / `pageDelta`, wrapping).
  Page-specific bindings shadow global ones; the active page streams over the
  WebSocket (`source.page`) and can be switched from the UI (`client.page`).
  New page bar in Mappings/Sources/Surface.
- **Control combinations (`requires`)**: a binding can require other controls
  of the same source to be held (digital buttons or axes above threshold), so
  “press A alone” and “hold LB then press A” do different things. Conditional
  bindings take precedence over the plain one when their conditions are met.

### Changed

- Mappings editor reworked for large surfaces: per-source page overview with
  live page, source/page filters, “broken bindings only” filter, summary
  counters, analog/filter-aware trigger lists, and inline threshold/requires/
  page-action editors.
- Sources editor gained device detection (MIDI + gamepad) and per-source page
  management; the Surface tab now shows connected controllers live.
- Builds are now platform-split: platform-specific code lives behind build
  constraints, so each OS binary carries only its own gamepad backend (and
  macOS only when built with CGO, which release builds are). New
  `make matrix` / `make verify-platforms`, and CI builds every release target
  on each PR plus a CGO-enabled Linux build.

### Fixed

- Gamepad face buttons follow the physical layout: `btn-y` is the top button
  and `btn-x` the left one (Xbox labelling). The evdev table had them swapped,
  which also made the macOS/Windows IDs disagree with Linux.

### Docs

- New `internal/sources/gamepad/README.md` (setup, controls, threshold, pages,
  combinations, recipes, troubleshooting); architecture/protocols/README and
  both example configs updated.

## [0.1.0] - 2026-12-03

Board coverage for a second controller family, one-click mappings for a whole
surface, and two fixes that made mappings misbehave in a live show.

### Added

- **Akai MPD32 board profile** (`akai-mpd32`): pads in 4 banks
  (`pad-a-0-0` … `pad-d-3-3`), knobs K1–K8 (`knob-1..8`), faders F1–F8
  (`fader-1..8`), switches S1–S8 (`button-s1..s8`) and the transport keys.
  Numbers follow Akai's factory-preset documentation; marked
  `TODO(hardware)` until verified with `make midi-list` /
  `show-mapper midi monitor`.
- **Preconfigured mappings** (binding templates) on the Mappings page: pick a
  board, a target and a mapping, fill in page/first executor/step, preview and
  apply. `gma3.pads-buttons-to-keys` maps **every pad and every button** of the
  board onto consecutive executor keys in one click (APC mini: 81 bindings,
  MPD32: 77, MPK mini: 41). Also `pads-to-keys`, `buttons-to-keys`,
  `faders-to-executors`, `encoders-to-faders`. Templates come from helper
  modules (`core.RegisterBindingTemplate`) and expand server-side
  (`POST /api/templates/expand`) into ordinary, editable bindings.
- **Config warnings** (`GET /api/config/warnings`, also returned by
  `PUT /api/config`): non-fatal config problems, e.g. bindings pointing at a
  renamed/deleted source. Shown live on the Sources, Targets and Mappings
  pages with a one-click "remove orphaned bindings" action.
- `/api/meta` now exposes `templates` and the profiles' `match` patterns.

### Changed

- Pads and buttons in the preconfigured mappings use the existing
  **"grandMA3: executor key (press/release)"** action (value `1` on press, `0`
  on release), so the key function configured on the console decides the
  behaviour: Go+ advances, Toggle latches, Flash flashes while held, Temp
  temps. Nothing has to be duplicated in show-mapper.
- Renaming a source or target id now carries its bindings along, so mappings
  no longer silently point at the old id.
- `count` on a mapping defaults to `0` = all matching controls (whole surface
  instead of one bank). The master fader is excluded from the fader bank.

### Fixed

- **One-shot commands fired twice per press.** A momentary binding repeated its
  *press* payload on the release edge when no release payload was configured,
  so a pad mapped to `Go+ Page 1.201` advanced the executor twice. Release now
  only sends an explicitly configured release payload (`Key 0`, `Flash Off`);
  `trigger: released` bindings keep their press-payload fallback.
- **Renaming or deleting an instance made the config unsavable.** Dangling
  source/target references were fatal validation errors (one per binding, so a
  16-binding mapping produced 16 errors and blocked every save). They are now
  warnings; `Validate()` only rejects what cannot be interpreted.
- **MPK mini MK3 pads and knobs had the wrong control kinds** (pads were
  `button`, knobs were `fader`), so no pad mapping matched the MPK and the knob
  bank was indistinguishable from a fader bank. Pads are now `pad`, K1–K8 are
  `encoder`.

### Documentation

- MPD32 profile reference, per-board mapping coverage table, the control-id
  conventions the templates rely on, corrected MPK section, released-trigger
  semantics, and the new HTTP endpoints.

## [0.0.8]

- `feat: add bulk mapping creation`

## [0.0.7]

- `fix(midi): MPK mini MK3 profile corrected to hardware-measured map`

## [0.0.6]

- `fix(core): momentary press bindings deliver release side; crash hardening`

## [0.0.5]

- `fix(gma3): drop duplicate gma3.temp registration (runtime init panic)`

## [0.0.4]

- `fix(gma3): correct MA3 OSC command syntax for all keyword presets`

## [0.0.3]

- `fix(ci): statically link C/C++ runtime into windows release binary`

## [0.0.2]

- `fix(ci): darwin-amd64 runner label macos-13 -> macos-15-intel`

## [0.0.1]

- Initial tagged release: MIDI sources (APC mini, APC mini mk2), OSC/
  grandMA3 target with action presets, embedded web UI, config import/export,
  self-update checker.
