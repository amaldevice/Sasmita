<script lang="ts">
  import { onMount } from 'svelte';
  import { i18n } from './i18n.svelte';
  import {
    createMCPIPC,
    parseEnvLines,
    type AddMCPServerInput,
    type MCPIPC,
    type MCPServerView,
    type MCPStatus,
    type MCPTestResult,
  } from './mcp';

  let { onClose }: { onClose: () => void } = $props();

  const ipc: MCPIPC = createMCPIPC();
  let servers = $state<MCPServerView[]>([]);
  let selectedId = $state('');
  let result = $state<MCPTestResult | null>(null);
  let error = $state('');

  let name = $state('');
  let command = $state('');
  let argsText = $state('');
  let envText = $state('');
  let secret = $state('');

  onMount(async () => {
    servers = await ipc.listServers();
    selectedId = servers[0]?.server.id ?? '';
    result = servers[0]?.lastTest ?? null;
  });

  let selected = $derived(servers.find((view) => view.server.id === selectedId) ?? null);

  function select(id: string) {
    selectedId = id;
    result = servers.find((view) => view.server.id === id)?.lastTest ?? null;
    error = '';
  }

  function statusLabel(status: MCPStatus): string {
    switch (status) {
      case 'connected':
        return i18n.t('mcpConnected');
      case 'error':
        return i18n.t('mcpErrorStatus');
      case 'enabled':
        return i18n.t('mcpStatusEnabled');
      default:
        return i18n.t('mcpStatusDisabled');
    }
  }

  async function refresh() {
    servers = await ipc.listServers();
    result = selectedId
      ? (servers.find((view) => view.server.id === selectedId)?.lastTest ?? null)
      : null;
  }

  async function test() {
    if (!selectedId) return;
    error = '';
    result = await ipc.testServer(selectedId);
    await refresh();
  }

  async function enable() {
    if (!selectedId) return;
    await ipc.enableServer(selectedId);
    await refresh();
  }

  async function disable() {
    if (!selectedId) return;
    await ipc.disableServer(selectedId);
    await refresh();
  }

  async function removeSpecific(id: string) {
    await ipc.removeServer(id);
    await refresh();
    if (selectedId === id) {
      selectedId = servers[0]?.server.id ?? '';
      result = servers[0]?.lastTest ?? null;
    }
  }

  async function remove() {
    if (selectedId) await removeSpecific(selectedId);
  }

  async function save() {
    error = '';
    if (!name.trim() || !command.trim()) {
      error = i18n.t('fillNameAndCommand');
      return;
    }
    const env = parseEnvLines(envText, secret);
    if (!env) {
      error = i18n.t('envLineInvalid');
      return;
    }
    const input: AddMCPServerInput = {
      name: name.trim(),
      command: command.trim(),
      args: argsText
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean),
      env,
      headers: {},
      startupTimeoutMs: 10000,
      callTimeoutMs: 30000,
      idleTimeoutMs: 60000,
      concurrency: 2,
      permissionProfile: 'read_only',
    };
    try {
      const created = await ipc.addServer(input);
      name = '';
      command = '';
      argsText = '';
      envText = '';
      secret = '';
      await refresh();
      select(created.server.id);
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }
</script>

