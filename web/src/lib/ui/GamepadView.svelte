<script lang="ts">
  // GamepadView shows the live state of a controller source: which buttons are
  // pressed and where each axis sits (0..1, with the same normalization the
  // connector applies). It doubles as the "learn" view while mapping: the
  // control ID under each element is exactly what a binding references.
  import { live } from "#lib/ws.svelte.js";
  import type { Control, SourceEvent } from "#lib/types.js";

  let { sourceId, controls = [] }: { sourceId: string; controls: Control[] } = $props();

  const buttons = $derived(controls.filter((c) => c.kind === "button" && !c.id.startsWith("axis-")));
  const axes = $derived(controls.filter((c) => c.id.startsWith("axis-")));

  // Live per-control state, filled from the WS stream.
  let pressed = $state<Record<string, boolean>>({});
  let values = $state<Record<string, number>>({});

  // React to the newest source event of this instance.
  $effect(() => {
    const last = live.lastEvent;
    if (!last || last.source !== sourceId) return;
    apply(last);
  });

  function apply(ev: SourceEvent) {
    if (ev.kind === "pressed") pressed = { ...pressed, [ev.control]: true };
    else if (ev.kind === "released") pressed = { ...pressed, [ev.control]: false };
    if (ev.kind === "value") values = { ...values, [ev.control]: ev.value };
  }

  function pct(v: number | undefined): number {
    return Math.round((v ?? 0) * 100);
  }
</script>

<div class="gview">
  {#if buttons.length > 0}
    <div class="buttons">
      {#each buttons as b (b.id)}
        <div class="btn" class:down={pressed[b.id]} title={b.id}>
          <span class="blabel">{b.label}</span>
          <span class="bid mono">{b.id}</span>
        </div>
      {/each}
    </div>
  {:else}
    <p class="muted">Waiting for the device to report its buttons…</p>
  {/if}

  {#if axes.length > 0}
    <div class="axes">
      {#each axes as a (a.id)}
        <div class="axis" title={a.id}>
          <div class="axishead">
            <span class="blabel">{a.label}</span>
            <span class="mono bid">{a.id}</span>
          </div>
          <div class="track">
            <div class="fill" style="width: {pct(values[a.id])}%"></div>
            <div class="rest"></div>
          </div>
          <span class="val">{pct(values[a.id])}%</span>
        </div>
      {/each}
    </div>
  {/if}

  <p class="muted tiny">
    Move a stick or squeeze a trigger: values are normalized 0–100% exactly like the
    connector reports them, so a threshold at 50% matches the bar's midpoint.
  </p>
</div>

<style>
  .gview {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.45rem;
  }
  .btn {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    min-width: 4.5rem;
    padding: 0.35rem 0.55rem;
    border: 1px solid var(--border);
    border-radius: 0.45rem;
    background: var(--panel-2);
    transition: border-color 80ms, background 80ms;
  }
  .btn.down {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 22%, var(--panel-2));
  }
  .blabel {
    font-size: 0.82rem;
  }
  .bid {
    font-size: 0.7rem;
    color: var(--muted);
  }
  .axes {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr));
    gap: 0.6rem 1rem;
  }
  .axis {
    display: grid;
    grid-template-columns: 1fr auto;
    grid-template-rows: auto auto;
    gap: 0.2rem 0.5rem;
    align-items: center;
  }
  .axishead {
    grid-column: 1 / -1;
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .track {
    position: relative;
    height: 0.7rem;
    border-radius: 999px;
    background: var(--panel-2);
    border: 1px solid var(--border);
    overflow: hidden;
  }
  .fill {
    height: 100%;
    background: color-mix(in srgb, var(--accent) 65%, transparent);
    transition: width 60ms linear;
  }
  .rest {
    position: absolute;
    left: 50%;
    top: 0;
    width: 1px;
    height: 100%;
    background: color-mix(in srgb, var(--border) 80%, transparent);
  }
  .val {
    font-size: 0.75rem;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .tiny {
    font-size: 0.8rem;
  }
</style>
