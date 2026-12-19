<script lang="ts">
  // WarningBanner shows non-fatal config problems of the current draft
  // (see lib/warnings.ts): bindings pointing at a removed/renamed source or
  // target. It is informational - saving still works - but silently inactive
  // mappings are exactly what nobody notices during a show, so make them loud.
  import type { Config } from "#lib/types.js";
  import { draftWarnings } from "#lib/warnings.js";

  let { cfg, onfix }: { cfg: Config | null; onfix?: () => void } = $props();

  const warnings = $derived(draftWarnings(cfg));
</script>

{#if warnings.length > 0}
  <div class="banner">
    <div class="head">
      <strong>⚠ {warnings.length} mapping issue{warnings.length === 1 ? "" : "s"}</strong>
      {#if onfix}
        <button class="link" onclick={onfix}>remove orphaned bindings</button>
      {/if}
    </div>
    <ul>
      {#each warnings as w, i (i)}
        <li>{w}</li>
      {/each}
    </ul>
  </div>
{/if}

<style>
  .banner {
    border: 1px solid var(--warn);
    border-radius: 0.5rem;
    padding: 0.6rem 0.8rem;
    margin-bottom: 1rem;
    background: color-mix(in srgb, var(--warn) 8%, transparent);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 0.8rem;
    color: var(--warn);
    font-size: 0.9rem;
  }
  .link {
    margin-left: auto;
    background: none;
    border: 1px solid var(--warn);
    color: var(--warn);
    border-radius: 0.35rem;
    padding: 0.15rem 0.5rem;
    font: inherit;
    font-size: 0.8rem;
    cursor: pointer;
  }
  .link:hover {
    background: color-mix(in srgb, var(--warn) 15%, transparent);
  }
  ul {
    margin: 0.35rem 0 0;
    padding-left: 1.1rem;
    font-size: 0.82rem;
    color: var(--muted);
  }
</style>
