<script lang="ts">
  import type { ModelInfo } from './connections';
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import { rankModels } from './modelSearch';
  import { modeLabel, type Mode, type SwitchEstimate } from './modes';
  import {
    initialSwitchState,
    isSwitchBusy,
    reduceSwitch,
    type SwitchAction,
    type SwitchChoice,
    type SwitchState,
  } from './switchSelection';

  type Choice = SwitchChoice;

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

  let sw = $state<SwitchState>(initialSwitchState());

  function send(action: SwitchAction): SwitchState {
    sw = reduceSwitch(sw, action);
    return sw;
  }

  const activeMode = $derived(modes.find((mode) => mode.id === modeId));
  const open = $derived(sw.phase === 'menu' || sw.phase === 'estimating' ? sw.kind : null);
  const pending = $derived(sw.phase === 'awaiting-confirm' ? sw : null);
  const busy = $derived(isSwitchBusy(sw));

  // Client-side only: ranking the already-loaded list never refetches or
  // spends model usage.
  let modelQuery = $state('');
  const visibleModels = $derived(rankModels(models, modelQuery));

  function toggle(kind: Choice) {
    if (kind === 'model' && open !== 'model') modelQuery = '';
    send({ type: 'TOGGLE', kind });
  }

  function focusInput(node: HTMLInputElement) {
    node.focus();
  }

  function onSearchKeydown(event: KeyboardEvent) {
    if (event.key === 'Enter') {
      event.preventDefault();
      const first = visibleModels[0];
      if (first) void runEstimate('model', first.id);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      if (modelQuery) modelQuery = '';
      else toggle('model');
    }
  }

  async function runEstimate(kind: Choice, value: string) {
    const current = kind === 'mode' ? modeId : modelId;
    if (value === current) {
      send({ type: 'DISMISS' });
      return;
    }
    const next = send({ type: 'CHOOSE', kind, value });
    const requestId = next.requestId;
    try {
      const result = await estimate(kind, value);
      const after = send({
        type: 'ESTIMATED',
        requestId,
        warn: result.warn,
        tokens: result.estimatedTokens,
      });
      // Estimation without a warning applies immediately; the phase guard
      // makes a second click in the same frame a no-op.
      if (after.phase === 'applying') {
        onselect(kind, value);
        send({ type: 'APPLIED' });
      }
    } catch (cause) {
      send({
        type: 'ESTIMATE_FAILED',
        requestId,
        message: cause instanceof Error ? cause.message : String(cause),
      });
    }
  }

  function confirm() {
    const after = send({ type: 'CONFIRM' });
    if (after.phase === 'applying' && after.kind && after.value) {
      onselect(after.kind, after.value);
      send({ type: 'APPLIED' });
    }
  }
</script>

