import { expect, test, type Page } from '@playwright/test';

async function openSidebarMenuFor(page: Page, title: string) {
  const row = page.getByTestId('recent-conversation-item').filter({ hasText: title });
  await row.hover();
  await row.getByTestId('recent-conversation-menu').click();
  await expect(page.getByTestId('sidebar-conversation-menu')).toBeVisible();
}

test('recent chat inline rename saves on Enter and cancels on Escape without switching chats', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-new-chat').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(2);
  await expect(page.getByTestId('conversation-title')).toHaveText('Percakapan baru');

  // Edit the inactive chat ("First chat") directly from the sidebar.
  await openSidebarMenuFor(page, 'First chat');
  await page.getByTestId('sidebar-menu-rename').click();
  const input = page.getByTestId('sidebar-rename-input');
  await expect(input).toBeVisible();
  await expect(input).toHaveValue('First chat');

  // Escape discards the draft without saving or switching away from the active chat.
  await input.fill('Should be discarded');
  await input.press('Escape');
  await expect(page.getByTestId('sidebar-rename-input')).toHaveCount(0);
  await expect(
    page.getByTestId('recent-conversation').filter({ hasText: 'First chat' }),
  ).toBeVisible();
  await expect(page.getByTestId('conversation-title')).toHaveText('Percakapan baru');

  // Enter commits the new title and leaves the active chat unchanged.
  await openSidebarMenuFor(page, 'First chat');
  await page.getByTestId('sidebar-menu-rename').click();
  await page.getByTestId('sidebar-rename-input').fill('Renamed from sidebar');
  await page.getByTestId('sidebar-rename-input').press('Enter');
  await expect(page.getByTestId('sidebar-rename-input')).toHaveCount(0);
  // The row button also carries the project badge, so the title is a substring.
  await expect(
    page.getByTestId('recent-conversation').filter({ hasText: 'Renamed from sidebar' }),
  ).toContainText('Renamed from sidebar');
  await expect(
    page
      .getByTestId('recent-conversation')
      .filter({ hasText: 'Renamed from sidebar' })
      .getByTestId('project-badge'),
  ).toHaveText('Work');
  await expect(page.getByTestId('conversation-title')).toHaveText('Percakapan baru');
});

test('recent chat menu supports move to project, export, and confirmed delete from any view', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-new-chat').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(2);

  // Switch to Projects view so actions run outside the chat view.
  await page.getByTestId('nav-projects').click();
  await expect(page.getByTestId('projects-view')).toBeVisible();
  await expect(page.getByTestId('project-row').first()).toContainText('2 percakapan');

  // Move "First chat" out of its project.
  await openSidebarMenuFor(page, 'First chat');
  await page.getByTestId('sidebar-menu-move').click();
  await expect(page.getByTestId('sidebar-move-dialog')).toBeVisible();
  await page.getByTestId('sidebar-move-select').selectOption('');
  await page.getByTestId('sidebar-move-save').click();
  await expect(page.getByTestId('sidebar-move-dialog')).toHaveCount(0);
  await expect(page.getByTestId('project-row').first()).toContainText('1 percakapan');

  // Export "First chat" directly from the sidebar.
  await openSidebarMenuFor(page, 'First chat');
  await page.getByTestId('sidebar-menu-export').click();
  await expect(page.getByTestId('export-status')).toContainText('conv-1/conversation.md');

  // Delete "First chat" via confirmation dialog.
  await openSidebarMenuFor(page, 'First chat');
  await page.getByTestId('sidebar-menu-delete').click();
  await expect(page.getByTestId('delete-confirm')).toContainText('First chat');
  await page.getByTestId('delete-cancel').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(2);

  await openSidebarMenuFor(page, 'First chat');
  await page.getByTestId('sidebar-menu-delete').click();
  await page.getByTestId('delete-confirm-button').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(1);
  await expect(page.getByTestId('recent-conversation').first()).toContainText('Percakapan baru');
});

test('sidebar conversation menu uses translated English labels', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();

  await openSidebarMenuFor(page, 'First chat');
  await expect(page.getByTestId('sidebar-menu-rename')).toHaveText('Rename');
  await expect(page.getByTestId('sidebar-menu-move')).toHaveText('Move to project');
  await expect(page.getByTestId('sidebar-menu-export')).toHaveText('Export conversation');
  await expect(page.getByTestId('sidebar-menu-delete')).toHaveText('Delete conversation');
});
