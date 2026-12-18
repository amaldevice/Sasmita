import { expect, test } from '@playwright/test';

/**
 * Seam 2 (#249): Empty state displays categorized PromptTemplates for available
 * Modes only, fills the composer and focuses it without starting a Run,
 * supports ID/EN copy, and does not overflow at narrow widths.
 */
test('empty state shows available Mode template tabs, fills composer without sending, and fits narrow widths', async ({
  page,
}) => {
  await page.setViewportSize({ width: 640, height: 800 });
  await page.goto('/?fake=1');

  const section = page.getByTestId('prompt-templates');
  await expect(section).toBeVisible();

  // Only available Modes are rendered (Coding is available: false in catalog).
  await expect(page.getByTestId('template-tab-chat')).toBeVisible();
  await expect(page.getByTestId('template-tab-riset')).toBeVisible();
  await expect(page.getByTestId('template-tab-penulisan')).toBeVisible();
  await expect(page.getByTestId('template-tab-analis-data')).toBeVisible();
  await expect(page.getByTestId('template-tab-coding')).toHaveCount(0);

  // Keyboard ArrowRight switches category tabs with roving focus and aria-selected.
  await page.getByTestId('template-tab-chat').focus();
  await page.keyboard.press('ArrowRight');
  await expect(page.getByTestId('template-tab-riset')).toBeFocused();
  await expect(page.getByTestId('template-tab-riset')).toHaveAttribute('aria-selected', 'true');

  // Switching category tabs changes displayed fill-in-the-blank templates.
  await page.getByTestId('template-tab-analis-data').click();
  await expect(page.getByTestId('template-tab-analis-data')).toHaveAttribute(
    'aria-selected',
    'true',
  );
  const templates = page.getByTestId('prompt-template-item');
  await expect(templates.first()).toContainText('[');

  // Selecting a template fills the composer, focuses it, selects the Mode, and starts 0 Runs.
  const firstTemplateText = await templates.first().getAttribute('data-template');
  expect(firstTemplateText).toBeTruthy();
  await templates.first().click();

  const input = page.getByTestId('composer-input');
  await expect(input).toHaveValue(firstTemplateText!);
  await expect(input).toBeFocused();
  await expect(page.getByTestId('user-message')).toHaveCount(0);
  await expect(page.getByTestId('mode-chip')).toContainText('Analis Data');

  // Supports English copy and category switching cleanly.
  await page.getByTestId('toggle-language').click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await page.getByTestId('template-tab-riset').click();
  await expect(templates.first()).toContainText('Compare');
  await templates.first().click();
  const enText = await input.inputValue();
  expect(enText).toContain('[');
  await expect(page.getByTestId('user-message')).toHaveCount(0);

  // No horizontal overflow at narrow width (640px).
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth,
  );
  expect(overflow).toBe(false);
});
