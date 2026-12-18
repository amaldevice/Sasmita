import { expect, test } from '@playwright/test';

/**
 * Spike #253: Lazy-loaded `@openuidev/svelte-lang` renders OpenUI Lang progressively
 * while streaming, bypasses bundle loading on plain prose, and falls back smoothly
 * to Markdown when an OpenUI Lang block is malformed or unparseable.
 */
test('Plain Markdown chat never requests the OpenUI lazy chunk', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (req) => requests.push(req.url()));

  await page.goto('/?fake=1');
  await page.getByTestId('composer-input').fill('Halo');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toBeVisible();
  expect(requests.some((u) => u.includes('OpenUILazyBlock') || u.includes('svelte-lang'))).toBe(
    false,
  );
});

test('Streaming OpenUI Lang renders progressively and survives reload', async ({ page }) => {
  const pageErrors: Error[] = [];
  page.on('pageerror', (err) => pageErrors.push(err));

  await page.goto('/?fake=1&ui=openui&step=350');
  await page.getByTestId('composer-input').fill('Ringkas margin Q4');
  await page.getByTestId('send-button').click();

  // Progressive reveal while still streaming: KPI arrives before Chart finishes.
  const streamingAnswer = page.getByTestId('streaming-answer');
  await expect(streamingAnswer.getByTestId('openui-surface')).toBeVisible();
  await expect(streamingAnswer.getByTestId('ui-kpi')).toBeVisible();

  const finalAnswer = page.getByTestId('assistant-answer');
  await expect(finalAnswer).toBeVisible();
  await expect(finalAnswer.getByTestId('openui-surface')).toBeVisible();
  await expect(finalAnswer.getByTestId('ui-kpi')).toContainText('24.6%');
  await expect(finalAnswer.getByTestId('ui-chart')).toBeVisible();
  await expect(finalAnswer).toContainText('Semua wilayah teraudit.');

  await page.reload();
  const reloaded = page.getByTestId('assistant-answer');
  await expect(reloaded.getByTestId('openui-surface')).toBeVisible();
  await expect(reloaded.getByTestId('ui-chart')).toBeVisible();

  await page.getByTestId('toggle-theme').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  expect(pageErrors).toHaveLength(0);
});

test('Malformed OpenUI Lang block falls back cleanly to Markdown without breaking output', async ({
  page,
}) => {
  const pageErrors: Error[] = [];
  page.on('pageerror', (err) => pageErrors.push(err));

  await page.goto('/?fake=1&ui=openui-invalid');
  await page.getByTestId('composer-input').fill('Tes fallback');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toBeVisible();
  await expect(answer.getByTestId('openui-fallback-markdown')).toBeVisible();
  await expect(answer.getByTestId('openui-surface')).toHaveCount(0);
  await expect(answer).toContainText('Ringkasan teks tetap terbaca:');
  await expect(answer).toContainText('Catatan penutup tetap tampil.');
  expect(pageErrors).toHaveLength(0);
});
