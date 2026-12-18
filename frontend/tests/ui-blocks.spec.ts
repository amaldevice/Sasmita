import { expect, test } from '@playwright/test';
import { initialCommitState, reduceCommit } from '../src/lib/uiblocks/commitState';
import { parseMermaid } from '../src/lib/uiblocks/mermaid';

/**
 * Ticket #128: a Tier 1 UI block commits view-local state through a small
 * debounce machine. A block id change cancels the pending patch so it cannot
 * land on a different block after a conversation switch.
 */
test('commit state cancels the pending patch when the block id changes', () => {
  let s = initialCommitState('b1');
  s = reduceCommit(s, { type: 'EDIT', blockId: 'b1', patch: { threshold: 3 } });
  expect(s.phase).toBe('dirty');

  s = reduceCommit(s, { type: 'RESET', blockId: 'b2' });
  expect(s).toMatchObject({ blockId: 'b2', phase: 'clean', patch: {} });

  s = reduceCommit(s, { type: 'EDIT', blockId: 'b2', patch: { showErrors: true } });
  s = reduceCommit(s, { type: 'FLUSH' });
  expect(s.phase).toBe('committing');
  s = reduceCommit(s, { type: 'SAVED' });
  expect(s.phase).toBe('saved');
});

/** Pure parser: linear chain layers nodes in order without leaking syntax. */
test('mermaid parser layers a linear chain in order', () => {
  const d = parseMermaid('A[Start] --> B[Round] --> C[End]');
  expect(d.nodes.map((n) => n.label)).toEqual(['Start', 'Round', 'End']);
  expect(d.edges.map((e) => [e.from, e.to])).toEqual([
    ['A', 'B'],
    ['B', 'C'],
  ]);
  expect(d.nodes.map((n) => n.layer)).toEqual([0, 1, 2]);
  expect(d.nodes[0].y).toBeLessThan(d.nodes[1].y);
  expect(d.nodes[1].y).toBeLessThan(d.nodes[2].y);
  for (const e of d.edges) {
    expect(e.path).toContain('M');
    expect(e.arrowPoints).not.toBe('');
  }
});

/** Pure parser: graph LR with diamond, labeled branches and a cycle. */
test('mermaid parser handles graph LR diamonds, labels and cycle back-edges', () => {
  const d = parseMermaid(
    ['graph LR', 'A[Start] --> B{Valid?}', 'B -->|Yes| C[End]', 'B -->|No| B', 'C --> A'].join(
      '\n',
    ),
  );
  expect(d.direction).toBe('LR');
  expect(d.nodes.map((n) => n.label)).toEqual(['Start', 'Valid?', 'End']);
  expect(d.nodes.find((n) => n.id === 'B')?.shape).toBe('diamond');
  for (const n of d.nodes) {
    expect(n.label).not.toContain('graph');
    expect(n.label).not.toContain('|');
    expect(n.label).not.toContain('-->');
  }
  expect(d.edges.map((e) => e.label)).toEqual([undefined, 'Yes', 'No', undefined, undefined]);
  expect(d.edges.map((e) => [e.from, e.to])).toContainEqual(['C', 'A']);
  expect(d.edges.map((e) => [e.from, e.to])).toContainEqual(['B', 'B']);
  const byId = Object.fromEntries(d.nodes.map((n) => [n.id, n]));
  expect(byId.A.x).toBeLessThan(byId.B.x);
  expect(byId.B.x).toBeLessThanOrEqual(byId.C.x);
  for (const e of d.edges) expect(e.path.startsWith('M')).toBe(true);
  expect(d.width).toBeGreaterThan(byId.C.x + byId.C.width / 2);
  expect(d.height).toBeGreaterThan(0);
});

/** Pure parser: shapes, chained edges, TB header, comments and directives ignored. */
test('mermaid parser handles shapes, chains and ignores directives', () => {
  const d = parseMermaid(
    [
      'flowchart TB',
      '%% a comment',
      'A(first) --> B((Two)) --> C[Three]',
      'D',
      'classDef hot fill:#000',
      'subgraph Group',
      'E -->|labelled| F',
      'end',
    ].join('\n'),
  );
  expect(d.direction).toBe('TB');
  const byId = Object.fromEntries(d.nodes.map((n) => [n.id, n]));
  expect(byId.A.shape).toBe('rounded');
  expect(byId.B.shape).toBe('circle');
  expect(byId.C.shape).toBe('rect');
  expect(byId.A.label).toBe('first');
  expect(byId.D.label).toBe('D');
  expect(byId.E.label).toBe('E');
  expect(d.edges.find((e) => e.from === 'E' && e.to === 'F')?.label).toBe('labelled');
  expect(d.nodes.map((n) => n.id)).not.toContain('classDef');
  expect(d.nodes.map((n) => n.id)).not.toContain('subgraph');
  expect(d.nodes.map((n) => n.id)).not.toContain('end');
  expect(byId.A.y).toBeLessThan(byId.B.y);
});

