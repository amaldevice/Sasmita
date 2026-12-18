<script lang="ts">
  import type { Component } from 'svelte';

  let {
    props,
  }: {
    props: {
      label?: string;
      markers?: { label: string; lat: number; lng: number; detail?: string }[];
    };
  } = $props();

  let MapViewComp = $state<Component<any> | null>(null);

  $effect(() => {
    if (MapViewComp) return;
    let cancelled = false;
    void import('../../uiblocks/MapView.svelte').then((mod) => {
      if (!cancelled) MapViewComp = mod.default;
    });
    return () => {
      cancelled = true;
    };
  });
</script>

{#if MapViewComp}
  <MapViewComp label={props.label} markers={props.markers ?? []} />
{/if}
