<script lang="ts">
  import { untrack } from 'svelte';
  import ArtifactFrame from './ArtifactFrame.svelte';
  import type { ArtifactRecord } from './artifacts';
  import { i18n } from './i18n.svelte';
  import Icon from './Icon.svelte';

  interface Props {
    artifact: ArtifactRecord;
    /** Variant A: true while the single iframe instance lives in the side panel. */
    inPanel?: boolean;
    /** True when MAX_LIVE slots are occupied by other artifacts. */
    slotsFull?: boolean;
    onOpenPanel: (artifact: ArtifactRecord) => void;
    onClosePanel?: () => void;
    onActivate?: (id: string) => void;
    onRecover?: (id: string) => void;
    onOpenWindow?: (uri: string) => void;
    onSuggestPrompt?: (prompt: string) => void;
    onLiveChange?: (id: string, live: boolean) => void;
  }

  let {
    artifact,
    inPanel = false,
    slotsFull = false,
    onOpenPanel,
    onClosePanel,
    onActivate,
    onRecover,
    onOpenWindow,
    onSuggestPrompt,
    onLiveChange,
  }: Props = $props();

  let rootEl = $state<HTMLElement | null>(null);
  let offscreen = $state(false);
  let versionCount = $derived(Math.max(1, artifact.versions.length));
  let isFrozen = $derived(artifact.status === 'froze_view');
  let isLive = $derived(!inPanel && !isFrozen && !offscreen && !slotsFull);

  // Park the inline iframe when it scrolls completely out of the chat thread
  // so long conversations stay responsive without keeping unused WebKit frames.
  $effect(() => {
    const el = rootEl;
    if (!el || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      (entries) => {
        const entry = entries[0];
        if (!entry) return;
        offscreen = !entry.isIntersecting;
      },
      { threshold: 0 },
    );
    observer.observe(el);
    return () => observer.disconnect();
  });

  // Notify parent when this card mounts/unmounts its live iframe so the Go
  // watchdog's live-artifact list stays accurate in Chat view too.
  $effect(() => {
    const id = artifact.id;
    const live = isLive;
    const report = untrack(() => onLiveChange);
    report?.(id, live);
    return () => report?.(id, false);
  });

  function activate() {
    offscreen = false;
    onActivate?.(artifact.id);
  }
</script>

<section
  bind:this={rootEl}
  class="inline-spot"
  data-testid="artifact-inline-spot"
  data-artifact-id={artifact.id}
  data-state={inPanel ? 'in_panel' : isFrozen ? 'froze_view' : isLive ? 'live' : 'parked'}
