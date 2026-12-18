<script lang="ts">
  import type { ProvenanceSelection } from '../types';
  import { displayValue } from '../uiblocks';
  import { i18n } from '../i18n.svelte';

  interface Props {
    label?: string;
    rows?: Record<string, unknown>[];
    selectable?: boolean;
    selectedKey?: string | null;
    onSelect?: (selection: ProvenanceSelection) => void;
  }
  let { label = '', rows = [], selectable = false, selectedKey = null, onSelect }: Props = $props();
  const columns = $derived(rows.length > 0 ? Object.keys(rows[0]) : []);

  function rowSelection(row: Record<string, unknown>, index: number): ProvenanceSelection {
    const firstCol = columns[0];
    const rowLabelText = firstCol ? displayValue(row[firstCol]) : `#${index + 1}`;
    const numCol = columns.find((col) => typeof row[col] === 'number');
    const summaryVal = numCol
      ? displayValue(row[numCol])
      : columns.map((col) => displayValue(row[col])).join(' · ');
    return {
      kind: 'table',
      key: `table:${rowLabelText}`,
      label: rowLabelText,
      value: summaryVal,
    };
  }

  function handleRowKey(event: KeyboardEvent, row: Record<string, unknown>, index: number): void {
    if (!selectable) return;
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      onSelect?.(rowSelection(row, index));
    }
  }
</script>

<div class="table-wrap" data-testid="ui-table">
  {#if label}<div class="caption">{label}</div>{/if}
  <table role={selectable ? 'grid' : undefined}>
    <thead>
      <tr>
        {#each columns as column (column)}<th scope="col">{column}</th>{/each}
      </tr>
    </thead>
    <tbody>
      {#each rows as row, index (index)}
        {@const sel = rowSelection(row, index)}
        <tr
          class:selectable
          class:selected={selectable && selectedKey === sel.key}
          data-testid="ui-table-row"
          data-selected={selectable && selectedKey === sel.key ? 'true' : undefined}
          tabindex={selectable ? 0 : undefined}
          aria-selected={selectable ? selectedKey === sel.key : undefined}
          onclick={() => selectable && onSelect?.(sel)}
          onkeydown={(event) => handleRowKey(event, row, index)}
        >
          {#each columns as column (column)}<td class:num={typeof row[column] === 'number'}
              >{displayValue(row[column])}</td
            >{/each}
        </tr>
      {/each}
    </tbody>
  </table>
  {#if rows.length === 0}<p class="empty">{i18n.t('noDataRows')}</p>{/if}
</div>

<style>
  .table-wrap {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
  }
  th {
    padding: 5px 8px;
    border-bottom: 1px solid var(--line);
    color: var(--mute);
    text-align: left;
    font-weight: 500;
  }
  td {
    padding: 5px 8px;
    border-bottom: 1px solid var(--line);
    color: var(--text);
  }
  tbody tr.selectable {
    cursor: pointer;
  }
  @media (hover: hover) and (pointer: fine) {
    tbody tr.selectable:hover td {
      background: var(--raise);
    }
  }
  tbody tr.selectable.selected td {
    background: var(--violet-wash);
    border-bottom-color: var(--accent);
  }
  .num {
    font-family: var(--mono);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }
  .empty {
    color: var(--mute);
    font-size: 13px;
  }
</style>
