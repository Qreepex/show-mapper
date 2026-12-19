# API & realtime protocol

Base URL: same as the UI (default `http://127.0.0.1:8484`). Everything is JSON.
The web UI in `web/` uses exactly these endpoints - treat this file as the
contract; change code + types (`web/src/lib/types.ts`) + this doc together.

## REST

| Method | Path | Body → Response | Purpose |
| --- | --- | --- | --- |
| GET | `/api/health` | → `{ok, version, clients}` | liveness + ws client count |
| GET | `/api/meta` | → `{version, commit, sourceTypes[], targetTypes[], triggers, modes, actionTypes, controlKinds, ledStyles, presets[], templates[], customProfiles}` | everything the UI needs to render schema-agnostically (`presets` = helper-module action presets, `templates` = preconfigured mappings, `sourceTypes[].profiles[].match` = auto-detection patterns) |
| GET | `/api/config` | → `Config` | current config |
| PUT | `/api/config` | `Config` → `{ok:true, warnings?:[]}` or `400 {ok:false, errors:[...]}` | validate → persist (atomic) → hot-reload connectors → broadcast `config.updated`. Unknown JSON fields are rejected. `warnings` lists non-fatal problems (dangling source/target references); they never block the save. |
| GET | `/api/config/warnings` | → `{warnings: string[]}` | non-fatal config problems of the *current* config, one line per missing id with the number of affected bindings |
| GET | `/api/config/export` | → YAML download (`Content-Disposition: attachment`) | full config as portable YAML (2-space style, hand-editable) |
| POST | `/api/config/import` | YAML body → `{ok:true}` | replace the whole config from an uploaded YAML file (validate → persist → reload) |
| GET | `/api/config/export/sections/{section}` | → YAML download `show-mapper-<section>.yaml` | export one section (`bindings`\|`sources`\|`targets`\|`profiles`) as `kind:`-tagged YAML |
| POST | `/api/config/import/section?mode=upsert\|replace` | section YAML → `{ok, merged, count, mode}` | merge one section file: **upsert** by id/key (default) keeps unrelated entries; **replace** swaps the whole section. Validates → persists → hot-reloads |
| POST | `/api/presets/resolve` | `{id, params{}}` → `ActionConfig` | build a concrete action from a helper-module preset (e.g. `gma3.go`, `{"page":"1","executor":"201"}`) |
| POST | `/api/templates/expand` | `{template, source, target, params{}}` → `{profile, bindings: Binding[]}` | expand a **preconfigured mapping** (binding template, e.g. `gma3.pads-to-keys`) into concrete bindings for that source/target pair; the server resolves the source's board profile (explicit or auto-detected from the device name) itself. Nothing is stored: the UI merges the result into its draft and saves normally. |
| GET | `/api/system/interfaces` | → `{interfaces: NICInfo[]}` (name, mac, mtu, up, multicast, loopback, ipv4[]) | lists NICs for per-instance local bind options (e.g. OSC `localAddress`) |
| GET | `/api/update/status` | → `UpdateStatus` | last known update state (no network unless repo changed) |
| POST | `/api/update/check` | → `UpdateStatus` | query GitHub releases now; broadcasts `update.available` when newer |
| POST | `/api/update/apply` | → `{ok, message}` | download + install the detected release (checksum-verified; restart app after) |
| GET | `/api/state` | → `{connectors: [{id, kind, type, status{state, detail}, controls?, page?, pages?}], configPath}` | runtime connector snapshot (`page`/`pages` = active and declared virtual pages of a source) |
| GET | `/api/sources/{type}/inspect` | → `{ok:true, result:{...}}` or `{ok:false, error}` | connector-provided enumeration. For `midi`: `result = {in:[{number,name}], out:[…]}`; non-CGO builds return ok:false with a hint. For `gamepad`: `result = {devices:[{name, path, joystick, vendorId, productId, axes, buttons, controlIds}]}`; non-Linux builds return ok:false. 404 if the type has no inspector. |

`GET /` (anything non-`/api`, non-`/ws`) serves the embedded SPA
(adapter-static output; history fallback to `200.html`).

## WebSocket `/ws`

- Wire format (all messages): `{ "type": "<type>", "ts": "<RFC3339>", "data": {...} }`.
- Origin policy: Origin header (if present) must match Host. The UI is served
  same-origin and vite proxies `/ws` in dev, so nothing to configure.
- On connect the server immediately sends **`state.snapshot`**:
  `{version, commit, connectors[], config}`.
- Slow consumers are dropped (bounded per-client queue, 128 frames).
- Liveness: the server pings every 30 s; a client that does not answer within
  10 s is disconnected. On reconnecting, a client simply gets a fresh
  `state.snapshot`, so the UI can treat a drop as "reconnect and resync".
- A handler error never closes the socket silently: REST failures are JSON
  `{ok:false, errors:[…]}` with a real status code, including internal errors
  (500) - the UI can show them.

### Server → client message types

| type | data | when |
| --- | --- | --- |
| `state.snapshot` | `{version, commit, connectors[], config}` | once after connect |
| `source.event` | `{source, control, kind: pressed\|released\|value, value: 0..1, raw, when}` | every physical control change (incl. unmapped `note:N`/`cc:N`) |
| `target.action` | `{binding, ok, error?, action{target, kind, address, args}}` | after each dispatched action (ok=false on send failure) |
| `connector.status` | `{id, kind: source\|target, type, status{state, detail}}` | connect/error/connected transitions |
| `source.page` | `{source, page, pages[]}` | a source's active virtual page changed (page-switch binding or a UI `client.page`) |
| `config.updated` | `Config` | after a successful `PUT /api/config` (any client) |
| `update.available` | `UpdateStatus` | when an update check (startup or manual) found a newer release |

### Client → server

Messages use the same Envelope. Implemented today:

| type | data | effect |
|---|---|---|
| `client.sim` | `{source, control, kind: pressed\|released\|value, value}` | injects an event into a `sim` (virtual surface) source, flowing through normal dispatch |
| `client.page` | `{source, page}` | switches a source's live virtual page by hand (the configured start page is unchanged) |

All other inbound types are reserved for the `client.*` namespace (e.g.
feature `client.test-binding`, `client.led-test`); unknown types are ignored.

## Field/enum values

Single source of truth is the backend (`/api/meta` mirrors them):
`triggers: [pressed, released, hold, value, threshold]` · `modes: [momentary, toggle]` ·
`actionTypes: [command, value, fader, preset, page]` · `valueType: int|float` ·
`controlKinds: [pad, button, fader, encoder]` ·
`ledStyles: [none, onOff, velocity, apc2-rgb]` · status states:
`connecting|connected|disconnected|error`.

## Types

Backend ⇄ frontend types match by construction: TS interfaces are generated
from the Go structs with tygo (`make types` → `web/src/lib/generated/*`,
config: `tygo.yaml`). Hand-editing generated files is forbidden (CI checks
freshness via `git diff --exit-code`).

## Worked example

```bash
curl http://127.0.0.1:8484/api/config > cfg.json
jq '.bindings += [{source:"wing", control:"pad-0-0", trigger:"pressed",
  target:"ma3", action:{type:"command", address:"/cmd", command:"Go Executor 1.201"}}]' \
  cfg.json > cfg2.json
curl -X PUT -H 'Content-Type: application/json' --data @cfg2.json \
  http://127.0.0.1:8484/api/config   # → {"ok":true} - live-reloaded
# watch:
wscat -c ws://127.0.0.1:8484/ws
```
