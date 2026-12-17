<script lang="ts">
  import Markdown from './Markdown.svelte';
  import type { SearchSource } from './types';

  let {
    text,
    sources = [],
    enableConcepts = false,
    onCite,
    onArtifact,
  }: {
    text: string;
    sources?: SearchSource[];
    enableConcepts?: boolean;
    onCite?: (n: number) => void;
    onArtifact?: (id: string) => void;
  } = $props();
</script>

<div class="answer-body" data-testid="answer-text">
  <Markdown {text} {sources} {enableConcepts} {onCite} {onArtifact} />
</div>

<style>
  .answer-body {
    font-size: 16px;
    max-width: 68ch;
    color: color-mix(in oklab, var(--text) 90%, var(--mute));
  }
</style>
