<script lang="ts">
  // A · Kanvas: a coloured icon rail, the thread in the middle, and a canvas that slides in
  // beside it whenever an answer carries a visual (Claude artifacts / ChatGPT canvas).
  import Composer from '../lib/Composer.svelte';
  import Icon from '../lib/Icon.svelte';
  import Mark from '../lib/Mark.svelte';
  import NNFlow from '../lib/NNFlow.svelte';
  import Thread from '../lib/Thread.svelte';
  import { proto } from '../lib/proto.svelte';
  import { answer, suggestions, user } from '../lib/data';

  const s = $derived(proto.screen === 'settings' ? proto.behind : proto.screen);
  const home = $derived(s === 'home');
  let canvasClosed = $state(false);
  const canvas = $derived((s === 'answer' || s === 'approval') && !canvasClosed);
  let menu = $state(false);

  const rail = [
    { icon: 'compose', label: 'Percakapan baru', act: () => proto.go('home') },
    { icon: 'search', label: 'Cari' },
    { icon: 'folder', label: 'Proyek' },
    { icon: 'shapes', label: 'Artifact' },
  ];
</script>

<svelte:window onclick={() => (menu = false)} />

<div class="shell" class:with-canvas={canvas}>
  <nav class="rail" aria-label="Navigasi">
    <div class="brand"><Mark size={28} /></div>
    {#each rail as r (r.icon)}
      <button class="r" class:on={r.icon === 'compose' && home} aria-label={r.label} title={r.label} onclick={r.act}><Icon name={r.icon} size={20} /></button>
    {/each}
    <span class="grow"></span>
    <button class="r" class:on={proto.screen === 'settings'} aria-label="Pengaturan" title="Pengaturan" onclick={() => proto.go('settings')}><Icon name="sliders" size={20} /></button>
    <button class="r" aria-label="Ganti tema" title="Ganti tema" onclick={() => (proto.theme = proto.theme === 'dark' ? 'light' : 'dark')}><Icon name={proto.theme === 'dark' ? 'sun' : 'moon'} size={19} /></button>
    <span class="avatar" title={user.name}>{user.name[0]}</span>
  </nav>

  <main class="work">
    {#if home}
      <svg class="arcs" viewBox="0 0 800 600" preserveAspectRatio="xMaxYMax slice" aria-hidden="true">
        <path d="M300 640 C430 520 600 445 860 405" class="arc v" />
        <path d="M540 660 C640 570 740 525 860 505" class="arc g" />
      </svg>
    {:else}
      <header class="top">
        <div class="menu-wrap">
          <button class="title" aria-haspopup="menu" aria-expanded={menu} onclick={(e) => { e.stopPropagation(); menu = !menu; }}>
            {answer.title}<Icon name="down" size={15} />
          </button>
          {#if menu}
            <div class="menu" role="menu">
              <button role="menuitem"><Icon name="compose" size={16} />Ubah nama</button>
              <button role="menuitem"><Icon name="folder" size={16} />Pindahkan ke proyek</button>
              <button role="menuitem"><Icon name="share" size={16} />Buka folder</button>
            </div>
          {/if}
        </div>
        <span class="grow"></span>
        {#if s === 'answer' || s === 'approval'}
          <button class="tb" class:on={canvas} aria-pressed={canvas} aria-label="Kanvas" title="Kanvas" onclick={() => (canvasClosed = !canvasClosed)}><Icon name="panel" size={18} /></button>
        {/if}
      </header>
    {/if}

    <div class="scroll">
      <div class="col" class:home>
        {#if home}
          <div class="greet">
            <h1>Selamat sore, {user.name}</h1>
            <p>Apa yang ingin Anda pahami hari ini?</p>
          </div>
          <ul class="sugs">
            {#each suggestions as sg, i (sg.title)}
              <li style:animation-delay="{120 + i * 50}ms">
                <button onclick={() => proto.send()}>
                  <span class="si"><Icon name={sg.icon} size={17} /></span>
                  <span class="st">{sg.title}</span>
                  <span class="sh">{sg.hint}</span>
                </button>
              </li>
            {/each}
          </ul>
        {:else}
          <Thread visual="card" onopen={() => (canvasClosed = false)} />
        {/if}
      </div>
    </div>

    <div class="dock"><div class="col"><Composer layout="dock" /></div></div>
  </main>

  {#if canvas}
    <aside class="canvas" aria-label="Kanvas">
      <header>
        <span class="ci"><Icon name="shapes" size={16} /></span>
        <span class="ct">{answer.title}</span>
        <span class="tag">Diagram</span>
        <span class="grow"></span>
        <button class="tb" aria-label="Layar penuh" title="Layar penuh"><Icon name="expand" size={16} /></button>
        <button class="tb" aria-label="Tutup kanvas" title="Tutup kanvas" onclick={() => (canvasClosed = true)}><Icon name="close" size={17} /></button>
      </header>
      <div class="cbody">
        <NNFlow large />
        <p class="cap">{answer.summary}</p>
      </div>
    </aside>
  {/if}
</div>

<style>
  .shell { height: 100vh; display: grid; grid-template-columns: 64px minmax(0, 1fr); transition: grid-template-columns 320ms var(--ease); }
  .shell.with-canvas { grid-template-columns: 64px minmax(0, 1fr) minmax(420px, 46%); }

  .rail {
    display: flex; flex-direction: column; align-items: center; gap: 4px;
    padding: 16px 0 14px;
    background: linear-gradient(180deg, #1d1233 0%, #150d26 100%);
    color: #e9def0;
  }
  .brand { height: 44px; display: grid; place-items: center; margin-bottom: 10px; }
  .r { width: 40px; height: 40px; border-radius: 12px; display: grid; place-items: center; color: rgb(233 222 240 / 0.72); transition: background-color 120ms var(--ease), color 120ms var(--ease); }
  .r:hover { background: rgb(255 255 255 / 0.08); color: #fff; }
  .r.on { background: rgb(255 255 255 / 0.12); color: #fff; }
  .grow { flex: 1; }
  .avatar { margin-top: 8px; width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center; font-size: 13px; font-weight: 600; background: #f6c177; color: #2a1846; }

  .work { position: relative; display: flex; flex-direction: column; min-width: 0; overflow: hidden; }
  .arcs { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; animation: bloom 900ms var(--ease) both; }
  .arc { fill: none; stroke-width: 1.4; }
  .arc.v { stroke: var(--violet); opacity: 0.45; filter: drop-shadow(0 0 18px var(--glow-a)); }
  .arc.g { stroke: var(--gold); opacity: 0.55; filter: drop-shadow(0 0 14px var(--glow-gold)); }

  .top { height: 52px; flex: none; display: flex; align-items: center; padding: 0 12px 0 20px; }
  .title { display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 10px; margin-left: -10px; border-radius: 10px; font-weight: 600; font-size: 14.5px; }
  .title:hover { background: var(--raise); }
  .tb { width: 34px; height: 34px; border-radius: 10px; display: grid; place-items: center; color: var(--mute); }
  .tb:hover, .tb.on { background: var(--raise); color: var(--text); }
  .menu-wrap { position: relative; }
  .menu { position: absolute; top: calc(100% + 6px); left: -10px; z-index: 30; min-width: 220px; padding: 6px; background: var(--surface); border: 1px solid var(--line-strong); border-radius: var(--r-card); box-shadow: var(--shadow); animation: rise 160ms var(--ease); }
  .menu button { width: 100%; display: flex; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 8px; font-size: 14px; color: var(--text); }
  .menu button:hover { background: var(--raise); }

  .scroll { flex: 1; overflow: auto; position: relative; }
  .col { width: min(720px, 100% - 48px); margin: 0 auto; padding: 20px 0 32px; }
  .col.home { min-height: 100%; display: flex; flex-direction: column; justify-content: center; padding-bottom: 6vh; }
  .greet { animation: rise 500ms var(--ease) both; }
  h1 { font: 400 46px/1.1 var(--serif); letter-spacing: -0.015em; margin: 0; }
  .greet p { margin: 10px 0 0; color: var(--mute); font-size: 17px; }
  .sugs { list-style: none; margin: 34px 0 0; padding: 0; border-top: 1px solid var(--line); }
  .sugs li { border-bottom: 1px solid var(--line); animation: rise 420ms var(--ease) both; }
  .sugs button { width: 100%; display: flex; align-items: center; gap: 14px; padding: 12px 10px; margin: 0 -10px; width: calc(100% + 20px); border-radius: var(--r-row); text-align: left; transition: background-color 120ms var(--ease); }
  .sugs button:hover { background: var(--raise); }
  .si { width: 32px; height: 32px; border-radius: 9px; display: grid; place-items: center; background: var(--violet-wash); color: var(--violet-ink); flex: none; }
  .st { flex: 1; font-size: 15px; }
  .sh { color: var(--faint); font-size: 13.5px; }

  .dock { flex: none; padding: 0 0 18px; background: linear-gradient(transparent, var(--ground) 30%); }
  .dock .col { padding: 0; }

  .canvas { display: flex; flex-direction: column; min-width: 0; background: var(--side); border-left: 1px solid var(--line); animation: slide 360ms var(--ease) both; }
  .canvas header { height: 52px; flex: none; display: flex; align-items: center; gap: 10px; padding: 0 10px 0 18px; border-bottom: 1px solid var(--line); }
  .ci { color: var(--violet-ink); display: grid; }
  .ct { font-weight: 600; font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .tag { font-size: 12px; color: var(--mute); padding: 2px 8px; border-radius: 6px; background: var(--raise); }
  .cbody { flex: 1; overflow: auto; display: flex; flex-direction: column; justify-content: center; padding: 24px; }
  .cap { color: var(--mute); text-align: center; max-width: 52ch; margin: 8px auto 0; font-size: 14.5px; }
  @keyframes slide { from { opacity: 0; transform: translateX(32px); } }
</style>
