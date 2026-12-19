# Building & releasing show-mapper

## Why CGO (and what that means)

Real MIDI device I/O uses RtMidi (C++) → Go needs **CGO** (`CGO_ENABLED=1`
plus a C/C++ toolchain). Consequence: **we do not cross-compile releases** - CI
builds each platform natively on its own runner. For day-to-day dev and all
unit tests, `CGO_ENABLED=0` compiles the whole app with a stub MIDI driver
(status shows a clear error instead of hardware access), so frontend/API work
never needs a toolchain.

Connectors that need **no** CGO on at least one platform are built pure Go, so
they work in every build:

| Connector | linux | windows | darwin |
| --- | --- | --- | --- |
| `midi` | CGO (ALSA/RtMidi) | CGO (WinMM/RtMidi) | CGO (CoreMIDI/RtMidi) |
| `gamepad` | pure Go (evdev) | pure Go (XInput, loaded from the system DLL) | **CGO** (IOKit HID) |
| `sim` (virtual) | pure Go | pure Go | pure Go |

### Per-platform code inclusion

Platform-specific code is separated by **build constraints**, so a build only
carries what its platform needs (no unused backends, no dead code, smallest
binary):

```
internal/sources/gamepad/
  gamepad.go, detect.go, codes.go, hid_usage.go   shared (all platforms)
  driver_linux.go                 //go:build linux
  driver_windows.go               //go:build windows
  driver_darwin.go                //go:build darwin && cgo
  driver_darwin_nocgo.go          //go:build darwin && !cgo
  driver_other.go                 //go:build !linux && !windows && !darwin
```

`make verify-platforms` prints the backend each OS actually compiles, and CI
fails if a foreign backend sneaks into a platform build:

```
linux          backends: driver_linux.go
windows        backends: driver_windows.go
darwin         backends: driver_darwin_nocgo.go   # +cgo: driver_darwin.go
```

`make matrix` cross-compiles every release target with CGO off and is part of
CI, so a platform-specific compile break is caught on every PR - not first at
release time.

## Build prerequisites per OS

| Target | Toolchain notes |
| --- | --- |
| linux/amd64 | `apt install build-essential libasound2-dev pkg-config` (RtMidi uses ALSA) |
| windows/amd64 | MinGW g++ (`winget install -e --id BrechtSanders.WinLibs.POSIX.UCRT` (or `choco install mingw`); CI installs per job).**Release builds link `-extldflags=-static`** - no libstdc++/libgcc/winpthread DLLs needed on end-user machines. |
| darwin/amd64, darwin/arm64 | Xcode CLT (present on GH runners); links CoreMIDI/CoreAudio frameworks |

Local builds: `make build` (CGO) / `make build-nocgo` (portable). Version info
goes in via ldflags (`internal/version`): `-X …/version.Version=0.1.0
-X …/version.Commit=<sha> -X …/version.Date=<rfc3339>`.

### Building the Windows exe yourself

| From | With MIDI (portable exe, static runtime link) | Without MIDI |
| --- | --- | --- |
| **Windows** | `winget install -e --id BrechtSanders.WinLibs.POSIX.UCRT` (or `choco install mingw`) → `make build-windows` or no make: `powershell -File scripts\dev.ps1 build` | `powershell -File scripts\dev.ps1 build-nocgo` |
| **WSL/Linux** | `sudo apt install g++-mingw-w64` → `make build-windows` | `GOOS=windows make build-nocgo` |
| one-liner (WSL) | `CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++ go build -trimpath -ldflags "-s -w -extldflags=-static" -o bin/show-mapper.exe ./cmd/show-mapper` | `CGO_ENABLED=0 GOOS=windows go build -o bin/show-mapper-nomidi.exe ./cmd/show-mapper` |

The `-extldflags=-static` bit is what makes the exe run on machines without
MinGW DLLs (`libstdc++-6.dll not found` error).

## Versioning & releases

- **Semver** via git tags `vX.Y.Z` (pre-1.0: minor = features, patch = fixes).
- **Keep [../CHANGELOG.md](../CHANGELOG.md) current**: add the release section
  (Added / Changed / Fixed / Documentation) in the release commit before
  tagging, so the tag, the changelog and the GitHub release notes agree.
- Tag on `main` → push → `.github/workflows/release.yml` runs the matrix
  (linux/amd64, linux/arm64, windows/amd64, darwin/amd64, darwin/arm64):
  per OS: install toolchain → build web (`npm ci && npm run build`) →
  `CGO_ENABLED=1 go build -trimpath -ldflags …` → package
  `show-mapper_<ver>_<os>_<arch>.{zip,tar.gz}` (+ README/LICENSE/example
  config) → `checksums.txt` → GitHub Release (auto notes).