/** Pure parser: `-- text -->` edge labels and quoted labels. */
test('mermaid parser handles inline edge labels and quoted node labels', () => {
  const d = parseMermaid('A["Start now"] -- proceed --> B[End]');
  expect(d.nodes.map((n) => n.label)).toEqual(['Start now', 'End']);
  expect(d.edges[0].label).toBe('proceed');
});

test('mermaid parser reads the -- |label| --> pre-label syntax', () => {
  const d = parseMermaid('A[Start] -- |proceed here| --> B[End]');
  expect(d.edges).toHaveLength(1);
  expect(d.edges[0].label).toBe('proceed here');
  expect(d.edges[0].from).toBe('A');
  expect(d.edges[0].to).toBe('B');
});

test('mermaid layering visits each node of a diamond DAG once (no exponential blow-up)', () => {
  const lines: string[] = [];
  const diamonds = 24;
  lines.push('s0 --> a1');
  lines.push('s0 --> b1');
  for (let i = 1; i <= diamonds; i++) {
    lines.push(`a${i} --> s${i}`);
    lines.push(`b${i} --> s${i}`);
    if (i < diamonds) {
      lines.push(`s${i} --> a${i + 1}`);
      lines.push(`s${i} --> b${i + 1}`);
    }
  }
  const started = performance.now();
  const d = parseMermaid(lines.join('\n'));
  const elapsed = performance.now() - started;
  expect(elapsed).toBeLessThan(1000);
  expect(d.nodes).toHaveLength(3 * diamonds + 1);
  expect(new Set(d.nodes.map((n) => n.id)).size).toBe(d.nodes.length);
  expect(d.nodes.find((n) => n.id === `s${diamonds}`)?.layer).toBe(2 * diamonds);
});

test('mermaid wraps long node labels into lines sized to the capped node width', () => {
  const long = 'Menyiapkan laporan perbandingan hasil pengukuran kualitas udara di lima kota besar';
  const d = parseMermaid(`A[${long}] --> B[End]`);
  const node = d.nodes.find((n) => n.id === 'A')!;
  expect(node.width).toBeLessThanOrEqual(200);
  expect(node.labelLines.length).toBeGreaterThan(1);
  expect(node.labelLines.join(' ')).toBe(long);
  for (const line of node.labelLines) expect(line.length * 7).toBeLessThanOrEqual(node.width - 16);
  expect(node.height).toBeGreaterThan(38);
});

/**
 * Seam 2: a recorded ui.block stream renders Tier 1 components with direct
 * labels, no colour-box legend, and no big-number + small-label rows.
 */
test('renders chart, table, mermaid, KPI and math with direct labels', async ({ page }) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Tampilkan visual');
  await page.getByTestId('send-button').click();

  const block = page.getByTestId('ui-block');
  await expect(block).toBeVisible();
  await expect(block).toContainText('Compare deterministic and stochastic rounding.');
  await expect(block.getByTestId('ui-chart')).toBeVisible();
  await expect(block.getByTestId('ui-chart-point')).toHaveCount(3);
  await expect(block.getByTestId('ui-chart')).toContainText('Error by threshold');
  await expect(block.getByTestId('ui-table')).toBeVisible();
  // Rows come from the bounded artifact data API, not inline spec values.
  await expect(block.getByTestId('ui-table').locator('tbody tr')).toHaveCount(5);
  await expect(block.getByTestId('ui-mermaid-node')).toHaveCount(3);
  await expect(block.getByTestId('ui-mermaid')).toContainText('Start');
  const mermaid = block.getByTestId('ui-mermaid');
  await expect(mermaid.locator('svg')).toBeVisible();
  await expect(mermaid.locator('svg polygon.node-shape')).toHaveCount(1);
  await expect(mermaid.locator('svg path')).not.toHaveCount(0);
  await expect(mermaid).toContainText('Yes');
  await expect(mermaid).not.toContainText('graph LR');
  await expect(mermaid).not.toContainText('|Yes|');
  await expect(block.getByTestId('ui-kpi-metric')).toHaveCount(2);
  await expect(block.getByTestId('ui-math')).toContainText('E = mc^2');
  await expect(page.getByTestId('legend')).toHaveCount(0);
});

