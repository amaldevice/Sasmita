import { expect, test } from '@playwright/test';
import {
  forgetReportUI,
  initialReportUI,
  nextReportSeq,
  reportUIFor,
  setReportActing,
  setReportCreating,
  setReportEditBusy,
  setReportError,
  setReportNotice,
  setReportRunActive,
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
