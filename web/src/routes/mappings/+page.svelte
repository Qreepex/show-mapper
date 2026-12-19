<script lang="ts">
  import { api } from "#lib/api.js";
  import {
    controlsFor as resolveControls,
    triggersForKind,
  } from "#lib/controls.js";
  import { ConfigDraft } from "#lib/draft.svelte.js";
  import { LED_COLORS, LED_MODES } from "#lib/options.js";
  import type {
    ActionPreset,
    ActionType,
    Binding,
    Mode,
    Trigger,
  } from "#lib/types.js";
  import BulkAssign from "#lib/ui/BulkAssign.svelte";
  import Button from "#lib/ui/Button.svelte";
  import Card from "#lib/ui/Card.svelte";
  import CheckboxInput from "#lib/ui/CheckboxInput.svelte";
  import EmptyState from "#lib/ui/EmptyState.svelte";
  import Field from "#lib/ui/Field.svelte";
  import ImportButton from "#lib/ui/ImportButton.svelte";
  import LinkButton from "#lib/ui/LinkButton.svelte";
  import NumberInput from "#lib/ui/NumberInput.svelte";
  import PageActionEditor from "#lib/ui/PageActionEditor.svelte";
  import PageBar from "#lib/ui/PageBar.svelte";
  import PageHeader from "#lib/ui/PageHeader.svelte";
  import PreconfiguredMappings from "#lib/ui/PreconfiguredMappings.svelte";
  import RequiresEditor from "#lib/ui/RequiresEditor.svelte";
  import SaveBar from "#lib/ui/SaveBar.svelte";
  import SelectInput from "#lib/ui/SelectInput.svelte";
  import TextInput from "#lib/ui/TextInput.svelte";
  import ThresholdEditor from "#lib/ui/ThresholdEditor.svelte";
  import WarningBanner from "#lib/ui/WarningBanner.svelte";
  import { onMount } from "svelte";

  const d = new ConfigDraft();
  onMount(() => d.init());

  let showBulk = $state(false);
  let showPresets = $state(false);

  // Filter/grouping for large configs: a show can easily have 100+ bindings.
  let filterSource = $state("");
  let filterPage = $state("");
  let onlyIssues = $state(false);

  function controlsFor(
    sourceId: string,
  ): { id: string; label: string; kind: string }[] {
    if (!d.cfg) return [];
    return resolveControls(d.cfg, d.meta, sourceId);
  }

  function sourceById(id: string) {
    return d.cfg?.sources.find((s) => s.id === id);
  }

  function pagesOf(sourceId: string): string[] {
    return sourceById(sourceId)?.pages ?? [];
  }

  function controlKind(sourceId: string, control: string): string {
    return controlsFor(sourceId).find((c) => c.id === control)?.kind ?? "";
  }

  function controlLabel(sourceId: string, control: string): string {
    return (
      controlsFor(sourceId).find((c) => c.id === control)?.label ?? control
    );
  }

  // ---- target-typed actions -------------------------------------------------
  // Binding targets whose type has helper-module presets (e.g. gma3) get a
  // friendly form (action dropdown + parameter fields); everything else gets
  // the generic raw fields (command/value/fader).

  function targetTypeOf(b: Binding): string {
    return d.cfg?.targets.find((t) => t.id === b.target)?.type ?? "";
  }

  function presetsFor(targetType: string): ActionPreset[] {
    return (d.meta?.presets ?? []).filter(
      (p) =>
        !p.targetTypes ||
        p.targetTypes.length === 0 ||
        p.targetTypes.includes(targetType),
    );
  }

  function presetById(id: string): ActionPreset | undefined {
    return d.meta?.presets.find((p) => p.id === id);
  }

  function defaultPresetParams(p: ActionPreset): Record<string, string> {
    const out: Record<string, string> = {};
    for (const f of p.fields) out[f.name] = String(f.default ?? "");
    return out;
  }

  /** Switch a binding between preset mode and generic/raw mode. */
  function setActionMode(b: Binding, presetId: string) {
    if (presetId === "") {
      b.action = {
        type: "command",
        address: b.action.address || "/cmd",
        command: b.action.command ?? "",
        valueType: "int",
      };
      return;
    }
    const p = presetById(presetId);
    b.action = {
      type: "preset",
      preset: presetId,
      params: p ? { ...defaultPresetParams(p) } : {},
      address: "",
      valueType: "int",
    };
  }

  function paramStr(b: Binding, name: string): string {
    const v = b.action.params?.[name];
    return v === undefined || v === null ? "" : String(v);
  }

  function addBinding() {
    if (!d.cfg) return;
    if (!d.cfg.bindings) d.cfg.bindings = [];
    const tgt = d.cfg.targets[0]?.id ?? "";
    const tpres = presetsFor(targetTypeOf({ target: tgt } as Binding));
    const action =
      tpres.length > 0
        ? {
            type: "preset" as ActionType,
            preset: tpres[0].id,
            params: defaultPresetParams(tpres[0]),
            address: "",
            valueType: "int" as const,
          }
        : {
            type: "command" as ActionType,
            address: "/cmd",
            command: "",
            valueType: "int" as const,
          };
    d.cfg.bindings.push({
      source: d.cfg.sources[0]?.id ?? "",
      control: "",
      trigger: "pressed",
      mode: "momentary",
      target: tgt,
      action,
      led: { color: "green", mode: "on" },
    });
  }

  /** Add a binding that is limited to the given page (and optionally a control). */
  function addPageBinding(sourceId: string, page: string, control = "") {
    addBinding();
    if (!d.cfg) return;
    const b = d.cfg.bindings[d.cfg.bindings.length - 1];
    b.source = sourceId;
    b.page = page;
    b.control = control;
  }

  function numdef(v: unknown): number {
    return typeof v === "number" ? v : 0;
  }

  // Analog controls (axes) additionally offer the fader/threshold triggers.
  // Shares the logic with the bulk-assign panel via lib/controls.
  function triggersFor(kind: string) {
    return triggersForKind(d.meta?.triggers ?? [], kind);
  }

  // Raw action types offered by the generic form. `page` is a conductor-local
  // action, so it is available for every binding regardless of target.
  const rawActionTypes: ActionType[] = ["command", "value", "fader", "page"];

  const RAW_ACTION_LABELS: Record<string, string> = {
    command: "command (address + string)",
    value: "value (fixed number on press/release)",
    fader: "fader (control value scaled)",
    page: "⇄ Page switch (next / previous / go to)",
  };

  // Sentinel for the page switch inside the preset-capable action dropdown.
  const PAGE_CHOICE = "__page";

  /**
   * Options of the single action dropdown. Targets with helper functions
   * (e.g. grandMA3) list their presets; the page switch is appended in every
   * case, because a page lives on the source and never needs a target.
   */
  function actionOptions(tpres: ActionPreset[]) {
    if (tpres.length > 0) {
      return [
        ...tpres.map((p) => ({ value: p.id, label: p.label })),
        { value: PAGE_CHOICE, label: RAW_ACTION_LABELS.page },
      ];
    }
    return rawActionTypes.map((t) => ({ value: t, label: RAW_ACTION_LABELS[t] ?? t }));
  }

  /** Current value of the action dropdown for a binding. */
  function actionChoice(b: Binding, tpres: ActionPreset[]): string {
    if (b.action.type === "page") return tpres.length > 0 ? PAGE_CHOICE : "page";
    if (b.action.type === "preset") return b.action.preset ?? "";
    // A raw action on a preset-capable target is a transitional state: the
    // dropdown shows "- pick a function -" instead of a foreign value.
    return tpres.length > 0 ? "" : b.action.type;
  }

  function setActionChoice(b: Binding, v: string, tpres: ActionPreset[]) {
    if (v === "page" || v === PAGE_CHOICE) {
      setRawType(b, "page");
      return;
    }
    if (v === "") {
      setActionMode(b, "");
      return;
    }
    if (tpres.length === 0 && rawActionTypes.includes(v as ActionType)) {
      setRawType(b, v as ActionType);
      return;
    }
    setActionMode(b, v);
  }

  /** Add a global "next page" binding - page switches need no target. */
  function addPageSwitch() {
    if (!d.cfg) return;
    if (!d.cfg.bindings) d.cfg.bindings = [];
    const src = d.cfg.sources[0];
    if (!src) return;
    d.cfg.bindings.push({
      source: src.id,
      control: "",
      trigger: "pressed",
      mode: "momentary",
      // Kept so the card shows the same action list as its siblings (the
      // page switch itself never sends anything to a target).
      target: d.cfg.targets[0]?.id ?? "",
      action: { type: "page", address: "", pageDelta: 1, valueType: "int" },
    });
  }

  // Every switch builds a FRESH action object: a stale `preset`/`params` or
  // `range` left over from the previous type would otherwise be persisted in
  // the YAML and re-appear when switching back.
  function setRawType(b: Binding, t: ActionType) {
    const valueType = b.action.valueType ?? "int";
    if (t === "page") {
      b.action = { type: "page", address: "", pageDelta: 1, valueType };
      // Keep b.target: a page switch does not use it, but the card keeps its
      // target's action list (e.g. grandMA3 functions) so switching back stays
      // possible without picking a target again.
      if (b.mode === "toggle") b.mode = "momentary";
      return;
    }
    const address = b.action.address || "/cmd";
    const command = b.action.command ?? "";
    const releaseCommand = b.action.releaseCommand ?? "";
    b.action = { type: t, address, command, releaseCommand, valueType };
    if (t !== "command") {
      delete b.action.command;
      delete b.action.releaseCommand;
    }
    if (t === "value") {
      b.action.pressValue = 1;
      b.action.releaseValue = 0;
    } else if (t === "fader") {
      b.action.range = [0, 100];
    }
  }

  // ---- list filtering -------------------------------------------------------

  const missingTarget = (b: Binding) =>
    b.action.type !== "page" &&
    b.target !== "" &&
    !d.cfg?.targets.some((t) => t.id === b.target);
  const missingPage = (b: Binding) =>
    !!b.page && !pagesOf(b.source).includes(b.page);

  const shown = $derived(
    (d.cfg?.bindings ?? [])
      .map((b, i) => ({ b, i }))
      .filter(({ b }) => !filterSource || b.source === filterSource)
      .filter(({ b }) => !filterPage || b.page === filterPage)
      .filter(({ b }) => !onlyIssues || missingTarget(b) || missingPage(b)),
  );

  const counts = $derived({
    total: d.cfg?.bindings.length ?? 0,
    global: (d.cfg?.bindings ?? []).filter((b) => !b.page).length,
    pageBound: (d.cfg?.bindings ?? []).filter((b) => !!b.page).length,
    combos: (d.cfg?.bindings ?? []).filter((b) => (b.requires ?? []).length > 0)
      .length,
  });

  // Renaming a page must carry the bindings along, otherwise they silently
  // stop firing (the conductor only matches declared page ids).
  function renamePage(sourceId: string, from: string, to: string) {
    if (!d.cfg) return;
    const src = sourceById(sourceId);
    if (!src?.pages) return;
    src.pages = src.pages.map((p) => (p === from ? to : p));
    for (const b of d.cfg.bindings) {
      if (b.source === sourceId && b.page === from) b.page = to;
      if (
        b.source === sourceId &&
        b.action.type === "page" &&
        b.action.page === from
      ) {
        b.action.page = to;
      }
    }
  }

  function removePage(sourceId: string, page: string) {
    if (!d.cfg) return;
    const src = sourceById(sourceId);
    if (!src?.pages) return;
    const affected = (d.cfg.bindings ?? []).filter(
      (b) => b.source === sourceId && b.page === page,
    ).length;
    if (
      affected > 0 &&
      !confirm(
        `Remove page "${page}"? ${affected} binding(s) limited to it will deactivate.`,
      )
    ) {
      return;
    }
    src.pages = src.pages.filter((p) => p !== page);
  }

  function addPage(sourceId: string) {
    if (!d.cfg) return;
    const src = sourceById(sourceId);
    if (!src) return;
    if (!src.pages) src.pages = [];
    let n = src.pages.length + 1;
    let id = `page-${n}`;
    while (src.pages.includes(id)) id = `page-${++n}`;
    src.pages = [...src.pages, id];
  }
