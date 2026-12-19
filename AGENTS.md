# AGENTS.md - working agreement for AI agents & contributors in this repo

Read this before touching code. Deeper background lives in `docs/architecture.md`.

## What this is

`show-mapper`: a Go backend that bridges control surfaces (MIDI boards now,
Stream Decks next) to show-software targets (grandMA3 over OSC now; ArtNet/
sACN + timecode later), with an embedded Svelte 5 web UI (SPA) for realtime
configuration. Everything is config-file driven; the UI edits the same file
via `PUT /api/config`.

## Commands (Makefile is the source of truth)

| Task | Command | Notes |
| --- | --- | --- |
| Build (full, MIDI) | `make build` | needs C/C++ toolchain (RtMidi is C++) |
| Build (fast, no MIDI) | `make build-nocgo` | `CGO_ENABLED=0`, works everywhere |
| Run backend | `make run` | serves :8484; placeholder UI until `make web` |
| Frontend build | `make web` | outputs into `internal/server/dist/` (embedded) |
| Frontend dev | `make web-dev` + `make run` | vite on :5173 proxied to :8484 |
| Tests + vet | `make test` / `make vet` | always `CGO_ENABLED=0` for tests |
| Full local CI | `make check` | vet, tests, svelte-check, builds |
| Lint | `make lint` | golangci-lint (config: `.golangci.yml`) |

CI runs: `go vet`, `go test`, `go build` (CGO off), `npm run check`, `npm run build`, golangci-lint. **Keep `make check` green.**

## Git workflow (mandatory - no direct commits to `main`)

Every change goes through a **feature branch + PR**, never a direct commit or
push to `main`. This applies to agents and humans alike; the only exception is
a revert that must land faster than a PR can be reviewed (say so in the commit).

1. **Branch** off an up-to-date `main` with a typed name:
   `feat/<slug>`, `fix/<slug>`, `docs/<slug>`, `chore/<slug>`, `deps/<slug>`.
   One logical change per branch - do not bundle unrelated fixes.
2. **Commit in reasonable, self-contained steps** (conventional commits, see
   naming below). Each commit should build and be reviewable on its own, so a
   reviewer can follow the change: schema/type change → implementation →
   tests → docs. Squash-merge keeps `main` history tidy, but do not write one
   giant "wip" commit instead of splitting real steps.
3. **Open a PR** describing what and why, listing the verification actually
   run (`make check`, CI job names, manual/hardware checks). CI must be green.
4. **Merge the PR** (squash) once green. Never merge a red PR and never bypass
   a failing job with `--admin` or `--no-verify`.
5. **Only after the merge, and only when the user explicitly asks to release:**
   build, tag, and release.

### Release is a separate, explicit step

**Never tag, push a tag, or publish a release unless the user explicitly asks
for it in that conversation.** Do not treat "finish the task", "ship it", or a
merged PR as release permission - a tag fires `.github/workflows/release.yml`
for all five platforms and publishes a public GitHub release.

When asked to release: verify first (`make check`, `make matrix`, `CGO_ENABLED=1 go build`,
smoke-run the binary, `go tool tygo generate` fresh), then add the
`CHANGELOG.md` section, bump any workflow pins the change requires, land that
in a commit, and only then create the annotated tag on `main`. After the
workflow finishes, verify the **published artifacts** (checksum + `version` +
a smoke run), not just that CI went green. Full procedure:
`docs/releasing.md`.

## Architecture invariants (do not break)

0. **Core is generic; modules are self-contained.** No device/vendor/console
   names in core code, core docs, or top-level README. Every module
   (`internal/sources/<x>`, `internal/targets/<x>`, `internal/helpers/<x>`)
   carries its **own** README.md. The app must boot with zero modules
   compiled; removing a module = deleting one import in `cmd/show-mapper/main.go`.
1. **`internal/core` owns the domain model and must not import connectors.**
   Sources/targets register via `core.RegisterSource/RegisterTarget` from their
   package `init()`; `cmd/show-mapper/main.go` imports connectors (one blank
   import per connector).
2. **Connector packages are self-contained**: `internal/sources/<type>`,
   `internal/targets/<type>`. No cross-imports between connectors.
3. **Hardware access is build-tagged.** Anything needing a C/C++ stack
   (RtMidi: `driver_cgo.go`) has a `driver_nocgo.go` twin so
   `CGO_ENABLED=0 go build ./... && go test ./...` *always* works. The stub
   returns a **permanent** error (`core.PermanentError`) - the conductor then
   reports instead of retry-looping.
4. **Config is validated twice**: structurally in `config.Validate()` and at
   instance creation (unknown connector/profile → per-instance `error`
   status, never a process crash).
5. **One wire format to the UI**: WS `Envelope{type, ts, data}` with
   dot-namespaced types (`docs/protocols.md`). Broadcast via `core.Sink` only;
   core knows nothing about net/http.
6. **ES: The UI never hardcodes connector knowledge.** It renders from
   `/api/meta` (connector types, option field specs, device profiles,
   enumerations). Adding a connector automatically surfaces in the UI.

## Svelte rules (hard requirements, from global policy)

- **Svelte 5 runes only**: `$state`, `$derived`, `$effect`, `$props()`.
  Forbidden: `$:` statements, `export let`, `on:click` directives (use
  `onclick={...}`), `createEventDispatcher`, `<slot>` for new components
  (use `{#snippet}`/`{@render}`), svelte stores (`writable/derived`) - shared
  state lives in `.svelte.ts` modules with runes (see `web/src/lib/ws.svelte.ts`).
