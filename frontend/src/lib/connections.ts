import { bind } from 'mygo-runtime';
import type { StringKey } from './i18n.svelte';

export type ProviderKind = 'openai-compatible' | 'anthropic-compatible' | 'acp';
/** Header that carries the key; '' is the kind's default (mirrors domain.AuthScheme). */
export type AuthScheme = '' | 'bearer' | 'x-api-key' | 'api-key';
export type CapabilityState = 'unknown' | 'supported' | 'unsupported';

export interface ProviderProfile {
  id: string;
  kind: ProviderKind;
  displayName: string;
  baseUrl: string;
  auth: AuthScheme;
  /** Extra, non-secret request headers. Go refuses credential headers. */
  headers: Record<string, string> | null;
  acpAdapter: string;
  acpCommand: string;
  acpModel: string;
  createdAt: string;
  updatedAt: string;
}

/** One connectable ACP agent (mirrors desktop.ACPAgentCatalogDTO). */
export interface ACPAgent {
  name: string;
  displayName: string;
  binary: string;
  transport: 'acp-stdio' | 'cli';
  installed: boolean;
  path?: string;
  installCommand?: string;
  signInCommand?: string;
  docsURL?: string;
}

export interface Capabilities {
  tools: CapabilityState;
  /** Images; the Go field is still named Vision. */
  vision: CapabilityState;
  audioInput: CapabilityState;
  videoInput: CapabilityState;
  contextWindow: number | null;
}

export interface ModelInfo {
  id: string;
  capabilities: Capabilities;
  /** Failed the S3 gate: meta-tools and visual-first are off for this model. */
  limitedSupport: boolean;
}

/** A media modality as it appears in canonical history and the send gate. */
export type Modality = 'image' | 'audio' | 'video';

/** Reads one modality from a model's capability profile. Unknown if no model. */
export function capabilityOf(model: ModelInfo | undefined, modality: Modality): CapabilityState {
  if (!model) return 'unknown';
  switch (modality) {
    case 'image':
      return model.capabilities.vision;
    case 'audio':
      return model.capabilities.audioInput;
    case 'video':
      return model.capabilities.videoInput;
    default:
      return 'unknown';
  }
}

export interface ConnectionResult {
  ok: boolean;
  /** Stable reason code the UI localizes (mirrors domain.ConnectionResult). */
  code?: string;
  message: string;
}

export interface AddProfileInput {
  kind: ProviderKind;
  displayName: string;
  baseUrl: string;
  /** Empty for a local server that needs no key. */
  apiKey: string;
  auth: AuthScheme;
  headers: Record<string, string>;
  acpAdapter: string;
  acpCommand: string;
  acpModel: string;
}

/** Known Omniflow-ACP adapters (v0.2.0) with their transport for the Settings UI. */
export interface ACPSuggestion {
  name: string;
  transport: 'cli' | 'acp-stdio';
}

export const KNOWN_ACP_ADAPTERS: ACPSuggestion[] = [
  { name: 'agy-acp', transport: 'acp-stdio' },
  { name: 'cline', transport: 'acp-stdio' },
  { name: 'codex-acp', transport: 'acp-stdio' },
  { name: 'commandcode-acp', transport: 'acp-stdio' },
  { name: 'cursor', transport: 'acp-stdio' },
  { name: 'dsh-acp', transport: 'acp-stdio' },
  { name: 'gemini', transport: 'acp-stdio' },
  { name: 'goose', transport: 'acp-stdio' },
  { name: 'grok-acp', transport: 'acp-stdio' },
  { name: 'kimi', transport: 'acp-stdio' },
  { name: 'opencode-acp', transport: 'acp-stdio' },
  { name: 'qwen', transport: 'acp-stdio' },
  { name: 'agy', transport: 'cli' },
  { name: 'claude', transport: 'cli' },
  { name: 'codex', transport: 'cli' },
  { name: 'commandcode', transport: 'cli' },
  { name: 'dsh', transport: 'cli' },
  { name: 'grok', transport: 'cli' },
  { name: 'omp', transport: 'cli' },
  { name: 'opencode', transport: 'cli' },
  { name: 'pi', transport: 'cli' },
];

