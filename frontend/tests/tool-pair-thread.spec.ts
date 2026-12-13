import { expect, test } from '@playwright/test';

/**
 * Seam 1: canonical history can hold assistant tool_use and user tool_result
 * turns. They are replay-only (ADR-0001), so the chat thread must project only
 * the prompt and the answer — no empty bubbles or repeated Answer headings
 * (ticket #135).
 */
test('tool-pair records never render empty bubbles', async ({ page }) => {
  await page.addInitScript(() => {
    const now = new Date().toISOString();
    const conversation = {
      id: 'conv-tools',
      projectId: 'p1',
      title: 'Tool replay',
      activeModeId: 'chat',
      createdAt: now,
      updatedAt: now,
    };
    localStorage.setItem(
      'sasmita.fake.v1',
      JSON.stringify({
        conversations: [conversation],
        details: {
          'conv-tools': {
            conversation,
            messages: [
              {
                id: 'u1',
                conversationId: 'conv-tools',
                role: 'user',
                text: 'compute for me',
                createdAt: now,
              },
              {
                id: 'a1',
                conversationId: 'conv-tools',
                role: 'assistant',
                text: '',
                createdAt: now,
              },
              { id: 'u2', conversationId: 'conv-tools', role: 'user', text: '', createdAt: now },
              {
                id: 'a2',
                conversationId: 'conv-tools',
                role: 'assistant',
                text: 'The answer is 2.',
                createdAt: now,
              },
            ],
          },
        },
      }),
    );
  });
  await page.goto('/?fake=1');

  await expect(page.getByTestId('user-message')).toHaveCount(1);
  await expect(page.getByTestId('user-message')).toContainText('compute for me');
  await expect(page.getByTestId('assistant-answer')).toHaveCount(1);
  await expect(page.getByTestId('answer-title')).toHaveCount(1);
  await expect(page.getByTestId('assistant-answer')).toContainText('The answer is 2.');
});
