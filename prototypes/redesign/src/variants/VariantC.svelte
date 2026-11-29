<script lang="ts">
  // C · Klasik: the ChatGPT / Claude standard played straight. Labelled sidebar with dated
  // history, model picker top-left, conversation actions tucked behind one menu.
  import Composer from '../lib/Composer.svelte';
  import Icon from '../lib/Icon.svelte';
  import Mark from '../lib/Mark.svelte';
  import Thread from '../lib/Thread.svelte';
  import { proto } from '../lib/proto.svelte';
  import { history, models, suggestions, user } from '../lib/data';

  const s = $derived(proto.screen === 'settings' ? proto.behind : proto.screen);
  const home = $derived(s === 'home');
  let open = $state(true);
  let menu = $state<'model' | 'more' | null>(null);

  const nav = [
    { icon: 'compose', label: 'Percakapan baru', key: '⌘N', act: () => proto.go('home') },
    { icon: 'search', label: 'Cari', key: '⌘K' },
    { icon: 'folder', label: 'Proyek' },
    { icon: 'shapes', label: 'Artifact' },
  ];
  function toggle(e: MouseEvent, m: 'model' | 'more') { e.stopPropagation(); menu = menu === m ? null : m; }
</script>

<svelte:window onclick={() => (menu = null)} onkeydown={(e) => { if (e.metaKey && e.key === '\\') open = !open; }} />

