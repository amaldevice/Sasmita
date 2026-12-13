import { answerFromSnapshot, isActiveStatus } from './runStatus';
import type { Approval, RunEvent, RunSnapshot, SearchSource, ToolStep, UIBlock } from './types';
import { usageFromEvent, type UsageData } from './usage';
import { parseUIBlock } from './uiblocks';
import { sourcesFromOutput } from './websearch';

/**
 * The single explicit reducer for the chat run UI (#123). Every transition —
 * streaming events, approval hydration/resolution, send rollback and snapshot
 * restore — goes through `reduceRun`, so the Activity indicator, visual
 * skeleton and approval card cannot drift apart.
 *
 * This module is deliberately rune-free: it is a pure state machine whose only
 * mutable owner is the `ChatRun` class in `run.svelte.ts`.
 */

export interface ChatRunState {
  runId: string;
  answer: string;
  /** Display-only Reasoning Trace accumulated from model.reasoning_delta. */
  reasoning: string;
  /** Whether a live stream is attached. Presentation also needs an active status. */
  liveStream: boolean;
  status: string;
  seq: number;
  error: string;
  deltaCount: number;
  usage: UsageData | null;
  steps: ToolStep[];
  sources: SearchSource[];
  webSearchUnavailable: boolean;
  providerFromSearch: string;
  resultCountFromSearch: number;
  approval: Approval | null;
  blocks: UIBlock[];
  /** A visual tool was proposed but its visual has not arrived yet. */
  visualPending: boolean;
  artifactRef: string;
  artifactRejection: { ref: string; reason: string; attempts: number } | null;
  startedAt: string;
  lastEventAt: string;
  /** Mode Turn budget once run.turn_budget_reached arrives (#231/#233); 0 = none. */
  turnBudgetMaxTurns: number;
}

export type RunUIAction =
  | { type: 'setRunId'; runId: string }
  | { type: 'begin' }
  | { type: 'hydrateApproval'; approval: Approval; runId?: string }
  | { type: 'approvalResolved' }
  | { type: 'approvalResolveFailed'; approval: Approval }
  | { type: 'event'; event: RunEvent }
  | { type: 'sendFailed'; message: string }
  | { type: 'restore'; snapshot: RunSnapshot; approval?: Approval | null };

interface EventPayload {
  text?: string;
  message?: string;
  callId?: string;
  name?: string;
  risk?: string;
  input?: unknown;
  output?: string;
  summary?: string;
  artifactRef?: string;
  reason?: string;
  attempts?: number;
  egress?: string;
  maxTurns?: number;
}

function blankFields(): Omit<ChatRunState, 'runId'> {
  return {
    answer: '',
    reasoning: '',
    liveStream: false,
    status: '',
    seq: 0,
    error: '',
    deltaCount: 0,
    usage: null,
    steps: [],
    sources: [],
    webSearchUnavailable: false,
    providerFromSearch: '',
    resultCountFromSearch: 0,
    approval: null,
    blocks: [],
    visualPending: false,
    artifactRef: '',
    artifactRejection: null,
    startedAt: '',
    lastEventAt: '',
    turnBudgetMaxTurns: 0,
  };
}

export function initialRunState(): ChatRunState {
  return { runId: '', ...blankFields() };
}

/** `streaming` is presentation, not an independent flag. */
export function isStreaming(state: ChatRunState): boolean {
  return state.liveStream && isActiveStatus(state.status);
}

/** `cancelling` is derived from status for the same reason. */
export function isCancelling(state: ChatRunState): boolean {
  return state.status === 'cancelling';
}

/** One terminal-cleanup helper so every settling path clears the same flags. */
function settle(state: ChatRunState, status: string, message?: string): ChatRunState {
  return {
    ...state,
    status,
    liveStream: false,
    approval: null,
    visualPending: false,
    error: message ?? state.error,
  };
}

/** Every visual-tool result closes the skeleton, success or failure. */
function visualResult(state: ChatRunState, succeeded: boolean): ChatRunState {
  return {
    ...state,
    visualPending: false,
    approval: succeeded ? null : state.approval,
  };
}

