import { expect, test } from '@playwright/test';

/**
 * Seam 2: Analis Data is selectable, its SQL is folded into the activity
 * timeline, and the query result renders through the existing table/chart UI
 * blocks. The fake IPC replays a recorded query_table run verbatim.
 */
test('analyst selects Analis Data and reads a table answer with its SQL', async ({ page }) => {
  await page.goto('/?fake=1&query=1&step=400');

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-analis-data').click();
  await expect(page.getByTestId('mode-chip')).toContainText('Analis Data');

  await page.getByTestId('composer-input').fill('Berapa total per bulan?');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('timeline-toggle')).toBeVisible();
  await page.getByTestId('timeline-toggle').click();
  await expect(page.getByTestId('tool-step').filter({ hasText: 'query_table' })).toHaveCount(2);
  await expect(page.getByTestId('tool-sql').first()).toContainText('SELECT month, SUM(total)');

  await expect(page.getByTestId('ui-table')).toBeVisible();
  await expect(page.getByTestId('ui-table')).toContainText('Feb');
  await expect(page.getByTestId('ui-block')).toContainText('Dihitung dari sales.csv');
});

/**
 * Seam 2 (#250): Clicking KPI metrics, chart bars, or table rows inline or in
 * the workbench updates the local SQL provenance inspector with 0 model calls,
 * stays consistent with local filters, survives reload, and uses tabular SF Mono
 * only on numbers and SQL.
 */
test('clicks on KPI, chart bar, and table row inspect SQL provenance locally without model calls', async ({
  page,
}) => {
  await page.goto('/?fake=1&query=1');

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-analis-data').click();

  await page.getByTestId('composer-input').fill('Analisis total per bulan');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('assistant-answer')).toContainText('Februari tertinggi.');
  const inlineBlock = page.getByTestId('thread').getByTestId('ui-block');
  const inspector = inlineBlock.getByTestId('sql-provenance');
  await expect(inspector).toBeVisible();
  await expect(inspector.getByTestId('sql-provenance-query')).toContainText(
    'SELECT month, SUM(total) AS total FROM sales GROUP BY month ORDER BY month',
  );
  await expect(inspector).toContainText('sales.csv');
  await expect(inspector).toContainText('sales');
  await expect(inspector).toContainText('3');

  // Monospace + tabular-nums applies only to SQL / numbers, not headings or filenames.
  const typography = await inspector.evaluate((el) => {
    const sql = el.querySelector('[data-testid="sql-provenance-query"]')!;
    const label = el.querySelector('[data-testid="sql-provenance-title"]')!;
    const sqlStyle = getComputedStyle(sql);
    const labelStyle = getComputedStyle(label);
    return {
      sqlMono: sqlStyle.fontFamily.toLowerCase(),
      sqlTabular: sqlStyle.fontVariantNumeric,
      labelMono: labelStyle.fontFamily.toLowerCase(),
    };
  });
  expect(typography.sqlMono).toMatch(/mono|menlo|sf mono/);
  expect(typography.sqlTabular).toContain('tabular-nums');
  expect(typography.labelMono).not.toMatch(/^ui-monospace/);

  const runsBeforeClick = await page.evaluate(() => {
    const stored = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}');
    return (stored.runs ?? []).length;
  });

  // Click KPI metric -> highlights & updates provenance selection with 0 model calls.
  const kpiMetric = inlineBlock.getByTestId('ui-kpi-metric').nth(0);
  await kpiMetric.click();
  await expect(kpiMetric).toHaveAttribute('data-selected', 'true');
  await expect(inspector.getByTestId('sql-provenance-selection')).toContainText('Total gabungan');

  // Click chart bar -> switches highlight to chart item.
  const febBar = inlineBlock.getByTestId('ui-chart-point').nth(1);
  await febBar.click();
  await expect(febBar).toHaveAttribute('data-selected', 'true');
  await expect(inspector.getByTestId('sql-provenance-selection')).toContainText('Feb');

  // Click table row -> highlights row and updates provenance selection.
  const janRow = inlineBlock.getByTestId('ui-table-row').nth(0);
  await janRow.click();
  await expect(janRow).toHaveAttribute('data-selected', 'true');
  await expect(inspector.getByTestId('sql-provenance-selection')).toContainText('Jan');

  const runsAfterClick = await page.evaluate(() => {
    const stored = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}');
    return (stored.runs ?? []).length;
  });
  expect(runsAfterClick).toBe(runsBeforeClick);

  // Local slider filter updates both chart points and table rows consistently with the bound query.
  await inlineBlock.getByTestId('ui-slider').evaluate((el: HTMLInputElement) => {
    el.value = '150';
    el.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await expect(inlineBlock.getByTestId('ui-chart-point')).toHaveCount(2);
  await expect(inlineBlock.getByTestId('ui-table-row')).toHaveCount(2);
  await expect(inspector).toContainText('2/3');

  // Expand to workbench and verify selection stays synchronized across inline and workbench.
  await inlineBlock.getByTestId('ui-block-expand').click();
  const workbenchBlock = page.getByTestId('artifact-panel').getByTestId('ui-block');
  await expect(workbenchBlock.getByTestId('sql-provenance-selection')).toContainText('Jan');
  await workbenchBlock.getByTestId('ui-table-row').nth(1).click();
  await expect(workbenchBlock.getByTestId('sql-provenance-selection')).toContainText('Mar');
  // #262: while docked, inline shows only the placeholder, not a second inspector.
  await expect(inlineBlock.getByTestId('ui-block-docked')).toBeVisible();
  await expect(inlineBlock.getByTestId('sql-provenance')).toHaveCount(0);
  // Closing the panel returns the block inline with the workbench selection.
  await page.getByTestId('artifact-panel').getByTestId('artifact-close').click();
  await expect(page.getByTestId('artifact-panel')).toHaveCount(0);
  await expect(inspector.getByTestId('sql-provenance-selection')).toContainText('Mar');

  // Wait for reload persistence, theme toggle, and English copy.
  await page.waitForTimeout(400);
  await page.reload();
  const reloadedInspector = page.getByTestId('thread').getByTestId('sql-provenance');
  await expect(reloadedInspector.getByTestId('sql-provenance-query')).toContainText(
    'SELECT month, SUM(total)',
  );

  await page.getByTestId('toggle-theme').click();
  await page.getByTestId('toggle-language').click();
  await expect(reloadedInspector).toContainText('SQL provenance');
});
