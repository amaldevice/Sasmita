import { bind, isMyGo } from 'mygo-runtime';
import type { Locale } from './i18n.svelte';
import type { IPC } from './ipc';

/** A working environment, not a model choice (GLOSSARY.md). */
export interface Mode {
  id: string;
  name: string;
  instructions: string;
  toolsetIds: string[];
  skillIds: string[];
  workspace: string;
  permissionProfile: string;
  contextPolicy: string;
  maxTurns: number;
  available: boolean;
  phase: number;
  /** Built-in Modes are read-only; user Modes are editable in Settings. */
  builtIn: boolean;
}

/** User-editable fields. Tool IDs are references to built-in or MCP tools. */
export interface ModeInput {
  name: string;
  instructions: string;
  toolIds: string[];
  skillIds: string[];
  workspace: string;
  permissionProfile: string;
  contextPolicy: string;
  maxTurns: number;
}

export interface SwitchEstimate {
  estimatedTokens: number;
  warn: boolean;
  estimated: boolean;
}

export interface SwitchEstimateRequest {
  conversationId: string;
  modelRef: string;
  modeId: string;
}

export interface ModeIPC {
  listModes(): Promise<Mode[]>;
  estimateSwitch(req: SwitchEstimateRequest): Promise<SwitchEstimate>;
  createMode(input: ModeInput): Promise<Mode>;
  updateMode(id: string, input: ModeInput): Promise<Mode>;
  duplicateMode(id: string): Promise<Mode>;
  deleteMode(id: string): Promise<void>;
}

/** Matches modes.RereadWarningTokens (TAD §9.3). */
export const REREAD_WARNING_TOKENS = 4000;

import modeFixture from '../fixtures/modes.json';

/**
 * Deliberate seam-2 fake: Playwright has no Go process. It reads the same JSON
 * fixture as internal/modes/catalog_parity_test.go, so drift fails that test.
 * A model is selected per run, not as part of a Mode.
 */
export const BUILT_IN_MODES: Mode[] = modeFixture as Mode[];

/** Tool IDs a user Mode may name explicitly (plus discovered MCP tools). */
export const BUILT_IN_TOOL_IDS: string[] = [
  'calculator',
  'search',
  'find_tools',
  'read_project_file',
  'read_document',
  'query_table',
  'render_ui',
  'load_skill',
  'create_artifact',
  'edit_artifact',
  'rewrite_artifact',
  'write_artifact',
  'shell',
  'run_script',
];

/** One ID per line or comma; sorted and deduplicated like the Go repository. */
export function parseToolIds(text: string): string[] {
  return [
    ...new Set(
      text
        .split(/[\n,]/)
        .map((id) => id.trim())
        .filter(Boolean),
    ),
  ].sort();
}

export function emptyModeInput(): ModeInput {
  return {
    name: '',
    instructions: '',
    toolIds: [],
    skillIds: [],
    workspace: 'none',
    permissionProfile: 'read-only',
    contextPolicy: 'full-history',
    maxTurns: 8,
  };
}

export function modeInputOf(mode: Mode): ModeInput {
  return {
    name: mode.name,
    instructions: mode.instructions,
    toolIds: [...mode.toolsetIds],
    skillIds: [...mode.skillIds],
    workspace: mode.workspace,
    permissionProfile: mode.permissionProfile,
    contextPolicy: mode.contextPolicy,
    maxTurns: mode.maxTurns || 8,
  };
}

const labels: Record<string, { id: string; en: string }> = {
  chat: { id: 'Chat', en: 'Chat' },
  riset: { id: 'Riset', en: 'Research' },
  penulisan: { id: 'Penulisan', en: 'Writing' },
  'analis-data': { id: 'Analis Data', en: 'Data analyst' },
  coding: { id: 'Coding', en: 'Coding' },
};

export function modeLabel(mode: Mode | undefined, locale: Locale): string {
  if (!mode) return 'Chat';
  return labels[mode.id]?.[locale] ?? mode.name;
}

// Generated mygo.ts is refreshed by `mygo generate`; these local bindings use
// the same typed bridge for commands added after generation (ticket #83).
const bindings = {
  listModes: bind<[], Mode[]>('shellService.ListModes', () => []),
  estimateSwitch: bind<[SwitchEstimateRequest], SwitchEstimate>(
    'shellService.EstimateSwitch',
    (req) => [req],
  ),
  createMode: bind<[ModeInput], Mode>('shellService.CreateUserMode', (input) => [input]),
  updateMode: bind<[string, ModeInput], Mode>('shellService.UpdateUserMode', (id, input) => [
    id,
    input,
  ]),
  duplicateMode: bind<[string], Mode>('shellService.DuplicateUserMode', (id) => [id]),
  deleteMode: bind<[string], void>('shellService.DeleteUserMode', (id) => [id]),
};

class MyGoModeIPC implements ModeIPC {
  listModes(): Promise<Mode[]> {
    return bindings.listModes();
  }

  estimateSwitch(req: SwitchEstimateRequest): Promise<SwitchEstimate> {
    return bindings.estimateSwitch(req);
  }

