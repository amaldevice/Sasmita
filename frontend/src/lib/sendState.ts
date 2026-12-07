/**
 * The single explicit reducer for one send-and-settle lifecycle (#145).
 *
 * `idle -> submitting -> streaming -> reloading -> settled` is the only path a
 * turn may take, so the live `ChatRun`, its run id, the optimistic user turn
 * and the canonical reload cannot contradict each other or depend on `$effect`
 * timing. Like `runState.ts` and `shellState.ts` this module is rune-free: the
 * app owns the one `$state` copy and every write goes through `reduceSend`.
 *
 * Every action names the conversation the attempt belongs to, so #147 can hold
 * one lifecycle per chat instead of sharing "the current chat".
 */
export type SendPhase = 'idle' | 'submitting' | 'streaming' | 'reloading' | 'settled';

export interface SendState {
  conversationId: string;
  phase: SendPhase;
  /** Adopted from the first streamed event, exactly like `ChatRun.runId` (#134). */
  runId: string;
  /** The optimistic user turn this attempt inserted, or '' when there is none. */
  optimisticMessageId: string;
  error: string;
}

export type SendAction =
  | { type: 'submit'; conversationId: string; optimisticMessageId: string }
  | { type: 'streamStarted'; conversationId: string; runId: string }
  | { type: 'terminal'; conversationId: string }
  | { type: 'canonicalLoaded'; conversationId: string }
  | { type: 'refused'; conversationId: string; message: string }
  | { type: 'restored'; conversationId: string; runId: string; active: boolean }
  | { type: 'reset'; conversationId: string };

export function initialSendState(conversationId = ''): SendState {
  return { conversationId, phase: 'idle', runId: '', optimisticMessageId: '', error: '' };
}

/** The streamed answer stays on screen while the run settles and history loads. */
export function keepsStreamedAnswer(state: SendState): boolean {
  return state.phase === 'streaming' || state.phase === 'reloading';
}

/** Sending is refused while an attempt is in flight or its history is loading. */
export function isSendBusy(state: SendState): boolean {
  return state.phase === 'submitting' || state.phase === 'streaming' || state.phase === 'reloading';
}

/** An action for another conversation must never move this lifecycle. */
function foreign(state: SendState, conversationId: string): boolean {
  return state.conversationId !== '' && conversationId !== state.conversationId;
}

export function reduceSend(state: SendState, action: SendAction): SendState {
  switch (action.type) {
    case 'submit':
      return {
        ...initialSendState(action.conversationId),
        phase: 'submitting',
        optimisticMessageId: action.optimisticMessageId,
      };
    case 'streamStarted':
      // Only the attempt's first event adopts the id the Stop action cancels.
      if (foreign(state, action.conversationId) || state.phase !== 'submitting') return state;
      return { ...state, phase: 'streaming', runId: action.runId || state.runId };
    case 'terminal':
      // Idempotent: a second terminal event must not start a second reload.
      if (foreign(state, action.conversationId)) return state;
      if (state.phase !== 'submitting' && state.phase !== 'streaming') return state;
      return { ...state, phase: 'reloading' };
    case 'canonicalLoaded':
      // A reload that outlived its attempt cannot settle a newer one.
      if (foreign(state, action.conversationId) || state.phase !== 'reloading') return state;
      return { ...state, phase: 'settled', optimisticMessageId: '' };
    case 'refused':
      // A refused send leaves no run and no optimistic turn behind.
      if (foreign(state, action.conversationId) || state.phase !== 'submitting') return state;
      return { ...initialSendState(action.conversationId), error: action.message };
    case 'restored':
      if (foreign(state, action.conversationId)) return state;
      return {
        ...state,
        runId: action.runId,
        phase: action.active ? 'streaming' : 'reloading',
        optimisticMessageId: '',
      };
    case 'reset':
      return initialSendState(action.conversationId);
  }
}

/** Rollback removes only the optimistic turn this attempt created. */
export function rollbackOptimistic<T extends { id: string }>(
  messages: T[],
  optimisticMessageId: string,
): T[] {
  if (!optimisticMessageId) return messages;
  return messages.filter((message) => message.id !== optimisticMessageId);
}
