import { expect, test, type Page } from '@playwright/test';
import { initialRunState, isStreaming, reduceRun } from '../src/lib/runState';
import type { Approval, RunEvent, RunSnapshot } from '../src/lib/types';

/**
 * Ticket #123: one reducer owns every ChatRun transition. These cases pin the
 * seams that used to drift: approval hydration, visual-tool results, terminal
 * cleanup, send rollback and snapshot restore.
 */

const STAMP = '2026-11-30T10:00:00.000Z';

function event(seq: number, type: string, payload: object): RunEvent {
  return { runId: 'r1', seq, type, timestamp: STAMP, payload: { version: 1, ...payload } };
}

const approval: Approval = {
  approvalId: 'ap-1',
  runId: 'r1',
  callId: 'c1',
  toolId: 'overwrite',
  status: 'pending',
  action: 'Menimpa',
  resource: 'chart',
  impact: 'Isi lama akan diganti',
  message: 'Setuju?',
  argsHash: 'hash-args',
  policyHash: 'hash-policy',
  arguments: '{}',
};

test('hydrating a pending approval sets awaiting_approval and a live card', () => {
  const before = initialRunState();
  const hydrated = reduceRun(before, { type: 'hydrateApproval', approval, runId: 'r1' });

  expect(hydrated.status).toBe('awaiting_approval');
  expect(hydrated.approval).toEqual(approval);
  expect(hydrated.runId).toBe('r1');
  expect(isStreaming(hydrated)).toBe(true);
  expect(before.status).toBe('');
  expect(before.approval).toBeNull();
});

test('a failed or denied visual tool clears the skeleton immediately', () => {
  let state = reduceRun(initialRunState(), { type: 'begin' });
  state = reduceRun(state, {
    type: 'event',
    event: event(1, 'tool.proposed', { callId: 'c1', name: 'render_ui' }),
  });
  expect(state.visualPending).toBe(true);

  state = reduceRun(state, {
    type: 'event',
    event: event(2, 'tool.failed', { callId: 'c1', name: 'render_ui' }),
  });
  expect(state.visualPending).toBe(false);

  state = reduceRun(state, {
    type: 'event',
    event: event(3, 'tool.proposed', { callId: 'c2', name: 'create_artifact' }),
  });
  expect(state.visualPending).toBe(true);

  state = reduceRun(state, {
    type: 'event',
    event: event(4, 'tool.denied', { callId: 'c2', name: 'create_artifact' }),
  });
  expect(state.visualPending).toBe(false);
  expect(state.approval).toBeNull();
});

test('a cancelled run without a message leaves localization to the view', () => {
  let state = reduceRun(initialRunState(), { type: 'begin' });
  state = reduceRun(state, { type: 'event', event: event(9, 'run.cancelled', {}) });
  expect(state.status).toBe('cancelled');
  // The reducer stays locale-free; the shell renders the active locale's copy.
  expect(state.error).toBe('');
});

test('terminal and interrupted transitions clear streaming, card and skeleton', () => {
  let state = reduceRun(initialRunState(), { type: 'hydrateApproval', approval, runId: 'r1' });
  state = reduceRun(state, {
    type: 'event',
    event: event(1, 'tool.proposed', { callId: 'c1', name: 'render_ui' }),
  });
  state = reduceRun(state, { type: 'event', event: event(2, 'run.completed', {}) });

  expect(isStreaming(state)).toBe(false);
  expect(state.approval).toBeNull();
  expect(state.visualPending).toBe(false);

  let interrupted = reduceRun(initialRunState(), {
    type: 'hydrateApproval',
    approval,
    runId: 'r1',
  });
  interrupted = reduceRun(interrupted, { type: 'event', event: event(1, 'run.interrupted', {}) });
  expect(interrupted.status).toBe('interrupted');
  expect(interrupted.approval).toBeNull();
  expect(isStreaming(interrupted)).toBe(false);
});

test('restore keeps an active snapshot live and clears stale artifacts on a settled one', () => {
  const active: RunSnapshot = {
    runId: 'r1',
    status: 'awaiting_approval',
    answer: '',
    events: [event(1, 'run.queued', {}), event(2, 'tool.approval_required', approval)],
  };
  const live = reduceRun(initialRunState(), { type: 'restore', snapshot: active, approval });
  expect(live.status).toBe('awaiting_approval');
  expect(isStreaming(live)).toBe(true);
  expect(live.approval).toEqual(approval);
  expect(live.visualPending).toBe(false);

  const settled: RunSnapshot = {
    runId: 'r1',
    status: 'completed',
    answer: 'Selesai.',
    events: [event(1, 'tool.proposed', { callId: 'c1', name: 'render_ui' })],
  };
  const done = reduceRun(initialRunState(), { type: 'restore', snapshot: settled, approval });
  expect(done.status).toBe('completed');
  expect(isStreaming(done)).toBe(false);
  expect(done.approval).toBeNull();
  expect(done.visualPending).toBe(false);
  expect(done.answer).toBe('Selesai.');
});

