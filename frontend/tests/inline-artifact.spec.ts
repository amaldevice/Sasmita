import { expect, test } from '@playwright/test';
import { parseInline, safeHref } from '../src/lib/markdown';

test('markdown turns artifact:// URIs into interactive chips without unsafe hrefs', () => {
  expect(safeHref('artifact://abc123')).toBeNull();

  const bare = parseInline('Explainer: **artifact://080bc66574d1c560a3be9bd468bd9f7e**');
  expect(bare).toEqual([
    { type: 'text', value: 'Explainer: ' },
    {
      type: 'strong',
      children: [
        {
          type: 'artifact',
          id: '080bc66574d1c560a3be9bd468bd9f7e',
          ref: 'artifact://080bc66574d1c560a3be9bd468bd9f7e',
          label: 'artifact://080bc66574d1c560a3be9bd468bd9f7e',
        },
      ],
    },
  ]);

  const linked = parseInline('See [explainer](artifact://abc123)');
  expect(linked).toEqual([
    { type: 'text', value: 'See ' },
    { type: 'artifact', id: 'abc123', ref: 'artifact://abc123', label: 'explainer' },
  ]);
});

test('Variant A renders inline iframe, moves single instance to side panel + fullscreen, and restores inline', async ({ page }) => {
  await page.goto('/?fake=1&tools=1');
  await page.getByTestId('composer-input').fill('Jelaskan dengan artifact');
  await page.getByTestId('send-button').click();

  const spot = page.getByTestId('artifact-inline-spot');
  await expect(spot).toBeVisible();
  await expect(spot).toHaveAttribute('data-state', 'live');
  await expect(spot.getByTestId('artifact-iframe')).toBeVisible();
  await expect(page.getByTestId('artifact-iframe')).toHaveCount(1);

  // Move single instance into the right side panel: inline becomes placeholder.
  await page.getByTestId('open-beside-chat').click();
  const panel = page.getByTestId('artifact-panel');
  await expect(panel).toBeVisible();
  await expect(panel).toHaveAttribute('data-state', 'side');
  await expect(spot).toHaveAttribute('data-state', 'in_panel');
  await expect(spot.getByTestId('artifact-in-panel-placeholder')).toBeVisible();
  await expect(spot.getByTestId('artifact-iframe')).toHaveCount(0);
  await expect(panel.getByTestId('artifact-iframe')).toHaveCount(1);
  await expect(page.getByTestId('artifact-iframe')).toHaveCount(1);

  // Full screen works in the right panel and collapsing returns the inline iframe.
  await page.getByTestId('artifact-fullscreen').click();
  await expect(panel).toHaveAttribute('data-state', 'fullscreen');
  await page.getByTestId('artifact-fullscreen').click();
  await expect(panel).toHaveAttribute('data-state', 'side');

  await page.getByTestId('inline-restore-here').click();
  await expect(panel).toHaveCount(0);
  await expect(spot).toHaveAttribute('data-state', 'live');
  await expect(spot.getByTestId('artifact-iframe')).toBeVisible();
  await expect(page.getByTestId('artifact-iframe')).toHaveCount(1);
});

test('persisted artifact survives reload and clickable artifact:// chip opens panel', async ({ page }) => {
  const now = new Date().toISOString();
  await page.addInitScript((stamp) => {
    const conv = {
      id: 'c-art',
      projectId: 'p1',
      title: 'LLM Pipeline',
      activeModeId: 'chat',
      createdAt: stamp,
      updatedAt: stamp,
    };
    localStorage.setItem('sasmita.fake.v1', JSON.stringify({
      conversations: [conv],
      details: {
        'c-art': {
          conversation: conv,
          messages: [
            { id: 'm1', conversationId: 'c-art', role: 'user', text: 'Create explainer', createdAt: stamp },
            {
              id: 'm2',
              conversationId: 'c-art',
              role: 'assistant',
              text: 'Here is the explainer: **artifact://abc123**',
              createdAt: stamp,
              runId: 'run-art-1',
            },
          ],
        },
      },
      runs: [{ runId: 'run-art-1', conversationId: 'c-art', status: 'completed', answer: 'Done' }],
      snapshots: {
        'run-art-1': {
          runId: 'run-art-1',
          conversationId: 'c-art',
          status: 'completed',
          answer: 'Here is the explainer: **artifact://abc123**',
          events: [],
        },
      },
      approvals: {},
      generations: [],
      projects: [{ id: 'p1', name: 'General', rootUri: '' }],
      data: {
        usage: { databaseBytes: 1024, artifactsBytes: 0, mediaBytes: 0, backupsBytes: 0, totalBytes: 1024 },
      },
    }));
  }, now);

  await page.goto('/?fake=1');
  const spot = page.getByTestId('artifact-inline-spot');
  await expect(spot).toBeVisible();
  await expect(spot).toHaveAttribute('data-state', 'live');
  await expect(spot.getByTestId('artifact-iframe')).toBeVisible();

  const chip = page.getByTestId('artifact-chip-abc123');
  await expect(chip).toBeVisible();
  await chip.click();
  await expect(page.getByTestId('artifact-panel')).toBeVisible();
  await expect(page.getByTestId('artifact-panel').getByTestId('artifact-iframe')).toBeVisible();

  // Reloading preserves both the inline artifact and the clickable chip.
  await page.reload();
  await expect(page.getByTestId('artifact-inline-spot')).toBeVisible();
  await expect(page.getByTestId('artifact-chip-abc123')).toBeVisible();
});

test('hovering answer anchors usage popover above composer dock', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('composer-input').fill('What is a context note?');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toBeVisible();
  await answer.hover();

  const popover = page.getByTestId('usage-popover');
  await expect(popover).toBeVisible();
  const popBox = await popover.boundingBox();
  const dockBox = await page.getByTestId('composer').boundingBox();
  expect(popBox).not.toBeNull();
  expect(dockBox).not.toBeNull();
  expect(popBox!.y + popBox!.height).toBeLessThanOrEqual(dockBox!.y + 1);
});
