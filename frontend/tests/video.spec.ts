import { expect, test, type Page } from '@playwright/test';

/**
 * Seam 2: the composer chip shows the recording's name, size and duration; the
 * bubble shows a static poster and only creates the player on play. The fake
 * IPC keeps only an opaque media:// descriptor, never video bytes.
 */
async function fakeRuns(page: Page): Promise<unknown[]> {
  return page.evaluate(() => {
    const state = JSON.parse(localStorage.getItem('sasmita.fake.v1') ?? '{}') as {
      runs?: unknown[];
    };
    return state.runs ?? [];
  });
}

async function attachSendAndPlay(page: Page, question: string): Promise<void> {
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('attachment-chip')).toContainText('screen-recording.mp4');
  await expect(page.getByTestId('attachment-meta')).toContainText('0:12');

  await page.getByTestId('composer-input').fill(question);
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('attachment-chip')).toHaveCount(0);

  const poster = page.getByTestId('bubble-video-poster');
  await expect(poster).toHaveCount(1);
  await expect(page.getByTestId('bubble-video-duration')).toContainText('0:12');
  await expect(page.getByTestId('bubble-video-player')).toHaveCount(0);
  await poster.click();
  const player = page.getByTestId('bubble-video-player');
  await expect(player).toHaveCount(1);
  await expect(player).toHaveAttribute('src', 'media://media-video-1');
  expect(await fakeRuns(page)).toHaveLength(1);
}

test('video chip, poster-only bubble and lazy player (ID)', async ({ page }) => {
  await page.goto('/?fake=1&video=1');
  await attachSendAndPlay(page, 'Apa isi rekaman ini?');

  // After a restart canonical history still renders a poster, not a player.
  await page.reload();
  await expect(page.getByTestId('bubble-video-poster')).toHaveCount(1);
  await expect(page.getByTestId('bubble-video-player')).toHaveCount(0);
});

test('the same video flow uses English copy when the language is English', async ({ page }) => {
  await page.goto('/?fake=1&video=1');
  await page.getByTestId('toggle-language').click();
  await expect(page.getByTestId('attach-button')).toHaveAttribute('aria-label', 'Attach');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('What is in this recording?');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('bubble-video-poster')).toHaveAttribute('aria-label', /Play video/);
  await page.getByTestId('bubble-video-poster').click();
  await expect(page.getByTestId('bubble-video-player')).toHaveCount(1);
});

test('refused formats and oversized videos get plain ID/EN errors', async ({ page }) => {
  await page.goto('/?fake=1&videoFormat=1');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('send-notice')).toContainText(
    'Format video tidak didukung. Gunakan MP4 atau WebM.',
  );

  await page.goto('/?fake=1&videoLarge=1');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('send-notice')).toContainText(
    'Video terlalu besar. Maksimal 20 MB.',
  );

  await page.getByTestId('toggle-language').click();
  await page.goto('/?fake=1&videoFormat=1');
  await expect(page.getByTestId('toggle-language')).toHaveAttribute('title', 'Language');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('send-notice')).toContainText(
    'Video format is not supported. Use MP4 or WebM.',
  );
});

test('a model without video input refuses the send in both languages', async ({ page }) => {
  await page.addInitScript(() => {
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
            'profile-ok': [
              {
                id: 'model-text',
                limitedSupport: false,
                capabilities: {
                  tools: 'supported',
                  vision: 'supported',
                  audioInput: 'supported',
                  videoInput: 'unsupported',
                  contextWindow: null,
                },
              },
            ],
          },
        }),
      );
    } catch {
      // about:blank has no storage; the seed runs again on the app origin.
    }
  });
  await page.goto('/?fake=1&video=1');
  await page.getByTestId('attach-button').click();
  await page.getByTestId('composer-input').fill('Apa isi rekaman ini?');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('send-refusal')).toContainText(
    'Model ini tidak dapat membaca video.',
  );
  expect(await fakeRuns(page)).toHaveLength(0);

  await page.getByTestId('toggle-language').click();
  await page.getByTestId('composer-input').fill('What is in this recording?');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('send-refusal')).toContainText('This model cannot read video.');
  expect(await fakeRuns(page)).toHaveLength(0);
});
