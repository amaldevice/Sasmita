<script lang="ts">
  import Icon from './Icon.svelte';
  import { approval } from './data';

  let decision = $state<string | null>(null);
</script>

<section class="approval" class:waiting={!decision} aria-label="Permintaan izin">
  <header>
    <span class="ico"><Icon name="shield" size={17} /></span>
    <span class="t">{decision ? decision : 'Sasmita menunggu izin Anda'}</span>
  </header>
  {#if !decision}
    <dl>
      <dt>Aksi</dt><dd>{approval.action}</dd>
      <dt>Lokasi</dt><dd><code>{approval.resource}</code></dd>
      <dt>Dampak</dt><dd>{approval.impact}</dd>
    </dl>
    <div class="btns">
      <button class="primary" onclick={() => (decision = 'Diizinkan sekali')}>Izinkan sekali</button>
      <button class="secondary" onclick={() => (decision = 'Selalu diizinkan di proyek ini')}>Selalu izinkan di proyek ini</button>
      <button class="ghost" onclick={() => (decision = 'Ditolak')}>Tolak</button>
    </div>
  {/if}
</section>

<style>
  .approval {
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface);
    padding: 14px 16px;
    animation: rise 360ms var(--ease) both;
  }
  .waiting { border-color: color-mix(in oklab, var(--gold) 55%, var(--line)); background: linear-gradient(var(--gold-wash), var(--gold-wash)), var(--surface); animation: rise 360ms var(--ease) both, breathe 2.4s 400ms ease-in-out infinite; }
  header { display: flex; align-items: center; gap: 10px; }
  .ico { color: var(--gold-ink); display: grid; }
  .approval:not(.waiting) .ico { color: var(--ok); }
  .t { font-weight: 600; }
  dl { display: grid; grid-template-columns: 72px 1fr; gap: 6px 14px; margin: 14px 0 16px; font-size: 14.5px; }
  dt { color: var(--mute); }
  dd { margin: 0; }
  code { font: 13px var(--mono); }
  .btns { display: flex; flex-wrap: wrap; gap: 8px; }
  .btns button { height: 36px; padding: 0 14px; border-radius: 10px; font-size: 14px; font-weight: 500; transition: background-color 120ms var(--ease), transform 120ms var(--ease); }
  .btns button:active { transform: scale(0.97); }
  .primary { background: var(--ink-btn); color: var(--ink-btn-text); }
  .secondary { border: 1px solid var(--line-strong); }
  .secondary:hover, .ghost:hover { background: var(--raise); }
  .ghost { color: var(--mute); }
</style>
