import type { GenerationStatus } from './types';

/** What the report controller is doing right now: nothing, a synchronous
 *  section/task edit (or export), or a background streaming run. Pause and
 *  Cancel act on the run, so they stay usable while it streams; section edits
 *  and export mutate the document, so they only run from `idle`. */
export type ReportPhase = 'idle' | 'streaming' | 'editing';

/** ResumeGeneration accepts only a paused or failed task. A drafting task is
 *  already running; completed and cancelled tasks are terminal. */
export function canResume(status: GenerationStatus): boolean {
  return status === 'paused' || status === 'failed';
}

/** PauseGeneration settles a live drafting run; nothing else can be paused. */
export function canPause(status: GenerationStatus): boolean {
  return status === 'drafting';
}

/** CancelGeneration ends any task that has not already settled. */
export function canCancel(status: GenerationStatus): boolean {
  return status !== 'cancelled' && status !== 'completed';
}

/** Section edits and export conflict with a streaming run and with each other. */
export function canMutate(phase: ReportPhase): boolean {
  return phase === 'idle';
}
