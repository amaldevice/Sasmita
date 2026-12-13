import { expect, test, type Page } from '@playwright/test';

/**
 * Seam 2: deletion is an explicit, confirmed user action. The confirmation
 * names the conversation and everything it owns; after it, the sidebar and
 * search see the new state immediately. No Go process is involved.
 */
async function searchFor(page: Page, query: string) {
  await page.getByTestId('nav-search').click();
  await page.getByTestId('search-input').fill(query);
  await page.getByTestId('search-submit').click();
}

async function storedConversations(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
      conversations?: { id: string }[];
    };
    return (state.conversations ?? []).map((conversation) => conversation.id);
  });
}

test('confirmation names the owned data; deleting updates sidebar and search (ID)', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-new-chat').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(2);

  await searchFor(page, 'baru');
  await expect(page.getByTestId('search-result')).toHaveCount(1);
  await page.getByTestId('search-result').first().click();

  await page.getByTestId('conversation-menu').click();
  await expect(page.getByTestId('delete-button')).toHaveText('Hapus percakapan');
  await page.getByTestId('delete-button').click();
  const confirm = page.getByTestId('delete-confirm');
  await expect(confirm).toContainText('Percakapan baru');
  await expect(confirm).toContainText('pesan');
  await expect(confirm).toContainText('run');
  await expect(confirm).toContainText('approval');
  await expect(confirm).toContainText('checkpoint');
  await expect(confirm).toContainText('artifact');
  await expect(confirm).toContainText('media');

  // Cancel leaves everything in place: nothing is deleted without the action.
  await page.getByTestId('delete-cancel').click();
  await expect(confirm).toHaveCount(0);
  await expect(page.getByTestId('recent-conversation')).toHaveCount(2);

  await page.getByTestId('conversation-menu').click();
  await page.getByTestId('delete-button').click();
  await page.getByTestId('delete-confirm-button').click();

  await expect(page.getByTestId('recent-conversation')).toHaveCount(1);
  // The remaining row keeps its project badge next to the title (#178).
  await expect(page.getByTestId('recent-conversation').first()).toContainText('First chat');
  await expect(
    page.getByTestId('recent-conversation').first().getByTestId('project-badge'),
  ).toHaveText('Work');
  expect(await storedConversations(page)).toEqual(['conv-1']);

  await searchFor(page, 'baru');
  await expect(page.getByTestId('search-result')).toHaveCount(0);
  await expect(page.getByTestId('search-empty')).toBeVisible();
});

test('the same deletion flow uses English copy (EN)', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-new-chat').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(2);

  await page.getByTestId('conversation-menu').click();
  await expect(page.getByTestId('delete-button')).toHaveText('Delete conversation');
  await page.getByTestId('delete-button').click();
  const confirm = page.getByTestId('delete-confirm');
  await expect(confirm).toContainText('New chat');
  await expect(confirm).toContainText(
    'messages, runs, approvals, checkpoints, artifacts and media',
  );
  await expect(confirm).toContainText('cannot be undone');

  await page.getByTestId('delete-confirm-button').click();
  await expect(page.getByTestId('recent-conversation')).toHaveCount(1);
  expect(await storedConversations(page)).toEqual(['conv-1']);

  await searchFor(page, 'New chat');
  await expect(page.getByTestId('search-result')).toHaveCount(0);
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
});
