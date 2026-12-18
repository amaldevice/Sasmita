<script lang="ts">
  import Timeline from '../../uiblocks/Timeline.svelte';

  let {
    props,
  }: {
    props: {
      label?: string;
      steps?: { label: string; detail?: string; status?: 'done' | 'current' | 'pending' }[];
    };
  } = $props();
</script>

<Timeline label={props.label} steps={props.steps ?? []} />
