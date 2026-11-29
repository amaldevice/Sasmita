<script lang="ts">
  import Icon from './Icon.svelte';
  import { proto } from './proto.svelte';
  import { modes, models } from './data';

  // layout: 'dock' = card with toolbar (A), 'pill' = one-line pill (B), 'classic' = ChatGPT-like card (C)
  let {
    layout = 'dock',
    placeholder = 'Tanya apa saja ke Sasmita',
    showModel = true,
  }: { layout?: 'dock' | 'pill' | 'classic'; placeholder?: string; showModel?: boolean } = $props();

  let text = $state('');
  let open = $state<'mode' | 'model' | null>(null);
  const working = $derived(proto.screen === 'thinking');

  function submit() {
    if (working) return proto.stop();
    if (!text.trim()) return;
    text = '';
    proto.send();
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      submit();
    }
  }

  function autosize(node: HTMLTextAreaElement) {
    const fit = () => {
      node.style.height = 'auto';
      node.style.height = Math.min(node.scrollHeight, 200) + 'px';
    };
    node.addEventListener('input', fit);
    return () => node.removeEventListener('input', fit);
  }
</script>

<svelte:window onclick={() => (open = null)} />

{#snippet chip(kind: 'mode' | 'model', value: string, list: string[])}
  <div class="menu-wrap">
    <button
      class="chip"
      class:on={open === kind}
      aria-haspopup="listbox"
      aria-expanded={open === kind}
      onclick={(e) => { e.stopPropagation(); open = open === kind ? null : kind; }}
    >
      {#if kind === 'mode'}<span class="chip-k">Mode</span>{/if}
      <span>{value}</span>
      <Icon name="down" size={14} />
    </button>
    {#if open === kind}
      <div class="menu" role="listbox">
        {#each list as item (item)}
          <button
            role="option"
            aria-selected={item === value}
            class="opt"
            onclick={() => { if (kind === 'mode') proto.mode = item; else proto.model = item; }}
          >
            <span>{item}</span>
            {#if item === value}<Icon name="check" size={15} />{/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>
{/snippet}

<div class="composer {layout}" class:working>
  {#if layout === 'pill'}
    <button class="icon-btn" aria-label="Lampirkan file" title="Lampirkan file"><Icon name="plus" size={20} /></button>
    <textarea rows="1" bind:value={text} {placeholder} {onkeydown} {@attach autosize} aria-label="Pesan"></textarea>
    {@render chip('model', proto.model, models)}
  {:else}
    <textarea rows="1" bind:value={text} {placeholder} {onkeydown} {@attach autosize} aria-label="Pesan"></textarea>
    <div class="bar">
      <button class="icon-btn" aria-label="Lampirkan file" title="Lampirkan file"><Icon name={layout === 'classic' ? 'plus' : 'clip'} size={19} /></button>
      {@render chip('mode', proto.mode, modes)}
      <span class="grow"></span>
      {#if showModel}{@render chip('model', proto.model, models)}{/if}
    </div>
  {/if}
  <button
    class="send"
    class:ready={text.trim() || working}
    disabled={!text.trim() && !working}
    aria-label={working ? 'Hentikan' : 'Kirim'}
    title={working ? 'Hentikan' : 'Kirim (Enter)'}
    onclick={submit}
  >
    <Icon name={working ? 'stop' : 'up'} size={18} />
  </button>
</div>

<style>
  .composer {
    position: relative;
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: var(--r-composer);
    box-shadow: var(--shadow);
    transition: border-color 200ms var(--ease), box-shadow 200ms var(--ease);
  }
  .composer:focus-within { border-color: var(--line-strong); }

  /* Signature: while Sasmita works, a violet-to-gold edge of light travels the rim. */
  .composer::before {
    content: '';
    position: absolute;
    inset: -1px;
    border-radius: inherit;
    padding: 1px;
    background: conic-gradient(from var(--arc), transparent 0 62%, var(--violet) 80%, var(--gold) 92%, transparent 100%);
    -webkit-mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
    -webkit-mask-composite: xor;
    mask-composite: exclude;
    opacity: 0;
    transition: opacity 300ms var(--ease);
    pointer-events: none;
  }
  .composer.working::before { opacity: 1; animation: sweep 2.4s linear infinite; }

  textarea {
    display: block;
    width: 100%;
    resize: none;
    border: 0;
    outline: 0;
    background: transparent;
    font-size: 15.5px;
    line-height: 1.5;
    padding: 16px 20px 6px;
  }
  textarea::placeholder { color: var(--faint); }

  .bar { display: flex; align-items: center; gap: 6px; padding: 6px 60px 10px 10px; }
  .grow { flex: 1; }
  .send { position: absolute; right: 10px; bottom: 10px; }

  .pill { display: flex; align-items: center; gap: 6px; padding: 8px 8px 8px 10px; }
  .pill textarea { padding: 8px 6px; }
  .pill .send { position: static; }

  .classic { border-radius: 24px; }

  .icon-btn {
    flex: none;
    width: 34px; height: 34px; border-radius: 50%;
    display: grid; place-items: center;
    color: var(--mute);
    transition: background-color 120ms var(--ease), color 120ms var(--ease);
  }
  .icon-btn:hover { background: var(--raise); color: var(--text); }

  .chip {
    display: inline-flex; align-items: center; gap: 6px;
    height: 32px; padding: 0 10px 0 12px;
    border-radius: 999px;
    color: var(--mute);
    font-size: 13.5px;
    white-space: nowrap;
    transition: background-color 120ms var(--ease), color 120ms var(--ease);
  }
  .chip:hover, .chip.on { background: var(--raise); color: var(--text); }
  .chip-k { color: var(--faint); }

  .send {
    flex: none;
    width: 36px; height: 36px; border-radius: 50%;
    display: grid; place-items: center;
    background: var(--raise);
    color: var(--faint);
    transition: background-color 160ms var(--ease), color 160ms var(--ease), transform 120ms var(--ease);
  }
  .send.ready { background: var(--ink-btn); color: var(--ink-btn-text); cursor: pointer; }
  .send.ready:active { transform: scale(0.94); }
  .send:disabled { cursor: default; }

  .menu-wrap { position: relative; }
  .menu {
    position: absolute; bottom: calc(100% + 8px); left: 0; z-index: 20;
    min-width: 200px; padding: 6px;
    background: var(--surface); border: 1px solid var(--line-strong);
    border-radius: var(--r-card);
    box-shadow: var(--shadow);
    transform-origin: bottom left;
    animation: pop 160ms var(--ease);
  }
  .pill .menu, .bar .grow ~ .menu-wrap .menu { left: auto; right: 0; transform-origin: bottom right; }
  .opt {
    width: 100%; display: flex; justify-content: space-between; align-items: center;
    padding: 8px 10px; border-radius: 8px; text-align: left; font-size: 14px;
  }
  .opt:hover { background: var(--raise); }
  .opt[aria-selected='true'] { color: var(--violet-ink); }
  @keyframes pop { from { opacity: 0; transform: scale(0.96) translateY(4px); } }
</style>
