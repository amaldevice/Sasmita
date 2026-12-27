import { expect, test } from '@playwright/test';

/**
 * Seam 2: Settings › Data shows the bytes held by canonical history,
 * artifacts and media, and a backup/restore round trip is recorded at the
 * IPC boundary. No archive bytes are rendered or stored in the fake database.
 */
test('Data section shows usage and round-trips a backup', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-data').click();
  const panel = page.getByTestId('data-panel');
  await expect(panel).toBeVisible();

  await expect(page.getByTestId('data-history-bytes')).toHaveText('2.0 MB');
  await expect(page.getByTestId('data-artifacts-bytes')).toHaveText('512.0 KB');
  await expect(page.getByTestId('data-media-bytes')).toHaveText('1.0 MB');
  await expect(page.getByTestId('data-total-bytes')).toHaveText('3.5 MB');

  await page.getByTestId('data-backup').click();
  await expect(page.getByTestId('data-status')).toContainText('Backup saved');
  const backedUp = await page.evaluate(() =>
    JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}'),
  );
  expect(backedUp.data.lastBackup.path).toContain('sasmita-backup-');
  expect(backedUp.data.lastBackup.counts.conversations).toBe(1);

  await page.getByTestId('data-restore').click();
  await expect(page.getByTestId('data-status')).toContainText('Data restored');
  const restored = await page.evaluate(() =>
    JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}'),
  );
  expect(restored.data.lastRestore.path).toBe(backedUp.data.lastBackup.path);
  expect(restored.data.lastRestore.counts.approvals).toBe(0);
});

/** A damaged archive is refused with one plain message, not a Go error dump. */
test('Data section refuses a damaged archive with a plain message', async ({ page }) => {
  await page.goto('/?fake=1&corrupt=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-data').click();
  await page.getByTestId('data-restore').click();

  const error = page.getByTestId('data-error');
  await expect(error).toContainText('cannot be restored');
  await expect(error).toContainText('damaged or incomplete');
  const state = await page.evaluate(() =>
    JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}'),
  );
  expect(state.data?.lastRestore ?? null).toBeNull();
});

/** Every new label and notice follows the selected locale. */
test('Data section is fully localized in English', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-data').click();

  const panel = page.getByTestId('data-panel');
  await expect(panel).toContainText('History');
  await expect(panel).toContainText('Artifacts');
  await expect(panel).toContainText('Media');
  await expect(panel).toContainText('Back up');
  await expect(panel).toContainText('Restore');
  await expect(panel).not.toContainText('Riwayat');
});

/** #269: restore failure copy is mapped from the Go error text — a failed
 *  swap, a restore refused while a run is active, and a damaged archive each
 *  get their own localized message (a unit test of the pure helper). */
test('restore error copy maps swap failure, active run, pending recovery and damaged archive', async () => {
  const { restoreErrorMessage } = await import('../src/lib/dataRestore');
  const copy = {
    invalid: 'invalid archive',
    swapFailed: 'swap failed',
    runActive: 'run active',
    needsRestart: 'needs restart',
  };
  expect(restoreErrorMessage(new Error('restore swap failed: disk'), copy)).toBe('swap failed');
  expect(restoreErrorMessage(new Error('cannot restore while a run is active'), copy)).toBe(
    'run active',
  );
  expect(
    restoreErrorMessage(new Error('restart the app before restoring again: journal'), copy),
  ).toBe('needs restart');
  expect(restoreErrorMessage(new Error('backup file is damaged'), copy)).toBe('invalid archive');
  expect(restoreErrorMessage('restore swap failed', copy)).toBe('swap failed');
});
