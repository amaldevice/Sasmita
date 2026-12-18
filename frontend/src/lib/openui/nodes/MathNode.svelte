<script lang="ts">
  import MathBlock from '../../uiblocks/Math.svelte';

  let { props }: { props: { source: string; label?: string } } = $props();
</script>

<MathBlock label={props.label} source={props.source} />
