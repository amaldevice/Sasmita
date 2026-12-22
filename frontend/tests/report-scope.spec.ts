import { expect, test } from '@playwright/test';
import {
  forgetReportUI,
  initialReportUI,
  isSectionConflict,
  nextReportSeq,
  reportEditFailure,
  reportScopeKey,
  reportUIFor,
  runReportEdit,
  setReportActing,
  setReportCreating,
  setReportEditBusy,
  setReportError,
  setReportNotice,
  setReportRunActive,
  sortReportsNewest,
  standaloneReportScope,
} from '../src/lib/reportScope';

/** R-03: every conversation owns its report controller UI. A failure, notice
 *  or in-flight flag in one chat never leaks into another. */
test('report UI state is scoped per conversation', () => {
  let states = {};
  states = setReportError(states, 'conv-a', 'boom');
  states = setReportRunActive(states, 'conv-a', true);
  states = setReportNotice(states, 'conv-a', 'exported');
  states = setReportCreating(states, 'conv-a', true);
  states = setReportActing(states, 'conv-a', true);
  states = setReportEditBusy(states, 'conv-a', true);

  const other = reportUIFor(states, 'conv-b');
  expect(other).toEqual(initialReportUI());

  const own = reportUIFor(states, 'conv-a');
  expect(own.error).toBe('boom');
  expect(own.runActive).toBe(true);
  expect(own.notice).toBe('exported');
  expect(own.creating).toBe(true);
  expect(own.acting).toBe(true);
  expect(own.editBusy).toBe(true);
});

/** R-03: deleting a conversation drops its report projection. */
test('forgetting a conversation drops only its report state', () => {
  let states = {};
  states = setReportError(states, 'conv-a', 'boom');
  states = setReportError(states, 'conv-b', 'other');
  states = forgetReportUI(states, 'conv-a');
  expect(reportUIFor(states, 'conv-a')).toEqual(initialReportUI());
  expect(reportUIFor(states, 'conv-b').error).toBe('other');
});

/** R-07: refresh responses carry a per-conversation sequence so a stale
 *  response can be told apart from the latest one. */
test('report refresh sequence is per conversation', () => {
  let states = {};
  states = nextReportSeq(states, 'conv-a');
  states = nextReportSeq(states, 'conv-a');
  expect(reportUIFor(states, 'conv-a').seq).toBe(2);
  expect(reportUIFor(states, 'conv-b').seq).toBe(0);
});

/** R-13: the export notice keeps the artifact id that opens it. */
test('report notice keeps the export artifact id', () => {
  let states = {};
  states = setReportNotice(states, 'conv-a', 'artifact://export-x', 'export-x');
  expect(reportUIFor(states, 'conv-a').exportArtifactId).toBe('export-x');
  states = setReportNotice(states, 'conv-a', 'plain');
  expect(reportUIFor(states, 'conv-a').notice).toBe('plain');
  expect(reportUIFor(states, 'conv-a').exportArtifactId).toBe('export-x');
});

/** R-03 fix: standalone tasks get a per-task scope; the pre-task form and
 *  chat-linked tasks keep the conversation (or standalone) scope. */
test('report scope key isolates standalone tasks', () => {
  expect(reportScopeKey('conv-a', { id: 't1', conversationId: 'conv-a' })).toBe('conv-a');
  expect(reportScopeKey('', null)).toBe(standaloneReportScope);
  expect(reportScopeKey('', { id: 't1', conversationId: '' })).toBe('report:t1');
  expect(reportScopeKey('', { id: 't2', conversationId: '' })).toBe('report:t2');
  expect(reportScopeKey('conv-a', { id: 't3', conversationId: '' })).toBe('report:t3');

  let states = {};
  states = setReportError(states, 'report:t1', 'boom');
  expect(reportUIFor(states, 'report:t2')).toEqual(initialReportUI());
  expect(reportUIFor(states, standaloneReportScope)).toEqual(initialReportUI());
  expect(reportUIFor(states, 'report:t1').error).toBe('boom');
});

/** Spec pt.1: the standalone history lists every report — chat-linked and
 *  standalone — newest first, while the scoped list stays per chat. */
test('report history sorts newest-first with a stable tie-break', () => {
  const tasks = [
    { id: 't1', updatedAt: '2026-01-01T00:00:00.000Z' },
    { id: 't3', updatedAt: '2026-01-01T00:00:00.000Z' },
    { id: 't2', updatedAt: '2026-01-02T00:00:00.000Z' },
  ];
  expect(sortReportsNewest(tasks).map((task) => task.id)).toEqual(['t2', 't3', 't1']);
  expect(tasks.map((task) => task.id)).toEqual(['t1', 't3', 't2']);
});

/** #276: a stale section edit surfaces the conflict copy and reloads the newest
 *  content; any other edit failure keeps its own message and does not reload. */
test('a section conflict shows the conflict copy and reloads the latest content', () => {
  const conflict = new Error('section version conflict');
  expect(reportEditFailure(conflict, 'Bagian ini sudah berubah.')).toEqual({
    message: 'Bagian ini sudah berubah.',
    reload: true,
  });
  expect(reportEditFailure(new Error('old text not found'), 'Bagian ini sudah berubah.')).toEqual({
    message: 'old text not found',
    reload: false,
  });
  expect(isSectionConflict(conflict)).toBe(true);
  expect(isSectionConflict(new Error('old text not found'))).toBe(false);
});

/** #276: the reportEdit flow (runReportEdit) surfaces the conflict copy and
 *  reloads the newest content on a stale-section conflict, so the writer sees
 *  the latest section and can retry; a non-conflict failure shows its own
 *  message and does not reload. The busy flag always clears. */
test('runReportEdit shows the conflict copy and reloads the latest content', async () => {
  const conflict = new Error('section version conflict');
  let reloads = 0;
  let latest = 'old content';
  const reload = async () => {
    reloads++;
    latest = 'newest content';
  };
  const states = await runReportEdit(
    {},
    'report:t1',
    async () => {
      throw conflict;
    },
    'Bagian ini sudah berubah. Isi terbaru sudah dimuat; coba lagi.',
    reload,
  );
  const ui = reportUIFor(states, 'report:t1');
  expect(ui.error).toBe('Bagian ini sudah berubah. Isi terbaru sudah dimuat; coba lagi.');
  expect(ui.editBusy).toBe(false);
  expect(reloads).toBe(1);
  expect(latest).toBe('newest content');
});

test('runReportEdit keeps a non-conflict error and does not reload', async () => {
  let reloads = 0;
  const states = await runReportEdit(
    {},
    'report:t1',
    async () => {
      throw new Error('old text not found');
    },
    'Bagian ini sudah berubah.',
    async () => {
      reloads++;
    },
  );
  const ui = reportUIFor(states, 'report:t1');
  expect(ui.error).toBe('old text not found');
  expect(ui.editBusy).toBe(false);
  expect(reloads).toBe(0);
});

test('runReportEdit reloads after a successful edit and clears busy', async () => {
  let reloads = 0;
  const states = await runReportEdit(
    {},
    'report:t1',
    async () => {},
    'Bagian ini sudah berubah.',
    async () => {
      reloads++;
    },
  );
  const ui = reportUIFor(states, 'report:t1');
  expect(ui.error).toBe('');
  expect(ui.editBusy).toBe(false);
  expect(reloads).toBe(1);
});