- Practically:

  ```bash
  git tag v0.1.0 && git push origin v0.1.0   # CI does the rest
  ```

- Local snapshot (single platform): `make web && make build` - or run the
  release workflow's build step manually.

## Adding a platform

Edit `release.yml`'s matrix. Watch-outs: every entry builds **natively** with a
matching toolchain. linux/arm64 uses the hosted ARM runner
(`ubuntu-24.04-arm`). windows/arm64 isn't wired up yet: GH hosted
`windows-11-arm` runners work, but RtMidi needs a working clang-mingw
toolchain there - add when there's real demand (❗ verify `midi list` on the
resulting binary).

## Code signing / quarantine (current: unsigned)

- Missing-DLL error (`libstdc++-6.dll not found`)? That means a *dynamically linked* local build. Release binaries are self-contained (static C/C++ runtime). For local dev builds either copy MinGW's DLLs next to the exe or pass `-ldflags '-extldflags=-static'`.

- macOS: binaries are unsigned → first run: `xattr -d com.apple.quarantine`
  or right-click → Open. Notarization is a future (paid-cert) topic.
- Windows: unsigned → SmartScreen warning; same story (OV cert later).
- Linux: fine as-is; distro packages are out of scope for now.

## Self-update channel

The app can update itself from these very release assets
(`internal/updater`, `rhysd/go-github-selfupdate`): config `updates.repo`
pointing at the GitHub repo + optional `autoCheck` on startup. The updater
verifies downloads against the workflow-generated `checksums.txt`.
On Windows the replaced binary is moved aside (`show-mapper.old.exe`);
delete it once the new version runs. Keep asset naming
(`show-mapper_<ver>_<os>_<arch>.{zip,tar.gz}`) stable - the updater's asset
detection depends on it.

## CI (non-release)

`.github/workflows/ci.yml` on push/PR: gofmt-checked via golangci, `go vet`,
`go test` (CGO off), `go build` (CGO off, embeds placeholder), `npm ci`,
`npm run check` (svelte-check = 0 findings policy), `npm run build` +
final `go build` with real SPA, **generated-types freshness**
(`go tool tygo generate && git diff --exit-code`). Dependabot watches go.mod,
web/npm and actions weekly (`.github/dependabot.yml`).

## Branching & workflow

`main` = always releasable. **All changes go through a feature branch and a
PR; nothing is committed or pushed to `main` directly.** The only exception is
an urgent revert that cannot wait for review.

```bash
git switch main && git pull                      # start from current main
git switch -c fix/gamepad-deadzone               # typed branch name
git commit -m "fix(gamepad): add axis dead zone"  # reasonable, separate steps
git commit -m "test(gamepad): cover dead-zone rescaling"
git push -u origin fix/gamepad-deadzone
gh pr create --fill                              # CI must go green
gh pr merge --squash --delete-branch             # merge only when green
```

Branch names: `feat/<slug>`, `fix/<slug>`, `docs/<slug>`, `chore/<slug>`,
`deps/<slug>`. One logical change per branch.

**Split the work into reasonable commits** - each one buildable and reviewable
on its own (schema/type change → implementation → tests → docs), not a single
giant "wip" commit. Squash-merge keeps `main`'s history linear; the PR diff is
where the step-by-step story lives.

Never merge a red PR, and never bypass a failing job (`--admin`,
`--no-verify`). If CI is wrong, fix CI in its own PR first.

## Releasing is a separate, explicitly requested step

**Merging a PR never implies a release.** Do not create or push a tag unless
the user explicitly asks for it - a tag push fires `release.yml` for all five
platforms and publishes a public GitHub release.

When asked to release, in this order:

1. **Verify** on an up-to-date `main`: `make check`, `make matrix`,
   `CGO_ENABLED=1 go build ./...`, a smoke run of the binary, and
   `go tool tygo generate && git diff --exit-code -- web/src/lib/generated`.
2. **Bump any pins the change made stale** - CI/release `node-version`,
   `go-version`, toolchain versions in the workflow files. A tag is a bad place
   to discover that the release workflow cannot build the project.
3. **Write the `CHANGELOG.md` section** (see below) and land it in a commit on
   `main` - the tag, the changelog and the release notes must agree.
4. **Tag and push:** `git tag -a vX.Y.Z -m "vX.Y.Z - <headline>" && git push origin vX.Y.Z`.
5. **Verify the published artifacts**, not just green CI: download one asset,
   check it against `checksums.txt`, run `<binary> version`, and smoke-run it
   (embedded SPA serves, `/api/meta` answers).
6. **Reword the auto-generated release notes** if `generate_release_notes`
   produced only PR titles; reuse the changelog section.

Tags only on `main`. Pre-1.0: minor = features, patch = fixes.
