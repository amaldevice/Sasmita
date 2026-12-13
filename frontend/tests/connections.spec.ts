import { expect, test } from '@playwright/test';

/**
 * Seam 2: the settings panel lists profiles and their models. Values the
 * provider did not report are rendered as "unknown", never guessed, and the
 * API key is never shown after it has been submitted.
 */
test('profiles, unknown capabilities and plain-language connection results', async ({ page }) => {
  await page.goto('/?fake=1');

  // #20 owns the shell: connections live inside its Settings view.
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-connections').click();
  await expect(page.getByTestId('connections-panel')).toBeVisible();

  const profiles = page.getByTestId('profile-row');
  await expect(profiles).toHaveCount(3);

  await page.getByTestId('select-profile-profile-ok').click();
  await page.getByTestId('load-models').click();
  const models = page.getByTestId('model-row');
  await expect(models).toHaveCount(2);
  await expect(models.first()).toContainText('unknown');
  await expect(models.nth(1)).toContainText('200000');
  // #88: models that failed the S3 gate are marked, without hiding their
  // capabilities. The mark is localized with the rest of the panel.
  await expect(models.nth(1)).toContainText('Dukungan terbatas');
  await expect(models.first()).not.toContainText('Dukungan terbatas');

  await page.getByTestId('test-connection').click();
  await expect(page.getByTestId('connection-result')).toContainText('Connected');

  await page.getByTestId('select-profile-profile-bad').click();
  await page.getByTestId('test-connection').click();
  await expect(page.getByTestId('connection-result')).toContainText('API key was rejected');

  await page.getByTestId('select-profile-profile-down').click();
  await page.getByTestId('test-connection').click();
  await expect(page.getByTestId('connection-result')).toContainText('Could not reach');

  // Adding a profile sends the key to Go only; it is never echoed back.
  await page.getByTestId('profile-name').fill('Local model');
  await page.getByTestId('profile-base-url').fill('http://localhost:11434');
  await page.getByTestId('profile-api-key').fill('secret-only-once');
  await page.getByTestId('save-profile').click();
  await expect(page.getByTestId('profile-row')).toHaveCount(4);
  await expect(page.locator('body')).not.toContainText('secret-only-once');

  // A local server needs no key: saving without one is allowed.
  await page.getByTestId('profile-name').fill('LM Studio');
  await page.getByTestId('profile-base-url').fill('http://localhost:1234/v1');
  await page.getByTestId('save-profile').click();
  await expect(page.getByTestId('profile-row')).toHaveCount(5);

  // A malformed header line is caught before anything is sent.
  await page.getByTestId('profile-name').fill('Azure');
  await page.getByTestId('profile-base-url').fill('https://res.openai.azure.com/openai/v1');
  await page.getByTestId('profile-headers').fill('no colon here');
  await page.getByTestId('save-profile').click();
  await expect(page.getByText('Setiap baris header harus berformat Nama: nilai.')).toBeVisible();
  await expect(page.getByTestId('profile-row')).toHaveCount(5);

  // Azure's api-key scheme plus an extra header is saved and shown on the row.
  await page.getByTestId('profile-auth').selectOption('api-key');
  await page.getByTestId('profile-headers').fill('X-Title: Sasmita');
  await page.getByTestId('save-profile').click();
  await expect(page.getByTestId('profile-row')).toHaveCount(6);
  await expect(page.getByTestId('profile-row').last()).toContainText('api-key');
});

/** #139: profile mutations in Settings update the chat shell immediately. */
test('adding or deleting a profile updates the chat header selection', async ({ page }) => {
  await page.goto('/?fake=1');
  const provider = page.getByTestId('provider-select');
  await expect(provider).toHaveValue('profile-ok');

  const openConnections = async () => {
    await page.getByTestId('nav-settings').click();
    await page.getByTestId('open-connections').click();
  };
  // The header only exists in the chat view, so leave Settings before asserting.
  const backToChat = async () => {
    await page.locator('[data-testid="connections-panel"] header button').click();
    await expect(page.getByTestId('connections-panel')).toHaveCount(0);
    await page.getByTestId('recent-conversation').first().click();
    await expect(provider).toBeVisible();
  };

  await openConnections();
  await page.getByTestId('profile-name').fill('Local model');
  await page.getByTestId('profile-base-url').fill('http://localhost:11434');
  await page.getByTestId('save-profile').click();
  await expect(page.getByTestId('profile-row')).toHaveCount(4);

  await backToChat();
  await expect(provider.locator('option')).toHaveCount(4);
  await expect(provider).toContainText('Local model');

  // Deleting the selected profile moves the header to a profile that still exists.
  await openConnections();
  await page
    .getByTestId('profile-row')
    .filter({ hasText: 'Anthropic Fake' })
    .locator('button.remove')
    .click();
  await expect(page.getByTestId('profile-row')).toHaveCount(3);

  await backToChat();
  await expect(provider).toHaveValue('profile-bad');
  await expect(provider).not.toContainText('Anthropic Fake');
});