/** Ticket #146: reasoning deltas accumulate in their own field, never the answer. */
test('reasoning deltas accumulate separately from the answer', () => {
  let state = reduceRun(initialRunState(), {
    type: 'event',
    event: event(1, 'model.reasoning_delta', { text: 'hmm ' }),
  });
  state = reduceRun(state, {
    type: 'event',
    event: event(2, 'model.reasoning_delta', { text: 'ok' }),
  });
  state = reduceRun(state, {
    type: 'event',
    event: event(3, 'model.text_delta', { text: 'Jawaban.' }),
  });
  expect(state.reasoning).toBe('hmm ok');
  expect(state.answer).toBe('Jawaban.');
});

test('a rejected send rolls back to idle and keeps the error copy', () => {
  let state = reduceRun(initialRunState(), { type: 'begin' });
  state = reduceRun(state, {
    type: 'event',
    event: event(1, 'tool.proposed', { callId: 'c1', name: 'render_ui' }),
  });
  state = reduceRun(state, { type: 'sendFailed', message: 'audio_too_large' });

  expect(state.status).toBe('');
  expect(isStreaming(state)).toBe(false);
  expect(state.visualPending).toBe(false);
  expect(state.approval).toBeNull();
  expect(state.error).toBe('audio_too_large');
});

/** #233/#231: run.turn_budget_reached is informative state, not a settle. */
test('turn budget event records the limit and survives settle and restore', () => {
  let state = reduceRun(initialRunState(), { type: 'begin' });
  state = reduceRun(state, {
    type: 'event',
    event: event(1, 'run.turn_budget_reached', { maxTurns: 12 }),
  });
  expect(state.turnBudgetMaxTurns).toBe(12);
  expect(isStreaming(state)).toBe(true);

  state = reduceRun(state, {
    type: 'event',
    event: event(2, 'model.text_delta', { text: 'Jawaban akhir.' }),
  });
  state = reduceRun(state, { type: 'event', event: event(3, 'run.completed', {}) });
  expect(isStreaming(state)).toBe(false);
  expect(state.visualPending).toBe(false);
  expect(state.turnBudgetMaxTurns).toBe(12);

  // Reconnect replay of the same stream keeps the budget notice (the
  // seq guard drops duplicates, so a late re-delivery cannot clear it).
  const restored = reduceRun(initialRunState(), {
    type: 'restore',
    snapshot: {
      runId: 'r1',
      status: 'completed',
      answer: 'Jawaban akhir.',
      events: [
        event(1, 'run.turn_budget_reached', { maxTurns: 12 }),
        event(2, 'model.text_delta', { text: 'Jawaban akhir.' }),
        event(3, 'run.completed', {}),
      ],
    },
  });
  expect(restored.turnBudgetMaxTurns).toBe(12);
  expect(isStreaming(restored)).toBe(false);
  const late = reduceRun(restored, {
    type: 'event',
    event: {
      runId: 'r1',
      seq: 2,
      type: 'model.text_delta',
      timestamp: STAMP,
      payload: { version: 1, text: 'stale' },
    },
  });
  expect(late.answer).toBe('Jawaban akhir.');
});

test('stale events cannot overwrite a newer state', () => {
  let state = reduceRun(initialRunState(), { type: 'begin' });
  state = reduceRun(state, { type: 'event', event: event(3, 'run.started', {}) });
  state = reduceRun(state, { type: 'event', event: event(2, 'run.failed', { message: 'stale' }) });
  expect(state.status).toBe('running');
});

