<script lang="ts">
  import Mark from './Mark.svelte';
  import { onMount } from 'svelte';
  import {
    connectionResultMessage,
    createConnectionIPC,
    type ACPAgent,
    type ConnectionIPC,
    type ConnectionResult,
    type ProviderKind,
  } from './connections';
  import { i18n } from './i18n.svelte';
  import { createOnboardingIPC, onboardingCopy, type LocalEndpoint } from './onboarding';

  let { onDone }: { onDone: () => void } = $props();

  const onboarding = createOnboardingIPC();
  // Reuse #16's provider port: addProfile hands the key to the Keychain and
  // testConnection is the existing typed command. No new provider plumbing.
  const connections: ConnectionIPC = createConnectionIPC();

  const copy = $derived(onboardingCopy[i18n.locale]);
  let step = $state<'welcome' | 'api'>('welcome');
  let endpoints = $state<LocalEndpoint[]>([]);
  let allAgents = $state<ACPAgent[]>([]);
  const agents = $derived(allAgents.filter((entry) => entry.installed));
  const FEATURED_ACP = ['codex-acp', 'claude', 'agy-acp', 'gemini', 'commandcode-acp'];
  const missingAgents = $derived(
    allAgents.filter((entry) => !entry.installed && FEATURED_ACP.includes(entry.name)),
  );
  let agentResult = $state<ConnectionResult | null>(null);
  let agentBinary = $state('');
  let agentBusy = $state(false);
  let terminalLaunched = $state(false);
  let kind = $state<ProviderKind>('openai-compatible');
  let name = $state('');
  let baseUrl = $state('');
  let apiKey = $state('');
  let result = $state<ConnectionResult | null>(null);
  let error = $state('');
  let busy = $state(false);

  onMount(() => {
    void onboarding.detectLocalEndpoints().then((found) => {
      endpoints = found;
    });
    void connections
      .listACPAgentCatalog()
      .then((catalog) => {
        allAgents = catalog;
      })
      .catch(() => {
        allAgents = [];
      });
  });

  // Guided terminal step: Sasmita opens Terminal on the agent's own fixed
  // install/sign-in command; credentials never pass through Sasmita.
  async function launchAgentStep(entry: ACPAgent, action: string) {
    try {
      await connections.launchACPTerminal(entry.name, action);
      terminalLaunched = true;
    } catch (cause) {
      agentBinary = entry.binary;
      agentResult = { ok: false, message: cause instanceof Error ? cause.message : String(cause) };
    }
  }

  async function recheckAgents() {
    allAgents = await connections.listACPAgentCatalog().catch(() => allAgents);
    terminalLaunched = false;
  }

  // Sasmita never signs the user in: the agent keeps its own login, created
  // once in a terminal. Connecting only saves the profile and runs Doctor.
  async function connectAgent(entry: ACPAgent) {
    if (agentBusy) return;
    agentBusy = true;
    agentResult = null;
    agentBinary = entry.binary;
    try {
      const profile = await connections.addProfile({
        kind: 'acp',
        displayName: entry.displayName,
        baseUrl: '',
        apiKey: '',
        auth: '',
        headers: {},
        acpAdapter: entry.name,
        acpCommand: '',
        acpModel: '',
      });
      agentResult = await connections.testConnection(profile.id);
    } catch (cause) {
      agentResult = { ok: false, message: cause instanceof Error ? cause.message : String(cause) };
    } finally {
      agentBusy = false;
    }
  }

  function localHost(raw: string): boolean {
    try {
      return ['127.0.0.1', 'localhost', '::1'].includes(new URL(raw).hostname);
    } catch {
      return false;
    }
  }

  function useLocal(endpoint: LocalEndpoint) {
    kind = 'openai-compatible';
    name = endpoint.name;
    baseUrl = endpoint.apiBaseUrl;
    apiKey = '';
    result = null;
    error = '';
    step = 'api';
  }

  async function saveAndTest() {
    if (busy) return;
    error = '';
    result = null;
    if (!name.trim() || !baseUrl.trim()) {
      error = copy.fieldsRequired;
      return;
    }
    if (!apiKey.trim() && !localHost(baseUrl.trim())) {
      error = copy.keyRequired;
      return;
    }
    busy = true;
    try {
      const profile = await connections.addProfile({
        kind,
        displayName: name.trim(),
        baseUrl: baseUrl.trim(),
        apiKey,
        auth: '',
        headers: {},
        acpAdapter: '',
        acpCommand: '',
        acpModel: '',
      });
      result = await connections.testConnection(profile.id);
    } catch (cause) {
      result = { ok: false, message: cause instanceof Error ? cause.message : String(cause) };
    } finally {
      busy = false;
    }
  }
</script>

<div
  class="backdrop"
  data-testid="onboarding"
  role="dialog"
  aria-modal="true"
  aria-label={copy.dialogLabel}
