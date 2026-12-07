import type { Approval, RunEvent, RunSnapshot, SearchSource, ToolStep, UIBlock } from './types';
import type { UsageData } from './usage';
import { isCancelling, isStreaming, initialRunState, reduceRun, type ChatRunState, type RunUIAction } from './runState';

/**
 * The mutable owner of run UI state. All writes go through `dispatch`, which
 * delegates to the single pure reducer in `runState.ts`; the getters keep the
 * public shape that App.svelte and the components already consume.
 */
export class ChatRun {
  state = $state<ChatRunState>(initialRunState());

  get runId(): string { return this.state.runId; }
  get answer(): string { return this.state.answer; }
  /** Live Reasoning Trace for this run, shown while streaming. */
  get reasoning(): string { return this.state.reasoning; }
  get streaming(): boolean { return isStreaming(this.state); }
  get status(): string { return this.state.status; }
  get cancelling(): boolean { return isCancelling(this.state); }
  get seq(): number { return this.state.seq; }
  get error(): string { return this.state.error; }
  get deltaCount(): number { return this.state.deltaCount; }
  get usage(): UsageData | null { return this.state.usage; }
  get steps(): ToolStep[] { return this.state.steps; }
  get sources(): SearchSource[] { return this.state.sources; }
  get webSearchUnavailable(): boolean { return this.state.webSearchUnavailable; }
  get providerFromSearch(): string { return this.state.providerFromSearch; }
  get resultCountFromSearch(): number { return this.state.resultCountFromSearch; }
  get approval(): Approval | null { return this.state.approval; }
  get blocks(): UIBlock[] { return this.state.blocks; }
  /** A visual tool was proposed but its visual has not arrived yet. */
  get visualPending(): boolean { return this.state.visualPending; }
  /** Most recent sandboxed artifact produced by this run. */
  get artifactRef(): string { return this.state.artifactRef; }
  /** Final validation reason when the bounded revision loop gave up (#84). */
  get artifactRejection(): { ref: string; reason: string; attempts: number } | null {
    return this.state.artifactRejection;
  }
  get startedAt(): string { return this.state.startedAt; }
  get lastEventAt(): string { return this.state.lastEventAt; }

  /** Elapsed seconds between the first and most recent recorded event. */
  elapsedSeconds = $derived.by(() => {
    const { startedAt, lastEventAt } = this.state;
    if (!startedAt || !lastEventAt) return 0;
    const span = Date.parse(lastEventAt) - Date.parse(startedAt);
    return Number.isFinite(span) ? Math.max(0, Math.floor(span / 1000)) : 0;
  });

  dispatch(action: RunUIAction): void {
    this.state = reduceRun(this.state, action);
  }

  setRunId(id: string): void {
    this.dispatch({ type: 'setRunId', runId: id });
  }

  /** Stops the pulse as soon as the user answers, before the next event. */
  clearApproval(): void {
    this.dispatch({ type: 'approvalResolved' });
  }

  /** Startup recovery: one action hydrates the card and its awaiting status. */
  hydrateApproval(approval: Approval): void {
    this.dispatch({ type: 'hydrateApproval', approval, runId: approval.runId });
  }

  /** An IPC rejection puts the card back while the run is still waiting. */
  approvalResolveFailed(approval: Approval): void {
    this.dispatch({ type: 'approvalResolveFailed', approval });
  }

  begin(): void {
    this.dispatch({ type: 'begin' });
  }

  /** Rebuild stream-derived UI state from GetRunSnapshot after reconnect. */
  restore(snapshot: RunSnapshot, approval: Approval | null = null): void {
    this.dispatch({ type: 'restore', snapshot, approval });
  }

  apply(event: RunEvent): void {
    this.dispatch({ type: 'event', event });
  }

  /** A refused send rolls the optimistic run back to idle. */
  sendFailed(message: string): void {
    this.dispatch({ type: 'sendFailed', message });
  }
}
