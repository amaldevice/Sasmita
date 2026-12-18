<script lang="ts">
  import type { ProvenanceSelection } from '../types';
  import { displayValue, rowLabel, rowValue } from '../uiblocks';
  import { i18n } from '../i18n.svelte';

  interface Props {
    label?: string;
    points?: Record<string, unknown>[];
    variant?: 'bar' | 'line';
    selectable?: boolean;
    selectedKey?: string | null;
    onSelect?: (selection: ProvenanceSelection) => void;
  }
  let {
    label = '',
    points = [],
    variant = 'bar',
    selectable = false,
    selectedKey = null,
    onSelect,
  }: Props = $props();
  // Domain always spans zero so negatives plot below the zero line (#261);
  // the bar variant scales to the same maxDomain.
  const values = $derived(points.map(rowValue));
  const minDomain = $derived(values.length > 0 ? Math.min(0, ...values) : 0);
  const maxDomain = $derived(Math.max(1, ...values));

  function xAt(index: number): number {
    return points.length <= 1 ? 50 : (index / (points.length - 1)) * 100;
  }
  // Plot inset inside the 100x40 viewBox so edge strokes are not clipped.
  const PLOT_TOP = 2;
  const PLOT_BOTTOM = 38;
  function yAt(value: number): number {
    const ratio = (value - minDomain) / (maxDomain - minDomain);
    return PLOT_BOTTOM - ratio * (PLOT_BOTTOM - PLOT_TOP);
  }
  const polylinePoints = $derived(
    values.map((value, index) => `${xAt(index)},${yAt(value)}`).join(' '),
  );
  const zeroY = $derived(yAt(0));

  function itemKey(point: Record<string, unknown>): string {
    return `chart:${rowLabel(point)}:${rowValue(point)}`;
  }
</script>

<div class="chart" data-testid="ui-chart" data-variant={variant}>
  {#if label}<div class="caption">{label}</div>{/if}
  {#if points.length === 0}
    <p class="empty">{i18n.t('noDataPoints')}</p>
  {:else if variant === 'line'}
    <svg
      class="line-chart"
      viewBox="0 0 100 40"
      preserveAspectRatio="none"
      role="img"
      aria-label={label || i18n.t('lineChart')}
    >
      <line class="zero-line" x1="0" x2="100" y1={zeroY} y2={zeroY} />
      {#if points.length > 1}
        <polyline class="trend" points={polylinePoints} vector-effect="non-scaling-stroke" />
      {/if}
      {#each points as point, index (index)}
        <path
          class="dot"
          d={`M ${xAt(index)} ${yAt(rowValue(point))} h 0`}
          vector-effect="non-scaling-stroke"
          ><title>{rowLabel(point)}: {displayValue(rowValue(point))}</title></path
        >
      {/each}
    </svg>
    <ul class="vh-list">
      {#each points as point, index (index)}
        <li>{rowLabel(point)}: {displayValue(rowValue(point))}</li>
      {/each}
    </ul>
    <div class="x-labels">
      <span>{rowLabel(points[0])}</span>
      <span class="x-last">
        {#if points.length > 1}<span>{rowLabel(points[points.length - 1])}</span>{/if}
        <span class="value num">{displayValue(rowValue(points[points.length - 1]))}</span>
      </span>
    </div>
  {:else}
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
            ><span class="bar" style:width={`${Math.max(2, (rowValue(point) / maxDomain) * 100)}%`}
            ></span></span
          >
          <span class="value num">{val}</span>
        </button>
      {:else}
        <div class="row" data-testid="ui-chart-point">
          <span class="name">{name}</span>
          <span class="track"
            ><span class="bar" style:width={`${Math.max(2, (rowValue(point) / maxDomain) * 100)}%`}
            ></span></span
          >
          <span class="value num">{val}</span>
        </div>
      {/if}
    {/each}
  {/if}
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
  .line-chart {
    /* Round-cap dots (3px radius) sit on x=0 and x=100; paint them past the
       SVG box and inset the box 4px so they stay inside the chart. */
    width: calc(100% - 8px);
    height: 120px;
    margin-inline: 4px;
    display: block;
    overflow: visible;
  }
  .trend {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }
  .zero-line {
    stroke: var(--line);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
  }
  .dot {
    fill: none;
    stroke: var(--accent);
    stroke-width: 6;
    stroke-linecap: round;
    vector-effect: non-scaling-stroke;
  }
  .x-labels {
    display: flex;
    justify-content: space-between;
    color: var(--mute);
    font-family: var(--mono);
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }
  .x-last {
    display: inline-flex;
    align-items: baseline;
    gap: 6px;
  }
  .vh-list {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
