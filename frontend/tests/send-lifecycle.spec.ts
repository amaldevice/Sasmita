import { expect, test, type Page } from '@playwright/test';
import { initialSendState, isSendBusy, reduceSend, rollbackOptimistic } from '../src/lib/sendState';

/**
 * Ticket #145: the send-and-settle lifecycle is one explicit reducer, so the
 * streamed answer, the run id, the optimistic user turn and the canonical
 * reload can never contradict each other or depend on `$effect` timing.
 */
const CONV = 'conv-a';
const ANSWER = 'A context note is information that changed since the previous note.';

test('a send walks idle -> submitting -> streaming -> reloading -> settled', () => {
  let state = initialSendState(CONV);
  expect(state.phase).toBe('idle');

  state = reduceSend(state, {
    type: 'submit',
    conversationId: CONV,
    optimisticMessageId: 'local-1',
  });
  expect(state).toMatchObject({
    conversationId: CONV,
    phase: 'submitting',
    optimisticMessageId: 'local-1',
    runId: '',
  });
  expect(isSendBusy(state)).toBe(true);

  // The run id arrives with the first streamed event, exactly like ChatRun.
  state = reduceSend(state, { type: 'streamStarted', conversationId: CONV, runId: 'r1' });
  expect(state.phase).toBe('streaming');
  expect(state.runId).toBe('r1');

  state = reduceSend(state, { type: 'terminal', conversationId: CONV });
  expect(state.phase).toBe('reloading');

  state = reduceSend(state, { type: 'canonicalLoaded', conversationId: CONV });
  expect(state.phase).toBe('settled');
  expect(state.optimisticMessageId).toBe('');
  expect(isSendBusy(state)).toBe(false);
});

test('a second terminal event cannot start a second reload', () => {
  let state = reduceSend(initialSendState(CONV), {
    type: 'submit',
    conversationId: CONV,
    optimisticMessageId: 'local-1',
  });
  state = reduceSend(state, { type: 'terminal', conversationId: CONV });
  const reloading = state;

  expect(reduceSend(state, { type: 'terminal', conversationId: CONV })).toBe(reloading);
});

test('a failed run that never streamed an event still reloads canonical history', () => {
  let state = reduceSend(initialSendState(CONV), {
    type: 'submit',
    conversationId: CONV,
    optimisticMessageId: 'local-1',
  });
  state = reduceSend(state, { type: 'terminal', conversationId: CONV });
  expect(state.phase).toBe('reloading');
});

test('a stale reload cannot settle the attempt that replaced it', () => {
  let state = reduceSend(initialSendState(CONV), {
    type: 'submit',
    conversationId: CONV,
    optimisticMessageId: 'local-1',
  });
  state = reduceSend(state, { type: 'terminal', conversationId: CONV });
  // A new send starts before the previous reload lands.
  state = reduceSend(state, {
    type: 'submit',
    conversationId: CONV,
    optimisticMessageId: 'local-2',
  });
  expect(state.phase).toBe('submitting');

  state = reduceSend(state, { type: 'canonicalLoaded', conversationId: CONV });
  expect(state.phase).toBe('submitting');
  expect(state.optimisticMessageId).toBe('local-2');
});

test('a refused send rolls back only its own optimistic turn', () => {
  let state = reduceSend(initialSendState(CONV), {
    type: 'submit',
    conversationId: CONV,
    optimisticMessageId: 'local-2',
  });
  state = reduceSend(state, { type: 'refused', conversationId: CONV, message: 'audio_too_large' });

  expect(state).toMatchObject({
    phase: 'idle',
    optimisticMessageId: '',
    runId: '',
    error: 'audio_too_large',
  });
  expect(isSendBusy(state)).toBe(false);

  const messages = [{ id: 'm1' }, { id: 'local-2' }, { id: 'm3' }];
  expect(rollbackOptimistic(messages, 'local-2').map((message) => message.id)).toEqual([
    'm1',
    'm3',
  ]);
});

test('actions from another conversation never move this lifecycle', () => {
  const submitted = reduceSend(initialSendState(CONV), {
    type: 'submit',
    conversationId: CONV,
    optimisticMessageId: 'local-1',
  });

  expect(
    reduceSend(submitted, { type: 'streamStarted', conversationId: 'conv-b', runId: 'r9' }),
  ).toBe(submitted);
  expect(reduceSend(submitted, { type: 'terminal', conversationId: 'conv-b' })).toBe(submitted);
  expect(reduceSend(submitted, { type: 'refused', conversationId: 'conv-b', message: 'x' })).toBe(
    submitted,
  );
});

test('a restored snapshot resumes the lifecycle at the phase it really is in', () => {
  const active = reduceSend(initialSendState(CONV), {
    type: 'restored',
    conversationId: CONV,
    runId: 'r1',
    active: true,
  });
  expect(active.phase).toBe('streaming');
  expect(active.runId).toBe('r1');

  // A settled snapshot has canonical history to replace the streamed answer.
  const settled = reduceSend(initialSendState(CONV), {
    type: 'restored',
    conversationId: CONV,
    runId: 'r1',
    active: false,
  });
  expect(settled.phase).toBe('reloading');
});

/** Watch every DOM mutation and count moments where no answer is on screen. */
async function watchAnswer(page: Page): Promise<void> {
  await page.evaluate(() => {
    const watch = { seen: false, visible: false, flickers: 0 };
    (window as unknown as { __answerWatch: typeof watch }).__answerWatch = watch;
    const sample = () => {
      const visible = !!document.querySelector(
        '[data-testid="streaming-answer"], [data-testid="assistant-answer"]',
      );
      if (visible) watch.seen = true;
      if (watch.visible && !visible) watch.flickers += 1;
      watch.visible = visible;
    };
    new MutationObserver(sample).observe(document.body, {
      childList: true,
      subtree: true,
      characterData: true,
    });
  });
}

test('the streamed answer never blinks out between the terminal event and canonical history', async ({
  page,
}) => {
  // A slow canonical reload widens the post-terminal window that used to flash.
  await page.goto('/?fake=1&step=60&reload=400');
  await watchAnswer(page);

  await page.getByTestId('composer-input').fill('What is a context note?');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(ANSWER, {
    timeout: 15_000,
  });

  const watch = await page.evaluate(
    () =>
      (window as unknown as { __answerWatch: { seen: boolean; flickers: number } }).__answerWatch,
  );
  expect(watch.seen).toBe(true);
  expect(watch.flickers).toBe(0);
});

test('a refused send keeps its attachments and leaves no optimistic turn behind', async ({
  page,
}) => {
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
  await expect(page.getByTestId('attachment-chip')).toHaveCount(1);

  await page.getByTestId('composer-input').fill('Ringkas rekaman ini');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('send-refusal')).toBeVisible();
  // Only this attempt's optimistic turn is rolled back...
  await expect(page.getByTestId('user-message')).toHaveCount(0);
  // ...while the attachment stays for an immediate retry.
  await expect(page.getByTestId('attachment-chip')).toHaveCount(1);

  // Retry without the refused media: the composer is intact and a real run starts.
  await page.locator('.file-remove').click();
  await page.getByTestId('composer-input').fill('Ringkas ini');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('user-message')).toHaveCount(1);
  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(ANSWER, {
    timeout: 15_000,
  });
});
