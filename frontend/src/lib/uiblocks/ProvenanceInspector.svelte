<script lang="ts">
  import Icon from '../Icon.svelte';
  import { i18n } from '../i18n.svelte';
  import type { ProvenanceSelection, UIProvenance } from '../types';

  interface Props {
    provenance: UIProvenance;
    selected?: ProvenanceSelection | null;
    visibleRows?: number | null;
  }
  let { provenance, selected = null, visibleRows = null }: Props = $props();

  const isNumericSelection = $derived(
    Boolean(selected?.value && /^-?[\d\s.,]+%?$/.test(selected.value.trim())),
  );
</script>

<section class="provenance" data-testid="sql-provenance" aria-label={i18n.t('sqlProvenanceTitle')}>
  <div class="head">
    <span class="title" data-testid="sql-provenance-title">
      <Icon name="database" size={13} />
      <span>{i18n.t('sqlProvenanceTitle')}</span>
    </span>
    <div class="meta">
      {#if provenance.source}
        <span class="meta-item">
          <span>{i18n.t('sqlSourceLabel')}:</span>
          <span class="source-name">{provenance.source}</span>{#if provenance.sheet}
            <span class="sheet">({provenance.sheet})</span>{/if}
        </span>
      {/if}
      {#if typeof provenance.rowCount === 'number' && provenance.rowCount >= 0}
        <span class="meta-item">
          <span>{i18n.t('sqlRowsLabel')}:</span>
          <span class="mono num">
            {#if typeof visibleRows === 'number' && visibleRows !== provenance.rowCount}
              {visibleRows}/{provenance.rowCount}
            {:else}
              {provenance.rowCount}
            {/if}
          </span>
        </span>
      {/if}
    </div>
  </div>

  {#if selected}
    <div class="selection" data-testid="sql-provenance-selection">
      <span class="sel-prefix">{i18n.t('sqlSelectedItem')}:</span>
      <span class="sel-label">{selected.label}</span>
      {#if selected.value}
        <span class="sel-val" class:mono={isNumericSelection} class:num={isNumericSelection}
          >{selected.value}</span
        >
      {/if}
    </div>
  {/if}

  {#if provenance.sql}
    <pre class="sql" data-testid="sql-provenance-query"><code>{provenance.sql}</code></pre>
  {/if}
</section>

<style>
  .provenance {
    margin-top: 14px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--ground);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px 12px;
  }
  .title {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--mute);
    font-size: 12px;
    font-weight: 500;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    color: var(--faint);
    font-size: 11.5px;
  }
  .meta-item {
    display: inline-flex;
    align-items: baseline;
    gap: 4px;
  }
  .sheet {
    color: var(--mute);
  }
  .selection {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px;
    padding: 4px 8px;
    border-radius: 6px;
    background: var(--violet-wash);
    font-size: 12px;
  }
  .sel-prefix {
    color: var(--mute);
  }
  .sel-label {
    color: var(--text);
    font-weight: 500;
  }
  .sel-val {
    color: var(--accent);
  }
  .sql {
    margin: 0;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
    font-family: var(--mono);
    font-size: 11.5px;
    line-height: 1.45;
    font-variant-numeric: tabular-nums;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .sql code {
    font: inherit;
  }
  .mono {
    font-family: var(--mono);
  }
  .num {
    font-variant-numeric: tabular-nums;
  }
</style>
