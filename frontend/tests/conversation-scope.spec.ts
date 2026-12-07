import { expect, test, type Page } from '@playwright/test';
import {
  isBlankRun,
  reduceScopedRun,
  reduceScopedSend,
  reduceSourcePanels,
  runStateFor,
  sendStateFor,
  type RunStates,
  type SendStates,
  type SourcePanels,
} from '../src/lib/conversationScope';
import { initialRunState } from '../src/lib/runState';
import { initialSendState } from '../src/lib/sendState';
import type { RunEvent } from '../src/lib/types';

/**
 * Ticket #147: run UI, the send lifecycle and a thread's Sources panels are
 * keyed by the conversation (or answer) they belong to, so switching chats can
 * never show another chat's stream, approval, error or open source list.
 */

const STAMP = '2026-12-01T10:00:00.000Z';

function event(seq: number, type: string, payload: object): RunEvent {
  return { runId: 'r1', seq, type, timestamp: STAMP, payload: { version: 1, ...payload } };
}

test('run UI is scoped per conversation', () => {
  let states: RunStates = {};
  states = reduceScopedRun(states, 'conv-a', { type: 'begin' });
  states = reduceScopedRun(states, 'conv-a', {
    type: 'event',
    event: event(1, 'model.text_delta', { text: 'answer in A' }),
  });

  expect(runStateFor(states, 'conv-a').answer).toBe('answer in A');
  // B was never touched: it still reports the pristine run UI.
  expect(runStateFor(states, 'conv-b')).toEqual(initialRunState());
  expect(states['conv-b']).toBeUndefined();
});

test('a restored run lands in its own conversation', () => {
  let states: RunStates = {};
  states = reduceScopedRun(states, 'conv-a', {
    type: 'restore',
    snapshot: { runId: 'r1', status: 'running', answer: 'A snapshot', events: [] },
  });

  expect(runStateFor(states, 'conv-a')).toMatchObject({ runId: 'r1', status: 'running', answer: 'A snapshot' });
  expect(runStateFor(states, 'conv-b')).toEqual(initialRunState());
});

test('the send lifecycle is scoped per conversation', () => {
  let sends: SendStates = {};
  sends = reduceScopedSend(sends, { type: 'submit', conversationId: 'conv-a', optimisticMessageId: 'local-1' });
  sends = reduceScopedSend(sends, { type: 'streamStarted', conversationId: 'conv-a', runId: 'r1' });

  expect(sendStateFor(sends, 'conv-a')).toMatchObject({ phase: 'streaming', runId: 'r1' });
  // A busy conversation never makes another one busy.
  expect(sendStateFor(sends, 'conv-b')).toEqual(initialSendState('conv-b'));

  sends = reduceScopedSend(sends, { type: 'terminal', conversationId: 'conv-b' });
  expect(sendStateFor(sends, 'conv-a').phase).toBe('streaming');
});

test('a conversation is blank only before any run UI has been hydrated', () => {
  expect(isBlankRun(initialRunState())).toBe(true);

  let states: RunStates = {};
  states = reduceScopedRun(states, 'conv-a', {
    type: 'hydrateApproval',
    approval: {
      approvalId: 'ap-1', runId: 'r1', callId: 'c1', toolId: 'overwrite', status: 'pending',
      action: 'Menimpa', resource: 'chart', impact: 'Isi lama akan diganti', message: 'Setuju?',
      argsHash: 'h', policyHash: 'p', arguments: '{}',
    },
  });
  expect(isBlankRun(runStateFor(states, 'conv-a'))).toBe(false);
});

test('each answer owns its Sources panel and citation highlight', () => {
  let panels: SourcePanels = {};
  panels = reduceSourcePanels(panels, { type: 'toggle', key: 'message-1' });

  expect(panels['message-1'].open).toBe(true);
  expect(panels['message-2']).toBeUndefined();

  panels = reduceSourcePanels(panels, { type: 'cite', key: 'message-2', n: 2 });
  expect(panels['message-2']).toEqual({ open: true, highlight: 2 });
  // The first answer stays open but is not highlighted by the second's click.
  expect(panels['message-1']).toEqual({ open: true, highlight: 0 });
});

