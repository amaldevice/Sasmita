import { expect, test, type Page } from '@playwright/test';

/**
 * Seam 2 (fake IPC): clipboard and dropped image bytes enter through the same
 * typed attach command as the picker. The assertions observe the rendered
 * surface and the localStorage IPC boundary, never component internals.
 */

const PNG_SIGNATURE = [137, 80, 78, 71, 13, 10, 26, 10];

async function pasteImage(page: Page, name: string): Promise<void> {
  await page.evaluate(
    ({ fileName, signature }) => {
      const file = new File([new Uint8Array(signature)], fileName, { type: 'image/png' });
      const data = new DataTransfer();
      data.items.add(file);
      document
        .querySelector('[data-testid="composer-input"]')!
        .dispatchEvent(
          new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData: data }),
        );
    },
    { fileName: name, signature: PNG_SIGNATURE },
  );
}

async function dropImages(page: Page, names: string[]): Promise<void> {
  const dispatch = (type: string) =>
    page.evaluate(
      ({ fileNames, signature, eventType }) => {
        const data = new DataTransfer();
        for (const name of fileNames) {
          data.items.add(new File([new Uint8Array(signature)], name, { type: 'image/png' }));
        }
        document
          .querySelector('[data-testid="composer"]')!
          .dispatchEvent(
            new DragEvent(eventType, { bubbles: true, cancelable: true, dataTransfer: data }),
          );
      },
      { fileNames: names, signature: PNG_SIGNATURE, eventType: type },
    );
  await dispatch('dragenter');
  await expect(page.getByTestId('composer-drop-target')).toBeVisible();
  await dispatch('drop');
  await expect(page.getByTestId('composer-drop-target')).toBeHidden();
}

async function mediaIdsByRun(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
      mediaIdsByRun?: Record<string, string[]>;
    };
    return Object.values(state.mediaIdsByRun ?? {}).flat();
  });
}

test('pasting an image imports it through the typed attach path and sends only its ID', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await pasteImage(page, 'pasted.png');
  await expect(page.getByTestId('attachment-chip')).toContainText('pasted.png');
  await expect(page.getByTestId('attachment-thumb')).toHaveCount(1);

  // Raw bytes never persist: the fake IPC keeps only opaque IDs and a tiny preview.
  const storedMedia = await page.evaluate(() => {
    const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
      mediaById?: Record<string, unknown>;
    };
    return Object.values(state.mediaById ?? {});
  });
  expect(storedMedia).toHaveLength(1);
  expect(storedMedia[0]).not.toHaveProperty('data');
  expect(storedMedia[0]).not.toHaveProperty('bytes');

  await page.getByTestId('composer-input').fill('jelaskan');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('bubble-image')).toHaveCount(1);
  await expect
    .poll(async () => (await mediaIdsByRun(page)).some((id) => id.startsWith('media-paste-')))
    .toBe(true);
});

test('dropping files shows a drop target and attaches several images as a grid', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  await dropImages(page, ['alpha.png', 'beta.png']);
  await expect(page.getByTestId('attachment-chip')).toHaveCount(2);

  await page.getByTestId('composer-input').fill('dua gambar');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('bubble-image')).toHaveCount(2);
  expect(
    await page.getByTestId('bubble-media').evaluate((el) => getComputedStyle(el).display),
  ).toBe('grid');
  await expect.poll(async () => (await mediaIdsByRun(page)).length).toBe(2);
});

test('a sent image opens a keyboard-reachable lightbox that Esc closes', async ({ page }) => {
  await page.goto('/?fake=1&image=1');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('lihat');
  await page.getByTestId('send-button').click();

  const opener = page.getByTestId('bubble-image-open').first();
  await opener.focus();
  await expect(opener).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('lightbox')).toBeVisible();
  await expect(page.getByTestId('lightbox-image')).toHaveAttribute('alt', 'whiteboard.png');
  await expect(page.getByTestId('lightbox-close')).toBeFocused();

  await page.keyboard.press('Escape');
  await expect(page.getByTestId('lightbox')).toHaveCount(0);
});

test('off-screen bubble media unloads like a parked artifact and reloads in view', async ({
  page,
}) => {
  await page.goto('/?fake=1&image=1');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('simpan');
  await page.getByTestId('send-button').click();

  const image = page.getByTestId('bubble-image').first();
  await expect(image).toHaveAttribute('data-media-view', 'live');
  const preview = await image.getAttribute('src');
  expect(preview).toBeTruthy();

  await page.evaluate(() => {
    (document.querySelector('[data-testid="thread"]') as HTMLElement).style.transform =
      'translateY(-4000px)';
  });
  await expect.poll(() => image.getAttribute('data-media-view')).toBe('parked');
  expect(await image.getAttribute('src')).not.toBe(preview);

  await page.evaluate(() => {
    (document.querySelector('[data-testid="thread"]') as HTMLElement).style.transform = '';
  });
  await expect.poll(() => image.getAttribute('data-media-view')).toBe('live');
  await expect(image).toHaveAttribute('src', preview!);
});
