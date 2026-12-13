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
