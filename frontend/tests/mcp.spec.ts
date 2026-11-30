import { expect, test } from '@playwright/test';

/**
 * Seam 2: the Settings section lists MCP servers with status, test result and
 * discovered tools, and drives add -> test -> enable -> disable -> remove
 * through fake IPC. The token is submitted once and never rendered or stored
 * in the fake database (only an opaque reference is).
 */
test('MCP servers lifecycle in Settings', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-mcp').click();
  await expect(page.getByTestId('mcp-panel')).toBeVisible();

  const rows = page.getByTestId('mcp-server-row');
  await expect(rows).toHaveCount(2);

  await page.getByTestId('select-mcp-server-ok').click();
  await expect(page.getByTestId('mcp-status')).toHaveAttribute('data-status', 'enabled');
  await expect(page.getByTestId('mcp-tool-row')).toHaveCount(2);
  await page.getByTestId('mcp-test').click();
  await expect(page.getByTestId('mcp-test-result')).toContainText('Connected');

  await page.getByTestId('mcp-disable').click();
  await expect(page.getByTestId('mcp-status')).toHaveAttribute('data-status', 'disabled');
  await page.getByTestId('mcp-enable').click();
  await expect(page.getByTestId('mcp-status')).toHaveAttribute('data-status', 'enabled');

  await page.getByTestId('select-mcp-server-bad').click();
  // The fixture starts disabled; enable it first so a failed Test legitimately
  // yields error status (a disabled server never reports error).
  await page.getByTestId('mcp-enable').click();
  await page.getByTestId('mcp-test').click();
  await expect(page.getByTestId('mcp-test-result')).toContainText('Could not start');
  await expect(page.getByTestId('mcp-status')).toHaveAttribute('data-status', 'error');

  // Disabling after a failed test clears both the status/error banner and the
  // recorded result, so the failure text no longer survives in the result panel.
  await page.getByTestId('mcp-disable').click();
  await expect(page.getByTestId('mcp-status')).toHaveAttribute('data-status', 'disabled');
  await expect(page.getByTestId('mcp-server-error')).toHaveCount(0);
  await expect(page.getByTestId('mcp-test-result')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText('Could not start');

  // A new server stays disabled and its secret never reaches the UI or fake DB.
  await page.getByTestId('mcp-name').fill('My tools');
  await page.getByTestId('mcp-command').fill('/usr/bin/my-mcp');
  await page.getByTestId('mcp-env').fill('MCP_TOKEN');
  await page.getByTestId('mcp-token').fill('token-never-stored');
  await page.getByTestId('mcp-save').click();
  await expect(rows).toHaveCount(3);
  const added = page.getByTestId('mcp-server-row').last();
  await expect(added).toContainText('My tools');
  await expect(added.getByTestId('mcp-row-status')).toHaveAttribute('data-status', 'disabled');
  await expect(page.locator('body')).not.toContainText('token-never-stored');

  const persisted = await page.evaluate(() => localStorage.getItem('sasmita.mcp.v1') ?? '');
  expect(persisted).not.toContain('token-never-stored');
  expect(persisted).toContain('sasmita-mcp-');

  await page.getByTestId('mcp-remove').click();
  await expect(rows).toHaveCount(2);
});

/** Every MCP label follows the selected locale, including the hostile tool description treated as data. */
test('MCP panel is fully localized in English', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-mcp').click();
  const panel = page.getByTestId('mcp-panel');
  await expect(panel).toContainText('MCP servers');
  await expect(panel).toContainText('Add server');
  await expect(panel).toContainText('Command');
  await expect(panel).toContainText('Secret');
  await expect(panel).toContainText('Test server');
  await expect(panel).toContainText('Discovered tools');
  await expect(panel).not.toContainText('Tambah server');
  await expect(panel).not.toContainText('Perintah');
});
