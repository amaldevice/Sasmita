<script lang="ts">
  import Chart from '../../uiblocks/Chart.svelte';

  let {
    props,
  }: {
    props: {
      label: string;
      variant?: 'bar' | 'line';
      points?: { label: string; value: number }[];
    };
  } = $props();
</script>

<Chart label={props.label} variant={props.variant ?? 'bar'} points={props.points ?? []} />
