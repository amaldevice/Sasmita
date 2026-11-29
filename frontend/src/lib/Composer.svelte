<script lang="ts">
  import type { ModelInfo } from './connections';
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import ModeSwitch from './ModeSwitch.svelte';
  import type { Mode, SwitchEstimate } from './modes';
  import type { Attachment } from './types';
  import { formatDuration, formatSize } from './videoFormat';

  type Choice = 'mode' | 'model';

  let {
    value = $bindable(''),
    onsubmit,
    modes = [],
    models = [],
    modeId = 'chat',
    modelId = '',
    estimate = async () => ({ estimatedTokens: 0, warn: false, estimated: true }),
    onselect = () => {},
    attachments = [],
    egressLabel = '',
    onattach = () => {},
    onremoveattachment = () => {},
    onpastefile = () => {},
    ondropfiles = () => {},
    working = false,
    oncancel = () => {},
  }: {
    value: string;
    onsubmit: (text: string) => void;
    modes?: Mode[];
    models?: ModelInfo[];
    modeId?: string;
    modelId?: string;
    estimate?: (kind: Choice, value: string) => Promise<SwitchEstimate>;
    onselect?: (kind: Choice, value: string) => void;
    attachments?: Attachment[];
    /** Named remote provider for attached media; empty for a local server. */
    egressLabel?: string;
    onattach?: () => void | Promise<void>;
    onremoveattachment?: (id: string) => void;
    onpastefile?: (file: File) => void | Promise<void>;
    ondropfiles?: (files: File[]) => void | Promise<void>;
    /** A run is streaming: the rim light travels and Send becomes Stop. */
    working?: boolean;
    oncancel?: () => void;
  } = $props();

  const ready = $derived(value.trim().length > 0);
  const hasMedia = $derived(attachments.some((item) => item.kind !== 'document'));

  // The chip shows what was picked: name, stored size and, for audio, the
  // duration recorded at import (ticket #71). No bytes are held in the DOM.
  function formatSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function formatDuration(seconds: number): string {
    const total = Math.round(seconds);
    return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, '0')}`;
  }

  function submit(event: SubmitEvent) {
    event.preventDefault();
    if (working) {
      oncancel();
      return;
    }
    const text = value.trim();
    if (!text) return;
    onsubmit(text);
    value = '';
  }

  // Enter sends, Shift+Enter adds a line; IME composition is left alone.
  function onkeydown(event: KeyboardEvent) {
    if (event.key !== 'Enter' || event.shiftKey || event.isComposing) return;
    event.preventDefault();
    if (working) return;
    (event.currentTarget as HTMLTextAreaElement).form?.requestSubmit();
  }

  function autosize(node: HTMLTextAreaElement) {
    const fit = () => {
      node.style.height = 'auto';
      node.style.height = `${Math.min(node.scrollHeight, 220)}px`;
    };
    fit();
    node.addEventListener('input', fit);
    return () => node.removeEventListener('input', fit);
  }

  let dragging = $state(false);

  // Paste and drop feed the same import command as the picker. The renderer
  // reads image bytes only for the duration of that bounded IPC call.
  function handlePaste(event: ClipboardEvent) {
    const image = Array.from(event.clipboardData?.items ?? []).find((item) => item.type.startsWith('image/'));
    const file = image?.getAsFile();
    if (!file) return;
    event.preventDefault();
    void onpastefile(file);
  }

  function hasFiles(event: DragEvent): boolean {
    return Array.from(event.dataTransfer?.types ?? []).includes('Files');
  }

  function handleDragEnter(event: DragEvent) {
    if (!hasFiles(event)) return;
    event.preventDefault();
    dragging = true;
  }

  function handleDragOver(event: DragEvent) {
    if (!dragging) return;
    event.preventDefault();
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy';
  }

  function handleDragLeave(event: DragEvent) {
    if (!dragging) return;
    const next = event.relatedTarget as Node | null;
    if (next && (event.currentTarget as HTMLElement).contains(next)) return;
    dragging = false;
  }

  function handleDrop(event: DragEvent) {
    event.preventDefault();
    dragging = false;
    const files = Array.from(event.dataTransfer?.files ?? []);
    if (files.length > 0) void ondropfiles(files);
  }
</script>

<form
  class={['composer', { working, dragging }]}
  data-testid="composer"
  onsubmit={submit}
  onpaste={handlePaste}
  ondragenter={handleDragEnter}
  ondragover={handleDragOver}
  ondragleave={handleDragLeave}
  ondrop={handleDrop}
>
  {#if attachments.length > 0}
    <div class="attachments" data-testid="attachment-list">
      {#each attachments as attachment (attachment.id)}
        <span class="file" data-testid="attachment-chip" title={attachment.name}>
          {#if attachment.kind === 'image' && attachment.previewUrl}
            <img
              class="thumb"
              data-testid="attachment-thumb"
              src={attachment.previewUrl}
              alt={i18n.t('imagePreview')}
              loading="lazy"
            />
          {:else}
            <span class="file-icon"><Icon name="file" size={15} /></span>
          {/if}
          <span class="file-name">{attachment.name}</span>
          <span class="file-meta" data-testid="attachment-meta">
            {formatSize(attachment.size)}{#if attachment.kind === 'audio' && attachment.durationSeconds != null && attachment.durationSeconds > 0} · {i18n.t('duration')} {formatDuration(attachment.durationSeconds)}{/if}{#if attachment.kind === 'video'} · {formatDuration(attachment.durationSeconds)}{/if}
          </span>
          <button
            type="button"
            class="file-remove"
            aria-label={`${i18n.t('remove')} ${attachment.name}`}
            onclick={() => onremoveattachment(attachment.id)}
          ><Icon name="close" size={13} /></button>
        </span>
      {/each}
      {#if hasMedia && egressLabel}
        <span class="egress" data-testid="egress-notice">{i18n.t('sentTo')} {egressLabel}</span>
      {/if}
    </div>
  {/if}
  <textarea
    data-testid="composer-input"
    bind:value
    rows="1"
    placeholder={i18n.t('askAnything')}
    aria-label={i18n.t('message')}
    {onkeydown}
    {@attach autosize}
  ></textarea>
  <div class="bar">
    <button
      data-testid="attach-button"
      type="button"
      class="attach"
      aria-label={i18n.t('attach')}
      title={i18n.t('attach')}
      onclick={() => void onattach()}
    ><Icon name="clip" size={17} /></button>
    <ModeSwitch {modes} {models} {modeId} {modelId} {estimate} {onselect} />
    <span class="grow"></span>
    <button
      data-testid="send-button"
      type="submit"
      class={['send', { ready: ready || working }]}
      aria-label={working ? i18n.t('stopRun') : i18n.t('send')}
      title={working ? i18n.t('stopRun') : `${i18n.t('send')} (Enter)`}
    ><Icon name={working ? 'stop' : 'up'} size={18} /></button>
  </div>
  {#if dragging}
    <div class="drop-target" data-testid="composer-drop-target">
      <Icon name="clip" size={22} />
      <span>{i18n.t('dropImages')}</span>
    </div>
  {/if}
</form>

<style>
  .composer {
    position: relative;
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: var(--r-composer);
    box-shadow: var(--shadow);
    transition: border-color 200ms var(--ease-out);
  }
  .composer:focus-within { border-color: var(--line-strong); }

  /* Signature: while Sasmita works, a violet-to-gold edge of light travels the rim. */
  .composer::before {
    content: '';
    position: absolute;
    inset: -1px;
    border-radius: inherit;
    padding: 1px;
    background: conic-gradient(from var(--arc), transparent 0 62%, var(--violet) 80%, var(--gold) 92%, transparent 100%);
    -webkit-mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
    mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
    -webkit-mask-composite: xor;
    mask-composite: exclude;
    opacity: 0;
    transition: opacity 300ms var(--ease-out);
    pointer-events: none;
  }
  .composer.working::before { opacity: 1; animation: sweep 2.4s linear infinite; }

  textarea {
    display: block;
    width: 100%;
    resize: none;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--text);
    font: inherit;
    font-size: 15.5px;
    line-height: 1.5;
    padding: 16px 20px 6px;
  }
  textarea::placeholder { color: var(--faint); }

  .bar { display: flex; align-items: center; gap: 6px; padding: 6px 10px 10px; }
  .grow { flex: 1; }

  .attach {
    width: 34px; height: 34px; flex: none; display: grid; place-items: center;
    border: 1px solid var(--line-strong); border-radius: 50%; color: var(--mute);
    transition: background-color 140ms var(--ease-out), color 140ms var(--ease-out), transform 120ms var(--ease-out);
  }
  .attach :global(svg) { transition: transform 220ms var(--ease-out); }
  .attach:hover:not(:disabled) { background: var(--raise); color: var(--text); }
  .attach:hover :global(svg) { transform: rotate(-12deg); }
  .attach:active { transform: scale(0.94); }

  .send {
    width: 36px; height: 36px; flex: none; display: grid; place-items: center;
    border-radius: 50%; background: var(--raise); color: var(--faint);
    transition: background-color 160ms var(--ease-out), color 160ms var(--ease-out), transform 120ms var(--ease-out);
  }
  .send.ready { background: var(--ink-btn); color: var(--ink-btn-text); }
  .send.ready:hover:not(:disabled) { background: var(--ink-btn); }
  .send.ready:active { transform: scale(0.94); }

  .attachments { display: flex; flex-wrap: wrap; gap: 8px; padding: 12px 12px 0; }
  .file {
    display: inline-flex; align-items: center; gap: 8px; min-height: 40px; padding: 4px 6px;
    border-radius: 12px; background: var(--raise); border: 1px solid var(--line); font-size: 13.5px;
    animation: pop 180ms var(--ease-out);
  }
  .file-meta { font-size: 11.5px; color: var(--mute); white-space: nowrap; }
  .file-icon { width: 28px; height: 28px; border-radius: 8px; display: grid; place-items: center; background: var(--violet-wash); color: var(--accent); }
  .thumb { width: 28px; height: 28px; border-radius: 8px; object-fit: cover; background: var(--raise); }
  .file-name { max-width: 220px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file-meta { color: var(--faint); font-size: 11px; white-space: nowrap; }
  .file-remove { width: 24px; height: 24px; border-radius: 50%; display: grid; place-items: center; color: var(--faint); }
  .file-remove:hover:not(:disabled) { background: var(--line); color: var(--text); }
  .egress { display: inline-flex; align-items: center; font-size: 12.5px; color: var(--mute); }

  .composer.dragging { border-color: var(--accent); }
  .drop-target {
    position: absolute;
    inset: 0;
    z-index: 2;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    border-radius: inherit;
    background: var(--violet-wash);
    color: var(--accent);
    font-size: 14px;
    font-weight: 600;
    pointer-events: none;
  }
</style>
