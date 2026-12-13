<script lang="ts">
  // A collapsible Reasoning Trace for one assistant turn (ticket #146). The
  // trace is display-only, so it renders through the same safe Markdown tree
  // as answers and never contributes to the answer prose.
  import Markdown from './Markdown.svelte';
  import { i18n } from './i18n.svelte';

  let { text, live = false }: { text: string; live?: boolean } = $props();
</script>

<details class="reasoning" data-testid="reasoning-trace" data-live={live} open={live}>
  <summary class="reasoning-summary" data-testid="reasoning-summary">
    <span class="reasoning-label">{live ? i18n.t('reasoningLive') : i18n.t('reasoning')}</span>
  </summary>
  <div class="reasoning-body" data-testid="reasoning-body">
    <Markdown {text} />
  </div>
</details>

<style>
  .reasoning {
    margin: 0 0 14px;
    padding: 8px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: color-mix(in oklab, var(--surface) 60%, transparent);
    color: var(--mute);
  }
  .reasoning-summary {
    cursor: pointer;
    user-select: none;
    font-size: 12px;
    font-weight: 500;
  }
  @media (hover: hover) and (pointer: fine) {
    .reasoning-summary:hover {
      color: var(--text);
    }
  }
  .reasoning[data-live='true'] .reasoning-summary {
    color: var(--accent);
  }
  .reasoning-body {
    margin-top: 8px;
    max-width: 68ch;
    font-size: 14px;
    line-height: 1.6;
  }
  .reasoning-body :global(.markdown) {
    opacity: 0.9;
  }
</style>