/** View-local controls update the visual immediately and persist debounced. */
test('sliders, tabs and toggles work without a model call', async ({ page }) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Ubah parameter');
  await page.getByTestId('send-button').click();

  // Wait for the terminal reload so the interaction targets the persisted block.
  await expect(page.getByTestId('assistant-answer')).toContainText('Lihat visual berikut.');
  const block = page.getByTestId('ui-block');
  await expect(block.getByTestId('ui-chart-point')).toHaveCount(3);

  await block.getByTestId('ui-slider').evaluate((el: HTMLInputElement) => {
    el.value = '3';
    el.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await expect(block.getByTestId('ui-chart-point')).toHaveCount(1);
  await expect(block.getByTestId('ui-control-slider')).toContainText('3');

  await block.getByTestId('ui-tab-sample').click();
  await expect(block.getByTestId('ui-chart')).toContainText('(sample)');
  await block.getByTestId('ui-toggle').check();
  await expect(block.getByTestId('ui-local-note')).toBeVisible();

  await page.waitForTimeout(450);
  const recorded = await page.evaluate(() => {
    const stored = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}');
    const runId = stored.runs?.[0]?.runId as string;
    const events = stored.snapshots?.[runId]?.events as {
      type: string;
      payload: { patch?: Record<string, unknown> };
    }[];
    return {
      states: events.filter((event) => event.type === 'ui.state'),
      deltas: events.filter((event) => event.type === 'model.text_delta'),
    };
  });
  expect(recorded.states.length).toBeGreaterThan(0);
  expect(recorded.states.at(-1)?.payload.patch).toEqual({ showErrors: true });
  expect(recorded.deltas).toHaveLength(1);
});

/** Two edits inside one debounce window collapse to a single final patch. */
test('a superseded edit is never persisted', async ({ page }) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Ubah parameter');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toContainText('Lihat visual berikut.');

  // Both commits must happen in one browser task: two separate Playwright
  // actions let the 300 ms debounce expire between them.
  await page.evaluate(() => {
    const block = document.querySelector('[data-testid="ui-block"]');
    const slider = block?.querySelector<HTMLInputElement>('[data-testid="ui-slider"]');
    const tab = block?.querySelector<HTMLButtonElement>('[data-testid="ui-tab-sample"]');
    if (!slider || !tab) throw new Error('UI controls not found');
    slider.value = '3';
    slider.dispatchEvent(new Event('input', { bubbles: true }));
    tab.click();
  });
  await page.waitForTimeout(450);

  const patches = await page.evaluate(() => {
    const stored = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}');
    const runId = stored.runs?.[0]?.runId as string;
    const events = stored.snapshots?.[runId]?.events as {
      type: string;
      payload: { patch?: Record<string, unknown> };
    }[];
    return events.filter((event) => event.type === 'ui.state').map((event) => event.payload.patch);
  });
  expect(patches).toHaveLength(1);
  expect(patches[0]).not.toHaveProperty('threshold');
});

/** The stored spec (and its artifact reference) survives a reload. */
test('re-renders the block from stored spec after reload', async ({ page }) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Simpan visual');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('ui-block')).toBeVisible();

  await page.reload();
  await expect(page.getByTestId('ui-block')).toBeVisible();
  await expect(page.getByTestId('ui-block')).toContainText('Rounding explorer');
  await expect(page.getByTestId('ui-block').getByTestId('ui-chart-point')).toHaveCount(3);
  await expect(
    page.getByTestId('ui-block').getByTestId('ui-table').locator('tbody tr'),
  ).toHaveCount(5);
});

/** Invalid specs fail closed to text; the agent's textual answer is preserved. */
test('invalid spec falls back to text while preserving the answer', async ({ page }) => {
  await page.goto('/?fake=1&ui=fallback');
  await page.getByTestId('composer-input').fill('Coba visual');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('ui-block-fallback')).toContainText('unknown component type');
  await expect(page.getByTestId('ui-block')).toHaveCount(0);
  await expect(page.getByTestId('assistant-answer')).toContainText('jawaban ini tetap tersimpan');
});