<section class="settings" data-testid="mcp-panel" aria-label={i18n.t('mcpServers')}>
  <header>
    <h2>{i18n.t('mcpServers')}</h2>
    <button type="button" onclick={onClose} aria-label={i18n.t('closeMCP')}
      >{i18n.t('close')}</button
    >
  </header>
  <p class="hint" data-testid="mcp-disabled-notice">{i18n.t('mcpDisabledNotice')}</p>

  <div class="columns">
    <div>
      <h3>{i18n.t('mcpServers')}</h3>
      {#if servers.length === 0}<p class="hint" data-testid="mcp-empty">
          {i18n.t('noServers')}
        </p>{/if}
      {#each servers as view (view.server.id)}
        <div class="server" data-testid="mcp-server-row">
          <button
            type="button"
            class="pick"
            class:active={view.server.id === selectedId}
            data-testid={`select-mcp-${view.server.id}`}
            onclick={() => select(view.server.id)}
          >
            {view.server.name}
            <small>{view.server.command}</small>
            <small data-testid="mcp-row-status" data-status={view.status}
              >{statusLabel(view.status)}</small
            >
          </button>
          <button
            type="button"
            class="remove"
            data-testid={`remove-mcp-${view.server.id}`}
            onclick={() => void removeSpecific(view.server.id)}
            aria-label={`${i18n.t('removeServer')} ${view.server.name}`}>{i18n.t('remove')}</button
          >
        </div>
      {/each}

      <h3>{i18n.t('addServer')}</h3>
      <label for="mcp-name">{i18n.t('name')}</label>
      <input id="mcp-name" data-testid="mcp-name" bind:value={name} />
      <label for="mcp-command">{i18n.t('command')}</label>
      <input id="mcp-command" data-testid="mcp-command" bind:value={command} />
      <label for="mcp-args">{i18n.t('arguments')}</label>
      <textarea id="mcp-args" data-testid="mcp-args" rows="2" bind:value={argsText}></textarea>
      <label for="mcp-env">{i18n.t('environment')}</label>
      <textarea
        id="mcp-env"
        data-testid="mcp-env"
        rows="2"
        bind:value={envText}
        aria-describedby="mcp-env-hint"></textarea>
      <p id="mcp-env-hint" class="hint">{i18n.t('envHint')}</p>
      <label for="mcp-token">{i18n.t('secret')}</label>
      <input
        id="mcp-token"
        data-testid="mcp-token"
        type="password"
        bind:value={secret}
        autocomplete="off"
      />
      <button type="button" data-testid="mcp-save" onclick={() => void save()}
        >{i18n.t('saveServer')}</button
      >
      {#if error}<p class="form-error">{error}</p>{/if}
    </div>

    <div>
      <h3>{i18n.t('testResult')}</h3>
      <div class="actions">
        <button type="button" data-testid="mcp-test" onclick={() => void test()}
          >{i18n.t('testServer')}</button
        >
        <button type="button" data-testid="mcp-enable" onclick={() => void enable()}
          >{i18n.t('enableServer')}</button
        >
        <button type="button" data-testid="mcp-disable" onclick={() => void disable()}
          >{i18n.t('disableServer')}</button
        >
        <button type="button" data-testid="mcp-remove" onclick={() => void remove()}
          >{i18n.t('removeServer')}</button
        >
      </div>
      {#if selected}
        <p class="status" data-testid="mcp-status" data-status={selected.status}>
          {statusLabel(selected.status)}
        </p>
        <p class="hint">
          {i18n.t('timeouts')}: {selected.server.startupTimeoutMs} / {selected.server.callTimeoutMs} /
          {selected.server.idleTimeoutMs}
        </p>
        <p class="hint">{i18n.t('concurrency')}: {selected.server.concurrency}</p>
        {#if selected.error}<p class="result-bad" data-testid="mcp-server-error">
            {selected.error}
          </p>{/if}
      {/if}
      {#if result}
        <p class:result-ok={result.ok} class:result-bad={!result.ok} data-testid="mcp-test-result">
          {result.message}
        </p>
      {/if}
      <h3>{i18n.t('discoveredTools')}</h3>
      <p class="hint">{i18n.t('mcpDescriptionHint')}</p>
      {#if !selected || selected.tools.length === 0}
        <p class="hint" data-testid="mcp-no-tools">{i18n.t('noTools')}</p>
      {:else}
        {#each selected.tools as tool (tool.serverId + tool.name)}
          <div class="tool" data-testid="mcp-tool-row">
            <strong>{tool.name}</strong>
            <span data-testid="mcp-tool-description">{tool.description}</span>
          </div>
        {/each}
      {/if}
    </div>
  </div>
</section>

<style>
  .settings {
    margin-top: 12px;
    padding-top: 12px;
    border-top: 1px solid var(--line);
  }
  header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
  }
  h2 {
    font-size: 20px;
    font-weight: 600;
  }
  h3 {
    margin: 18px 0 8px;
    color: var(--mute);
    font-size: 12px;
  }
  .columns {
    display: grid;
    grid-template-columns: minmax(260px, 1fr) minmax(260px, 1fr);
    gap: 24px;
  }
  label {
    display: block;
    margin-top: 10px;
    color: var(--mute);
    font-size: 12px;
  }
  input,
  textarea {
    width: 100%;
    margin-top: 4px;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
  }
  button {
    padding: 7px 12px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
  }
  @media (hover: hover) and (pointer: fine) {
    button:hover {
      background: var(--raise);
    }
  }
  .server {
    display: flex;
    gap: 6px;
    align-items: stretch;
    margin-bottom: 6px;
  }
  .pick {
    flex: 1;
    text-align: left;
  }
  .pick.active {
    border-color: var(--flow);
    background: var(--raise);
  }
  .pick small {
    display: block;
    color: var(--mute);
    font-size: 11px;
  }
  .remove {
    color: var(--mute);
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .tool {
    margin-top: 10px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--surface);
  }
  .tool span {
    display: block;
    margin-top: 4px;
    font-size: 12px;
    color: var(--mute);
  }
  .status {
    margin-top: 12px;
    font-size: 12px;
    text-transform: lowercase;
  }
  .result-ok {
    color: var(--ok);
  }
  .result-bad {
    color: var(--danger);
  }
  .form-error {
    margin-top: 8px;
    color: var(--danger);
  }
  .hint {
    margin: 4px 0 0;
    color: var(--mute);
    font-size: 12px;
  }
</style>