  createMode(input: ModeInput): Promise<Mode> {
    return bindings.createMode(input);
  }

  updateMode(id: string, input: ModeInput): Promise<Mode> {
    return bindings.updateMode(id, input);
  }

  duplicateMode(id: string): Promise<Mode> {
    return bindings.duplicateMode(id);
  }

  deleteMode(id: string): Promise<void> {
    return bindings.deleteMode(id);
  }
}

/** Conservative estimate matching modes.EstimateSwitch for seam 2. */
function estimateHistory(messages: { text: string }[]): SwitchEstimate {
  const chars = messages.reduce((sum, message) => sum + message.text.length + 16, 0);
  const estimatedTokens = Math.ceil(chars / 4);
  return { estimatedTokens, warn: estimatedTokens > REREAD_WARNING_TOKENS, estimated: true };
}

const MODES_STORAGE_KEY = 'sasmita.modes.v1';

interface StoredModes {
  modes: Mode[];
}

/** Fake IPC replays the same preflight through the conversation it already holds. */
class FakeModeIPC implements ModeIPC {
  constructor(private readonly ipc: IPC) {}

  private stored(): Mode[] {
    try {
      const raw = localStorage.getItem(MODES_STORAGE_KEY);
      const parsed = raw ? (JSON.parse(raw) as Partial<StoredModes>) : null;
      return (parsed?.modes ?? [])
        .filter((mode) => !mode.builtIn)
        .map((mode) => ({ ...mode, available: true, builtIn: false }));
    } catch {
      return [];
    }
  }

  private save(modes: Mode[]): void {
    localStorage.setItem(MODES_STORAGE_KEY, JSON.stringify({ modes } satisfies StoredModes));
  }

  private requireUser(id: string): Mode[] {
    const all = this.stored();
    if (!all.some((mode) => mode.id === id)) throw new Error(`Mode ${id} not found`);
    return all;
  }

  async listModes(): Promise<Mode[]> {
    return [...structuredClone(BUILT_IN_MODES), ...this.stored()];
  }

  async estimateSwitch(req: SwitchEstimateRequest): Promise<SwitchEstimate> {
    // Test-only failure seam: `?estimate=error` (or the runtime flag) lets the
    // switch reducer's error and retry transitions be exercised in the browser.
    const override = (window as unknown as { __estimateError?: boolean }).__estimateError;
    const fail =
      override === undefined
        ? new URLSearchParams(location.search).get('estimate') === 'error'
        : override;
    if (fail) throw new Error('estimate failed');
    const detail = await this.ipc.getConversation(req.conversationId);
    return estimateHistory(detail.messages);
  }

  async createMode(input: ModeInput): Promise<Mode> {
    const name = input.name.trim();
    if (!name) throw new Error('mode name is required');
    if (
      BUILT_IN_MODES.some(
        (mode) => mode.name.toLowerCase() === name.toLowerCase() || mode.id === name.toLowerCase(),
      )
    ) {
      throw new Error('built-in Mode is read-only');
    }
    const mode: Mode = {
      id: `mode-${Date.now()}-${this.stored().length + 1}`,
      name,
      instructions: input.instructions.trim(),
      toolsetIds: parseToolIds(input.toolIds.join('\n')),
      skillIds: [...input.skillIds],
      workspace: input.workspace || 'none',
      permissionProfile: input.permissionProfile || 'read-only',
      contextPolicy: input.contextPolicy || 'full-history',
      maxTurns: input.maxTurns || 8,
      available: true,
      phase: 0,
      builtIn: false,
    };
    const all = this.stored();
    all.push(mode);
    this.save(all);
    return structuredClone(mode);
  }

  async updateMode(id: string, input: ModeInput): Promise<Mode> {
    const all = this.requireUser(id);
    const name = input.name.trim();
    if (!name) throw new Error('mode name is required');
    const updated: Mode = {
      ...all.find((mode) => mode.id === id)!,
      name,
      instructions: input.instructions.trim(),
      toolsetIds: parseToolIds(input.toolIds.join('\n')),
      skillIds: [...input.skillIds],
      workspace: input.workspace || 'none',
      permissionProfile: input.permissionProfile || 'read-only',
      contextPolicy: input.contextPolicy || 'full-history',
      maxTurns: input.maxTurns || 8,
    };
    this.save(all.map((mode) => (mode.id === id ? updated : mode)));
    return structuredClone(updated);
  }

  async duplicateMode(id: string): Promise<Mode> {
    const all = this.requireUser(id);
    const source = all.find((mode) => mode.id === id)!;
    const copy: Mode = {
      ...structuredClone(source),
      id: `mode-${Date.now()}-${all.length + 1}`,
      name: `${source.name} copy`,
    };
    all.push(copy);
    this.save(all);
    return structuredClone(copy);
  }

  async deleteMode(id: string): Promise<void> {
    this.requireUser(id);
    this.save(this.stored().filter((mode) => mode.id !== id));
  }
}

export function createModeIPC(ipc: IPC): ModeIPC {
  const params = new URLSearchParams(location.search);
  if (params.get('fake') === '1' || !isMyGo()) return new FakeModeIPC(ipc);
  return new MyGoModeIPC();
}
