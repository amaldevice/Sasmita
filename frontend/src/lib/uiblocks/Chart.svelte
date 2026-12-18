<script lang="ts">
  import type { ProvenanceSelection } from '../types';
  import { displayValue, rowLabel, rowValue } from '../uiblocks';
  import { i18n } from '../i18n.svelte';

  interface Props {
    label?: string;
    points?: Record<string, unknown>[];
    selectable?: boolean;
    selectedKey?: string | null;
    onSelect?: (selection: ProvenanceSelection) => void;
  }
  let {
    label = '',
    points = [],
    selectable = false,
    selectedKey = null,
    onSelect,
  }: Props = $props();
  const top = $derived(Math.max(1, ...points.map(rowValue)));

  function itemKey(point: Record<string, unknown>): string {
    return `chart:${rowLabel(point)}:${rowValue(point)}`;
  }
</script>

<div class="chart" data-testid="ui-chart">
  {#if label}<div class="caption">{label}</div>{/if}
  {#each points as point, index (index)}
    {@const key = itemKey(point)}
    {@const name = rowLabel(point)}
    {@const val = displayValue(rowValue(point))}
    {#if selectable}
      <button
        type="button"
        class="row selectable"
        class:selected={selectedKey === key}
        data-testid="ui-chart-point"
        data-selected={selectedKey === key ? 'true' : undefined}
        aria-pressed={selectedKey === key}
        onclick={() => onSelect?.({ kind: 'chart', key, label: name, value: val })}
      >
        <span class="name">{name}</span>
        <span class="track"
          ><span class="bar" style:width={`${Math.max(2, (rowValue(point) / top) * 100)}%`}
          ></span></span
        >
        <span class="value num">{val}</span>
      </button>
    {:else}
      <div class="row" data-testid="ui-chart-point">
        <span class="name">{name}</span>
        <span class="track"
          ><span class="bar" style:width={`${Math.max(2, (rowValue(point) / top) * 100)}%`}
          ></span></span
        >
        <span class="value num">{val}</span>
      </div>
    {/if}
  {/each}
  {#if points.length === 0}<p class="empty">{i18n.t('noDataPoints')}</p>{/if}
</div>

<style>
  .chart {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
  }
  .row {
    width: 100%;
    display: grid;
    grid-template-columns: 76px 1fr auto;
    align-items: center;
    gap: 10px;
    font-size: 13px;
    text-align: left;
  }
  .row.selectable {
    padding: 3px 6px;
    border: 1px solid transparent;
    border-radius: 6px;
  }
  @media (hover: hover) and (pointer: fine) {
    .row.selectable:hover {
      background: var(--raise);
    }
  }
  .row.selectable.selected {
    border-color: var(--accent);
    background: var(--violet-wash);
  }
  .name {
    color: var(--mute);
    font-family: var(--mono);
    font-size: 11px;
  }
  .track {
    display: block;
    height: 8px;
    background: var(--raise);
    border-radius: 2px;
  }
  .bar {
    display: block;
    height: 100%;
    background: var(--flow);
    border-radius: 2px;
  }
  .value {
    color: var(--text);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }
  .empty {
    color: var(--mute);
    font-size: 13px;
  }
</style>
