<script lang="ts">
  import Icon from './Icon.svelte';
  import { proto } from './proto.svelte';

  const sections = [
    { id: 'umum', label: 'Umum', icon: 'sliders' },
    { id: 'koneksi', label: 'Koneksi provider', icon: 'globe' },
    { id: 'privasi', label: 'Privasi dan data', icon: 'lock' },
  ];
  let active = $state('umum');
  let usage = $state(false);
  let lang = $state('id');

  function close() { proto.go(proto.behind); }
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && close()} />

<div class="scrim" role="presentation" onclick={close}></div>
<div class="dialog" role="dialog" aria-modal="true" aria-labelledby="set-title" data-testid="settings-view">
  <nav>
    <h2 id="set-title">Pengaturan</h2>
    {#each sections as s (s.id)}
      <button class="nav" class:on={active === s.id} onclick={() => (active = s.id)}><Icon name={s.icon} size={17} />{s.label}</button>
    {/each}
  </nav>
  <div class="body">
    <button class="x" aria-label="Tutup" title="Tutup (Esc)" onclick={close}><Icon name="close" size={18} /></button>
    {#if active === 'umum'}
      <h3>Umum</h3>
      <div class="row">
        <div><div class="k">Tema</div><div class="h">Gelap adalah bawaan. Terang memakai warna yang sama.</div></div>
        <div class="seg" role="radiogroup" aria-label="Tema">
          <button role="radio" aria-checked={proto.theme === 'dark'} onclick={() => (proto.theme = 'dark')}><Icon name="moon" size={15} />Gelap</button>
          <button role="radio" aria-checked={proto.theme === 'light'} onclick={() => (proto.theme = 'light')}><Icon name="sun" size={15} />Terang</button>
        </div>
      </div>
      <div class="row">
        <div><div class="k">Bahasa</div><div class="h">Bahasa antarmuka. Jawaban mengikuti bahasa pertanyaan.</div></div>
        <select bind:value={lang} aria-label="Bahasa"><option value="id">Bahasa Indonesia</option><option value="en">English</option></select>
      </div>
      {#if proto.variant === 'D'}
        <div class="row">
          <div><div class="k">Tampilkan visual</div><div class="h">Diagram, grafik, dan artifact. Tetap bisa dipindah per jawaban.</div></div>
          <div class="seg" role="radiogroup" aria-label="Tampilkan visual">
            <button role="radio" aria-checked={proto.visualPref === 'inline'} onclick={() => (proto.visualPref = 'inline')}>Di percakapan</button>
            <button role="radio" aria-checked={proto.visualPref === 'canvas'} onclick={() => (proto.visualPref = 'canvas')}><Icon name="canvas" size={15} />Di kanvas</button>
          </div>
        </div>
      {/if}
      <div class="row">
        <div><div class="k">Selalu tampilkan penggunaan</div><div class="h">Waktu, token, dan cache di bawah setiap jawaban.</div></div>
        <button class="switch" role="switch" aria-checked={usage} aria-label="Selalu tampilkan penggunaan" onclick={() => (usage = !usage)}><span></span></button>
      </div>
      <div class="row">
        <div><div class="k">Kompaksi</div><div class="h">Ringkas percakapan panjang supaya tetap muat dan hemat biaya.</div></div>
        <button class="btn">Ringkas sekarang</button>
      </div>
      <div class="row">
        <div><div class="k">Diagnostik</div><div class="h">Pemakaian cache dan memori untuk melaporkan masalah.</div></div>
        <button class="btn">Buka diagnostik</button>
      </div>
    {:else if active === 'koneksi'}
      <h3>Koneksi provider</h3>
      <div class="row">
        <div><div class="k">Anthropic</div><div class="h"><span class="okdot"></span>Terhubung, 3 model</div></div>
        <button class="btn">Kelola</button>
      </div>
      <div class="row">
        <div><div class="k">Lokal (Ollama)</div><div class="h">Data tidak keluar dari Mac ini</div></div>
        <button class="btn">Kelola</button>
      </div>
      <div class="row"><div><div class="k">Tambah provider</div><div class="h">OpenAI-compatible, Anthropic-compatible, atau lokal</div></div><button class="btn"><Icon name="plus" size={15} />Tambah</button></div>
    {:else}
      <h3>Privasi dan data</h3>
      <div class="row"><div><div class="k">Riwayat dan artifact</div><div class="h">Tersimpan di Mac ini, tidak disinkronkan</div></div><button class="btn">Buka folder</button></div>
    {/if}
  </div>
</div>

<style>
  .scrim { position: fixed; inset: 0; z-index: 40; background: rgb(8 5 12 / 0.55); animation: fade 200ms var(--ease) both; }
  :global([data-theme='light']) .scrim { background: rgb(40 20 60 / 0.22); }
  .dialog {
    position: fixed; z-index: 41; left: 50%; top: 50%;
    width: min(820px, calc(100vw - 48px)); height: min(560px, calc(100vh - 80px));
    transform: translate(-50%, -50%);
    display: grid; grid-template-columns: 220px 1fr;
    background: var(--surface); border: 1px solid var(--line-strong); border-radius: 18px;
    box-shadow: 0 30px 80px -20px rgb(0 0 0 / 0.6);
    overflow: hidden;
    animation: enter 240ms var(--ease) both;
  }
  nav { background: var(--side); padding: 18px 10px; display: flex; flex-direction: column; gap: 2px; border-right: 1px solid var(--line); }
  h2 { font: 400 24px var(--serif); margin: 2px 10px 14px; }
  .nav { display: flex; align-items: center; gap: 10px; height: 36px; padding: 0 10px; border-radius: var(--r-row); color: var(--mute); font-size: 14px; text-align: left; }
  .nav:hover { background: var(--raise); color: var(--text); }
  .nav.on { background: var(--raise); color: var(--text); }
  .body { position: relative; padding: 22px 28px; overflow: auto; }
  .x { position: absolute; top: 14px; right: 14px; width: 34px; height: 34px; border-radius: 50%; display: grid; place-items: center; color: var(--mute); }
  .x:hover { background: var(--raise); color: var(--text); }
  h3 { font-size: 15px; font-weight: 600; margin: 4px 0 8px; }
  .row { display: flex; align-items: center; justify-content: space-between; gap: 24px; padding: 14px 0; border-bottom: 1px solid var(--line); }
  .row:last-child { border-bottom: 0; }
  .k { font-size: 14.5px; }
  .h { font-size: 13px; color: var(--mute); display: flex; align-items: center; gap: 7px; }
  .okdot { width: 7px; height: 7px; border-radius: 50%; background: var(--ok); }
  .seg { display: flex; padding: 3px; gap: 2px; border-radius: 12px; background: var(--ground); border: 1px solid var(--line); }
  .seg button { display: flex; align-items: center; gap: 6px; height: 30px; padding: 0 12px; border-radius: 9px; font-size: 13.5px; color: var(--mute); white-space: nowrap; }
  .seg button[aria-checked='true'] { background: var(--raise); color: var(--text); box-shadow: 0 1px 2px rgb(0 0 0 / 0.2); }
  select { height: 34px; padding: 0 10px; border-radius: 10px; background: var(--ground); border: 1px solid var(--line); color: var(--text); font-size: 13.5px; }
  .btn { display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 14px; border-radius: 10px; border: 1px solid var(--line-strong); font-size: 13.5px; white-space: nowrap; }
  .btn:hover { background: var(--raise); }
  .switch { width: 40px; height: 24px; border-radius: 999px; background: var(--line-strong); position: relative; transition: background-color 160ms var(--ease); flex: none; }
  .switch span { position: absolute; top: 3px; left: 3px; width: 18px; height: 18px; border-radius: 50%; background: #fff; transition: transform 200ms var(--ease); }
  .switch[aria-checked='true'] { background: var(--violet); }
  .switch[aria-checked='true'] span { transform: translateX(16px); }
  @keyframes fade { from { opacity: 0; } }
  @keyframes enter { from { opacity: 0; transform: translate(-50%, -48%) scale(0.97); } }
</style>
