import { expect, test } from '@playwright/test';
import { canCancel, canMutate, canPause, canResume } from '../src/lib/reportPhase';

/** The report controls derive from task status plus the controller phase. Pause
 *  and Cancel act on the run, so they never depend on the phase; document
 *  mutations wait for idle (ticket #141). */
test('report controls follow task status and phase', () => {
  // ResumeGeneration accepts paused and failed only.
  expect(canResume('paused')).toBe(true);
  expect(canResume('failed')).toBe(true);
  expect(canResume('drafting')).toBe(false);
  expect(canResume('completed')).toBe(false);
  expect(canResume('cancelled')).toBe(false);
  expect(canResume('awaiting_outline')).toBe(false);

  expect(canPause('drafting')).toBe(true);
  for (const status of [
    'awaiting_outline',
    'paused',
    'completed',
    'cancelled',
    'failed',
  ] as const) {
    expect(canPause(status)).toBe(false);
  }

  expect(canCancel('drafting')).toBe(true);
  expect(canCancel('paused')).toBe(true);
  expect(canCancel('failed')).toBe(true);
  expect(canCancel('awaiting_outline')).toBe(true);
  expect(canCancel('completed')).toBe(false);
  expect(canCancel('cancelled')).toBe(false);

  // Section edits and export are only legal while nothing else mutates.
  expect(canMutate('idle')).toBe(true);
  expect(canMutate('streaming')).toBe(false);
  expect(canMutate('editing')).toBe(false);
});
