<script lang="ts">
  let {
    msg,
  }: { msg?: { text: string; ok: boolean; warnings?: string[] } | null } = $props();

  const warnings = $derived(msg?.warnings ?? []);
</script>

{#if msg}
  <div class="wrap">
    <span class={msg.ok ? "msg ok" : "msg err"}>{msg.text}</span>
    {#if warnings.length > 0}
      <ul class="warns">
        {#each warnings as w, i (i)}
          <li>{w}</li>
        {/each}
      </ul>
    {/if}
  </div>
{/if}

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }
  .msg {
    font-size: 0.85rem;
    white-space: pre-wrap;
  }
  .ok {
    color: var(--ok);
  }
  .err {
    color: var(--err);
  }
  .warns {
    margin: 0;
    padding-left: 1.1rem;
    font-size: 0.82rem;
    color: var(--warn);
  }
</style>
