import { expect, test } from '@playwright/test';

const TRANSPARENT_PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

/**
 * Seam 2 (#251): Map block lazy-loads Leaflet only when a map block is present,
 * renders offline vector markers with 0 network tile requests before consent,
 * syncs bidirectionally with timeline steps, and allows explicit egress toggle.
 */
test('Map UI block lazy-loads Leaflet, syncs two-way with timeline, and blocks external tiles without egress permission', async ({
  page,
}) => {
  const assetRequests: string[] = [];
  let tileRequests = 0;
  let failTiles = false;
  const pageErrors: Error[] = [];
  page.on('pageerror', (err) => pageErrors.push(err));

  page.on('request', (req) => assetRequests.push(req.url()));
  await page.route('**/*basemaps.cartocdn.com/**', async (route) => {
    tileRequests++;
    if (failTiles) {
      await route.abort('failed');
      return;
    }
    await route.fulfill({
      status: 200,
      contentType: 'image/png',
      headers: { 'cache-control': 'no-store' },
      body: TRANSPARENT_PNG,
    });
  });

  // 1. Plain chat does not load MapView / Leaflet chunks.
  await page.goto('/?fake=1');
  await page.getByTestId('composer-input').fill('Halo');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('assistant-answer')).toBeVisible();
  expect(assetRequests.some((u) => u.includes('MapView') || u.includes('leaflet'))).toBe(false);

  // 2. Map block renders offline vectors cleanly with 0 external tile requests.
  await page.goto('/?fake=1&ui=map');
  await page.getByTestId('composer-input').fill('Tampilkan rute distribusi');
  await page.getByTestId('send-button').click();

  const block = page.getByTestId('thread').getByTestId('ui-block');
  const mapEl = block.getByTestId('ui-map');
  await expect(page.getByTestId('assistant-answer')).toBeVisible();
  await expect(mapEl).toBeVisible();
  await expect(mapEl.locator('.leaflet-container')).toBeVisible();
  await expect(block.getByTestId('map-egress-bar')).toBeVisible();
  expect(tileRequests).toBe(0);

  // 3. Clicking a map marker highlights the linked timeline step and location detail.
  await block.getByTestId('map-marker-mdn').click();
  await expect(block.getByTestId('ui-timeline-step').nth(1)).toHaveAttribute(
    'data-selected',
    'true',
  );
  await expect(block.getByTestId('map-detail')).toContainText('Medan Hub');

  // 4. Clicking a timeline step centers/highlights the linked marker on the map.
  await block.getByTestId('ui-timeline-step').nth(0).click();
  await expect(block.getByTestId('ui-timeline-step').nth(0)).toHaveAttribute(
    'data-selected',
    'true',
  );
  await expect(block.getByTestId('map-detail')).toContainText('Jakarta Hub');

  // 5. Reduced motion, Light mode, and EN copy work cleanly before approving external tiles.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.getByTestId('toggle-theme').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.getByTestId('toggle-language').click();
  await expect(page.getByTestId('map-allow-tiles')).toBeVisible();

  // 6. Explicit user approval permits external CartoDB tile requests; switching back stops requests;
  // failing tile responses fall back gracefully to offline vector grid without crashing.
  await block.getByTestId('map-allow-tiles').click();
  await expect.poll(() => tileRequests).toBeGreaterThan(0);
  await block.getByTestId('map-offline-btn').click();
  await expect(block.getByTestId('map-egress-bar')).toHaveAttribute('data-egress', 'offline');

  failTiles = true;
  await block.getByTestId('map-allow-tiles').click();
  await expect(block.getByTestId('map-egress-bar')).toHaveAttribute('data-egress', 'error');
  expect(pageErrors).toHaveLength(0);
});

/**
 * Seam 2 (#252): QuoteCheck links verification status badges cleanly to
 * bound EvidenceStrip citations and Search result sources across reloads.
 */
test('QuoteCheck renders verified/needs_check badges, highlights bound evidence or sources, and persists reload', async ({
  page,
}) => {
  await page.goto('/?fake=1&ui=quotecheck');

  await page.getByTestId('mode-chip').click();
  await page.getByTestId('mode-option-riset').click();

  await page.getByTestId('composer-input').fill('Audit klaim regulasi');
  await page.getByTestId('send-button').click();

  const block = page.getByTestId('thread').getByTestId('ui-block');
  const qc = block.getByTestId('ui-quote-check');
  await expect(qc).toBeVisible();

  const badges = qc.getByTestId('ui-quote-badge');
  await expect(badges).toHaveCount(3);
  await expect(badges.nth(0)).toHaveAttribute('data-status', 'verified');
  await expect(badges.nth(0)).toContainText('Terverifikasi');
  await expect(badges.nth(2)).toHaveAttribute('data-status', 'needs_check');
  await expect(badges.nth(2)).toContainText('Perlu cek');

  // Clicking first quote check highlights matching EvidenceStrip card inline.
  await badges.nth(0).click();
  await expect(block.getByTestId('ui-evidence-item').nth(0)).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  // Clicking an EvidenceStrip card highlights the matching QuoteCheck item (two-way link).
  await block.getByTestId('ui-evidence-item').nth(1).click();
  await expect(qc.getByTestId('ui-quote-item').nth(2)).toHaveAttribute('data-selected', 'true');

  // Clicking Search-result-bound quote opens & highlights the exact Search result source.
  await badges.nth(1).click();
  const sources = page.getByTestId('sources-panel');
  await expect(sources.getByTestId('source-1')).toHaveClass(/highlight/);

  // Expanding into Split Workbench still highlights the exact Search result source when clicking badge.
  await block.getByTestId('ui-block-expand').click();
  const panel = page.getByTestId('artifact-panel');
  await expect(panel).toBeVisible();
  await sources.getByTestId('sources-toggle').click();
  await expect(sources.getByTestId('source-1')).toBeHidden();
  await panel.getByTestId('ui-quote-badge').nth(1).click();
  await expect(sources.getByTestId('source-1')).toHaveClass(/highlight/);
  await page.getByTestId('artifact-close').click();

  // Verification status survives Canonical history reload + Light mode + EN locale.
  await page.reload();
  const reloadedQc = page.getByTestId('thread').getByTestId('ui-quote-check');
  await expect(reloadedQc.getByTestId('ui-quote-badge').nth(0)).toHaveAttribute(
    'data-status',
    'verified',
  );
  await expect(reloadedQc.getByTestId('ui-quote-badge').nth(2)).toHaveAttribute(
    'data-status',
    'needs_check',
  );

  await page.getByTestId('toggle-theme').click();
  await page.getByTestId('toggle-language').click();
  await expect(reloadedQc.getByTestId('ui-quote-badge').nth(0)).toContainText('Verified');
  await expect(reloadedQc.getByTestId('ui-quote-badge').nth(2)).toContainText('Needs check');
});
