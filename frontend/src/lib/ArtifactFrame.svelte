<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ArtifactBridge,
    bridgeLog,
    resetBridgeLog,
    type ArtifactBridgeOptions,
  } from './ArtifactBridge';
  import { clampInlineHeight } from './artifactSizing';
  import type { ArtifactRecord } from './artifacts';
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import { theme } from './theme.svelte';

  interface Props {
    artifact: ArtifactRecord;
    /** Model-written source shown while it streams, before it is stored. */
    source?: string;
    data?: Record<string, unknown>;
    /** Inline only: size the iframe from resize() reports, bounded (#211). */
    dynamicHeight?: boolean;
    onSuggestPrompt?: (prompt: string) => void;
    /** Explicit user Run for a frozen artifact; no other path clears froze_view. */
    onRecover?: (id: string) => void;
  }
  let {
    artifact,
    source = '',
    data = {},
    dynamicHeight = false,
    onSuggestPrompt,
    onRecover,
  }: Props = $props();

  let frameEl = $state<HTMLIFrameElement | null>(null);
  let width = $state(0);
  let height = $state(0);
  let error = $state('');
  let savedBytes = $state(0);
  // Reload/reset remounts the single iframe and drops its reported size.
  let reloadCount = $state(0);
  let displayHeight = $derived(
    dynamicHeight ? clampInlineHeight(height > 0 ? height : null) : null,
  );

  function reload() {
    // Clear the reported size and the persisted view state for this artifact
    // (#17), but keep storedOverride: a code-only (unstored) artifact the user
    // explicitly stored-and-ran must reload its stored doc, never fall back
    // to the pending-code view.
    try {
      localStorage.removeItem(`artifact.state.${artifact.id}`);
    } catch {
      // storage unavailable: size/bridge reset below still applies
    }
    width = 0;
    height = 0;
    error = '';
    savedBytes = 0;
    reloadCount += 1;
  }

  // A froze_view artifact is never auto-run; an unstored artifact has no src.
  let storedOverride = $state('');
  // Plain (non-reactive) binding bookkeeping: reading $state here would make
  // the bridge effect re-run on its own write.
  let boundId = '';
  let storedRef = $derived(storedOverride || (artifact.status === 'ok' ? artifact.ref : ''));
  // The iframe src carries the host app theme so the Go handler injects the
  // matching palette (#16); toggling the app theme reloads the document.
  let frameSrc = $derived(
    storedRef ? `${storedRef.replace(/\/+$/, '')}/?theme=${theme.theme}` : undefined,
  );
  let versionCount = $derived(artifact.versions.length);

  // The bridge belongs to one artifact: rebind and drop the previous artifact's
  // view state whenever the frame is pointed at a different record. `data` and
  // the callbacks are read untracked so a new object identity from the parent
  // does not restart the bridge and wipe the user's store override.
  $effect(() => {
    const id = artifact.id;
    const frame = frameEl;
    if (!frame) return;

    const declared = untrack(() => data);
    const suggest = untrack(() => onSuggestPrompt);
    // Only a different artifact drops view state: this effect also re-runs
    // when the parent passes a fresh artifact object or reload() remounts
    // the iframe, and zeroing the reported size there silently reverted a
    // resize the frame had just reported (and, for storedOverride, un-ran
    // stored code-only artifacts, #17). reload() zeroes size itself.
    if (boundId !== id) {
      boundId = id;
      width = 0;
      height = 0;
      error = '';
      savedBytes = 0;
      storedOverride = '';
    }

    resetBridgeLog();
    const options: ArtifactBridgeOptions = {
      frame,
      data: declared,
      storage: localStorage,
      stateKey: `artifact.state.${id}`,
      onResize: (w, h) => {
        width = w;
        height = h;
      },
      onError: (message) => {
        error = message;
      },
      onSaveState: (bytes) => {
        savedBytes = bytes;
      },
      onSuggestPrompt: (prompt) => suggest?.(prompt),
    };
    const bridge = new ArtifactBridge(options);
    bridge.start();
    // Seam-2 replay only: the fake shell exposes the decisions for assertions.
    (window as unknown as { __artifactBridgeLog: typeof bridgeLog }).__artifactBridgeLog =
      bridgeLog;
    return () => bridge.stop();
  });
