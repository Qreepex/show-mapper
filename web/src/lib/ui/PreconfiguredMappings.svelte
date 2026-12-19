<script lang="ts">
  // PreconfiguredMappings expands a backend binding template into concrete
  // bindings: pick source + target + template, fill in its fields, preview,
  // apply. Expansion happens server-side (/api/templates/expand) so the
  // profile auto-detection and placeholder rules live in exactly one place.
  import { api, ApiError } from "#lib/api.js";
  import { controlsFor } from "#lib/controls.js";
  import { live } from "#lib/ws.svelte.js";
  import type {
    Binding,
    BindingTemplate,
    BindingTemplateEntry,
    Config,
    ControlKind,
    Meta,
  } from "#lib/types.js";
  import Button from "./Button.svelte";
  import Card from "./Card.svelte";
  import Field from "./Field.svelte";
  import NumberInput from "./NumberInput.svelte";
  import SelectInput from "./SelectInput.svelte";
  import TextInput from "./TextInput.svelte";

  let {
    cfg,
    meta,
    existing = [],
    onadd,
    onreplace,
    onclose,
  }: {
    cfg: Config;
    meta: Meta;
    existing?: Binding[];
    onadd: (bs: Binding[]) => void;
    /** Overwrite all bindings whose key is in `keys` with `bs`. */
    onreplace?: (bs: Binding[], keys: Set<string>) => void;
    onclose?: () => void;
  } = $props();

  function targetTypeOf(id: string): string {
    return cfg.targets.find((t) => t.id === id)?.type ?? "";
  }
  function sourceTypeOf(id: string): string {
    return cfg.sources.find((s) => s.id === id)?.type ?? "";
  }

  /**
   * Templates whose scoping matches the current source/target pair AND whose
   * control selection actually hits something on the selected board: a board
   * without encoders must not offer the "knobs -> executor faders" mapping.
   */
  function templatesFor(sourceId: string, targetId: string): BindingTemplate[] {
    const st = sourceTypeOf(sourceId);
    const tt = targetTypeOf(targetId);
    const controls = controlsFor(cfg, meta, sourceId, live.connector(sourceId)?.controls ?? []);
    return (meta.templates ?? []).filter(
      (t) =>
        (!t.sourceTypes?.length || t.sourceTypes.includes(st)) &&
        (!t.targetTypes?.length || t.targetTypes.includes(tt)) &&
        t.entries.some((e) => matchesEntry(controls, e)),
    );
  }

  /** Does any control of the board satisfy this template entry's selection? */
  function matchesEntry(
    controls: { id: string; kind: string }[],
    e: BindingTemplateEntry,
  ): boolean {
    return controls.some(
      (c) =>
        (!e.kinds?.length || e.kinds.includes(c.kind as ControlKind)) &&
        (!e.controlPrefix || c.id.startsWith(e.controlPrefix)) &&
        !(e.excludeIds ?? []).includes(c.id),
    );
  }

  let source = $state("");
  let target = $state("");
  const usable = $derived(templatesFor(source, target));
  let templateId = $state("");
  const template = $derived(usable.find((t) => t.id === templateId) ?? usable[0]);

  function defaultParams(t?: BindingTemplate): Record<string, string> {
    const out: Record<string, string> = {};
    for (const f of t?.fields ?? []) out[f.name] = f.default === undefined ? "" : String(f.default);
    return out;
  }

  let params = $state<Record<string, string>>({});
  let lastTemplate = "";

  // Keep the form in sync with the config/template without yanking the user's
  // edits: pick the first source/target once, and (re)fill the parameter form
  // only when the chosen template actually changes.
  $effect(() => {
    if (!source && cfg.sources.length > 0) source = cfg.sources[0].id;
    if (!target && cfg.targets.length > 0) target = cfg.targets[0].id;
    const id = template?.id ?? "";
    if (id !== lastTemplate) {
      lastTemplate = id;
      if (id) templateId = id;
      params = defaultParams(template);
    }
  });

  function setParam(name: string, v: string) {
    params = { ...params, [name]: v };
  }

  // ---- preview / apply -------------------------------------------------------

  let preview = $state<Binding[]>([]);
  let profile = $state("");
  let error = $state("");
  let resultMsg = $state("");

  // Fall back to what the running connector reports (e.g. the virtual `sim`
  // surface has no device name to auto-detect from).
  const liveControls = $derived(live.connector(source)?.controls ?? []);
  const noControls = $derived(controlsFor(cfg, meta, source, liveControls).length === 0);

  async function expand(): Promise<Binding[]> {
    if (!template) return [];
    try {
      const r = await api.expandTemplate({ template: template.id, source, target, params });
      profile = r.profile;
      error = "";
      preview = r.bindings;
      return r.bindings;
    } catch (e) {
      error = e instanceof ApiError ? e.errors.join("; ") : String(e);
      preview = [];
      return [];
    }
  }

  // Keep the preview in sync with the form (debounced enough by Svelte's
  // microtask batching; the endpoint is cheap and side-effect free).
  $effect(() => {
    // Touch the reactive inputs so the effect re-runs on every change.
    void template?.id;
    void source;
    void target;
    void JSON.stringify(params);
    void expand();
  });

  function keyOf(b: Binding): string {
    return `${b.source}/${b.control}/${b.trigger}`;
  }

  let result = $derived.by(() => {
    const seen = new Set(existing.map(keyOf));
    const fresh: Binding[] = [];
    let skipped = 0;
    for (const b of preview) {
      const k = keyOf(b);
      if (seen.has(k)) {
        skipped++;
        continue;
      }
      seen.add(k);
      fresh.push(b);
    }
    return { fresh, skipped };
  });

  function apply() {
    if (result.fresh.length === 0) return;
    onadd(result.fresh);
    resultMsg =
      `Added ${result.fresh.length} binding${result.fresh.length === 1 ? "" : "s"}` +
      (result.skipped ? ` - skipped ${result.skipped} already mapped control${result.skipped === 1 ? "" : "s"}` : "") +
      ". Review below, then save.";
  }

  /** Replace the bindings this template would produce (same binding keys). */
  function overwrite() {
    if (preview.length === 0 || !onreplace) return;
    onreplace(preview, new Set(preview.map(keyOf)));
    resultMsg =
      `Replaced ${preview.length} binding${preview.length === 1 ? "" : "s"} (same source/control/trigger). ` +
      "Review below, then save.";
  }

  const PREVIEW_MAX = 12;
