import { i18n } from './i18n.svelte';
import type { RunEvent, RunRecord, ToolStep } from './types';

export { ACTIVE_STATUSES, SETTLED_STATUSES, answerFromSnapshot, isActiveStatus } from './runStatus';

/**
 * Continue is offered only for interrupted runs the shell proved resumable
 * (#232/#233). Fail closed for ACP (finding 7): an ACP run may Continue only
 * when continuable is affirmed true — a legacy ACP record with the flag
 * absent (undefined) proves nothing and must never offer Continue. Native
 * records without the flag keep the old behavior.
 */
export function canContinue(run: RunRecord | null | undefined): boolean {
  if (run?.status !== 'interrupted') return false;
  if (run.providerKind === 'acp') return run.continuable === true;
  return run.continuable !== false;
}

export function isUncontinuableACP(run: RunRecord | null | undefined): boolean {
  return run?.providerKind === 'acp' && run?.continuable !== true;
}

export function activityLabel(status: string): string {
  switch (status) {
    case 'queued':
      return i18n.t('statusQueued');
    case 'preparing':
      return i18n.t('statusPreparing');
    case 'cancelling':
      return i18n.t('statusCancelling');
    case 'awaiting_approval':
      return i18n.t('statusAwaitingApproval');
    case 'awaiting_user':
      return i18n.t('statusAwaitingUser');
    case 'paused':
      return i18n.t('statusPaused');
    default:
      return i18n.t('working');
  }
}

/** The SQL a query_table step ran, shown folded in the activity timeline. */
export function querySQL(step: ToolStep): string {
  if (step.name !== 'query_table' || !step.input) return '';
  try {
    const args = JSON.parse(step.input) as { sql?: unknown };
    return typeof args.sql === 'string' ? args.sql : '';
  } catch {
    return '';
  }
}

/** Highest monotonic seq in a recorded stream; 0 for an empty stream. */
export function latestSeq(events: RunEvent[]): number {
  return events.reduce((max, event) => Math.max(max, event.seq), 0);
}