>
  <section class="card">
    {#if step === 'welcome'}
      <span class="mark"><Mark size={40} /></span>
      <h1 data-testid="welcome-title">{copy.welcomeTitle}</h1>
      <p class="lead" data-testid="welcome-body">{copy.welcomeBody}</p>

      {#if agents.length > 0}
        <h2>{copy.agentsDetected}</h2>
        <div class="endpoints">
          {#each agents as agent (agent.name)}
            <div class="endpoint-row">
              <button
                type="button"
                class="endpoint"
                data-testid="detected-acp-agent"
                disabled={agentBusy}
                onclick={() => void connectAgent(agent)}
              >
                <span class="endpoint-name">{agent.displayName}</span>
                <span class="num endpoint-url"
                  >{agent.path ?? agent.binary} · {agent.transport}</span
                >
                <span class="endpoint-note">{copy.agentsNote}</span>
              </button>
              {#if agent.signInCommand}
                <button
                  type="button"
                  class="quiet endpoint-action"
                  data-testid="onboarding-acp-signin"
                  data-agent={agent.name}
                  onclick={() => void launchAgentStep(agent, 'signin')}>{copy.signInAgent}</button
                >
              {/if}
            </div>
          {/each}
        </div>
        {#if agentResult}
          <p class:ok={agentResult.ok} class:bad={!agentResult.ok} data-testid="agent-result">
            {connectionResultMessage(agentResult, (key) => i18n.t(key), agentBinary)}
          </p>
          {#if agentResult.ok}
            <div class="actions">
              <button type="button" class="primary" data-testid="agent-continue" onclick={onDone}
                >{copy.continueLabel}</button
              >
            </div>
          {/if}
        {/if}
      {/if}

      {#if missingAgents.length > 0}
        <h2>{copy.agentsMissing}</h2>
        <div class="endpoints">
          {#each missingAgents as agent (agent.name)}
            <div class="endpoint-row">
              <div class="endpoint endpoint-static">
                <span class="endpoint-name">{agent.displayName}</span>
                <span class="num endpoint-url">{agent.binary} · {agent.transport}</span>
              </div>
              {#if agent.installCommand}
                <button
                  type="button"
                  class="quiet endpoint-action"
                  data-testid="onboarding-acp-install"
                  data-agent={agent.name}
                  onclick={() => void launchAgentStep(agent, 'install')}>{copy.installAgent}</button
                >
              {:else if agent.docsURL}
                <button
                  type="button"
                  class="quiet endpoint-action"
                  data-testid="onboarding-acp-install"
                  data-agent={agent.name}
                  onclick={() => void connections.openExternalURL(agent.docsURL!)}
                  >{copy.installAgent}</button
                >
              {/if}
            </div>
          {/each}
        </div>
      {/if}
      {#if terminalLaunched}
        <p class="note" data-testid="onboarding-terminal-hint">
          {copy.terminalHint}
          <button
            type="button"
            class="quiet"
            data-testid="onboarding-acp-recheck"
            onclick={() => void recheckAgents()}>{copy.recheckAgents}</button
          >
        </p>
      {/if}

      {#if endpoints.length > 0}
        <h2>{copy.detected}</h2>
        <div class="endpoints">
          {#each endpoints as endpoint (endpoint.kind)}
            <button
              type="button"
              class="endpoint"
              data-testid="detected-endpoint"
              onclick={() => useLocal(endpoint)}
            >
              <span class="endpoint-name">{endpoint.name}</span>
              <span class="num endpoint-url">{endpoint.baseUrl}</span>
              <span class="endpoint-note">{copy.notTested}</span>
            </button>
          {/each}
        </div>
      {:else}
        <p class="note" data-testid="no-local">{copy.noLocal}</p>
      {/if}

      <div class="actions">
        <button type="button" class="primary" data-testid="use-api" onclick={() => (step = 'api')}
          >{copy.useApi}</button
        >
        <button type="button" class="quiet" data-testid="onboarding-skip" onclick={onDone}
          >{copy.skipLabel}</button
        >
        <button
          type="button"
          class="quiet"
          data-testid="onboarding-language"
          aria-label={`${i18n.t('language')}: ${i18n.locale === 'id' ? i18n.t('indonesian') : i18n.t('english')}`}
          onclick={() => i18n.toggle()}
        >
          {i18n.locale === 'id' ? 'ID' : 'EN'}
        </button>
      </div>
    {:else}
      <h1 data-testid="api-title">{copy.apiTitle}</h1>
      <p class="lead">{copy.apiBody}</p>

      <form
        onsubmit={(event) => {
          event.preventDefault();
          void saveAndTest();
        }}
      >
        <label for="onboarding-kind">{copy.kindLabel}</label>
        <select id="onboarding-kind" data-testid="onboarding-kind" bind:value={kind}>
          <option value="openai-compatible">OpenAI-compatible</option>
          <option value="anthropic-compatible">Anthropic-compatible</option>
        </select>

        <label for="onboarding-name">{copy.nameLabel}</label>
        <input id="onboarding-name" data-testid="onboarding-name" bind:value={name} />

        <label for="onboarding-base-url">{copy.baseUrlLabel}</label>
        <input id="onboarding-base-url" data-testid="onboarding-base-url" bind:value={baseUrl} />

        <label for="onboarding-api-key">{copy.keyLabel}</label>
        <input
          id="onboarding-api-key"
          data-testid="onboarding-api-key"
          type="password"
          bind:value={apiKey}
          autocomplete="off"
        />
        <p class="note">{copy.localKeyHint}</p>

        <div class="actions">
          <button type="submit" class="primary" data-testid="onboarding-save-test" disabled={busy}>
            {busy ? copy.working : copy.saveAndTest}
          </button>
          <button
            type="button"
            class="quiet"
            data-testid="onboarding-back"
            onclick={() => {
              step = 'welcome';
              result = null;
              error = '';
            }}
          >
            {copy.back}
          </button>
        </div>
      </form>

      {#if error}<p class="error" data-testid="onboarding-error">{error}</p>{/if}
      {#if result}
        <p class:ok={result.ok} class:bad={!result.ok} data-testid="onboarding-result">
          {result.message}
        </p>
        {#if result.ok}
          <div class="actions">
            <button type="button" class="primary" data-testid="onboarding-continue" onclick={onDone}
              >{copy.continueLabel}</button
            >
          </div>
        {/if}
      {/if}
    {/if}
  </section>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 20;
    display: grid;
    place-items: center;
    padding: 24px;
    background: var(--ground);
  }
  .card {
    width: min(580px, 100%);
    max-height: calc(100vh - 48px);
    overflow-y: auto;
    padding: 36px;
    border: 1px solid var(--line);
    border-radius: 18px;
    background: var(--surface);
    box-shadow: var(--shadow);
    animation: rise 280ms var(--ease-out) both;
  }
  .mark {
    display: block;
    margin-bottom: 18px;
  }
  h1 {
    margin: 0;
    font: 400 34px/1.15 var(--serif);
    letter-spacing: -0.01em;
  }
  h2 {
    margin: 24px 0 8px;
    color: var(--mute);
    font-size: 13px;
    font-weight: 500;
  }
  .lead {
    margin: 12px 0 0;
    max-width: 62ch;
    color: var(--mute);
  }
  .note {
    margin: 10px 0 0;
    color: var(--mute);
    font-size: 13px;
  }
  .endpoints {
    display: grid;
    gap: 8px;
  }
  .endpoint {
    display: grid;
    gap: 2px;
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--surface);
    text-align: left;
  }
  @media (hover: hover) and (pointer: fine) {
    .endpoint:hover:not(:disabled) {
      border-color: var(--line-strong);
      background: var(--raise);
    }
  }
  .endpoint-row {
    display: flex;
    gap: 8px;
    align-items: stretch;
  }
  .endpoint-row .endpoint {
    flex: 1;
  }
  .endpoint-static {
    cursor: default;
  }
  @media (hover: hover) and (pointer: fine) {
    .endpoint-static:hover {
      border-color: var(--line);
      background: var(--surface);
    }
  }
  .endpoint-action {
    flex: none;
    height: auto;
    padding: 0 14px;
  }
  .endpoint-name {
    font-weight: 600;
  }
  .endpoint-url {
    color: var(--mute);
    font-size: 12px;
  }
  .endpoint-note {
    color: var(--mute);
    font-size: 12px;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 24px;
  }
  button.primary {
    height: 38px;
    padding: 0 16px;
    border-radius: var(--r-control);
    background: var(--ink-btn);
    color: var(--ink-btn-text);
    font-weight: 500;
  }
  @media (hover: hover) and (pointer: fine) {
    button.primary:hover:not(:disabled) {
      background: var(--ink-btn);
      opacity: 0.9;
    }
  }
  button.primary:disabled {
    opacity: 0.5;
    cursor: default;
  }
  button.quiet {
    height: 38px;
    padding: 0 14px;
    border-color: var(--line-strong);
    border-radius: var(--r-control);
    color: var(--mute);
    font-size: 14px;
  }
  @media (hover: hover) and (pointer: fine) {
    button.quiet:hover:not(:disabled) {
      color: var(--text);
    }
  }
  form {
    display: grid;
    gap: 4px;
    margin-top: 20px;
  }
  label {
    margin-top: 10px;
    color: var(--mute);
    font-size: 12px;
  }
  input,
  select {
    width: 100%;
    height: 38px;
    padding: 0 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--ground);
    color: var(--text);
    font: inherit;
  }
  .error,
  .bad {
    color: var(--danger);
  }
  .ok {
    color: var(--ok);
  }
</style>
