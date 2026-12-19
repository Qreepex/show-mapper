# show-mapper

**Bridge physical control surfaces to live-event software.** Plug in a MIDI
board (Akai APC mini mk2 out of the box, any board via custom profiles -
Elgato Stream Deck next), press a button, and things happen on your show
network: grandMA3 commands/keys/faders via OSC today, ArtNet/sACN and
timecode tomorrow.

Single Go binary. Embedded web UI for configuration. No drivers to install.

**Core is completely generic.** Sources (MIDI boards, Stream Decks…), targets
(OSC, ArtNet…) and helper modules (e.g. grandMA3 action presets) are
self-contained modules under `internal/sources|targets|helpers/<name>` - each
with its *own* README. The binary runs fine with any subset of modules
compiled in; nothing device- or console-specific lives at the top level.

```
┌──────────────┐  USB   ┌───────────────────────┐  network  ┌───────────────┐
│ APC mini mk2 ├───────►│       show-mapper      ├──────────►│  grandMA3     │
│ custom board │        │  go backend + web UI  │   OSC     │  console/onPC │
│ Stream Deck* │        │  (ws realtime config) │           └───────────────┘
└──────────────┘        └───────────────────────┘  ArtNet/sACN*, MTC/LTC*
                                                     (* roadmap)
```

## Quick start (user)

1. Grab a release for your OS
   (`show-mapper_<ver>_windows_amd64.zip`, `_linux_amd64.tar.gz`,
   `_linux_arm64.tar.gz`, `_darwin_amd64.tar.gz`, `_darwin_arm64.tar.gz`) and
   extract it anywhere - no installer.
2. Run it (`show-mapper.exe` / `./show-mapper`). On first start a minimal
   `show-mapper.yaml` is generated automatically next to it, and the web UI
   **opens in your browser automatically** (suppress with `-no-browser` or
   `http.openBrowser: false`).
3. The UI defaults to <http://127.0.0.1:8484>; everything else is configured
   in the web UI. Hand edits of the YAML hot-reload without a restart.

**WSL2 note:** the UI normally gets relayed to Windows localhost automatically.
If `http://localhost:8484` won't open from Windows: run `wsl --shutdown` in
Windows (fixes a wedged relay), or start with `show-mapper serve -listen
0.0.0.0:8484` inside WSL and open `http://$(hostname -I | cut -d' ' -f1):8484`
from Windows.
4. **Mappings** page: wire button presses/holds/releases/faders to actions.
   The Dashboard shows a live event ticker - great for discovering controls.

> **Do I need drivers for my APC board?** No. The APC family (and almost all
> USB MIDI controllers) are *USB-MIDI class-compliant*: Windows (WinMM),
> macOS (CoreMIDI) and Linux (ALSA) expose them with in-box drivers.
> show-mapper talks to the OS MIDI stack via RtMidi. Each board model needs a
> **profile** (control map) in the software, not a driver - built-ins ship for
> APC mini/mk2, Akai MPD32 and MPK mini MK3; others are described per config
> or UI (docs/midi-devices.md).

## Quick start (developer)

```bash
# prerequisites: Go 1.24+, Node 22.17+; a C++ toolchain only for MIDI-enabled builds:
#   Linux/WSL: sudo apt-get install -y build-essential libasound2-dev pkg-config
#   macOS:     Xcode command line tools (xcode-select --install)
#   Windows:   winget install -e --id BrechtSanders.WinLibs.POSIX.UCRT   (or: choco install mingw)
git clone <repo> && cd show-mapper

make web          # build the Svelte 5 UI (into internal/server/dist)
make build-nocgo  # fast path: binary without MIDI hardware support
make build        # full binary with MIDI (needs gcc/clang; see docs/releasing.md)

# dev loop with hot-reload UI:
make run          # terminal 1: backend :8484 (CGO auto-enabled when a C compiler is found;else the MIDI stub + virtual Surface)
make web-dev      # terminal 2: vite dev server on :5173 (proxy /api,/ws)

make check        # vet + unit tests + svelte-check + builds (same as CI)
```

**Native Windows (no make):** use the PowerShell twin instead -
`powershell -ExecutionPolicy Bypass -File scripts\dev.ps1 <task>`
(tasks: `build`, `build-nocgo`, `web`, `run`, `test`, `check`, `midi-list`).

