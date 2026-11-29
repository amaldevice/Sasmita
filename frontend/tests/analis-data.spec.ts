import { expect, test } from '@playwright/test';

/**
 * Seam 2: Analis Data is selectable, its SQL is folded into the activity
 * timeline, and the query result renders through the existing table/chart UI
 * blocks. The fake IPC replays a recorded query_table run verbatim.
 */
test('analyst selects Analis Data and reads a table answer with its SQL', async ({ page }) => {
  await page.goto('/?fake=1&query=1&step=400');

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-analis-data').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Analis Data');

  await page.getByTestId('composer-input').fill('Berapa total per bulan?');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('timeline-toggle')).toBeVisible();
  await page.getByTestId('timeline-toggle').click();
  await expect(page.getByTestId('tool-step').filter({ hasText: 'query_table' })).toHaveCount(2);
  await expect(page.getByTestId('tool-sql').first()).toContainText('SELECT month, SUM(total)');

  await expect(page.getByTestId('ui-table')).toBeVisible();
  await expect(page.getByTestId('ui-table')).toContainText('Feb');
  await expect(page.getByTestId('ui-block')).toContainText('Dihitung dari sales.csv');
});
