import { expect, test } from '@playwright/test';

/**
 * Seam 2: when the bounded revision loop is exhausted, the recorded
 * `artifact.rejected` event must surface its reason next to the artifact.
 * The reason is data from the host, never a re-render of model-written code.
 */
test('exhausted revisions show the reason with the artifact in both languages', async ({
  page,
}) => {
  await page.goto('/?fake=1&revision=1');
  await page.getByTestId('composer-input').fill('fix the visual');
  await page.getByTestId('send-button').click();

  const rejection = page.getByTestId('artifact-rejection');
  await expect(rejection).toBeVisible();
  await expect(rejection).toContainText('Visual tidak berhasil diperbaiki');
  await expect(rejection).toContainText('3×');
  await expect(page.getByTestId('artifact-rejection-reason')).toHaveText(
    'artifact source is empty',
  );
  await expect(page.getByTestId('artifact-inline-spot')).toBeVisible();
  await expect(page.getByTestId('assistant-answer').locator('p')).toHaveText(
    'I could not fix the visual.',
  );

  await page.getByTestId('toggle-language').click();
  await expect(rejection).toContainText('The visual could not be fixed');
  await expect(page.getByTestId('artifact-rejection-reason')).toHaveText(
    'artifact source is empty',
  );
});
