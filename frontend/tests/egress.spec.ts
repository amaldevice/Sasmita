import { expect, test } from '@playwright/test';

/**
 * Seam 2: before sending, the composer names the remote provider next to media
 * attachments. A loopback profile shows nothing, so the notice keeps its
 * meaning (TAD §15, user stories 14–15 in #63).
 */
test('a remote provider is named next to an attached image in both languages', async ({ page }) => {
  await page.goto('/?fake=1&image=1');

  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('attachment-chip')).toHaveCount(1);
  await expect(page.getByTestId('egress-notice')).toHaveText('dikirim ke Anthropic Fake');

  await page.getByTestId('toggle-language').click();
  await expect(page.getByTestId('egress-notice')).toHaveText('sent to Anthropic Fake');
});

test('a loopback provider shows no egress notice', async ({ page }) => {
  await page.addInitScript(() => {
    try {
      const now = '2026-11-26T00:00:00.000Z';
      localStorage.setItem(
        'sasmita.connections.v1',
        JSON.stringify({
          profiles: [
            {
              id: 'profile-local',
              kind: 'anthropic-compatible',
              displayName: 'Ollama Lokal',
              baseUrl: 'http://127.0.0.1:11434/v1',
              auth: '',
              headers: null,
              createdAt: now,
              updatedAt: now,
            },
          ],
          models: {},
        }),
      );
    } catch {
      // about:blank has no storage; the assertion runs on the app origin.
    }
  });

  await page.goto('/?fake=1&image=1');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('attachment-chip')).toHaveCount(1);
  await expect(page.getByTestId('egress-notice')).toHaveCount(0);

  // English copy must not invent a notice for a local server either.
  await page.getByTestId('toggle-language').click();
  await expect(page.getByTestId('egress-notice')).toHaveCount(0);
});
