<script lang="ts">
  // B · Fokus: no sidebar. One centered composer on an aurora horizon (Gemini / Grok home);
  // history, projects and commands live behind ⌘K. The horizon breathes while Sasmita works.
  import Composer from '../lib/Composer.svelte';
  import Icon from '../lib/Icon.svelte';
  import Mark from '../lib/Mark.svelte';
  import Thread from '../lib/Thread.svelte';
  import { proto } from '../lib/proto.svelte';
  import { history, modes, user } from '../lib/data';

  const s = $derived(proto.screen === 'settings' ? proto.behind : proto.screen);
  const home = $derived(s === 'home');
  let palette = $state(false);
  let query = $state('');

  const commands = [
    { icon: 'compose', label: 'Percakapan baru', key: '⌘N', act: () => proto.go('home') },
    { icon: 'sliders', label: 'Buka pengaturan', key: '⌘,', act: () => proto.go('settings') },
    { icon: 'moon', label: 'Ganti tema', key: '', act: () => (proto.theme = proto.theme === 'dark' ? 'light' : 'dark') },
  ];
  const recents = $derived(
    history.flatMap((g) => g.items).filter((t) => t.toLowerCase().includes(query.toLowerCase())).slice(0, 6),
  );

  function onkeydown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      palette = !palette;
    }
    if (e.key === 'Escape') palette = false;
  }
  function run(fn: () => void) { palette = false; fn(); }
  function focus(node: HTMLInputElement) { node.focus(); }
</script>

<svelte:window {onkeydown} />

