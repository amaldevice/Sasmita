<script lang="ts">
  import type { Component } from 'svelte';
  import Markdown from './Markdown.svelte';
  import { hasOpenUISegments, splitOpenUISegments } from './openui/detect';
  import type { SearchSource } from './types';

  let {
    text,
    sources = [],
    enableConcepts = false,
    streaming = false,
    onCite,
    onArtifact,
  }: {
    text: string;
    sources?: SearchSource[];
    enableConcepts?: boolean;
    streaming?: boolean;
    onCite?: (n: number) => void;
    onArtifact?: (id: string) => void;
  } = $props();

  const segments = $derived(splitOpenUISegments(text, streaming));
  const needsOpenUI = $derived(hasOpenUISegments(segments));
  let LazyOpenUIBlock = $state<Component<any> | null>(null);

  $effect(() => {
    if (!needsOpenUI || LazyOpenUIBlock) return;
    let cancelled = false;
    void import('./openui/OpenUILazyBlock.svelte').then((mod) => {
      if (!cancelled) LazyOpenUIBlock = mod.default;
    });
    return () => {
      cancelled = true;
    };
  });
</script>

<div class="answer-body" data-testid="answer-text">
  {#if !needsOpenUI}
    <Markdown {text} {sources} {enableConcepts} {onCite} {onArtifact} />
  {:else}
    {#each segments as seg, idx (idx)}
      {#if seg.kind === 'openui' && LazyOpenUIBlock}
        <LazyOpenUIBlock
          code={seg.code}
          raw={seg.raw}
          {streaming}
          {sources}
          {enableConcepts}
          {onCite}
          {onArtifact}
        />
      {:else if seg.kind === 'openui'}
        <Markdown text={seg.raw} {sources} {enableConcepts} {onCite} {onArtifact} />
      {:else}
        <Markdown text={seg.text} {sources} {enableConcepts} {onCite} {onArtifact} />
      {/if}
    {/each}
  {/if}
</div>

<style>
  .answer-body {
    font-size: 16px;
    max-width: 68ch;
    color: color-mix(in oklab, var(--text) 90%, var(--mute));
  }
</style>