/** #246: Tier 1 narrative components render with 1px borders, citations, timeline, and reload. */
test('renders callout, evidence_strip and timeline inline and survives reload', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=narrative');
  await page.getByTestId('composer-input').fill('Analisis celah margin Q4');
  await page.getByTestId('send-button').click();

  const block = page.getByTestId('ui-block');
  await expect(block).toBeVisible();

  const callout = block.getByTestId('ui-callout');
  await expect(callout).toBeVisible();
  await expect(callout).toHaveAttribute('data-tone', 'warning');
  await expect(callout).toContainText('Celah data');
  await expect(callout).toContainText('Sheet Q4 tidak mencantumkan kolom subsidi ongkir');

  // DESIGN.md: callout uses a 1px perimeter border, never a thick >1px left/right accent bar.
  const borders = await callout.evaluate((el) => {
    const cs = getComputedStyle(el);
    return [cs.borderTopWidth, cs.borderRightWidth, cs.borderBottomWidth, cs.borderLeftWidth];
  });
  expect(borders).toEqual(['1px', '1px', '1px', '1px']);

  const strip = block.getByTestId('ui-evidence-strip');
  await expect(strip).toBeVisible();
  const evidenceItems = strip.getByTestId('ui-evidence-item');
  await expect(evidenceItems).toHaveCount(2);
  await expect(evidenceItems.nth(0)).toContainText('penjualan_nusantara.xlsx');
  await expect(evidenceItems.nth(0)).toContainText('Sheet Q4');
  await expect(evidenceItems.nth(1)).toContainText('Hal. 13');

  // Clicking a citation selects/highlights it cleanly (keyboard + pointer accessible).
  await evidenceItems.nth(1).click();
  await expect(evidenceItems.nth(1)).toHaveAttribute('aria-pressed', 'true');
  await expect(evidenceItems.nth(0)).toHaveAttribute('aria-pressed', 'false');

  const timeline = block.getByTestId('ui-timeline');
  await expect(timeline).toBeVisible();
  const steps = timeline.getByTestId('ui-timeline-step');
  await expect(steps).toHaveCount(3);
  await expect(steps.nth(0)).toHaveAttribute('data-status', 'done');
  await expect(steps.nth(1)).toHaveAttribute('data-status', 'current');
  await expect(steps.nth(2)).toHaveAttribute('data-status', 'pending');

  // Reload from Canonical history re-renders all three components identically.
  await page.reload();
  const reloaded = page.getByTestId('ui-block');
  await expect(reloaded.getByTestId('ui-callout')).toBeVisible();
  await expect(reloaded.getByTestId('ui-evidence-item')).toHaveCount(2);
  await expect(reloaded.getByTestId('ui-timeline-step')).toHaveCount(3);

  // Dark/Light and ID/EN toggles keep narrative components rendered cleanly.
  await page.getByTestId('toggle-theme').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.getByTestId('toggle-language').click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await expect(reloaded.getByTestId('ui-callout')).toBeVisible();
  await expect(reloaded.getByTestId('ui-evidence-item')).toHaveCount(2);
  await expect(reloaded.getByTestId('ui-timeline-step')).toHaveCount(3);

  // #246 narrative blocks can also expand into the workbench and close back inline.
  await reloaded.getByTestId('ui-block-expand').click();
  const panel = page.getByTestId('artifact-panel');
  await expect(panel.getByTestId('ui-callout')).toBeVisible();
  await expect(panel.getByTestId('ui-evidence-item')).toHaveCount(2);
  await expect(panel.getByTestId('ui-timeline-step')).toHaveCount(3);
  await panel.getByTestId('artifact-close').click();
  await expect(panel).toHaveCount(0);
});

