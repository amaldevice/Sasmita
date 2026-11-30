---- MODULE ChatRunUI ----
EXTENDS FiniteSets, Integers

\* Faithful bounded model of frontend/src/lib/run.svelte.ts (ChatRun)
\* and its callers in frontend/src/App.svelte.

VARIABLES status, streaming, cancelling, visualPending, hasApproval, lastVisualEvent

vars == <<status, streaming, cancelling, visualPending, hasApproval, lastVisualEvent>>

SettledStatuses == {"completed", "failed", "cancelled", "interrupted"}
ActiveStatuses == {"queued", "preparing", "running", "awaiting_approval", "cancelling"}

Init ==
  /\ status = "none"
  /\ streaming = FALSE
  /\ cancelling = FALSE
  /\ visualPending = FALSE
  /\ hasApproval = FALSE
  /\ lastVisualEvent = "none"

\* App.svelte onMount: hydrates pending approvals without setting status = "awaiting_approval".
HydratePendingApproval ==
  /\ status = "none"
  /\ ~streaming
  /\ ~hasApproval
  /\ hasApproval' = TRUE
  /\ UNCHANGED <<status, streaming, cancelling, visualPending, lastVisualEvent>>

\* ChatRun.begin() before startRun / resumeRun
Begin ==
  /\ ~streaming
  /\ status' = "none"
  /\ streaming' = TRUE
  /\ cancelling' = FALSE
  /\ visualPending' = FALSE
  /\ hasApproval' = FALSE
  /\ lastVisualEvent' = "none"

\* App.svelte send() catch branch: rolls back streaming without resetting status.
SendCatchError ==
  /\ streaming
  /\ status = "none"
  /\ streaming' = FALSE
  /\ UNCHANGED <<status, cancelling, visualPending, hasApproval, lastVisualEvent>>

\* run.queued / run.preparing / run.started
EventQueued ==
  /\ streaming
  /\ status' = "queued"
  /\ UNCHANGED <<streaming, cancelling, visualPending, hasApproval, lastVisualEvent>>

EventPreparing ==
  /\ streaming
  /\ status' = "preparing"
  /\ UNCHANGED <<streaming, cancelling, visualPending, hasApproval, lastVisualEvent>>

EventStarted ==
  /\ streaming
  /\ status' = "running"
  /\ UNCHANGED <<streaming, cancelling, visualPending, hasApproval, lastVisualEvent>>

\* run.cancelling
EventCancelling ==
  /\ streaming
  /\ status' = "cancelling"
  /\ cancelling' = TRUE
  /\ UNCHANGED <<streaming, visualPending, hasApproval, lastVisualEvent>>

\* tool.approval_required
EventApprovalRequired ==
  /\ streaming
  /\ status' = "awaiting_approval"
  /\ hasApproval' = TRUE
  /\ UNCHANGED <<streaming, cancelling, visualPending, lastVisualEvent>>

\* App.svelte resolveApproval(): calls run.clearApproval() optimistically without changing status.
ResolveApprovalOptimistic ==
  /\ hasApproval
  /\ hasApproval' = FALSE
  /\ UNCHANGED <<status, streaming, cancelling, visualPending, lastVisualEvent>>

\* tool.proposed for render_ui / create_artifact
EventVisualProposed ==
  /\ streaming
  /\ status \in {"running", "awaiting_approval"}
  /\ visualPending' = TRUE
  /\ lastVisualEvent' = "proposed"
  /\ UNCHANGED <<status, streaming, cancelling, hasApproval>>

\* tool.executed / tool.artifact / ui.block for visual tools
EventVisualExecuted ==
  /\ streaming
  /\ visualPending
  /\ visualPending' = FALSE
  /\ hasApproval' = FALSE
  /\ lastVisualEvent' = "executed"
  /\ UNCHANGED <<status, streaming, cancelling>>

\* tool.failed for a visual tool. True to code: does NOT clear visualPending.
EventVisualFailed ==
  /\ streaming
  /\ visualPending
  /\ lastVisualEvent' = "failed"
  /\ UNCHANGED <<status, streaming, cancelling, visualPending, hasApproval>>

\* tool.denied for a visual tool. True to code: clears approval, does NOT clear visualPending.
EventVisualDenied ==
  /\ streaming
  /\ visualPending
  /\ hasApproval' = FALSE
  /\ lastVisualEvent' = "denied"
  /\ UNCHANGED <<status, streaming, cancelling, visualPending>>

\* run.completed / run.failed / run.cancelled
EventTerminal(nextStatus) ==
  /\ streaming
  /\ nextStatus \in {"completed", "failed", "cancelled"}
  /\ status' = nextStatus
  /\ streaming' = FALSE
  /\ cancelling' = FALSE
  /\ hasApproval' = FALSE
  /\ visualPending' = FALSE
  /\ lastVisualEvent' = "none"

\* run.interrupted
EventInterrupted ==
  /\ streaming
  /\ status' = "interrupted"
  /\ streaming' = FALSE
  /\ visualPending' = FALSE
  /\ lastVisualEvent' = "none"
  /\ UNCHANGED <<cancelling, hasApproval>>

\* ChatRun.restore() on an active run forces streaming = FALSE.
RestoreActive ==
  /\ ~streaming
  /\ status' = "running"
  /\ streaming' = FALSE
  /\ cancelling' = FALSE
  /\ UNCHANGED <<visualPending, hasApproval, lastVisualEvent>>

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
     \/ EventVisualProposed
     \/ EventVisualExecuted
     \/ EventVisualFailed
     \/ EventVisualDenied
     \/ (\E s \in {"completed", "failed", "cancelled"} : EventTerminal(s))
     \/ EventInterrupted
     \/ RestoreActive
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

====
