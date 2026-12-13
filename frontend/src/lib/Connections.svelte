<script lang="ts">
  import { onMount } from 'svelte';
  import {
    KNOWN_ACP_ADAPTERS,
    acpTransportOf,
    connectionResultMessage,
    createConnectionIPC,
    parseHeaderLines,
    type ACPAgent,
    type AuthScheme,
    type ConnectionIPC,
    type ConnectionResult,
    type ModelInfo,
    type ProviderKind,
    type ProviderProfile,
  } from './connections';
  import { i18n } from './i18n.svelte';

  let { onClose, onChanged }: { onClose: () => void; onChanged?: () => void } = $props();

  const ipc: ConnectionIPC = createConnectionIPC();
  let profiles = $state<ProviderProfile[]>([]);
  let selectedId = $state('');
  let models = $state<ModelInfo[]>([]);
  let result = $state<ConnectionResult | null>(null);
  let error = $state('');

  let name = $state('');
  let baseUrl = $state('');
  let kind = $state<ProviderKind>('anthropic-compatible');
  let apiKey = $state('');
  let auth = $state<AuthScheme>('');
  let headerText = $state('');
  let acpAdapter = $state('');
  let acpCommand = $state('');
  let acpModel = $state('');

  const acpTransport = $derived(acpTransportOf(acpAdapter));
  let acpCatalog = $state<ACPAgent[]>([]);

  const acpSuggestions = $derived(
    acpCatalog.length > 0
      ? acpCatalog.map((entry) => ({ name: entry.name, transport: entry.transport }))
      : KNOWN_ACP_ADAPTERS,
  );
  const selectedCatalogEntry = $derived(
    acpCatalog.find((entry) => entry.name === acpAdapter.trim().toLowerCase()),
  );
  const selectedProfile = $derived(profiles.find((profile) => profile.id === selectedId));

  function profileBinary(profile: ProviderProfile | undefined): string {
    if (!profile) return '';
    const command = (profile.acpCommand ?? '').trim().split(/\s+/)[0];
    if (command) return command;
    const entry = acpCatalog.find(
      (item) => item.name === (profile.acpAdapter ?? '').trim().toLowerCase(),
    );
    return entry?.binary ?? (profile.acpAdapter ?? '').trim();
  }

  function signInHint(entry: ACPAgent): string {
    if (entry.name === 'codex-acp') return i18n.t('acpCodexHint');
    if (entry.name === 'gemini') return i18n.t('acpGeminiHint');
    return i18n.t('acpSignInHint').replaceAll('{binary}', entry.binary);
  }

  function applyPreset(entry: ACPAgent) {
    kind = 'acp';
    name = entry.displayName;
    acpAdapter = entry.name;
    acpCommand = '';
  }

  function capabilityLabel(state: string): string {
    if (state === 'supported') return i18n.t('capabilitySupported');
    if (state === 'unsupported') return i18n.t('capabilityUnsupported');
    return i18n.t('capabilityUnknown');
  }

  onMount(async () => {
    profiles = await ipc.listProfiles();
    selectedId = profiles[0]?.id ?? '';
    try {
      acpCatalog = await ipc.listACPAgentCatalog();
    } catch {
      acpCatalog = [];
    }
  });

  function select(id: string) {
    selectedId = id;
    models = [];
    result = null;
  }

  async function loadModels() {
    if (!selectedId) return;
    try {
      models = await ipc.listModels(selectedId);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : String(cause);
      models = [];
      result = {
        ok: false,
        code: /not found/i.test(message) ? 'acp_binary_missing' : undefined,
        message,
      };
    }
  }

  let terminalLaunched = $state(false);

  async function launchTerminal(entry: ACPAgent, action: string) {
    error = '';
    try {
      await ipc.launchACPTerminal(entry.name, action);
      terminalLaunched = true;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }

  // After a guided install/sign-in in Terminal, re-detect the agent and —
  // for an ACP profile — immediately retest and reload its (tier-scoped)
  // model list so the user sees exactly what their signed-in agent offers.
  async function recheckAgents() {
    acpCatalog = await ipc.listACPAgentCatalog().catch(() => acpCatalog);
    terminalLaunched = false;
    if (selectedProfile?.kind === 'acp') {
      result = await ipc.testConnection(selectedProfile.id);
      await loadModels();
    }
  }

  async function testConnection() {
    if (!selectedId) return;
    result = await ipc.testConnection(selectedId);
  }

  async function save() {
    error = '';
    if (!name.trim()) {
      error = i18n.t('fillRequired');
      return;
    }
    if (kind === 'acp') {
      if (!acpAdapter.trim() && !acpCommand.trim()) {
        error = i18n.t('acpAdapterMissing');
        return;
      }
      if (baseUrl.trim()) {
        error = i18n.t('acpBaseUrlForbidden');
        return;
      }
    } else if (!baseUrl.trim()) {
      error = i18n.t('fillRequired');
      return;
    }
    const headers = parseHeaderLines(headerText);
    if (!headers) {
      error = i18n.t('headerLineInvalid');
      return;
    }
    try {
      const created = await ipc.addProfile({
        kind,
        displayName: name.trim(),
        baseUrl: kind === 'acp' ? '' : baseUrl.trim(),
        apiKey: kind === 'acp' ? '' : apiKey,
        auth: kind === 'acp' ? '' : auth,
        headers: kind === 'acp' ? {} : headers,
        acpAdapter: kind === 'acp' ? acpAdapter.trim() : '',
        acpCommand: kind === 'acp' ? acpCommand.trim() : '',
        acpModel: kind === 'acp' ? acpModel.trim() : '',
      });
      profiles = [...profiles, created];
      name = '';
      baseUrl = '';
      apiKey = '';
      auth = '';
      headerText = '';
      acpAdapter = '';
      acpCommand = '';
      acpModel = '';
      select(created.id);
      onChanged?.();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function remove(id: string) {
    await ipc.deleteProfile(id);
    profiles = profiles.filter((profile) => profile.id !== id);
    if (selectedId === id) {
      selectedId = profiles[0]?.id ?? '';
      models = [];
      result = null;
    }
    onChanged?.();
  }
</script>

<section
  class="settings"
  data-testid="connections-panel"
  aria-label={i18n.t('providerConnections')}
>
  <header>
    <h2>{i18n.t('connections')}</h2>
    <button type="button" onclick={onClose} aria-label={i18n.t('closeConnections')}
      >{i18n.t('close')}</button
    >
  </header>

  <div class="columns">
    <div>
      <h3>{i18n.t('profiles')}</h3>
      {#each profiles as profile (profile.id)}
        <div class="profile" data-testid="profile-row">
          <button
            type="button"
            class="pick"
            class:active={profile.id === selectedId}
            data-testid={`select-profile-${profile.id}`}
            onclick={() => select(profile.id)}
          >
            {profile.displayName}
            <small>{profile.kind}</small>
            {#if profile.kind === 'acp'}<small
                >ACP: {profile.acpAdapter || profile.acpCommand}</small
              >{/if}
            {#if profile.auth}<small>{i18n.t('authScheme')}: {profile.auth}</small>{/if}
          </button>
          <button
            type="button"
            class="remove"
            onclick={() => void remove(profile.id)}
            aria-label={`${i18n.t('remove')} ${profile.displayName}`}
          >
            {i18n.t('remove')}
          </button>
        </div>
      {/each}

      <h3>{i18n.t('addProfile')}</h3>
      <label for="profile-name">{i18n.t('name')}</label>
      <input id="profile-name" data-testid="profile-name" bind:value={name} />
      <label for="profile-kind">{i18n.t('kind')}</label>
      <select id="profile-kind" data-testid="profile-kind" bind:value={kind}>
        <option value="anthropic-compatible">Anthropic-compatible</option>
        <option value="openai-compatible">OpenAI-compatible</option>
        <option value="acp">ACP (subscription CLI / stdio agent)</option>
      </select>
      {#if kind === 'acp'}
        {#if acpCatalog.length > 0}
          <p class="hint">{i18n.t('acpConnectAgent')}</p>
          <div class="acp-presets" data-testid="acp-presets">
            {#each acpCatalog as entry (entry.name)}
              <div class="preset">
                <button
                  type="button"
                  class="preset-main"
                  data-testid={`acp-preset-${entry.name}`}
                  disabled={!entry.installed}
                  title={entry.installed
                    ? entry.path
                    : i18n.t('acpNotInstalled').replace('{binary}', entry.binary)}
                  onclick={() => applyPreset(entry)}
                >
                  <span>{entry.displayName}</span>
                  <small
                    >{entry.installed
                      ? entry.path
                      : i18n.t('acpNotInstalled').replace('{binary}', entry.binary)} · {entry.transport}</small
                  >
                </button>
                {#if !entry.installed && entry.installCommand}
                  <button
                    type="button"
                    class="preset-action"
                    data-testid={`acp-install-${entry.name}`}
                    onclick={() => void launchTerminal(entry, 'install')}
                    >{i18n.t('acpInstall')}</button
                  >
                {:else if !entry.installed && entry.docsURL}
                  <button
                    type="button"
                    class="preset-action"
                    data-testid={`acp-install-${entry.name}`}
                    onclick={() => void ipc.openExternalURL(entry.docsURL!)}
                    >{i18n.t('acpInstallGuide')}</button
                  >
                {/if}
                {#if entry.installed && entry.signInCommand}
                  <button
                    type="button"
                    class="preset-action"
                    data-testid={`acp-signin-${entry.name}`}
                    onclick={() => void launchTerminal(entry, 'signin')}
                    >{i18n.t('acpSignIn')}</button
                  >
                {/if}
              </div>
            {/each}
          </div>
          <p class="hint">{i18n.t('acpAgentSignInNote')}</p>
          {#if terminalLaunched}
            <p class="hint" data-testid="acp-terminal-hint">
              {i18n.t('acpTerminalHint')}
              <button type="button" data-testid="acp-recheck" onclick={() => void recheckAgents()}
                >{i18n.t('acpRecheck')}</button
              >
            </p>
          {/if}
        {/if}
        <label for="profile-acp-adapter">{i18n.t('acpAdapter')}</label>
        <input
          id="profile-acp-adapter"
          data-testid="profile-acp-adapter"
          bind:value={acpAdapter}
          list="acp-adapter-suggestions"
          placeholder="codex-acp"
        />
        <datalist id="acp-adapter-suggestions">
          {#each acpSuggestions as suggestion (suggestion.name)}
            <option value={suggestion.name}>{suggestion.name} ({suggestion.transport})</option>
          {/each}
        </datalist>
        {#if acpAdapter.trim()}
          <p class="hint" data-testid="acp-transport-badge">
            transport: {acpTransport}
            {#if acpTransport === 'acp-stdio'}
              · {i18n.t('acpStdioNote')}{:else if acpTransport === 'cli'}
              · {i18n.t('acpCliNote')}{/if}
          </p>
        {:else}
          <p class="hint">{i18n.t('acpAdapterHint')}</p>
        {/if}
        {#if selectedCatalogEntry}
          <p class="hint" data-testid="acp-signin-hint">{signInHint(selectedCatalogEntry)}</p>
        {/if}
        <label for="profile-acp-command">{i18n.t('acpCommand')}</label>
        <input
          id="profile-acp-command"
          data-testid="profile-acp-command"
          bind:value={acpCommand}
          placeholder="/opt/homebrew/bin/codex-acp"
        />
        <p class="hint">{i18n.t('acpCommandHint')}</p>
        <label for="profile-acp-model">{i18n.t('acpModel')}</label>
        <input
          id="profile-acp-model"
          data-testid="profile-acp-model"
          bind:value={acpModel}
          placeholder="optional model id"
        />
      {:else}
        <label for="profile-base-url">Base URL</label>
        <input id="profile-base-url" data-testid="profile-base-url" bind:value={baseUrl} />
        <label for="profile-api-key">{i18n.t('apiKey')}</label>
        <input
          id="profile-api-key"
          data-testid="profile-api-key"
          type="password"
          bind:value={apiKey}
          aria-describedby="profile-api-key-hint"
        />
        <p id="profile-api-key-hint" class="hint">{i18n.t('apiKeyOptional')}</p>
        <label for="profile-auth">{i18n.t('authScheme')}</label>
        <select id="profile-auth" data-testid="profile-auth" bind:value={auth}>
          <option value="">{i18n.t('authDefault')}</option>
          <option value="bearer">Authorization: Bearer</option>
          <option value="x-api-key">x-api-key</option>
          <option value="api-key">api-key (Azure OpenAI)</option>
        </select>
        <label for="profile-headers">{i18n.t('extraHeaders')}</label>
        <textarea
          id="profile-headers"
          data-testid="profile-headers"
          rows="3"
          placeholder="HTTP-Referer: https://sasmita.app"
          bind:value={headerText}
          aria-describedby="profile-headers-hint"></textarea>
        <p id="profile-headers-hint" class="hint">{i18n.t('extraHeadersHint')}</p>
      {/if}
      <button type="button" data-testid="save-profile" onclick={() => void save()}
        >{i18n.t('saveProfile')}</button
      >
      {#if error}<p class="form-error">{error}</p>{/if}
    </div>

    <div>
      <h3>{i18n.t('models')}</h3>
      <div class="actions">
        <button type="button" data-testid="test-connection" onclick={() => void testConnection()}
          >{i18n.t('testConnection')}</button
        >
        <button type="button" data-testid="load-models" onclick={() => void loadModels()}
          >{i18n.t('loadModels')}</button
        >
      </div>
      {#if result}
        <p
          class:result-ok={result.ok}
          class:result-bad={!result.ok}
          data-testid="connection-result"
        >
          {connectionResultMessage(result, (key) => i18n.t(key), profileBinary(selectedProfile))}
        </p>
      {/if}
      {#each models as model (model.id)}
        <div class="model" data-testid="model-row">
          <strong>{model.id}</strong>
          <span class="num">tools: {model.capabilities.tools}</span>
          <span class="num"
            >{i18n.t('capabilityImage')}: {capabilityLabel(model.capabilities.vision)}</span
          >
          <span class="num"
            >{i18n.t('capabilityAudio')}: {capabilityLabel(model.capabilities.audioInput)}</span
          >
          <span class="num"
            >{i18n.t('capabilityVideo')}: {capabilityLabel(model.capabilities.videoInput)}</span
          >
          <span class="num">context: {model.capabilities.contextWindow ?? 'unknown'}</span>
          {#if model.limitedSupport}
            <span class="limited" data-testid="limited-support-mark"
              >{i18n.t('limitedSupport')}</span
            >
          {/if}
        </div>
      {/each}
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
    letter-spacing: 0.08em;
    text-transform: uppercase;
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
  select,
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
  .profile {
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
    gap: 8px;
  }
  .model {
    margin-top: 10px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--surface);
  }
  .model .num {
    display: inline-block;
    margin-right: 12px;
    color: var(--mute);
    font-size: 12px;
  }
  .model .limited {
    display: inline-block;
    margin-right: 12px;
    color: var(--gold);
    font-size: 12px;
  }
  .acp-presets {
    display: grid;
    gap: 6px;
    margin: 2px 0 8px;
  }
  .preset {
    display: flex;
    gap: 6px;
    align-items: stretch;
  }
  .preset-main {
    flex: 1;
    min-width: 0;
    text-align: left;
  }
  .preset-main small {
    display: block;
    color: var(--mute);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .preset-main:disabled {
    opacity: 0.55;
    cursor: default;
  }
  .preset-action {
    flex: none;
  }
  [data-testid='acp-terminal-hint'] button {
    margin-left: 8px;
    padding: 2px 10px;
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
