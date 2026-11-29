<script lang="ts">
  // D · Gabungan: C's labelled sidebar that collapses into A's icon rail (⌘\), plus A's canvas.
  // Visuals sit in the thread by default; "Buka di kanvas" (or the setting) moves them to the
  // canvas, and opening the canvas tucks the sidebar into the rail until it closes again.
  import { untrack } from 'svelte';
  import Composer from '../lib/Composer.svelte';
  import CursorField from '../lib/CursorField.svelte';
  import Icon from '../lib/Icon.svelte';
  import Mark from '../lib/Mark.svelte';
  import NNFlow from '../lib/NNFlow.svelte';
  import SalesChart from '../lib/SalesChart.svelte';
  import Thread from '../lib/Thread.svelte';
  import { proto } from '../lib/proto.svelte';
  import { convos, history, models, sales, suggestions, user } from '../lib/data';

  const s = $derived(proto.screen === 'settings' ? proto.behind : proto.screen);
  const home = $derived(s === 'home');
  const hasVisual = $derived(s === 'answer' || s === 'approval');
  const c = $derived(convos[proto.convo]);

  let sideOpen = $state(new URLSearchParams(location.search).get('side') !== 'rail');
  let canvas = $state(false);
  let full = $state(false);
  let sideBefore = true;
  let menu = $state<'model' | 'more' | null>(null);

  function openCanvas() {
    if (canvas) return;
    sideBefore = sideOpen;
    sideOpen = false;
    canvas = true;
  }
  function closeCanvas() {
    if (!canvas) return;
    canvas = false;
    full = false;
    sideOpen = sideBefore;
  }

  // An answer with a visual follows the setting; leaving the conversation closes the canvas.
  $effect(() => {
    const visible = hasVisual;
    const pref = proto.visualPref;
    proto.convo;
    untrack(() => {
      if (!visible) closeCanvas();
      else if (pref === 'canvas') openCanvas();
    });
  });

  const nav = [
    { icon: 'compose', label: 'Percakapan baru', key: '⌘N', act: () => proto.go('home') },
    { icon: 'search', label: 'Cari', key: '⌘K' },
    { icon: 'folder', label: 'Proyek' },
    { icon: 'shapes', label: 'Artifact' },
  ];
  const convoOf = (title: string) => (title.startsWith('Tren penjualan') ? 'sales' : 'nn');
  const activeTitle = $derived(proto.convo === 'sales' ? 'Tren penjualan Q3 dari workbook' : 'Alur training neural network');

  function toggle(e: MouseEvent, m: 'model' | 'more') { e.stopPropagation(); menu = menu === m ? null : m; }
  function onkeydown(e: KeyboardEvent) {
    if (e.metaKey && e.key === '\\') { e.preventDefault(); sideOpen = !sideOpen; }
    if (e.key === 'Escape' && full) full = false;
  }
  const fmt = (n: number) => new Intl.NumberFormat('id-ID').format(n);
</script>

<svelte:window onclick={() => (menu = null)} {onkeydown} />

