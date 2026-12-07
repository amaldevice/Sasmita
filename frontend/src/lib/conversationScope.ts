import { initialRunState, reduceRun, type ChatRunState, type RunUIAction } from './runState';
import { initialSendState, reduceSend, type SendAction, type SendState } from './sendState';

/**
 * Conversation-scoped projections of the run UI (#147). The reducers here stay
 * rune-free: `ChatRuns` in `run.svelte.ts` and `App.svelte` own the one `$state`
 * copy, and every write names the conversation it belongs to. Switching chats
 * therefore swaps the projection instead of sharing "the current run".
 */

export type RunStates = Record<string, ChatRunState>;
export type SendStates = Record<string, SendState>;

/** A conversation with no run UI yet may be hydrated from persistence. */
export function isBlankRun(state: ChatRunState): boolean {
  return (
    !state.runId &&
    !state.answer &&
    !state.liveStream &&
    !state.approval &&
    !state.error &&
    state.steps.length === 0 &&
    state.blocks.length === 0 &&
    state.sources.length === 0
  );
}

export function runStateFor(states: RunStates, conversationId: string): ChatRunState {
  return states[conversationId] ?? initialRunState();
}

/** Record one conversation's run UI, leaving every other conversation intact. */
export function writeRun(
  states: RunStates,
  conversationId: string,
  next: ChatRunState,
): RunStates {
  if (next === runStateFor(states, conversationId)) return states;
  return { ...states, [conversationId]: next };
}

/** Reduce one run action into the conversation it names, leaving others intact. */
export function reduceScopedRun(
  states: RunStates,
  conversationId: string,
  action: RunUIAction,
): RunStates {
  return writeRun(states, conversationId, reduceRun(runStateFor(states, conversationId), action));
}

export function sendStateFor(states: SendStates, conversationId: string): SendState {
  return states[conversationId] ?? initialSendState(conversationId);
}

/** Route a lifecycle action to the conversation it names. */
export function reduceScopedSend(states: SendStates, action: SendAction): SendStates {
  const current = sendStateFor(states, action.conversationId);
  const next = reduceSend(current, action);
  if (next === current) return states;
  return { ...states, [action.conversationId]: next };
}

export interface SourcePanel {
  open: boolean;
  highlight: number;
}

/** Open/closed and citation highlight per assistant answer or run. */
export type SourcePanels = Record<string, SourcePanel>;

export type SourcePanelAction =
  | { type: 'toggle'; key: string }
  | { type: 'cite'; key: string; n: number };

export function reduceSourcePanels(panels: SourcePanels, action: SourcePanelAction): SourcePanels {
  const current = panels[action.key] ?? { open: false, highlight: 0 };
  switch (action.type) {
    case 'toggle':
      return { ...panels, [action.key]: { ...current, open: !current.open } };
    case 'cite':
      return { ...panels, [action.key]: { open: true, highlight: action.n } };
  }
}
