import { expect, test, type Page } from '@playwright/test';

/**
 * Seam 2: the composer refuses media the selected model cannot read, offers a
 * one-click switch to a capable model, and only notifies (without blocking)
 * when support is unknown. The fake IPC mirrors the Go send gate, so the test
 * observes the typed boundary through localStorage rather than component state.
 */
type GateCaps = { vision?: string; audioInput?: string; videoInput?: string };

async function seedModels(
  page: Page,
  models: { id: string; capabilities: GateCaps }[],
): Promise<void> {
  await page.addInitScript((seeded) => {
    try {
      const stamp = '2026-11-29T00:00:00.000Z';
      localStorage.setItem(
        'sasmita.connections.v1',
        JSON.stringify({
          profiles: [
            {
              id: 'profile-ok',
              kind: 'openai-compatible',
              displayName: 'Gate provider',
              baseUrl: 'https://gate.test/v1',
              auth: '',
              headers: null,
              createdAt: stamp,
              updatedAt: stamp,
            },
          ],
          models: {
            'profile-ok': seeded.map((m) => ({
              id: m.id,
              capabilities: {
                tools: 'supported',
                vision: m.capabilities.vision ?? 'unknown',
                audioInput: m.capabilities.audioInput ?? 'unknown',
                videoInput: m.capabilities.videoInput ?? 'unknown',
                contextWindow: null,
              },
              limitedSupport: false,
            })),
          },
        }),
      );
    } catch {
      // about:blank has no storage; the seed runs again on the app origin.
    }
  }, models);
}

async function fakeRuns(page: Page): Promise<unknown[]> {
  return page.evaluate(() => {
    const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
      runs?: unknown[];
    };
    return state.runs ?? [];
  });
}

async function fakeMediaIds(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
      mediaIdsByRun?: Record<string, string[]>;
    };
    return Object.values(state.mediaIdsByRun ?? {}).flat();
  });
}

test('unsupported audio refuses the send and offers a one-click switch (ID)', async ({ page }) => {
  await seedModels(page, [
    {
      id: 'model-no-audio',
      capabilities: { vision: 'supported', audioInput: 'unsupported', videoInput: 'supported' },
    },
    {
      id: 'model-audio',
      capabilities: { vision: 'supported', audioInput: 'supported', videoInput: 'unknown' },
    },
  ]);
  await page.goto('/?fake=1&audio=1');
  await expect(page.getByTestId('model-chip')).toContainText('model-no-audio');

  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('attachment-chip')).toContainText('voice-note.mp3');
  await page.getByTestId('composer-input').fill('Ringkas rekaman ini');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('send-refusal')).toContainText(
    'Model ini tidak dapat membaca audio.',
  );
  await expect(page.getByTestId('switch-model-model-audio')).toBeVisible();
  await expect(page.getByTestId('switch-model-model-no-audio')).toHaveCount(0);
  expect(await fakeRuns(page)).toHaveLength(0);
  expect(await fakeMediaIds(page)).not.toContain('media-audio-1');

  // The attachment survives the refusal; switching model sends it on retry.
  await page.getByTestId('switch-model-model-audio').click();
  await expect(page.getByTestId('model-chip')).toContainText('model-audio');
  await expect(page.getByTestId('attachment-chip')).toContainText('voice-note.mp3');
  await page.getByTestId('composer-input').fill('Ringkas rekaman ini');
  await page.getByTestId('send-button').click();
  await expect.poll(() => fakeRuns(page)).toHaveLength(1);
  expect(await fakeMediaIds(page)).toContain('media-audio-1');
});

test('unknown support shows a non-blocking notice and still sends', async ({ page }) => {
  await seedModels(page, [
    {
      id: 'model-unknown',
      capabilities: { vision: 'unknown', audioInput: 'unknown', videoInput: 'unknown' },
    },
    { id: 'model-audio', capabilities: { audioInput: 'supported' } },
  ]);
  await page.goto('/?fake=1&audio=1');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('Apa isi rekaman ini?');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('send-notice')).toContainText('Dukungan media');
  await expect(page.getByTestId('send-refusal')).toHaveCount(0);
  await expect.poll(() => fakeRuns(page)).toHaveLength(1);
  expect(await fakeMediaIds(page)).toContain('media-audio-1');
});

test('supported audio sends without a refusal or an unknown notice', async ({ page }) => {
  await seedModels(page, [
    {
      id: 'model-audio',
      capabilities: { vision: 'supported', audioInput: 'supported', videoInput: 'unsupported' },
    },
  ]);
  await page.goto('/?fake=1&audio=1');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('Apa isi rekaman ini?');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('send-refusal')).toHaveCount(0);
  await expect(page.getByTestId('send-notice')).toHaveCount(0);
  await expect.poll(() => fakeRuns(page)).toHaveLength(1);
  expect(await fakeMediaIds(page)).toContain('media-audio-1');
});

test('the refusal and switch action use English copy when the locale is English', async ({
  page,
}) => {
  await seedModels(page, [
    { id: 'model-no-audio', capabilities: { audioInput: 'unsupported' } },
    { id: 'model-audio', capabilities: { audioInput: 'supported' } },
  ]);
  await page.goto('/?fake=1&audio=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('Summarise this clip');
  await page.getByTestId('send-button').click();

  await expect(page.getByTestId('send-refusal')).toContainText('This model cannot read audio.');
  await expect(page.getByTestId('switch-model-model-audio')).toContainText('Switch model');
  expect(await fakeRuns(page)).toHaveLength(0);
});

test('settings lists image, audio and video support in both languages', async ({ page }) => {
  await seedModels(page, [
    {
      id: 'model-cap',
      capabilities: { vision: 'supported', audioInput: 'unsupported', videoInput: 'unknown' },
    },
  ]);
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await page.getByTestId('open-connections').click();
  await page.getByTestId('load-models').click();
  const row = page.getByTestId('model-row').first();
  await expect(row).toContainText('gambar: didukung');
  await expect(row).toContainText('audio: tidak didukung');
  await expect(row).toContainText('video: tidak diketahui');

  // The locale switch lives behind the settings modal (#210); dismiss,
  // switch, and reopen before asserting the English capability labels.
  await page.getByTestId('settings-modal-close').click();
  await page.getByTestId('lang-en').click();
  await page.getByTestId('open-connections').click();
  await page.getByTestId('load-models').click();
  await expect(row).toBeVisible();
  await expect(row).toContainText('image: supported');
  await expect(row).toContainText('audio: unsupported');
  await expect(row).toContainText('video: unknown');
});
