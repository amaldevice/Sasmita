<script lang="ts">
  import type { ModelInfo } from './connections';
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import ModeSwitch from './ModeSwitch.svelte';
  import type { Mode, SwitchEstimate } from './modes';
  import type { Attachment } from './types';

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
    /** A run is streaming: the rim light travels and Send becomes Stop. */
    working?: boolean;
    oncancel?: () => void;
  } = $props();

  const ready = $derived(value.trim().length > 0);
  const hasMedia = $derived(attachments.some((item) => item.kind !== 'document'));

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
</script>

<form class={['composer', { working }]} onsubmit={submit}>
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
    display: inline-flex; align-items: center; gap: 8px; height: 40px; padding: 0 6px;
    border-radius: 12px; background: var(--raise); border: 1px solid var(--line); font-size: 13.5px;
    animation: pop 180ms var(--ease-out);
  }
  .file-icon { width: 28px; height: 28px; border-radius: 8px; display: grid; place-items: center; background: var(--violet-wash); color: var(--accent); }
  .thumb { width: 28px; height: 28px; border-radius: 8px; object-fit: cover; background: var(--raise); }
  .file-name { max-width: 220px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file-remove { width: 24px; height: 24px; border-radius: 50%; display: grid; place-items: center; color: var(--faint); }
  .file-remove:hover:not(:disabled) { background: var(--line); color: var(--text); }
  .egress { display: inline-flex; align-items: center; font-size: 12.5px; color: var(--mute); }
</style>
