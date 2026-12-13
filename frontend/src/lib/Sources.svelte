<script lang="ts">
  import { i18n } from './i18n.svelte';
  import type { SearchSource } from './types';

  let {
    sources = [],
    unavailable = false,
    open = false,
    highlight = 0,
    ontoggle,
  }: {
    sources?: SearchSource[];
    unavailable?: boolean;
    open?: boolean;
    highlight?: number;
    ontoggle?: () => void;
  } = $props();

  function domainOf(url: string): string {
    try {
      return new URL(url).hostname;
    } catch {
      return '';
    }
  }
</script>

{#if unavailable}
  <p class="unavailable" data-testid="websearch-unavailable">{i18n.t('webSearchUnavailable')}</p>
{:else if sources.length > 0}
  <div class="sources" data-testid="sources-panel">
    <button
      type="button"
      class="toggle"
      data-testid="sources-toggle"
      aria-expanded={open}
      onclick={() => ontoggle?.()}
      >{sources.length}
      {i18n.t('sources')} · {open ? i18n.t('hideSources') : i18n.t('showSources')}</button
    >
    {#if open}
      <ol class="list">
        {#each sources as source (source.n)}
          <li data-testid={`source-${source.n}`} class:highlight={highlight === source.n}>
            <span class="num">{source.n}</span>
            <a href={source.url} target="_blank" rel="noopener noreferrer">
              <span class="title">{source.title}</span>
              <span class="domain">{domainOf(source.url)}</span>
            </a>
          </li>
        {/each}
      </ol>
    {/if}
  </div>
{/if}

<style>
  .sources {
    margin-top: 14px;
  }
  .toggle {
    padding: 6px 12px;
    border-radius: 999px;
    border: 1px solid var(--line-strong);
    background: var(--surface);
    color: var(--text);
    font-size: 12.5px;
  }
  @media (hover: hover) and (pointer: fine) {
    .toggle:hover {
      border-color: var(--accent);
      background: var(--raise);
    }
  }
  .list {
    list-style: none;
    margin: 10px 0 0;
    padding: 8px;
    border: 1px solid var(--line);
    border-radius: 14px;
    background: var(--surface);
    display: flex;
    flex-direction: column;
    gap: 3px;
    max-height: 420px;
    overflow: auto;
  }
  li {
    display: grid;
    grid-template-columns: 22px minmax(0, 1fr);
    gap: 9px;
    align-items: start;
    padding: 8px;
    border-radius: 9px;
  }
  li.highlight {
    background: rgba(179, 155, 255, 0.12);
    border: 1px solid rgba(179, 155, 255, 0.4);
  }
  .num {
    font: 11px var(--mono);
    color: var(--faint);
  }
  a {
    display: block;
    text-decoration: none;
    color: var(--text);
  }
  @media (hover: hover) and (pointer: fine) {
    a:hover .title {
      color: var(--accent);
    }
  }
  .title {
    display: block;
    font-size: 13px;
    font-weight: 500;
  }
  .domain {
    display: block;
    font-size: 11px;
    color: var(--faint);
  }
  .unavailable {
    display: inline-flex;
    border: 1px solid rgba(246, 193, 119, 0.45);
    border-radius: 10px;
    padding: 7px 11px;
    color: var(--gold);
    font-size: 13px;
    margin-top: 12px;
  }
</style>