/** #245: Expanding a Tier 1 UI block opens the right workbench, collapses sidebar to rail, and syncs edits across inline, workbench, and reload. */
test('UI block expands into right workbench, collapses sidebar to rail, and syncs state across reload', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Analisis rounding explorer');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('assistant-answer')).toContainText('Lihat visual berikut.');
  const sidebar = page.getByTestId('sidebar');
  await expect(sidebar).toHaveAttribute('data-state', 'expanded');

  const inlineBlock = page.getByTestId('thread').getByTestId('ui-block');
  const expandBtn = inlineBlock.getByTestId('ui-block-expand');
  await expect(expandBtn).toBeVisible();
  await expect(expandBtn).toHaveAttribute('aria-expanded', 'false');
  await expandBtn.click();

  // Workbench panel opens on the right and sidebar collapses to the 64px rail.
  const panel = page.getByTestId('artifact-panel');
  await expect(panel).toBeVisible();
  await expect(expandBtn).toHaveAttribute('aria-expanded', 'true');
  await expect(panel).toHaveAttribute('data-kind', 'ui-block');
  await expect(sidebar).toHaveAttribute('data-state', 'rail');
  await expect(async () => {
    const sidebarBox = await sidebar.boundingBox();
    expect(sidebarBox?.width).toBeCloseTo(64, 0);
  }).toPass();

  const workbenchBlock = panel.getByTestId('ui-block');
  await expect(workbenchBlock).toBeVisible();
  await expect(workbenchBlock.getByTestId('ui-chart-point')).toHaveCount(3);

  // #262: while docked, the inline instance shows only head + placeholder.
  await expect(inlineBlock.getByTestId('ui-block-docked')).toBeVisible();
  await expect(inlineBlock.getByTestId('ui-block-docked')).toContainText(
    'Visual ini sedang dibuka di panel kerja',
  );
  await expect(inlineBlock.getByTestId('ui-chart-point')).toHaveCount(0);
  await expect(expandBtn).toHaveAttribute('aria-label', 'Kembalikan ke chat');

  // Edit view-local controls inside the workbench: slider, tab, and toggle.
  // Let each debounced UI state commit flush (`data-commit-state="saved"`) so Canonical history keeps all three.
  await workbenchBlock.getByTestId('ui-slider').evaluate((el: HTMLInputElement) => {
    el.value = '3';
    el.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await expect(workbenchBlock.getByTestId('ui-chart-point')).toHaveCount(1);
  await expect(inlineBlock.getByTestId('ui-chart-point')).toHaveCount(0);
  await expect(workbenchBlock).toHaveAttribute('data-commit-state', 'saved');

  await workbenchBlock.getByTestId('ui-tab-sample').click();
  await expect(inlineBlock.getByTestId('ui-block-docked')).toBeVisible();
  await expect(workbenchBlock).toHaveAttribute('data-commit-state', 'saved');

  await workbenchBlock.getByTestId('ui-toggle').check();
  await expect(inlineBlock.getByTestId('ui-local-note')).toHaveCount(0);
  await expect(workbenchBlock).toHaveAttribute('data-commit-state', 'saved');

  // Reload from Canonical history preserves every persisted control edit.
  await page.reload();
  const reloadedInline = page.getByTestId('thread').getByTestId('ui-block');
  await expect(reloadedInline.getByTestId('ui-chart-point')).toHaveCount(1);
  await expect(reloadedInline.getByTestId('ui-chart')).toContainText('(sample)');
  await expect(reloadedInline.getByTestId('ui-local-note')).toBeVisible();

  // Re-open workbench with keyboard and test Escape (DISMISS_TOP) fullscreen -> side -> closed.
  const reloadedExpand = reloadedInline.getByTestId('ui-block-expand');
  await reloadedExpand.focus();
  await page.keyboard.press('Enter');
  await expect(panel).toBeVisible();
  await expect(sidebar).toHaveAttribute('data-state', 'rail');
  await expect(panel.getByTestId('ui-block').getByTestId('ui-chart-point')).toHaveCount(1);

  await panel.getByTestId('artifact-fullscreen').click();
  await expect(panel).toHaveAttribute('data-state', 'fullscreen');
  await page.keyboard.press('Escape');
  await expect(panel).toHaveAttribute('data-state', 'side');
  await page.keyboard.press('Escape');
  await expect(panel).toHaveCount(0);
  await expect(sidebar).toHaveAttribute('data-state', 'expanded');

  // Close button and reduced-motion also expand and return inline cleanly.
  // Closing immediately after an edit (before 300ms debounce) still flushes to Canonical history.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await reloadedExpand.click();
  await expect(panel).toBeVisible();
  await expect(sidebar).toHaveAttribute('data-state', 'rail');
  await panel.getByTestId('ui-block').getByTestId('ui-toggle').uncheck();
  await panel.getByTestId('artifact-close').click();
  await expect(panel).toHaveCount(0);
  await expect(sidebar).toHaveAttribute('data-state', 'expanded');
  await expect(reloadedInline.getByTestId('ui-local-note')).toHaveCount(0);

  await page.reload();
  await expect(
    page.getByTestId('thread').getByTestId('ui-block').getByTestId('ui-local-note'),
  ).toHaveCount(0);
});

/** #247: follow_ups & guided_form trigger normal StartRun without double-submit and disable on older Turns across reload. */
test('follow_ups and guided_form send a new Turn without duplicate runs and disable after Turn advances', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=actions');
  await page.getByTestId('composer-input').fill('Mulai audit Q4');
  await page.getByTestId('send-button').click();

  const firstBlock = page.getByTestId('thread').getByTestId('ui-block').first();
  await expect(firstBlock.getByTestId('ui-follow-ups')).toBeVisible();
  await expect(firstBlock.getByTestId('ui-guided-form')).toBeVisible();
  const chips = firstBlock.getByTestId('ui-follow-up-chip');
  await expect(chips).toHaveCount(3);
  await expect(chips.nth(0)).toBeEnabled();

  // Rapid double-click on a follow-up chip dispatches only one StartRun Turn.
  await chips.nth(0).evaluate((btn: HTMLButtonElement) => {
    btn.click();
    btn.click();
  });

  await expect(page.getByTestId('user-message')).toHaveCount(2);
  await expect(page.getByTestId('user-message').nth(1)).toContainText(
    'Bandingkan subsidi ongkir Medan Q3 vs Q4',
  );
  // Wait for second Turn completion.
  await expect(page.getByTestId('assistant-answer')).toHaveCount(2);

  // Previous Turn's chips and form controls are now disabled, even after reload.
  await expect(chips.nth(0)).toBeDisabled();
  await expect(firstBlock.getByTestId('ui-guided-form-submit')).toBeDisabled();

  await page.reload();
  const reloadedFirst = page.getByTestId('thread').getByTestId('ui-block').first();
  await expect(reloadedFirst.getByTestId('ui-follow-up-chip').nth(0)).toBeDisabled();
  await expect(reloadedFirst.getByTestId('ui-guided-form-submit')).toBeDisabled();
});

test('guided_form submits structured parameter Turn and respects ID/EN, light theme, and send gate', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=actions');
  await page.getByTestId('composer-input').fill('Audit awal');
  await page.getByTestId('send-button').click();

  const block = page.getByTestId('thread').getByTestId('ui-block').first();
  const form = block.getByTestId('ui-guided-form');
  await expect(form).toBeVisible();

  await form.getByTestId('ui-form-field-period').selectOption('Q3');
  await form.getByTestId('ui-form-field-branch').fill('Medan');
  await form.getByTestId('ui-form-field-cap').fill('20');
  await form.getByTestId('ui-guided-form-submit').click();

  await expect(page.getByTestId('user-message')).toHaveCount(2);
  await expect(page.getByTestId('user-message').nth(1)).toContainText(
    'Jalankan audit dengan filter:',
  );
  await expect(page.getByTestId('user-message').nth(1)).toContainText('Periode: Q3');
  await expect(page.getByTestId('user-message').nth(1)).toContainText('Cabang: Medan');
  await expect(page.getByTestId('user-message').nth(1)).toContainText('Batas selisih (%): 20');
  await expect(page.getByTestId('assistant-answer')).toHaveCount(2);

  // Dark/light and EN locale keep older disabled form readable cleanly.
  await page.getByTestId('toggle-theme').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.getByTestId('toggle-language').click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await expect(form).toBeVisible();
});

