<script lang="ts">
  import { createParser, Renderer, type OpenUIError } from '@openuidev/svelte-lang';
  import Markdown from '../Markdown.svelte';
  import type { SearchSource } from '../types';
  import { sasmitaOpenUILibrary } from './library';

  let {
    code,
    raw,
    streaming = false,
    sources = [],
    enableConcepts = false,
    onCite,
    onArtifact,
  }: {
    code: string;
    raw: string;
    streaming?: boolean;
    sources?: SearchSource[];
    enableConcepts?: boolean;
    onCite?: (n: number) => void;
    onArtifact?: (id: string) => void;
  } = $props();

  const parser = createParser(sasmitaOpenUILibrary.toJSONSchema());
  let erroredCode = $state<string | null>(null);

  const parseResult = $derived(parser.parse(code));
  const shouldRenderOpenUI = $derived(
    Boolean(parseResult.root) && parseResult.meta.errors.length === 0 && erroredCode !== code,
  );
</script>

{#if shouldRenderOpenUI}
  <div data-testid="openui-surface" data-openui-state="active">
    <Renderer
      response={code}
      library={sasmitaOpenUILibrary}
      isStreaming={streaming}
      onError={(errs: OpenUIError[]) => {
        erroredCode = errs.length > 0 ? code : null;
      }}
    />
  </div>
{:else}
  <div data-testid="openui-fallback-markdown" data-openui-state="fallback">
    <Markdown text={raw} {sources} {enableConcepts} {onCite} {onArtifact} />
  </div>
{/if}
