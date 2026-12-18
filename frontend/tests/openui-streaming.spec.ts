import { expect, test } from '@playwright/test';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

/** #261: every var(--token) used under openui/** must be defined in app.css. */
test('no undefined CSS tokens under openui/', () => {
  const css = readFileSync(join(process.cwd(), 'frontend/src/app.css'), 'utf8');
  const defined = new Set([...css.matchAll(/(--[a-zA-Z0-9-]+)\s*:/g)].map((m) => m[1]));
  const dir = join(process.cwd(), 'frontend/src/lib/openui');
  const files: string[] = [];
  const walk = (d: string) => {
    for (const entry of readdirSync(d, { withFileTypes: true })) {
      if (entry.isDirectory()) walk(join(d, entry.name));
      else files.push(join(d, entry.name));
    }
  };
  walk(dir);
  const undefinedTokens: string[] = [];
  for (const file of files) {
    for (const m of readFileSync(file, 'utf8').matchAll(/var\((--[a-zA-Z0-9-]+)\)/g)) {
      if (!defined.has(m[1])) undefinedTokens.push(`${m[1]} in ${file}`);
    }
  }
  expect(undefinedTokens).toEqual([]);
});

/**
 * Spike #253: Lazy-loaded `@openuidev/svelte-lang` renders OpenUI Lang progressively
 * while streaming, bypasses bundle loading on plain prose, and falls back smoothly
 * to Markdown when an OpenUI Lang block is malformed or unparseable.
 */
test('Plain Markdown chat never requests the OpenUI lazy chunk', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (req) => requests.push(req.url()));

  await page.goto('/?fake=1');
  await page.getByTestId('composer-input').fill('Halo');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toBeVisible();
  expect(requests.some((u) => u.includes('OpenUILazyBlock') || u.includes('svelte-lang'))).toBe(
    false,
  );
});

test('Streaming OpenUI Lang renders progressively and survives reload', async ({ page }) => {
  const pageErrors: Error[] = [];
  page.on('pageerror', (err) => pageErrors.push(err));

  await page.goto('/?fake=1&ui=openui&step=350');
  await page.getByTestId('composer-input').fill('Ringkas margin Q4');
  await page.getByTestId('send-button').click();

  // Progressive reveal while still streaming: KPI arrives before Chart finishes.
  const streamingAnswer = page.getByTestId('streaming-answer');
  await expect(streamingAnswer.getByTestId('openui-surface')).toBeVisible();
  await expect(streamingAnswer.getByTestId('ui-kpi')).toBeVisible();

  const finalAnswer = page.getByTestId('assistant-answer');
  await expect(finalAnswer).toBeVisible();
  await expect(finalAnswer.getByTestId('openui-surface')).toBeVisible();
  await expect(finalAnswer.getByTestId('ui-kpi')).toContainText('24.6%');
  await expect(finalAnswer.getByTestId('ui-chart')).toBeVisible();
  await expect(finalAnswer).toContainText('Semua wilayah teraudit.');

  await page.reload();
  const reloaded = page.getByTestId('assistant-answer');
  await expect(reloaded.getByTestId('openui-surface')).toBeVisible();
  await expect(reloaded.getByTestId('ui-chart')).toBeVisible();

  await page.getByTestId('toggle-theme').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  expect(pageErrors).toHaveLength(0);
});

/** #261: OpenUI container matches the Tier 1 container after #260. */
test('OpenUI ui-block matches Tier 1 ui-block container and title size', async ({ page }) => {
  const collect = async (selector: string, titleSelector: string) =>
    page
      .locator(selector)
      .first()
      .evaluate((el, titleSel) => {
        const cs = getComputedStyle(el);
        const title = el.querySelector(titleSel);
        return {
          top: cs.borderTopWidth,
          left: cs.borderLeftWidth,
          radius: cs.borderTopLeftRadius,
          background: cs.backgroundColor,
          titleSize: title ? getComputedStyle(title).fontSize : null,
        };
      }, titleSelector);
  // The live->persisted swap replaces the block node; retry until styles read.
  const collectStable = async (selector: string, titleSelector: string) => {
    let result: Awaited<ReturnType<typeof collect>> | null = null;
    await expect
      .poll(async () => {
        result = await collect(selector, titleSelector);
        return result.top !== '' && result.titleSize !== null;
      })
      .toBe(true);
    return result!;
  };

  await page.goto('/?fake=1&ui=openui');
  await page.getByTestId('composer-input').fill('Ringkas margin Q4');
  await page.getByTestId('send-button').click();
  const openuiBlock = page.locator('[data-testid="openui-surface"] [data-testid="ui-block"]');
  await expect(openuiBlock).toBeVisible();
  await expect(
    page.locator('[data-testid="openui-surface"] [data-testid="ui-chart"]'),
  ).toHaveAttribute('data-variant', 'bar');
  const openuiStyles = await collectStable(
    '[data-testid="openui-surface"] [data-testid="ui-block"]',
    '.openui-title',
  );

  // Fresh fake state so the Tier 1 run does not append below the OpenUI run.
  await page.evaluate(() => localStorage.clear());
  await page.goto('/?fake=1&ui=1');
  await page.getByTestId('composer-input').fill('Tampilkan visual');
  await page.getByTestId('send-button').click();
  const tier1Block = page.getByTestId('thread').getByTestId('ui-block');
  await expect(tier1Block).toBeVisible();
  await expect(tier1Block.getByTestId('ui-chart')).toHaveAttribute('data-variant', 'bar');
  const tier1Styles = await collectStable('[data-testid="thread"] [data-testid="ui-block"]', 'h2');

  expect(openuiStyles).toEqual(tier1Styles);
});

