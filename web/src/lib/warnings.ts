// Client-side mirror of config.Warnings() (internal/config/config.go):
// non-fatal problems in the draft config, shown live in the editors so a
// dangling reference is visible *before* saving. Keep the wording aligned with
// the backend, which recomputes the same list on save.
import type { Config } from "./types";

function countBy(list: string[]): Map<string, number> {
  const m = new Map<string, number>();
  for (const id of list) {
    if (!id) continue;
    m.set(id, (m.get(id) ?? 0) + 1);
  }
  return m;
}

export function draftWarnings(cfg: Config | null): string[] {
  if (!cfg) return [];
  const sourceIds = new Set((cfg.sources ?? []).map((s) => s.id));
  const targetIds = new Set((cfg.targets ?? []).map((t) => t.id));

  const bindings = cfg.bindings ?? [];
  const missingSources = countBy(
    bindings.filter((b) => b.source && !sourceIds.has(b.source)).map((b) => b.source),
  );
  const missingTargets = countBy(
    bindings.filter((b) => b.target && !targetIds.has(b.target)).map((b) => b.target),
  );

  const out: string[] = [];
  for (const [id, n] of [...missingSources].sort((a, b) => a[0].localeCompare(b[0]))) {
    out.push(
      `${n} binding(s) reference the missing source "${id}" - they are inactive until that source exists again`,
    );
  }
  for (const [id, n] of [...missingTargets].sort((a, b) => a[0].localeCompare(b[0]))) {
    out.push(
      `${n} binding(s) reference the missing target "${id}" - they are inactive until that target exists again`,
    );
  }
  return out;
}

/** How many bindings point at a source id that no longer exists. */
export function orphanedBindings(cfg: Config | null): number {
  if (!cfg) return 0;
  const ids = new Set((cfg.sources ?? []).map((s) => s.id));
  return (cfg.bindings ?? []).filter((b) => b.source && !ids.has(b.source)).length;
}
