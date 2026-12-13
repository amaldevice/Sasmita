import { expect, test } from '@playwright/test';

/**
 * Custom SKILL.md & "/" autocomplete, Varian A (#180) through FakeIPC:
 * popover grouping and keyboard, multi-skill chips travelling with the run,
 * built-in commands running shell actions, and the slide-over drawer
 * (installed tab, trust gate, paste validation).
 */

test('popover groups, keyboard pick, chips travel and reset (ID)', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('thread')).toBeVisible();

  // "/" opens the grouped popover: skills first, then built-in commands.
  await page.getByTestId('composer-input').fill('/');
  await expect(page.getByTestId('slash-popover')).toBeVisible();
  await expect(page.getByTestId('slash-popover')).toContainText('Custom Skills');
  await expect(page.getByTestId('slash-popover')).toContainText('Built-in Commands');
  await expect(page.getByTestId('slash-item').filter({ hasText: '/code-review' })).toBeVisible();
  await expect(page.getByTestId('slash-item').filter({ hasText: '/compact' })).toBeVisible();

  // Enter picks the first skill; the token is stripped and a chip appears.
  await page.getByTestId('composer-input').press('Enter');
  await expect(page.getByTestId('skill-chips')).toContainText('/code-review');
  await expect(page.getByTestId('slash-popover')).toHaveCount(0);
  await expect(page.getByTestId('composer-input')).toHaveValue('');

  // A second skill joins through the mouse; both chips stay above the input.
  await page.getByTestId('composer-input').fill('/t');
  await page.getByTestId('slash-item').filter({ hasText: '/tdd' }).click();
  await expect(page.getByTestId('skill-chip')).toHaveCount(2);

  // Esc dismisses without picking; typing again reopens.
  await page.getByTestId('composer-input').fill('/');
  await expect(page.getByTestId('slash-popover')).toBeVisible();
  await page.getByTestId('composer-input').press('Escape');
  await expect(page.getByTestId('slash-popover')).toHaveCount(0);
  await page.getByTestId('composer-input').fill('/cod');
  await expect(page.getByTestId('slash-popover')).toBeVisible();

  // Send: chips travel as skillIds and reset; the prompt stays clean.
  await page.getByTestId('composer-input').fill('tolong review ini');
  await expect(page.getByTestId('skill-chip')).toHaveCount(2);
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('user-message').last().locator('p')).toHaveText(
    'tolong review ini',
  );
  await expect(page.getByTestId('skill-chips')).toHaveCount(0);
  const travelled = await page.evaluate(() => localStorage.getItem('sasmita.fake.lastSkills'));
  expect(travelled).toBe(JSON.stringify(['code-review', 'tdd']));
});

test('built-in commands run shell actions without the model', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('thread')).toBeVisible();

  // /export announces the exported file; no user message is sent.
  await page.getByTestId('composer-input').fill('/exp');
  await page.getByTestId('slash-item').filter({ hasText: '/export' }).click();
  await expect(page.getByTestId('export-status')).toBeVisible();
  await expect(page.getByTestId('user-message')).toHaveCount(0);

  // /new starts a clean conversation in the workspace.
  await expect(page.getByTestId('recent-conversation')).toHaveCount(1);
  await page.getByTestId('composer-input').fill('/new');
  await page.getByTestId('slash-item').filter({ hasText: '/new' }).click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(2);
});

test('drawer manages packs: toggle, warning, trust, import, delete (ID)', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('thread')).toBeVisible();

  await page.getByTestId('skills-manage').click();
  await expect(page.getByTestId('skills-drawer')).toBeVisible();
  await expect(page.getByTestId('skill-row')).toHaveCount(3);

  // Toggle activates a chip without leaving the drawer.
  const tddToggle = page.locator('button[data-testid="skill-toggle"][data-name="tdd"]');
  await expect(tddToggle).toHaveText('Aktifkan ke chat');
  await tddToggle.click();
  await expect(tddToggle).toHaveText('Lepas dari chat');
  await tddToggle.click();
  await expect(tddToggle).toHaveText('Aktifkan ke chat');

  // The drawer names the untrusted external root.
  await expect(page.getByTestId('skill-trust-row')).toContainText('/external/acme');
  await page.getByTestId('skill-trust-approve').click();
  await expect(page.getByTestId('skill-trusted-row')).toContainText('/external/acme');
  await expect(page.getByTestId('skill-row')).toHaveCount(4);

  // Manual-only packs carry their badge.
  await expect(page.getByTestId('skill-row').filter({ hasText: 'statechart' })).toContainText(
    'manual-only',
  );

  // Import tab: invalid frontmatter blocks the save with plain words.
  await page.getByTestId('skills-tab-import').click();
  await expect(page.getByTestId('skill-import-text')).toBeVisible();
  await expect(page.getByTestId('skill-import-save')).toBeDisabled();
  await page.getByTestId('skill-import-text').fill('no frontmatter here');
  await expect(page.getByTestId('skill-import-error')).toBeVisible();
  await expect(page.getByTestId('skill-import-save')).toBeDisabled();

  // A valid pack saves and appears in the installed tab.
  await page
    .getByTestId('skill-import-text')
    .fill('---\nname: api-audit\ndescription: Periksa kontrak API.\n---\n\nCek breaking change.');
  await expect(page.getByTestId('skill-import-error')).toHaveCount(0);
  await page.getByTestId('skill-import-save').click();
  await expect(page.getByTestId('skill-import-saved')).toBeVisible();
  await page.getByTestId('skills-tab-installed').click();
  await expect(page.getByTestId('skill-row').filter({ hasText: 'api-audit' })).toHaveCount(1);

  // User packs delete from the drawer.
  await page
    .getByTestId('skill-row')
    .filter({ hasText: 'api-audit' })
    .getByTestId('skill-delete')
    .click();
  await expect(page.getByTestId('skill-row').filter({ hasText: 'api-audit' })).toHaveCount(0);

  await page.getByTestId('skills-drawer-close').click();
  await expect(page.getByTestId('skills-drawer')).toHaveCount(0);
});

test('allowed-tools outside the Mode warns in the drawer', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('thread')).toBeVisible();

  // tdd asks for shell, which Analis Data does not declare.
  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-analis-data').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Analis Data');

  await page.getByTestId('skills-manage').click();
  const tddRow = page.getByTestId('skill-row').filter({ hasText: '/tdd' });
  await expect(tddRow.getByTestId('skill-tools-warning')).toContainText('shell');
});

test('the same drawer uses English copy (EN)', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('thread')).toBeVisible();
  await page.getByTestId('toggle-language').click();

  await page.getByTestId('skills-manage').click();
  await expect(page.getByTestId('skills-tab-installed')).toHaveText('Installed');
  await page.getByTestId('skills-tab-import').click();
  await expect(page.getByTestId('skill-import-save')).toHaveText('Save skill');
  await expect(page.getByTestId('skill-import-save')).toBeDisabled();
  await page.getByTestId('skill-import-text').fill('no frontmatter here');
  await expect(page.getByTestId('skill-import-error')).toContainText('Frontmatter');
});
