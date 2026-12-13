import { expect, test, type Page } from '@playwright/test';

/**
 * Seam 2: the conversation menu exposes export and the fake IPC records the
 * typed command. The record carries the Markdown path and the media/artifact
 * counts, so the assertion observes the IPC boundary, not component internals.
 */
async function exportFromMenu(page: Page): Promise<void> {
  await page.getByTestId('conversation-menu').click();
  await page.getByTestId('export-conversation').click();
  await expect(page.getByTestId('export-status')).toContainText('conversation.md');
}

test('conversation menu exports Markdown with its media (ID)', async ({ page }) => {
  await page.goto('/?fake=1&image=1');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('Apa isi papan ini?');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('bubble-image')).toHaveCount(1);

  await exportFromMenu(page);
  const state = await page.evaluate(
    () =>
      JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
        conversationExports?: {
          conversationId: string;
          markdownPath: string;
          mediaCount: number;
          artifactCount: number;
        }[];
      },
  );
  expect(state.conversationExports).toHaveLength(1);
  expect(state.conversationExports![0]).toMatchObject({
    conversationId: 'conv-1',
    markdownPath: 'conv-1/conversation.md',
    mediaCount: 1,
  });
});

test('export is reachable in English and uses the translated menu copy', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('conversation-menu').click();
  await expect(page.getByTestId('export-conversation')).toHaveText('Export conversation');
  await page.getByTestId('export-conversation').click();
  await expect(page.getByTestId('export-status')).toContainText('Conversation exported to');
});
