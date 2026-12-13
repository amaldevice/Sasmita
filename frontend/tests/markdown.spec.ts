import { expect, test } from '@playwright/test';

// Report (long-form) is hidden from the Sidebar, so this UI flow is
// unreachable; it resumes unchanged when the nav entry returns.
const skipHiddenReport = (): void =>
  test.skip(true, 'Report hidden from Sidebar; dormant until re-enabled');

/**
 * Ticket #136: answers and report sections render structured Markdown, while
 * inline Source chips stay real buttons wired to the run's search results, and
 * a streaming answer keeps its newest lines clear of the composer dock.
 */
test('assistant answer renders markdown elements instead of raw syntax', async ({ page }) => {
  await page.goto('/?fake=1&markdown=1');
  await page.getByTestId('composer-input').fill('ringkas regulasi AI');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer.getByRole('heading', { name: 'Ringkasan' })).toBeVisible();
  await expect(answer.getByRole('heading', { name: 'Daftar periksa' })).toBeVisible();
  await expect(answer.locator('strong')).toHaveText('berkembang cepat');
  await expect(answer.locator('em')).toHaveText('diperhatikan');
  await expect(answer.locator('ol > li')).toHaveCount(3);
  await expect(answer.locator('ul > li')).toHaveCount(3);
  await expect(answer.locator('pre > code')).toContainText('evaluate("high-risk")');
  await expect(answer.locator('table th')).toHaveCount(2);
  await expect(answer.locator('table td')).toHaveCount(4);
  await expect(answer.locator('a[href="https://commission.europa.eu/ai"]')).toHaveText(
    'panduan resmi',
  );

  // The parser consumed the syntax instead of printing it.
  await expect(answer).not.toContainText('**berkembang cepat**');
  await expect(answer).not.toContainText('## Ringkasan');
  await expect(answer).not.toContainText('| Tahap |');
});

test('markdown never injects raw HTML from model output', async ({ page }) => {
  await page.goto('/?fake=1&markdown=1');
  await page.getByTestId('composer-input').fill('ringkas regulasi AI');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toContainText('<script>alert(1)</script>');
  await expect(answer).toContainText('<img src=x onerror=alert(1)>');
  await expect(answer.locator('script')).toHaveCount(0);
  await expect(answer.locator('img')).toHaveCount(0);
  // A javascript: link stays text; only safe protocols become anchors.
  await expect(answer.locator('a[href^="javascript"]')).toHaveCount(0);
  await expect(answer).toContainText('klik di sini');
});

test('inline citation markers stay clickable inside rendered markdown', async ({ page }) => {
  await page.goto('/?fake=1&markdown=1');
  await page.getByTestId('composer-input').fill('ringkas regulasi AI');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toBeVisible();
  await expect(page.getByTestId('cite-1')).toBeVisible();
  await expect(page.getByTestId('cite-2')).toBeVisible();
  // A marker inside a list item is still a button.
  await expect(answer.locator('ol > li').first().getByTestId('cite-2')).toBeVisible();
  // A marker with no matching source stays plain text.
  await expect(page.getByTestId('cite-99')).toHaveCount(0);

  await page.getByTestId('cite-1').click();
  await expect(page.getByTestId('source-1')).toHaveClass(/highlight/);
});

test('streaming keeps the newest lines clear of the composer dock', async ({ page }) => {
  await page.goto('/?fake=1&markdown=1&step=40');
  await page.getByTestId('composer-input').fill('ringkas regulasi AI');
  await page.getByTestId('send-button').click();

  const thread = page.getByTestId('thread');
  const dock = page.getByTestId('composer');
  await expect(page.getByTestId('streaming-answer')).toBeVisible();

  // While the answer streams, the thread follows the tail: the bottom of the
  // streamed content sits above the composer.
  await expect
    .poll(
      async () => {
        const box = await page.getByTestId('streaming-answer').boundingBox();
        const dockBox = await dock.boundingBox();
        if (!box || !dockBox) return false;
        return box.y + box.height <= dockBox.y + 1;
      },
      { timeout: 10_000 },
    )
    .toBe(true);

  await expect(page.getByTestId('streaming-answer')).toHaveCount(0, { timeout: 15_000 });

  const metrics = await thread.evaluate((el) => ({
    scrollTop: el.scrollTop,
    scrollHeight: el.scrollHeight,
    clientHeight: el.clientHeight,
  }));
  // The thread really overflowed and ended pinned to the bottom.
  expect(metrics.scrollHeight).toBeGreaterThan(metrics.clientHeight);
  expect(metrics.scrollTop + metrics.clientHeight).toBeGreaterThanOrEqual(metrics.scrollHeight - 4);

  const last = page.getByTestId('assistant-answer').last();
  const lastBox = await last.boundingBox();
  const dockBox = await dock.boundingBox();
  expect(lastBox && dockBox).toBeTruthy();
  expect(lastBox!.y + lastBox!.height).toBeLessThanOrEqual(dockBox!.y + 1);
});

test('report sections render markdown prose', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=100');
  await page.getByTestId('nav-report').click();
  await page.getByTestId('report-outline-title').nth(0).fill('Pendahuluan');
  await page.getByTestId('report-create').click();
  await page.getByTestId('report-approve').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 10_000 })
    .toBe('completed');

  const content = page.getByTestId('report-section-content').first();
  await expect(content.locator('strong')).toHaveText('Pendahuluan');
  await expect(content.locator('em')).toHaveText('singkat');
  await expect(content.locator('ul > li')).toHaveCount(2);
  await expect(content).not.toContainText('**Pendahuluan**');
});
