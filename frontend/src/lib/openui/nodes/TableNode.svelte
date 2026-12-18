<script lang="ts">
  import Table from '../../uiblocks/Table.svelte';

  let {
    props,
  }: {
    props: {
      label: string;
      columns?: string[];
      rows?: (string | number)[][];
    };
  } = $props();

  const rowObjects = $derived.by(() => {
    const cols = props.columns ?? [];
    return (props.rows ?? []).map((cells) => {
      const record: Record<string, unknown> = {};
      for (let i = 0; i < cols.length; i++) {
        record[cols[i]] = cells[i] ?? '';
      }
      return record;
    });
  });
</script>

<Table label={props.label} rows={rowObjects} />