export function acpTransportOf(name: string): 'cli' | 'acp-stdio' | 'unknown' {
  const key = name.trim().toLowerCase();
  if (!key) return 'unknown';
  const found = KNOWN_ACP_ADAPTERS.find((item) => item.name === key);
  return found ? found.transport : 'unknown';
}

/**
 * Parses "Name: value" lines into headers. Blank lines are skipped; a line
 * without a name or colon returns null so the form can say which input is wrong.
 */
export function parseHeaderLines(text: string): Record<string, string> | null {
  const headers: Record<string, string> = {};
  for (const raw of text.split('\n')) {
    const line = raw.trim();
    if (!line) continue;
    const colon = line.indexOf(':');
    const name = colon > 0 ? line.slice(0, colon).trim() : '';
    if (!name) return null;
    headers[name] = line.slice(colon + 1).trim();
  }
  return headers;
}

/** Typed bridge to the Go connection commands (mirrors desktop/providers.go). */
export interface ConnectionIPC {
  listProfiles(): Promise<ProviderProfile[]>;
  addProfile(input: AddProfileInput): Promise<ProviderProfile>;
  deleteProfile(id: string): Promise<void>;
  listModels(profileId: string): Promise<ModelInfo[]>;
  testConnection(profileId: string): Promise<ConnectionResult>;
  listACPAgentCatalog(): Promise<ACPAgent[]>;
  /** Open the user's terminal on a fixed catalog install/sign-in command. */
  launchACPTerminal(agentName: string, action: string): Promise<void>;
  openExternalURL(url: string): Promise<void>;
}

const bindings = {
  listProfiles: bind<[], ProviderProfile[]>('shellService.ListProviderProfiles', () => []),
  addProfile: bind<[AddProfileInput], ProviderProfile>(
    'shellService.AddProviderProfile',
    (input) => [input],
  ),
  deleteProfile: bind<[string], void>('shellService.DeleteProviderProfile', (id) => [id]),
  listModels: bind<[string], ModelInfo[]>('shellService.ListModels', (id) => [id]),
  testConnection: bind<[string], ConnectionResult>('shellService.TestConnection', (id) => [id]),
  listACPAgentCatalog: bind<[], ACPAgent[]>('shellService.ListACPAgentCatalog', () => []),
  launchACPTerminal: bind<[string, string], void>(
    'shellService.LaunchACPTerminal',
    (agentName, action) => [agentName, action],
  ),
  openExternalURL: bind<[string], void>('shellService.OpenExternalURL', (url: string) => [url]),
};

export class MyGoConnectionIPC implements ConnectionIPC {
  listProfiles(): Promise<ProviderProfile[]> {
    return bindings.listProfiles();
  }
  addProfile(input: AddProfileInput): Promise<ProviderProfile> {
    return bindings.addProfile(input);
  }
  deleteProfile(id: string): Promise<void> {
    return bindings.deleteProfile(id);
  }
  listModels(profileId: string): Promise<ModelInfo[]> {
    return bindings.listModels(profileId);
  }
  testConnection(profileId: string): Promise<ConnectionResult> {
    return bindings.testConnection(profileId);
  }
  listACPAgentCatalog(): Promise<ACPAgent[]> {
    return bindings.listACPAgentCatalog();
  }
  launchACPTerminal(agentName: string, action: string): Promise<void> {
    return bindings.launchACPTerminal(agentName, action);
  }
  openExternalURL(url: string): Promise<void> {
    return bindings.openExternalURL(url);
  }
}

/** Shared with the fake send gate so it observes the same model list. */
export const CONNECTIONS_STORAGE_KEY = 'sasmita.connections.v1';
const STORAGE_KEY = CONNECTIONS_STORAGE_KEY;

interface StoredState {
  profiles: ProviderProfile[];
  models: Record<string, ModelInfo[]>;
}