/** #260 Quiet Inline: thread block is hairline-only; workbench block has no border/background of its own. */
test('Quiet Inline: ui-block in thread is hairline-only and in workbench is borderless', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=narrative');
  await page.getByTestId('composer-input').fill('Analisis celah margin Q4');
  await page.getByTestId('send-button').click();

  const block = page.getByTestId('thread').getByTestId('ui-block');
  await expect(block).toBeVisible();

  const threadStyles = await block.evaluate((el) => {
    const cs = getComputedStyle(el);
    return {
      top: cs.borderTopWidth,
      right: cs.borderRightWidth,
      bottom: cs.borderBottomWidth,
      left: cs.borderLeftWidth,
      background: cs.backgroundColor,
      radius: cs.borderTopLeftRadius,
    };
  });
  expect(threadStyles).toEqual({
    top: '1px',
    right: '0px',
    bottom: '1px',
    left: '0px',
    background: 'rgba(0, 0, 0, 0)',
    radius: '0px',
  });

  // Workbench instance: .panel-body already provides padding and surface.
  await block.getByTestId('ui-block-expand').click();
  const workbenchBlock = page.getByTestId('artifact-panel').getByTestId('ui-block');
  await expect(workbenchBlock).toBeVisible();
  const workbenchStyles = await workbenchBlock.evaluate((el) => {
    const cs = getComputedStyle(el);
    return {
      top: cs.borderTopWidth,
      right: cs.borderRightWidth,
      bottom: cs.borderBottomWidth,
      left: cs.borderLeftWidth,
      background: cs.backgroundColor,
    };
  });
  expect(workbenchStyles).toEqual({
    top: '0px',
    right: '0px',
    bottom: '0px',
    left: '0px',
    background: 'rgba(0, 0, 0, 0)',
  });
  await page.getByTestId('artifact-panel').getByTestId('artifact-close').click();

  // Light theme: the --line hairline stays visible on the light --ground.
  await page.getByTestId('toggle-theme').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  const lightStyles = await block.evaluate((el) => {
    const cs = getComputedStyle(el);
    return { top: cs.borderTopWidth, color: cs.borderTopColor };
  });
  expect(lightStyles.top).toBe('1px');
  expect(lightStyles.color).toBe('rgb(229, 220, 220)');
});

/**
 * #260: no nested cards. Inside a ui-block, no element may have a >=1px border
 * on all four sides plus a non-transparent background while also having such an
 * ancestor. Controls (button/input/select/textarea), leaflet internals, and
 * tiny badge/dot markers are not cards (issue point 5).
 */
for (const fixture of ['narrative', 'actions', 'map', 'quotecheck', '1', 'break']) {
  test(`no nested cards inside ui-block (${fixture})`, async ({ page }) => {
    await page.goto(`/?fake=1&ui=${fixture}`);
    await page.getByTestId('composer-input').fill('Tampilkan visual');
    await page.getByTestId('send-button').click();

    const blocks = page.getByTestId('thread').getByTestId('ui-block');
    await expect(blocks.first()).toBeVisible();

    const scan = (selector: string) =>
      page.evaluate((sel) => {
        const isCarded = (el: Element): boolean => {
          const cs = getComputedStyle(el);
          const widths = [
            cs.borderTopWidth,
            cs.borderRightWidth,
            cs.borderBottomWidth,
            cs.borderLeftWidth,
          ].map((w) => parseFloat(w));
          if (!widths.every((w) => w >= 1)) return false;
          const bg = cs.backgroundColor;
          return bg !== 'rgba(0, 0, 0, 0)' && bg !== 'transparent';
        };
        const isControl = (el: Element): boolean =>
          ['BUTTON', 'INPUT', 'SELECT', 'TEXTAREA'].includes(el.tagName);
        const exempt = (el: Element): boolean =>
          isControl(el) ||
          el.closest('.leaflet-container') !== null ||
          /(^|\s)(badge|dot|map-pin)(\s|$)/.test(el.className.toString());
        const describe = (el: Element): string =>
          `${el.tagName.toLowerCase()}.${el.className.toString().split(' ').join('.')}[data-testid=${el.getAttribute('data-testid') ?? ''}]`;
        const found: string[] = [];
        document.querySelectorAll(sel).forEach((block) => {
          block.querySelectorAll('*').forEach((el) => {
            if (!isCarded(el) || exempt(el)) return;
            let anc: Element | null = el.parentElement;
            while (anc && anc !== block) {
              if (isCarded(anc) && !exempt(anc)) {
                found.push(`${describe(el)} inside ${describe(anc)}`);
                break;
              }
              anc = anc.parentElement;
            }
            if (anc === block && isCarded(block)) {
              found.push(`${describe(el)} inside ui-block`);
            }
          });
        });
        return found;
      }, selector);
    expect(await scan('[data-testid="thread"] [data-testid="ui-block"]')).toEqual([]);

    // The workbench instance must be nesting-free too.
    await blocks.first().getByTestId('ui-block-expand').click();
    const panelBlock = page.getByTestId('artifact-panel').getByTestId('ui-block');
    await expect(panelBlock).toBeVisible();
    expect(await scan('[data-testid="artifact-panel"] [data-testid="ui-block"]')).toEqual([]);
    await page.getByTestId('artifact-panel').getByTestId('artifact-close').click();
  });
}

