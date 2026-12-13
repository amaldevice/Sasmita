import { expect, test, type Page } from '@playwright/test';

const QUESTION = 'What is a context note?';
const ANSWER = 'A context note is information that changed since the previous note.';

/** Seam 2 run records, read through the same localStorage the fake persists. */
async function runStatuses(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
      runs?: { status: string }[];
    };
    return (state.runs ?? []).map((run) => run.status);
  });
}

/**
 * Seam 2: the shell's StartRun stays pending until a terminal event, so the
 * run id is only visible through the first streamed event. Stop must use it.
 */
test('cancel stops the first run and settles without an error banner', async ({ page }) => {
  await page.goto('/?fake=1&step=800');
  await page.getByTestId('composer-input').fill(QUESTION);
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('streaming-answer')).toBeVisible();
  await page.getByTestId('cancel-run').click();

  await expect.poll(() => runStatuses(page)).toEqual(['cancelled']);
  await expect(page.getByTestId('run-error')).toHaveCount(0);
  await expect(page.getByTestId('interrupted-run')).toHaveCount(0);
  await expect(page.getByTestId('assistant-answer')).toHaveCount(0);
});

/**
 * Stop in a later run must cancel that run, never the settled previous one.
 * The status pair is the discriminator: cancelling a stale id would flip the
 * first run instead. A slow stream keeps the second run active with a wide
 * margin so Stop cannot race its terminal event. A cancelled run may keep a
 * partial answer in canonical history, so the message count is not asserted.
 */
test('cancel targets the current run, not the previous run id', async ({ page }) => {
  await page.goto('/?fake=1&step=800');
  await page.getByTestId('composer-input').fill(QUESTION);
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(ANSWER);

  await page.getByTestId('composer-input').fill(QUESTION);
  await page.getByTestId('send-button').click();
  // First streamed delta only: the run is mid-stream, not nearly settled.
  await expect(page.getByTestId('streaming-answer')).toContainText('A context note is ');
  await page.getByTestId('cancel-run').click();

  await expect.poll(() => runStatuses(page)).toEqual(['completed', 'cancelled']);
  await expect(page.getByTestId('run-error')).toHaveCount(0);
});

/** Attachments belong to the accepted send, not to the finished run. */
test('attachments clear once the run is accepted', async ({ page }) => {
  await page.goto('/?fake=1&step=600');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('attachment-chip')).toContainText('note.txt');

  await page.getByTestId('composer-input').fill('read it');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('attachment-chip')).toHaveCount(0);
  // Still streaming: the chips cleared at acceptance, not at completion.
  await expect(page.getByTestId('streaming-answer')).toBeVisible();
});

/** Seam 2: a run left active by a reload is interrupted and offers Continue. */
test('interrupted run offers continue after restart', async ({ page }) => {
  await page.goto('/?fake=1&step=800');
  await page.getByTestId('composer-input').fill(QUESTION);
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('streaming-answer')).toBeVisible();

  // Reload mid-stream: the fake IPC persists the active run and the next
  // startup recovers it, mirroring appsvc.RecoverStaleRuns.
  await page.reload();

  await expect(page.getByTestId('interrupted-run')).toBeVisible();
  await expect(page.getByTestId('continue-run')).toBeVisible();
  await page.getByTestId('continue-run').click();

  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(ANSWER, {
    timeout: 15_000,
  });
  await expect(page.getByTestId('interrupted-run')).toHaveCount(0);
  await expect(page.getByTestId('user-message').locator('p')).toHaveText(QUESTION);
});
