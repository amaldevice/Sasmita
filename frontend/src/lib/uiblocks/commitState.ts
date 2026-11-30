/**
 * Debounce state for a Tier 1 UI block (GLOSSARY.md): an inline edit is shown
 * immediately, then persisted as a small `ui.state` event. The block id is part
 * of the state so a pending patch can be cancelled when the block changes.
 */
export type CommitPhase = 'clean' | 'dirty' | 'committing' | 'saved' | 'failed';

export interface CommitState {
  blockId: string;
  phase: CommitPhase;
  patch: Record<string, unknown>;
}

export type CommitAction =
  | { type: 'EDIT'; blockId: string; patch: Record<string, unknown> }
  | { type: 'FLUSH' }
  | { type: 'SAVED' }
  | { type: 'FAILED' }
  | { type: 'RESET'; blockId: string };

export function initialCommitState(blockId: string): CommitState {
  return { blockId, phase: 'clean', patch: {} };
}

export function reduceCommit(state: CommitState, action: CommitAction): CommitState {
  switch (action.type) {
    case 'EDIT':
      return { blockId: action.blockId, phase: 'dirty', patch: action.patch };
    case 'FLUSH':
      return state.phase === 'dirty' ? { ...state, phase: 'committing' } : state;
    case 'SAVED':
      return state.phase === 'committing' ? { ...state, phase: 'saved', patch: {} } : state;
    case 'FAILED':
      return state.phase === 'committing' ? { ...state, phase: 'failed' } : state;
    case 'RESET':
      if (action.blockId === state.blockId) return state;
      return initialCommitState(action.blockId);
  }
}
