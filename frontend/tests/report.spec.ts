import { expect, test } from '@playwright/test';

// Report (long-form) is hidden from the Sidebar, so these UI flows are
// unreachable; they resume unchanged when the nav entry returns.
const skipHiddenReport = (): void =>
  test.skip(true, 'Report hidden from Sidebar; dormant until re-enabled');

/** Seam 2: a report is planned, approved, paused mid-draft and resumed with
 *  completed sections intact. The fake IPC persists tasks in localStorage, so
 *  the section list survives a reload just like the SQLite-backed Go seam. */
test('outline approval, section states, pause and resume', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=600');
  await page.getByTestId('nav-report').click();

  await expect(page.getByTestId('report-new')).toBeVisible();
  await page.getByTestId('report-title').fill('Laporan triwulan');
  const titles = page.getByTestId('report-outline-title');
  await titles.nth(0).fill('Pendahuluan');
  await titles.nth(1).fill('Metode');
  await page.getByTestId('report-budget-input').fill('5000');
  await page.getByTestId('report-create').click();

  await expect(page.getByTestId('report-status')).toHaveText('awaiting_outline');
  await expect(page.getByTestId('report-outline-item')).toHaveCount(2);
  await expect(page.getByTestId('report-budget-total')).toHaveText('5.000');

  await page.getByTestId('report-approve').click();
  await expect
    .poll(() => page.getByTestId('report-section').nth(0).getAttribute('data-state'), {
      timeout: 10_000,
    })
    .toBe('done');
  await expect(page.getByTestId('report-section').nth(0)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('report-budget-used')).not.toHaveText('0');

  await page.getByTestId('report-pause').click();
  await expect(page.getByTestId('report-status')).toHaveText('paused');
  await expect(page.getByTestId('report-section').nth(0)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('report-section')).toHaveCount(2);

  await page.getByTestId('report-resume').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 15_000 })
    .toBe('completed');
  for (const state of await page.getByTestId('report-section-state').allTextContents()) {
    expect(state).toBe('selesai');
  }
  await expect(page.getByTestId('report-section-content')).toHaveCount(2);
});

/** A reload mid-draft pauses the task like startup recovery, then resume
 *  finishes the remaining queued sections without repeating finished ones. */
test('report resumes at the next queued section after restart', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=600');
  await page.getByTestId('nav-report').click();
  const titles = page.getByTestId('report-outline-title');
  await titles.nth(0).fill('Pendahuluan');
  await titles.nth(1).fill('Metode');
  await page.getByTestId('report-add-outline').click();
  await titles.nth(2).fill('Kesimpulan');
  await page.getByTestId('report-create').click();
  await page.getByTestId('report-approve').click();
  await expect
    .poll(() => page.getByTestId('report-section').nth(0).getAttribute('data-state'), {
      timeout: 10_000,
    })
    .toBe('done');

  await page.reload();
  await page.getByTestId('nav-report').click();
  await expect(page.getByTestId('report-status')).toHaveText('paused');
  await expect(page.getByTestId('report-section').nth(0)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('report-section').nth(1)).toHaveAttribute('data-state', 'queued');

  await page.getByTestId('report-resume').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 15_000 })
    .toBe('completed');
  await expect(page.getByTestId('report-section-content')).toHaveCount(3);
});

/** R-09: a prompt alone is enough to plan a report. Empty outline entries are
 *  fine when the prompt is non-empty; the outline is derived from it. */
test('prompt-only outline creates a planned report', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=600');
  await page.getByTestId('nav-report').click();

  await page.getByTestId('report-title').fill('Kebun teh');
  await page.getByTestId('report-prompt').fill('Sejarah kebun teh.\nPanen dan pengolahan.');
  await page.getByTestId('report-create').click();

  await expect(page.getByTestId('report-status')).toHaveText('awaiting_outline');
  await expect(page.getByTestId('report-outline-item')).not.toHaveCount(0);
});

/** R-10: hitting the token budget pauses the task and says so, and the paused
 *  task offers an extend-budget control that lets drafting resume. */