<div class="shell" class:home class:working={s === 'thinking'}>
  <div class="aurora" aria-hidden="true">
    <div class="bloom"></div>
    <svg class="horizon" viewBox="0 0 1000 200" preserveAspectRatio="none"><path d="M-20 190 Q500 40 1020 190" /></svg>
  </div>

  <header class="top">
    <button class="brand" onclick={() => (palette = true)} aria-label="Riwayat dan perintah">
      <Mark size={22} /><span class="word">Sasmita</span>
    </button>
    <span class="grow"></span>
    <button class="search" onclick={() => (palette = true)}><Icon name="search" size={16} /><span>Cari</span><kbd>⌘K</kbd></button>
    <button class="tb" aria-label="Percakapan baru" title="Percakapan baru" onclick={() => proto.go('home')}><Icon name="compose" size={18} /></button>
    <button class="tb" aria-label="Pengaturan" title="Pengaturan" onclick={() => proto.go('settings')}><Icon name="sliders" size={18} /></button>
  </header>

  {#if home}
    <main class="center">
      <h1>Selamat sore, {user.name}</h1>
      <div class="cwrap"><Composer layout="pill" placeholder="Tanya, tempel, atau lampirkan file" /></div>
      <div class="modes" role="radiogroup" aria-label="Mode">
        {#each modes.slice(1) as m, i (m)}
          <button role="radio" aria-checked={proto.mode === m} style:animation-delay="{200 + i * 40}ms" onclick={() => (proto.mode = proto.mode === m ? 'Chat' : m)}>{m}</button>
        {/each}
      </div>
    </main>
  {:else}
    <main class="scroll">
      <div class="col"><Thread visual="inline" /></div>
    </main>
    <div class="dock"><div class="col"><Composer layout="pill" /></div></div>
  {/if}
</div>

{#if palette}
  <div class="scrim" role="presentation" onclick={() => (palette = false)}></div>
  <div class="palette" role="dialog" aria-modal="true" aria-label="Cari">
    <div class="pin"><Icon name="search" size={18} /><input placeholder="Cari percakapan atau perintah" bind:value={query} {@attach focus} /></div>
    <div class="plist">
      {#if recents.length}
        <div class="pg">Percakapan</div>
        {#each recents as t (t)}
          <button class="pi" onclick={() => run(() => proto.go('answer'))}><Icon name="compose" size={16} /><span>{t}</span></button>
        {/each}
      {/if}
      <div class="pg">Perintah</div>
      {#each commands as c (c.label)}
        <button class="pi" onclick={() => run(c.act)}><Icon name={c.icon} size={16} /><span>{c.label}</span>{#if c.key}<kbd>{c.key}</kbd>{/if}</button>
      {/each}
    </div>
  </div>
{/if}

<style>
  .shell { position: relative; height: 100vh; display: flex; flex-direction: column; overflow: hidden; isolation: isolate; }

  .aurora { position: absolute; inset: 0; z-index: -1; pointer-events: none; }
  .bloom {
    position: absolute; left: 50%; bottom: -46vh; width: 140vw; height: 80vh; translate: -50% 0;
    background:
      radial-gradient(closest-side, var(--glow-a), transparent 70%),
      radial-gradient(closest-side at 62% 40%, var(--glow-b), transparent 70%);
    filter: blur(20px);
    opacity: 0.35; transform-origin: 50% 100%;
    transition: opacity 600ms var(--ease), transform 600ms var(--ease);
  }
  .horizon { position: absolute; left: 0; right: 0; bottom: 0; width: 100%; height: 22vh; opacity: 0.35; transition: opacity 600ms var(--ease), transform 600ms var(--ease); transform: translateY(40%); }
  .horizon path { fill: none; stroke: var(--gold); stroke-width: 1.2; vector-effect: non-scaling-stroke; filter: drop-shadow(0 -4px 12px var(--glow-gold)); }
  .home .bloom { opacity: 1; animation: bloom 1000ms var(--ease) both; }
  .home .horizon { opacity: 0.9; transform: none; }
  .working .bloom { opacity: 0.8; animation: pulse 2.4s ease-in-out infinite; }
  @keyframes pulse { 50% { transform: scale(1.06); opacity: 1; } }

  .top { height: 56px; flex: none; display: flex; align-items: center; gap: 4px; padding: 0 14px 0 18px; }
  .brand { display: flex; align-items: center; gap: 10px; height: 38px; padding: 0 12px 0 8px; margin-left: -8px; border-radius: 12px; }
  .brand:hover { background: var(--raise); }
  .word { font: 400 21px var(--serif); letter-spacing: 0.01em; }
  .grow { flex: 1; }
  .search { display: flex; align-items: center; gap: 8px; height: 34px; padding: 0 8px 0 12px; border-radius: 999px; border: 1px solid var(--line); color: var(--mute); font-size: 13.5px; margin-right: 6px; }
  .search:hover { color: var(--text); border-color: var(--line-strong); }
  kbd { font: 11.5px var(--mono); color: var(--faint); padding: 2px 6px; border-radius: 6px; background: var(--raise); }
  .tb { width: 36px; height: 36px; border-radius: 50%; display: grid; place-items: center; color: var(--mute); }
  .tb:hover { background: var(--raise); color: var(--text); }

  .center { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 0 24px 14vh; }
  h1 { font: 400 54px/1.1 var(--serif); letter-spacing: -0.015em; margin: 0 0 30px; text-align: center; animation: rise 600ms var(--ease) both; }
  .cwrap { width: min(700px, 100%); animation: rise 600ms 80ms var(--ease) both; }
  .modes { display: flex; flex-wrap: wrap; justify-content: center; gap: 8px; margin-top: 16px; }
  .modes button {
    height: 34px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--line); color: var(--mute); font-size: 13.5px;
    background: color-mix(in oklab, var(--ground) 60%, transparent);
    animation: rise 400ms var(--ease) both;
    transition: color 120ms var(--ease), border-color 120ms var(--ease), background-color 120ms var(--ease);
  }
  .modes button:hover { color: var(--text); border-color: var(--line-strong); }
  .modes button[aria-checked='true'] { color: var(--violet-ink); border-color: color-mix(in oklab, var(--violet) 60%, var(--line)); background: var(--violet-wash); }

  .scroll { flex: 1; overflow: auto; }
  .col { width: min(700px, 100% - 48px); margin: 0 auto; padding: 12px 0 28px; }
  .dock { flex: none; padding: 0 0 20px; }
  .dock .col { padding: 0; }

  .scrim { position: fixed; inset: 0; z-index: 40; background: rgb(8 5 12 / 0.5); animation: fade 160ms var(--ease) both; }
  :global([data-theme='light']) .scrim { background: rgb(40 20 60 / 0.2); }
  .palette {
    position: fixed; z-index: 41; top: 14vh; left: 50%; transform: translateX(-50%);
    width: min(600px, calc(100vw - 48px));
    background: var(--surface); border: 1px solid var(--line-strong); border-radius: 18px;
    box-shadow: 0 30px 80px -20px rgb(0 0 0 / 0.6); overflow: hidden;
    animation: drop 200ms var(--ease) both;
  }
  .pin { display: flex; align-items: center; gap: 12px; padding: 0 18px; height: 56px; border-bottom: 1px solid var(--line); color: var(--mute); }
  .pin input { flex: 1; border: 0; outline: 0; background: transparent; font-size: 16px; color: var(--text); }
  .pin input::placeholder { color: var(--faint); }
  .plist { padding: 6px; max-height: 50vh; overflow: auto; }
  .pg { padding: 10px 12px 4px; font-size: 12.5px; color: var(--faint); }
  .pi { width: 100%; display: flex; align-items: center; gap: 12px; padding: 9px 12px; border-radius: var(--r-row); font-size: 14.5px; text-align: left; color: var(--text); }
  .pi span { flex: 1; }
  .pi :global(svg) { color: var(--mute); }
  .pi:hover { background: var(--raise); }
  @keyframes fade { from { opacity: 0; } }
  @keyframes drop { from { opacity: 0; transform: translate(-50%, -8px) scale(0.98); } }
</style>
