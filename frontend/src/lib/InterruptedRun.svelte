<script lang="ts">
  import { canContinue, isUncontinuableACP } from './activity';
  import { i18n } from './i18n.svelte';
  import type { RunRecord } from './types';

  interface Props {
    run: RunRecord;
    onContinue: () => void;
  }

  let { run, onContinue }: Props = $props();
  // ACP without proven native continuation (#232/#233): never offer Continue,
  // because the external tool outcome is uncertain and replay could repeat a
  // side effect. Native interrupted runs keep the resumable banner.
  let uncontinuableACP = $derived(isUncontinuableACP(run));
</script>

<div class="interrupted" data-testid="interrupted-run" data-continuable={canContinue(run)}>
  <div>
    <strong
      >{uncontinuableACP ? i18n.t('interruptedACPTitle') : i18n.t('interruptedRunTitle')}</strong
    >
    <span>{uncontinuableACP ? i18n.t('interruptedACPBody') : i18n.t('interruptedRunBody')}</span>
  </div>
  {#if !uncontinuableACP}
    <button type="button" data-testid="continue-run" onclick={onContinue}
      >{i18n.t('continue')}</button
    >
  {/if}
</div>

<style>
  .interrupted {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    max-width: 720px;
    margin: 0 auto 22px;
    padding: 12px 16px;
    border: 1px solid color-mix(in oklab, var(--gold) 45%, var(--line));
    border-radius: var(--r-card);
    background: var(--surface);
    font-size: 14px;
  }
  span {
    display: block;
    margin-top: 2px;
    color: var(--mute);
  }
  button {
    height: 34px;
    padding: 0 14px;
    flex: none;
    border-radius: var(--r-control);
    background: var(--ink-btn);
    color: var(--ink-btn-text);
    font-weight: 500;
  }
  @media (hover: hover) and (pointer: fine) {
    button:hover:not(:disabled) {
      background: var(--ink-btn);
    }
  }
</style>
