<script lang="ts">
  import Kpi from '../../uiblocks/Kpi.svelte';

  let { props }: { props: { label: string; value: string } } = $props();
</script>

<Kpi metrics={[{ label: props.label, value: props.value }]} />
