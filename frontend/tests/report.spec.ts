import { expect, test } from '@playwright/test';

/** Seam 2: a report is planned, approved, paused mid-draft and resumed with
 *  completed sections intact. The fake IPC persists tasks in localStorage, so
 *  the section list survives a reload just like the SQLite-backed Go seam. */
test('outline approval, section states, pause and resume', async ({ page }) => {
  await page.goto('/?fake=1&reportstep=600');
  await page.getByTestId('nav-report').click();

  await expect(page.getByTestId('report-new')).toBeVisible();
  await page.getByTestId('report-title').fill('Laporan triwulan');
  const titles = page.getByTestId('report-outline-title');
  await titles.nth(0).fill('Pendahuluan');
  await titles.nth(1).fill('Metode');
  await page.getByTestId('report-budget-input').fill('5000');
  await page.getByTestId('report-create').click();

  await expect(page.getByTestId('report-status')).toHaveText('awaiting_outline');
  await expect(page.getByTestId('report-outline-item')).toHaveCount(2);
  await expect(page.getByTestId('report-budget-total')).toHaveText('5.000');

  await page.getByTestId('report-approve').click();
  await expect
    .poll(() => page.getByTestId('report-section').nth(0).getAttribute('data-state'), { timeout: 10_000 })
    .toBe('done');
  await expect(page.getByTestId('report-section').nth(0)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('report-budget-used')).not.toHaveText('0');

  await page.getByTestId('report-pause').click();
  await expect(page.getByTestId('report-status')).toHaveText('paused');
  await expect(page.getByTestId('report-section').nth(0)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('report-section')).toHaveCount(2);

  await page.getByTestId('report-resume').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 15_000 })
    .toBe('completed');
  for (const state of await page.getByTestId('report-section-state').allTextContents()) {
    expect(state).toBe('selesai');
  }
  await expect(page.getByTestId('report-section-content')).toHaveCount(2);
});

/** A reload mid-draft pauses the task like startup recovery, then resume
 *  finishes the remaining queued sections without repeating finished ones. */
test('report resumes at the next queued section after restart', async ({ page }) => {
  await page.goto('/?fake=1&reportstep=600');
  await page.getByTestId('nav-report').click();
  const titles = page.getByTestId('report-outline-title');
  await titles.nth(0).fill('Pendahuluan');
  await titles.nth(1).fill('Metode');
  await page.getByTestId('report-add-outline').click();
  await titles.nth(2).fill('Kesimpulan');
  await page.getByTestId('report-create').click();
  await page.getByTestId('report-approve').click();
  await expect
    .poll(() => page.getByTestId('report-section').nth(0).getAttribute('data-state'), { timeout: 10_000 })
    .toBe('done');

  await page.reload();
  await page.getByTestId('nav-report').click();
  await expect(page.getByTestId('report-status')).toHaveText('paused');
  await expect(page.getByTestId('report-section').nth(0)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('report-section').nth(1)).toHaveAttribute('data-state', 'queued');

  await page.getByTestId('report-resume').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 15_000 })
    .toBe('completed');
  await expect(page.getByTestId('report-section-content')).toHaveCount(3);
});

/** Every new label is present in both locales (story #78). */
test('report labels are translated', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-report').click();
  await expect(page.getByTestId('report-new')).toHaveText('New report');
  await expect(page.getByTestId('report-add-outline')).toHaveText('Add section');
  await expect(page.getByTestId('report-budget-input')).toHaveAttribute('aria-label', 'Token budget');
});