>
  <header class="spot-bar">
    <span class="spot-icon"><Icon name="grid" size={16} /></span>
    <span class="spot-title">{artifact.title}</span>
    <span
      class="spot-tag"
      class:live={isLive || inPanel}
      class:frozen={isFrozen}
      class:parked={!isLive && !inPanel && !isFrozen}
    >
      {#if isFrozen}
        {i18n.t('artifactFrozen')}
      {:else if isLive || inPanel}
        {i18n.t('artifactRunning')}
      {:else}
        {i18n.t('artifactParked')}
      {/if}
    </span>
    <span class="spot-meta num">v{versionCount}</span>
    <span class="spot-meta num">{artifact.sourceKind}</span>
    {#if inPanel}
      <button
        type="button"
        class="spot-open"
        data-testid="show-artifact-inline"
        onclick={() => onClosePanel?.()}
      >
        {i18n.t('showInline')}
      </button>
    {:else}
      <button
        type="button"
        class="spot-open"
        data-testid="open-beside-chat"
        onclick={() => onOpenPanel(artifact)}
      >
        <Icon name="canvas" size={15} />
        {i18n.t('openInSidePanel')}
      </button>
    {/if}
  </header>

  {#if inPanel}
    <div class="spot-placeholder" data-testid="artifact-in-panel-placeholder">
      <span>{i18n.t('artifactShownInPanel')}</span>
      <button
        type="button"
        class="spot-action"
        data-testid="inline-restore-here"
        onclick={() => onClosePanel?.()}
      >
        {i18n.t('showInline')}
      </button>
    </div>
  {:else if isFrozen}
    <div class="spot-frozen" data-testid="inline-artifact-frozen">
      <p>{i18n.t('frozeView')}</p>
      <div class="spot-actions">
        <button
          type="button"
          class="spot-action primary"
          data-testid="inline-artifact-retry"
          onclick={() => onRecover?.(artifact.id)}
        >
          <Icon name="reload" size={15} />{i18n.t('retry')}
        </button>
        <button
          type="button"
          class="spot-action"
          data-testid="inline-artifact-window"
          onclick={() => onOpenWindow?.(artifact.uri)}
        >
          <Icon name="external" size={15} />{i18n.t('openWindow')}
        </button>
      </div>
    </div>
  {:else if isLive}
    <div class="spot-body" data-testid="inline-artifact-body">
      <ArtifactFrame {artifact} dynamicHeight {onRecover} {onSuggestPrompt} />
    </div>
  {:else}
    <div class="spot-placeholder" data-testid="inline-artifact-parked">
      <div class="spot-parked-meta">
        <span class="num">{artifact.ref}</span>
        {#if slotsFull}
          <span class="spot-warn">{i18n.t('slotsFull')}</span>
        {/if}
      </div>
      <div class="spot-actions">
        <button
          type="button"
          class="spot-action primary"
          data-testid="inline-artifact-run"
          onclick={activate}
        >
          {i18n.t('runArtifact')}
        </button>
        <button type="button" class="spot-action" onclick={() => onOpenPanel(artifact)}>
          {i18n.t('openInSidePanel')}
        </button>
      </div>
    </div>
  {/if}
</section>

<style>
  .inline-spot {
    display: flex;
    flex-direction: column;
    margin-bottom: 18px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface);
    overflow: hidden;
    animation: rise 280ms var(--ease-out) both;
  }
  .spot-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 10px 8px 12px;
    border-bottom: 1px solid var(--line);
  }
  .spot-icon {
    width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    flex: none;
    border-radius: 8px;
    background: var(--violet-wash);
    color: var(--accent);
  }
  .spot-title {
    flex: 1;
    min-width: 0;
    font-weight: 500;
    font-size: 14px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .spot-tag,
  .spot-meta {
    font-size: 11px;
    padding: 1px 7px;
    border-radius: 5px;
    border: 1px solid var(--line-strong);
    color: var(--mute);
    flex: none;
  }
  .spot-tag.live {
    color: var(--ok);
    border-color: color-mix(in oklab, var(--ok) 40%, transparent);
  }
  .spot-tag.frozen {
    color: var(--danger);
    border-color: color-mix(in oklab, var(--danger) 40%, transparent);
  }
  .spot-tag.parked {
    color: var(--attn);
    border-color: color-mix(in oklab, var(--attn) 40%, transparent);
  }
  .spot-open {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    height: 30px;
    padding: 0 11px;
    border: 1px solid var(--line-strong);
    border-radius: 999px;
    color: var(--text);
    font-size: 12.5px;
    white-space: nowrap;
  }
  @media (hover: hover) and (pointer: fine) {
    .spot-open:hover {
      border-color: var(--accent);
      background: var(--raise);
    }
  }
  .spot-body {
    padding: 10px 12px 12px;
  }
  /* Height comes from the frame's bounded resize() sizing (#211), not a
     fixed inline height; the frame keeps its own 240px readable minimum. */
  .spot-placeholder {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 14px;
    color: var(--mute);
    font-size: 13px;
  }
  .spot-parked-meta {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }
  .spot-warn {
    color: var(--attn);
    font-size: 12px;
  }
  .spot-frozen {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px;
    font-size: 13px;
    color: var(--mute);
  }
  .spot-frozen p {
    margin: 0;
    color: var(--danger);
  }
  .spot-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .spot-action {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    white-space: nowrap;
    height: 30px;
    padding: 0 11px;
    border: 1px solid var(--line-strong);
    border-radius: 8px;
    color: var(--text);
    font-size: 12.5px;
  }
  .spot-action.primary {
    border-color: var(--accent);
  }
  @media (hover: hover) and (pointer: fine) {
    .spot-action:hover {
      background: var(--raise);
    }
  }
</style>