**No MIDI board or no C++ toolchain?** Add a source of type `sim` (Sources tab),
open the **Surface** tab and click/drag through the whole event → binding → OSC
pipeline in the browser.
Handy: `show-mapper midi list`, `show-mapper midi monitor <device>`.

## Feature status

| Area | Status |
| --- | --- |
| Sources | **MIDI** (APC mini mk2 verified; Akai MPD32, MPK mini MK3 + APC mini best-effort (TODO hardware-verification); custom boards via config/UI) · **`gamepad` game controllers** on Linux (evdev), Windows (XInput) and macOS (IOKit) - 8BitDo, Xbox, DualSense, sticks/pedals; identical control IDs everywhere · **`sim` virtual surface (in-browser board, no hardware/CGO needed)** · Stream Deck (USB HID) planned next - see TODO.md |
| Triggers/Modes | pressed · released · hold (ms) · value · **threshold** (axis as button, with hysteresis) · momentary · toggle (pad-LED feedback) |
| Mappings | single bindings · **virtual pages per source** (`binding.page` + `type: page` switch actions with next/previous/go-to, live page bar + WS sync) · **combinations** (`requires: [held controls]`) · **preconfigured mappings** (board → target templates; "all pads + buttons → executor keys" maps a whole surface in one click, behaviour follows the executor's MA3 key function) · bulk assign (ranges, counting params) |
| Targets | generic `osc` module (per-instance NIC bind via `localAddress`) · **`gma3` target type** (grandMA3 over OSC, shipped by its module) with stored preset actions (Go/GoBack/Pause/Flash/Temp/On/Off/Key/Fader/free cmd) - the editor adapts per target type |
| Realtime UI | WebSocket ticker + connector status; config hot-reload on UI save *and* disk edits |
| Config | single portable YAML (auto-detected next to the binary) · full **and per-section** UI import/export (bindings·sources·targets·boards) · hand-editable |
| Types | backend ⇄ frontend types generated from Go (`make types`, tygo) |
| Updates | optional self-update from GitHub releases (UI check + in-place install, checksum-verified) |
| Roadmap | ArtNet / sACN targets, MTC/LTC/ArtNet timecode, OSC feedback → LEDs, MIDI learn→profile wizard, hot-plug detection |

## Documentation

- **[docs/architecture.md](docs/architecture.md)** - the architecture & build plan, naming conventions, extension guides
- [docs/midi-devices.md](docs/midi-devices.md) - drivers FAQ, board profiles, adding boards
- [internal/sources/gamepad/README.md](internal/sources/gamepad/README.md) - game controllers: setup, axis-as-button, pages, combinations
- Module docs live inside modules: [`internal/targets/osc`](internal/targets/osc/README.md) (generic OSC) · [`internal/helpers/gma3`](internal/helpers/gma3/README.md) (grandMA3 setup + presets)
- [docs/protocols.md](docs/protocols.md) - REST + WebSocket reference
- [docs/releasing.md](docs/releasing.md) - versioning, CI releases, CGO per OS
- [CHANGELOG.md](CHANGELOG.md) - what changed in each release
- [CONTRIBUTING.md](CONTRIBUTING.md) · [AGENTS.md](AGENTS.md) (agent/AI-assistant guide)

## Repo layout (short)

```
cmd/show-mapper/        CLI entry (serve, config init, midi list|monitor, gamepad list|monitor, version)
internal/core/         domain model: Source/Target interfaces, registry, conductor
internal/config/       YAML config model + validation
internal/sources/midi/ MIDI connector (RtMidi, CGO-gated) + board profiles
internal/sources/gamepad/ game controllers: evdev (Linux), XInput (Windows), IOKit (macOS)
internal/targets/osc/  OSC/UDP target module
internal/helpers/gma3/ grandMA3 action-preset helper module
internal/server/         REST + WebSocket hub + embedded SPA
internal/updater/        self-update (GitHub releases, checksum-verified)
internal/version/        ldflags-stamped build info
web/                     Svelte 5 (runes) UI, SvelteKit SPA → embedded in backend
.github/workflows/     ci + release pipelines
```

*Name is tentative - only the module path needs a sweep if it changes.*

## License

MIT (see [LICENSE](LICENSE)).
