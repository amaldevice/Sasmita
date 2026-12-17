<script lang="ts">
  // Renders the token tree from markdown.ts. Every node becomes a text node or
  // a real element, so model output cannot inject HTML. Source chips stay
  // buttons when the run has a matching search source (ticket #136).
  import type { Component } from 'svelte';
  import { parseMarkdownWithConcepts, type Block, type Inline } from './markdown';
  import type { ReadingConcept } from './concepts';
  import { i18n } from './i18n.svelte';
  import type { SearchSource } from './types';

  type PopoverComponentType = Component<{
    concept: ReadingConcept;
    anchorEl: HTMLElement;
    onClose: () => void;
  }>;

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

  const parsed = $derived(parseMarkdownWithConcepts(text));
  const doc = $derived(parsed.blocks);
  const conceptMap = $derived(parsed.concepts);

  let PopoverComponent = $state<PopoverComponentType | null>(null);
  let activeConceptId = $state<string | null>(null);
  let activeTrigger = $state<HTMLButtonElement | null>(null);

  const activeConcept = $derived(
    enableConcepts && activeConceptId ? (conceptMap.get(activeConceptId) ?? null) : null,
  );

  $effect(() => {
    if (!enableConcepts || (activeConceptId && !conceptMap.has(activeConceptId))) {
      activeConceptId = null;
      activeTrigger = null;
    }
  });

  $effect(() => {
    if (!enableConcepts || conceptMap.size === 0 || PopoverComponent) return;
    let cancelled = false;
    void import('./ReadingPopover.svelte').then((mod) => {
      if (!cancelled) PopoverComponent = mod.default;
    });
    return () => {
      cancelled = true;
    };
  });

  function openConcept(id: string, target: HTMLButtonElement): void {
    if (!enableConcepts || !conceptMap.has(id)) return;
    if (activeConceptId === id) {
      closeConcept();
      return;
    }
    if (!PopoverComponent) {
      void import('./ReadingPopover.svelte').then((mod) => {
        PopoverComponent = mod.default;
      });
    }
    activeTrigger = target;
    activeConceptId = id;
  }

  function closeConcept(): void {
    const trigger = activeTrigger;
    activeConceptId = null;
    activeTrigger = null;
    trigger?.focus();
  }

  function hasSource(n: number): boolean {
    return sources.some((source) => source.n === n);
  }
</script>