<div class="shell" class:rail={!sideOpen} class:with-canvas={canvas} class:full>
  <aside class="side" aria-label="Sidebar" data-testid="sidebar" data-state={sideOpen ? 'expanded' : 'rail'}>
    <div class="sh">
      <button class="brand" onclick={() => !sideOpen && (sideOpen = true)} aria-label={sideOpen ? 'Sasmita' : 'Buka sidebar'} title={sideOpen ? undefined : 'Buka sidebar (⌘\\)'}>
        <span class="mk"><Mark size={sideOpen ? 22 : 26} /></span>
        <span class="lbl word">Sasmita</span>
      </button>
      <button class="tb collapse" aria-label="Ciutkan sidebar" title="Ciutkan sidebar (⌘\)" onclick={() => (sideOpen = false)}><Icon name="panel" size={18} /></button>
    </div>

    <div class="nav">
      {#each nav as n (n.label)}
        <button class="row" class:on={n.icon === 'compose' && home} onclick={n.act} aria-label={n.label} title={sideOpen ? undefined : n.label}>
          <span class="ic"><Icon name={n.icon} size={19} /></span><span class="lbl">{n.label}</span>{#if n.key}<kbd class="lbl">{n.key}</kbd>{/if}
        </button>
      {/each}
    </div>

    <div class="hist" aria-hidden={!sideOpen}>
      {#each history as g (g.group)}
        <div class="group">{g.group}</div>
        {#each g.items as item, i (item)}
          <button class="row item" class:on={!home && item === activeTitle} tabindex={sideOpen ? 0 : -1} onclick={() => proto.open(convoOf(item))}>
            <span class="trunc">{item}</span>
            {#if g.group === 'Hari ini' && i === 1}<span class="done" title="Selesai di latar belakang"></span>{/if}
          </button>
        {/each}
      {/each}
    </div>

    <div class="foot">
      <span class="avatar" title={user.name}>{user.name[0]}</span>
      <span class="who lbl"><span>{user.name}</span><span class="st"><span class="okdot"></span>Anthropic terhubung</span></span>
      <button class="tb" aria-label="Pengaturan" title="Pengaturan" onclick={() => proto.go('settings')}><Icon name="sliders" size={18} /></button>
    </div>
  </aside>

  <main class="main">
    {#if home}<CursorField />{:else}<div class="glow quiet" aria-hidden="true"></div>{/if}
    <header class="top">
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
      {#if hasVisual}
        <button class="tb" class:on={canvas} aria-pressed={canvas} aria-label="Kanvas" title={canvas ? 'Tutup kanvas' : 'Buka di kanvas'} onclick={() => (canvas ? closeCanvas() : openCanvas())}><Icon name="canvas" size={18} /></button>
      {/if}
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
            <button style:animation-delay="{160 + i * 40}ms" onclick={() => proto.send(sg.icon === 'file' ? 'sales' : 'nn')}><Icon name={sg.icon} size={15} />{sg.title}</button>
          {/each}
        </div>
      </div>
    {:else}
      <div class="scroll"><div class="col"><Thread visual={canvas ? 'card' : 'inline'} onopen={openCanvas} oncanvas={openCanvas} /></div></div>
      <div class="dock">
        <div class="col"><Composer layout="classic" showModel={false} /></div>
        <p class="note">Sasmita bisa keliru. Data Anda tetap di Mac ini kecuali dikirim ke provider.</p>
      </div>
    {/if}
  </main>

  {#if canvas}
    <aside class="canvas" aria-label="Kanvas" data-testid="canvas">
      <header>
        <span class="ci"><Icon name={proto.convo === 'sales' ? 'chart' : 'shapes'} size={16} /></span>
        <span class="ct">{c.title}</span>
        <span class="tag">{c.kind}</span>
        <span class="grow"></span>
        <button class="tb" aria-label={full ? 'Keluar layar penuh' : 'Layar penuh'} title={full ? 'Keluar layar penuh (Esc)' : 'Layar penuh'} onclick={() => (full = !full)}><Icon name={full ? 'shrink' : 'expand'} size={16} /></button>
        <button class="tb" aria-label="Tutup kanvas" title="Tutup kanvas" onclick={closeCanvas}><Icon name="close" size={17} /></button>
      </header>
      <div class="cbody">
        {#if proto.convo === 'sales'}
          <SalesChart large />
          <table>
            <thead><tr><th>Bulan</th><th>Penjualan (juta Rp)</th><th>vs bulan lalu</th></tr></thead>
            <tbody>
              {#each sales.months.slice(5) as [m, v], i (m)}
                {@const prev = sales.months[4 + i][1]}
                {@const d = Math.round(((v - prev) / prev) * 100)}
                <tr><td>{m}</td><td class="num">{fmt(v)}</td><td class="num" class:up={d > 0}>{d > 0 ? '+' : ''}{d}%</td></tr>
              {/each}
            </tbody>
          </table>
        {:else}
          <NNFlow large />
          <p class="cap">{c.summary}</p>
        {/if}
      </div>
    </aside>
  {/if}
</div>

<style>
  .shell {
    --rail-w: 64px;
    height: 100vh; display: grid;
    grid-template-rows: minmax(0, 1fr);
    grid-template-columns: 264px minmax(0, 1fr) 0;
    transition: grid-template-columns 300ms var(--ease);
  }
  .shell.rail { grid-template-columns: var(--rail-w) minmax(0, 1fr) 0; }
  .shell.with-canvas { grid-template-columns: var(--rail-w) minmax(0, 1fr) minmax(420px, 48%); }
  .shell.with-canvas:not(.rail) { grid-template-columns: 264px minmax(0, 1fr) minmax(420px, 44%); }
  .shell.full { grid-template-columns: var(--rail-w) 0 minmax(0, 1fr); }
  .full .main { visibility: hidden; }

  /* Sidebar and rail are one element: icons stay put, labels fade, the shell colour stays. */
  .side {
    --s-ink: #ece2f0; --s-mute: rgb(236 226 240 / 0.66); --s-faint: rgb(236 226 240 / 0.46);
    --s-hover: rgb(255 255 255 / 0.07); --s-on: rgb(255 255 255 / 0.11); --s-line: rgb(255 255 255 / 0.07);
    display: flex; flex-direction: column; min-width: 0; overflow: hidden;
    background: linear-gradient(180deg, #1d1233 0%, #140d23 100%);
    color: var(--s-ink);
  }
  :global([data-theme='light']) .side {
    --s-ink: #241a33; --s-mute: #5e5470; --s-faint: #7a7088;
    --s-hover: rgb(75 45 155 / 0.07); --s-on: rgb(75 45 155 / 0.11); --s-line: rgb(75 45 155 / 0.1);
    background: linear-gradient(180deg, #efe7f1 0%, #ebe2ee 100%);
  }
  .lbl { white-space: nowrap; transition: opacity 180ms var(--ease); }
  .rail .lbl { opacity: 0; pointer-events: none; }

  .sh { height: 56px; flex: none; display: flex; align-items: center; justify-content: space-between; padding: 0 10px 0 8px; position: relative; }
  .brand { display: flex; align-items: center; gap: 10px; height: 40px; padding: 0 8px 0 0; border-radius: 12px; }
  .mk { width: 48px; display: grid; place-items: center; flex: none; }
  .rail .brand:hover { background: var(--s-hover); }
  .word { font: 400 21px var(--serif); letter-spacing: 0.01em; }
  .collapse { transition: opacity 160ms var(--ease); }
  .rail .collapse { opacity: 0; pointer-events: none; }

  .tb { width: 34px; height: 34px; border-radius: 10px; display: grid; place-items: center; color: var(--mute); flex: none; transition: background-color 120ms var(--ease), color 120ms var(--ease); }
  .tb:hover, .tb.on { background: var(--raise); color: var(--text); }
  .side .tb { color: var(--s-mute); }
  .side .tb:hover { background: var(--s-hover); color: var(--s-ink); }

  .nav { padding: 6px 8px 10px; display: grid; gap: 2px; }
  .row { width: 100%; display: flex; align-items: center; gap: 8px; height: 38px; padding: 0 10px 0 0; border-radius: var(--r-row); text-align: left; font-size: 14px; color: var(--s-ink); white-space: nowrap; overflow: hidden; transition: background-color 120ms var(--ease); }
  .ic { width: 48px; display: grid; place-items: center; flex: none; color: var(--s-mute); }
  .row:hover, .row.on { background: var(--s-hover); }
  .row.on { background: var(--s-on); }
  .row:hover .ic, .row.on .ic { color: var(--s-ink); }
  .row .lbl:first-of-type { flex: 1; }
  kbd { font: 11px var(--mono); color: var(--s-faint); opacity: 0; }
  .row:hover kbd { opacity: 1; }
  .rail .row:hover kbd { opacity: 0; }

  .hist { flex: 1; overflow: auto; padding: 0 8px 12px; transition: opacity 180ms var(--ease); }
  .rail .hist { opacity: 0; pointer-events: none; overflow: hidden; }
  .group { padding: 14px 12px 4px; font-size: 12.5px; color: var(--s-faint); white-space: nowrap; }
  .item { height: 34px; padding-left: 12px; color: color-mix(in oklab, var(--s-ink) 86%, transparent); }
  .trunc { flex: 1; overflow: hidden; text-overflow: ellipsis; }
  .done { width: 7px; height: 7px; border-radius: 50%; background: var(--ok); flex: none; }

  .foot { flex: none; display: flex; align-items: center; gap: 10px; padding: 10px 10px 12px 17px; border-top: 1px solid var(--s-line); transition: padding 300ms var(--ease); }
  .rail .foot { flex-direction: column-reverse; padding: 10px 0 14px; border-top-color: transparent; }
  .rail .who { display: none; }
  .avatar { width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center; font-size: 13px; font-weight: 600; background: #f6c177; color: #2a1846; flex: none; }
  .who { flex: 1; display: grid; font-size: 13.5px; line-height: 1.3; min-width: 0; }
  .st { display: flex; align-items: center; gap: 6px; color: var(--s-faint); font-size: 12px; }
  .okdot { width: 6px; height: 6px; border-radius: 50%; background: var(--ok); }

  .main { position: relative; display: flex; flex-direction: column; min-width: 0; overflow: clip; isolation: isolate; }
  .glow { position: absolute; z-index: -1; left: 50%; top: -38vh; width: 90vw; height: 70vh; translate: -50% 0; background: radial-gradient(50% 50% at 50% 50%, var(--glow-a), transparent); opacity: 0.7; pointer-events: none; transition: opacity 500ms var(--ease); }
  .glow.quiet { opacity: 0.16; }
  .top { height: 56px; flex: none; display: flex; align-items: center; gap: 4px; padding: 0 12px 0 14px; }
  .grow { flex: 1; }
  .mw { position: relative; }
  .picker { display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 10px; border-radius: 10px; font-size: 15px; font-weight: 600; white-space: nowrap; }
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
  .note { margin: 8px 0 0; text-align: center; font-size: 12px; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; padding: 0 16px; }

  .canvas { display: flex; flex-direction: column; min-width: 0; overflow: hidden; background: var(--side); border-left: 1px solid var(--line); animation: slide 360ms var(--ease) both; }
  .canvas header { height: 56px; flex: none; display: flex; align-items: center; gap: 10px; padding: 0 10px 0 18px; border-bottom: 1px solid var(--line); }
  .ci { color: var(--violet-ink); display: grid; }
  .ct { font-weight: 600; font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .tag { font-size: 12px; color: var(--mute); padding: 2px 8px; border-radius: 6px; background: var(--raise); white-space: nowrap; }
  .cbody { flex: 1; overflow: auto; display: flex; flex-direction: column; justify-content: center; gap: 8px; padding: 24px; }
  .full .cbody { padding: 40px max(24px, 8vw); }
  .full .cbody > :global(figure) { width: 100%; max-width: 900px; margin: 0 auto; }
  .cap { color: var(--mute); text-align: center; max-width: 52ch; margin: 8px auto 0; font-size: 14.5px; }
  table { width: 100%; max-width: 560px; margin: 8px auto 0; border-collapse: collapse; font-size: 13.5px; }
  th { text-align: left; font-weight: 500; color: var(--mute); padding: 8px 10px; border-bottom: 1px solid var(--line-strong); }
  td { padding: 8px 10px; border-bottom: 1px solid var(--line); }
  th:not(:first-child), td:not(:first-child) { text-align: right; }
  td.up { color: var(--ok); }
  @keyframes slide { from { opacity: 0; transform: translateX(32px); } }
</style>
