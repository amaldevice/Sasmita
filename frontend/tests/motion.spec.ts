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
  await expect
    .poll(async () => {
      const t = await btn.evaluate((el) => getComputedStyle(el).transform);
      return Number(t.match(/matrix\(([\d.]+),/)?.[1] ?? '1');
    })
    .toBeLessThan(1);
  const sx = await btn.evaluate((el) =>
    Number(getComputedStyle(el).transform.match(/matrix\(([\d.]+),/)?.[1] ?? '1'),
  );
  await page.mouse.up();
  expect(sx).toBeGreaterThan(0.9);
});

test('rise keyframes carry no blur and mode menu enters via transition', async ({ page }) => {
  await page.goto('/?fake=1');
  const riseHasBlur = await page.evaluate(() => {
    for (const sheet of Array.from(document.styleSheets)) {
      let rules: CSSRuleList;
      try {
        rules = sheet.cssRules;
      } catch {
        continue;
      }
      for (const rule of Array.from(rules)) {
        if (rule instanceof CSSKeyframesRule && rule.name === 'rise') {
          return Array.from(rule.cssRules).some(
            (f) => 'style' in f && (f as CSSKeyframeRule).style.filter !== '',
          );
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

test('approval ring animates only transform/opacity on the ::before ring', async ({ page }) => {
  await page.goto('/?fake=1&approval=1&step=120');
  await page.getByTestId('composer-input').fill('Timpa chart');
  await page.getByTestId('send-button').click();
  const card = page.getByTestId('approval-card');
  await expect(card).toBeVisible();

  const ring = await card.evaluate((el) => {
    const before = getComputedStyle(el, '::before');
    // Svelte scopes keyframe names (svelte-<hash>-approval-ring): suffix-match.
    const keyframeProps = new Set<string>();
    for (const sheet of Array.from(document.styleSheets)) {
      let rules: CSSRuleList;
      try {
        rules = sheet.cssRules;
      } catch {
        continue;
      }
      for (const rule of Array.from(rules)) {
        if (rule instanceof CSSKeyframesRule && rule.name.endsWith('approval-ring')) {
          for (const m of rule.cssText.matchAll(/([a-z-]+)\s*:/g)) keyframeProps.add(m[1]);
        }
      }
    }
    return { animationName: before.animationName, keyframeProps: [...keyframeProps] };
  });
  expect(ring.animationName).toContain('approval-ring');
  expect(ring.keyframeProps.length).toBeGreaterThan(0);
  for (const prop of ring.keyframeProps) expect(['transform', 'opacity']).toContain(prop);
});

test('composer rim is a rotating transform layer (rim-spin keyframes)', async ({ page }) => {
  await page.goto('/?fake=1');
  await expect(page.getByTestId('composer-input')).toBeVisible();
  const rim = await page.evaluate(() => {
    const beam = document.querySelector('.rim-beam');
    let beamAnimation = '';
    for (const sheet of Array.from(document.styleSheets)) {
      let rules: CSSRuleList;
      try {
        rules = sheet.cssRules;
      } catch {
        continue;
      }
      for (const rule of Array.from(rules)) {
        if (
          rule instanceof CSSStyleRule &&
          rule.selectorText.includes('rim-beam') &&
          rule.style.animationName
        ) {
          beamAnimation = rule.style.animationName;
        }
      }
    }
    // Svelte scopes keyframe names (svelte-<hash>-rim-spin): suffix-match.
    const keyframeProps = new Set<string>();
    for (const sheet of Array.from(document.styleSheets)) {
      let rules: CSSRuleList;
      try {
        rules = sheet.cssRules;
      } catch {
        continue;
      }
      for (const rule of Array.from(rules)) {
        if (rule instanceof CSSKeyframesRule && rule.name.endsWith('rim-spin')) {
          for (const m of rule.cssText.matchAll(/([a-z-]+)\s*:/g)) keyframeProps.add(m[1]);
        }
      }
    }
    return { hasBeam: beam !== null, beamAnimation, keyframeProps: [...keyframeProps] };
  });
  expect(rim.hasBeam).toBe(true);
  expect(rim.beamAnimation).toContain('rim-spin');
  expect(rim.keyframeProps).toEqual(['transform']);
});

test('slash menu and Cmd+\\ toggle state instantly (no transition wait)', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('composer-input').click();
  await page.keyboard.type('/');
  // Present immediately after the keypress — asserted synchronously, not
  // polled until some entrance animation would have finished.
  const slashPresent = await page.evaluate(
    () => document.querySelector('[data-testid="slash-popover"]') !== null,
  );
  expect(slashPresent).toBe(true);

  await page.keyboard.press('Escape');
  const before = await page.getByTestId('sidebar').getAttribute('data-state');
  await page.keyboard.press('Meta+Backslash');
  const after = await page.getByTestId('sidebar').getAttribute('data-state');
  expect(after).not.toBe(before);
});

test('reduced motion kills transitions', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/?fake=1');
  const duration = await page
    .getByTestId('attach-button')
    .evaluate((el) => getComputedStyle(el).transitionDuration);
  expect(Number.parseFloat(duration)).toBe(0);
});
