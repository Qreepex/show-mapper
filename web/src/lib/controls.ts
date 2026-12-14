// Resolving a configured source to the control inventory its board profile
// provides. Used by the bindings editor (control dropdowns) and the
// preconfigured-mapping panel. The backend resolves profiles the same way for
// /api/templates/expand - keep the rules in sync.
import type { Config, Control, Meta, ProfileConfig } from "./types";

export interface ControlOpt {
  id: string;
  label: string;
  kind: string;
}

function fromProfileConfig(p: ProfileConfig): ControlOpt[] {
  return (p.controls ?? []).map((c) => ({ id: c.id, label: c.label || c.id, kind: c.kind }));
}

function fromControls(list: Control[]): ControlOpt[] {
  return list.map((c) => ({ id: c.id, label: c.label, kind: c.kind }));
}

/** Built-in profile matching a device name (case-insensitive substring). */
export function matchBuiltinProfileId(
  meta: Meta | null,
  sourceType: string,
  device: string,
): string | undefined {
  if (!meta || !device) return undefined;
  const lower = device.toLowerCase();
  const profiles = meta.sourceTypes.find((t) => t.type === sourceType)?.profiles ?? [];
  for (const p of profiles) {
    for (const m of p.match ?? []) {
      if (lower.includes(m.toLowerCase())) return p.id;
    }
  }
  return undefined;
}

/**
 * Profile id a source actually uses: the explicit `profile`, else the first
 * built-in whose `match` substrings appear in the configured device name.
 */
export function effectiveProfileId(cfg: Config, meta: Meta | null, sourceId: string): string {
  const src = cfg.sources.find((s) => s.id === sourceId);
  if (!src) return "";
  if (src.profile) return src.profile;
  const device = String(src.options?.device ?? "");
  return matchBuiltinProfileId(meta, src.type, device) ?? "";
}

/**
 * Controls of a source. Resolution order:
 *  1. the profile it explicitly names (built-in, then user-defined),
 *  2. the built-in profile auto-detection would pick from the device name,
 *  3. the controls the running connector reports (covers profiles that need
 *     no device name, e.g. the virtual `sim` surface),
 *  4. the type's only built-in profile (single-profile connectors).
 */
export function controlsFor(
  cfg: Config,
  meta: Meta | null,
  sourceId: string,
  liveControls: Control[] = [],
): ControlOpt[] {
  const src = cfg.sources.find((s) => s.id === sourceId);
  if (!src || !meta) return [];
  const profiles = meta.sourceTypes.find((t) => t.type === src.type)?.profiles ?? [];
  const wanted = [src.profile, effectiveProfileId(cfg, meta, sourceId)].filter(Boolean);

  for (const id of wanted) {
    const builtin = profiles.find((p) => p.id === id);
    if (builtin) return fromControls(builtin.controls ?? []);
    const custom = (cfg.profiles ?? []).find((p) => p.type === src.type && p.id === id);
    if (custom) return fromProfileConfig(custom);
  }
  if (liveControls.length > 0) return fromControls(liveControls);
  if (profiles.length === 1) return fromControls(profiles[0].controls ?? []);
  return [];
}

/**
 * Triggers offered for a control of the given kind. Analog controls (axes,
 * triggers, sticks, knobs) additionally support `value` (fader) and
 * `threshold` (axis as button). An unknown/empty kind keeps every trigger
 * available, so a raw control ID typed by hand is never blocked.
 */
export function triggersForKind(
  all: string[],
  kind: string,
): { value: string; label: string }[] {
  const labels: Record<string, string> = {
    pressed: "pressed",
    released: "released",
    hold: "hold",
    value: "value (fader)",
    threshold: "threshold (axis as button)",
  };
  const analog = kind === "encoder" || kind === "fader" || kind === "";
  return all
    .filter((t) => analog || (t !== "value" && t !== "threshold"))
    .map((t) => ({ value: t, label: labels[t] ?? t }));
}
