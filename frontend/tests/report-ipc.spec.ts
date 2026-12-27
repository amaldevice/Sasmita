import { expect, test } from '@playwright/test';
import { continueSectionCommand, rewriteSelectionCommand } from '../src/lib/reportIpc';

/** The desktop shell binds RewriteSelection and ContinueSection as one DTO
 *  argument each (internal/desktop GenerationCommands). Positional strings fail
 *  before appsvc sees them, so pin the exact payload that crosses the bridge. */
test('section edits cross the bridge as a single DTO argument', async () => {
  const calls: { method: string; args: unknown[] }[] = [];
  (globalThis as { mygo?: unknown }).mygo = {
    callWith: (method: string, args: unknown[]) => {
      calls.push({ method, args });
      return Promise.resolve();
    },
  };

  await rewriteSelectionCommand('task-1', 'section-1', 'Original', 'Revised', 3);
  await continueSectionCommand('task-1', 'section-1', 'add a case study', 4);

  expect(calls).toEqual([
    {
      method: 'shellService.RewriteSelection',
      args: [
        { taskId: 'task-1', sectionId: 'section-1', old: 'Original', new: 'Revised', revision: 3 },
      ],
    },
    {
      method: 'shellService.ContinueSection',
      args: [
        {
          taskId: 'task-1',
          sectionId: 'section-1',
          instruction: 'add a case study',
          revision: 4,
        },
      ],
    },
  ]);
});