<div class="chips" aria-busy={busy}>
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
              onclick={() => void runEstimate('mode', mode.id)}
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
      <div class="menu model-menu" data-testid="model-menu">
        <div class="model-search">
          <input
            data-testid="model-search"
            type="search"
            bind:value={modelQuery}
            placeholder={i18n.t('searchModels')}
            aria-label={i18n.t('searchModels')}
            use:focusInput
            onkeydown={onSearchKeydown}
          />
        </div>
        <div class="model-options" role="listbox" aria-label={i18n.t('model')}>
          {#each visibleModels as model (model.id)}
            <div data-testid="model-option">
              <button
                type="button"
                role="option"
                aria-selected={model.id === modelId}
                class:active={model.id === modelId}
                data-testid={`model-option-${model.id}`}
                onclick={() => void runEstimate('model', model.id)}
              >
                <span>{model.id}</span>
                {#if model.limitedSupport}
                  <small class="limited" data-testid="limited-support-option"
                    >{i18n.t('limitedSupport')}</small
                  >
                {/if}
                {#if model.capabilities.contextWindow !== null}
                  <small class="num">{i18n.formatNumber(model.capabilities.contextWindow)}</small>
                {/if}
              </button>
            </div>
          {/each}
          {#if visibleModels.length === 0}
            <p class="model-empty" data-testid="model-search-empty">{i18n.t('noModelsMatch')}</p>
          {/if}
        </div>
      </div>
    {/if}
  </div>

  {#if pending}
    <div
      class="popover"
      role="dialog"
      aria-label={i18n.t('rereadWarning')}
      data-testid="reread-warning"
    >
      <p>{i18n.t('rereadWarning')} ≈ {i18n.formatNumber(pending.tokens)} {i18n.t('tokens')}</p>
      <div class="popover-actions">
        <button type="button" data-testid="reread-cancel" onclick={() => send({ type: 'CANCEL' })}
          >{i18n.t('cancel')}</button
        >
        <button type="button" class="primary" data-testid="reread-confirm" onclick={confirm}
          >{i18n.t('continue')}</button
        >
      </div>
    </div>
  {/if}

  {#if sw.phase === 'error'}
    <div class="popover" role="alert" data-testid="switch-estimate-error">
      <p>{i18n.t('switchEstimateFailed')}</p>
      <div class="popover-actions">
        <button
          type="button"
          data-testid="switch-estimate-dismiss"
          onclick={() => send({ type: 'DISMISS' })}>{i18n.t('cancel')}</button
        >
        <button
          type="button"
          class="primary"
          data-testid="switch-estimate-retry"
          onclick={() => void runEstimate(sw.kind ?? 'mode', sw.value)}>{i18n.t('retry')}</button
        >
      </div>
    </div>
  {/if}
</div>

<style>
  .chips {
    position: relative;
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }
  .chip-wrap {
    position: relative;
    min-width: 0;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 32px;
    max-width: 260px;
    padding: 0 12px;
    border-radius: 999px;
    color: var(--mute);
    font-size: 13.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    transition:
      background-color 120ms var(--ease-out),
      color 120ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  .chip[aria-expanded='true'] {
    background: var(--raise);
    color: var(--text);
  }
  @media (hover: hover) and (pointer: fine) {
    .chip:hover:not(:disabled) {
      background: var(--raise);
      color: var(--text);
    }
  }
  .key {
    color: var(--faint);
  }
  .menu {
    position: absolute;
    bottom: calc(100% + 8px);
    left: 0;
    z-index: 20;
    min-width: 220px;
    max-height: 320px;
    overflow: auto;
    padding: 6px;
    border: 1px solid var(--line-strong);
    border-radius: var(--r-card);
    background: var(--surface);
    box-shadow: var(--shadow);
    transform-origin: bottom left;
    transition:
      opacity 160ms var(--ease-out),
      transform 160ms var(--ease-out);
  }
  @starting-style {
    .menu {
      opacity: 0;
      transform: scale(0.96) translateY(4px);
    }
  }
  .menu button {
    display: flex;
    width: 100%;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 10px;
    border-radius: 8px;
    color: var(--text);
    font-size: 14px;
    text-align: left;
  }
  @media (hover: hover) and (pointer: fine) {
    .menu button:hover:not(:disabled) {
      background: var(--raise);
    }
  }
  .menu button.active {
    color: var(--accent);
  }
  .menu button:disabled {
    color: var(--faint);
    cursor: not-allowed;
  }
  .menu small {
    color: var(--faint);
    font-size: 12px;
  }
  .chip .limited,
  .menu .limited {
    color: var(--gold);
    font-size: 11px;
  }
  .menu.model-menu {
    display: flex;
    flex-direction: column;
    overflow: hidden;
    min-width: 280px;
  }
  .model-search {
    flex: none;
    padding-bottom: 4px;
  }
  .model-search input {
    width: 100%;
    height: 32px;
    padding: 0 10px;
    border-radius: 8px;
    border: 1px solid var(--line-strong);
    background: var(--raise);
    color: var(--text);
    font-size: 13.5px;
    outline: none;
  }
  .model-search input:focus {
    border-color: var(--accent);
  }
  .model-options {
    display: flex;
    flex-direction: column;
    overflow-y: auto;
    min-height: 0;
  }
  .model-empty {
    margin: 0;
    padding: 10px 8px;
    color: var(--faint);
    font-size: 13px;
  }
  .popover {
    position: absolute;
    bottom: calc(100% + 8px);
    left: 0;
    z-index: 21;
    width: max-content;
    max-width: 340px;
    padding: 12px 14px;
    border: 1px solid color-mix(in oklab, var(--gold) 55%, var(--line));
    border-radius: var(--r-card);
    background: linear-gradient(var(--gold-wash), var(--gold-wash)), var(--surface);
    color: var(--text);
    box-shadow: var(--shadow);
    transform-origin: bottom left;
    transition:
      opacity 160ms var(--ease-out),
      transform 160ms var(--ease-out);
  }
  @starting-style {
    .popover {
      opacity: 0;
      transform: scale(0.96) translateY(4px);
    }
  }
  .popover p {
    margin: 0 0 10px;
    font-size: 13.5px;
  }
  .popover-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  .popover-actions button {
    height: 32px;
    padding: 0 12px;
    border-radius: var(--r-control);
    border-color: var(--line-strong);
    color: var(--text);
    font-size: 13.5px;
  }
  .popover-actions .primary {
    border-color: transparent;
    background: var(--ink-btn);
    color: var(--ink-btn-text);
    font-weight: 500;
  }
  @media (hover: hover) and (pointer: fine) {
    .popover-actions .primary:hover:not(:disabled) {
      background: var(--ink-btn);
    }
  }
</style>