<div class="shell" class:closed={!open}>
  <aside class="side" aria-label="Sidebar">
    <div class="sh">
      <div class="brand"><Mark size={22} /><span class="word">Sasmita</span></div>
      <button class="tb" aria-label="Tutup sidebar" title="Tutup sidebar (⌘\)" onclick={() => (open = false)}><Icon name="panel" size={18} /></button>
    </div>
    <div class="nav">
      {#each nav as n (n.label)}
        <button class="row" class:on={n.icon === 'compose' && home} onclick={n.act}>
          <Icon name={n.icon} size={18} /><span>{n.label}</span>{#if n.key}<kbd>{n.key}</kbd>{/if}
        </button>
      {/each}
    </div>
    <div class="hist">
      {#each history as g (g.group)}
        <div class="group">{g.group}</div>
        {#each g.items as item, i (item)}
          <button class="row item" class:on={!home && g.group === 'Hari ini' && i === 0} onclick={() => proto.go('answer')}>
            <span class="trunc">{item}</span>
            {#if g.group === 'Hari ini' && i === 1}<span class="done" title="Selesai di latar belakang"></span>{/if}
          </button>
        {/each}
      {/each}
    </div>
    <div class="foot">
      <span class="avatar">{user.name[0]}</span>
      <span class="who"><span>{user.name}</span><span class="st"><span class="okdot"></span>Anthropic terhubung</span></span>
      <button class="tb" aria-label="Pengaturan" title="Pengaturan" onclick={() => proto.go('settings')}><Icon name="sliders" size={18} /></button>
    </div>
  </aside>

  <main class="main">
    {#if !home}<div class="glow quiet" aria-hidden="true"></div>{:else}<div class="glow" aria-hidden="true"></div>{/if}
    <header class="top">
      {#if !open}
        <button class="tb" aria-label="Buka sidebar" title="Buka sidebar (⌘\)" onclick={() => (open = true)}><Icon name="panel" size={18} /></button>
        <button class="tb" aria-label="Percakapan baru" title="Percakapan baru" onclick={() => proto.go('home')}><Icon name="compose" size={18} /></button>
      {/if}
      <div class="mw">
        <button class="picker" aria-haspopup="listbox" aria-expanded={menu === 'model'} onclick={(e) => toggle(e, 'model')}>{proto.model}<Icon name="down" size={15} /></button>
        {#if menu === 'model'}
          <div class="menu" role="listbox">
            {#each models as m (m)}
              <button role="option" aria-selected={m === proto.model} onclick={() => (proto.model = m)}><span>{m}</span>{#if m === proto.model}<Icon name="check" size={15} />{/if}</button>
            {/each}
          </div>
        {/if}
      </div>
      <span class="grow"></span>
      <button class="tb" aria-label="Ganti tema" title="Ganti tema" onclick={() => (proto.theme = proto.theme === 'dark' ? 'light' : 'dark')}><Icon name={proto.theme === 'dark' ? 'sun' : 'moon'} size={18} /></button>
      {#if !home}
        <div class="mw">
          <button class="tb" aria-label="Aksi percakapan" aria-haspopup="menu" aria-expanded={menu === 'more'} onclick={(e) => toggle(e, 'more')}><Icon name="dots" size={18} /></button>
          {#if menu === 'more'}
            <div class="menu right" role="menu">
              <button role="menuitem"><Icon name="compose" size={16} />Ubah nama</button>
              <button role="menuitem"><Icon name="folder" size={16} />Pindahkan ke proyek</button>
              <button role="menuitem"><Icon name="share" size={16} />Buka folder</button>
            </div>
          {/if}
        </div>
      {/if}
    </header>

    {#if home}
      <div class="center">
        <div class="greet"><Mark size={36} /><h1>Selamat sore, {user.name}</h1></div>
        <div class="cwrap"><Composer layout="classic" showModel={false} /></div>
        <div class="chips">
          {#each suggestions as sg, i (sg.title)}
            <button style:animation-delay="{160 + i * 40}ms" onclick={() => proto.send()}><Icon name={sg.icon} size={15} />{sg.title}</button>
          {/each}
        </div>
      </div>
    {:else}
      <div class="scroll"><div class="col"><Thread visual="inline" /></div></div>
      <div class="dock">
        <div class="col"><Composer layout="classic" showModel={false} /></div>
        <p class="note">Sasmita bisa keliru. Data Anda tetap di Mac ini kecuali dikirim ke provider.</p>
      </div>
    {/if}
  </main>
</div>

<style>
  .shell { height: 100vh; display: grid; grid-template-columns: 264px minmax(0, 1fr); transition: grid-template-columns 280ms var(--ease); }
  .shell.closed { grid-template-columns: 0 minmax(0, 1fr); }
  .side { display: flex; flex-direction: column; min-width: 0; overflow: hidden; background: var(--side); border-right: 1px solid var(--line); }
  .closed .side { border-right-color: transparent; }
  .sh { height: 56px; flex: none; display: flex; align-items: center; justify-content: space-between; padding: 0 10px 0 16px; }
  .brand { display: flex; align-items: center; gap: 10px; }
  .word { font: 400 21px var(--serif); letter-spacing: 0.01em; }
  .tb { width: 34px; height: 34px; border-radius: 10px; display: grid; place-items: center; color: var(--mute); flex: none; }
  .tb:hover { background: var(--raise); color: var(--text); }
  .nav { padding: 4px 8px 10px; display: grid; gap: 1px; }
  .row { width: 100%; display: flex; align-items: center; gap: 11px; height: 36px; padding: 0 10px; border-radius: var(--r-row); text-align: left; font-size: 14px; color: var(--text); white-space: nowrap; }
  .row :global(svg) { color: var(--mute); }
  .row:hover, .row.on { background: var(--raise); }
  .row span:first-of-type { flex: 1; }
  kbd { font: 11px var(--mono); color: var(--faint); opacity: 0; transition: opacity 120ms var(--ease); }
  .row:hover kbd { opacity: 1; }
  .hist { flex: 1; overflow: auto; padding: 0 8px 12px; }
  .group { padding: 14px 10px 4px; font-size: 12.5px; color: var(--faint); }
  .item { height: 34px; color: color-mix(in oklab, var(--text) 85%, var(--mute)); }
  .trunc { overflow: hidden; text-overflow: ellipsis; }
  .done { width: 7px; height: 7px; border-radius: 50%; background: var(--ok); flex: none; }
  .foot { flex: none; display: flex; align-items: center; gap: 10px; padding: 10px 10px 12px 14px; border-top: 1px solid var(--line); }
  .avatar { width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center; font-size: 13px; font-weight: 600; background: var(--violet-deep); color: #f4ece1; flex: none; }
  .who { flex: 1; display: grid; font-size: 13.5px; line-height: 1.3; }
  .st { display: flex; align-items: center; gap: 6px; color: var(--faint); font-size: 12px; }
  .okdot { width: 6px; height: 6px; border-radius: 50%; background: var(--ok); }

  .main { position: relative; display: flex; flex-direction: column; min-width: 0; overflow: hidden; isolation: isolate; }
  .glow { position: absolute; z-index: -1; left: 50%; top: -38vh; width: 90vw; height: 70vh; translate: -50% 0; background: radial-gradient(50% 50% at 50% 50%, var(--glow-a), transparent); opacity: 0.7; pointer-events: none; transition: opacity 500ms var(--ease); animation: fade 900ms var(--ease) both; }
  .glow.quiet { opacity: 0.18; }
  .top { height: 56px; flex: none; display: flex; align-items: center; gap: 4px; padding: 0 12px 0 14px; }
  .grow { flex: 1; }
  .mw { position: relative; }
  .picker { display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 10px; border-radius: 10px; font-size: 15px; font-weight: 600; }
  .picker:hover { background: var(--raise); }
  .menu { position: absolute; top: calc(100% + 6px); left: 0; z-index: 30; min-width: 230px; padding: 6px; background: var(--surface); border: 1px solid var(--line-strong); border-radius: var(--r-card); box-shadow: var(--shadow); animation: rise 160ms var(--ease); }
  .menu.right { left: auto; right: 0; }
  .menu button { width: 100%; display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 8px 10px; border-radius: 8px; font-size: 14px; }
  .menu[role='menu'] button { justify-content: flex-start; }
  .menu button:hover { background: var(--raise); }
  .menu button[aria-selected='true'] { color: var(--violet-ink); }

  .center { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 0 24px 12vh; }
  .greet { display: flex; align-items: center; gap: 16px; margin-bottom: 28px; animation: rise 600ms var(--ease) both; }
  h1 { font: 400 46px/1.1 var(--serif); letter-spacing: -0.015em; margin: 0; }
  .cwrap { width: min(720px, 100%); animation: rise 600ms 80ms var(--ease) both; }
  .chips { width: min(720px, 100%); display: flex; flex-wrap: wrap; justify-content: center; gap: 8px; margin-top: 16px; }
  .chips button { display: inline-flex; align-items: center; gap: 8px; height: 36px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--line); font-size: 13.5px; color: var(--mute); animation: rise 400ms var(--ease) both; transition: color 120ms var(--ease), border-color 120ms var(--ease), background-color 120ms var(--ease); }
  .chips button:hover { color: var(--text); border-color: var(--line-strong); background: var(--raise); }

  .scroll { flex: 1; overflow: auto; }
  .col { width: min(720px, 100% - 48px); margin: 0 auto; padding: 8px 0 28px; }
  .dock { flex: none; padding: 0 0 10px; }
  .dock .col { padding: 0; }
  .note { margin: 8px 0 0; text-align: center; font-size: 12px; color: var(--faint); }
  @keyframes fade { from { opacity: 0; } }
</style>
