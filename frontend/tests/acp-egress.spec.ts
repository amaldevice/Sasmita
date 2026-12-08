import { expect, test } from '@playwright/test';

/**
 * Seam 2: an ACP profile is a local subscription agent (no base URL), so the
 * composer never names a remote provider next to media attachments — in
 * either language (ticket #199).
 */
test('an acp profile shows no egress notice for attached media', async ({ page }) => {
  await page.addInitScript(() => {
    try {
      const now = '2026-11-26T00:00:00.000Z';
      localStorage.setItem(
        'sasmita.connections.v1',
        JSON.stringify({
          profiles: [
            {
              id: 'profile-acp',
              kind: 'acp',
              displayName: 'ACP Mock',
              baseUrl: '',
              auth: '',
              headers: null,
              acpAdapter: 'mock',
              acpCommand: '',
              acpModel: 'mock-fast',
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

  // English copy must not invent a notice for a local agent either.
  await page.getByTestId('toggle-language').click();
  await expect(page.getByTestId('egress-notice')).toHaveCount(0);
});
