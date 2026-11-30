---- MODULE ChatRunUI ----
EXTENDS FiniteSets, Integers

\* Faithful bounded model of the single ChatRun reducer introduced by #123:
\* frontend/src/lib/runState.ts (reduceRun) and its callers in App.svelte.
\* Actions below are named after the RunUIAction variants. `streaming` and
\* `cancelling` model what the UI observes through ChatRun's getters:
\* streaming = liveStream /\ isActiveStatus(status), cancelling = status = "cancelling".

VARIABLES status, streaming, cancelling, visualPending, hasApproval, lastVisualEvent

vars == <<status, streaming, cancelling, visualPending, hasApproval, lastVisualEvent>>

SettledStatuses == {"completed", "failed", "cancelled", "interrupted"}
ActiveStatuses == {"queued", "preparing", "running", "awaiting_approval", "awaiting_user", "paused", "cancelling"}
VisualEvents == {"none", "proposed", "executed", "failed", "denied"}

Init ==
  /\ status = "none"
  /\ streaming = FALSE
  /\ cancelling = FALSE
  /\ visualPending = FALSE
  /\ hasApproval = FALSE
  /\ lastVisualEvent = "none"

\* hydrateApproval: one action sets both the card and its awaiting status.
HydratePendingApproval ==
  /\ status = "none"
  /\ ~streaming
  /\ ~hasApproval
  /\ status' = "awaiting_approval"
  /\ streaming' = TRUE
  /\ hasApproval' = TRUE
  /\ cancelling' = FALSE
  /\ visualPending' = FALSE
  /\ lastVisualEvent' = "none"

\* begin: called by send() and continueRun(); code sets status = "queued".
Begin ==
  /\ ~streaming
  /\ status' = "queued"
  /\ streaming' = TRUE
  /\ cancelling' = FALSE
  /\ hasApproval' = FALSE
  /\ visualPending' = FALSE
  /\ lastVisualEvent' = "none"

\* sendFailed: startRun rejected; reset to idle and drop all run artifacts.
SendCatchError ==
  /\ streaming
  /\ status' = "none"
  /\ streaming' = FALSE
  /\ cancelling' = FALSE
  /\ hasApproval' = FALSE
  /\ visualPending' = FALSE
  /\ lastVisualEvent' = "none"

\* event: run.queued / run.preparing / run.started
\* Leaving a waiting state retires the card so it always agrees with status.
EventQueued ==
  /\ streaming
  /\ status' = "queued"
  /\ hasApproval' = FALSE
  /\ UNCHANGED <<streaming, cancelling, visualPending, lastVisualEvent>>

EventPreparing ==
  /\ streaming
  /\ status' = "preparing"
  /\ hasApproval' = FALSE
  /\ UNCHANGED <<streaming, cancelling, visualPending, lastVisualEvent>>

EventStarted ==
  /\ streaming
  /\ status' = "running"
  /\ hasApproval' = FALSE
  /\ UNCHANGED <<streaming, cancelling, visualPending, lastVisualEvent>>

\* event: run.cancelling
EventCancelling ==
  /\ streaming
  /\ status' = "cancelling"
  /\ cancelling' = TRUE
  /\ hasApproval' = FALSE
  /\ UNCHANGED <<streaming, visualPending, lastVisualEvent>>

\* event: tool.approval_required
EventApprovalRequired ==
  /\ streaming
  /\ status' = "awaiting_approval"
  /\ hasApproval' = TRUE
  /\ UNCHANGED <<streaming, cancelling, visualPending, lastVisualEvent>>

\* approvalResolved: clear the card optimistically, keep the waiting status.
ResolveApprovalOptimistic ==
  /\ hasApproval
  /\ hasApproval' = FALSE
  /\ UNCHANGED <<status, streaming, cancelling, visualPending, lastVisualEvent>>

\* approvalResolveFailed: IPC refused the decision, restore the card.
ApprovalResolveFailed ==
  /\ status = "awaiting_approval"
  /\ ~hasApproval
  /\ hasApproval' = TRUE
  /\ streaming' = TRUE
  /\ UNCHANGED <<status, cancelling, visualPending, lastVisualEvent>>

\* event: tool.proposed for render_ui / create_artifact
EventVisualProposed ==
  /\ streaming
  /\ status \in {"running", "awaiting_approval"}
  /\ visualPending' = TRUE
  /\ lastVisualEvent' = "proposed"
  /\ UNCHANGED <<status, streaming, cancelling, hasApproval>>

