<script lang="ts">
  // PROTOTYPE chrome, deliberately not in the design's language. Sits bottom-right
  // because every variant keeps its composer at the bottom centre.
  import { proto, screens, variants } from './proto.svelte';

  const idx = $derived(Math.max(0, variants.findIndex((v) => v.key === proto.variant)));
  function cycle(d: number) {
    proto.variant = variants[(idx + d + variants.length) % variants.length].key;
  }
  function onkeydown(e: KeyboardEvent) {
    const t = e.target as HTMLElement;
    if (t.closest('input, textarea, select, [contenteditable]')) return;
    if (e.key === 'ArrowLeft') cycle(-1);
    if (e.key === 'ArrowRight') cycle(1);
  }
</script>

<svelte:window {onkeydown} />

<div class="proto-bar" aria-label="Prototype switcher">
  <span class="tag">PROTO {variants[idx].key}</span>
  <div class="full">
  <button onclick={() => cycle(-1)} aria-label="Varian sebelumnya">‹</button>
  <span class="label">{variants[idx].key} · {variants[idx].name}</span>
  <button onclick={() => cycle(1)} aria-label="Varian berikutnya">›</button>
  <span class="sep"></span>
  {#each screens as s (s.id)}
    <button class:on={proto.screen === s.id} onclick={() => proto.go(s.id)}>{s.label}</button>
  {/each}
  <span class="sep"></span>
  <button onclick={() => (proto.theme = proto.theme === 'dark' ? 'light' : 'dark')}>{proto.theme === 'dark' ? 'Gelap' : 'Terang'}</button>
  </div>
</div>

<style>
  .proto-bar {
    position: fixed; bottom: 12px; right: 12px; z-index: 100;
    display: flex; align-items: center; gap: 2px; padding: 4px;
    background: #000; color: #fff; border: 1px solid #444; border-radius: 8px;
    font: 12px/1 ui-monospace, Menlo, monospace;
    box-shadow: 0 6px 20px rgb(0 0 0 / 0.4);
  }
  button { padding: 6px 8px; border-radius: 5px; color: #bbb; font: inherit; }
  button:hover { background: #222; color: #fff; }
  button.on { background: #fff; color: #000; }
  .label { padding: 0 6px; min-width: 92px; text-align: center; color: #fff; }
  .sep { width: 1px; height: 16px; background: #444; margin: 0 4px; }
  .tag { padding: 6px 8px; color: #fff; }
  .full { display: none; align-items: center; gap: 2px; }
  .proto-bar:hover .tag, .proto-bar:focus-within .tag { display: none; }
  .proto-bar:hover .full, .proto-bar:focus-within .full { display: flex; }
</style>
