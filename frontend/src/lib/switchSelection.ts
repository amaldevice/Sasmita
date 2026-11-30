/**
 * The Mode/model switch confirmation as an explicit phase machine (#128).
 * A Mode is a working environment, not a model choice (GLOSSARY.md); the shell
 * owns the resulting `modeId`/`modelId`, this reducer owns only the transition.
 * A monotonic request id makes rapid clicks and estimate failures harmless.
 */
export type SwitchChoice = 'mode' | 'model';
export type SwitchPhase =
  | 'idle'
  | 'menu'
  | 'estimating'
  | 'awaiting-confirm'
  | 'applying'
  | 'error';

export interface SwitchState {
  phase: SwitchPhase;
  kind: SwitchChoice | null;
  value: string;
  tokens: number;
  requestId: number;
  error: string;
}

export type SwitchAction =
  | { type: 'TOGGLE'; kind: SwitchChoice }
  | { type: 'CHOOSE'; kind: SwitchChoice; value: string }
  | { type: 'ESTIMATED'; requestId: number; warn: boolean; tokens: number }
  | { type: 'ESTIMATE_FAILED'; requestId: number; message: string }
  | { type: 'CONFIRM' }
  | { type: 'APPLIED' }
  | { type: 'CANCEL' }
  | { type: 'DISMISS' };

export function initialSwitchState(): SwitchState {
  return { phase: 'idle', kind: null, value: '', tokens: 0, requestId: 0, error: '' };
}

export function isSwitchBusy(state: SwitchState): boolean {
  return state.phase === 'estimating' || state.phase === 'applying';
}

function idle(state: SwitchState): SwitchState {
  return {
    phase: 'idle',
    kind: null,
    value: '',
    tokens: 0,
    // Invalidate any estimate still in flight when the user walks away.
    requestId: state.requestId + 1,
    error: '',
  };
}

export function reduceSwitch(state: SwitchState, action: SwitchAction): SwitchState {
  switch (action.type) {
    case 'TOGGLE':
      if (state.phase === 'applying') return state;
      if (state.phase === 'menu' && state.kind === action.kind) return idle(state);
      return {
        ...state,
        phase: 'menu',
        kind: action.kind,
        value: '',
        tokens: 0,
        error: '',
        requestId: state.requestId + 1,
      };
    case 'CHOOSE':
      // A newer choice supersedes an older estimate instead of being blocked.
      if (state.phase === 'applying') return state;
      return {
        ...state,
        phase: 'estimating',
        kind: action.kind,
        value: action.value,
        tokens: 0,
        error: '',
        requestId: state.requestId + 1,
      };
    case 'ESTIMATED':
      if (action.requestId !== state.requestId || state.phase !== 'estimating') return state;
      return {
        ...state,
        phase: action.warn ? 'awaiting-confirm' : 'applying',
        tokens: action.tokens,
      };
    case 'ESTIMATE_FAILED':
      if (action.requestId !== state.requestId || state.phase !== 'estimating') return state;
      return { ...state, phase: 'error', error: action.message };
    case 'CONFIRM':
      // Only the first click may apply; the phase flips before the callback.
      if (state.phase !== 'awaiting-confirm') return state;
      return { ...state, phase: 'applying' };
    case 'APPLIED':
      if (state.phase !== 'applying') return state;
      return idle(state);
    case 'CANCEL':
    case 'DISMISS':
      if (state.phase === 'applying') return state;
      return idle(state);
  }
}
