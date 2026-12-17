<script lang="ts">
  import Icon from '../Icon.svelte';
  import { displayValue, rowLabel } from '../uiblocks';

  interface Props {
    label?: string;
    steps?: Record<string, unknown>[];
  }
  let { label = '', steps = [] }: Props = $props();

  function stepStatus(step: Record<string, unknown>): 'done' | 'current' | 'pending' {
    if (step.status === 'done' || step.status === 'current') return step.status;
    return 'pending';
  }
</script>

<div class="timeline" data-testid="ui-timeline">
  {#if label}<div class="caption">{label}</div>{/if}
  <ol class="steps">
    {#each steps as step, index (index)}
      {@const status = stepStatus(step)}
      {@const heading = displayValue(step.label ?? step.title ?? '') || rowLabel(step)}
      {@const detail = displayValue(step.detail ?? step.summary ?? '')}
      {@const meta = displayValue(step.meta ?? step.time ?? '')}
      <li
        class="step"
        data-testid="ui-timeline-step"
        data-status={status}
        aria-current={status === 'current' ? 'step' : undefined}
      >
        <div class="rail" aria-hidden="true">
          <span class="dot">
            {#if status === 'done'}<Icon name="check" size={11} />{/if}
          </span>
          {#if index < steps.length - 1}<span class="connector"></span>{/if}
        </div>
        <div class="content">
          <div class="row">
            <span class="title">{heading}</span>
            {#if meta}<span class="meta num">{meta}</span>{/if}
          </div>
          {#if detail}<p class="detail">{detail}</p>{/if}
        </div>
      </li>
    {/each}
  </ol>
</div>

<style>
  .timeline {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
    font-weight: 500;
  }
  .steps {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
  }
  .step {
    display: grid;
    grid-template-columns: 20px minmax(0, 1fr);
    gap: 10px;
  }
  .rail {
    display: flex;
    flex-direction: column;
    align-items: center;
  }
  .dot {
    width: 18px;
    height: 18px;
    flex: none;
    margin-top: 2px;
    border-radius: 999px;
    border: 1px solid var(--line-strong);
    background: var(--ground);
    display: grid;
    place-items: center;
    color: var(--ok);
  }
  .step[data-status='done'] .dot {
    border-color: color-mix(in srgb, var(--ok) 55%, var(--line));
    background: color-mix(in srgb, var(--ok) 12%, transparent);
  }
  .step[data-status='current'] .dot {
    border-color: var(--accent);
    background: var(--violet-wash);
  }
  .step[data-status='current'] .dot::after {
    content: '';
    width: 6px;
    height: 6px;
    border-radius: 999px;
    background: var(--accent);
  }
  .connector {
    flex: 1;
    width: 1px;
    min-height: 14px;
    margin: 3px 0;
    background: var(--line);
  }
  .content {
    padding-bottom: 12px;
    min-width: 0;
  }
  .step:last-child .content {
    padding-bottom: 0;
  }
  .row {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
  }
  .title {
    color: var(--text);
    font-size: 13px;
    line-height: 1.45;
  }
  .step[data-status='pending'] .title {
    color: var(--mute);
  }
  .meta {
    flex: none;
    color: var(--faint);
    font-family: var(--mono);
    font-size: 11px;
  }
  .detail {
    margin: 2px 0 0;
    color: var(--mute);
    font-size: 12px;
    line-height: 1.45;
  }
</style>
