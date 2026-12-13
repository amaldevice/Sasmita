import type { Approval, RunEvent, RunSnapshot, SearchSource, ToolStep, UIBlock } from './types';
import type { UsageData } from './usage';
import {
  isCancelling,
  isStreaming,
  initialRunState,
  reduceRun,
  type ChatRunState,
  type RunUIAction,
} from './runState';
import { runStateFor, type RunStates } from './conversationScope';

/**
 * One `ChatRun` per conversation (#147). The registry owns the single `$state`
 * copy of every conversation's run UI; a `ChatRun` is a stable view over the
 * state of the conversation it was created for. All writes go through
 * `dispatch`, which delegates to the pure reducers in `runState.ts` and
 * `conversationScope.ts`, so background events for one chat never overwrite
 * the chat the reader is looking at.
 */
export class ChatRun {
  constructor(
    private readonly read: () => ChatRunState,
    private readonly write: (next: ChatRunState) => void,
  ) {}

  get state(): ChatRunState {
    return this.read();
  }

  get runId(): string {
    return this.read().runId;
  }
  get answer(): string {
    return this.read().answer;
  }
  /** Live Reasoning Trace for this run, shown while streaming. */
  get reasoning(): string {
    return this.read().reasoning;
  }
  get streaming(): boolean {
    return isStreaming(this.read());
  }
  get status(): string {
    return this.read().status;
  }
  get cancelling(): boolean {
    return isCancelling(this.read());
  }
  get seq(): number {
    return this.read().seq;
  }
  get error(): string {
    return this.read().error;
  }
  get deltaCount(): number {
    return this.read().deltaCount;
  }
  get usage(): UsageData | null {
    return this.read().usage;
  }
  get steps(): ToolStep[] {
    return this.read().steps;
  }
  get sources(): SearchSource[] {
    return this.read().sources;
  }
  get webSearchUnavailable(): boolean {
    return this.read().webSearchUnavailable;
  }
  get providerFromSearch(): string {
    return this.read().providerFromSearch;
  }
  get resultCountFromSearch(): number {
    return this.read().resultCountFromSearch;
  }
  get approval(): Approval | null {
    return this.read().approval;
  }
  get blocks(): UIBlock[] {
    return this.read().blocks;
  }
  /** A visual tool was proposed but its visual has not arrived yet. */
  get visualPending(): boolean {
    return this.read().visualPending;
  }
  /** Most recent sandboxed artifact produced by this run. */
  get artifactRef(): string {
    return this.read().artifactRef;
  }
  /** Final validation reason when the bounded revision loop gave up (#84). */
  get artifactRejection(): { ref: string; reason: string; attempts: number } | null {
    return this.read().artifactRejection;
  }
  /** Mode Turn budget reached on this run (#231/#233); 0 when not reached. */
  get turnBudgetMaxTurns(): number {
    return this.read().turnBudgetMaxTurns;
  }
  get startedAt(): string {
    return this.read().startedAt;
  }
  get lastEventAt(): string {
    return this.read().lastEventAt;
  }

  /** Elapsed seconds between the first and most recent recorded event. */
  get elapsedSeconds(): number {
    const { startedAt, lastEventAt } = this.read();
    if (!startedAt || !lastEventAt) return 0;
    const span = Date.parse(lastEventAt) - Date.parse(startedAt);
    return Number.isFinite(span) ? Math.max(0, Math.floor(span / 1000)) : 0;
  }

  dispatch(action: RunUIAction): void {
    this.write(reduceRun(this.read(), action));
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

/** Owns the per-conversation run UI and hands out stable `ChatRun` views. */
export class ChatRuns {
  private states = $state<RunStates>({});
  private views = new Map<string, ChatRun>();

  stateOf(conversationId: string): ChatRunState {
    return runStateFor(this.states, conversationId);
  }

  for(conversationId: string): ChatRun {
    let view = this.views.get(conversationId);
    if (!view) {
      // The write names the conversation, so a view can never write another's.
      view = new ChatRun(
        () => this.stateOf(conversationId),
        (next) => {
          this.states = { ...this.states, [conversationId]: next };
        },
      );
      this.views.set(conversationId, view);
    }
    return view;
  }

  /** A deleted conversation takes its run UI with it. */
  forget(conversationId: string): void {
    this.views.delete(conversationId);
    if (!(conversationId in this.states)) return;
    const { [conversationId]: _removed, ...rest } = this.states;
    this.states = rest;
  }
}
