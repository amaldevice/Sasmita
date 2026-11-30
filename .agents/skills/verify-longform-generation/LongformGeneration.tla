---- MODULE LongformGeneration ----
EXTENDS FiniteSets, Integers

\* Faithful bounded model of long-form report generation and section editing in
\* internal/appsvc/generation.go, generation_edit.go, run.go (RecoverStaleRuns),
\* and internal/persistence/repositories/generation.go.
\* Ticket #122: task/section transitions are guarded at the repository boundary.
\* Pause requires a drafting task, cancel returns in-flight drafts to queued,
\* and resume requires an approved outline and persists its section resets.

CONSTANTS Sections

VARIABLES taskStatus, outlineApproved, secState, runState, staleTarget

vars == <<taskStatus, outlineApproved, secState, runState, staleTarget>>

Init ==
  /\ taskStatus = "awaiting_outline"
  /\ outlineApproved = FALSE
  /\ secState = [s \in Sections |-> "queued"]
  /\ runState = "none"
  /\ staleTarget = "none"

\* Appsvc.ApproveOutline -> beginGenerationRun
ApproveOutline ==
  /\ taskStatus = "awaiting_outline"
  /\ outlineApproved' = TRUE
  /\ taskStatus' = "drafting"
  /\ runState' = "running"
  /\ UNCHANGED <<secState, staleTarget>>

\* executeGeneration picks the first unfinished section and commits
\* SectionDrafting. The repository only allows queued -> drafting; every
\* settling action has already returned an interrupted draft to queued.
BeginSection(s) ==
  /\ taskStatus = "drafting"
  /\ runState = "running"
  /\ s \in Sections
  /\ secState[s] = "queued"
  /\ ~\E prev \in Sections : prev < s /\ secState[prev] \in {"queued", "drafting"}
  /\ secState' = [secState EXCEPT ![s] = "drafting"]
  /\ UNCHANGED <<taskStatus, outlineApproved, runState, staleTarget>>

\* executeGeneration finishes streaming and commits SectionDone.
FinishSection(s) ==
  /\ taskStatus = "drafting"
  /\ runState = "running"
  /\ s \in Sections
  /\ secState[s] = "drafting"
  /\ secState' = [secState EXCEPT ![s] = "done"]
  /\ UNCHANGED <<taskStatus, outlineApproved, runState, staleTarget>>

\* executeGeneration marks the task completed when no queued/drafting sections remain.
CompleteTask ==
  /\ taskStatus = "drafting"
  /\ runState = "running"
  /\ \A s \in Sections : secState[s] \in {"done", "approved"}
  /\ taskStatus' = "completed"
  /\ runState' = "none"
  /\ UNCHANGED <<outlineApproved, secState, staleTarget>>

\* PauseGeneration uses SettleGenerationTask: only the drafting task can be
\* paused, and the status and section resets are one durable transition.
Pause ==
  /\ taskStatus = "drafting"
  /\ runState = "running"
  /\ taskStatus' = "paused"
  /\ runState' = "none"
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ UNCHANGED <<outlineApproved, staleTarget>>

\* CancelGeneration uses the same guarded durability boundary as pause: any
\* in-flight drafting section returns to queued in the same transaction.
Cancel ==
  /\ taskStatus \in {"awaiting_outline", "drafting", "paused", "failed"}
  /\ taskStatus' = "cancelled"
  /\ runState' = IF runState = "running" THEN "none" ELSE runState
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ UNCHANGED <<outlineApproved, staleTarget>>

\* failGeneration settles the task and resets in-flight sections atomically.
Fail ==
  /\ runState = "running"
  /\ taskStatus' = "failed"
  /\ runState' = "none"
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ UNCHANGED <<outlineApproved, staleTarget>>

