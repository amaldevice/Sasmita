<script lang="ts">
  import type { ModelInfo } from './connections';
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import ModeSwitch from './ModeSwitch.svelte';
  import type { Mode, SwitchEstimate } from './modes';
  import { filterSlashItems, slashQueryAtEnd, stripSlashToken, type SlashItem } from './skills';
  import type { Attachment } from './types';
  import type { SkillSummary } from './types';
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
    skills = [],
    selectedSkills = [],
    onskilltoggle = () => {},
    onbuiltin = () => {},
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
    /** Visible skill catalog for the "/" popover. */
    skills?: SkillSummary[];
    /** Active skill chips; owned by App, reset after the message is sent. */
    selectedSkills?: string[];
    onskilltoggle?: (name: string) => void;
    onbuiltin?: (id: 'compact' | 'export' | 'new') => void;
  } = $props();

  const ready = $derived(value.trim().length > 0);
  const hasMedia = $derived(attachments.some((item) => item.kind !== 'document'));
  let inputEl = $state<HTMLTextAreaElement | null>(null);

  function fitInput(): void {
    if (!inputEl) return;
    inputEl.style.height = 'auto';
    inputEl.style.height = `${Math.min(inputEl.scrollHeight, 220)}px`;
  }

  $effect(() => {
    void value;
    fitInput();
  });

  export function focusInput(): void {
    fitInput();
    inputEl?.focus();
  }

  // "/" popover state. The query is derived from the trailing slash token;
  // Esc dismisses it until the text changes again.
  let dismissed = $state('');
  let focus = $state(0);
  const query = $derived(slashQueryAtEnd(value));
  const items = $derived<SlashItem[]>(query === null ? [] : filterSlashItems(skills, query));
  const skillItems = $derived(items.filter((item) => item.kind === 'skill'));
  const builtinItems = $derived(items.filter((item) => item.kind === 'builtin'));
  const popoverOpen = $derived(query !== null && dismissed !== value && items.length > 0);
  const focused = $derived(items[Math.min(focus, Math.max(items.length - 1, 0))] ?? null);

  function resetSlashState() {
    dismissed = '';
    focus = 0;
  }

  function pick(item: SlashItem) {
    if (item.kind === 'skill') onskilltoggle(item.id);
    else onbuiltin(item.id);
    value = stripSlashToken(value);
    resetSlashState();
  }

  function builtinDesc(id: 'compact' | 'export' | 'new'): string {
    if (id === 'compact') return i18n.t('builtinDescCompact');
    if (id === 'export') return i18n.t('builtinDescExport');
    return i18n.t('builtinDescNew');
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
    resetSlashState();
  }

  // Enter sends, Shift+Enter adds a line; IME composition is left alone.
  // An open "/" popover captures navigation first, before requestSubmit().
  function onkeydown(event: KeyboardEvent) {
    if (event.key !== 'Enter' || event.shiftKey || event.isComposing) {
      if (popoverOpen && !event.isComposing) {
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
          event.preventDefault();
          const delta = event.key === 'ArrowDown' ? 1 : -1;
          focus = (focus + delta + items.length) % items.length;
        } else if (event.key === 'Tab' && focused) {
          event.preventDefault();
          if (!working) pick(focused);
        } else if (event.key === 'Escape') {
          event.preventDefault();
          dismissed = value;
        }
      }
      return;
    }
    if (popoverOpen && focused) {
      event.preventDefault();
      if (!working) pick(focused);
      return;
    }
    if (popoverOpen && event.key === 'Enter') {
      // No selectable item: fall through to send.
    }
    event.preventDefault();
    if (working) return;
    (event.currentTarget as HTMLTextAreaElement).form?.requestSubmit();
  }

  function autosize(node: HTMLTextAreaElement) {
    fitInput();
    node.addEventListener('input', fitInput);
    return () => node.removeEventListener('input', fitInput);
  }

  let dragging = $state(false);

  // Paste and drop feed the same import command as the picker. The renderer
  // reads image bytes only for the duration of that bounded IPC call.
  function handlePaste(event: ClipboardEvent) {
    const image = Array.from(event.clipboardData?.items ?? []).find((item) =>
      item.type.startsWith('image/'),
    );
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
  <span class="rim" aria-hidden="true"><span class="rim-beam"></span></span>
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
            {formatSize(
              attachment.size,
            )}{#if attachment.kind === 'audio' && attachment.durationSeconds != null && attachment.durationSeconds > 0}
              · {i18n.t('duration')}
              {formatDuration(attachment.durationSeconds)}{/if}{#if attachment.kind === 'video'}
              · {formatDuration(attachment.durationSeconds)}{/if}
          </span>
          <button
            type="button"
            class="file-remove"
            aria-label={`${i18n.t('remove')} ${attachment.name}`}
            onclick={() => onremoveattachment(attachment.id)}
            ><Icon name="close" size={13} /></button
          >
        </span>
      {/each}
      {#if hasMedia && egressLabel}
        <span class="egress" data-testid="egress-notice">{i18n.t('sentTo')} {egressLabel}</span>
      {/if}
    </div>
  {/if}
  {#if selectedSkills.length > 0}
    <div class="skills" data-testid="skill-chips">
      {#each selectedSkills as name (name)}
        <span class="skill-chip" data-testid="skill-chip" data-name={name} title={name}>
          <span class="skill-name">/{name}</span>
          <button
            type="button"
            class="skill-remove"
            data-testid="skill-chip-remove"
            data-name={name}
            aria-label={`${i18n.t('remove')} /${name}`}
            onclick={() => onskilltoggle(name)}><Icon name="close" size={12} /></button
          >
        </span>
      {/each}
    </div>
  {/if}
  {#if popoverOpen}
    <div
      class="slash-popover"
      data-testid="slash-popover"
      role="listbox"
      aria-label={i18n.t('slashMenu')}
    >
      {#if skillItems.length > 0}
        <div class="pop-group">{i18n.t('customSkills')}</div>
        {#each skillItems as item (item.kind + item.id)}
          {@const skill = item.kind === 'skill' ? item.skill : null}
          {@const active = selectedSkills.includes(item.id)}
          <button
            type="button"
            role="option"
            aria-selected={focused?.id === item.id}
            class={['pop-item', { focused: focused?.id === item.id, active }]}
            data-testid="slash-item"
            data-kind={item.kind}
            data-command={item.command}
            onmousedown={(e) => e.preventDefault()}
            onclick={() => pick(item)}
          >
            <span class="pop-cmd">{item.command}</span>
            <span class="pop-desc">{skill?.description}</span>
            <span class="pop-badges">
              {#if active}<span class="badge-active">{i18n.t('skillActive')}</span>{/if}
              {#if skill?.disableModelInvocation}<span class="badge-manual"
                  >{i18n.t('skillManualOnly')}</span
                >{/if}
              <span class="src-badge">{skill?.source}</span>
            </span>
          </button>
        {/each}
      {/if}
      {#if builtinItems.length > 0}
        <div class="pop-group">{i18n.t('builtinCommands')}</div>
        {#each builtinItems as item (item.kind + item.id)}
          <button
            type="button"
            role="option"
            aria-selected={focused?.id === item.id}
            class={['pop-item', { focused: focused?.id === item.id }]}
            data-testid="slash-item"
            data-kind={item.kind}
            data-command={item.command}
            onmousedown={(e) => e.preventDefault()}
            onclick={() => pick(item)}
          >
            <span class="pop-cmd builtin">{item.command}</span>
            <span class="pop-desc">{item.kind === 'builtin' ? builtinDesc(item.id) : ''}</span>
            <span class="pop-badges"><span class="src-badge">{i18n.t('builtinCommand')}</span></span
            >
          </button>
        {/each}
      {/if}
    </div>
  {/if}
  <textarea
    bind:this={inputEl}
    data-testid="composer-input"
    bind:value
    rows="1"
    placeholder={i18n.t('askAnything')}
    aria-label={i18n.t('message')}
    {onkeydown}
    oninput={resetSlashState}
    {@attach autosize}></textarea>
  <div class="bar">
    <button
      data-testid="attach-button"
      type="button"
      class="attach"
      aria-label={i18n.t('attach')}
      title={i18n.t('attach')}
      onclick={() => void onattach()}><Icon name="clip" size={17} /></button
    >
    <ModeSwitch {modes} {models} {modeId} {modelId} {estimate} {onselect} />
    <span class="grow"></span>
    <button
      data-testid="send-button"
      type="submit"
      class={['send', { ready: ready || working }]}
      aria-label={working ? i18n.t('stopRun') : i18n.t('send')}
      title={working ? i18n.t('stopRun') : `${i18n.t('send')} (Enter)`}
      ><Icon name={working ? 'stop' : 'up'} size={18} /></button
    >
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
  .composer:focus-within {
    border-color: var(--line-strong);
  }

  /* Signature: while Sasmita works, a violet-to-gold edge of light travels
     the rim. The gradient itself is static; a clipped layer rotates on the
     compositor instead of repainting a conic angle every frame. */
  .rim {
    position: absolute;
    inset: -1px;
    border-radius: inherit;
    padding: 1px;
    overflow: hidden;
    -webkit-mask:
      linear-gradient(#000 0 0) content-box,
      linear-gradient(#000 0 0);
    mask:
      linear-gradient(#000 0 0) content-box,
      linear-gradient(#000 0 0);
    -webkit-mask-composite: xor;
    mask-composite: exclude;
    opacity: 0;
    transition: opacity 240ms var(--ease-out);
    pointer-events: none;
  }
  .rim-beam {
    position: absolute;
    inset: -80%;
    background: conic-gradient(
      transparent 0 62%,
      var(--violet) 80%,
      var(--gold) 92%,
      transparent 100%
    );
  }
  .composer.working .rim {
    opacity: 1;
  }
  .composer.working .rim-beam {
    animation: rim-spin 2.4s linear infinite;
  }
  @keyframes rim-spin {
    to {
      transform: rotate(360deg);
    }
  }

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
  textarea::placeholder {
    color: var(--faint);
  }

  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px 10px;
  }
  .grow {
    flex: 1;
  }

  .attach {
    width: 34px;
    height: 34px;
    flex: none;
    display: grid;
    place-items: center;
    border: 1px solid var(--line-strong);
    border-radius: 50%;
    color: var(--mute);
    transition:
      background-color 140ms var(--ease-out),
      color 140ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  .attach :global(svg) {
    transition: transform 220ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .attach:hover:not(:disabled) {
      background: var(--raise);
      color: var(--text);
    }
  }
  @media (hover: hover) and (pointer: fine) {
    .attach:hover :global(svg) {
      transform: rotate(-12deg);
    }
  }

  .send {
    width: 36px;
    height: 36px;
    flex: none;
    display: grid;
    place-items: center;
    border-radius: 50%;
    background: var(--raise);
    color: var(--faint);
    transition:
      background-color 160ms var(--ease-out),
      color 160ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  .send.ready {
    background: var(--ink-btn);
    color: var(--ink-btn-text);
  }
  @media (hover: hover) and (pointer: fine) {
    .send.ready:hover:not(:disabled) {
      background: var(--ink-btn);
    }
  }

  .attachments {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    padding: 12px 12px 0;
  }
  .file {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-height: 40px;
    padding: 4px 6px;
    border-radius: 12px;
    background: var(--raise);
    border: 1px solid var(--line);
    font-size: 13.5px;
    transition:
      opacity 180ms var(--ease-out),
      transform 180ms var(--ease-out);
  }
  .file-meta {
    font-size: 11.5px;
    color: var(--mute);
    white-space: nowrap;
  }
  .file-icon {
    width: 28px;
    height: 28px;
    border-radius: 8px;
    display: grid;
    place-items: center;
    background: var(--violet-wash);
    color: var(--accent);
  }
  .thumb {
    width: 28px;
    height: 28px;
    border-radius: 8px;
    object-fit: cover;
    background: var(--raise);
  }
  .file-name {
    max-width: 220px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .file-meta {
    color: var(--faint);
    font-size: 11px;
    white-space: nowrap;
  }
  .file-remove {
    width: 24px;
    height: 24px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    color: var(--faint);
  }
  @media (hover: hover) and (pointer: fine) {
    .file-remove:hover:not(:disabled) {
      background: var(--line);
      color: var(--text);
    }
  }
  .egress {
    display: inline-flex;
    align-items: center;
    font-size: 12.5px;
    color: var(--mute);
  }

  .skills {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    padding: 12px 12px 0;
  }
  .skill-chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-height: 32px;
    padding: 4px 4px 4px 12px;
    border-radius: 999px;
    background: var(--violet-wash);
    border: 1px solid var(--line-strong);
    color: var(--accent);
    font-size: 13px;
    font-family: var(--mono);
    transition:
      opacity 180ms var(--ease-out),
      transform 180ms var(--ease-out);
  }
  /* Chips enter like other menus: a transition from the @starting-style
     state, never a restarting keyframe. */
  @starting-style {
    .file,
    .skill-chip {
      opacity: 0;
      transform: scale(0.96) translateY(4px);
    }
  }
  .skill-remove {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    color: var(--accent);
  }
  @media (hover: hover) and (pointer: fine) {
    .skill-remove:hover:not(:disabled) {
      background: rgb(179 155 255 / 0.2);
      color: var(--text);
    }
  }

  .slash-popover {
    position: absolute;
    left: 8px;
    right: 8px;
    bottom: calc(100% + 8px);
    max-height: 320px;
    overflow-y: auto;
    background: var(--raise);
    border: 1px solid var(--line-strong);
    border-radius: 14px;
    box-shadow: var(--shadow);
    padding: 6px;
    z-index: 5;
  }
  .pop-group {
    padding: 8px 10px 4px;
    font-size: 12px;
    font-weight: 600;
    color: var(--faint);
  }
  .pop-item {
    display: flex;
    align-items: baseline;
    gap: 10px;
    width: 100%;
    text-align: left;
    padding: 8px 10px;
    border-radius: 10px;
    font-size: 13.5px;
  }
  .pop-item.focused {
    background: var(--line);
  }
  .pop-item.active .pop-cmd {
    color: var(--ok);
  }
  .pop-cmd {
    font-family: var(--mono);
    color: var(--accent);
    white-space: nowrap;
  }
  .pop-cmd.builtin {
    color: var(--gold);
  }
  .pop-desc {
    flex: 1;
    color: var(--mute);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pop-badges {
    display: inline-flex;
    gap: 6px;
    align-items: center;
    flex: none;
  }
  .src-badge {
    font-size: 11px;
    color: var(--faint);
    border: 1px solid var(--line);
    border-radius: 999px;
    padding: 1px 8px;
  }
  .badge-active {
    font-size: 11px;
    color: var(--ok);
  }
  .badge-manual {
    font-size: 11px;
    color: var(--gold);
  }

  .composer.dragging {
    border-color: var(--accent);
  }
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
