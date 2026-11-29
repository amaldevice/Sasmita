<script lang="ts">
  import type { ModelInfo } from './connections';
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import { modeLabel, type Mode, type SwitchEstimate } from './modes';

  type Choice = 'mode' | 'model';

  let {
    modes,
    models,
    modeId,
    modelId,
    estimate,
    onselect,
  }: {
    modes: Mode[];
    models: ModelInfo[];
    modeId: string;
    modelId: string;
    estimate: (kind: Choice, value: string) => Promise<SwitchEstimate>;
    onselect: (kind: Choice, value: string) => void;
  } = $props();

  let open = $state<Choice | null>(null);
  let pending = $state<{ kind: Choice; value: string; tokens: number } | null>(null);
  let busy = $state(false);

  const activeMode = $derived(modes.find((mode) => mode.id === modeId));

  function toggle(kind: Choice) {
    pending = null;
    open = open === kind ? null : kind;
  }

  async function choose(kind: Choice, value: string) {
    if (busy) return;
    const current = kind === 'mode' ? modeId : modelId;
    if (value === current) {
      open = null;
      return;
    }
    busy = true;
    try {
      const result = await estimate(kind, value);
      open = null;
      if (result.warn) {
        pending = { kind, value, tokens: result.estimatedTokens };
      } else {
        onselect(kind, value);
      }
    } finally {
      busy = false;
    }
  }

  function confirm() {
    if (!pending) return;
    onselect(pending.kind, pending.value);
    pending = null;
  }
</script>

<div class="chips">
  <div class="chip-wrap">
    <button
      type="button"
      class="chip"
      data-testid="mode-chip"
      aria-haspopup="listbox"
      aria-expanded={open === 'mode'}
      onclick={() => toggle('mode')}
    >
      <span class="key">{i18n.t('mode')}</span>{modeLabel(activeMode, i18n.locale)}
      <Icon name="down" size={14} />
    </button>
    {#if open === 'mode'}
      <div class="menu" role="listbox" aria-label={i18n.t('mode')} data-testid="mode-menu">
        {#each modes as mode (mode.id)}
          <div data-testid="mode-option">
            <button
              type="button"
              role="option"
              aria-selected={mode.id === modeId}
              class:active={mode.id === modeId}
              data-testid={`mode-option-${mode.id}`}
              disabled={!mode.available}
              onclick={() => void choose('mode', mode.id)}
            >
              <span>{modeLabel(mode, i18n.locale)}</span>
              {#if !mode.available}<small>{i18n.t('comingLater')}</small>{/if}
            </button>
          </div>
        {/each}
      </div>
    {/if}
  </div>

  <div class="chip-wrap">
    <button
      type="button"
      class="chip"
      data-testid="model-chip"
      aria-haspopup="listbox"
      aria-expanded={open === 'model'}
      onclick={() => toggle('model')}
    >
      <span class="key">{i18n.t('model')}</span>{modelId || '—'}
      {#if models.find((model) => model.id === modelId)?.limitedSupport}
        <small class="limited" data-testid="limited-support-chip">{i18n.t('limitedSupport')}</small>
      {/if}
      <Icon name="down" size={14} />
    </button>
    {#if open === 'model'}
      <div class="menu" role="listbox" aria-label={i18n.t('model')} data-testid="model-menu">
        {#each models as model (model.id)}
          <div data-testid="model-option">
            <button
              type="button"
              role="option"
              aria-selected={model.id === modelId}
              class:active={model.id === modelId}
              data-testid={`model-option-${model.id}`}
              onclick={() => void choose('model', model.id)}
            >
              <span>{model.id}</span>
              {#if model.limitedSupport}
                <small class="limited" data-testid="limited-support-option">{i18n.t('limitedSupport')}</small>
              {/if}
              {#if model.capabilities.contextWindow !== null}
                <small class="num">{i18n.formatNumber(model.capabilities.contextWindow)}</small>
              {/if}
            </button>
          </div>
        {/each}
      </div>
    {/if}
  </div>

  {#if pending}
    <div class="popover" role="dialog" aria-label={i18n.t('rereadWarning')} data-testid="reread-warning">
      <p>{i18n.t('rereadWarning')} ≈ {i18n.formatNumber(pending.tokens)} {i18n.t('tokens')}</p>
      <div class="popover-actions">
        <button type="button" data-testid="reread-cancel" onclick={() => (pending = null)}>{i18n.t('cancel')}</button>
        <button type="button" class="primary" data-testid="reread-confirm" onclick={confirm}>{i18n.t('continue')}</button>
      </div>
    </div>
  {/if}
</div>

<style>
  .chips { position: relative; display: flex; align-items: center; gap: 4px; min-width: 0; }
  .chip-wrap { position: relative; min-width: 0; }
  .chip {
    display: inline-flex; align-items: center; gap: 6px; height: 32px; max-width: 260px;
    padding: 0 12px; border-radius: 999px; color: var(--mute); font-size: 13.5px;
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    transition: background-color 120ms var(--ease-out), color 120ms var(--ease-out);
  }
  .chip:hover:not(:disabled), .chip[aria-expanded='true'] { background: var(--raise); color: var(--text); }
  .key { color: var(--faint); }
  .menu {
    position: absolute; bottom: calc(100% + 8px); left: 0; z-index: 20; min-width: 220px; max-height: 320px; overflow: auto;
    padding: 6px; border: 1px solid var(--line-strong); border-radius: var(--r-card); background: var(--surface);
    box-shadow: var(--shadow); transform-origin: bottom left; animation: pop 160ms var(--ease-out);
  }
  .menu button {
    display: flex; width: 100%; align-items: center; justify-content: space-between; gap: 12px;
    padding: 8px 10px; border-radius: 8px; color: var(--text); font-size: 14px; text-align: left;
  }
  .menu button:hover:not(:disabled) { background: var(--raise); }
  .menu button.active { color: var(--accent); }
  .menu button:disabled { color: var(--faint); cursor: not-allowed; }
  .menu small { color: var(--faint); font-size: 12px; }
  .chip .limited, .menu .limited { color: var(--gold); font-size: 11px; }
  .popover {
    position: absolute; bottom: calc(100% + 8px); left: 0; z-index: 21;
    width: max-content; max-width: 340px;
    padding: 12px 14px; border: 1px solid color-mix(in oklab, var(--gold) 55%, var(--line)); border-radius: var(--r-card);
    background: linear-gradient(var(--gold-wash), var(--gold-wash)), var(--surface); color: var(--text);
    box-shadow: var(--shadow); animation: pop 160ms var(--ease-out);
  }
  .popover p { margin: 0 0 10px; font-size: 13.5px; }
  .popover-actions { display: flex; justify-content: flex-end; gap: 8px; }
  .popover-actions button { height: 32px; padding: 0 12px; border-radius: var(--r-control); border-color: var(--line-strong); color: var(--text); font-size: 13.5px; }
  .popover-actions .primary { border-color: transparent; background: var(--ink-btn); color: var(--ink-btn-text); font-weight: 500; }
  .popover-actions .primary:hover:not(:disabled) { background: var(--ink-btn); }
</style>