async function seedFakeState(
  page: Page,
  snapshotStatus: string,
  snapshotEvents: RunEvent[],
): Promise<void> {
  const stamp = STAMP;
  const conversation = {
    id: 'conv-a',
    projectId: 'p1',
    title: 'Persetujuan',
    activeModeId: 'chat',
    createdAt: stamp,
    updatedAt: stamp,
  };
  const card = {
    approvalId: 'ap-1',
    runId: 'r1',
    callId: 'c1',
    toolId: 'overwrite',
    status: 'pending',
    action: 'Menimpa',
    resource: 'chart',
    impact: 'Isi lama akan diganti',
    message: 'Setuju?',
    argsHash: 'hash-args',
    policyHash: 'hash-policy',
    arguments: '{}',
  };
  await page.addInitScript(
    (seed) => {
      localStorage.setItem(
        'sasmita.fake.v1',
        JSON.stringify({
          conversations: [seed.conversation],
          details: { 'conv-a': { conversation: seed.conversation, messages: [] } },
          snapshots: {
            r1: {
              runId: 'r1',
              status: seed.snapshotStatus,
              answer: '',
              events: seed.snapshotEvents,
            },
          },
          runs: [
            { runId: 'r1', conversationId: 'conv-a', status: seed.snapshotStatus, answer: '' },
          ],
          projects: [
            { id: 'p1', name: 'Work', rootUri: '', createdAt: seed.stamp, updatedAt: seed.stamp },
          ],
          approvals: {
            'ap-1': { runId: 'r1', conversationId: 'conv-a', decision: null, card: seed.card },
          },
          generations: [],
          reportExports: [],
          conversationExports: [],
          data: { usage: { bytes: 0 }, lastBackup: null, lastRestore: null },
        }),
      );
    },
    { conversation, card, snapshotStatus, snapshotEvents, stamp },
  );
}

test('startup hydration shows both the approval card and the awaiting status', async ({ page }) => {
  await seedFakeState(page, 'awaiting_approval', [
    event(1, 'run.queued', {}),
    event(2, 'tool.approval_required', approval),
  ]);
  await page.goto('/?fake=1');

  await expect(page.getByTestId('approval-card')).toBeVisible();
  await expect(page.getByTestId('run-status')).toBeVisible();
  await expect(page.getByTestId('activity-line')).toContainText('Menunggu persetujuan');
  await expect(page.getByTestId('send-button')).toHaveAttribute('aria-label', 'Hentikan');
});

/**
 * Startup reconnect goes through the same restore path the shell event uses,
 * but it must be driven by the persisted run record instead of a dispatched
 * event: a reload with an active run rebuilds the live UI from its snapshot.
 */
test('startup restores an active run from its snapshot without stale artifacts', async ({
  page,
}) => {
  await seedFakeState(page, 'awaiting_approval', [
    event(1, 'run.queued', {}),
    event(2, 'model.text_delta', { text: 'Sebagian jawaban' }),
    event(3, 'tool.proposed', { callId: 'c1', name: 'render_ui' }),
    event(4, 'tool.executed', { callId: 'c1', name: 'render_ui', output: '{}' }),
    event(5, 'tool.approval_required', approval),
  ]);
  await page.goto('/?fake=1');

  await expect(page.getByTestId('approval-card')).toBeVisible();
  await expect(page.getByTestId('approval-action')).toHaveText('Menimpa');
  await expect(page.getByTestId('run-status')).toBeVisible();
  await expect(page.getByTestId('activity-line')).toContainText('Menunggu persetujuan');
  // These come from the snapshot replay, not from hydrateApproval alone.
  await expect(page.getByTestId('streaming-answer')).toContainText('Sebagian jawaban');
  await expect(page.getByTestId('timeline-toggle')).toBeVisible();
  await expect(page.getByTestId('visual-skeleton')).toHaveCount(0);
  await expect(page.getByTestId('send-button')).toHaveAttribute('aria-label', 'Hentikan');
});

test('resolving a hydrated card on an interrupted run follows the new attempt stream (#230)', async ({
  page,
}) => {
  await seedFakeState(page, 'interrupted', [
    event(1, 'run.queued', {}),
    event(2, 'tool.approval_required', approval),
    event(3, 'run.interrupted', {}),
  ]);
  await page.goto('/?fake=1');

  await expect(page.getByTestId('approval-card')).toBeVisible();
  await page.getByTestId('approve-once').click();

  // #230 preserved by #233: the decision auto-resumes on a new attempt and
  // the UI follows that stream to its answer — no Continue detour, and the
  // terminal state clears streaming/skeleton.
  await expect(page.getByTestId('approval-card')).toHaveCount(0);
  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(
    'A context note is information that changed since the previous note.',
  );
  await expect(page.getByTestId('run-status')).toHaveCount(0);
  await expect(page.getByTestId('activity-spinner')).toHaveCount(0);
  await expect(page.getByTestId('visual-skeleton')).toHaveCount(0);
  await expect(page.getByTestId('interrupted-run')).toHaveCount(0);
});

