import { expect, test } from '@playwright/test';

/**
 * DESIGN.md: answer titles are set in the display serif, 30px in Chat and
 * 36–50px in Baca. The title is a real heading with ID/EN copy, not an eyebrow.
 */
test('answer title uses the Chat and Baca type scale', async ({ page }) => {
  await page.goto('/?fake=1&step=1');
  await page.getByTestId('composer-input').fill('apa itu fotosintesis');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('assistant-answer')).toBeVisible();
  const title = page.getByTestId('answer-title').first();
  await expect(title).toBeVisible();
  await expect(title).toHaveText('Jawaban');
  expect(await title.evaluate((el) => getComputedStyle(el).fontSize)).toBe('30px');
  expect(await title.evaluate((el) => getComputedStyle(el).fontFamily)).toMatch(/Gilda Display/);

  await page.getByTestId('view-baca').click();
  const bacaSize = parseFloat(await title.evaluate((el) => getComputedStyle(el).fontSize));
  expect(bacaSize).toBeGreaterThanOrEqual(36);
  expect(bacaSize).toBeLessThanOrEqual(50);

  await page.getByTestId('toggle-language').click();
  await expect(title).toHaveText('Answer');
});