</script>

<Card title="Preconfigured mapping">
  {#snippet actions()}
    {#if onclose}<Button variant="ghost" onclick={onclose}>✕ close</Button>{/if}
  {/snippet}

  {#if cfg.sources.length === 0 || cfg.targets.length === 0}
    <p class="muted">
      Add at least one <a href="/sources">source</a> and one <a href="/targets">target</a> first.
    </p>
  {:else}
    <div class="rowline">
      <Field label="Source">
        <SelectInput value={source} options={cfg.sources.map((s) => s.id)}
          onchange={(e: Event) => { source = (e.currentTarget as HTMLSelectElement).value; }} />
      </Field>
      <Field label="Target">
        <SelectInput value={target} options={cfg.targets.map((t) => t.id)}
          onchange={(e: Event) => { target = (e.currentTarget as HTMLSelectElement).value; }} />
      </Field>
      <Field label="Mapping" grow>
        {#if usable.length === 0}
          <span class="muted">No preconfigured mapping for this source/target combination.</span>
        {:else}
          <SelectInput value={template?.id ?? ""}
            options={usable.map((t) => ({ value: t.id, label: t.label }))}
            onchange={(e: Event) => { templateId = (e.currentTarget as HTMLSelectElement).value; }} />
        {/if}
      </Field>
    </div>

    {#if template?.help}
      <p class="muted">{template.help}</p>
    {/if}

    {#if noControls}
      <p class="warn">
        This source has no board profile (or its profile is unknown), so no controls can be
        mapped. Pick a <strong>Board profile</strong> on the <a href="/sources">Sources</a> tab -
        e.g. <code>akai-mpd32</code>, <code>apc-mini-mk2</code>, <code>mpk-mini-mk3</code>.
      </p>
    {/if}

    {#if template && template.fields.length > 0}
      <div class="rowline">
        {#each template.fields as f (f.name)}
          <Field label={f.label} hint={f.help}>
            {#if f.type === "number"}
              <NumberInput value={Number(params[f.name] ?? f.default ?? 0)}
                oninput={(e: Event) => setParam(f.name, (e.currentTarget as HTMLInputElement).value)} />
            {:else}
              <TextInput mono value={params[f.name] ?? ""} placeholder={f.help ?? ""}
                oninput={(e: Event) => setParam(f.name, (e.currentTarget as HTMLInputElement).value)} />
            {/if}
          </Field>
        {/each}
      </div>
    {/if}

    {#if error}
      <p class="err">⚠ {error}</p>
    {/if}

    {#if preview.length > 0}
      <p class="muted">
        {#if profile}Board profile: {profile} · {/if}
        {preview.length}{preview.length === 1 ? " binding" : " bindings"}
        {#if result.skipped}
          · {result.skipped} already mapped{result.fresh.length === 0 ? " - nothing to add" : ""}
        {/if}
      </p>
      <pre class="preview">
{preview
  .slice(0, PREVIEW_MAX)
  .map((b) => `${b.control}  →  ${b.mode}/${b.trigger}  ${b.action.type === "preset" ? `${b.action.preset} ` : b.action.address + " "}${JSON.stringify(b.action.params ?? {})}`)
  .join("\n")}{preview.length > PREVIEW_MAX ? `\n… and ${preview.length - PREVIEW_MAX} more` : ""}</pre>
      <div class="rowline">
        <Button variant="primary" disabled={result.fresh.length === 0} onclick={apply}>
          ⚡ Apply {result.fresh.length} binding{result.fresh.length === 1 ? "" : "s"}
        </Button>
        {#if result.skipped > 0 && onreplace}
          <Button variant="danger" onclick={overwrite}>
            ↻ Overwrite {preview.length} mapped binding{preview.length === 1 ? "" : "s"}
          </Button>
        {/if}
        {#if resultMsg}<span class="muted">{resultMsg}</span>{/if}
      </div>
    {/if}
  {/if}
</Card>

<style>
  .preview {
    background: #0c0f14;
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    padding: 0.5rem 0.7rem;
    margin: 0.4rem 0 0.8rem;
    font-size: 0.8rem;
    color: var(--muted);
    max-height: 16rem;
    overflow: auto;
    white-space: pre;
  }
  .warn {
    color: var(--warn);
    font-size: 0.9rem;
  }
  .err {
    color: var(--err);
    font-size: 0.9rem;
  }
</style>