/** Seed two conversations so a select can be told apart from startup hydration. */
async function seedTwoChats(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const older = '2026-12-01T10:00:00.000Z';
    const newer = '2026-12-01T11:00:00.000Z';
    const conversation = (id: string, title: string, stamp: string) => ({
      id, projectId: 'p1', title, activeModeId: 'chat', createdAt: stamp, updatedAt: stamp,
    });
    const card = {
      approvalId: 'ap-a', runId: 'run-a', callId: 'call-a', toolId: 'overwrite',
      status: 'pending', action: 'Menimpa artifact', resource: 'chart',
      impact: 'Isi lama akan diganti', message: 'Setuju?', argsHash: 'h', policyHash: 'p',
      arguments: '{}',
    };
    const a = conversation('conv-a', 'Approval chat', older);
    const b = conversation('conv-b', 'Fresh chat', newer);
    localStorage.setItem('sasmita.fake.v1', JSON.stringify({
      conversations: [a, b],
      details: { 'conv-a': { conversation: a, messages: [] }, 'conv-b': { conversation: b, messages: [] } },
      snapshots: {
        'run-a': { runId: 'run-a', conversationId: 'conv-a', status: 'awaiting_approval', answer: '', events: [] },
      },
      runs: [{ runId: 'run-a', conversationId: 'conv-a', status: 'awaiting_approval', answer: '' }],
      approvals: { 'ap-a': { runId: 'run-a', conversationId: 'conv-a', decision: null, card } },
      projects: [{ id: 'p1', name: 'Work', rootUri: '', createdAt: older, updatedAt: older }],
    }));
  });
}

test('switching chats never shows the other chat run, approval or error', async ({ page }) => {
  // A slow stream keeps A mid-flight across the whole switch.
  await page.goto('/?fake=1&step=1200');
  await page.getByTestId('composer-input').fill('What is a context note?');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('streaming-answer')).toBeVisible();

  await page.getByTestId('nav-new-chat').click();
  await expect(page.getByTestId('recent-conversation').filter({ hasText: 'First chat' })).toBeVisible();
  // B is a fresh chat: none of A's run UI may follow the selection.
  await expect(page.getByTestId('streaming-answer')).toHaveCount(0);
  await expect(page.getByTestId('run-status')).toHaveCount(0);
  await expect(page.getByTestId('approval-card')).toHaveCount(0);
  await expect(page.getByTestId('run-error')).toHaveCount(0);
  await expect(page.getByTestId('user-message')).toHaveCount(0);

  // A kept its own live state while it streamed in the background.
  await page.getByTestId('recent-conversation').filter({ hasText: 'First chat' }).click();
  await expect(page.getByTestId('streaming-answer')).toBeVisible();
});

test('each answer opens only its own Sources panel', async ({ page }) => {
  await page.goto('/?fake=1&websearch=1&step=16');
  for (let i = 0; i < 2; i += 1) {
    await page.getByTestId('composer-input').fill('perkembangan regulasi AI 2026');
    await page.getByTestId('send-button').click();
    await expect(page.getByTestId('assistant-answer')).toHaveCount(i + 1);
  }

  const first = page.getByTestId('assistant-answer').nth(0);
  const second = page.getByTestId('assistant-answer').nth(1);
  await expect(second.getByTestId('sources-toggle')).toBeVisible();

  await first.getByTestId('sources-toggle').click();
  await expect(first.getByTestId('source-1')).toBeVisible();
  // The second answer's panel stays collapsed.
  await expect(second.getByTestId('source-1')).toHaveCount(0);

  await second.getByTestId('cite-1').click();
  await expect(second.getByTestId('source-1')).toBeVisible();
  await expect(second.getByTestId('source-1')).toHaveClass(/highlight/);
  // Opening the second answer does not highlight the first answer's sources.
  await expect(first.getByTestId('source-1')).not.toHaveClass(/highlight/);
});

test('opening an existing chat hydrates its pending approval card', async ({ page }) => {
  await seedTwoChats(page);
  await page.goto('/?fake=1');
  // Startup selects the newest chat, which owns no approval.
  await expect(page.getByTestId('approval-card')).toHaveCount(0);

  await page.getByTestId('recent-conversation').filter({ hasText: 'Approval chat' }).click();
  await expect(page.getByTestId('approval-card')).toBeVisible();
});

test('restore-run hydrates the run conversation, not the selected chat', async ({ page }) => {
  await seedTwoChats(page);
  await page.goto('/?fake=1');
  await expect(page.getByTestId('recent-conversation').filter({ hasText: 'Fresh chat' })).toBeVisible();

  // The shell asks to reconnect run-a, which belongs to Approval chat.
  await page.evaluate(() => {
    window.dispatchEvent(new CustomEvent('sasmita:restore-run', { detail: 'run-a' }));
  });
  // Restoring an awaiting run into the selected chat would show its activity.
  await page.waitForTimeout(500);
  await expect(page.getByTestId('run-status')).toHaveCount(0);
  await expect(page.getByTestId('approval-card')).toHaveCount(0);

  await page.getByTestId('recent-conversation').filter({ hasText: 'Approval chat' }).click();
  await expect(page.getByTestId('approval-card')).toBeVisible();
});