function baseline(): StoredState {
  const now = '2026-11-26T00:00:00.000Z';
  const make = (id: string, displayName: string, baseUrl: string): ProviderProfile => ({
    id,
    kind: 'anthropic-compatible',
    displayName,
    baseUrl,
    auth: '',
    headers: null,
    acpAdapter: '',
    acpCommand: '',
    acpModel: '',
    createdAt: now,
    updatedAt: now,
  });
  return {
    profiles: [
      make('profile-ok', 'Anthropic Fake', 'https://api.example.test'),
      make('profile-bad', 'Bad Key', 'https://bad.example.test'),
      make('profile-down', 'Offline', 'https://api.down.test'),
    ],
    models: {
      'profile-ok': [
        {
          id: 'model-a',
          capabilities: {
            tools: 'unknown',
            vision: 'unknown',
            audioInput: 'unknown',
            videoInput: 'unknown',
            contextWindow: null,
          },
          limitedSupport: false,
        },
        {
          id: 'model-b',
          capabilities: {
            tools: 'supported',
            vision: 'unsupported',
            audioInput: 'supported',
            videoInput: 'unsupported',
            contextWindow: 200000,
          },
          limitedSupport: true,
        },
      ],
    },
  };
}

/** Mirrors the Go catalog subset the fake scenarios exercise. */
export const FAKE_ACP_CATALOG: ACPAgent[] = [
  {
    name: 'codex-acp',
    displayName: 'Codex (ChatGPT subscription)',
    binary: 'codex-acp',
    transport: 'acp-stdio',
    installed: true,
    path: '/opt/homebrew/bin/codex-acp',
    installCommand: 'npm install -g @agentclientprotocol/codex-acp',
    signInCommand: 'codex login',
  },
  {
    name: 'claude',
    displayName: 'Claude Code',
    binary: 'claude',
    transport: 'cli',
    installed: true,
    path: '/usr/local/bin/claude',
    installCommand: 'curl -fsSL https://claude.ai/install.sh | bash',
    signInCommand: 'claude',
  },
  {
    name: 'agy-acp',
    displayName: 'Antigravity (subscription)',
    binary: 'agy',
    transport: 'acp-stdio',
    installed: false,
    installCommand: 'curl -fsSL antigravity.google/cli/install.sh | bash',
    signInCommand: 'agy',
  },
  {
    name: 'gemini',
    displayName: 'Gemini CLI (API key)',
    binary: 'gemini',
    transport: 'acp-stdio',
    installed: true,
    path: '/opt/homebrew/bin/gemini',
    installCommand: 'npm install -g @google/gemini-cli',
    signInCommand: 'gemini',
  },
  {
    name: 'commandcode-acp',
    displayName: 'Command Code',
    binary: 'cmd',
    transport: 'acp-stdio',
    installed: false,
    installCommand: 'npm i -g command-code@latest',
    signInCommand: 'cmd login',
  },
];

/** Fake IPC for seam 2. Keys are never stored here or rendered by the UI. */
export class FakeConnectionIPC implements ConnectionIPC {
  private state: StoredState;

  constructor() {
    this.state = this.load();
  }

