<script lang="ts">
  import Chart from '../../uiblocks/Chart.svelte';

  let {
    props,
  }: {
    props: {
      label: string;
      variant?: 'bar' | 'line';
      points?: { label: string; value: number; series?: string }[];
    };
  } = $props();
</script>

<Chart label={props.label} points={props.points ?? []} />
