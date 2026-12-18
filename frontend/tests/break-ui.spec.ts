import { expect, test } from '@playwright/test';

/**
 * Epic #244 closing stress check (break-ui): unbreakable filenames, long URLs,
 * mixed scripts/emoji, and minimal 1-char fields do not overflow or clip badges
 * in narrow (collapsed sidebar ~440px / workbench panel) and desktop (1280px) views.
 */
for (const viewport of [
  { name: 'narrow', width: 440, height: 800, collapseSidebar: true },
  { name: 'desktop', width: 1280, height: 900, collapseSidebar: false },
]) {
  test(`Tier 1 components survive worst-case break-ui fixture at ${viewport.name} (${viewport.width}px)`, async ({
    page,
  }) => {
    const pageErrors: Error[] = [];
    page.on('pageerror', (err) => pageErrors.push(err));
    await page.setViewportSize({ width: viewport.width, height: viewport.height });

    await page.goto('/?fake=1&ui=break');
    if (viewport.collapseSidebar) {
      const collapse = page.getByTestId('collapse-button');
      if (await collapse.isVisible()) await collapse.click();
    }

    await page.getByTestId('composer-input').fill('Uji ekstrem');
    await page.getByTestId('send-button').click();

    const block = page.getByTestId('thread').getByTestId('ui-block');
    await expect(block.getByTestId('ui-callout')).toBeVisible();
    await expect(block.getByTestId('ui-evidence-strip')).toBeVisible();
    await expect(block.getByTestId('ui-quote-check')).toBeVisible();
    await expect(block.getByTestId('ui-timeline')).toBeVisible();
    await expect(block.getByTestId('ui-map')).toBeVisible();
    await expect(block.getByTestId('ui-follow-ups')).toBeVisible();

    // Truncated source name and map pin retain full title tooltips for reading.
    const firstSource = block.getByTestId('ui-evidence-item').first().locator('.source-name');
    await expect(firstSource).toHaveAttribute(
      'title',
      'Laporan_Konsolidasi_Keuangan_Tahunan_Regional_Sumatera_2026_Final_Rev4_Reviewed.xlsx',
    );
    await expect(block.getByTestId('map-marker-pin-extreme')).toHaveAttribute(
      'title',
      'Gudang_LogistikHub_ĐàNẵng_📦_WilayahBarat_2026',
    );

    // Selecting the long map pin reveals wrapped full detail without horizontal overflow.
    await block.getByTestId('map-marker-pin-extreme').click();
    await expect(block.getByTestId('map-detail')).toBeVisible();

    const assertNoOverflow = async (scope: 'inline' | 'workbench') => {
      const overflow = await page.evaluate((mode) => {
        const root =
          mode === 'workbench'
            ? document.querySelector('[data-testid="artifact-panel"]')
            : document;
        if (!root) return [{ tag: 'MISSING', testid: mode, scrollWidth: 1, clientWidth: 0 }];
        const checks = [
          ...(mode === 'inline' ? [document.documentElement] : []),
          ...root.querySelectorAll(
            '[data-testid="ui-block"], [data-testid="ui-evidence-item"], [data-testid="ui-quote-item"], [data-testid="ui-timeline-step"], [data-testid="ui-follow-up-chip"], [data-testid="ui-callout"], [data-testid="map-detail"]',
          ),
        ];
        return checks
          .filter((el) => el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 2)
          .map((el) => ({
            tag: el.tagName,
            testid: el.getAttribute('data-testid'),
            scrollWidth: el.scrollWidth,
            clientWidth: el.clientWidth,
          }));
      }, scope);
      expect(overflow).toEqual([]);
    };

    await assertNoOverflow('inline');

    // QuoteCheck verification badge remains fully inside the card bounds.
    const quoteBounds = await page.evaluate(() => {
      const card = document.querySelector('[data-testid="ui-quote-item"]')?.getBoundingClientRect();
      const badge = document
        .querySelector('[data-testid="ui-quote-badge"]')
        ?.getBoundingClientRect();
      if (!card || !badge) return null;
      return { badgeRight: badge.right, cardRight: card.right };
    });
    expect(quoteBounds).not.toBeNull();
    expect(quoteBounds!.badgeRight).toBeLessThanOrEqual(quoteBounds!.cardRight + 1);

    // Desktop Split Workbench (narrow right pane) also wraps worst-case content cleanly.
    if (!viewport.collapseSidebar) {
      await block.getByTestId('ui-block-expand').click();
      await expect(page.getByTestId('artifact-panel')).toBeVisible();
      await assertNoOverflow('workbench');
    }

    expect(pageErrors).toHaveLength(0);
  });
}
