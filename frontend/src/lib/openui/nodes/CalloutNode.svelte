<script lang="ts">
  import Callout from '../../uiblocks/Callout.svelte';

  let {
    props,
  }: { props: { source: string; label?: string; tone?: 'info' | 'warning' | 'critical' } } =
    $props();
</script>

<Callout label={props.label} source={props.source} tone={props.tone} />
