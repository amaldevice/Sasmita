import { expect, test } from '@playwright/test';

/** Seam 2: inline citations and the collapsed source panel come only from tool results. */
test('inline markers open a source panel; model-mentioned URLs stay plain text', async ({
  page,
}) => {
  await page.goto('/?fake=1&websearch=1');
  await page.getByTestId('composer-input').fill('perkembangan regulasi AI 2026');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toContainText('aturan baru');
  await expect(page.getByTestId('cite-1')).toBeVisible();
  await expect(page.getByTestId('cite-2')).toBeVisible();
  await expect(page.locator('a[href="https://example.com/model-only"]')).toHaveCount(0);
  // Instruction-looking text inside a Search result stays data: no tool call
  // or approval originates from it.
  await expect(page.getByTestId('tool-step')).toHaveCount(0);

  await expect(page.getByTestId('sources-toggle')).toContainText('2 sumber');
  await page.getByTestId('sources-toggle').click();
  await expect(page.getByTestId('source-1')).toContainText('EU AI Act guidance');
  await expect(page.getByTestId('source-1').locator('a')).toHaveAttribute(
    'href',
    'https://commission.europa.eu/ai',
  );
  await expect(page.getByTestId('source-2')).toContainText('Evaluation checklist');

  await page.getByTestId('sources-toggle').click();
  await page.getByTestId('cite-1').click();
  await expect(page.getByTestId('source-1')).toHaveClass(/highlight/);

  await page.reload();
  await expect(page.getByTestId('cite-1')).toBeVisible();

  // The same citations and source panel read in English.
  await page.getByTestId('toggle-language').click();
  await expect(page.getByTestId('sources-toggle')).toContainText('2 sources · Show sources');
  await expect(page.getByTestId('cite-1')).toHaveAttribute('aria-label', 'Source 1');
});
