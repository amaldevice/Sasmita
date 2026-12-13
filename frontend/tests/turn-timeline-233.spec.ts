import { expect, test, type Page } from '@playwright/test';

/**
 * #233: intermediate Turns render separately and in order (thinking, text,
 * tool call, result, final answer); run.turn_budget_reached renders an
 * informative notice; an uncontinuable ACP interrupted run shows no Continue.
 */

const STAMP = '2026-12-12T10:00:00.000Z';

function seedConversation(page: Page, seed: unknown) {
  return page.addInitScript((value) => {
    localStorage.setItem('sasmita.fake.v1', JSON.stringify(value));
  }, seed);
}

const conversation = {
  id: 'conv-tl',
  projectId: 'p1',
  title: 'Timeline',
  activeModeId: 'chat',
  createdAt: STAMP,
  updatedAt: STAMP,
};
const project = { id: 'p1', name: 'Work', rootUri: '', createdAt: STAMP, updatedAt: STAMP };

test('intermediate turn renders thinking, text, tool call and result in order', async ({
  page,
}) => {
  const now = STAMP;
  await seedConversation(page, {
    conversations: [conversation],
    projects: [project],
    details: {
      'conv-tl': {
        conversation,
        messages: [
          {
            id: 'u1',
            conversationId: 'conv-tl',
            role: 'user',
            text: 'compute for me',
            createdAt: now,
          },
          {
            id: 'a1',
            conversationId: 'conv-tl',
            role: 'assistant',
            text: 'Let me compute.',
            reasoning: 'need to compute',
            tools: [
              {
                kind: 'tool_use',
                callId: 'tu-1',
                name: 'calculator',
                input: { expression: '1+1' },
              },
            ],
            createdAt: now,
          },
          {
            id: 'u2',
            conversationId: 'conv-tl',
            role: 'user',
            text: '',
            tools: [{ kind: 'tool_result', callId: 'tu-1', content: '2' }],
            createdAt: now,
          },
          {
            id: 'a2',
            conversationId: 'conv-tl',
            role: 'assistant',
            text: 'The answer is 2.',
            createdAt: now,
          },
        ],
      },
    },
    runs: [],
    snapshots: {},
    approvals: {},
    generations: [],
    reportExports: [],
    conversationExports: [],
    data: { usage: { bytes: 0 }, lastBackup: null, lastRestore: null },
  });
  await page.goto('/?fake=1');

  // The intermediate assistant Turn and its result are separate timeline
  // entries, before the single final Answer.
  const turns = page.getByTestId('intermediate-turn');
  await expect(turns).toHaveCount(2);
  await expect(turns.first()).toContainText('need to compute');
  await expect(turns.first()).toContainText('Let me compute.');
  await expect(turns.first()).toContainText('calculator');
  await expect(turns.first()).toContainText('1+1');
  await expect(page.getByTestId('tool-part').first()).toHaveAttribute('data-kind', 'tool_use');
  await expect(turns.nth(1)).toContainText('2');
  await expect(page.getByTestId('tool-part').nth(1)).toHaveAttribute('data-kind', 'tool_result');

  await expect(page.getByTestId('assistant-answer')).toHaveCount(1);
  await expect(page.getByTestId('assistant-answer')).toContainText('The answer is 2.');
  await expect(page.getByTestId('user-message')).toHaveCount(1);
  await expect(page.getByTestId('user-message')).toContainText('compute for me');

  // Order in the thread: prompt, intermediate turn, result, final answer.
  const body = await page.getByTestId('reading-column').innerText();
  const at = (needle: string) => body.indexOf(needle);
  expect(at('compute for me')).toBeLessThan(at('Let me compute.'));
  expect(at('Let me compute.')).toBeLessThan(at('calculator'));
  expect(at('calculator')).toBeLessThan(at('The answer is 2.'));
});

test('ACP interrupted run renders without Continue and explains outcome uncertainty', async ({
  page,
}) => {
  await seedConversation(page, {
    conversations: [conversation],
    projects: [project],
    details: { 'conv-tl': { conversation, messages: [] } },
    runs: [
      {
        runId: 'run-acp',
        conversationId: 'conv-tl',
        status: 'interrupted',
        answer: '',
        providerKind: 'acp',
        continuable: false,
      },
    ],
    snapshots: {
      'run-acp': {
        runId: 'run-acp',
        conversationId: 'conv-tl',
        status: 'interrupted',
        answer: '',
        events: [
          {
            runId: 'run-acp',
            seq: 1,
            type: 'run.queued',
            timestamp: STAMP,
            payload: { version: 1 },
          },
          {
            runId: 'run-acp',
            seq: 2,
            type: 'run.interrupted',
            timestamp: STAMP,
            payload: { version: 1, status: 'interrupted' },
          },
        ],
      },
    },
    approvals: {},
    generations: [],
    reportExports: [],
    conversationExports: [],
    data: { usage: { bytes: 0 }, lastBackup: null, lastRestore: null },
  });
  await page.goto('/?fake=1');

  const banner = page.getByTestId('interrupted-run');
  await expect(banner).toBeVisible();
  await expect(banner).toHaveAttribute('data-continuable', 'false');
  await expect(banner).toContainText('outcome_unknown');
  await expect(page.getByTestId('continue-run')).toHaveCount(0);
});

