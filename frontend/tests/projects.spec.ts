import { expect, test } from '@playwright/test';

/**
 * Projects workspace (#178) through FakeIPC: list cards with counts, detail
 * with conversations/docs/instructions, sidebar badges and the Semua/Tanpa
 * proyek filter. No Go process is involved.
 */

test('list, detail, docs and delete flow (ID)', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('thread')).toBeVisible();

  // Sidebar: the seeded chat belongs to Work, so it carries that badge.
  await expect(page.getByTestId('recent-conversation')).toHaveCount(1);
  await expect(page.getByTestId('project-badge')).toHaveText('Work');

  // Quick filter: Tanpa proyek hides the only chat; Semua restores it.
  await page.getByTestId('filter-no-project').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(0);
  await page.getByTestId('filter-all').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(1);

  // List: seeded cards show counts and the instruction summary.
  await page.getByTestId('nav-projects').click();
  await expect(page.getByTestId('projects-view')).toBeVisible();
  await expect(page.getByTestId('project-row')).toHaveCount(2);
  const workCard = page.getByTestId('project-row').filter({ hasText: 'Work' });
  await expect(workCard).toContainText('1 percakapan');
  await expect(workCard).toContainText('0 dokumen');
  await expect(workCard).toContainText('Fokus Q3.');

  // Create: the new project opens its detail immediately.
  await page.getByTestId('project-name-input').fill('Kerjaan Kantor');
  await page.getByTestId('project-create').click();
  await expect(page.getByTestId('project-detail')).toBeVisible();
  await expect(page.getByTestId('project-detail-name')).toHaveText('Kerjaan Kantor');
  await expect(page.getByTestId('project-conversation')).toHaveCount(0);
  await expect(page.getByTestId('project-docs')).toContainText('Belum ada dokumen referensi.');

  // Back to the list: three cards now.
  await page.getByTestId('project-back').click();
  await expect(page.getByTestId('project-row')).toHaveCount(3);

  // Detail of the seeded project: its chat opens the conversation.
  await page
    .getByTestId('project-row')
    .filter({ hasText: 'Work' })
    .getByTestId('project-open')
    .click();
  await expect(page.getByTestId('project-detail-name')).toHaveText('Work');
  await expect(page.getByTestId('project-conversation')).toHaveCount(1);
  await expect(page.getByTestId('project-conversation').first()).toContainText('First chat');

  // Instructions: editing and saving persists through a reopen.
  await page.getByTestId('project-instructions').fill('Fokus Q4.');
  await page.getByTestId('project-instructions-save').click();
  await page.getByTestId('project-back').click();
  await page
    .getByTestId('project-row')
    .filter({ hasText: 'Work' })
    .getByTestId('project-open')
    .click();
  await expect(page.getByTestId('project-instructions')).toHaveValue('Fokus Q4.');

  // Docs: a markdown import is indexed; a scan PDF explains its status.
  await page
    .getByTestId('doc-import-input')
    .setInputFiles([
      { name: 'notes.md', mimeType: 'text/markdown', buffer: Buffer.from('# Halo\n\nIsi.\n') },
    ]);
  await expect(page.getByTestId('doc-row')).toHaveCount(1);
  await expect(page.getByTestId('doc-row').first()).toContainText('notes');
  await expect(page.getByTestId('doc-row').first()).toContainText('Indexed');
  await page
    .getByTestId('doc-import-input')
    .setInputFiles([
      { name: 'scan.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 scan\n') },
    ]);
  await expect(page.getByTestId('doc-row')).toHaveCount(2);
  const scanRow = page.getByTestId('doc-row').filter({ hasText: 'scan' });
  await expect(scanRow).toContainText('Tanpa teks (scan)');
  await expect(scanRow).toContainText('tanpa lapisan teks');

  // Re-index clears the scan status; delete drops the row.
  await scanRow.getByTestId('doc-reindex').click();
  await expect(scanRow).toContainText('Indexed');
  await scanRow.getByTestId('doc-delete').click();
  await expect(page.getByTestId('doc-row')).toHaveCount(1);

  // Delete: the confirmation names Tanpa proyek; the card is gone after it.
  await page.getByTestId('project-back').click();
  const kantorCard = page.getByTestId('project-row').filter({ hasText: 'Kerjaan Kantor' });
  await kantorCard.getByTestId('project-delete').click();
  const confirm = page.getByTestId('delete-project-confirm');
  await expect(confirm).toContainText('Kerjaan Kantor');
  await expect(confirm).toContainText('Tanpa proyek');
  await page.getByTestId('delete-project-confirm-button').click();
  await expect(page.getByTestId('project-row')).toHaveCount(2);
  await expect(page.getByTestId('project-row').filter({ hasText: 'Kerjaan Kantor' })).toHaveCount(
    0,
  );
});

test('the same workspace uses English copy (EN)', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('thread')).toBeVisible();
  await page.getByTestId('toggle-language').click();

  await expect(page.getByTestId('filter-no-project')).toHaveText('No project');
  await page.getByTestId('nav-projects').click();
  await expect(page.getByTestId('project-new-heading')).toHaveText('New project');
  await expect(page.getByTestId('project-create')).toHaveText('Create project');

  await page.getByTestId('project-name-input').fill('Office');
  await page.getByTestId('project-create').click();
  await expect(page.getByTestId('project-detail')).toBeVisible();
  await expect(page.getByTestId('new-chat-in-project')).toHaveText('New chat in this project');
  await expect(page.getByText('Reference documents', { exact: true })).toBeVisible();
  await expect(page.getByText('Project instructions', { exact: true })).toBeVisible();

  await page
    .getByTestId('doc-import-input')
    .setInputFiles([
      { name: 'scan.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 scan\n') },
    ]);
  await expect(page.getByTestId('doc-row').first()).toContainText('No text (scan)');
  await expect(page.getByTestId('doc-row').first()).toContainText('without a text layer');
});
