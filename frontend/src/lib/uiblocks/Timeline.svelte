<script lang="ts">
  import Icon from '../Icon.svelte';
  import { displayValue, rowLabel } from '../uiblocks';

  interface Props {
    label?: string;
    steps?: Record<string, unknown>[];
    selectable?: boolean;
    selectedKey?: string | null;
    onSelectStep?: (stepKey: string) => void;
  }
  let {
    label = '',
    steps = [],
    selectable = false,
    selectedKey = null,
    onSelectStep,
  }: Props = $props();

  function stepStatus(step: Record<string, unknown>): 'done' | 'current' | 'pending' {
    if (step.status === 'done' || step.status === 'current') return step.status;
    return 'pending';
  }

  function stepKey(step: Record<string, unknown>, index: number): string {
    return typeof step.id === 'string' && step.id ? step.id : String(index);
  }
</script>

<div class="timeline" data-testid="ui-timeline">
  {#if label}<div class="caption">{label}</div>{/if}
  <ol class="steps">
    {#each steps as step, index (index)}
      {@const status = stepStatus(step)}
      {@const key = stepKey(step, index)}
      {@const selected = selectable && selectedKey === key}
      {@const heading = displayValue(step.label ?? step.title ?? '') || rowLabel(step)}
      {@const detail = displayValue(step.detail ?? step.summary ?? '')}
      {@const meta = displayValue(step.meta ?? step.time ?? '')}
      <li
        class="step"
        class:selected
        data-testid="ui-timeline-step"
        data-status={status}
        data-selected={selected ? 'true' : undefined}
        aria-current={status === 'current' ? 'step' : undefined}
      >
        <div class="rail" aria-hidden="true">
          <span class="dot">
            {#if status === 'done'}<Icon name="check" size={11} />{/if}
          </span>
          {#if index < steps.length - 1}<span class="connector"></span>{/if}
        </div>
        <div class="content">
          {#if selectable}
            <button
              type="button"
              class="step-btn"
              aria-pressed={selected}
              onclick={() => onSelectStep?.(key)}
            >
              <div class="row">
                <span class="title">{heading}</span>
                {#if meta}<span class="meta num">{meta}</span>{/if}
              </div>
              {#if detail}<p class="detail">{detail}</p>{/if}
            </button>
          {:else}
            <div class="row">
              <span class="title">{heading}</span>
              {#if meta}<span class="meta num">{meta}</span>{/if}
            </div>
            {#if detail}<p class="detail">{detail}</p>{/if}
          {/if}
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
    min-width: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 4px 12px;
  }
  .title {
    min-width: 0;
    flex: 1 1 auto;
    overflow-wrap: anywhere;
    color: var(--text);
    font-size: 13px;
    line-height: 1.45;
  }
  .step[data-status='pending'] .title {
    color: var(--mute);
  }
  .meta {
    flex: 0 1 auto;
    max-width: 100%;
    overflow-wrap: anywhere;
    color: var(--faint);
    font-family: var(--mono);
    font-size: 11px;
  }
  .detail {
    margin: 2px 0 0;
    overflow-wrap: anywhere;
    color: var(--mute);
    font-size: 12px;
    line-height: 1.45;
  }
  .step-btn {
    width: 100%;
    min-width: 0;
    padding: 4px 8px;
    border: 1px solid transparent;
    border-radius: 7px;
    text-align: left;
  }
  @media (hover: hover) and (pointer: fine) {
    .step-btn:hover {
      background: var(--raise);
    }
  }
  .step.selected .step-btn {
    border-color: var(--accent);
    background: var(--violet-wash);
  }
</style>