// Finding 7: a legacy ACP record with continuable absent (undefined) proves
// nothing — fail closed, no Continue.
test('legacy ACP interrupted run without continuable flag offers no Continue', async ({ page }) => {
  await seedConversation(page, {
    conversations: [conversation],
    projects: [project],
    details: { 'conv-tl': { conversation, messages: [] } },
    runs: [
      {
        runId: 'run-acp-legacy',
        conversationId: 'conv-tl',
        status: 'interrupted',
        answer: '',
        providerKind: 'acp',
        // continuable intentionally absent (legacy record)
      },
    ],
    snapshots: {
      'run-acp-legacy': {
        runId: 'run-acp-legacy',
        conversationId: 'conv-tl',
        status: 'interrupted',
        answer: '',
        events: [
          {
            runId: 'run-acp-legacy',
            seq: 1,
            type: 'run.queued',
            timestamp: STAMP,
            payload: { version: 1 },
          },
          {
            runId: 'run-acp-legacy',
            seq: 2,
            type: 'run.interrupted',
            timestamp: STAMP,
            payload: { version: 1, status: 'interrupted' },
          },
        ],
      },
    },
    approvals: {},
    generations: [],
    reportExports: [],
    conversationExports: [],
    data: { usage: { bytes: 0 }, lastBackup: null, lastRestore: null },
  });
  await page.goto('/?fake=1');

  const banner = page.getByTestId('interrupted-run');
  await expect(banner).toBeVisible();
  await expect(banner).toHaveAttribute('data-continuable', 'false');
  await expect(page.getByTestId('continue-run')).toHaveCount(0);
});

test('turn budget notice renders on reconnect restore of an active run', async ({ page }) => {
  await seedConversation(page, {
    conversations: [conversation],
    projects: [project],
    details: { 'conv-tl': { conversation, messages: [] } },
    // awaiting_approval is the active status the fake keeps restorable
    // across a reload (listRuns interrupts other active records).
    runs: [
      { runId: 'run-budget', conversationId: 'conv-tl', status: 'awaiting_approval', answer: '' },
    ],
    snapshots: {
      'run-budget': {
        runId: 'run-budget',
        conversationId: 'conv-tl',
        status: 'awaiting_approval',
        answer: '',
        events: [
          {
            runId: 'run-budget',
            seq: 1,
            type: 'run.queued',
            timestamp: STAMP,
            payload: { version: 1 },
          },
          {
            runId: 'run-budget',
            seq: 2,
            type: 'run.turn_budget_reached',
            timestamp: STAMP,
            payload: { version: 1, maxTurns: 12 },
          },
          {
            runId: 'run-budget',
            seq: 3,
            type: 'model.text_delta',
            timestamp: STAMP,
            payload: { version: 1, text: 'Jawaban akhir.' },
          },
          {
            runId: 'run-budget',
            seq: 4,
            type: 'tool.approval_required',
            timestamp: STAMP,
            payload: {
              version: 1,
              approvalId: 'ap-budget',
              runId: 'run-budget',
              callId: 'c1',
              toolId: 'overwrite',
              status: 'pending',
              action: 'Menimpa',
              resource: 'chart',
              impact: 'Isi lama akan diganti',
              message: 'Setuju?',
              argsHash: 'h1',
              policyHash: 'h2',
              arguments: '{}',
            },
          },
        ],
      },
    },
    approvals: {
      'ap-budget': {
        runId: 'run-budget',
        conversationId: 'conv-tl',
        decision: null,
        card: {
          approvalId: 'ap-budget',
          runId: 'run-budget',
          callId: 'c1',
          toolId: 'overwrite',
          status: 'pending',
          action: 'Menimpa',
          resource: 'chart',
          impact: 'Isi lama akan diganti',
          message: 'Setuju?',
          argsHash: 'h1',
          policyHash: 'h2',
          arguments: '{}',
        },
      },
    },
    generations: [],
    reportExports: [],
    conversationExports: [],
    data: { usage: { bytes: 0 }, lastBackup: null, lastRestore: null },
  });
  await page.goto('/?fake=1');

  const notice = page.getByTestId('turn-budget');
  await expect(notice).toBeVisible();
  await expect(notice).toContainText('12');
  await expect(page.getByTestId('streaming-answer')).toContainText('Jawaban akhir.');
  // Still streaming: no stale terminal cleanup, skeleton only while visual.
  await expect(page.getByTestId('visual-skeleton')).toHaveCount(0);
});
