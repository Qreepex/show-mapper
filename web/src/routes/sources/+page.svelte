<script lang="ts">
  import { api } from "#lib/api.js";
  import { ConfigDraft } from "#lib/draft.svelte.js";
  import Badge from "#lib/ui/Badge.svelte";
  import Button from "#lib/ui/Button.svelte";
  import Card from "#lib/ui/Card.svelte";
  import EmptyState from "#lib/ui/EmptyState.svelte";
  import Field from "#lib/ui/Field.svelte";
  import ImportButton from "#lib/ui/ImportButton.svelte";
  import LinkButton from "#lib/ui/LinkButton.svelte";
  import NumberInput from "#lib/ui/NumberInput.svelte";
  import PageBar from "#lib/ui/PageBar.svelte";
  import PageHeader from "#lib/ui/PageHeader.svelte";
  import SaveBar from "#lib/ui/SaveBar.svelte";
  import SelectInput from "#lib/ui/SelectInput.svelte";
  import TextInput from "#lib/ui/TextInput.svelte";
  import WarningBanner from "#lib/ui/WarningBanner.svelte";
  import { onMount } from "svelte";

  const d = new ConfigDraft();
  onMount(() => d.init());

  // ---- device discovery (connector inspector API) --------------------------
  // Echoes `/api/sources/<type>/inspect`, so a connector can offer a
  // "detect device" picker without the UI hardcoding any device knowledge.
  interface DetectedDevice {
    name: string;
    path?: string;
    joystick?: string;
    vendorId?: number;
    productId?: number;
    buttons?: number;
    axes?: number;
    number?: number;
    controlIds?: string[];
  }
  let detected = $state<Record<string, DetectedDevice[]>>({});
  let detectMsg = $state<Record<string, string>>({});
  let probing = $state<Record<string, boolean>>({});

  async function detect(type: string) {
    probing = { ...probing, [type]: true };
    detectMsg = { ...detectMsg, [type]: "" };
    try {
      const res = await api.inspectSource(type);
      if (!res.ok) {
        detectMsg = {
          ...detectMsg,
          [type]: res.error ?? "detection unavailable",
        };
        detected = { ...detected, [type]: [] };
        return;
      }
      const r = res.result as
        | {
            devices?: DetectedDevice[];
            in?: DetectedDevice[];
            out?: DetectedDevice[];
          }
        | undefined;
      const list = r?.devices ?? r?.in ?? [];
      detected = { ...detected, [type]: list };
      if (list.length === 0) {
        detectMsg = {
          ...detectMsg,
          [type]:
            type === "gamepad"
              ? "No controller found. Wake it (press a button) and retry."
              : "Nothing found.",
        };
      }
    } catch (e) {
      detectMsg = { ...detectMsg, [type]: String(e) };
    } finally {
      probing = { ...probing, [type]: false };
    }
  }

  function useDetected(
    src: { options?: Record<string, unknown> },
    type: string,
    dev: DetectedDevice,
  ) {
    if (type === "gamepad" && dev.path) {
      setOpt(src, "path", dev.path);
      setOpt(src, "device", "");
    } else {
      setOpt(src, "device", dev.name);
      setOpt(src, "path", "");
    }
  }

  // ---- virtual pages -------------------------------------------------------
  function addPage(s: { pages?: string[] }) {
    if (!s.pages) s.pages = [];
    let n = s.pages.length + 1;
    let id = `page-${n}`;
    while (s.pages.includes(id)) id = `page-${++n}`;
    s.pages = [...s.pages, id];
  }
  function removePage(s: { id: string; pages?: string[] }, page: string) {
    if (!d.cfg || !s.pages) return;
    const affected = (d.cfg.bindings ?? []).filter(
      (b) => b.source === s.id && b.page === page,
    ).length;
    if (
      affected > 0 &&
      !confirm(
        `Remove page "${page}"? ${affected} binding(s) limited to it will deactivate.`,
      )
    ) {
      return;
    }
    s.pages = s.pages.filter((p) => p !== page);
    for (const b of d.cfg.bindings ?? []) {
      if (b.source === s.id && b.page === page) b.page = undefined;
      if (
        b.source === s.id &&
        b.action.type === "page" &&
        b.action.page === page
      )
        b.action.page = "";
    }
  }
  function renamePage(
    s: { id: string; pages?: string[] },
    from: string,
    to: string,
  ) {
    if (!d.cfg || !s.pages) return;
    s.pages = s.pages.map((p) => (p === from ? to : p));
    for (const b of d.cfg.bindings ?? []) {
      if (b.source === s.id && b.page === from) b.page = to;
      if (
        b.source === s.id &&
        b.action.type === "page" &&
        b.action.page === from
      )
        b.action.page = to;
    }
  }

  function num(v: unknown): number | undefined {
    return typeof v === "number"
      ? v
      : typeof v === "string" && v !== ""
        ? Number(v)
        : undefined;
  }
  function str(v: unknown): string {
    return typeof v === "string" ? v : "";
  }
  function setOpt(
    obj: { options?: Record<string, unknown> },
    name: string,
    value: unknown,
  ) {
    obj.options = { ...(obj.options ?? {}), [name]: value };
  }

  function addSource() {
    if (!d.cfg || !d.meta) return;
    const t = d.meta.sourceTypes[0];
    d.cfg.sources.push({
      id: `source-${d.cfg.sources.length + 1}`,
      type: t?.type ?? "midi",
      options: {},
    });
  }

  // Renaming an instance must carry its bindings along: otherwise every
  // mapping silently points at the old id (and the user sees a wall of
  // "unknown source" errors when saving).
  function renameSource(from: string, to: string) {
    if (!d.cfg || from === to) return;
    for (const b of d.cfg.bindings ?? []) {
      if (b.source === from) b.source = to;
    }
  }

  // All profiles for a source type: built-ins + user's custom boards.
  function profileChoices(
    sourceType: string,
  ): { value: string; label: string }[] {
    if (!d.meta || !d.cfg) return [];
    const builtin =
      d.meta.sourceTypes
        .find((t) => t.type === sourceType)
        ?.profiles?.map((p) => ({
          value: p.id,
          label: `${p.id} - ${p.name}`,
        })) ?? [];
    const custom = (d.cfg.profiles ?? [])
      .filter((p) => p.type === sourceType)
      .map((p) => ({
        value: p.id,
        label: `${p.id} - ${p.name || "custom board"}`,
      }));
    return [...builtin, ...custom];
  }