function reduceEvent(state: ChatRunState, event: RunEvent): ChatRunState {
  // The active run's id arrives with its first event. Events from a different
  // run are stale and must never hijack the id the Stop action cancels.
  if (state.runId && event.runId && event.runId !== state.runId) return state;
  // Monotonic sequence guard: stale or duplicate events are ignored.
  if (event.seq > 0 && event.seq <= state.seq) return state;
  let next: ChatRunState = {
    ...state,
    // Only a live chat stream owns the id; report events also reach ChatRun.
    runId: state.liveStream ? event.runId || state.runId : state.runId,
    seq: event.seq,
    startedAt: state.startedAt || event.timestamp || state.startedAt,
    lastEventAt: event.timestamp || state.lastEventAt,
  };
  const payload = (event.payload as EventPayload | null) ?? {};
  switch (event.type) {
    // Leaving a waiting state retires the card: it must always agree with
    // status, even if a resolve decision never reached the shell.
    case 'run.queued':
      return { ...next, status: 'queued', approval: null };
    case 'run.preparing':
      return { ...next, status: 'preparing', approval: null };
    case 'run.started':
      return { ...next, status: 'running', approval: null };
    case 'run.cancelling':
      return { ...next, status: 'cancelling', approval: null };
    case 'tool.approval_required':
      return { ...next, status: 'awaiting_approval', approval: event.payload as Approval };
    case 'tool.proposed':
    case 'tool.executed':
    case 'tool.artifact':
    case 'tool.failed':
    case 'tool.denied': {
      const visualTool = payload.name === 'render_ui' || payload.name === 'create_artifact';
      if (visualTool) {
        if (event.type === 'tool.proposed') next = { ...next, visualPending: true };
        if (event.type === 'tool.executed' || event.type === 'tool.artifact') {
          next = visualResult(next, true);
        }
        if (event.type === 'tool.failed' || event.type === 'tool.denied') {
          next = visualResult(next, false);
        }
      }
      if ((event.type === 'tool.executed' || event.type === 'tool.denied') && next.approval) {
        next = { ...next, approval: null };
      }
      if (payload.artifactRef) next = { ...next, artifactRef: payload.artifactRef };
      if (event.type === 'tool.executed' && payload.name === 'websearch') {
        const { sources, unavailable } = sourcesFromOutput(payload.output);
        let providerFromSearch = '';
        let resultCountFromSearch = 0;
        try {
          const out = JSON.parse(typeof payload.output === 'string' ? payload.output : '{}');
          providerFromSearch = out.provider ?? '';
          resultCountFromSearch = Array.isArray(out.results) ? out.results.length : 0;
        } catch {
          providerFromSearch = '';
          resultCountFromSearch = 0;
        }
        next = {
          ...next,
          webSearchUnavailable: unavailable || next.webSearchUnavailable,
          sources: unavailable ? next.sources : sources,
          providerFromSearch,
          resultCountFromSearch,
        };
      }
      const phase = event.type.slice('tool.'.length) as ToolStep['phase'];
      const step: ToolStep = {
        callId: payload.callId ?? '',
        name: payload.name ?? '',
        phase,
        risk: payload.risk,
        provider: payload.name === 'websearch' ? next.providerFromSearch : undefined,
        resultCount: payload.name === 'websearch' ? next.resultCountFromSearch : undefined,
        egress: payload.egress,
        input:
          typeof payload.input === 'string'
            ? payload.input
            : payload.input
              ? JSON.stringify(payload.input)
              : undefined,
        output: payload.output,
        summary: payload.summary,
        artifactRef: payload.artifactRef,
        at: event.timestamp,
      };
      return { ...next, steps: [...next.steps, step] };
    }
    case 'run.turn_budget_reached':
      // Informative only (#231): the run still produces its final answer on
      // this stream; the limit is kept so the notice survives settling.
      return { ...next, turnBudgetMaxTurns: payload.maxTurns ?? next.turnBudgetMaxTurns };
    case 'run.interrupted':
      return settle(next, 'interrupted');
    case 'artifact.rejected': {
      // Keep the last valid artifact visible next to its rejection reason.
      return {
        ...next,
        visualPending: false,
        artifactRejection: {
          ref: payload.artifactRef ?? '',
          reason: payload.reason ?? '',
          attempts: payload.attempts ?? 0,
        },
        artifactRef: payload.artifactRef || next.artifactRef,
      };
    }
    case 'ui.block': {
      const block = parseUIBlock(event.payload);
      return {
        ...next,
        blocks: block ? [...next.blocks, block] : next.blocks,
        visualPending: false,
      };
    }
    case 'model.text_delta':
      return {
        ...next,
        answer: next.answer + (payload.text ?? ''),
        deltaCount: next.deltaCount + 1,
      };
    case 'model.reasoning_delta':
      // Display-only: never appended to the answer (ticket #146).
      return { ...next, reasoning: next.reasoning + (payload.text ?? '') };
    case 'model.usage': {
      const usage = usageFromEvent(event);
      if (!usage) return next;
      usage.durationMs = next.startedAt
        ? Math.max(0, Date.parse(event.timestamp) - Date.parse(next.startedAt))
        : 0;
      return { ...next, usage };
    }
    case 'run.completed':
      return settle(next, 'completed');
    case 'run.failed':
      return settle(next, 'failed', payload.message ?? 'Run stopped');
    case 'run.cancelled':
      // A user stop is not a failure: settle without an error banner.
      return settle(next, 'cancelled');
    default:
      return next;
  }
}

export function reduceRun(state: ChatRunState, action: RunUIAction): ChatRunState {
  switch (action.type) {
    case 'setRunId':
      return { ...state, runId: action.runId };
    case 'begin':
      // A new send starts with no run id; its first event adopts the new one.
      return { ...state, ...blankFields(), runId: '', status: 'queued', liveStream: true };
    case 'hydrateApproval':
      return {
        ...state,
        ...blankFields(),
        runId: action.runId ?? state.runId,
        status: 'awaiting_approval',
        liveStream: true,
        approval: action.approval,
      };
    case 'approvalResolved':
      return { ...state, approval: null };
    case 'approvalResolveFailed':
      return { ...state, status: 'awaiting_approval', liveStream: true, approval: action.approval };
    case 'event':
      return reduceEvent(state, action.event);
    case 'sendFailed':
      return { ...state, ...blankFields(), error: action.message };
    case 'restore': {
      const { snapshot } = action;
      let restored: ChatRunState = { ...state, ...blankFields(), runId: snapshot.runId };
      for (const event of snapshot.events) restored = reduceEvent(restored, event);
      const active = isActiveStatus(snapshot.status);
      return {
        ...restored,
        answer: answerFromSnapshot(snapshot),
        status: snapshot.status,
        liveStream: active,
        // Reconcile the card with the snapshot's status, not a stale local flag.
        approval: snapshot.status === 'awaiting_approval' ? (action.approval ?? null) : null,
        visualPending: active && restored.visualPending,
      };
    }
  }
}
