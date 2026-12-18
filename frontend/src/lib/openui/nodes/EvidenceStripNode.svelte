<script lang="ts">
  import EvidenceStrip from '../../uiblocks/EvidenceStrip.svelte';

  let {
    props,
  }: {
    props: {
      label?: string;
      items?: { source: string; location?: string; excerpt?: string }[];
    };
  } = $props();
</script>

<EvidenceStrip label={props.label} items={props.items ?? []} />
