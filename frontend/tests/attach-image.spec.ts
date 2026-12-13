import { expect, test, type Page } from '@playwright/test';

/**
 * Seam 2: an image travels as an opaque media ID through the typed IPC. The
 * composer chip and the bubble load a preview by ID; neither holds the full
 * base64 of the image. Both languages are asserted at the rendered surface.
 */
async function attachSendAndRestart(page: Page, question: string): Promise<void> {
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('attachment-chip')).toContainText('whiteboard.png');
  const thumb = page.getByTestId('attachment-thumb');
  await expect(thumb).toHaveCount(1);
  const preview = await thumb.getAttribute('src');
  expect(preview).toBeTruthy();
  expect(preview!.length).toBeLessThan(4096); // not the full image as base64

  await page.getByTestId('composer-input').fill(question);
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('attachment-chip')).toHaveCount(0);
  await expect(page.getByTestId('bubble-image')).toHaveCount(1);

  await expect
    .poll(() =>
      page.evaluate(() => {
        const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
          mediaIdsByRun?: Record<string, string[]>;
        };
        return Object.values(state.mediaIdsByRun ?? {})
          .flat()
          .includes('media-image-1');
      }),
    )
    .toBe(true);

  // Restart: canonical history must still show what the model saw.
  await page.reload();
  await expect(page.getByTestId('bubble-image')).toHaveCount(1);
  await expect(page.getByTestId('user-message')).toContainText(question);
}

test('attach an image, see a chip, send it, and keep the bubble after restart (ID)', async ({
  page,
}) => {
  await page.goto('/?fake=1&image=1');
  await attachSendAndRestart(page, 'Apa isi papan ini?');
  await expect(page.getByTestId('bubble-image')).toHaveAttribute('alt', 'whiteboard.png');
});

test('the same image flow uses English copy when the language is English', async ({ page }) => {
  await page.goto('/?fake=1&image=1');
  await page.getByTestId('toggle-language').click();
  await expect(page.getByTestId('attach-button')).toHaveAttribute('aria-label', 'Attach');
  await expect(page.getByTestId('composer-input')).toHaveAttribute('placeholder', 'Ask anything…');
  await attachSendAndRestart(page, 'What is on the board?');
  await expect(page.getByTestId('bubble-image')).toHaveAttribute('alt', 'whiteboard.png');
});
