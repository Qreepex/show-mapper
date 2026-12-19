<script lang="ts">
  // RequiresEditor edits a binding's "held control combination": the extra
  // controls (same source) that must be down for this binding to fire.
  // This is the "if button A is pressed and then Y is pressed, do something
  // different" feature, expressed as data the conductor evaluates at dispatch.
  import type { Binding } from "#lib/types.js";
  import Button from "./Button.svelte";
  import SelectInput from "./SelectInput.svelte";
  import type { ControlOpt } from "#lib/controls.js";

  let {
    binding,
    controls = [],
  }: {
    binding: Binding;
    controls: ControlOpt[];
  } = $props();

  const req = $derived(binding.requires ?? []);
  const free = $derived(controls.filter((c) => c.id !== binding.control));

  function add() {
    const first = free.find((c) => !req.includes(c.id));
    binding.requires = [...req, first?.id ?? ""];
  }
  function set(i: number, id: string) {
    const next = [...req];
    next[i] = id;
    binding.requires = next;
  }
  function remove(i: number) {
    binding.requires = req.filter((_, idx) => idx !== i);
  }
  function label(id: string): string {
    return controls.find((c) => c.id === id)?.label ?? id;
  }
</script>

<div class="requires">
  <div class="head">
    <span class="flabel">Only while these are held</span>
    <Button variant="ghost" onclick={add} disabled={free.length === 0}>+ condition</Button>
  </div>
  {#if req.length === 0}
    <p class="muted hint">
      No condition — this binding fires on its own. Add one to build combinations
      (e.g. <em>while LB is held</em>).
    </p>
  {:else}
    <div class="chips">
      {#each req as id, i (i)}
        <span class="chip">
          <span class="and">and</span>
          <SelectInput
            value={id}
            options={free.map((c) => ({ value: c.id, label: `${c.label} (${c.id})` }))}
            onchange={(e: Event) => set(i, (e.currentTarget as HTMLSelectElement).value)}
          />
          <button class="x" title="remove condition" onclick={() => remove(i)}>✕</button>
        </span>
      {/each}
    </div>
    {#if req.some((r) => !controls.find((c) => c.id === r))}
      <p class="warn hint">
        ⚠ Some conditions reference controls this board does not report:
        {req.filter((r) => !controls.find((c) => c.id === r)).map(label).join(", ")}
      </p>
    {/if}
  {/if}
</div>

<style>
  .requires {
    border: 1px solid var(--border);
    border-left: 3px solid color-mix(in srgb, var(--warn) 70%, transparent);
    border-radius: 0.45rem;
    padding: 0.5rem 0.7rem;
    background: color-mix(in srgb, var(--warn) 5%, transparent);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }
  .head :global(.btn) {
    margin-left: auto;
    font-size: 0.8rem;
    padding: 0.15rem 0.5rem;
  }
  .flabel {
    font-size: 0.78rem;
    color: var(--muted);
  }
  .hint {
    font-size: 0.8rem;
    margin: 0.25rem 0 0;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-top: 0.35rem;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
  .and {
    font-size: 0.72rem;
    color: var(--muted);
    text-transform: uppercase;
  }
  .chip :global(.sel) {
    max-width: 14rem;
  }
  .x {
    background: none;
    border: none;
    color: var(--muted);
    cursor: pointer;
    font-size: 0.75rem;
  }
  .x:hover {
    color: var(--err);
  }
  .warn {
    color: var(--warn);
  }
</style>
