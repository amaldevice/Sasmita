import { expect, test } from '@playwright/test';
import { initialSwitchState, isSwitchBusy, reduceSwitch } from '../src/lib/switchSelection';

/**
 * Ticket #128: the switch confirmation is a phase machine with a monotonic
 * request id. Rapid choices, double confirms, cancellation and estimate errors
 * all have one defined transition each.
 */
test('switch reducer discards stale estimates and applies a confirmation once', () => {
  const menu = reduceSwitch(initialSwitchState(), { type: 'TOGGLE', kind: 'mode' });
  expect(menu.phase).toBe('menu');

  const first = reduceSwitch(menu, { type: 'CHOOSE', kind: 'mode', value: 'riset' });
  const second = reduceSwitch(first, { type: 'CHOOSE', kind: 'mode', value: 'penulisan' });
  expect(second.requestId).toBeGreaterThan(first.requestId);

  const stale = reduceSwitch(second, {
    type: 'ESTIMATED',
    requestId: first.requestId,
    warn: true,
    tokens: 5000,
  });
  expect(stale).toBe(second);
  const fresh = reduceSwitch(second, {
    type: 'ESTIMATED',
    requestId: second.requestId,
    warn: true,
    tokens: 5000,
  });
  expect(fresh.phase).toBe('awaiting-confirm');
  expect(fresh.tokens).toBe(5000);

  const applying = reduceSwitch(fresh, { type: 'CONFIRM' });
  expect(applying.phase).toBe('applying');
  // A second click in the same frame cannot apply the choice twice.
  expect(reduceSwitch(applying, { type: 'CONFIRM' }).phase).toBe('applying');
  expect(reduceSwitch(applying, { type: 'APPLIED' }).phase).toBe('idle');
});

test('switch reducer cancels busy estimates and surfaces estimate failures', () => {
  let s = reduceSwitch(initialSwitchState(), { type: 'CHOOSE', kind: 'model', value: 'model-b' });
  expect(isSwitchBusy(s)).toBe(true);
  s = reduceSwitch(s, { type: 'CANCEL' });
  expect(s.phase).toBe('idle');

  s = reduceSwitch(s, { type: 'CHOOSE', kind: 'model', value: 'model-b' });
  const id = s.requestId;
  const failed = reduceSwitch(s, { type: 'ESTIMATE_FAILED', requestId: id, message: 'boom' });
  expect(failed.phase).toBe('error');
  expect(failed.error).toBe('boom');
  expect(reduceSwitch(failed, { type: 'CANCEL' }).phase).toBe('idle');

  // Toggling a chip while estimating invalidates the in-flight request.
  const toggled = reduceSwitch(s, { type: 'TOGGLE', kind: 'model' });
  expect(reduceSwitch(toggled, { type: 'ESTIMATED', requestId: id, warn: false, tokens: 0 })).toBe(
    toggled,
  );
});

/**
 * Seam 2: the composer chips list every built-in Mode, but only Modes whose
 * tools exist in this phase can be picked. Model and Mode choices live next to
 * the message box, not in a separate settings screen.
 */
test('composer chips list Modes, mark future ones, and switch model', async ({ page }) => {
  await page.goto('/?fake=1');

  await expect(page.getByTestId('mode-chip')).toBeVisible();
  await expect(page.getByTestId('model-chip')).toBeVisible();

  await page.getByTestId('mode-chip').click();
  const menu = page.getByTestId('mode-menu');
  await expect(menu).toBeVisible();
  await expect(menu.getByTestId('mode-option')).toHaveCount(5);
  await expect(page.getByTestId('mode-option-analis-data')).toBeEnabled();
  await expect(page.getByTestId('mode-option-analis-data')).not.toContainText('Segera hadir');
  await expect(page.getByTestId('mode-option-coding')).toBeDisabled();

  // Analis Data ships with query_table (ticket #74) and is now selectable.
  await page.getByTestId('mode-option-analis-data').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Analis Data');
  await expect(page.getByTestId('reread-warning')).toHaveCount(0);

  // A short conversation must not nag: the switch applies immediately.
  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-riset').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Riset');
  await expect(page.getByTestId('reread-warning')).toHaveCount(0);

  await page.getByTestId('model-chip').click();
  await expect(page.getByTestId('model-menu').getByTestId('model-option')).toHaveCount(2);
  // #88: the limited-support mark follows the selected model into the chip.
  await expect(page.getByTestId('model-option-model-b')).toContainText('Dukungan terbatas');
  await page.getByTestId('model-option-model-b').click();
  await expect(page.getByTestId('model-chip')).toContainText('model-b');
  await expect(page.getByTestId('model-chip')).toContainText('Dukungan terbatas');
});

/**
 * Seam 2: past ~4,000 tokens, changing Mode or model asks for confirmation
 * and states the estimated re-read cost. Cancelling keeps the old choice.
 */
test('long history warns with an estimated re-read before switching', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('composer-input').fill('a'.repeat(20000));
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toHaveCount(1);

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-penulisan').click();
  const warning = page.getByTestId('reread-warning');
  await expect(warning).toBeVisible();
  await expect(warning).toContainText('Dibaca ulang penuh');
  await expect(warning).toContainText(/\d/);

  await page.getByTestId('reread-cancel').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Chat');

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-penulisan').click();
  await page.getByTestId('reread-confirm').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Penulisan');
  await expect(page.getByTestId('reread-warning')).toHaveCount(0);
});

/** A double click on Confirm applies the pending choice exactly once. */
test('rapid double confirmation closes the warning and switches once', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('composer-input').fill('a'.repeat(20000));
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toHaveCount(1);

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-penulisan').click();
  const warning = page.getByTestId('reread-warning');
  await expect(warning).toBeVisible();

  const confirm = page.getByTestId('reread-confirm');
  await confirm.evaluate((el: HTMLButtonElement) => {
    el.click();
    el.click();
  });
  await expect(warning).toHaveCount(0);
  await expect(page.getByTestId('mode-chip')).toContainText('Penulisan');
});

/** The fake IPC can fail estimation on demand; the error has retry and dismiss. */
test('estimate failure shows an error and the choice can be retried', async ({ page }) => {
  await page.goto('/?fake=1&estimate=error');
  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-riset').click();

  const error = page.getByTestId('switch-estimate-error');
  await expect(error).toBeVisible();
  await expect(page.getByTestId('mode-chip')).toContainText('Chat');

  await page.getByTestId('switch-estimate-dismiss').click();
  await expect(error).toHaveCount(0);

  // A retry re-enters estimation and applies a fresh, successful response.
  await page.evaluate(() => {
    (window as unknown as { __estimateError?: boolean }).__estimateError = false;
  });
  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-riset').click();
  await expect(error).toHaveCount(0);
  await expect(page.getByTestId('mode-chip')).toContainText('Riset');
});