/** #260 follow-up: stacked Quiet Inline blocks share one hairline, spaced evenly. */
test('stacked ui-blocks in one answer share a single hairline', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?fake=1&ui=stacked');
  await page.getByTestId('composer-input').fill('Dua blok');
  await page.getByTestId('send-button').click();

  const blocks = page.getByTestId('thread').getByTestId('ui-block');
  await expect(blocks).toHaveCount(2);
  const seam = await blocks.evaluateAll((els) => {
    const [a, b] = els.map((el) => ({
      rect: el.getBoundingClientRect(),
      style: getComputedStyle(el),
      head: (el.querySelector('.block-head') as HTMLElement).getBoundingClientRect(),
      last: (el.lastElementChild as HTMLElement).getBoundingClientRect(),
    }));
    return {
      firstBottom: a.style.borderBottomWidth,
      secondTop: b.style.borderTopWidth,
      gap: b.rect.top - a.rect.bottom,
      above: a.rect.bottom - a.last.bottom,
      below: b.head.top - b.rect.top,
    };
  });
  expect(seam.firstBottom).toBe('1px');
  expect(seam.secondTop).toBe('0px');
  expect(Math.abs(seam.gap)).toBeLessThanOrEqual(1);
  // Space above the shared line matches the space below it.
  expect(Math.abs(seam.above - seam.below)).toBeLessThanOrEqual(2);
});

/** #260: follow-ups are quiet accent links — no frame, no wash, still clickable. */
test('follow-ups render as borderless accent links', async ({ page }) => {
  await page.goto('/?fake=1&ui=actions');
  await page.getByTestId('composer-input').fill('Mulai audit Q4');
  await page.getByTestId('send-button').click();

  const chip = page.getByTestId('thread').getByTestId('ui-follow-up-chip').first();
  await expect(chip).toBeVisible();
  await expect(chip).toBeEnabled();
  const styles = await chip.evaluate((el) => {
    const cs = getComputedStyle(el);
    return {
      top: cs.borderTopWidth,
      background: cs.backgroundColor,
      color: cs.color,
      fontSize: cs.fontSize,
    };
  });
  expect(styles.top).toBe('0px');
  expect(styles.background).toBe('rgba(0, 0, 0, 0)');
  expect(styles.color).toBe('rgb(179, 155, 255)');
  expect(styles.fontSize).toBe('13px');
  await expect(chip).toBeEnabled();
});

/** #262: docked thread block toggles the panel closed; focus returns to its trigger. */
test('docked block closes panel from thread trigger and restores focus (ID/EN, light)', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Analisis rounding explorer');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toContainText('Lihat visual berikut.');

  const inlineBlock = page.getByTestId('thread').getByTestId('ui-block');
  const trigger = inlineBlock.getByTestId('ui-block-expand');
  await trigger.click();

  const panel = page.getByTestId('artifact-panel');
  await expect(panel).toBeVisible();
  await expect(inlineBlock.getByTestId('ui-block-docked')).toContainText(
    'Visual ini sedang dibuka di panel kerja agar alur baca tetap lega.',
  );
  await expect(trigger).toHaveAttribute('aria-expanded', 'true');
  await expect(trigger).toHaveAttribute('aria-label', 'Kembalikan ke chat');

  // EN + light: placeholder and trigger label follow locale/theme.
  await page.getByTestId('toggle-language').click();
  await expect(inlineBlock.getByTestId('ui-block-docked')).toContainText(
    'This visual is open in the workbench to keep the thread readable.',
  );
  await expect(trigger).toHaveAttribute('aria-label', 'Return inline');
  await page.getByTestId('toggle-theme').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(inlineBlock.getByTestId('ui-block-docked')).toBeVisible();

  await trigger.click();
  await expect(panel).toHaveCount(0);
  await expect(page.getByTestId('sidebar')).toHaveAttribute('data-state', 'expanded');
  await expect(trigger).toBeFocused();
  await expect(inlineBlock.getByTestId('ui-chart-point')).toHaveCount(3);
});

