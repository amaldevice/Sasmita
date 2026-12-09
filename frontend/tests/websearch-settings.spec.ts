import { expect, test } from '@playwright/test';

/** Seam 2: web search settings controls, keyless options, and copy. */
test('master switch, ordered chain, keyless cards, and ID/EN copy', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-websearch').click();
  await expect(page.getByTestId('websearch-settings')).toBeVisible();

  const rows = page.locator('[data-testid^="websearch-row-"]');
  await expect(rows).toHaveCount(7);

  await page.getByTestId('websearch-master').uncheck();
  await expect(page.getByTestId('websearch-toggle-tinysearch')).not.toBeChecked();
  await expect(page.getByTestId('websearch-toggle-exa-mcp')).not.toBeChecked();
  await page.getByTestId('websearch-master').check();
  await expect(page.getByTestId('websearch-toggle-tinysearch')).toBeChecked();

  await page.getByTestId('websearch-test-tinysearch').click();
  await expect(page.getByTestId('websearch-row-tinysearch')).toContainText('Connected');

  await page.getByTestId('websearch-down-tinysearch').click();
  await expect(rows.first()).toHaveAttribute('data-testid', 'websearch-row-tavily');

  await page.getByTestId('websearch-toggle-exa-mcp').uncheck();
  await expect(page.getByTestId('websearch-toggle-exa-mcp')).not.toBeChecked();

  await page.getByTestId('websearch-searxng-url').fill('http://127.0.0.1:9999');
  await page.getByTestId('websearch-searxng-url').press('Tab');
  await page.getByTestId('websearch-searxng-test').click();
  await expect(page.getByTestId('websearch-row-searxng')).toContainText('Connected');

  await expect(page.getByTestId('websearch-settings')).toContainText('Pencarian web');
  await expect(page.getByTestId('websearch-settings')).toContainText('Tanpa key');

  // The panel follows the global locale; it has no switch of its own.
  await expect(page.getByTestId('websearch-lang')).toHaveCount(0);
  // The locale switch lives behind the settings modal (#210), so dismiss
  // the modal, switch, and reopen the panel.
  await page.getByTestId('settings-modal-close').click();
  await expect(page.getByTestId('websearch-settings')).toHaveCount(0);
  await page.getByTestId('lang-en').click();
  await page.getByTestId('open-websearch').click();
  await expect(page.getByTestId('websearch-settings')).toBeVisible();
  await expect(page.getByTestId('websearch-settings')).toContainText('Web search');
  await expect(page.getByTestId('websearch-settings')).toContainText('Shared pool');
  await expect(page.getByTestId('websearch-settings')).not.toContainText('Pencarian web');
});