test('a failed visual tool drops the skeleton before the streamed answer arrives', async ({
  page,
}) => {
  await page.goto('/?fake=1&visualfail=1&step=200');
  await page.evaluate(() => {
    const marks: string[] = [];
    (window as unknown as Record<string, unknown>).__marks = marks;
    const observer = new MutationObserver(() => {
      if (document.querySelector('[data-testid="visual-skeleton"]') && !marks.includes('skeleton'))
        marks.push('skeleton');
      if (
        marks.includes('skeleton') &&
        !document.querySelector('[data-testid="visual-skeleton"]') &&
        !marks.includes('cleared')
      )
        marks.push('cleared');
      if (document.querySelector('[data-testid="streaming-answer"]') && !marks.includes('answer'))
        marks.push('answer');
    });
    observer.observe(document.body, { childList: true, subtree: true });
  });

  await page.getByTestId('composer-input').fill('Gagal visual');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toContainText('Visual gagal dipasang.');

  const marks = await page.evaluate(() => (window as unknown as { __marks: string[] }).__marks);
  expect(marks).toEqual(['skeleton', 'cleared', 'answer']);
});

/** Seed a stored snapshot plus a pending card, then ask the app to restore it. */
async function reconnect(page: Page, snapshot: RunSnapshot): Promise<void> {
  await page.addInitScript((snap) => {
    const stamp = '2026-11-30T10:00:00.000Z';
    const conversation = {
      id: 'conv-a',
      projectId: 'p1',
      title: 'Persetujuan',
      activeModeId: 'chat',
      createdAt: stamp,
      updatedAt: stamp,
    };
    const card = {
      approvalId: 'ap-1',
      runId: 'r1',
      callId: 'c1',
      toolId: 'overwrite',
      status: 'pending',
      action: 'Menimpa',
      resource: 'chart',
      impact: 'Isi lama akan diganti',
      message: 'Setuju?',
      argsHash: 'hash-args',
      policyHash: 'hash-policy',
      arguments: '{}',
    };
    localStorage.setItem(
      'sasmita.fake.v1',
      JSON.stringify({
        conversations: [conversation],
        details: { 'conv-a': { conversation, messages: [] } },
        snapshots: { [snap.runId]: snap },
        // No run records: startup recovery must not rewrite the seeded snapshot.
        runs: [],
        projects: [{ id: 'p1', name: 'Work', rootUri: '', createdAt: stamp, updatedAt: stamp }],
        approvals: { 'ap-1': { runId: 'r1', conversationId: 'conv-a', decision: null, card } },
        generations: [],
        reportExports: [],
        conversationExports: [],
        data: { usage: { bytes: 0 }, lastBackup: null, lastRestore: null },
      }),
    );
  }, snapshot);
  await page.goto('/?fake=1');
  await expect(page.getByTestId('approval-card')).toBeVisible();
  await page.evaluate((id) => {
    window.dispatchEvent(new CustomEvent('sasmita:restore-run', { detail: id }));
  }, snapshot.runId);
}

test('reconnecting to an active snapshot keeps the live activity presentation', async ({
  page,
}) => {
  await reconnect(page, {
    runId: 'r1',
    status: 'running',
    answer: '',
    events: [event(1, 'run.queued', {}), event(2, 'run.started', {})],
  });

  await expect(page.getByTestId('run-status')).toBeVisible();
  await expect(page.getByTestId('activity-spinner')).toBeVisible();
  await expect(page.getByTestId('approval-card')).toHaveCount(0);
});

test('reconnecting to a settled snapshot clears a stale approval card', async ({ page }) => {
  await reconnect(page, {
    runId: 'r1',
    status: 'completed',
    answer: 'Selesai.',
    events: [event(1, 'run.completed', {})],
  });

  await expect(page.getByTestId('approval-card')).toHaveCount(0);
  await expect(page.getByTestId('run-status')).toHaveCount(0);
  await expect(page.getByTestId('visual-skeleton')).toHaveCount(0);
});

test('a refused send leaves no run UI and keeps the composer usable', async ({ page }) => {
  await page.addInitScript(() => {
    const stamp = '2026-11-29T00:00:00.000Z';
    localStorage.setItem(
      'sasmita.connections.v1',
      JSON.stringify({
        profiles: [
          {
            id: 'profile-ok',
            kind: 'openai-compatible',
            displayName: 'Gate provider',
            baseUrl: 'https://gate.test/v1',
            auth: '',
            headers: null,
            createdAt: stamp,
            updatedAt: stamp,
          },
        ],
        models: {
          'profile-ok': [
            {
              id: 'model-no-audio',
              capabilities: {
                tools: 'supported',
                vision: 'supported',
                audioInput: 'unsupported',
                videoInput: 'unknown',
                contextWindow: null,
              },
              limitedSupport: false,
            },
          ],
        },
      }),
    );
  });
  await page.goto('/?fake=1&audio=1');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('Ringkas rekaman ini');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('send-refusal')).toBeVisible();
  await expect(page.getByTestId('run-status')).toHaveCount(0);
  await expect(page.getByTestId('streaming-answer')).toHaveCount(0);
  await expect(page.getByTestId('send-button')).toHaveAttribute('aria-label', 'Kirim');
});