/** #261: Chart variant "line" renders polyline + per-point titles, negatives below zero. */
test('OpenUI Chart line variant plots five points with the negative below zero', async ({
  page,
}) => {
  const pageErrors: Error[] = [];
  page.on('pageerror', (err) => pageErrors.push(err));

  await page.goto('/?fake=1&ui=openui-line');
  await page.getByTestId('composer-input').fill('Tampilkan tren margin');
  await page.getByTestId('send-button').click();

  const chart = page.locator('[data-testid="openui-surface"] [data-testid="ui-chart"]');
  await expect(chart).toBeVisible();
  await expect(chart).toHaveAttribute('data-variant', 'line');

  const geometry = await chart.evaluate((el) => {
    const polyline = el.querySelector('polyline');
    const zero = el.querySelector('.zero-line');
    const points = (polyline?.getAttribute('points') ?? '')
      .trim()
      .split(/\s+/)
      .filter(Boolean)
      .map((pair) => pair.split(',').map(Number));
    return {
      points,
      zeroY: zero ? Number(zero.getAttribute('y1')) : null,
      titles: [...el.querySelectorAll('svg path title')].map((t) => t.textContent ?? ''),
    };
  });
  expect(geometry.points).toHaveLength(5);
  expect(geometry.titles).toHaveLength(5);
  expect(geometry.titles).toContain('Mar: -3.2');
  // Mar (index 2, value -3.2) plots below the zero line (larger SVG y).
  expect(geometry.zeroY).not.toBeNull();
  expect(geometry.points[2][1]).toBeGreaterThan(geometry.zeroY as number);

  // Edge dots (round-cap, 3px radius) must not be clipped by the SVG box:
  // the svg paints overflow and every dot centre sits ≥3px inside the chart.
  const edges = await chart.evaluate((el) => {
    const svg = el.querySelector('svg') as SVGSVGElement;
    const box = el.getBoundingClientRect();
    const xs = [...el.querySelectorAll<SVGPathElement>('svg path.dot')].map((dot) => {
      const b = dot.getBBox();
      const m = dot.getScreenCTM() as DOMMatrix;
      return new DOMPoint(b.x, b.y).matrixTransform(m).x;
    });
    return {
      overflow: getComputedStyle(svg).overflow,
      label: svg.getAttribute('aria-label'),
      left: Math.min(...xs) - box.left,
      right: box.right - Math.max(...xs),
    };
  });
  expect(edges.overflow).toBe('visible');
  expect(edges.left).toBeGreaterThanOrEqual(3);
  expect(edges.right).toBeGreaterThanOrEqual(3);
  expect(edges.label).toBe('Margin per wilayah (%)');
  expect(pageErrors).toHaveLength(0);
});

test('Malformed OpenUI Lang block falls back cleanly to Markdown without breaking output', async ({
  page,
}) => {
  const pageErrors: Error[] = [];
  page.on('pageerror', (err) => pageErrors.push(err));

  await page.goto('/?fake=1&ui=openui-invalid');
  await page.getByTestId('composer-input').fill('Tes fallback');
  await page.getByTestId('send-button').click();

  const answer = page.getByTestId('assistant-answer');
  await expect(answer).toBeVisible();
  await expect(answer.getByTestId('openui-fallback-markdown')).toBeVisible();
  await expect(answer.getByTestId('openui-surface')).toHaveCount(0);
  await expect(answer).toContainText('Ringkasan teks tetap terbaca:');
  await expect(answer).toContainText('Catatan penutup tetap tampil.');
  expect(pageErrors).toHaveLength(0);
});
