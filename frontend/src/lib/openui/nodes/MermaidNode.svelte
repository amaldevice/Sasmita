<script lang="ts">
  import Mermaid from '../../uiblocks/Mermaid.svelte';

  let { props }: { props: { source: string; label?: string } } = $props();
</script>

<Mermaid label={props.label} source={props.source} />