- **No scoped CSS in page files.** Pages compose reusable components from
  `web/src/lib/ui/` (Button, Card, Field, inputs, SaveBar, ImportButton, …);
  styles live either in `src/app.css` (tokens + base elements + utilities) or
  scoped inside the reusable component. If a UI element appears twice, it
  becomes a component.
- Component testability rule: event handlers are explicit props
  (`onchange`, `onfile`), never rest-spread surprises.
- `$app/state`, not `$app/stores`.
- svelte-check (`npm run check`) must pass with **0 errors/warnings**.

## Go rules

- `gofmt`/`go vet` clean; table-driven tests for mapping logic; keep connector
  code side-effect free outside `Connect()`.
- No new dependency without a short justification in the PR (current set:
  yaml.v3, coder/websocket, go-osc, gomidi's bundled rtmidi binding, fsnotify,
  rhysd/go-github-selfupdate, tygo as a build-time *tool*).
- **Wire types aren't written twice.** TS ⇔ Go sharing comes from tygo:
  edit the Go struct → `make types` (or `go tool tygo generate`) → commit the
  regenerated `web/src/lib/generated/*`. Never hand-edit those files; CI
  diffs them. `server/wire.go` is the WS-targeted set; config/core structs
  generate from their packages.
- Version stamping only via `internal/version` ldflags (see docs/releasing.md).

## Common recipes

### Add a target connector (e.g. ArtNet/sACN)

1. Create `internal/targets/<type>/` implementing `core.Target`
   (`ID/Type/Connect/Send/Close/Status`) + a module README.md.
2. In `init()`: `core.RegisterTarget("<type>", core.TypeInfo{...options schema...}, NewTarget)`.
3. Blank-import it in `cmd/show-mapper/main.go`.
4. Decide how `core.Action` maps to your protocol (extend `ActionConfig` in
   `internal/config` if you need new semantics - update `Validate`,
   `ActionTypes`, tests, `make types`, docs).
5. Tests + docs/architecture.md “Connectors” table + README status table.

### Add an action-preset helper module (e.g. a new console family)

1. Create `internal/helpers/<name>/` with an `init()` calling
   `core.RegisterActionPreset(...)` per preset + README.md with the console
   setup instructions. Scope presets via `TargetTypes` (e.g. `["gma3"]`).
2. A helper module may also register its own target type
   (`core.RegisterTarget("<name>", …)`) - self-contained transport code; the
   Mappings UI then renders preset fields instead of raw action forms.
   Working example: `internal/helpers/gma3` (presets + `gma3` target).
3. Blank-import in `main.go`. The UI picks everything up automatically via `/api/meta`.
4. Presets are *stored* in bindings (`type: preset` + params) and resolved at
   dispatch time.

### Add a source connector (e.g. Elgato Stream Deck) - next planned

See docs/architecture.md#adding-a-source for the full checklist incl.
HID/CGO strategy, profiles, feedback (`core.FeedbackSink` already supports
`Text`/`Icon` for display keys), and the inspector hook
(`core.RegisterInspector` → `GET /api/sources/<type>/inspect`).

### Add / fix a built-in MIDI board profile

Follow docs/midi-devices.md#adding-a-new-device - **verify against hardware**
with `show-mapper midi monitor` before merging; mark unverified data with
`TODO(hardware)` like `apcMini()` does.

### Change the WS/REST contract

Update `docs/protocols.md` + the Go structs + `make types` in the same PR.

## Naming conventions (summary; full list in architecture.md §Naming)

- Instance/profile/binding ids: `[a-z0-9][a-z0-9-]*` (enforced by config).
- Connector type names: lowercase (`midi`, `osc`, `artnet`, `streamdeck`).
- WS types: `<domain>.<action>` (`source.event`, `target.action`,
  `connector.status`, `state.snapshot`, `config.updated`, `client.*` reserved).
- Tags: `v<semver>`; release artifacts `show-mapper_<ver>_<os>_<arch>.{zip,tar.gz}`.
- Branches: `<type>/<slug>` (`feat/`, `fix/`, `docs/`, `chore/`, `deps/`);
  `main` is never pushed to directly.
- Commits: conventional (`feat(scope): …`); scopes: midi|osc|core|server|web|ci|docs.

## Gotchas collection

- `internal/server/dist/index.html` + `200.html` are committed placeholders by
  design (fresh-clone `go build` must embed *something*). Real web builds
  overwrite them - **do not commit web build output** (`.gitignore` handles
  assets; if git tracks a rebuilt placeholder, restore it).
- Windows + WinMM: a MIDI port can be opened by only one process at a time.
  If `show-mapper` can't see presses, close other tools (DawControl, DAWs, browsers).
- RtMidi port enumeration is static - hot-plug shows up after the conductor's
  5 s reconnect cycle, not instantly.
- **No CGO on your machine? Everything still testable**: a built-in virtual
  surface (source type `sim`) is playable in the browser on the **Surface**
  tab and flows the real pipeline. For real hardware access during dev:
  install MinGW-w64 (`winget install -e --id BrechtSanders.WinLibs.POSIX.UCRT`
  on Windows (or `choco install mingw`), gcc on Linux, Xcode CLT on macOS) -
  `make run` then auto-switches to CGO builds.
- **WSL2**: loopback-bound servers are relayed to Windows localhost via a
  relay that breaks occasionally; the server prints a hint when it detects
  this combo (bind detection via /proc/version). Workaround:
  `-listen 0.0.0.0:<port>` from WSL + `http://$(hostname -I | cut -d' ' -f1):<port>`.
