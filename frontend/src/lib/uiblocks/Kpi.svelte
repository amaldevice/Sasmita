<script lang="ts">
  import type { ProvenanceSelection } from '../types';
  import { displayValue, rowLabel } from '../uiblocks';

  interface Props {
    label?: string;
    metrics?: Record<string, unknown>[];
    selectable?: boolean;
    selectedKey?: string | null;
    onSelect?: (selection: ProvenanceSelection) => void;
  }
  let {
    label = '',
    metrics = [],
    selectable = false,
    selectedKey = null,
    onSelect,
  }: Props = $props();

  function metricKey(metric: Record<string, unknown>): string {
    return `kpi:${rowLabel(metric)}`;
  }
</script>

<div class="kpi" data-testid="ui-kpi">
  {#if label}<div class="caption">{label}</div>{/if}
  {#if selectable}
    <div class="metric-list" role="group" aria-label={label || 'Metrics'}>
      {#each metrics as metric, index (index)}
        {@const key = metricKey(metric)}
        {@const name = rowLabel(metric)}
        {@const val = displayValue(metric.value)}
        <button
          type="button"
          class="metric selectable"
          class:selected={selectedKey === key}
          data-testid="ui-kpi-metric"
          data-selected={selectedKey === key ? 'true' : undefined}
          aria-pressed={selectedKey === key}
          onclick={() => onSelect?.({ kind: 'kpi', key, label: name, value: val })}
        >
          <span class="dt">{name}</span>
          <span class="num dd">{val}</span>
        </button>
      {/each}
    </div>
  {:else}
    <dl>
      {#each metrics as metric, index (index)}
        {@const name = rowLabel(metric)}
        {@const val = displayValue(metric.value)}
        <div class="metric" data-testid="ui-kpi-metric">
          <dt>{name}</dt>
          <dd class="num">{val}</dd>
        </div>
      {/each}
    </dl>
  {/if}
</div>

<style>
  .kpi {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
  }
  dl,
  .metric-list {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 18px;
    margin: 0;
  }
  .metric {
    display: inline-flex;
    align-items: baseline;
    gap: 8px;
    font-size: 13px;
  }
  .metric.selectable {
    padding: 3px 8px;
    border: 1px solid transparent;
    border-radius: 6px;
  }
  @media (hover: hover) and (pointer: fine) {
    .metric.selectable:hover {
      background: var(--raise);
    }
  }
  .metric.selectable.selected {
    border-color: var(--accent);
    background: var(--violet-wash);
  }
  dt,
  .dt {
    color: var(--mute);
  }
  dd,
  .dd {
    margin: 0;
    color: var(--text);
    font-variant-numeric: tabular-nums;
  }
</style>
