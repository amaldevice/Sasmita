<script lang="ts">
  // The answer's visual: labels sit on the diagram, no legend. It draws itself once.
  let { large = false }: { large?: boolean } = $props();

  const W = 146;
  const nodes = [
    { x: 0, title: 'Forward pass', sub: 'data jadi prediksi' },
    { x: 178, title: 'Loss', sub: 'seberapa salah' },
    { x: 356, title: 'Backprop', sub: 'cari arah perbaikan' },
    { x: 534, title: 'Update bobot', sub: 'geser sedikit' },
  ];
</script>

<figure class="flow" class:large>
  <svg viewBox="-4 0 688 204" role="img" aria-label="Diagram alur training: forward pass, loss, backpropagation, update bobot, lalu diulang untuk setiap batch.">
    {#each nodes as n, i (n.title)}
      <g class="node" style:animation-delay="{i * 90}ms">
        <rect x={n.x} y="12" width={W} height="78" rx="14" />
        <text class="t" x={n.x + 16} y="44">{n.title}</text>
        <text class="s" x={n.x + 16} y="68">{n.sub}</text>
      </g>
      {#if i < nodes.length - 1}
        <path class="edge" pathLength="1" style:animation-delay="{160 + i * 90}ms" d="M{n.x + W + 6} 51 H{n.x + W + 26} M{n.x + W + 21} 46 l5 5 -5 5" />
      {/if}
    {/each}
    <path class="loop" pathLength="1" d="M607 94 C607 194 73 194 73 94" />
    <path class="loop-head" d="M68 101 l5 -7 5 7" />
    <rect class="pill-bg" x="250" y="156" width="180" height="26" rx="13" />
    <text class="loop-label" x="340" y="173" text-anchor="middle">ulangi untuk setiap batch</text>
  </svg>
</figure>

<style>
  .flow { margin: 0; padding: 18px 18px 6px; border-radius: var(--r-card); background: var(--surface); border: 1px solid var(--line); }
  .flow.large { padding: 28px 24px 10px; border: 0; background: transparent; }
  svg { display: block; width: 100%; height: auto; overflow: visible; }
  .node { animation: rise 420ms var(--ease) both; }
  rect { fill: var(--raise); stroke: var(--line-strong); }
  .t { fill: var(--text); font: 600 15px var(--sans); }
  .s { fill: var(--mute); font: 13px var(--sans); }
  .edge { fill: none; stroke: var(--violet-ink); stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; stroke-dasharray: 1; stroke-dashoffset: 1; animation: draw 360ms var(--ease) forwards; }
  .loop { fill: none; stroke: var(--gold); stroke-width: 1.6; stroke-dasharray: 1; stroke-dashoffset: 1; animation: draw 900ms 480ms var(--ease) forwards; }
  .loop-head { fill: none; stroke: var(--gold); stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; opacity: 0; animation: rise 200ms 1300ms var(--ease) forwards; }
  .pill-bg { fill: var(--surface); stroke: none; }
  .large .pill-bg { fill: var(--ground); }
  .loop-label { fill: var(--gold-ink); font: 500 13px var(--sans); }
  @keyframes draw { to { stroke-dashoffset: 0; } }
</style>