\* ResumeGeneration requires an approved outline and a settled task. The guard
\* in ResumeGenerationRun persists the section reset with the status change, so
\* the reloaded task never sees an in-flight draft again.
Resume ==
  /\ outlineApproved
  /\ taskStatus \in {"paused", "failed"}
  /\ runState = "none"
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ IF \A s \in Sections : secState[s] \in {"done", "approved"}
     THEN /\ taskStatus' = "completed"
          /\ runState' = "none"
     ELSE /\ taskStatus' = "drafting"
          /\ runState' = "running"
  /\ UNCHANGED <<outlineApproved, staleTarget>>

\* RecoverStaleRuns interrupts the active run, pauses the task, resets any
\* drafting section to queued, and leaves any in-flight goroutine to exit via live.Status check.
CrashAndRecover ==
  /\ runState = "running"
  /\ taskStatus = "drafting"
  /\ taskStatus' = "paused"
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ IF \E s \in Sections : secState[s] = "drafting"
     THEN /\ runState' = "stale_goroutine"
          /\ staleTarget' = CHOOSE s \in Sections : secState[s] = "drafting"
     ELSE /\ runState' = "none"
          /\ staleTarget' = "none"
  /\ UNCHANGED outlineApproved

\* executeGeneration also re-checks the task before a stale goroutine commits a
\* finished section; a concurrent settle is safe.
StaleTaskExit ==
  /\ runState = "running"
  /\ taskStatus /= "drafting"
  /\ runState' = "none"
  /\ UNCHANGED <<taskStatus, outlineApproved, secState, staleTarget>>

\* Abandoned goroutine checks live.Status != RunRunning and exits cleanly without writing.
StaleGoroutineExit ==
  /\ runState = "stale_goroutine"
  /\ runState' = "none"
  /\ staleTarget' = "none"
  /\ UNCHANGED <<taskStatus, outlineApproved, secState>>

\* ApproveSection records writer approval on a finished section.
ApproveSection(s) ==
  /\ outlineApproved
  /\ taskStatus /= "cancelled"
  /\ s \in Sections
  /\ secState[s] \in {"done", "approved"}
  /\ secState' = [secState EXCEPT ![s] = "approved"]
  /\ UNCHANGED <<taskStatus, outlineApproved, runState, staleTarget>>

\* RegenerateSection / RewriteSelection / ContinueSection writes a new version in SectionDone.
ReviseSection(s) ==
  /\ outlineApproved
  /\ taskStatus /= "cancelled"
  /\ s \in Sections
  /\ secState[s] \in {"done", "approved"}
  /\ secState' = [secState EXCEPT ![s] = "done"]
  /\ UNCHANGED <<taskStatus, outlineApproved, runState, staleTarget>>

\* Explicit end-state stutter so TLC checks liveness/deadlock cleanly on terminal states.
Done ==
  /\ taskStatus \in {"completed", "cancelled"}
  /\ runState = "none"
  /\ UNCHANGED vars

Next == ApproveOutline
     \/ (\E s \in Sections : BeginSection(s))
     \/ (\E s \in Sections : FinishSection(s))
     \/ CompleteTask
     \/ Pause
     \/ Cancel
     \/ Fail
     \/ Resume
     \/ CrashAndRecover
     \/ StaleTaskExit
     \/ StaleGoroutineExit
     \/ (\E s \in Sections : ApproveSection(s))
     \/ (\E s \in Sections : ReviseSection(s))
     \/ Done

Spec == Init /\ [][Next]_vars

\* Invariants
DraftingNeedsApprovedOutline ==
  (taskStatus = "drafting" \/ \E s \in Sections : secState[s] = "drafting") => outlineApproved

CompletedAllFinished ==
  (taskStatus = "completed") => \A s \in Sections : secState[s] \in {"done", "approved"}

NoActiveRunWhenSettled ==
  (taskStatus \in {"paused", "completed", "cancelled", "failed"}) => runState /= "running"

CancelledHasNoDraftingSection ==
  (taskStatus = "cancelled") => \A s \in Sections : secState[s] /= "drafting"

\* Strengthened for #122: a queued->drafting section write only happens while a
\* live run can finish it; every settling action returns it to queued first.
NoDraftingSectionWithoutRun ==
  (\E s \in Sections : secState[s] = "drafting") => runState = "running"

====
