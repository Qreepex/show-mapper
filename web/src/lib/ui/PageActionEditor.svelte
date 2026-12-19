<script lang="ts">
  // PageActionEditor picks what a `type: page` binding does: jump to a page, or
  // step to the next/previous one (wrapping). Page switching is local to the
  // source, so no target is involved.
  import type { Binding } from "#lib/types.js";
  import SelectInput from "./SelectInput.svelte";

  let {
    binding,
    pages = [],
  }: {
    binding: Binding;
    pages: string[];
  } = $props();

  type ModeKind = "goto" | "next" | "prev";
  const mode = $derived<ModeKind>(
    binding.action.page ? "goto" : (binding.action.pageDelta ?? 0) < 0 ? "prev" : "next",
  );

  function setMode(m: string) {
    binding.action.page = "";
    binding.action.pageDelta = 0;
    if (m === "goto") binding.action.page = pages[0] ?? "";
    if (m === "next") binding.action.pageDelta = 1;
    if (m === "prev") binding.action.pageDelta = -1;
  }
  function setPage(p: string) {
    binding.action.page = p;
    binding.action.pageDelta = 0;
  }
</script>

<div class="pagact">
  <label class="field">
    <span>Page action</span>
    <SelectInput
      value={mode}
      options={[
        { value: "goto", label: "Go to page…" },
        { value: "next", label: "Next page (wraps)" },
        { value: "prev", label: "Previous page (wraps)" },
      ]}
      onchange={(e: Event) => setMode((e.currentTarget as HTMLSelectElement).value)}
    />
  </label>
  {#if mode === "goto"}
    <label class="field">
      <span>Target page</span>
      {#if pages.length === 0}
        <span class="warn">Declare pages for this source first (Sources tab).</span>
      {:else}
        <SelectInput
          value={binding.action.page ?? pages[0]}
          options={pages}
          onchange={(e: Event) => setPage((e.currentTarget as HTMLSelectElement).value)}
        />
      {/if}
    </label>
  {:else if pages.length === 0}
    <span class="warn">
      This source declares no pages - the switch does nothing. Add pages on the
      Sources tab.
    </span>
  {/if}
  <p class="muted hint">
    A page switch changes which page-limited bindings are live. Bindings without a
    page stay active on every page, so a “next page” binding works from anywhere.
  </p>
</div>

<style>
  .pagact {
    display: flex;
    align-items: flex-end;
    gap: 0.8rem;
    flex-wrap: wrap;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.78rem;
    color: var(--muted);
  }
  .hint {
    flex-basis: 100%;
    margin: 0;
    font-size: 0.8rem;
  }
  .warn {
    color: var(--warn);
    font-size: 0.85rem;
  }
</style>