/** ACP presets fill the form from the detected catalog; missing binaries are
 * disabled and their test result is localized with the binary named. */
test('ACP presets fill the form; a missing binary is disabled and localized', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-connections').click();
  await page.getByTestId('profile-kind').selectOption('acp');

  await expect(page.getByTestId('acp-presets')).toBeVisible();
  await expect(page.getByTestId('acp-preset-codex-acp')).toBeEnabled();
  await expect(page.getByTestId('acp-preset-codex-acp')).toContainText(
    '/opt/homebrew/bin/codex-acp',
  );
  await expect(page.getByTestId('acp-preset-agy-acp')).toBeDisabled();
  await expect(page.getByTestId('acp-preset-agy-acp')).toContainText('Belum terinstall (agy)');

  // Not-installed agents offer the guided terminal install instead of a
  // dead preset; the hint tells the user to come back and re-check.
  await page.getByTestId('acp-install-agy-acp').click();
  await expect(page.getByTestId('acp-terminal-hint')).toBeVisible();
  await page.getByTestId('acp-recheck').click();
  await expect(page.getByTestId('acp-terminal-hint')).toHaveCount(0);

  await page.getByTestId('acp-preset-codex-acp').click();
  await expect(page.getByTestId('profile-name')).toHaveValue('Codex (ChatGPT subscription)');
  await expect(page.getByTestId('profile-acp-adapter')).toHaveValue('codex-acp');
  await expect(page.getByTestId('acp-signin-hint')).toContainText('codex login');

  await page.getByTestId('save-profile').click();
  await expect(page.getByTestId('profile-row')).toHaveCount(4);
  await expect(page.getByTestId('profile-row').last()).toContainText('ACP: codex-acp');
  await page.getByTestId('test-connection').click();
  await expect(page.getByTestId('connection-result')).toContainText('Connected');

  // Guided sign-in opens the agent's own terminal flow; checking again
  // reloads the model list the signed-in agent reports.
  await page.getByTestId('acp-signin-codex-acp').click();
  await expect(page.getByTestId('acp-terminal-hint')).toBeVisible();
  await page.getByTestId('acp-recheck').click();
  await expect(page.getByTestId('model-row')).toHaveCount(1);
  await expect(page.getByTestId('model-row').first()).toContainText('default');

  // A manually typed adapter whose binary is missing fails with the binary
  // named, in the UI locale (ID here), not the raw Go message.
  await page.getByTestId('profile-name').fill('Antigravity Manual');
  await page.getByTestId('profile-acp-adapter').fill('agy-acp');
  await page.getByTestId('save-profile').click();
  await expect(page.getByTestId('profile-row')).toHaveCount(5);
  await page.getByTestId('test-connection').click();
  await expect(page.getByTestId('connection-result')).toContainText('tidak ditemukan');
  await expect(page.getByTestId('connection-result')).toContainText('agy');

  // Back in chat, the missing agent is marked and cannot be selected, while
  // the installed Codex profile stays selectable.
  await page.locator('[data-testid="connections-panel"] header button').click();
  await expect(page.getByTestId('connections-panel')).toHaveCount(0);
  await page.getByTestId('recent-conversation').first().click();
  const provider = page.getByTestId('provider-select');
  await expect(provider).toBeVisible();
  await expect(provider.locator('option', { hasText: 'Antigravity Manual' })).toBeDisabled();
  await expect(provider.locator('option', { hasText: 'Antigravity Manual' })).toContainText(
    'Belum terinstall (agy)',
  );
  await expect(
    provider.locator('option', { hasText: 'Codex (ChatGPT subscription)' }),
  ).toBeEnabled();
});

/** Every connection label follows the selected locale — no ID leakage in EN. */
test('connection panel is fully localized in English', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click(); // chat header owns the switch
  await expect(page.getByTestId('toggle-language')).toHaveText('EN');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-connections').click();
  await page.getByTestId('select-profile-profile-ok').click();
  await page.getByTestId('load-models').click();
  const panel = page.getByTestId('connections-panel');
  await expect(panel).toContainText('Connections');
  await expect(panel).toContainText('Limited support');
  await expect(panel).toContainText('Profiles');
  await expect(panel).toContainText('Add profile');
  await expect(panel).toContainText('Name');
  await expect(panel).toContainText('Kind');
  await expect(panel).toContainText('API key');
  await expect(panel).toContainText('Authentication');
  await expect(panel).toContainText('Extra headers');
  await expect(panel).toContainText('Save profile');
  await expect(panel).toContainText('Test connection');
  await expect(panel).toContainText('Load models');
  await expect(panel).not.toContainText('Koneksi');
  await expect(panel).not.toContainText('Tambah profil');
  await expect(panel).not.toContainText('Kunci API');
  await expect(panel).not.toContainText('Uji koneksi');
});