<div class="markdown" data-testid="markdown">
  {#snippet inline(nodes: Inline[])}
    {#each nodes as node}
      {#if node.type === 'text'}{node.value}
      {:else if node.type === 'strong'}<strong>{@render inline(node.children)}</strong>
      {:else if node.type === 'em'}<em>{@render inline(node.children)}</em>
      {:else if node.type === 'code'}<code>{node.value}</code>
      {:else if node.type === 'link'}<a href={node.href} target="_blank" rel="noopener noreferrer"
          >{@render inline(node.children)}</a
        >
      {:else if node.type === 'cite' && hasSource(node.n)}
        <button
          type="button"
          class="cite"
          data-testid={`cite-${node.n}`}
          aria-label={`${i18n.t('sourceLabel')} ${node.n}`}
          onclick={() => onCite?.(node.n)}>{node.n}</button
        >
      {:else if node.type === 'cite'}[{node.n}]
      {:else if node.type === 'artifact'}
        <button
          type="button"
          class="art-chip"
          data-testid={`artifact-chip-${node.id}`}
          onclick={() => onArtifact?.(node.id)}
          ><span class="chip-dot" aria-hidden="true"></span>{node.label}</button
        >
      {:else if node.type === 'concept' && enableConcepts && conceptMap.has(node.id)}
        <button
          type="button"
          class="concept-term"
          data-testid={`concept-term-${node.id}`}
          aria-expanded={activeConceptId === node.id}
          onclick={(event) => openConcept(node.id, event.currentTarget)}>{node.label}</button
        >
      {:else if node.type === 'concept'}
        {node.label}{/if}
    {/each}
  {/snippet}

  {#snippet blocks(list: Block[])}
    {#each list as block}
      {#if block.type === 'heading'}
        <svelte:element this={`h${block.level}`} class="md-heading" data-level={block.level}
          >{@render inline(block.inline)}</svelte:element
        >
      {:else if block.type === 'paragraph'}
        <p>{@render inline(block.inline)}</p>
      {:else if block.type === 'list'}
        {#if block.ordered}
          <ol start={block.start}>
            {#each block.items as item}<li>{@render inline(item)}</li>{/each}
          </ol>
        {:else}
          <ul>
            {#each block.items as item}<li>{@render inline(item)}</li>{/each}
          </ul>
        {/if}
      {:else if block.type === 'code'}
        <pre><code data-lang={block.lang}>{block.code}</code></pre>
      {:else if block.type === 'table'}
        <div class="table-wrap">
          <table>
            <thead>
              <tr
                >{#each block.header as cell}<th>{@render inline(cell)}</th>{/each}</tr
              >
            </thead>
            <tbody>
              {#each block.rows as row}
                <tr
                  >{#each row as cell}<td>{@render inline(cell)}</td>{/each}</tr
                >
              {/each}
            </tbody>
          </table>
        </div>
      {:else if block.type === 'quote'}
        <blockquote>{@render blocks(block.blocks)}</blockquote>
      {:else if block.type === 'hr'}
        <hr />
      {/if}
    {/each}
  {/snippet}

  {@render blocks(doc)}

  {#if PopoverComponent && activeConcept && activeTrigger}
    <PopoverComponent concept={activeConcept} anchorEl={activeTrigger} onClose={closeConcept} />
  {/if}
</div>

<style>
  .markdown {
    line-height: 1.7;
    overflow-wrap: anywhere;
  }
  .markdown > :first-child {
    margin-top: 0;
  }
  .markdown > :last-child {
    margin-bottom: 0;
  }
  .markdown p {
    margin: 0 0 0.85em;
    white-space: pre-wrap;
  }
  .md-heading {
    margin: 1.3em 0 0.5em;
    font-family: var(--serif);
    font-weight: 400;
    line-height: 1.2;
  }
  .md-heading[data-level='1'] {
    font-size: 1.75em;
  }
  .md-heading[data-level='2'] {
    font-size: 1.45em;
  }
  .md-heading[data-level='3'] {
    font-size: 1.2em;
  }
  .md-heading[data-level='4'],
  .md-heading[data-level='5'],
  .md-heading[data-level='6'] {
    font-size: 1.05em;
  }
  .markdown ul,
  .markdown ol {
    margin: 0 0 0.9em;
    padding-left: 1.5em;
  }
  .markdown li {
    margin: 0.2em 0;
    white-space: pre-wrap;
  }
  .markdown pre {
    margin: 0 0 1em;
    padding: 12px 14px;
    overflow-x: auto;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .markdown code {
    font: 0.88em var(--mono);
  }
  .markdown p code,
  .markdown li code {
    padding: 1px 5px;
    border-radius: 5px;
    background: var(--raise);
  }
  .markdown pre code {
    padding: 0;
    background: none;
  }
  .markdown a {
    color: var(--accent);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .concept-term {
    display: inline;
    padding: 0;
    margin: 0;
    border: 0;
    border-bottom: 1px dashed var(--accent);
    border-radius: 0;
    background: transparent;
    color: inherit;
    font: inherit;
    line-height: inherit;
    vertical-align: baseline;
    text-align: inherit;
    cursor: pointer;
  }
  @media (hover: hover) and (pointer: fine) {
    .concept-term:hover {
      color: var(--accent);
    }
  }
  .table-wrap {
    margin: 0 0 1em;
    overflow-x: auto;
  }
  .markdown table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.94em;
  }
  .markdown th,
  .markdown td {
    padding: 6px 10px;
    border: 1px solid var(--line);
    text-align: left;
    vertical-align: top;
  }
  .markdown th {
    background: var(--surface);
    font-weight: 600;
  }
  .markdown blockquote {
    margin: 0 0 1em;
    padding-left: 14px;
    border-left: 3px solid var(--line-strong);
    color: var(--mute);
  }
  .markdown hr {
    margin: 1.4em 0;
    border: 0;
    border-top: 1px solid var(--line);
  }
  .cite {
    display: inline-grid;
    place-items: center;
    min-width: 19px;
    height: 19px;
    padding: 0 5px;
    margin: 0 1px;
    border-radius: 6px;
    border: 1px solid rgba(179, 155, 255, 0.5);
    background: rgba(179, 155, 255, 0.1);
    color: var(--accent);
    font: 11px var(--mono);
    vertical-align: super;
    line-height: 1;
  }
  @media (hover: hover) and (pointer: fine) {
    .cite:hover {
      background: var(--accent);
      color: var(--ground);
    }
  }
  .art-chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 1px 8px 1px 6px;
    border-radius: 7px;
    border: 1px solid rgba(179, 155, 255, 0.45);
    background: rgba(179, 155, 255, 0.1);
    color: var(--accent);
    font: 0.86em var(--mono);
    vertical-align: baseline;
    transition: background-color 120ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .art-chip:hover {
      background: rgba(179, 155, 255, 0.22);
    }
  }
  .chip-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ok);
  }
</style>
