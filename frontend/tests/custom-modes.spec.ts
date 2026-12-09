import { expect, test } from '@playwright/test';

/**
 * Seam 2: Settings owns a Mode editor. Built-ins stay read-only; a user Mode
 * carries an explicit set of built-in and MCP tool IDs, and appears in the
 * composer chip. Fake IPC persists it so a reload behaves like a restart.
 */
test('user Modes are created, selected, duplicated and deleted', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-modes').click();
  const panel = page.getByTestId('mode-editor-panel');
  await expect(panel).toBeVisible();
  await expect(page.getByTestId('mode-row')).toHaveCount(5);

  await page.getByTestId('mode-new').click();
  await expect(page.getByTestId('mode-row')).toHaveCount(6);
  await page.getByTestId('mode-name').fill('Review');
  await page.getByTestId('mode-instructions').fill('Review the draft.');
  await page.getByTestId('mode-tools').fill('calculator\nmcp_git_status');
  await page.getByTestId('mode-workspace').selectOption('attached');
  await page.getByTestId('mode-profile').selectOption('read-only');
  await page.getByTestId('mode-save').click();
  await expect(page.getByTestId('mode-error')).toHaveCount(0);

  const created = page.getByTestId('mode-row').last();
  await expect(created).toContainText('Review');

  // The built-in catalog is read-only; the editor says so explicitly.
  await page.getByTestId('mode-select-chat').click();
  await expect(page.getByTestId('mode-name')).toBeDisabled();
  await expect(page.getByTestId('mode-save')).toBeDisabled();
  await expect(page.getByTestId('mode-readonly-notice')).toBeVisible();

  // The new Mode is selectable from the composer chip like a built-in.
  // The editor lives in the settings modal (#210); dismiss it first.
  await page.keyboard.press('Escape');
  await expect(panel).toHaveCount(0);
  await page.getByTestId('nav-new-chat').click();
  await page.getByTestId('mode-chip').click();
  const option = page.getByTestId('mode-option').filter({ hasText: 'Review' }).first();
  await expect(option).toBeEnabled();
  await option.click();
  await expect(page.getByTestId('mode-chip')).toContainText('Review');
  await expect(page.getByTestId('reread-warning')).toHaveCount(0);

  // A reload keeps the Mode (fake IPC is the restart seam).
  await page.reload();
  await page.getByTestId('mode-chip').click();
  await expect(page.getByTestId('mode-option').filter({ hasText: 'Review' })).toHaveCount(1);

  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-modes').click();
  await page.getByTestId('mode-row').last().locator('button').first().click();
  await page.getByTestId('mode-duplicate').click();
  await expect(page.getByTestId('mode-row')).toHaveCount(7);
  await page.getByTestId('mode-row').last().locator('button').first().click();
  await page.getByTestId('mode-delete').click();
  await expect(page.getByTestId('mode-row')).toHaveCount(6);
});

/** A long history keeps the same estimated re-read warning for a user Mode. */
test('switching to a user Mode keeps the re-read warning', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-modes').click();
  await page.getByTestId('mode-new').click();
  await page.getByTestId('mode-name').fill('Analisis');
  await page.getByTestId('mode-tools').fill('calculator');
  await page.getByTestId('mode-save').click();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('mode-editor-panel')).toHaveCount(0);
  await page.getByTestId('nav-new-chat').click();

  await page.getByTestId('composer-input').fill('a'.repeat(20000));
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toHaveCount(1);

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option').filter({ hasText: 'Analisis' }).first().click();
  const warning = page.getByTestId('reread-warning');
  await expect(warning).toBeVisible();
  await expect(warning).toContainText('Dibaca ulang penuh');
  await page.getByTestId('reread-confirm').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Analisis');
});

/** Labels follow the locale, as every other Settings subsection does. */
test('Mode editor is localized in English', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-modes').click();
  await expect(page.getByTestId('mode-editor-panel')).toContainText('Custom Modes');
  await expect(page.getByTestId('mode-new')).toContainText('New Mode');
  await expect(page.getByTestId('mode-readonly-notice')).toContainText('read-only');
});
