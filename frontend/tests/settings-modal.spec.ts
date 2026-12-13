import { expect, test } from '@playwright/test';

/**
 * Seam 2: Settings sub-panels open inside one centered modal dialog driven by
 * the shell overlay state (#210). Escape (DISMISS_TOP), the modal close
 * button, and a backdrop click all clear the overlay; navigating away does
 * too. Trigger and inner-panel testids are unchanged.
 */
test('a settings panel renders inside the modal dialog and Escape closes it', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-connections').click();

  const dialog = page.getByTestId('settings-modal');
  await expect(dialog).toBeVisible();
  await expect(dialog).toHaveAttribute('role', 'dialog');
  await expect(dialog).toHaveAttribute('aria-modal', 'true');
  await expect(dialog.getByTestId('connections-panel')).toBeVisible();
  // The Settings list itself stays mounted behind the modal.
  await expect(page.getByTestId('settings-view')).toBeVisible();

  // The card never exceeds the viewport and its body scrolls internally,
  // with no full-screen backdrop blur.
  const box = await dialog.boundingBox();
  const viewport = page.viewportSize();
  expect(box).not.toBeNull();
  expect(viewport).not.toBeNull();
  expect(box!.height).toBeLessThanOrEqual(viewport!.height);
  expect(box!.width).toBeLessThanOrEqual(viewport!.width);
  const computed = await dialog.evaluate((el) => {
    const body = el.querySelector('[data-testid="settings-modal-body"]');
    const cs = getComputedStyle(el);
    return {
      backdropFilter: cs.backdropFilter,
      bodyOverflowY: body ? getComputedStyle(body).overflowY : '',
    };
  });
  expect(computed.backdropFilter).toBe('none');
  expect(['auto', 'scroll']).toContain(computed.bodyOverflowY);

  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByTestId('connections-panel')).toHaveCount(0);
});

test('modal close button dismisses Diagnostics, which has no close of its own', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-diagnostics').click();
  await expect(page.getByTestId('settings-modal').getByTestId('diagnostics')).toBeVisible();

  await page.getByTestId('settings-modal-close').click();
  await expect(page.getByTestId('settings-modal')).toHaveCount(0);
  await expect(page.getByTestId('diagnostics')).toHaveCount(0);
});

test('backdrop click dismisses the modal without activating what is behind it', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-data').click();
  await expect(page.getByTestId('settings-modal').getByTestId('data-panel')).toBeVisible();

  await page.getByTestId('settings-modal').click({ position: { x: 8, y: 8 } });
  await expect(page.getByTestId('settings-modal')).toHaveCount(0);
  await expect(page.getByTestId('data-panel')).toHaveCount(0);
});

test('closing then navigating away from Settings is a real user path', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-mcp').click();
  await expect(page.getByTestId('settings-modal').getByTestId('mcp-panel')).toBeVisible();

  // A modal owns the pointer, so a user closes it first (real close button),
  // then navigates with a normal click — never a synthetic el.click().
  await page.getByTestId('settings-modal-close').click();
  await expect(page.getByTestId('settings-modal')).toHaveCount(0);

  await page.getByTestId('nav-search').click();
  await expect(page.getByTestId('settings-modal')).toHaveCount(0);
  await expect(page.getByTestId('mcp-panel')).toHaveCount(0);
  await expect(page.getByTestId('search-view')).toBeVisible();
});

test('settings rows and the composer skills trigger carry real line icons', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();

  // Every Manage/Open row is preceded by a rendered (non-empty path) icon.
  for (const trigger of [
    'open-diagnostics',
    'open-connections',
    'open-websearch',
    'open-mcp',
    'open-modes',
    'open-data',
  ]) {
    const row = page.getByTestId(trigger).locator('xpath=preceding-sibling::span');
    await expect(row.locator('svg')).toBeVisible();
    const d = await row.locator('svg path').first().getAttribute('d');
    expect(d?.trim().length).toBeGreaterThan(0);
  }

  await page.getByTestId('nav-new-chat').click();
  const skillsPath = await page
    .getByTestId('skills-manage')
    .locator('svg path')
    .first()
    .getAttribute('d');
  expect(skillsPath?.trim().length).toBeGreaterThan(0);
});