</script>

<section class="artifact" data-testid="artifact-frame" data-status={artifact.status}>
  <header class="artifact-bar">
    <span data-testid="artifact-status"
      >{artifact.status === 'ok' ? i18n.t('artifactRunning') : i18n.t('artifactFrozen')}</span
    >
    <span class="num" data-testid="artifact-version">v{versionCount}</span>
    {#if artifact.status === 'froze_view'}
      <button
        class="recover"
        data-testid="artifact-recover"
        onclick={() => onRecover?.(artifact.id)}
      >
        {i18n.t('runArtifact')}
      </button>
    {/if}
    {#if width > 0 && height > 0}
      <span class="num" data-testid="artifact-size">{width}×{height}</span>
    {/if}
    {#if savedBytes > 0}
      <span class="num" data-testid="artifact-saved">{savedBytes} B</span>
    {/if}
    {#if storedRef}
      <button
        type="button"
        class="reload"
        data-testid="artifact-reload"
        aria-label={i18n.t('artifactReload')}
        title={i18n.t('artifactReload')}
        onclick={reload}
      >
        <Icon name="reload" size={15} />
      </button>
    {/if}
  </header>

  {#if !storedRef}
    <pre class="code" data-testid="artifact-code">{source}</pre>
    <p class="note" data-testid="artifact-pending">{i18n.t('artifactPending')}</p>
    {#if artifact.status !== 'froze_view'}
      <button
        class="store"
        data-testid="artifact-store"
        onclick={() => (storedOverride = 'artifact://' + artifact.id)}
      >
        {i18n.t('storeAndRun')}
      </button>
    {/if}
  {/if}

  <!-- sandbox="allow-scripts" only: no allow-same-origin, never srcdoc. -->
  {#key reloadCount}
    <iframe
      bind:this={frameEl}
      class:dynamic={displayHeight !== null}
      style={displayHeight !== null ? `height:${displayHeight}px` : undefined}
      data-testid="artifact-iframe"
      title="Sandboxed artifact {artifact.id}"
      sandbox="allow-scripts"
      src={frameSrc}
    ></iframe>
  {/key}

  {#if error}
    <p class="error" data-testid="artifact-error">{error}</p>
  {/if}
</section>

<style>
  .artifact {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-height: 220px;
  }
  .artifact-bar {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--mute);
    font-size: 12px;
  }
  .artifact-bar span:first-child {
    color: var(--ok);
  }
  .num {
    font-family: var(--mono);
  }
  iframe {
    flex: 1;
    width: 100%;
    min-height: 180px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--surface);
  }
  /* Inline dynamic height: explicit bounded height wins over flex sizing;
     a short height transition keeps resize() reports from jumping. */
  iframe.dynamic {
    flex: none;
    transition: height 200ms var(--ease-out);
  }
  .reload {
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    margin-left: auto;
    border: 1px solid var(--line);
    border-radius: 6px;
    color: var(--mute);
  }
  .code {
    margin: 0;
    padding: 12px;
    max-height: 160px;
    overflow: auto;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--surface);
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
    white-space: pre-wrap;
  }
  .note {
    margin: 0;
    color: var(--mute);
    font-size: 12px;
  }
  .store {
    align-self: flex-start;
    padding: 6px 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    color: var(--text);
    font-size: 12px;
  }
  .recover {
    padding: 6px 10px;
    border: 1px solid var(--flow);
    border-radius: 6px;
    color: var(--text);
    font-size: 12px;
  }
  .error {
    margin: 0;
    color: var(--danger);
    font-size: 12px;
  }
</style>
