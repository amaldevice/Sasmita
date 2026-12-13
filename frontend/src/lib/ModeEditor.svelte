<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { i18n } from './i18n.svelte';
  import { createMCPIPC } from './mcp';
  import {
    BUILT_IN_TOOL_IDS,
    emptyModeInput,
    modeInputOf,
    modeLabel,
    parseToolIds,
    type Mode,
    type ModeIPC,
    type ModeInput,
  } from './modes';

  let {
    ipc,
    modes: initialModes,
    onChanged,
    onClose,
  }: {
    ipc: ModeIPC;
    modes: Mode[];
    onChanged: (modes: Mode[]) => void;
    onClose: () => void;
  } = $props();

  let all = $state<Mode[]>(untrack(() => [...initialModes]));
  let selectedId = $state(untrack(() => initialModes[0]?.id ?? ''));
  let draft = $state<ModeInput>(emptyModeInput());
  let toolsText = $state('');
  let suggestions = $state<string[]>([...BUILT_IN_TOOL_IDS]);
  let error = $state('');

  let selected = $derived(all.find((mode) => mode.id === selectedId) ?? null);
  let readOnly = $derived(selected?.builtIn === true);
  let userModes = $derived(all.filter((mode) => !mode.builtIn));

  function show(mode: Mode | null) {
    if (!mode) {
      draft = emptyModeInput();
      toolsText = '';
      return;
    }
    draft = modeInputOf(mode);
    toolsText = mode.toolsetIds.join('\n');
  }

  onMount(async () => {
    all = await ipc.listModes();
    selectedId = all.find((mode) => !mode.builtIn)?.id ?? all[0]?.id ?? '';
    show(selected);
    // Discovered MCP tools are the other half of the explicit tool set. Their
    // descriptions are data; only the opaque tool ID is shown here.
    try {
      const views = await createMCPIPC().listServers();
      const mcpTools = views.flatMap((view) =>
        view.tools.flatMap((tool) => [tool.name, `mcp_${view.server.id}_${tool.name}`]),
      );
      suggestions = [...new Set([...BUILT_IN_TOOL_IDS, ...mcpTools])];
    } catch {
      suggestions = [...BUILT_IN_TOOL_IDS];
    }
  });

  function select(id: string) {
    selectedId = id;
    error = '';
    show(all.find((mode) => mode.id === id) ?? null);
  }

  async function refresh() {
    all = await ipc.listModes();
    onChanged(all);
    show(all.find((mode) => mode.id === selectedId) ?? null);
  }

  async function create() {
    error = '';
    try {
      const created = await ipc.createMode({
        ...emptyModeInput(),
        name: i18n.t('modeNew'),
      });
      await refresh();
      select(created.id);
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function save() {
    if (readOnly || !selected) return;
    error = '';
    const name = draft.name.trim();
    if (!name) {
      error = i18n.t('modeNameRequired');
      return;
    }
    try {
      await ipc.updateMode(selected.id, { ...draft, name, toolIds: parseToolIds(toolsText) });
      await refresh();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function duplicate() {
    if (!selected || selected.builtIn) return;
    error = '';
    try {
      const copy = await ipc.duplicateMode(selected.id);
      await refresh();
      select(copy.id);
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function remove() {
    if (!selected || selected.builtIn) return;
    error = '';
    try {
      await ipc.deleteMode(selected.id);
      selectedId = '';
      await refresh();
      selectedId = all.find((mode) => !mode.builtIn)?.id ?? all[0]?.id ?? '';
      show(selected);
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }

  function addTool(id: string) {
    const ids = parseToolIds(toolsText);
    if (!ids.includes(id)) ids.push(id);
    toolsText = [...new Set(ids)].sort().join('\n');
  }
</script>

<section class="settings" data-testid="mode-editor-panel" aria-label={i18n.t('customModes')}>
  <header>
    <h2>{i18n.t('customModes')}</h2>
    <button type="button" onclick={onClose} aria-label={i18n.t('closeModes')}
      >{i18n.t('close')}</button
    >
  </header>

  <div class="columns">
    <div>
      <h3>{i18n.t('customModes')}</h3>
      <button type="button" class="primary" data-testid="mode-new" onclick={() => void create()}
        >{i18n.t('modeNew')}</button
      >
      {#if userModes.length === 0}<p class="hint" data-testid="mode-empty">
          {i18n.t('modeEmpty')}
        </p>{/if}
      {#each all as mode (mode.id)}
        <div class="mode-row" data-testid="mode-row">
          <button
            type="button"
            class="pick"
            class:active={mode.id === selectedId}
            data-testid={`mode-select-${mode.id}`}
            onclick={() => select(mode.id)}
          >
            <span>{modeLabel(mode, i18n.locale)}</span>
            {#if mode.builtIn}<small>{i18n.t('modeReadOnly')}</small>{/if}
          </button>
        </div>
      {/each}
    </div>

    <div>
      <h3>{modeLabel(selected ?? undefined, i18n.locale)}</h3>
      {#if readOnly}<p class="hint" data-testid="mode-readonly-notice">
          {i18n.t('modeReadOnly')}
        </p>{/if}
      {#if error}<p class="error" role="alert" data-testid="mode-error">{error}</p>{/if}
      <label>
        <span>{i18n.t('modeName')}</span>
        <input data-testid="mode-name" bind:value={draft.name} disabled={readOnly} />
      </label>
      <label>
        <span>{i18n.t('modeInstructions')}</span>
        <textarea
          data-testid="mode-instructions"
          bind:value={draft.instructions}
          disabled={readOnly}
          rows="3"></textarea>
      </label>
      <label>
        <span>{i18n.t('modeTools')}</span>
        <textarea data-testid="mode-tools" bind:value={toolsText} disabled={readOnly} rows="4"
        ></textarea>
        <small>{i18n.t('modeToolHint')}</small>
      </label>
      <label>
        <span>{i18n.t('modeWorkspace')}</span>
        <select data-testid="mode-workspace" bind:value={draft.workspace} disabled={readOnly}>
          <option value="none">{i18n.t('workspaceNone')}</option>
          <option value="attached">{i18n.t('workspaceAttached')}</option>
          <option value="project">{i18n.t('workspaceProject')}</option>
        </select>
      </label>
      <label>
        <span>{i18n.t('modeProfile')}</span>
        <select data-testid="mode-profile" bind:value={draft.permissionProfile} disabled={readOnly}>
          <option value="read-only">{i18n.t('profileReadOnly')}</option>
          <option value="data-worker">{i18n.t('profileDataWorker')}</option>
          <option value="sandboxed-shell">{i18n.t('profileSandboxed')}</option>
        </select>
      </label>
      <div class="suggestions">
        <span>{i18n.t('modeSuggestions')}</span>
        <div class="chips">
          {#each suggestions as tool (tool)}
            <button
              type="button"
              data-testid={`mode-suggestion-${tool}`}
              disabled={readOnly}
              onclick={() => addTool(tool)}>{tool}</button
            >
          {/each}
        </div>
      </div>
      <div class="actions">
        <button
          type="button"
          class="primary"
          data-testid="mode-save"
          disabled={readOnly}
          onclick={() => void save()}>{i18n.t('modeSave')}</button
        >
        <button
          type="button"
          data-testid="mode-duplicate"
          disabled={readOnly}
          onclick={() => void duplicate()}>{i18n.t('modeDuplicate')}</button
        >
        <button
          type="button"
          data-testid="mode-delete"
          disabled={readOnly}
          onclick={() => void remove()}>{i18n.t('modeDelete')}</button
        >
      </div>
    </div>
  </div>
</section>

<style>
  .settings {
    padding: 12px 0 20px;
    border-top: 1px solid var(--line);
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h2 {
    margin: 12px 0;
    font-size: 18px;
  }
  h3 {
    margin: 0 0 10px;
    font-size: 14px;
    color: var(--mute);
  }
  .columns {
    display: grid;
    grid-template-columns: minmax(180px, 1fr) minmax(260px, 2fr);
    gap: 20px;
  }
  .mode-row {
    margin-bottom: 6px;
  }
  .pick {
    display: flex;
    width: 100%;
    flex-direction: column;
    gap: 2px;
    align-items: flex-start;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    color: var(--text);
    font-size: 14px;
    text-align: left;
  }
  .pick.active {
    border-color: var(--violet);
    background: var(--raise);
  }
  .pick small {
    color: var(--faint);
    font-size: 11px;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin-bottom: 10px;
    font-size: 13px;
    color: var(--mute);
  }
  input,
  textarea,
  select {
    width: 100%;
    padding: 8px 10px;
    border: 1px solid var(--line-strong);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--text);
    font: inherit;
  }
  input:disabled,
  textarea:disabled,
  select:disabled {
    color: var(--faint);
  }
  label small,
  .hint {
    color: var(--faint);
    font-size: 12px;
  }
  .error {
    color: var(--danger);
    font-size: 13px;
  }
  .suggestions {
    margin-bottom: 12px;
    font-size: 13px;
    color: var(--mute);
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 6px;
  }
  .chips button {
    padding: 4px 8px;
    border: 1px solid var(--line);
    border-radius: 999px;
    font-size: 12px;
    color: var(--text);
  }
  .actions {
    display: flex;
    gap: 8px;
  }
  .actions button {
    padding: 7px 12px;
    border: 1px solid var(--line-strong);
    border-radius: var(--r-control);
    color: var(--text);
    font-size: 13px;
  }
  .actions .primary {
    border-color: transparent;
    background: var(--ink-btn);
    color: var(--ink-btn-text);
  }
</style>
