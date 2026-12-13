import { expect, test } from '@playwright/test';

/**
 * Ticket #146: a reasoning model streams its Reasoning Trace live into a
 * collapsible panel, the trace is persisted with the turn, and a reload shows
 * it again without polluting the answer prose.
 */
test('live reasoning streams into a collapsible panel, separate from the answer', async ({
  page,
}) => {
  await page.goto('/?fake=1&reasoning=1&step=120');
  await page.getByTestId('composer-input').fill('hitung anggaran');
  await page.getByTestId('send-button').click();

  const trace = page.getByTestId('reasoning-trace');
  await expect(trace).toBeVisible();
  await expect(trace.getByTestId('reasoning-body')).toContainText('Pertama, baca anggaran');
  await expect(trace.getByTestId('reasoning-body')).toContainText('lalu bandingkan');
  // The panel is open while the run streams.
  await expect(trace).toHaveAttribute('open', '');

  // The trace is display-only: it never becomes part of the answer.
  const answer = page.getByTestId('streaming-answer').getByTestId('answer-text');
  await expect(answer).toContainText('Anggarannya cukup');
  await expect(answer).not.toContainText('Pertama, baca anggaran');

  // Collapsing is a native details toggle: the reloaded trace starts closed
  // and opens on a summary click.
  const persisted = page.getByTestId('assistant-answer').last().getByTestId('reasoning-trace');
  await expect(persisted).not.toHaveAttribute('open', '');
  await persisted.getByTestId('reasoning-summary').click();
  await expect(persisted).toHaveAttribute('open', '');
});

test('reloading a conversation restores the persisted Reasoning Trace per turn', async ({
  page,
}) => {
  await page.goto('/?fake=1&reasoning=1&step=30');
  await page.getByTestId('composer-input').fill('hitung anggaran');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toContainText('Anggarannya cukup');

  await page.reload();

  const persisted = page.getByTestId('assistant-answer').last();
  const prose = persisted.getByTestId('answer-text');
  await expect(prose).toContainText('Anggarannya cukup');
  await expect(prose).not.toContainText('Pertama, baca anggaran');

  const trace = persisted.getByTestId('reasoning-trace');
  await expect(trace).toBeVisible();
  // A reloaded trace starts collapsed; the content is still rendered.
  await expect(trace).not.toHaveAttribute('open', '');
  await expect(trace.getByTestId('reasoning-body')).toContainText('Pertama, baca anggaran');
  await expect(trace.getByTestId('reasoning-body')).toContainText('lalu bandingkan');
});