test('budget exhaustion pauses with a notice and can be extended', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=100');
  await page.getByTestId('nav-report').click();
  const titles = page.getByTestId('report-outline-title');
  await titles.nth(0).fill('Pendahuluan');
  await titles.nth(1).fill('Metode');
  await page.getByTestId('report-budget-input').fill('50');
  await page.getByTestId('report-create').click();
  await page.getByTestId('report-approve').click();

  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 10_000 })
    .toBe('paused');
  await expect(page.getByTestId('report-notice')).toContainText('Anggaran');
  await expect(page.getByTestId('report-extend')).toBeVisible();

  await page.getByTestId('report-extend-input').fill('50000');
  await page.getByTestId('report-extend').click();
  await page.getByTestId('report-resume').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 15_000 })
    .toBe('completed');
});

/** R-11: a report run left behind by a reload never offers the chat Continue
 *  banner. Report runs resume from the report view, not the thread. */
test('report runs stay out of the chat interrupted banner', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=2000');
  await page.getByTestId('nav-report').click();
  await page.getByTestId('report-outline-title').nth(0).fill('Pendahuluan');
  await page.getByTestId('report-create').click();
  await page.getByTestId('report-approve').click();
  await expect(page.getByTestId('report-status')).toHaveText('drafting');

  await page.reload();
  await expect(page.getByTestId('interrupted-run')).toHaveCount(0);
});
/** Every new label is present in both locales (story #78). */
test('report labels are translated', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-report').click();
  await expect(page.getByTestId('report-new')).toHaveText('New report');
  await expect(page.getByTestId('report-add-outline')).toHaveText('Add section');
  await expect(page.getByTestId('report-budget-input')).toHaveAttribute(
    'aria-label',
    'Token budget',
  );
  await page.getByTestId('report-outline-title').nth(0).fill('Pendahuluan');
  await page.getByTestId('report-create').click();
  await expect(page.getByTestId('report-export')).toHaveText('Export report');
});

async function createFinishedReport(page: import('@playwright/test').Page): Promise<void> {
  await page.goto('/?fake=1&reportstep=100');
  await page.getByTestId('nav-report').click();
  await page.getByTestId('report-outline-title').nth(0).fill('Pendahuluan');
  await page.getByTestId('report-create').click();
  await page.getByTestId('report-approve').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 10_000 })
    .toBe('completed');
}

/** Regenerate, rewrite-selection and continue each append a version. The
 *  version the writer approved keeps its original bytes (ticket #87). */
test('editing a section appends versions and preserves the approved version', async ({ page }) => {
  skipHiddenReport();
  await createFinishedReport(page);

  await page.getByTestId('report-section-approve').click();
  await page.getByTestId('report-section-regenerate').click();
  await expect(page.getByTestId('report-section-version')).toHaveText(/Versi 2/);

  await page.getByTestId('report-rewrite-old').fill('ditulis ulang');
  await page.getByTestId('report-rewrite-new').fill('direvisi');
  await page.getByTestId('report-rewrite').click();
  await expect(page.getByTestId('report-section-version')).toHaveText(/Versi 3/);

  await page.getByTestId('report-continue-note').fill('tambah studi kasus');
  await page.getByTestId('report-continue').click();
  await expect(page.getByTestId('report-section-version')).toHaveText(/Versi 4/);

  const state = await page.evaluate(() =>
    JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}'),
  );
  const versions = state.generations[0].sections[0].versions;
  expect(versions).toHaveLength(4);
  expect(versions[0].approved).toBe(true);
  expect(versions[0].content).not.toContain('direvisi');
  expect(versions[1].content).toContain('ditulis ulang');
  expect(versions[2].content).toContain('direvisi');
  expect(versions[3].content).toContain('Lanjutan');
});

/** Resume mirrors the backend ResumeGeneration rule: only a paused or failed
 *  task can continue. A drafting task is already running, and completed or
 *  cancelled work is terminal. */
