<script lang="ts">
  import { untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import { modeLabel, type Mode } from './modes';
  import { templatesForMode } from './promptTemplates';

  interface Props {
    modes?: Mode[];
    activeModeId?: string;
    onselect?: (text: string, modeId: string) => void;
  }
  let { modes = [], activeModeId = 'chat', onselect }: Props = $props();

  const availableModes = $derived(modes.filter((mode) => mode.available));
  let selectedTab = $state(untrack(() => activeModeId || 'chat'));
  let lastExternalMode = untrack(() => activeModeId);

  $effect(() => {
    if (activeModeId && activeModeId !== lastExternalMode) {
      lastExternalMode = activeModeId;
      selectedTab = activeModeId;
    }
  });

  $effect(() => {
    if (availableModes.length > 0 && !availableModes.some((m) => m.id === selectedTab)) {
      selectedTab = availableModes[0].id;
    }
  });

  const templates = $derived(templatesForMode(selectedTab));

  let tabButtons = $state<Record<string, HTMLButtonElement | null>>({});

  function promptText(item: { promptId: string; promptEn: string }): string {
    return i18n.locale === 'id' ? item.promptId : item.promptEn;
  }

  function onTabKeyDown(event: KeyboardEvent, index: number): void {
    const count = availableModes.length;
    if (count === 0) return;
    let nextIndex = -1;
    if (event.key === 'ArrowRight') nextIndex = (index + 1) % count;
    else if (event.key === 'ArrowLeft') nextIndex = (index - 1 + count) % count;
    else if (event.key === 'Home') nextIndex = 0;
    else if (event.key === 'End') nextIndex = count - 1;
    if (nextIndex < 0) return;
    event.preventDefault();
    const target = availableModes[nextIndex];
    selectedTab = target.id;
    tabButtons[target.id]?.focus();
  }
</script>

{#if availableModes.length > 0}
  <section class="templates" data-testid="prompt-templates" aria-label={i18n.t('templatesTitle')}>
    <div class="header">
      <h3 class="heading">{i18n.t('templatesTitle')}</h3>
      <span class="hint">{i18n.t('templatesHint')}</span>
    </div>

    <div class="tabs" role="tablist" aria-label={i18n.t('templatesTitle')}>
      {#each availableModes as mode, idx (mode.id)}
        <button
          bind:this={tabButtons[mode.id]}
          type="button"
          role="tab"
          id={`template-tab-${mode.id}`}
          aria-controls={`template-panel-${mode.id}`}
          tabindex={selectedTab === mode.id ? 0 : -1}
          class="tab"
          class:active={selectedTab === mode.id}
          aria-selected={selectedTab === mode.id}
          data-testid={`template-tab-${mode.id}`}
          onclick={() => (selectedTab = mode.id)}
          onkeydown={(event) => onTabKeyDown(event, idx)}
        >
          {modeLabel(mode, i18n.locale)}
        </button>
      {/each}
    </div>

    <div
      class="list"
      role="tabpanel"
      id={`template-panel-${selectedTab}`}
      aria-labelledby={`template-tab-${selectedTab}`}
    >
      {#each templates as item (item.id)}
        {@const text = promptText(item)}
        <button
          type="button"
          class="template-item"
          data-testid="prompt-template-item"
          data-template={text}
          onclick={() => onselect?.(text, selectedTab)}
        >
          <span class="title">
            <Icon name="compose" size={14} />
            <span>{i18n.locale === 'id' ? item.titleId : item.titleEn}</span>
          </span>
          <span class="preview">{text}</span>
        </button>
      {/each}
    </div>
  </section>
{/if}

<style>
  .templates {
    margin-top: 24px;
    padding-top: 18px;
    border-top: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 6px 12px;
  }
  .heading {
    margin: 0;
    color: var(--text);
    font-size: 13.5px;
    font-weight: 500;
  }
  .hint {
    color: var(--faint);
    font-size: 12px;
  }
  .tabs {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .tab {
    padding: 5px 11px;
    border: 1px solid var(--line);
    border-radius: 7px;
    background: var(--ground);
    color: var(--mute);
    font-size: 12.5px;
    transition:
      color 140ms var(--ease-out),
      border-color 140ms var(--ease-out),
      background-color 140ms var(--ease-out);
  }
  .tab.active {
    border-color: var(--accent);
    background: var(--violet-wash);
    color: var(--text);
  }
  @media (hover: hover) and (pointer: fine) {
    .tab:hover:not(.active) {
      color: var(--text);
      border-color: var(--line-strong);
    }
  }
  .list {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(240px, 100%), 1fr));
    gap: 8px;
  }
  .template-item {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 4px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 9px;
    background: color-mix(in oklab, var(--surface) 70%, transparent);
    text-align: left;
    min-width: 0;
    transition:
      border-color 140ms var(--ease-out),
      background-color 140ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .template-item:hover {
      border-color: var(--line-strong);
      background: var(--surface);
    }
  }
  .title {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--accent);
    font-size: 12.5px;
    font-weight: 500;
  }
  .preview {
    color: var(--mute);
    font-size: 12.5px;
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  @media (prefers-reduced-motion: reduce) {
    .tab,
    .template-item {
      transition: none;
    }
  }
</style>
