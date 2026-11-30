import type { RunEvent, RunSnapshot } from './types';

/**
 * Pure run-status predicates shared by the activity view and the ChatRun
 * reducer. Kept free of i18n/runes so the reducer can be reduced in isolation.
 */

/** TAD §8.3 states that still represent in-flight work. */
export const ACTIVE_STATUSES = [
  'queued',
  'preparing',
  'running',
  'awaiting_approval',
  'awaiting_user',
  'paused',
  'cancelling',
] as const;

/** Terminal TAD states plus the recovery state need no further UI activity. */
export const SETTLED_STATUSES = ['completed', 'failed', 'cancelled', 'interrupted'] as const;

export function isActiveStatus(status: string): boolean {
  return (ACTIVE_STATUSES as readonly string[]).includes(status);
}

/** Rebuild the UI-visible answer from persisted deltas after reconnect. */
export function answerFromSnapshot(snapshot: RunSnapshot): string {
  if (snapshot.answer) return snapshot.answer;
  let answer = '';
  for (const event of snapshot.events) {
    if (event.type !== 'model.text_delta') continue;
    const payload = event.payload as { text?: string } | null;
    answer += payload?.text ?? '';
  }
  return answer;
}
