import { expect, test } from '@playwright/test';

/** Seam 2: Diagnostics shows web search usage by provider and by day. */
test('web search usage rows render in both locales', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-diagnostics').click();

  const rows = page.getByTestId('websearch-usage-row');
  await expect(rows).toHaveCount(2);
  await expect(rows.first()).toContainText('tavily');
  await expect(rows.first()).toContainText('12');
  await expect(page.getByTestId('websearch-day-row')).toHaveCount(1);

  // The locale switch lives behind the settings modal (#210); dismiss
  // the diagnostics modal, switch, and reopen it.
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('diagnostics')).toHaveCount(0);
  await page.getByRole('button', { name: 'English' }).click();
  await page.getByTestId('open-diagnostics').click();
  await expect(page.getByTestId('diagnostics-websearch-providers')).toContainText('Calls');
});
