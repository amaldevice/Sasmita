<script lang="ts">
  import { activityLabel, isActiveStatus, querySQL } from './activity';
  import Icon from './Icon.svelte';
  import Spark from './Spark.svelte';
  import { i18n } from './i18n.svelte';
  import type { ToolStep } from './types';

  interface Props {
    status: string;
    cancelling?: boolean;
    onCancel: () => void;
    steps?: ToolStep[];
    elapsedSeconds?: number;
  }

  let { status, cancelling = false, onCancel, steps = [], elapsedSeconds = 0 }: Props = $props();
  let expanded = $state(false);
  const working = $derived(isActiveStatus(status));
  // Waiting states are active (the run is not settled) but show their own
  // label rather than a generic elapsed-time spinner.
  const showingProgress = $derived(['queued', 'preparing', 'running'].includes(status));

  function phaseLabel(phase: ToolStep['phase']): string {
    switch (phase) {
      case 'proposed':
        return i18n.t('phaseProposed');
      case 'executed':
        return i18n.t('phaseExecuted');
      case 'artifact':
        return i18n.t('phaseArtifact');
      case 'denied':
        return i18n.t('phaseDenied');
      default:
        return i18n.t('phaseFailed');
    }
  }
</script>

<div class="activity" data-testid="run-status">
  <div class="line" data-testid="activity-line">
    <span class="spark" data-testid={working ? 'activity-spinner' : undefined}
      ><Spark size={13} live={working} /></span
    >
    <span
      >{working && showingProgress
        ? `${i18n.t('working').replace('…', '')} ${elapsedSeconds} ${i18n.t('seconds')}`
        : activityLabel(status)}</span
    >
    {#if steps.length > 0}
      <button
        class={['disclose', { open: expanded }]}
        data-testid="timeline-toggle"
        aria-expanded={expanded}
        aria-label={expanded ? i18n.t('closeTimeline') : i18n.t('openTimeline')}
        onclick={() => (expanded = !expanded)}><Icon name="right" size={14} /></button
      >
    {/if}
  </div>
  {#if !cancelling}
    <button type="button" class="cancel" data-testid="cancel-run" onclick={onCancel}
      >{i18n.t('stopRun')}</button
    >
  {/if}
</div>

{#if expanded && steps.length > 0}
  <ol class="timeline" data-testid="tool-timeline">
    {#each steps as step, index (step.callId + '-' + step.phase + '-' + index)}
      <li class="step" data-testid="tool-step" data-phase={step.phase}>
        <span class={['marker', { proposed: step.phase === 'proposed' }]} aria-hidden="true"></span>
        <span class={['chip', { proposed: step.phase === 'proposed' }]}>{step.name}</span>
        <span class="phase">{phaseLabel(step.phase)}</span>
        {#if querySQL(step)}<code class="sql" data-testid="tool-sql">{querySQL(step)}</code>{/if}
        {#if step.provider}<span class="detail"
            >{step.provider} · {step.resultCount ?? 0} {i18n.t('sources')}</span
          >{/if}
        {#if step.output}<span class="detail">{step.output}</span>{/if}
        {#if step.summary}<span class="detail">{step.summary}</span>{/if}
        {#if step.artifactRef}
          <span class="ref" data-testid="tool-artifact-ref">{step.artifactRef}</span>
        {/if}
      </li>
    {/each}
  </ol>
{/if}

<style>
  .activity {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    color: var(--mute);
    font-size: 13.5px;
  }
  .line {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-height: 30px;
  }
  .line > span:not(.spark) {
    animation: soft 1.6s ease-in-out infinite;
  }
  .spark {
    display: grid;
  }
  .disclose {
    width: 26px;
    height: 26px;
    display: grid;
    place-items: center;
    border-radius: 50%;
    color: var(--mute);
    transition: transform 200ms var(--ease-out);
  }
  .disclose.open {
    transform: rotate(90deg);
  }
  .cancel {
    height: 30px;
    padding: 0 12px;
    border-color: var(--line-strong);
    border-radius: 999px;
    color: var(--text);
    font-size: 13px;
  }
  .timeline {
    margin: 6px 0 4px;
    padding: 0 0 0 4px;
    list-style: none;
    border-left: 1px solid var(--line);
  }
  .step {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 5px 0 5px 14px;
    font-size: 13px;
    color: var(--mute);
    animation: rise 240ms var(--ease-out) both;
  }
  .marker {
    width: 8px;
    height: 8px;
    margin-left: -18.5px;
    margin-right: 2px;
    border-radius: 50%;
    background: var(--ok);
    box-shadow: 0 0 0 3px var(--bg);
  }
  .marker.proposed {
    background: var(--bg);
    border: 1px dashed var(--mute);
  }
  .chip {
    padding: 2px 7px;
    border-radius: 6px;
    background: var(--raise);
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
  }
  .chip.proposed {
    background: transparent;
    border: 1px dashed var(--line-strong);
    color: var(--mute);
  }
  .phase {
    color: var(--faint);
    font-size: 12.5px;
  }
  .detail {
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
  }
  .sql {
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
    overflow-wrap: anywhere;
  }
  .ref {
    color: var(--ok);
    font-family: var(--mono);
    font-size: 12px;
  }
  @keyframes soft {
    50% {
      opacity: 0.6;
    }
  }
</style>
