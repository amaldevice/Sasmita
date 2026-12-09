import { expect, test } from '@playwright/test';

/**
 * Motion contract (#208): easing tokens exist, press feedback is uniform,
 * popovers/drawers enter via transitions (not restarting keyframes),
 * hot-path animations avoid box-shadow/filter paint work, and keyboard
 * paths stay instant. Assertions read computed styles — the public seam.
 */

test('easing tokens are defined and press feedback scales a button', async ({ page }) => {
  await page.goto('/?fake=1');
  const tokens = await page.evaluate(() => {
    const s = getComputedStyle(document.documentElement);
    return {
      out: s.getPropertyValue('--ease-out').trim(),
      inOut: s.getPropertyValue('--ease-in-out').trim(),
      drawer: s.getPropertyValue('--ease-drawer').trim(),
    };
  });
  expect(tokens.out).toContain('cubic-bezier');
  expect(tokens.inOut).toContain('cubic-bezier');
  expect(tokens.drawer).toContain('cubic-bezier');

  // Hover gating: the global button hover rule lives behind a fine-pointer
  // media query, so we only assert the transition that drives :active.
  const btn = page.getByTestId('attach-button');
  const transition = await btn.evaluate((el) => {
    const s = getComputedStyle(el);
    return { props: s.transitionProperty, duration: s.transitionDuration };
  });
  expect(transition.props).toContain('transform');
  expect(Number.parseFloat(transition.duration)).toBeGreaterThan(0);
  expect(Number.parseFloat(transition.duration)).toBeLessThanOrEqual(0.16);

  const box = await btn.boundingBox();
  expect(box).toBeTruthy();
  await page.mouse.move(box!.x + box!.width / 2, box!.y + box!.height / 2);
  await page.mouse.down();
  // The :active target is reached after the 150ms transition, not instantly.
  await expect.poll(async () => {
    const t = await btn.evaluate((el) => getComputedStyle(el).transform);
    return Number(t.match(/matrix\(([\d.]+),/)?.[1] ?? '1');
  }).toBeLessThan(1);
  const sx = await btn.evaluate((el) => Number(getComputedStyle(el).transform.match(/matrix\(([\d.]+),/)?.[1] ?? '1'));
  await page.mouse.up();
  expect(sx).toBeGreaterThan(0.9);
});

test('rise keyframes carry no blur and mode menu enters via transition', async ({ page }) => {
  await page.goto('/?fake=1');
  const riseHasBlur = await page.evaluate(() => {
    for (const sheet of Array.from(document.styleSheets)) {
      let rules: CSSRuleList;
      try { rules = sheet.cssRules; } catch { continue; }
      for (const rule of Array.from(rules)) {
        if (rule instanceof CSSKeyframesRule && rule.name === 'rise') {
          return Array.from(rule.cssRules).some((f) => 'style' in f && (f as CSSKeyframeRule).style.filter !== '');
        }
      }
    }
    return false;
  });
  expect(riseHasBlur).toBe(false);

  await page.getByTestId('mode-chip').click();
  const menu = page.getByTestId('mode-menu');
  await expect(menu).toBeVisible();
  const style = await menu.evaluate((el) => {
    const s = getComputedStyle(el);
    return { anim: s.animationName, trans: s.transitionProperty, origin: s.transformOrigin };
  });
  expect(style.anim).toBe('none');
  expect(style.trans).toContain('transform');
  expect(style.origin).toBeTruthy();
});

test('cursor field scopes pointer vars to masked layers, not the root', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('empty-state')).toBeVisible();
  const scoped = await page.evaluate(() => {
    const field = document.querySelector<HTMLElement>('.field');
    const dots = document.querySelector<HTMLElement>('.dots');
    return {
      hostMx: field?.style.getPropertyValue('--mx') ?? '',
      dotsMx: dots?.style.getPropertyValue('--mx') ?? '',
    };
  });
  expect(scoped.hostMx).toBe('');
  expect(scoped.dotsMx).toContain('px');
});

test('reduced motion kills transitions', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/?fake=1');
  const duration = await page.getByTestId('attach-button').evaluate((el) => getComputedStyle(el).transitionDuration);
  expect(Number.parseFloat(duration)).toBe(0);
});