test('resume is offered only for paused and failed tasks', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=2000');
  await page.getByTestId('nav-report').click();
  await page.getByTestId('report-outline-title').nth(0).fill('Pendahuluan');
  await page.getByTestId('report-create').click();
  await expect(page.getByTestId('report-status')).toHaveText('awaiting_outline');
  await expect(page.getByTestId('report-resume')).toBeDisabled();

  await page.getByTestId('report-approve').click();
  await expect(page.getByTestId('report-status')).toHaveText('drafting');
  await expect(page.getByTestId('report-resume')).toBeDisabled();

  await page.getByTestId('report-pause').click();
  await expect(page.getByTestId('report-status')).toHaveText('paused');
  await expect(page.getByTestId('report-resume')).toBeEnabled();

  await page.getByTestId('report-resume').click();
  await expect
    .poll(() => page.getByTestId('report-status').textContent(), { timeout: 15_000 })
    .toBe('completed');
  await expect(page.getByTestId('report-resume')).toBeDisabled();

  // A failed task is resumable in the Go service, so the button must offer it.
  await page.evaluate(() => {
    const key = 'sasmita.fake.v1';
    const state = JSON.parse(localStorage.getItem(key) ?? '{}');
    state.generations[0].status = 'failed';
    localStorage.setItem(key, JSON.stringify(state));
  });
  await page.reload();
  await page.getByTestId('nav-report').click();
  await expect(page.getByTestId('report-status')).toHaveText('failed');
  await expect(page.getByTestId('report-resume')).toBeEnabled();
});

/** While a run streams, Pause and Cancel stay usable; section edits and export
 *  stay guarded so a synchronous edit cannot race the drafter (ticket #141). */
test('pause and cancel stay usable while a run streams', async ({ page }) => {
  skipHiddenReport();
  await page.goto('/?fake=1&reportstep=2000');
  await page.getByTestId('nav-report').click();
  const titles = page.getByTestId('report-outline-title');
  await titles.nth(0).fill('Pendahuluan');
  await titles.nth(1).fill('Metode');
  await page.getByTestId('report-add-outline').click();
  await titles.nth(2).fill('Kesimpulan');
  await page.getByTestId('report-create').click();
  await page.getByTestId('report-approve').click();
  await expect(page.getByTestId('report-status')).toHaveText('drafting');

  // Section 1 is finished while the run still drafts section 2: its edit
  // controls are visible but guarded.
  await expect(page.getByTestId('report-section').nth(0)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('report-pause')).toBeEnabled();
  await expect(page.getByTestId('report-cancel')).toBeEnabled();
  await expect(page.getByTestId('report-export')).toBeDisabled();
  await expect(page.getByTestId('report-section-approve').first()).toBeDisabled();
  await expect(page.getByTestId('report-section-regenerate').first()).toBeDisabled();
  await expect(page.getByTestId('report-continue').first()).toBeDisabled();

  await page.getByTestId('report-pause').click();
  await expect(page.getByTestId('report-status')).toHaveText('paused');
  // Nothing streams any more, so the document is editable again.
  await expect(page.getByTestId('report-section-approve').first()).toBeEnabled();
  await expect(page.getByTestId('report-export')).toBeEnabled();
});

/** Each export appends a version to one artifact; earlier exports survive. */
test('export produces a versioned artifact without overwriting earlier exports', async ({
  page,
}) => {
  skipHiddenReport();
  await createFinishedReport(page);

  await page.getByTestId('report-export').click();
  await expect(page.getByTestId('report-notice')).toContainText('artifact://export-');
  await page.getByTestId('report-export').click();
  await expect(page.getByTestId('report-notice')).toContainText('Versi 2');

  const state = await page.evaluate(() =>
    JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}'),
  );
  const exports = state.reportExports;
  expect(exports).toHaveLength(2);
  expect(exports[0].artifactId).toBe(exports[1].artifactId);
  expect(exports[0].version).toBe(1);
  expect(exports[1].version).toBe(2);
});
