<script lang="ts">
  import { i18n } from './i18n.svelte';
  import type { SearchSource } from './types';

  let {
    text,
    sources = [],
    onCite,
  }: { text: string; sources?: SearchSource[]; onCite?: (n: number) => void } = $props();

  const parts = $derived(text.split(/(\[\d+\])/g));
  function numberIn(part: string) {
    const match = /^\[(\d+)\]$/.exec(part);
    return match ? Number(match[1]) : null;
  }
</script>

<p>
  {#each parts as part}
    {@const n = numberIn(part)}
    {#if n !== null && sources.some((source) => source.n === n)}
      <button
        type="button"
        class="cite"
        data-testid={`cite-${n}`}
        aria-label={`${i18n.t('sourceLabel')} ${n}`}
        onclick={() => onCite?.(n)}
      >{n}</button>
    {:else}{part}{/if}
  {/each}
</p>

<style>
  p { margin: 0; white-space: pre-wrap; line-height: 1.7; font-size: 16px; max-width: 68ch; color: color-mix(in oklab, var(--text) 90%, var(--mute)); }
  .cite {
    display: inline-grid; place-items: center; min-width: 19px; height: 19px;
    padding: 0 5px; margin: 0 1px; border-radius: 6px;
    border: 1px solid rgba(179, 155, 255, .5);
    background: rgba(179, 155, 255, .1); color: var(--accent);
    font: 11px var(--mono); vertical-align: super; line-height: 1;
  }
  .cite:hover { background: var(--accent); color: var(--ground); }
</style>
