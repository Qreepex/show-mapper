<script lang="ts">
  import { api } from "#lib/api.js";
  import type { Config } from "#lib/types.js";
  import Button from "#lib/ui/Button.svelte";
  import Card from "#lib/ui/Card.svelte";
  import EmptyState from "#lib/ui/EmptyState.svelte";
  import GamepadView from "#lib/ui/GamepadView.svelte";
  import Msg from "#lib/ui/Msg.svelte";
  import PageBar from "#lib/ui/PageBar.svelte";
  import PageHeader from "#lib/ui/PageHeader.svelte";
  import SurfaceBoard from "#lib/ui/SurfaceBoard.svelte";
  import { live } from "#lib/ws.svelte.js";
  import { onMount } from "svelte";

  // The virtual surface: play a `sim` source right here in the browser.
  // No hardware, no CGO build - events flow the real pipeline (see ticker).
  // Gamepad sources get a live input view (same control IDs as bindings).
  let cfg = $state<Config | null>(null);
  let msg = $state<{ text: string; ok: boolean } | null>(null);

  const simSources = $derived(
    (cfg?.sources ?? []).filter((s) => s.type === "sim"),
  );
  const padSources = $derived(
    (cfg?.sources ?? []).filter((s) => s.type === "gamepad"),
  );
  // Sources with virtual pages get a live page bar (switch by hand while setting up).
  const pageSources = $derived(
    (cfg?.sources ?? []).filter((s) => (s.pages ?? []).length > 0),
  );

  onMount(async () => {
    cfg = await api.config();
  });

  // Follow config saves from other tabs/pages so this view stays current.
  $effect(() => {
    const c = live.config;
    if (c) cfg = c;
  });

  async function addSimSource() {
    msg = null;
    try {
      const c = await api.config();
      c.sources.push({ id: "sim", type: "sim" });
      await api.saveConfig(c);
      cfg = await api.config();
      msg = { text: "Virtual surface added.", ok: true };
    } catch (e) {
      msg = { text: String(e), ok: false };
    }
  }
</script>

<PageHeader title="Surface (virtual board & live controllers)" />

{#if !cfg}
  <p class="muted">Loading…</p>
{:else}
  {#if simSources.length === 0 && padSources.length === 0}
    <EmptyState>
      <p>
        No playable source configured. Add a <code>sim</code> source - a full
        8×8 + buttons + faders board, right here in your browser - or a
        <code>gamepad</code>
        source on the <a href="/sources">Sources</a> tab.
      </p>
      <Button variant="primary" onclick={addSimSource}>
        + Add virtual surface
      </Button>
    </EmptyState>
  {/if}

  {#each pageSources as src (src.id)}
    <Card title={"Live pages: " + src.id}>
      <PageBar source={src.id} pages={src.pages ?? []} playable />
      <p class="muted tiny">
        Click a page to switch what the controller does right now (bindings
        limited to that page become live). Bind a page switch to a button in <a
          href="/mappings"
        >
          Mappings
        </a>.
      </p>
    </Card>
  {/each}

  {#each padSources as src (src.id)}
    <Card title={"Controller: " + src.id}>
      {@const controls = live.connector(src.id)?.controls ?? []}
      {#if controls.length === 0}
        <p class="muted">
          Waiting for the controller… (wake it by pressing a button; connectors
          reload on save)
        </p>
      {:else}
        <GamepadView sourceId={src.id} {controls} />
      {/if}
    </Card>
  {/each}

  {#each simSources as src (src.id)}
    <Card title={"Surface: " + src.id}>
      {@const controls = live.connector(src.id)?.controls ?? []}
      {#if controls.length === 0}
        <p class="muted">
          Waiting for the source to report its controls… (connectors reload on
          save)
        </p>
      {:else}
        <SurfaceBoard sourceId={src.id} {controls} />
        <p class="muted">
          Watch the action flow on the <a href="/">Dashboard</a> ticker.
        </p>
      {/if}
    </Card>
  {/each}
{/if}

<Msg {msg} />
