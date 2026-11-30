---- MODULE LongformGeneration ----
EXTENDS FiniteSets, Integers

\* Faithful bounded model of long-form report generation and section editing in
\* internal/appsvc/generation.go, generation_edit.go, run.go (RecoverStaleRuns),
\* and internal/persistence/repositories/generation.go.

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

\* executeGeneration picks the first queued/drafting section and commits SectionDrafting.
BeginSection(s) ==
  /\ taskStatus = "drafting"
  /\ runState = "running"
  /\ s \in Sections
  /\ secState[s] \in {"queued", "drafting"}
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

\* PauseGeneration cancels any active run, sets GenerationPaused, and calls resetDraftingSection.
Pause ==
  /\ taskStatus \notin {"completed", "cancelled"}
  /\ taskStatus' = "paused"
  /\ runState' = IF runState = "running" THEN "none" ELSE runState
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ UNCHANGED <<outlineApproved, staleTarget>>

\* CancelGeneration cancels any active run and sets GenerationCancelled.
\* True to current code: it does NOT call resetDraftingSection.
Cancel ==
  /\ taskStatus \notin {"completed", "cancelled"}
  /\ taskStatus' = "cancelled"
  /\ runState' = IF runState = "running" THEN "none" ELSE runState
  /\ UNCHANGED <<outlineApproved, secState, staleTarget>>

\* failGeneration calls resetDraftingSection and sets GenerationFailed.
Fail ==
  /\ runState = "running"
  /\ taskStatus' = "failed"
  /\ runState' = "none"
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ UNCHANGED <<outlineApproved, staleTarget>>

\* ResumeGeneration allows paused/drafting/failed, leaves DB sections untouched,
\* and starts a new run (or completes if all sections are already done/approved).
Resume ==
  /\ taskStatus \in {"paused", "drafting", "failed"}
  /\ runState = "none"
  /\ IF \A s \in Sections : secState[s] \in {"done", "approved"}
     THEN /\ taskStatus' = "completed"
          /\ runState' = "none"
     ELSE /\ taskStatus' = "drafting"
          /\ runState' = "running"
  /\ UNCHANGED <<outlineApproved, secState, staleTarget>>

\* RecoverStaleRuns interrupts the active run, pauses the task, resets any
\* drafting section to queued, and leaves any in-flight goroutine to exit via live.Status check.
CrashAndRecover ==
  /\ runState = "running"
  /\ taskStatus' = "paused"
  /\ secState' = [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]
  /\ IF \E s \in Sections : secState[s] = "drafting"
     THEN /\ runState' = "stale_goroutine"
          /\ staleTarget' = CHOOSE s \in Sections : secState[s] = "drafting"
     ELSE /\ runState' = "none"
          /\ staleTarget' = "none"
  /\ UNCHANGED outlineApproved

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

====