</script>

<PageHeader title="Mappings">
  <LinkButton
    href={api.exportSectionURL("bindings")}
    download="show-mapper-bindings.yaml"
  >
    ⭳ Export
  </LinkButton>
  <ImportButton onfile={(f) => d.importSection(f)} />
</PageHeader>

{#if !d.cfg || !d.meta}
  <p class="muted">Loading…</p>
{:else}
  <SaveBar onsave={() => d.save()} msg={d.msg}>
    <Button onclick={addBinding}>+ Add binding</Button>
    <Button onclick={addPageSwitch} title="Cycles this source's virtual page">
      ⇄ Add page switch
    </Button>
    <Button variant="primary" onclick={() => (showPresets = !showPresets)}>
      {showPresets ? "✕ Close preconfigured" : "⚡ Preconfigured mapping…"}
    </Button>
    <Button onclick={() => (showBulk = !showBulk)}>
      {showBulk ? "✕ Close bulk assign" : "＋ Bulk assign…"}
    </Button>
  </SaveBar>

  <WarningBanner
    cfg={d.cfg}
    onfix={() => {
      if (!d.cfg) return;
      const srcs = new Set(d.cfg.sources.map((s) => s.id));
      const tgts = new Set(d.cfg.targets.map((t) => t.id));
      d.cfg.bindings = (d.cfg.bindings ?? []).filter(
        (b) =>
          srcs.has(b.source) &&
          (tgts.has(b.target) || b.action.type === "page"),
      );
    }}
  />

  {#if showPresets}
    <PreconfiguredMappings
      cfg={d.cfg}
      meta={d.meta}
      existing={d.cfg.bindings}
      onadd={(bs: Binding[]) => {
        d.cfg && d.cfg.bindings.push(...bs);
      }}
      onreplace={(bs: Binding[], keys: Set<string>) => {
        if (!d.cfg) return;
        // Drop the bindings this template would re-create, then append the
        // fresh ones, the rest of the mapping list stays untouched.
        d.cfg.bindings = d.cfg.bindings.filter(
          (b) => !keys.has(`${b.source}/${b.control}/${b.trigger}`),
        );
        d.cfg.bindings.push(...bs);
      }}
      onclose={() => (showPresets = false)}
    />
  {/if}

  {#if showBulk}
    <BulkAssign
      sources={d.cfg.sources}
      targets={d.cfg.targets}
      presets={d.meta.presets}
      triggers={d.meta.triggers}
      modes={d.meta.modes}
      existing={d.cfg.bindings}
      controlsOf={controlsFor}
      targetTypeOf={(id: string) =>
        d.cfg?.targets.find((t) => t.id === id)?.type ?? ""}
      onadd={(bs: Binding[]) => {
        d.cfg && d.cfg.bindings.push(...bs);
      }}
      onclose={() => (showBulk = false)}
    />
  {/if}

  {#if d.cfg.sources.length === 0}
    <EmptyState>
      <p>
        You need at least one <a href="/sources">source</a> and one
        <a href="/targets">target</a> first.
      </p>
    </EmptyState>
  {:else if d.cfg.targets.length === 0}
    <EmptyState>
      <p>
        No <a href="/targets">target</a> yet - only source-local page switches
        can be mapped until one exists.
      </p>
      <Button variant="primary" onclick={addPageSwitch}>
        ⇄ Add page switch
      </Button>
    </EmptyState>
  {:else if d.cfg.bindings.length === 0}
    <EmptyState>
      <p>
        No bindings yet. Press buttons on your board (or the <a href="/surface">
          Surface
        </a>) while watching the Dashboard ticker to discover control IDs (<code>
          pad-0-0
        </code>, <code>btn-a</code>, <code>axis-lt</code>…).
      </p>
      <Button variant="primary" onclick={addBinding}>
        + Add your first binding
      </Button>
    </EmptyState>
  {:else}
    <!-- Page overview: one strip per source, with per-page binding counts and
         the live page. Pages are the show's "layers" - keeping them visible
         here makes the mental model obvious instead of hiding it in config. -->
    {#each d.cfg.sources as src (src.id)}
      <div class="pagecard">
        <PageBar
          source={src.id}
          pages={src.pages ?? []}
          playable
          onadd={() => addPage(src.id)}
          onremove={(p) => removePage(src.id, p)}
          onrename={(from, to) => renamePage(src.id, from, to)}
        />
        {#if src.type === "gamepad"}
          <p class="muted tiny">
            Tip: bind a <em>page switch</em> to e.g. <code>btn-lb</code> + “next
            page” so one physical button cycles the controller's layout.
          </p>
        {/if}
      </div>
    {/each}

    <div class="toolbar">
      <Field label="Source">
        <SelectInput
          value={filterSource}
          allowEmpty="all sources"
          options={(d.cfg.sources ?? []).map((s) => s.id)}
          onchange={(e: Event) => {
            filterSource = (e.currentTarget as HTMLSelectElement).value;
            filterPage = "";
          }}
        />
      </Field>
      {#if filterSource && pagesOf(filterSource).length > 0}
        <Field label="Page">
          <SelectInput
            value={filterPage}
            allowEmpty="all pages"
            options={pagesOf(filterSource)}
            onchange={(e: Event) =>
              (filterPage = (e.currentTarget as HTMLSelectElement).value)}
          />
        </Field>
      {/if}
      <Field label="Show only">
        <CheckboxInput bind:checked={onlyIssues} label="broken bindings" />
      </Field>
      <span class="muted stats">
        {counts.total} binding{counts.total === 1 ? "" : "s"} · {counts.global} global
        ·
        {counts.pageBound} page-bound · {counts.combos} combination{counts.combos ===
        1
          ? ""
          : "s"}
        {#if shown.length !== counts.total}
          · showing {shown.length}
        {/if}
      </span>
    </div>

    {#if shown.length === 0}
      <EmptyState>
        <p>No bindings match this filter.</p>
      </EmptyState>
    {/if}
  {/if}

  {#each shown as { b, i } (b.id ?? i)}
    {@const tpres = presetsFor(targetTypeOf(b))}
    {@const kind = controlKind(b.source, b.control)}
    {@const isPageAction = b.action.type === "page"}
    {@const issues = missingTarget(b) || missingPage(b)}
    <Card
      title={`${b.source}:${b.control || "?"}${b.page ? ` [${b.page}]` : ""} → ${isPageAction ? "page switch" : b.target}`}
    >
      {#snippet actions()}
        {#if kind === "encoder" || kind === "fader"}
          <span class="tag">analog</span>
        {/if}
        {#if (b.requires ?? []).length > 0}
          <span class="tag combo">combo</span>
        {/if}
        {#if b.page}
          <span class="tag page">{b.page}</span>
        {:else}
          <span class="tag">global</span>
        {/if}
        <Button
          variant="danger"
          onclick={() => d.cfg && d.cfg.bindings.splice(i, 1)}
        >
          ✕ remove
        </Button>
      {/snippet}

      {#if issues}
        <p class="warnbox">
          {#if missingTarget(b)}⚠ target “{b.target}” does not exist.
          {/if}
          {#if missingPage(b)}⚠ page “{b.page}” is not declared for {b.source}.
          {/if}
          The binding is inactive.
        </p>
      {/if}

      <div class="rowline">
        <Field label="Source">
          <SelectInput
            value={b.source}
            options={d.cfg.sources.map((s) => s.id)}
            onchange={(e: Event) => {
              b.source = (e.currentTarget as HTMLSelectElement).value;
            }}
          />
        </Field>
        <Field label="Control (pick or type raw)">
          <TextInput
            mono
            list={`ctrllist-${i}`}
            value={b.control}
            placeholder="btn-a …"
            oninput={(e: Event) => {
              b.control = (e.currentTarget as HTMLInputElement).value;
            }}
          />
          <datalist id={`ctrllist-${i}`}>
            {#each controlsFor(b.source) as c (c.id)}
              <option value={c.id}>{c.label}</option>
            {/each}
          </datalist>
        </Field>
        <Field label="Trigger">
          <SelectInput
            value={b.trigger}
            options={triggersFor(kind)}
            onchange={(e: Event) => {
              b.trigger = (e.currentTarget as HTMLSelectElement)
                .value as Trigger;
            }}
          />
        </Field>
        {#if b.trigger === "hold"}
          <Field label="Hold (ms)">
            <NumberInput
              min={0}
              max={60000}
              value={b.holdMs ?? 500}
              oninput={(e: Event) => {
                b.holdMs = Number((e.currentTarget as HTMLInputElement).value);
              }}
            />
          </Field>
        {/if}
        {#if !isPageAction}
          <Field label="Mode">
            <SelectInput
              value={b.mode ?? "momentary"}
              options={d.meta.modes}
              onchange={(e: Event) => {
                b.mode = (e.currentTarget as HTMLSelectElement).value as Mode;
              }}
            />
          </Field>
          <Field label="Target">
            <SelectInput
              value={b.target}
              options={d.cfg.targets.map((t) => t.id)}
              onchange={(e: Event) => {
                b.target = (e.currentTarget as HTMLSelectElement).value;
              }}
            />
          </Field>
        {/if}
        <Field label="Page">
          <SelectInput
            value={b.page ?? ""}
            allowEmpty="all pages (global)"
            options={pagesOf(b.source)}
            onchange={(e: Event) => {
              b.page =
                (e.currentTarget as HTMLSelectElement).value || undefined;
            }}
          />
        </Field>
      </div>

      {#if b.trigger === "threshold"}
        <ThresholdEditor binding={b} />
      {/if}

      {#if kind === "encoder" || kind === "fader"}
        <p class="muted tiny">
          {controlLabel(b.source, b.control)} is analog: <code>value</code>
          sends it as a fader,
          <code>threshold</code> turns it into a button.
        </p>
      {/if}

      <RequiresEditor binding={b} controls={controlsFor(b.source)} />

      <!-- One action dropdown for every target: helper-module functions when
           the target has them (e.g. grandMA3), raw types otherwise. The page
           switch is always offered - it is handled by the conductor and needs
           no target at all. -->
      <div class="rowline">
        <Field label={tpres.length > 0 ? "Action (grandMA3)" : "Action type"}>
          <SelectInput
            value={actionChoice(b, tpres)}
            options={actionOptions(tpres)}
            allowEmpty={tpres.length > 0 ? "- pick a function -" : false}
            onchange={(e: Event) =>
              setActionChoice(
                b,
                (e.currentTarget as HTMLSelectElement).value,
                tpres,
              )}
          />
        </Field>
        {#if !isPageAction}
          <Field label="Address" grow>
            <TextInput
              mono
              value={b.action.address}
              placeholder="/cmd, /Page1/Fader201, …"
              oninput={(e: Event) => {
                b.action.address = (e.currentTarget as HTMLInputElement).value;
              }}
            />
          </Field>
          <Field label="Value type">
            <SelectInput
              value={b.action.valueType ?? "int"}
              options={["int", "float"]}
              onchange={(e: Event) => {
                b.action.valueType = (e.currentTarget as HTMLSelectElement)
                  .value as "int" | "float";
              }}
            />
          </Field>
        {/if}
      </div>

      {#if isPageAction}
        <PageActionEditor binding={b} pages={pagesOf(b.source)} />
      {:else if b.action.type === "preset"}
        {#if b.action.preset}
          <div class="rowline">
            {#each presetById(b.action.preset)?.fields ?? [] as f (f.name)}
              <Field label={f.label} hint={f.help}>
                {#if f.type === "number"}
                  <NumberInput
                    value={Number(paramStr(b, f.name)) || numdef(f.default)}
                    oninput={(e: Event) => {
                      b.action.params = {
                        ...(b.action.params ?? {}),
                        [f.name]: (e.currentTarget as HTMLInputElement).value,
                      };
                    }}
                  />
                {:else}
                  <TextInput
                    value={paramStr(b, f.name)}
                    placeholder={f.help ?? ""}
                    oninput={(e: Event) => {
                      b.action.params = {
                        ...(b.action.params ?? {}),
                        [f.name]: (e.currentTarget as HTMLInputElement).value,
                      };
                    }}
                  />
                {/if}
              </Field>
            {/each}
          </div>
          {#if presetById(b.action.preset)?.help}
            <p class="muted">{presetById(b.action.preset)?.help}</p>
          {/if}
        {/if}
      {:else if b.action.type === "command"}
        <div class="rowline">
          <Field label="Command (on press)" grow>
            <TextInput
              mono
              value={b.action.command ?? ""}
              placeholder="Go Executor 1.201"
              oninput={(e: Event) => {
                b.action.command = (e.currentTarget as HTMLInputElement).value;
              }}
            />
          </Field>
          <Field label="Command (on release, optional)" grow>
            <TextInput
              mono
              value={b.action.releaseCommand ?? ""}
              oninput={(e: Event) => {
                b.action.releaseCommand = (
                  e.currentTarget as HTMLInputElement
                ).value;
              }}
            />
          </Field>
        </div>
      {:else if b.action.type === "value"}
        <div class="rowline">
          <Field label="Press value">
            <NumberInput
              value={b.action.pressValue ?? 1}
              oninput={(e: Event) => {
                b.action.pressValue = Number(
                  (e.currentTarget as HTMLInputElement).value,
                );
              }}
            />
          </Field>
          <Field label="Release value">
            <NumberInput
              value={b.action.releaseValue ?? 0}
              oninput={(e: Event) => {
                b.action.releaseValue = Number(
                  (e.currentTarget as HTMLInputElement).value,
                );
              }}
            />
          </Field>
        </div>
      {:else if b.action.type === "fader"}
        <div class="rowline">
          <Field label="Range min">
            <NumberInput
              value={b.action.range?.[0] ?? 0}
              oninput={(e: Event) => {
                b.action.range = [
                  Number((e.currentTarget as HTMLInputElement).value),
                  b.action.range?.[1] ?? 100,
                ];
              }}
            />
          </Field>
          <Field label="Range max">
            <NumberInput
              value={b.action.range?.[1] ?? 100}
              oninput={(e: Event) => {
                b.action.range = [
                  b.action.range?.[0] ?? 0,
                  Number((e.currentTarget as HTMLInputElement).value),
                ];
              }}
            />
          </Field>
        </div>
      {/if}

      {#if b.mode === "toggle" && !isPageAction}
        <div class="rowline">
          <Field label="LED color (toggle)">
            <SelectInput
              value={b.led?.color ?? "green"}
              options={LED_COLORS}
              onchange={(e: Event) => {
                b.led = {
                  ...b.led,
                  color: (e.currentTarget as HTMLSelectElement).value,
                };
              }}
            />
          </Field>
          <Field label="LED mode">
            <SelectInput
              value={b.led?.mode ?? "on"}
              options={LED_MODES}
              onchange={(e: Event) => {
                b.led = {
                  ...b.led,
                  mode: (e.currentTarget as HTMLSelectElement).value,
                };
              }}
            />
          </Field>
        </div>
      {/if}
    </Card>
  {/each}

  {#if filterSource && pagesOf(filterSource).length > 0}
    <div class="row">
      {#each pagesOf(filterSource) as p (p)}
        <Button variant="ghost" onclick={() => addPageBinding(filterSource, p)}>
          + binding on page “{p}”
        </Button>
      {/each}
    </div>
  {/if}
{/if}

<style>
  .toolbar {
    display: flex;
    align-items: flex-end;
    gap: 0.8rem;
    flex-wrap: wrap;
    margin-bottom: 0.9rem;
    padding: 0.6rem 0.8rem;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
  }
  .stats {
    margin-left: auto;
    font-size: 0.82rem;
  }
  .tag {
    font-size: 0.7rem;
    color: var(--muted);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0.05rem 0.5rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }
  .tag.combo {
    color: var(--warn);
    border-color: color-mix(in srgb, var(--warn) 60%, transparent);
  }
  .tag.page {
    color: var(--accent);
    border-color: color-mix(in srgb, var(--accent) 60%, transparent);
  }
  .pagecard {
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    padding: 0.5rem 0.8rem;
    margin-bottom: 0.6rem;
    background: var(--panel);
  }
  .tiny {
    font-size: 0.8rem;
    margin: 0 0 0.2rem;
  }
  .warnbox {
    color: var(--warn);
    font-size: 0.85rem;
    margin: 0 0 0.5rem;
  }
</style>
