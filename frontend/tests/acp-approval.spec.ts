import { expect, test } from '@playwright/test';

/**
 * Seam 2: an external ACP agent's permission request surfaces as an approval
 * card offering Allow once and Deny only — never "Always allow" in v1. The
 * fake IPC replays a recorded acp:shell run and pauses on the approval event,
 * so the decision actually drives the run.
 */
test('acp approval card offers allow-once and deny only, then completes', async ({ page }) => {
  await page.goto('/?fake=1&acp=approval&step=120');
  await page.getByTestId('composer-input').fill('List files');
  await page.getByTestId('send-button').click();

  const card = page.getByTestId('approval-card');
  await expect(card).toBeVisible();
  await expect(card.getByTestId('approval-tool')).toHaveText('acp:shell');
  await expect(card.getByTestId('approval-action')).toHaveText('Menjalankan tool ACP');
  await expect(card.getByTestId('approval-impact')).toContainText('agen eksternal');
  await expect(card.getByTestId('approve-once')).toBeVisible();
  await expect(card.getByTestId('deny-approval')).toBeVisible();
  await expect(card.getByTestId('approve-always')).toHaveCount(0);

  await page.getByTestId('approve-once').click();
  await expect(card).toHaveCount(0);
  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText('Selesai.', {
    timeout: 15_000,
  });
});

test('acp approval card renders in English without always-allow', async ({ page }) => {
  await page.goto('/?fake=1&acp=approval&step=120');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('composer-input').fill('List files');
  await page.getByTestId('send-button').click();

  const card = page.getByTestId('approval-card');
  await expect(card).toBeVisible();
  await expect(card.getByTestId('approval-action')).toHaveText('Running ACP tool');
  await expect(card.getByTestId('approval-impact')).toContainText('external agent');
  await expect(card.getByTestId('approve-always')).toHaveCount(0);

  await page.getByTestId('deny-approval').click();
  await expect(card).toHaveCount(0);
});
