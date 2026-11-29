<script lang="ts">
  // Monthly sales bars. Values sit on the bars, Q3 carries the accent, one annotation names
  // the finding. Bars grow once on mount.
  import { sales } from './data';

  let { large = false }: { large?: boolean } = $props();

  const W = 56;
  const STEP = 78;
  const BASE = 206;
  const max = Math.max(...sales.months.map(([, v]) => v));
  const h = (v: number) => (v / max) * 150;
</script>

<figure class="chart" class:large>
  <svg viewBox="-4 -8 688 240" role="img" aria-label="Grafik batang penjualan Januari sampai September, dalam juta rupiah. Q3 naik 16 persen dari Q2.">
    <line class="base" x1="0" x2="680" y1={BASE} y2={BASE} />
    {#each sales.months as [m, v], i (m)}
      {@const q3 = i >= 6}
      <g style:animation-delay="{i * 50}ms" class="bar-g">
        <rect class="bar" class:q3 x={i * STEP} y={BASE - h(v)} width={W} height={h(v)} rx="6" />
        <text class="val num" class:q3 x={i * STEP + W / 2} y={BASE - h(v) - 8} text-anchor="middle">{v}</text>
      </g>
      <text class="m" x={i * STEP + W / 2} y={BASE + 20} text-anchor="middle">{m}</text>
    {/each}
    <path class="bracket" d="M{6 * STEP} 28 v-8 H{8 * STEP + W} v8" />
    <text class="note" x={(6 * STEP + 8 * STEP + W) / 2} y="6" text-anchor="middle">Q3 naik 16% dari Q2</text>
  </svg>
  <figcaption>Penjualan per bulan 2026, juta rupiah. Data contoh.</figcaption>
</figure>

<style>
  .chart { margin: 0; padding: 18px 18px 12px; border-radius: var(--r-card); background: var(--surface); border: 1px solid var(--line); }
  .chart.large { padding: 28px 24px 10px; border: 0; background: transparent; }
  svg { display: block; width: 100%; height: auto; overflow: visible; }
  .base { stroke: var(--line-strong); }
  .bar-g { transform-box: fill-box; transform-origin: 50% 100%; animation: grow 520ms var(--ease) both; }
  .bar { fill: var(--raise); }
  .bar.q3 { fill: var(--violet); }
  .val { fill: var(--mute); font-size: 12.5px; }
  .val.q3 { fill: var(--text); font-weight: 600; }
  .m { fill: var(--faint); font: 12.5px var(--sans); }
  .bracket { fill: none; stroke: var(--gold); stroke-width: 1.4; stroke-linejoin: round; }
  .note { fill: var(--gold-ink); font: 500 13px var(--sans); }
  figcaption { margin-top: 6px; font-size: 12.5px; color: var(--faint); }
  @keyframes grow { from { transform: scaleY(0); opacity: 0; } }
</style>
