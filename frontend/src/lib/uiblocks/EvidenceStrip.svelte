<script lang="ts">
  import Icon from '../Icon.svelte';
  import { displayValue } from '../uiblocks';

  interface Props {
    label?: string;
    items?: Record<string, unknown>[];
    selectedIndex?: number | null;
    onSelect?: (index: number | null) => void;
    onOpenArtifact?: (artifactId: string) => void;
  }
  let {
    label = '',
    items = [],
    selectedIndex: externalSelected = undefined,
    onSelect,
    onOpenArtifact,
  }: Props = $props();

  let internalSelected = $state<number | null>(null);
  const selectedIndex = $derived(
    externalSelected !== undefined ? externalSelected : internalSelected,
  );

  $effect(() => {
    void items;
    internalSelected = null;
  });

  function itemSource(item: Record<string, unknown>): string {
    return displayValue(item.source ?? item.title ?? item.label ?? '');
  }

  function itemLocation(item: Record<string, unknown>): string {
    return displayValue(item.location ?? item.page ?? item.sheet ?? '');
  }

  function itemExcerpt(item: Record<string, unknown>): string {
    return displayValue(item.excerpt ?? item.detail ?? item.quote ?? '');
  }

  function selectItem(index: number, item: Record<string, unknown>): void {
    const nextSelected = selectedIndex === index ? null : index;
    internalSelected = nextSelected;
    onSelect?.(nextSelected);
    const artifactId = item.artifactId;
    if (nextSelected !== null && typeof artifactId === 'string' && artifactId && onOpenArtifact) {
      onOpenArtifact(artifactId);
    }
  }
</script>

<div class="evidence" data-testid="ui-evidence-strip">
  {#if label}<div class="caption">{label}</div>{/if}
  <div class="items">
    {#each items as item, index (index)}
      {@const source = itemSource(item)}
      {@const location = itemLocation(item)}
      {@const excerpt = itemExcerpt(item)}
      <button
        type="button"
        class="item"
        class:selected={selectedIndex === index}
        data-testid="ui-evidence-item"
        aria-pressed={selectedIndex === index}
        onclick={() => selectItem(index, item)}
      >
        <div class="head">
          <span class="file">
            <Icon name="file" size={14} />
            <span class="source-name" title={source}>{source}</span>
          </span>
          {#if location}<span class="loc num">{location}</span>{/if}
        </div>
        {#if excerpt}<p class="excerpt">{excerpt}</p>{/if}
      </button>
    {/each}
  </div>
</div>

<style>
  .evidence {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
    font-weight: 500;
  }
  .items {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(220px, 100%), 1fr));
    gap: 10px;
  }
  .item {
    min-width: 0;
    max-width: 100%;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 6px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--ground);
    text-align: left;
    color: var(--text);
    transition:
      border-color 140ms var(--ease-out),
      background-color 140ms var(--ease-out);
  }
  .item:hover {
    border-color: var(--line-strong);
    background: var(--raise);
  }
  .item.selected {
    border-color: var(--accent);
    background: var(--violet-wash);
  }
  .head {
    width: 100%;
    min-width: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 4px 8px;
  }
  .file {
    flex: 1 1 auto;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--accent);
    font-family: var(--mono);
    font-size: 12px;
  }
  .file > :global(svg) {
    flex: none;
  }
  .source-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .loc {
    flex: 0 1 auto;
    max-width: 100%;
    overflow-wrap: anywhere;
    color: var(--mute);
    font-family: var(--mono);
    font-size: 11px;
  }
  .excerpt {
    margin: 0;
    max-width: 100%;
    overflow-wrap: anywhere;
    color: var(--mute);
    font-size: 12px;
    line-height: 1.45;
  }
  @media (prefers-reduced-motion: reduce) {
    .item {
      transition: none;
    }
  }
</style>