\* event: tool.executed / tool.artifact / ui.block for a visual tool
EventVisualExecuted ==
  /\ streaming
  /\ visualPending
  /\ visualPending' = FALSE
  /\ hasApproval' = FALSE
  /\ lastVisualEvent' = "executed"
  /\ UNCHANGED <<status, streaming, cancelling>>

\* event: tool.failed for a visual tool - every visual result closes the skeleton.
EventVisualFailed ==
  /\ streaming
  /\ visualPending
  /\ visualPending' = FALSE
  /\ lastVisualEvent' = "failed"
  /\ UNCHANGED <<status, streaming, cancelling, hasApproval>>

\* event: tool.denied for a visual tool
EventVisualDenied ==
  /\ streaming
  /\ visualPending
  /\ visualPending' = FALSE
  /\ hasApproval' = FALSE
  /\ lastVisualEvent' = "denied"
  /\ UNCHANGED <<status, streaming, cancelling>>

\* event: run.completed / run.failed / run.cancelled - one settle() helper.
EventTerminal(nextStatus) ==
  /\ streaming
  /\ nextStatus \in {"completed", "failed", "cancelled"}
  /\ status' = nextStatus
  /\ streaming' = FALSE
  /\ cancelling' = FALSE
  /\ hasApproval' = FALSE
  /\ visualPending' = FALSE
  /\ lastVisualEvent' = "none"

\* event: run.interrupted also clears the approval card (no stale Continue card).
EventInterrupted ==
  /\ streaming
  /\ status' = "interrupted"
  /\ streaming' = FALSE
  /\ cancelling' = FALSE
  /\ visualPending' = FALSE
  /\ hasApproval' = FALSE
  /\ lastVisualEvent' = "none"

\* restore: an active snapshot stays live; visualPending mirrors the replayed
\* last visual event; the card is reconciled with what is still pending.
RestoreActive ==
  /\ ~streaming
  /\ \E s \in ActiveStatuses:
     \E v \in VisualEvents:
       /\ \E a \in BOOLEAN:
            /\ status' = s
            /\ streaming' = TRUE
            /\ cancelling' = (s = "cancelling")
            /\ lastVisualEvent' = v
            /\ visualPending' = (v = "proposed")
            /\ hasApproval' = a
            /\ a => status' = "awaiting_approval"

\* restore: a settled snapshot clears every stale live artifact.
RestoreSettled ==
  /\ ~streaming
  /\ \E s \in SettledStatuses:
       /\ status' = s
       /\ streaming' = FALSE
       /\ cancelling' = FALSE
       /\ visualPending' = FALSE
       /\ hasApproval' = FALSE
       /\ lastVisualEvent' = "none"

Done ==
  /\ status \in SettledStatuses
  /\ ~streaming
  /\ UNCHANGED vars

Next == HydratePendingApproval
     \/ Begin
     \/ SendCatchError
     \/ EventQueued
     \/ EventPreparing
     \/ EventStarted
     \/ EventCancelling
     \/ EventApprovalRequired
     \/ ResolveApprovalOptimistic
     \/ ApprovalResolveFailed
     \/ EventVisualProposed
     \/ EventVisualExecuted
     \/ EventVisualFailed
     \/ EventVisualDenied
     \/ (\E s \in {"completed", "failed", "cancelled"} : EventTerminal(s))
     \/ EventInterrupted
     \/ RestoreActive
     \/ RestoreSettled
     \/ Done

Spec == Init /\ [][Next]_vars

TerminalNotStreaming ==
  (status \in SettledStatuses) => ~streaming

TerminalClearsVisualPending ==
  (status \in SettledStatuses) => ~visualPending

TerminalClearsApproval ==
  (status \in {"completed", "failed", "cancelled"}) => ~hasApproval

VisualFailureClearsPending ==
  (lastVisualEvent \in {"failed", "denied"}) => ~visualPending

ApprovalCardHasAwaitingStatus ==
  hasApproval => status = "awaiting_approval"

\* A settled run may stand still (Done) and an idle run can begin; every active
\* run keeps a live surface so a terminal action is always available.
NoDeadlock ==
  status \in SettledStatuses \/ status = "none" \/ streaming

====