</script>

<PageHeader title="Sources">
  <Button variant="primary" onclick={addSource}>+ Add source</Button>
  <LinkButton
    href={api.exportSectionURL("sources")}
    download="show-mapper-sources.yaml"
  >
    ⭳ Export
  </LinkButton>
  <ImportButton onfile={(f) => d.importSection(f)} />
</PageHeader>

{#if !d.cfg || !d.meta}
  <p class="muted">Loading…</p>
{:else}
  <SaveBar onsave={() => d.save()} msg={d.msg} />

  <WarningBanner
    cfg={d.cfg}
    onfix={() => {
      if (!d.cfg) return;
      const ids = new Set(d.cfg.sources.map((s) => s.id));
      d.cfg.bindings = (d.cfg.bindings ?? []).filter((b) => ids.has(b.source));
    }}
  />

  {#if d.cfg.sources.length === 0}
    <EmptyState>
      <p>
        No sources yet. Sources are event producers: MIDI boards, virtual
        surfaces, …
      </p>
      <Button variant="primary" onclick={addSource}>
        + Add your first source
      </Button>
      <p class="muted">
        For development without hardware/CGO: pick type <code>sim</code> - then
        play it on the <a href="/surface">Surface</a> tab.
      </p>
    </EmptyState>
  {/if}

  {#each d.cfg.sources as s, i (i)}
    <Card title="Source">
      {#snippet actions()}
        <Button
          variant="danger"
          onclick={() => d.cfg && d.cfg.sources.splice(i, 1)}
        >
          ✕ remove
        </Button>
      {/snippet}
      <div class="rowline">
        <Field label="ID">
          <TextInput
            mono
            value={s.id}
            oninput={(e: Event) => {
              const to = (e.currentTarget as HTMLInputElement).value;
              const from = s.id;
              s.id = to;
              renameSource(from, to);
            }}
          />
        </Field>
        <Field label="Type">
          <SelectInput
            value={s.type}
            options={d.meta.sourceTypes.map((t) => t.type)}
            onchange={(e: Event) => {
              s.type = (e.currentTarget as HTMLSelectElement).value;
              s.profile = undefined;
            }}
          />
        </Field>
        {#if profileChoices(s.type).length > 0}
          <Field label="Board profile" grow>
            <SelectInput
              value={s.profile ?? ""}
              allowEmpty="(auto-detect from device name)"
              options={profileChoices(s.type)}
              onchange={(e: Event) => {
                const v = (e.currentTarget as HTMLSelectElement).value;
                s.profile = v || undefined;
              }}
            />
          </Field>
        {/if}
      </div>
      <div class="rowline">
        {#each d.meta.sourceTypes.find((t) => t.type === s.type)?.options ?? [] as f (f.name)}
          <Field label={f.label} hint={f.help} grow={f.type === "text"}>
            {#if f.type === "number"}
              <NumberInput
                value={num(s.options?.[f.name]) ?? num(f.default)}
                oninput={(e: Event) =>
                  setOpt(
                    s,
                    f.name,
                    Number((e.currentTarget as HTMLInputElement).value),
                  )}
              />
            {:else}
              <TextInput
                value={str(s.options?.[f.name]) || str(f.default)}
                placeholder={f.help ?? ""}
                oninput={(e: Event) =>
                  setOpt(
                    s,
                    f.name,
                    (e.currentTarget as HTMLInputElement).value,
                  )}
              />
            {/if}
          </Field>
        {:else}
          <span class="muted">No options for type {s.type}.</span>
        {/each}
      </div>
      <PageBar
        source={s.id}
        pages={s.pages ?? []}
        onadd={() => addPage(s)}
        onremove={(p) => removePage(s, p)}
        onrename={(from, to) => renamePage(s, from, to)}
      />

      {#if ["midi", "gamepad"].includes(s.type)}
        <div class="detect">
          <Button
            variant="ghost"
            onclick={() => detect(s.type)}
            disabled={probing[s.type]}
          >
            {probing[s.type] ? "scanning…" : "🔍 Detect devices"}
          </Button>
          {#if detectMsg[s.type]}
            <span class="muted tiny">{detectMsg[s.type]}</span>
          {/if}
          {#if (detected[s.type] ?? []).length > 0}
            <div class="devices">
              {#each detected[s.type] as dev (dev.path ?? dev.name)}
                {@const wantPath = String(s.options?.path ?? "")}
                {@const wantName = String(
                  s.options?.device ?? "",
                ).toLowerCase()}
                {@const isCurrent =
                  s.type === "gamepad"
                    ? wantPath !== ""
                      ? wantPath === (dev.path ?? "")
                      : wantName !== "" &&
                        dev.name.toLowerCase().includes(wantName)
                    : wantName !== "" &&
                      dev.name.toLowerCase().includes(wantName)}
                <button
                  class="device"
                  class:current={isCurrent}
                  onclick={() => useDetected(s, s.type, dev)}
                >
                  <strong>{dev.name}</strong>
                  {#if dev.path}<span class="mono small">{dev.path}</span>{/if}
                  {#if dev.buttons !== undefined || dev.axes !== undefined}
                    <span class="muted small">
                      {dev.buttons ?? 0} buttons · {dev.axes ?? 0} axes
                    </span>
                  {/if}
                  {#if dev.vendorId !== undefined}
                    <span class="mono small muted">
                      {dev.vendorId.toString(16).padStart(4, "0")}:{(
                        dev.productId ?? 0
                      )
                        .toString(16)
                        .padStart(4, "0")}
                    </span>
                  {/if}
                  {#if isCurrent}<Badge variant="ok">in use</Badge>{/if}
                </button>
              {/each}
            </div>
            <div class="row mt">
              {#if s.type === "gamepad"}
                <LinkButton href="/surface">
                  Show live input on the Surface tab
                </LinkButton>
                <span class="muted small">
                  CLI: <code>show-mapper gamepad list</code> ·
                  <code>show-mapper gamepad monitor</code>
                </span>
              {:else}
                <span class="muted small">
                  CLI: <code>show-mapper midi monitor</code>
                </span>
              {/if}
            </div>
          {/if}
        </div>
      {/if}

      {#if s.type === "midi"}
        <p class="muted">
          Unknown buttons show as <code>note:NN</code>/<code>cc:NN</code> in the
          Dashboard ticker - or create a <a href="/boards">custom board</a> /
          use
          <code>show-mapper midi monitor</code>.
        </p>
      {:else if s.type === "gamepad"}
        <p class="muted tiny">
          Axes (<code>axis-lx</code>, <code>axis-lt</code>…) can be mapped as
          faders (<code>value</code>) or as buttons (<code>threshold</code>,
          page
          <a href="/mappings">Mappings</a>). Buttons are <code>btn-a</code>,
          <code>btn-lb</code>, <code>btn-up</code>…
        </p>
      {/if}
    </Card>
  {/each}
{/if}

<style>
  .detect {
    margin: 0.5rem 0;
  }
  .devices {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
  .device {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    align-items: flex-start;
    text-align: left;
    background: var(--panel-2);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: 0.45rem;
    padding: 0.45rem 0.7rem;
    font: inherit;
    cursor: pointer;
  }
  .device:hover {
    border-color: var(--accent);
  }
  .device.current {
    border-color: var(--ok);
  }
  .small {
    font-size: 0.75rem;
  }
  .tiny {
    font-size: 0.8rem;
  }
</style>
