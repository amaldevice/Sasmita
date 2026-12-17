import { expect, test } from '@playwright/test';

/**
 * Seam 2 (#248): ReadingPopover & ConceptCard lazy-load only when Baca view has
 * concept annotations, open/close via click/Enter/Esc with zero layout shift,
 * and evaluate comprehension checks locally with zero model calls.
 */
test('lazy loads ReadingPopover and ConceptCard only in Baca with zero layout shift and zero model calls', async ({
  page,
}) => {
  const loadedUrls: string[] = [];
  page.on('request', (req) => loadedUrls.push(req.url()));

  await page.goto('/?fake=1&ui=concepts');
  await page.getByTestId('composer-input').fill('Jelaskan elastisitas permintaan');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toContainText('elastisitas permintaan');
  // Quiet Inline in Chat view: no raw concept JSON block and no interactive popover loaded yet.
  await expect(answer).not.toContainText('"answerIndex"');
  await expect(answer.getByTestId('concept-term-elasticitas')).toHaveCount(0);
  expect(loadedUrls.some((u) => u.includes('ReadingPopover'))).toBe(false);

  // Switch to Baca view: interactive term becomes keyboard/click focusable and lazy-loads popover.
  await page.getByTestId('view-baca').click();
  const term = answer.getByTestId('concept-term-elasticitas');
  await expect(term).toBeVisible();
  await term.focus();
  await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished)));

  const secondParagraph = answer.locator('p').nth(1);
  const beforeBox = await secondParagraph.boundingBox();
  expect(beforeBox).not.toBeNull();

  // Open via keyboard Enter.
  await page.keyboard.press('Enter');

  const popover = page.getByTestId('reading-popover');
  await expect(popover).toBeVisible();
  await expect(popover.getByTestId('concept-card')).toContainText('Elastisitas permintaan');
  await expect(popover.getByTestId('concept-card')).toContainText(
    'Mengukur persentase perubahan jumlah yang diminta',
  );
  expect(loadedUrls.some((u) => u.includes('ReadingPopover'))).toBe(true);

  // Zero layout shift on surrounding prose when popover opens.
  const openBox = await secondParagraph.boundingBox();
  expect(openBox).toEqual(beforeBox);

  const runsBeforeQuiz = await page.evaluate(() => {
    const stored = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}');
    return (stored.runs ?? []).length;
  });

  // View-local 1-question check gives instant feedback with 0 model/run calls.
  await popover.getByTestId('concept-quiz-option').nth(0).click();
  const feedback = popover.getByTestId('concept-quiz-feedback');
  await expect(feedback).toBeVisible();
  await expect(feedback).toHaveAttribute('data-correct', 'true');
  await expect(feedback).toContainText('|E| = 20% / 10% = 2');

  const runsAfterQuiz = await page.evaluate(() => {
    const stored = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}');
    return (stored.runs ?? []).length;
  });
  expect(runsAfterQuiz).toBe(runsBeforeQuiz);

  // Pressing Escape closes the popover cleanly without leaving reading view or shifting layout.
  await page.keyboard.press('Escape');
  await expect(popover).toHaveCount(0);
  await expect(page.locator('.reading-column')).toHaveAttribute('data-view', 'baca');
  await expect(term).toBeFocused();
  const closedBox = await secondParagraph.boundingBox();
  expect(closedBox).toEqual(beforeBox);

  // Supports dark/light theme, ID/EN copy, reduced motion, click toggle, and Chat/Baca switch reset.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.getByTestId('toggle-theme').click();
  await page.getByTestId('toggle-language').click();
  await term.click();
  await expect(popover).toBeVisible();
  await expect(popover.getByTestId('concept-card')).toContainText('Quick check');

  // Switching back to Chat and returning to Baca does not resurrect the old popover.
  await page.getByTestId('view-chat').click();
  await expect(popover).toHaveCount(0);
  await page.getByTestId('view-baca').click();
  await expect(popover).toHaveCount(0);

  // Clicking the trigger twice opens then toggles closed cleanly.
  await term.click();
  await expect(popover).toBeVisible();
  await term.click();
  await expect(popover).toHaveCount(0);
});
