<script lang="ts">
  import Markdown from './Markdown.svelte';
  import type { SearchSource } from './types';

  let {
    text,
    sources = [],
    onCite,
  }: { text: string; sources?: SearchSource[]; onCite?: (n: number) => void } = $props();
</script>

<div class="answer-body" data-testid="answer-text">
  <Markdown {text} {sources} {onCite} />
</div>


<style>
  .answer-body {
    font-size: 16px; max-width: 68ch;
    color: color-mix(in oklab, var(--text) 90%, var(--mute));
  }
</style>
