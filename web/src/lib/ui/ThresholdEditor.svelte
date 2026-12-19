<script lang="ts">
  // ThresholdEditor configures the "axis as button" conversion: an analog
  // control (trigger, stick, pedal) becomes a button that presses above the
  // level and releases below level - hysteresis.
  import type { Binding } from "#lib/types.js";
  import NumberInput from "./NumberInput.svelte";

  let { binding }: { binding: Binding } = $props();

  const level = $derived(binding.threshold?.level ?? 0.5);
  const hysteresis = $derived(binding.threshold?.hysteresis ?? 0.05);

  function setLevel(v: number) {
    binding.threshold = { level: clamp(v), hysteresis: binding.threshold?.hysteresis ?? 0.05 };
  }
  function setHysteresis(v: number) {
    binding.threshold = { level: binding.threshold?.level ?? 0.5, hysteresis: clamp(v) };
  }
  function clamp(v: number): number {
    if (Number.isNaN(v)) return 0;
    return Math.min(1, Math.max(0, v));
  }

  // The visual rail shows the press zone, the release zone and the gap.
  const pressPct = $derived(Math.round((1 - level) * 100));
  const releasePct = $derived(Math.round(Math.max(0, level - hysteresis) * 100));
</script>

<div class="thr">
  <div class="rail" title="Press above the level, release below level − hysteresis">
    <div class="zone release" style="width: {releasePct}%"></div>
    <div class="zone band" style="width: {pressPct - releasePct}%"></div>
    <div class="zone press" style="width: {pressPct}%"></div>
    <div class="marker" style="left: {(1 - level) * 100}%"></div>
  </div>
  <div class="legend">
    <span class="down">pressed above {Math.round(level * 100)}%</span>
    <span class="up">released below {Math.round(Math.max(0, level - hysteresis) * 100)}%</span>
  </div>
  <div class="rowline">
    <label class="field">
      <span>Threshold</span>
      <NumberInput min={0} max={1} step={0.01} value={level}
        oninput={(e: Event) => setLevel(Number((e.currentTarget as HTMLInputElement).value))} />
    </label>
    <label class="field">
      <span>Hysteresis</span>
      <NumberInput min={0} max={0.5} step={0.01} value={hysteresis}
        oninput={(e: Event) => setHysteresis(Number((e.currentTarget as HTMLInputElement).value))} />
    </label>
    <span class="muted hint">
      Hysteresis prevents flicker when the axis hovers around the threshold.
    </span>
  </div>
</div>

<style>
  .thr {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }
  .rail {
    position: relative;
    display: flex;
    height: 0.85rem;
    border-radius: 999px;
    overflow: hidden;
    border: 1px solid var(--border);
    background: var(--panel-2);
  }
  .zone {
    height: 100%;
  }
  .release {
    background: color-mix(in srgb, var(--muted) 30%, transparent);
  }
  .band {
    background: repeating-linear-gradient(
      45deg,
      var(--panel-2),
      var(--panel-2) 4px,
      color-mix(in srgb, var(--border) 60%, transparent) 4px,
      color-mix(in srgb, var(--border) 60%, transparent) 8px
    );
  }
  .press {
    background: color-mix(in srgb, var(--ok) 55%, transparent);
  }
  .marker {
    position: absolute;
    top: -2px;
    width: 2px;
    height: calc(100% + 4px);
    background: var(--accent);
  }
  .legend {
    display: flex;
    justify-content: space-between;
    font-size: 0.75rem;
  }
  .down {
    color: var(--ok);
  }
  .up {
    color: var(--muted);
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: 0.78rem;
    color: var(--muted);
  }
  .field :global(.nin) {
    width: 5.5rem;
  }
  .hint {
    font-size: 0.78rem;
  }
</style>