  // Every fake instance shares one store, like the Go provider table does.
  // Re-reading before each call keeps a component that was mounted earlier
  // (the chat shell) from holding a stale profile list after another panel
  // (onboarding, Settings) mutates it (#139).
  private load(): StoredState {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      if (raw) return JSON.parse(raw) as StoredState;
    } catch {
      // Fall through to the baseline when the stored value is unreadable.
    }
    return baseline();
  }

  private save(): void {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(this.state));
  }

  async listProfiles(): Promise<ProviderProfile[]> {
    this.state = this.load();
    return structuredClone(this.state.profiles);
  }

  async addProfile(input: AddProfileInput): Promise<ProviderProfile> {
    this.state = this.load();
    // The key is deliberately dropped: only Go stores it in the keychain.
    const profile: ProviderProfile = {
      id: `profile-${Date.now()}`,
      kind: input.kind,
      displayName: input.displayName,
      baseUrl: input.baseUrl,
      auth: input.auth,
      headers: Object.keys(input.headers).length ? input.headers : null,
      acpAdapter: input.acpAdapter ?? '',
      acpCommand: input.acpCommand ?? '',
      acpModel: input.acpModel ?? '',
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    };
    this.state.profiles = [...this.state.profiles, profile];
    // A saved provider lists at least one model, so the chat shell's model
    // switcher is usable immediately after onboarding (#139). ACP profiles fall
    // back to the configured model or a safe "default" sentinel, never gpt-test.
    const fallbackModel =
      input.kind === 'acp' ? (input.acpModel ?? '').trim() || 'default' : 'model-default';
    this.state.models[profile.id] = [
      {
        id: fallbackModel,
        capabilities: {
          tools: 'unknown',
          vision: 'unknown',
          audioInput: 'unknown',
          videoInput: 'unknown',
          contextWindow: null,
        },
        limitedSupport: false,
      },
    ];
    this.save();
    return profile;
  }

  async deleteProfile(id: string): Promise<void> {
    this.state = this.load();
    this.state.profiles = this.state.profiles.filter((p) => p.id !== id);
    this.save();
  }

  async listModels(profileId: string): Promise<ModelInfo[]> {
    this.state = this.load();
    return structuredClone(this.state.models[profileId] ?? []);
  }

  async listACPAgentCatalog(): Promise<ACPAgent[]> {
    return structuredClone(FAKE_ACP_CATALOG);
  }

  /** Recorded launches/URLs for seam-2 tests of the guided wizard. */
  terminalLaunches: Array<{ agentName: string; action: string }> = [];
  lastExternalURL = '';

  async launchACPTerminal(agentName: string, action: string): Promise<void> {
    this.terminalLaunches.push({ agentName, action });
  }

  async openExternalURL(url: string): Promise<void> {
    this.lastExternalURL = url;
  }

  async testConnection(profileId: string): Promise<ConnectionResult> {
    if (profileId === 'profile-bad') {
      return {
        ok: false,
        code: 'unauthorized',
        message: 'The API key was rejected by Bad Key. Check the key and try again.',
      };
    }
    if (profileId === 'profile-down') {
      return {
        ok: false,
        code: 'unreachable',
        message: 'Could not reach api.down.test. Check the base URL and your network.',
      };
    }
    const profile = this.load().profiles.find((item) => item.id === profileId);
    if (profile?.kind === 'acp' && !(profile.acpCommand ?? '').trim()) {
      const entry = FAKE_ACP_CATALOG.find(
        (item) => item.name === (profile.acpAdapter ?? '').trim().toLowerCase(),
      );
      if (!entry) {
        return {
          ok: false,
          code: 'acp_unknown_adapter',
          message: `Unknown ACP adapter ${profile.acpAdapter}.`,
        };
      }
      if (!entry.installed) {
        return {
          ok: false,
          code: 'acp_binary_missing',
          message: `Binary ${entry.binary} not found.`,
        };
      }
    }
    return { ok: true, code: 'ok', message: 'Connected.' };
  }
}

/**
 * Localized text for a connection test. ACP codes map to i18n templates with
 * the binary name filled in; every other outcome keeps the Go plain-language
 * message. Sasmita never signs users in — the hint always points at the
 * agent's own terminal flow.
 */
export function connectionResultMessage(
  result: ConnectionResult,
  t: (key: StringKey) => string,
  binary = '',
): string {
  const fill = (text: string) => text.replaceAll('{binary}', binary);
  switch (result.code) {
    case 'acp_binary_missing':
      return fill(t('acpBinaryMissing'));
    case 'acp_not_ready':
      return fill(t('acpNotReady'));
    case 'acp_unknown_adapter':
      return t('acpUnknownAdapter');
    default:
      return result.message;
  }
}

export function createConnectionIPC(): ConnectionIPC {
  const params = new URLSearchParams(location.search);
  if (params.get('fake') === '1') return new FakeConnectionIPC();
  return new MyGoConnectionIPC();
}
