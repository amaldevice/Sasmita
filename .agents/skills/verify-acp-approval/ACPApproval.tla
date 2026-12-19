---- MODULE ACPApproval ----
\* Formal model of Sasmita's ACP approval broker and run cancellation seam.
\*
\* Covers:
\*   - internal/agent/acp_approval.go (acpApprovalBroker.RequestApproval, normalizeACPArguments)
\*   - internal/runtime/manager.go (Manager.Register, Cancel, Finish)
EXTENDS TLC

VARIABLES
  reqState,         \* "idle" | "normalized" | "pending" | "resolved" | "returned"
  argsKind,         \* "empty" | "null" | "object"
  normalizedArgs,   \* "none" | "empty_obj" | "object"
  runRegistered,    \* BOOLEAN: active in runtime.Manager
  runCtxCancelled,  \* BOOLEAN: runCtx.Err() != nil
  savedACP,         \* BOOLEAN: saveACP checkpoint persisted
  emittedRequired,  \* BOOLEAN: AgentApprovalRequired emitted
  emittedResolved,  \* BOOLEAN: AgentApprovalResolved emitted
  verdict           \* "none" | "allow_once" | "deny"

vars == <<reqState, argsKind, normalizedArgs, runRegistered, runCtxCancelled,
          savedACP, emittedRequired, emittedResolved, verdict>>

Init ==
  /\ reqState = "idle"
  /\ argsKind \in {"empty", "null", "object"}
  /\ normalizedArgs = "none"
  /\ runRegistered = TRUE
  /\ runCtxCancelled = FALSE
  /\ savedACP = FALSE
  /\ emittedRequired = FALSE
  /\ emittedResolved = FALSE
  /\ verdict = "none"

\* Mirrors normalizeACPArguments(req.Arguments) in acp_approval.go.
Normalize ==
  /\ reqState = "idle"
  /\ normalizedArgs' = IF argsKind \in {"empty", "null"} THEN "empty_obj" ELSE "object"
  /\ reqState' = "normalized"
  /\ UNCHANGED <<argsKind, runRegistered, runCtxCancelled, savedACP, emittedRequired, emittedResolved, verdict>>

\* Mirrors gate.Authorize OnPending: saveACP checkpoint first, then emit AgentApprovalRequired.
EnterPending ==
  /\ reqState = "normalized"
  /\ ~runCtxCancelled
  /\ savedACP' = TRUE
  /\ emittedRequired' = TRUE
  /\ reqState' = "pending"
  /\ UNCHANGED <<argsKind, normalizedArgs, runRegistered, runCtxCancelled, emittedResolved, verdict>>

\* Mirrors saveACP returning an error in OnPending: aborts before emitting
\* AgentApprovalRequired and denies so the transport always settles.
SaveACPFailed ==
  /\ reqState = "normalized"
  /\ ~runCtxCancelled
  /\ savedACP' = FALSE
  /\ emittedRequired' = FALSE
  /\ reqState' = "returned"
  /\ verdict' = "deny"
  /\ UNCHANGED <<argsKind, normalizedArgs, runRegistered, runCtxCancelled, emittedResolved>>

\* Mirrors runtime.Manager.Cancel(runID): cancels runCtx at any point while registered.
CancelRun ==
  /\ runRegistered
  /\ ~runCtxCancelled
  /\ runCtxCancelled' = TRUE
  /\ UNCHANGED <<reqState, argsKind, normalizedArgs, runRegistered, savedACP, emittedRequired, emittedResolved, verdict>>

\* Mirrors runtime.Manager.Finish(runID).
FinishRun ==
  /\ runRegistered
  /\ reqState = "returned"
  /\ runRegistered' = FALSE
  /\ UNCHANGED <<reqState, argsKind, normalizedArgs, runCtxCancelled, savedACP, emittedRequired, emittedResolved, verdict>>

\* Mirrors user answering the approval card before cancellation.
UserResolve(d) ==
  /\ reqState = "pending"
  /\ d \in {"allow_once", "deny"}
  /\ reqState' = "resolved"
  /\ emittedResolved' = TRUE
  /\ verdict' = d
  /\ UNCHANGED <<argsKind, normalizedArgs, runRegistered, runCtxCancelled, savedACP, emittedRequired>>

\* Mirrors Authorize returning an error due to runCtx cancellation (always denies).
CancelUnblocks ==
  /\ reqState \in {"normalized", "pending"}
  /\ runCtxCancelled
  /\ reqState' = "returned"
  /\ verdict' = "deny"
  /\ UNCHANGED <<argsKind, normalizedArgs, runRegistered, runCtxCancelled, savedACP, emittedRequired, emittedResolved>>

\* Mirrors coordinator returning a settled verdict after user answered.
ReturnVerdict ==
  /\ reqState = "resolved"
  /\ reqState' = "returned"
  /\ UNCHANGED <<argsKind, normalizedArgs, runRegistered, runCtxCancelled, savedACP, emittedRequired, emittedResolved, verdict>>

\* Terminal self-loop keeps TLC's implicit deadlock check focused on stuck pending requests.
Done ==
  /\ reqState = "returned"
  /\ ~runRegistered
  /\ UNCHANGED vars

Next ==
  \/ Normalize
  \/ EnterPending
  \/ SaveACPFailed
  \/ CancelRun
  \/ FinishRun
  \/ UserResolve("allow_once")
  \/ UserResolve("deny")
  \/ CancelUnblocks
  \/ ReturnVerdict
  \/ Done

Spec ==
  /\ Init
  /\ [][Next]_vars
  /\ WF_vars(CancelUnblocks)
  /\ WF_vars(ReturnVerdict)
  /\ WF_vars(FinishRun)

\* ---- Invariants ----

EmptyArgsNormalized ==
  reqState \in {"pending", "resolved", "returned"} =>
    (argsKind \in {"empty", "null"} => normalizedArgs = "empty_obj")

OnlyAllowOnceOrDeny ==
  verdict \in {"none", "allow_once", "deny"}

SavedBeforeEmittedRequired ==
  emittedRequired => savedACP

ResolvedSignalMatchesDecision ==
  emittedResolved => (reqState \in {"resolved", "returned"} /\ verdict # "none")

\* If a request returned without a user decision after cancellation, verdict must be deny.
CancelledWithoutDecisionDenies ==
  (reqState = "returned" /\ runCtxCancelled /\ ~emittedResolved) => verdict = "deny"

\* ---- Liveness ----

CancelledEventuallySettles ==
  (runCtxCancelled /\ reqState \in {"normalized", "pending"}) ~> reqState = "returned"

====
