<script lang="ts">
  import Icon from '../Icon.svelte';
  import { i18n } from '../i18n.svelte';
  import { displayValue } from '../uiblocks';

  interface Props {
    label?: string;
    items?: Record<string, unknown>[];
    disabled?: boolean;
    historical?: boolean;
    onTrigger?: (prompt: string) => Promise<void> | void;
  }
  let { label = '', items = [], disabled = false, historical = false, onTrigger }: Props = $props();

  let busy = $state(false);
  let locked = false;

  function chipLabel(item: Record<string, unknown>): string {
    return displayValue(item.label ?? item.title ?? '');
  }

  function chipPrompt(item: Record<string, unknown>): string {
    const raw = displayValue(item.prompt ?? '').trim();
    return raw || chipLabel(item);
  }

  async function activate(item: Record<string, unknown>): Promise<void> {
    if (disabled || historical || locked || busy || !onTrigger) return;
    const prompt = chipPrompt(item).trim();
    if (!prompt) return;
    locked = true;
    busy = true;
    try {
      await onTrigger(prompt);
    } finally {
      locked = false;
      busy = false;
    }
  }
</script>

<div
  class="follow-ups"
  data-testid="ui-follow-ups"
  data-historical={historical ? 'true' : undefined}
>
  <div class="head">
    {#if label}<div class="caption">{label}</div>{/if}
    {#if historical}<span class="hint">{i18n.t('previousTurnActions')}</span>{/if}
  </div>
  <div class="chips" role="group" aria-label={label || i18n.t('followUpActions')}>
    {#each items as item, index (index)}
      {@const text = chipLabel(item)}
      {@const detail = displayValue(item.detail ?? '')}
      <button
        type="button"
        class="chip"
        data-testid="ui-follow-up-chip"
        disabled={disabled || historical || busy || !onTrigger}
        title={detail || chipPrompt(item)}
        onclick={() => void activate(item)}
      >
        <span class="chip-label">{text}</span>
        <span class="chip-arrow"><Icon name="right" size={13} /></span>
      </button>
    {/each}
  </div>
</div>

<style>
  .follow-ups {
    display: flex;
    flex-direction: column;
    gap: 8px;
    border-top: 1px solid var(--line);
    padding-top: 10px;
    margin-top: 14px;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 4px 10px;
    min-width: 0;
  }
  .caption {
    min-width: 0;
    overflow-wrap: anywhere;
    color: var(--text);
    font-size: 13px;
    font-weight: 500;
  }
  .hint {
    color: var(--faint);
    font-size: 11px;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 16px;
  }
  .chip {
    max-width: 100%;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 3px 0;
    border: none;
    background: transparent;
    color: var(--accent);
    font-size: 13px;
    text-align: left;
    white-space: nowrap;
    transition: opacity 140ms var(--ease-out);
  }
  .chip-label {
    min-width: 0;
    overflow-wrap: anywhere;
    /* A worst-case unbreakable label (#260 break-ui) must wrap inside the
       quiet link instead of forcing horizontal overflow. */
    white-space: normal;
  }
  .chip-arrow {
    flex: none;
    display: inline-flex;
  }
  @media (hover: hover) and (pointer: fine) {
    .chip:hover:not(:disabled) {
      opacity: 0.8;
      background: transparent;
      text-decoration: underline;
      text-underline-offset: 4px;
    }
  }
  .chip:disabled {
    color: var(--faint);
    opacity: 1;
    text-decoration: none;
    cursor: default;
  }
  @media (prefers-reduced-motion: reduce) {
    .chip {
      transition: none;
    }
  }
</style>
