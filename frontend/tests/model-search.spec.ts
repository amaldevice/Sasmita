import { expect, test, type Page } from '@playwright/test';
import type { ModelInfo } from '../src/lib/connections';
import { rankModels } from '../src/lib/modelSearch';

/** Pure ranking over an already-loaded list: no IPC, no network, no model usage. */

function make(id: string): ModelInfo {
  return {
    id,
    capabilities: {
      tools: 'unknown',
      vision: 'unknown',
      audioInput: 'unknown',
      videoInput: 'unknown',
      contextWindow: null,
    },
    limitedSupport: false,
  };
}

const CATALOG: ModelInfo[] = [
  'orvix/auto',
  'orvix/claude-fable-5.1',
  'orvix/claude-haiku-5.5',
  'orvix/claude-opus-5',
  'orvix/claude-opus-5.5',
  'orvix/claude-sonnet-5',
  'orvix/claude-sonnet-5.5',
  'orvix/deepseek-v4-flash',
  'openai/gpt-5',
  'openai/gpt-5-mini',
].map(make);

const ids = (models: ModelInfo[]): string[] => models.map((m) => m.id);

test('empty query keeps the provider order', () => {
  expect(ids(rankModels(CATALOG, ''))).toEqual(ids(CATALOG));
  expect(ids(rankModels(CATALOG, '   '))).toEqual(ids(CATALOG));
});

test('multi-token queries rank full matches first', () => {
  const ranked = ids(rankModels(CATALOG, 'claude opus 5'));
  expect(ranked.slice(0, 2)).toEqual(['orvix/claude-opus-5', 'orvix/claude-opus-5.5']);
  expect(ranked.indexOf('orvix/claude-haiku-5.5')).toBeGreaterThan(
    ranked.indexOf('orvix/claude-opus-5.5'),
  );
});

test('typos still find the intended model', () => {
  expect(ids(rankModels(CATALOG, 'sonet'))[0]).toBe('orvix/claude-sonnet-5');
  expect(ids(rankModels(CATALOG, 'deepsek flash'))[0]).toBe('orvix/deepseek-v4-flash');
  expect(ids(rankModels(CATALOG, 'gpt5'))[0]).toBe('openai/gpt-5');
});

test('version fragments prefer the exact version', () => {
  expect(ids(rankModels(CATALOG, '5.5')).slice(0, 3)).toEqual([
    'orvix/claude-haiku-5.5',
    'orvix/claude-opus-5.5',
    'orvix/claude-sonnet-5.5',
  ]);
});

test('exact ids win and unknown text matches nothing', () => {
  expect(ids(rankModels(CATALOG, 'orvix/claude-opus-5'))[0]).toBe('orvix/claude-opus-5');
  expect(rankModels(CATALOG, 'zzzz')).toEqual([]);
});

/** Seam 2: search filters the composer picker locally; Enter applies the top hit. */
async function seedSearchModels(page: Page): Promise<void> {
  await page.addInitScript(() => {
    try {
      const stamp = '2026-11-29T00:00:00.000Z';
      const model = (id: string) => ({
        id,
        capabilities: {
          tools: 'unknown',
          vision: 'unknown',
          audioInput: 'unknown',
          videoInput: 'unknown',
          contextWindow: null,
        },
        limitedSupport: false,
      });
      localStorage.setItem(
        'sasmita.connections.v1',
        JSON.stringify({
          profiles: [
            {
              id: 'profile-search',
              kind: 'openai-compatible',
              displayName: 'Orvix',
              baseUrl: 'https://orvix.test/v1',
              auth: '',
              headers: null,
              acpAdapter: '',
              acpCommand: '',
              acpModel: '',
              createdAt: stamp,
              updatedAt: stamp,
            },
          ],
          models: {
            'profile-search': [
              model('orvix/claude-haiku-5.5'),
              model('orvix/claude-opus-5'),
              model('orvix/claude-sonnet-5'),
              model('orvix/deepseek-v4-flash'),
            ],
          },
        }),
      );
    } catch {
      // about:blank has no storage; the seed runs again on the app origin.
    }
  });
}

test('composer model search filters, ranks, and Enter applies the top hit', async ({ page }) => {
  await seedSearchModels(page);
  await page.goto('/?fake=1');

  await page.getByTestId('model-chip').click();
  const search = page.getByTestId('model-search');
  await expect(search).toBeVisible();
  await expect(search).toBeFocused();

  await search.fill('claude opus');
  const menu = page.getByTestId('model-menu');
  await expect(menu.getByTestId('model-option').first()).toContainText('orvix/claude-opus-5');
  await expect(page.getByTestId('model-option-orvix/deepseek-v4-flash')).toHaveCount(0);

  // Enter applies the top-ranked hit through the normal estimate flow.
  await search.press('Enter');
  await expect(page.getByTestId('model-chip')).toContainText('orvix/claude-opus-5');

  await page.getByTestId('model-chip').click();
  await page.getByTestId('model-search').fill('sonet');
  await expect(page.getByTestId('model-option').first()).toContainText('orvix/claude-sonnet-5');

  await page.getByTestId('model-search').fill('zzzz');
  await expect(page.getByTestId('model-search-empty')).toHaveText('Tidak ada model yang cocok');

  // First Escape clears the query; the second closes the menu.
  await page.getByTestId('model-search').press('Escape');
  await expect(page.getByTestId('model-option')).toHaveCount(4);
  await page.getByTestId('model-search').press('Escape');
  await expect(page.getByTestId('model-menu')).toHaveCount(0);
});