/** #262: focus returns to the thread trigger after artifact-close and after Esc. */
test('focus returns to thread trigger after panel close button and after Escape', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Analisis rounding explorer');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toContainText('Lihat visual berikut.');

  const inlineBlock = page.getByTestId('thread').getByTestId('ui-block');
  const trigger = inlineBlock.getByTestId('ui-block-expand');
  const panel = page.getByTestId('artifact-panel');

  await trigger.click();
  await expect(panel).toBeVisible();
  await panel.getByTestId('artifact-close').click();
  await expect(panel).toHaveCount(0);
  await expect(trigger).toBeFocused();

  await trigger.click();
  await expect(panel).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(panel).toHaveCount(0);
  await expect(trigger).toBeFocused();
});

/** #262: a docked map block runs exactly one Leaflet instance (in the panel). */
test('docked map block keeps a single Leaflet instance and remounts inline on close', async ({
  page,
}) => {
  const pageErrors: Error[] = [];
  page.on('pageerror', (err) => pageErrors.push(err));

  await page.goto('/?fake=1&ui=map');
  await page.getByTestId('composer-input').fill('Tampilkan peta distribusi');
  await page.getByTestId('send-button').click();

  const block = page.getByTestId('thread').getByTestId('ui-block');
  await expect(block.getByTestId('ui-map')).toBeVisible();
  await expect(block.locator('.leaflet-container')).toHaveCount(1);

  await block.getByTestId('ui-block-expand').click();
  await expect(page.getByTestId('artifact-panel')).toBeVisible();
  await expect(block.getByTestId('ui-block-docked')).toBeVisible();
  await expect(page.locator('.leaflet-container')).toHaveCount(1);
  await expect(page.getByTestId('artifact-panel').locator('.leaflet-container')).toHaveCount(1);

  await page.getByTestId('artifact-panel').getByTestId('artifact-close').click();
  await expect(page.getByTestId('artifact-panel')).toHaveCount(0);
  await expect(block.getByTestId('ui-map')).toBeVisible();
  await expect(page.locator('.leaflet-container')).toHaveCount(1);

  // Inline timeline selection still drives the remounted map.
  await block.getByTestId('ui-timeline-step').nth(1).click();
  await expect(block.getByTestId('ui-timeline-step').nth(1)).toHaveAttribute(
    'data-selected',
    'true',
  );
  expect(pageErrors).toHaveLength(0);
});

/** #262: an edit still inside the 300ms debounce is flushed when docking starts. */
test('pending slider edit is not lost when docking immediately after editing', async ({ page }) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Ubah parameter');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toContainText('Lihat visual berikut.');

  const block = page.getByTestId('thread').getByTestId('ui-block');
  await expect(block.getByTestId('ui-chart-point')).toHaveCount(3);

  // Edit and expand in the same browser task, well inside the debounce window.
  await page.evaluate(() => {
    const slider = document.querySelector<HTMLInputElement>('[data-testid="ui-slider"]');
    const trigger = document.querySelector<HTMLButtonElement>('[data-testid="ui-block-expand"]');
    if (!slider || !trigger) throw new Error('slider/trigger not found');
    slider.value = '3';
    slider.dispatchEvent(new Event('input', { bubbles: true }));
    trigger.click();
  });
  await expect(page.getByTestId('artifact-panel')).toBeVisible();
  await page.waitForTimeout(450);

  await page.reload();
  const reloaded = page.getByTestId('thread').getByTestId('ui-block');
  await expect(reloaded.getByTestId('ui-chart-point')).toHaveCount(1);
});

/** #262: reading position does not jump (<=1px) on dock or undock. */
test('block head stays within 1px when docking and undocking', async ({ page }) => {
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Analisis rounding explorer');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toContainText('Lihat visual berikut.');

  const block = page.getByTestId('thread').getByTestId('ui-block');
  const headTop = () =>
    block.locator('.block-head').evaluate((el) => el.getBoundingClientRect().top);

  // Reduced motion makes the drawer/sidebar layout land instantly, so the
  // one-tick scroll correction is measured against the settled layout.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  // Scroll the trigger into view first (as a real reader would), then measure.
  await block.getByTestId('ui-block-expand').scrollIntoViewIfNeeded();
  await page.waitForTimeout(100);
  const before = await headTop();

  await block.getByTestId('ui-block-expand').click();
  await expect(page.getByTestId('artifact-panel')).toBeVisible();
  await expect(block.getByTestId('ui-block-docked')).toBeVisible();
  await expect.poll(async () => Math.abs((await headTop()) - before)).toBeLessThanOrEqual(1);

  await block.getByTestId('ui-block-expand').click();
  await expect(page.getByTestId('artifact-panel')).toHaveCount(0);
  await expect.poll(async () => Math.abs((await headTop()) - before)).toBeLessThanOrEqual(1);
});
