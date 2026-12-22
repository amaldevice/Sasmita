// Conversation-scoped report UI state (ticket #175 T3, R-03). The report view
// used to share one runActive/editBusy/error/notice across every chat, so a
// failure in one conversation lingered into the next. Every write names the
// conversation it belongs to; switching chats swaps the projection instead of
// sharing it. Follows the conversationScope.ts pattern: these reducers are
// pure, and App.svelte owns the one $state copy.

/** All view-local report controller state for one conversation. */
export interface ReportUI {
  /** A background outline/draft run is streaming for this conversation. */
  runActive: boolean;
  /** A synchronous section/task edit or export is in flight. */
  editBusy: boolean;
  /** CreateReport is in flight (R-08: Create stays disabled until it lands). */
  creating: boolean;
  /** Pause/Cancel is in flight (R-08: both stay disabled until it lands). */
  acting: boolean;
  /** Last report failure scoped to this conversation. */
  error: string;
  /** Last report notice (export ref, budget exhausted) for this conversation. */
  notice: string;
  /** Monotonic refreshReports sequence; stale responses never write (R-07). */
  seq: number;
  /** Last exported artifact id, so the notice can open it (R-13). */
  exportArtifactId: string;
}

export function initialReportUI(): ReportUI {
  return {
    runActive: false,
    editBusy: false,
    creating: false,
    acting: false,
    error: '',
    notice: '',
    seq: 0,
    exportArtifactId: '',
  };
}

export type ReportUIStates = Record<string, ReportUI>;

/** Standalone scope for the report view when no chat is selected. */
export const standaloneReportScope = 'standalone';

/** Newest-first report order with an id tie-break so same-millisecond
 *  siblings list deterministically (spec #175 pt.1 history). */
export function sortReportsNewest<T extends { updatedAt?: string | null; id?: string | null }>(
  tasks: T[],
): T[] {
  const stamp = (task: T): string => task.updatedAt ?? '';
  const tie = (task: T): string => task.id ?? '';
  return [...tasks].sort((a, b) =>
    stamp(a) === stamp(b) ? (tie(a) < tie(b) ? 1 : -1) : stamp(a) < stamp(b) ? 1 : -1,
  );
}

export function reportUIFor(states: ReportUIStates, conversationId: string): ReportUI {
  return states[conversationId] ?? initialReportUI();
}

/**
 * Scope key for report UI state. Chat-linked reports share their
 * conversation's projection; a standalone task (no conversation) gets a
 * per-task key so its error/notice/run flags never leak into (or out of)
 * another report, and the pre-task form uses the standalone scope (R-03).
 */
export function reportScopeKey(
  conversationId: string,
  task?: { id: string; conversationId: string } | null,
): string {
  if (task && !task.conversationId) return `report:${task.id}`;
  return conversationId || standaloneReportScope;
}

function patchReportUI(
  states: ReportUIStates,
  conversationId: string,
  patch: Partial<ReportUI>,
): ReportUIStates {
  return { ...states, [conversationId]: { ...reportUIFor(states, conversationId), ...patch } };
}

/** Claim the next refreshReports sequence number for a conversation. Older
 *  in-flight responses compare against it and drop instead of wiping (R-07). */
export function nextReportSeq(states: ReportUIStates, conversationId: string): ReportUIStates {
  const current = reportUIFor(states, conversationId);
  return { ...states, [conversationId]: { ...current, seq: current.seq + 1 } };
}

export function setReportRunActive(
  states: ReportUIStates,
  conversationId: string,
  runActive: boolean,
): ReportUIStates {
  return patchReportUI(states, conversationId, { runActive });
}

export function setReportEditBusy(
  states: ReportUIStates,
  conversationId: string,
  editBusy: boolean,
): ReportUIStates {
  return patchReportUI(states, conversationId, { editBusy });
}

export function setReportCreating(
  states: ReportUIStates,
  conversationId: string,
  creating: boolean,
): ReportUIStates {
  return patchReportUI(states, conversationId, { creating });
}

export function setReportActing(
  states: ReportUIStates,
  conversationId: string,
  acting: boolean,
): ReportUIStates {
  return patchReportUI(states, conversationId, { acting });
}

export function setReportError(
  states: ReportUIStates,
  conversationId: string,
  error: string,
): ReportUIStates {
  return patchReportUI(states, conversationId, { error });
}

export function setReportNotice(
  states: ReportUIStates,
  conversationId: string,
  notice: string,
  exportArtifactId?: string,
): ReportUIStates {
  return patchReportUI(
    states,
    conversationId,
    exportArtifactId === undefined ? { notice } : { notice, exportArtifactId },
  );
}

/** Section version conflicts carry this stable sentinel from the Go service
 *  (domain.ErrSectionConflict) and the fake IPC (#276). */
export const SECTION_CONFLICT = 'section version conflict';

/** Whether an edit failure is a stale-section conflict (#276). A conflict
 *  reloads the newest content and shows the conflict copy; any other error
 *  keeps its own message. */
export function isSectionConflict(cause: unknown): boolean {
  const message = cause instanceof Error ? cause.message : String(cause);
  return message.includes(SECTION_CONFLICT);
}

/** The message to show for a failed report edit, plus whether the caller
 *  should reload the task so the writer sees the newest content (#276). */
export function reportEditFailure(
  cause: unknown,
  conflictCopy: string,
): { message: string; reload: boolean } {
  if (isSectionConflict(cause)) return { message: conflictCopy, reload: true };
  return {
    message: cause instanceof Error ? cause.message : String(cause),
    reload: false,
  };
}

/** Run a report edit action and fold its outcome into the scoped report UI
 *  state (#276). A stale-section conflict shows the conflict copy and asks the
 *  caller to reload the newest content; any other failure keeps its own
 *  message and does not reload. The action always clears the busy flag. */
export async function runReportEdit(
  states: ReportUIStates,
  owner: string,
  action: () => Promise<void>,
  conflictCopy: string,
  reload: () => Promise<void>,
): Promise<ReportUIStates> {
  let next = setReportEditBusy(states, owner, true);
  next = setReportError(next, owner, '');
  try {
    await action();
    await reload();
  } catch (cause) {
    const failure = reportEditFailure(cause, conflictCopy);
    next = setReportError(next, owner, failure.message);
    if (failure.reload) await reload();
  } finally {
    next = setReportEditBusy(next, owner, false);
  }
  return next;
}

/** Drop every view-local report projection owned by a deleted conversation. */
export function forgetReportUI(states: ReportUIStates, conversationId: string): ReportUIStates {
  if (!(conversationId in states)) return states;
  const { [conversationId]: _gone, ...rest } = states;
  return rest;
}
