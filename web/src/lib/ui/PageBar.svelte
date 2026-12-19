<script lang="ts">
  // PageBar renders the virtual pages of a source and lets you switch the
  // *live* page by hand (the conductor also switches it from bindings). It is
  // used in the Sources editor (configure) and the Surface/Dashboard views
  // (play). Shared state comes from the WS snapshot, so nothing is duplicated.
  import { live } from "#lib/ws.svelte.js";

  let {
    source,
    pages = [],
    onadd,
    onremove,
    onrename,
    playable = false,
  }: {
    source: string;
    pages: string[];
    onadd?: () => void;
    onremove?: (page: string) => void;
    onrename?: (from: string, to: string) => void;
    /** Show the live-page switch (only meaningful while running). */
    playable?: boolean;
  } = $props();

  const active = $derived(live.pageOf(source));
  const livePages = $derived(live.connector(source)?.pages ?? pages);
  const shown = $derived(livePages.length > 0 ? livePages : pages);

  function switchTo(page: string) {
    live.send("client.page", { source, page });
  }

  function rename(from: string) {
    if (!onrename) return;
    const to = prompt(`Rename page "${from}" to:`, from)?.trim();
    if (to && to !== from) onrename(from, to);
  }
</script>

<div class="pagebar">
  <span class="label">Pages</span>
  {#if shown.length === 0}
    <span class="muted">none — every binding is always active</span>
  {:else}
    {#each shown as p (p)}
      <button
        class="chip"
        class:active={p === active}
        title={playable ? `Switch the live page to ${p}` : p}
        onclick={() => (playable ? switchTo(p) : rename(p))}
      >
        {p}
        {#if !playable && onremove && shown.length > 1}
          <span
            class="x"
            role="button"
            tabindex="0"
            title={`Remove page ${p}`}
            onclick={(e: MouseEvent) => {
              e.stopPropagation();
              onremove(p);
            }}
            onkeydown={(e: KeyboardEvent) => {
              if (e.key === "Enter" || e.key === " ") {
                e.stopPropagation();
                onremove(p);
              }
            }}
          >✕</span>
        {/if}
      </button>
    {/each}
  {/if}
  {#if onadd}
    <button class="chip add" onclick={onadd} title="Add a page">+ page</button>
  {/if}
  {#if playable && shown.length > 0}
    <span class="meta">live: <strong>{active || "—"}</strong></span>
  {/if}
</div>

<style>
  .pagebar {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    flex-wrap: wrap;
    margin: 0.2rem 0 0.7rem;
  }
  .label {
    font-size: 0.78rem;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    background: var(--panel-2);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0.15rem 0.65rem;
    font: inherit;
    font-size: 0.82rem;
    cursor: pointer;
  }
  .chip:hover {
    border-color: var(--accent);
  }
  .chip.active {
    border-color: var(--accent);
    color: var(--accent);
    background: color-mix(in srgb, var(--accent) 12%, transparent);
  }
  .meta {
    font-size: 0.8rem;
    color: var(--muted);
  }
  .meta strong {
    color: var(--accent);
  }
  .chip.add {
    border-style: dashed;
    color: var(--muted);
  }
  .x {
    font-size: 0.7rem;
    opacity: 0.6;
  }
  .x:hover {
    opacity: 1;
    color: var(--err);
  }
</style>
