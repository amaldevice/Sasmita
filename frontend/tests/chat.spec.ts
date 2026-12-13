import { expect, test } from '@playwright/test';

const QUESTION = 'What is a context note?';
const ANSWER = 'A context note is information that changed since the previous note.';

/**
 * Seam 2: the frontend replays a recorded RunEvent JSON stream through fake IPC
 * and must render the coalesced answer, then recover the same history on reload.
 */
test('streamed answer renders and survives a restart', async ({ page }) => {
  await page.goto('/?fake=1&slow=1');
  await expect(page.getByTestId('thread')).toBeVisible();

  await page.getByTestId('composer-input').fill(QUESTION);
  await page.getByTestId('send-button').click();

  const userText = page.getByTestId('user-message').last().locator('p');
  await expect(userText).toHaveText(QUESTION);

  // The answer arrives progressively: an early render is a strict prefix of
  // the final answer, proving deltas are coalesced into the same message node.
  const streamingText = page.getByTestId('streaming-answer').locator('p');
  await expect(streamingText).toBeVisible();
  await expect
    .poll(async () => (await streamingText.textContent())?.length ?? 0)
    .toBeGreaterThan(0);
  const partial = (await streamingText.textContent()) ?? '';

  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(ANSWER, {
    timeout: 15_000,
  });
  expect(ANSWER.startsWith(partial)).toBe(true);

  // Usage is hidden by default (#18): hover the answer to reveal its figures.
  await page.getByTestId('assistant-answer').hover();
  await expect(page.getByTestId('usage-popover')).toContainText('12');

  // Reload with the same fake IPC state = conversation reopened after restart.
  await page.reload();
  await expect(page.getByTestId('user-message').locator('p')).toHaveText(QUESTION);
  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(ANSWER);
});

test('the first turn replaces the placeholder title in the header and sidebar', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-new-chat').click();

  await page.getByTestId('composer-input').fill(QUESTION);
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('conversation-title')).toHaveText(QUESTION);
  await expect(page.getByTestId('recent-conversation').first()).toContainText(QUESTION);
});

test('the first turn replaces an earlier-locale placeholder title after switching language', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-new-chat').click();
  await expect(page.getByTestId('conversation-title')).toHaveText('Percakapan baru');

  await page.getByTestId('toggle-language').click();
  await page.getByTestId('composer-input').fill(QUESTION);
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('conversation-title')).toHaveText(QUESTION);
  await expect(page.getByTestId('recent-conversation').first()).toContainText(QUESTION);
});

test('Enter sends and Shift+Enter adds a line', async ({ page }) => {
  await page.goto('/?fake=1');
  const input = page.getByTestId('composer-input');
  await input.fill('first line');
  await input.press('Shift+Enter');
  await input.pressSequentially('second line');
  await expect(input).toHaveValue('first line\nsecond line');
  await input.press('Enter');
  await expect(input).toHaveValue('');
  await expect(page.getByTestId('user-message').last()).toContainText('second line');
});
