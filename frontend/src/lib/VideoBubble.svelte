<script lang="ts">
  /**
   * A video message starts as a static poster. The app-owned media:// player
   * is created only when the user plays it: no frame is sampled on import and
   * no video bytes are held by the renderer (ticket #72).
   */
  import { i18n } from './i18n.svelte';
  import type { Attachment } from './types';
  import { formatDuration } from './videoFormat';

  let { attachment }: { attachment: Attachment } = $props();
  let playing = $state(false);
</script>

{#if playing}
  <video
    class="bubble-video"
    data-testid="bubble-video-player"
    src={attachment.previewUrl ?? ''}
    controls
    autoplay><track kind="captions" /></video
  >
{:else}
  <button
    type="button"
    class="video-poster"
    data-testid="bubble-video-poster"
    aria-label={`${i18n.t('playVideo')}: ${attachment.name}`}
    onclick={() => (playing = true)}
  >
    <span class="play-triangle" aria-hidden="true"></span>
    <span class="video-name">{attachment.name}</span>
    <span class="video-duration" data-testid="bubble-video-duration"
      >{formatDuration(attachment.durationSeconds)}</span
    >
  </button>
{/if}

<style>
  .video-poster {
    position: relative;
    width: 100%;
    aspect-ratio: 16 / 9;
    overflow: hidden;
    border: 1px solid var(--line-strong);
    border-radius: 12px;
    cursor: pointer;
    background: linear-gradient(135deg, var(--violet-wash), var(--raise));
  }
  @media (hover: hover) and (pointer: fine) {
    .video-poster:hover:not(:disabled) {
      border-color: var(--accent);
    }
  }
  .play-triangle {
    position: absolute;
    top: 50%;
    left: 50%;
    width: 0;
    height: 0;
    transform: translate(-40%, -50%);
    border-top: 13px solid transparent;
    border-bottom: 13px solid transparent;
    border-left: 20px solid var(--accent);
  }
  .video-name {
    position: absolute;
    left: 10px;
    bottom: 8px;
    max-width: calc(100% - 68px);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text);
  }
  .video-duration {
    position: absolute;
    right: 8px;
    bottom: 8px;
    padding: 1px 5px;
    border-radius: 5px;
    background: rgb(0 0 0 / 55%);
    color: #fff;
    font-size: 11px;
  }
  .bubble-video {
    display: block;
    width: 100%;
    max-width: 420px;
    border-radius: 12px;
  }
</style>
