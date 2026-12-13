import { expect, test, type Page } from '@playwright/test';

/**
 * Seam 2: an attached voice memo shows name, size and duration in the chip,
 * and the sent bubble keeps a native, keyboard-accessible audio player after a
 * restart. The fake IPC exposes only an opaque media:// route, never bytes.
 */
async function seedAudioModel(page: Page): Promise<void> {
  await page.addInitScript(() => {
    try {
      const stamp = '2026-11-29T00:00:00.000Z';
      localStorage.setItem(
        'sasmita.connections.v1',
        JSON.stringify({
          profiles: [
            {
              id: 'profile-audio',
              kind: 'openai-compatible',
              displayName: 'Audio provider',
              baseUrl: 'https://audio.test/v1',
              auth: '',
              headers: null,
              createdAt: stamp,
              updatedAt: stamp,
            },
          ],
          models: {
            'profile-audio': [
              {
                id: 'model-audio',
                capabilities: {
                  tools: 'supported',
                  vision: 'unknown',
                  audioInput: 'supported',
                  videoInput: 'unknown',
                  contextWindow: null,
                },
                limitedSupport: false,
              },
            ],
          },
        }),
      );
    } catch {
      // about:blank has no storage; the seed runs again on the app origin.
    }
  });
}

test('voice memo chip and audio player survive a restart (ID)', async ({ page }) => {
  await seedAudioModel(page);
  await page.goto('/?fake=1&audio=1');
  await page.getByTestId('attach-button').click();

  const chip = page.getByTestId('attachment-chip');
  await expect(chip).toContainText('voice-note.mp3');
  await expect(chip).toContainText('2.0 KB');
  await expect(chip).toContainText('0:03');

  await page.getByTestId('composer-input').fill('Ringkas rekaman ini');
  await page.getByTestId('send-button').click();
  const player = page.getByTestId('bubble-audio');
  await expect(player).toBeVisible();
  await expect(player).toHaveAttribute('controls', '');
  await expect(player).toHaveAttribute('src', 'media://media-audio-1');
  await expect(player).toHaveAttribute('aria-label', 'Putar rekaman audio: voice-note.mp3');

  await page.reload();
  await expect(page.getByTestId('bubble-audio')).toHaveAttribute('src', 'media://media-audio-1');
  await expect(page.getByTestId('bubble-audio')).toHaveAttribute(
    'aria-label',
    'Putar rekaman audio: voice-note.mp3',
  );
});

test('chip, player and refusals use English copy when the locale is English', async ({ page }) => {
  await seedAudioModel(page);
  await page.goto('/?fake=1&audio=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('attach-button').click();
  const chip = page.getByTestId('attachment-chip');
  await expect(chip).toContainText('voice-note.mp3');
  await expect(chip).toContainText('2.0 KB');
  await expect(chip).toContainText('0:03');

  await page.getByTestId('composer-input').fill('Summarise this clip');
  await page.getByTestId('send-button').click();
  await expect(page.getByTestId('bubble-audio')).toHaveAttribute(
    'aria-label',
    'Play audio recording: voice-note.mp3',
  );

  await page.goto('/?fake=1&audio=large');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('send-notice')).toContainText(
    'The audio file is too large. The limit is 25 MB.',
  );

  await page.goto('/?fake=1&audio=bad');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('send-notice')).toContainText(
    'This audio format is not supported. Use WAV or MP3.',
  );
});

test('oversized and unsupported audio are refused in plain Indonesian', async ({ page }) => {
  await seedAudioModel(page);
  await page.goto('/?fake=1&audio=large');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('send-notice')).toContainText(
    'Audio terlalu besar. Maksimal 25 MB.',
  );
  await expect(page.getByTestId('attachment-chip')).toHaveCount(0);

  await page.goto('/?fake=1&audio=bad');
  await page.getByTestId('attach-button').click();
  await expect(page.getByTestId('send-notice')).toContainText(
    'Format audio tidak didukung. Gunakan WAV atau MP3.',
  );
});
