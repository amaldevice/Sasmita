---- MODULE LongformGeneration ----
EXTENDS FiniteSets, Integers

\* Faithful bounded model of long-form report generation and section editing in
\* internal/appsvc/generation.go, generation_edit.go, run.go (RecoverStaleRuns),
\* and internal/persistence/repositories/generation.go.
\* Ticket #122: task/section transitions are guarded at the repository boundary.
\* Ticket #271: run identity is modeled per run. Every run has its own pc,
\* context status, and durable row status; curRun names the task's current
\* owner. Pause/Cancel are two steps (record the settle, then cancel the
\* owed context), so Resume can land between them — exactly the window in
\* which a stale run must not reset or fail its successor's task. Run writes
\* (begin section, reset to queued, commit, complete, fail) are guarded by
\* curRun = r inside the same action, mirroring the repository transaction.
\* Ticket #273: the first export installs the marker (export:<id> in the
\* task's artifact list) while a run may be mid-section. Each run snapshots
\* the stored list when it reads the task (modeled at BeginSection, right
\* after the loop-top read); CommitSection in the fixed code APPENDS its
\* section's artifact and token delta to the stored row in the same
\* transaction, so the marker survives. The pre-#273 commit instead wrote
\* the snapshot list back absolutely, erasing a marker installed after the
\* snapshot -- that variant is mutation #273 in verify-formal-mutations.sh.
\* ExportMarkerStable (exported => marker) states the promise.
\* Ticket #272: DeleteGenerationTask reads the active run and deletes the
\* task in one transaction, then cancels that run's context as a separate
\* step. Every run exit — including a superseded run or a deleted task
\* reaching the post-provider live checks — goes through the single finish
\* funnel, which writes a terminal row (keeping an interrupted one) and
\* closes the stream. NoLeakedRunRow states that funnel's row half: a run
\* that exited always has a final row status, interrupted counting final.

CONSTANTS Sections, Runs

VARIABLES taskStatus, outlineApproved, secState, draftingBy, curRun, pc, ctxState, row, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker

vars == <<taskStatus, outlineApproved, secState, draftingBy, curRun, pc, ctxState, row, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* The 0 key keeps pc[curRun] etc. total when no run owns the task yet.
Init ==
  /\ taskStatus = "awaiting_outline"
  /\ outlineApproved = FALSE
  /\ secState = [s \in Sections |-> "queued"]
  /\ draftingBy = [s \in Sections |-> 0]
  /\ curRun = 0
  /\ pc = [r \in Runs \cup {0} |-> IF r = 0 THEN "exit" ELSE "notStarted"]
  /\ ctxState = [r \in Runs \cup {0} |-> "live"]
  /\ row = [r \in Runs \cup {0} |-> "none"]
  /\ cancelOwed = [r \in Runs \cup {0} |-> FALSE]
  /\ foreignReset = FALSE
  /\ foreignFail = FALSE
  /\ exported = FALSE
  /\ marker = FALSE
  /\ snapshotHasMarker = FALSE

AllFinished == \A s \in Sections : secState[s] \in {"done", "approved"}

ResetDraftingSecs == [s \in Sections |-> IF secState[s] = "drafting" THEN "queued" ELSE secState[s]]

NoDraftingBy == [s \in Sections |-> 0]

\* Runs are spawned in order: 1 by outline approval, then one per resume.
IsNext(r) == pc[r] = "notStarted" /\ \A q \in Runs : q < r => pc[q] /= "notStarted"

\* beginGenerationRun + StartGenerationRunTx: a fresh run becomes the owner.
SpawnRun(r) ==
  /\ curRun' = r
  /\ pc' = [pc EXCEPT ![r] = "loop"]
  /\ ctxState' = [ctxState EXCEPT ![r] = "live"]
  /\ row' = [row EXCEPT ![r] = "running"]
  /\ cancelOwed' = [cancelOwed EXCEPT ![r] = FALSE]

\* finishGenerationRun tries to write a terminal row, but the repository
\* refuses to overwrite an interrupted/terminal row; the write is swallowed.
TermRow(r) == row' = [row EXCEPT ![r] = IF row[r] = "interrupted" THEN "interrupted" ELSE "terminal"]

\* Service.ApproveOutline -> beginGenerationRun spawns the first run.
ApproveOutline ==
  \E r \in Runs :
    /\ taskStatus = "awaiting_outline"
    /\ IsNext(r)
    /\ taskStatus' = "drafting"
    /\ outlineApproved' = TRUE
    /\ SpawnRun(r)
    /\ UNCHANGED <<secState, draftingBy, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* Service.ResumeGeneration with unfinished sections spawns the next owner;
\* StartGenerationRunTx persists the drafting-section reset with the status.
ResumeDrafting ==
  \E r \in Runs :
    /\ outlineApproved
    /\ taskStatus \in {"paused", "failed"}
    /\ IsNext(r)
    /\ ~AllFinished
    /\ taskStatus' = "drafting"
    /\ SpawnRun(r)
    /\ secState' = ResetDraftingSecs
    /\ draftingBy' = NoDraftingBy
    /\ UNCHANGED <<outlineApproved, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* beginGenerationRun with every section finished completes without a run.
ResumeCompleted ==
  /\ outlineApproved
  /\ taskStatus \in {"paused", "failed"}
  /\ AllFinished
  /\ taskStatus' = "completed"
  /\ UNCHANGED <<outlineApproved, secState, draftingBy, curRun, pc, ctxState, row, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* Pause step 1: PauseGeneration settles durably (SettleGenerationTask resets
\* drafting sections in the same transaction). The context cancel is step 2,
\* owed to the owner run; Resume may land in between.
PauseRecord ==
  /\ taskStatus = "drafting"
  /\ curRun \in Runs
  /\ taskStatus' = "paused"
  /\ secState' = ResetDraftingSecs
  /\ draftingBy' = NoDraftingBy
  /\ cancelOwed' = [cancelOwed EXCEPT ![curRun] = TRUE]
  /\ UNCHANGED <<outlineApproved, pc, ctxState, row, curRun, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* Cancel step 1: same durable settle, same owed cancellation.
CancelRecord ==
  /\ taskStatus \in {"awaiting_outline", "drafting", "paused", "failed"}
  /\ taskStatus' = "cancelled"
  /\ secState' = ResetDraftingSecs
  /\ draftingBy' = NoDraftingBy
  /\ cancelOwed' = IF curRun \in Runs THEN [cancelOwed EXCEPT ![curRun] = TRUE] ELSE cancelOwed
  /\ UNCHANGED <<outlineApproved, pc, ctxState, row, curRun, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* DeleteGenerationTask step 1: DeleteGenerationTaskWithRun reads the
\* current run and removes the task and its sections in one transaction.
\* The model records the task as deleted and every section row as gone; the
\* cancellation of that run's context is step 2 (CancelContext below), as a
\* separate step, so the run's provider may still return in between. A
\* deleted task cannot be deleted again, which bounds this model to the
\* single deletion the ticket requires.
DeleteTask ==
  /\ taskStatus /= "deleted"
  /\ taskStatus' = "deleted"
  /\ secState' = [s \in Sections |-> "gone"]
  /\ draftingBy' = NoDraftingBy
  /\ cancelOwed' = IF curRun \in Runs THEN [cancelOwed EXCEPT ![curRun] = TRUE] ELSE cancelOwed
  /\ UNCHANGED <<outlineApproved, pc, ctxState, row, curRun, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* Pause/Cancel step 2 (and RecoverStaleRuns' cancel): deliver the owed
\* context cancellation to that run. It may land after a Resume.
CancelContext(r) ==
  /\ r \in Runs
  /\ cancelOwed[r]
  /\ ctxState' = [ctxState EXCEPT ![r] = "cancelled"]
  /\ cancelOwed' = [cancelOwed EXCEPT ![r] = FALSE]
  /\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, pc, row, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* RecoverStaleRuns interrupts the owner row, pauses the task under that
\* same run ID, resets drafting sections, and owes the context cancellation.
CrashAndRecover ==
  /\ taskStatus = "drafting"
  /\ curRun \in Runs
  /\ row[curRun] = "running"
  /\ taskStatus' = "paused"
  /\ secState' = ResetDraftingSecs
  /\ draftingBy' = NoDraftingBy
  /\ row' = [row EXCEPT ![curRun] = "interrupted"]
  /\ cancelOwed' = [cancelOwed EXCEPT ![curRun] = TRUE]
  /\ UNCHANGED <<outlineApproved, pc, ctxState, curRun, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* executeGeneration commits SectionDrafting through the run-owned
\* BeginGenerationSection: only the current owner, only while drafting.
BeginSection(r, s) ==
  /\ r \in Runs
  /\ pc[r] = "loop"
  /\ taskStatus = "drafting"
  /\ curRun = r
  /\ s \in Sections
  /\ secState[s] = "queued"
  /\ ~\E prev \in Sections : prev < s /\ secState[prev] \in {"queued", "drafting"}
  /\ secState' = [secState EXCEPT ![s] = "drafting"]
  /\ draftingBy' = [draftingBy EXCEPT ![s] = r]
  \* The loop-top task read snapshots the stored artifact list; that copy
  \* is what the pre-#273 commit later wrote back absolutely. One scalar
  \* suffices: BeginSection/CommitSection require curRun = r and the owner's
  \* pc leaves "loop" until it commits, so no other run's snapshot can
  \* intervene between this capture and its commit.
  /\ snapshotHasMarker' = marker
  /\ pc' = [pc EXCEPT ![r] = "provider"]
  /\ UNCHANGED <<taskStatus, outlineApproved, ctxState, row, curRun, cancelOwed, foreignReset, foreignFail, exported, marker>>

\* The provider call itself writes nothing; returning is not a write, so a
\* superseded run may still finish its (doomed) provider turn.
ProviderDone(r) ==
  /\ r \in Runs
  /\ pc[r] = "provider"
  /\ pc' = [pc EXCEPT ![r] = "afterProvider"]
  /\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, ctxState, row, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* executeGeneration commits SectionDone through CommitFinishedSection,
\* guarded by drafting status and the owning run in one transaction.
CommitSection(r, s) ==
  /\ r \in Runs
  /\ pc[r] = "afterProvider"
  /\ taskStatus = "drafting"
  /\ curRun = r
  /\ s \in Sections
  /\ secState[s] = "drafting"
  /\ draftingBy[s] = r
  /\ secState' = [secState EXCEPT ![s] = "done"]
  /\ draftingBy' = [draftingBy EXCEPT ![s] = 0]
  /\ pc' = [pc EXCEPT ![r] = "loop"]
  /\ marker' = marker   \* COMMIT-APPEND-MARKER
  /\ UNCHANGED <<taskStatus, outlineApproved, ctxState, row, curRun, cancelOwed, foreignReset, foreignFail, exported, snapshotHasMarker>>

\* The ctx.Err() paths return in-flight sections to queued through the
\* run-owned ResetDraftingSectionsForRun. foreignReset records a reset by a
\* run that is not the current owner (curRun /= r); the guard below keeps
\* that unreachable. Deleting the guard is mutation (1) for #271.
ResetSection(r) ==
  /\ r \in Runs
  /\ pc[r] \in {"loop", "afterProvider"}
  /\ ctxState[r] = "cancelled"
  /\ taskStatus = "drafting"
  /\ curRun = r   \* OWNER-GUARD-RESET
  /\ foreignReset' = IF curRun = r THEN foreignReset
                      ELSE IF \E s \in Sections : secState[s] = "drafting" THEN TRUE ELSE foreignReset
  /\ secState' = ResetDraftingSecs
  /\ draftingBy' = NoDraftingBy
  /\ pc' = [pc EXCEPT ![r] = "exit"]
  /\ TermRow(r)
  /\ UNCHANGED <<taskStatus, outlineApproved, ctxState, curRun, cancelOwed, foreignFail, exported, marker, snapshotHasMarker>>

\* failGeneration settles the task to failed tied to the run's own ID.
\* foreignFail records a failure applied to another run's task; the guard
\* below keeps that unreachable. Deleting the guard is mutation (2) (#271).
FailTask(r) ==
  /\ r \in Runs
  /\ pc[r] = "afterProvider"
  /\ taskStatus = "drafting"
  /\ curRun = r   \* OWNER-GUARD-FAIL
  /\ foreignFail' = IF curRun = r THEN foreignFail ELSE TRUE
  /\ taskStatus' = "failed"
  /\ secState' = ResetDraftingSecs
  /\ draftingBy' = NoDraftingBy
  /\ pc' = [pc EXCEPT ![r] = "exit"]
  /\ TermRow(r)
  /\ UNCHANGED <<outlineApproved, ctxState, curRun, cancelOwed, foreignReset, exported, marker, snapshotHasMarker>>

\* executeGeneration completes through CompleteGenerationTaskForRun: owner
\* only, still drafting, every section finished.
CompleteTask(r) ==
  /\ r \in Runs
  /\ pc[r] = "loop"
  /\ taskStatus = "drafting"
  /\ curRun = r
  /\ AllFinished
  /\ taskStatus' = "completed"
  /\ pc' = [pc EXCEPT ![r] = "exit"]
  /\ TermRow(r)
  /\ UNCHANGED <<outlineApproved, secState, draftingBy, ctxState, curRun, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* Loop top reloads the task and finds it settled: clean cancelled/completed
\* exit with a terminal row (executeGeneration's status check).
LoopExit(r) ==
  /\ r \in Runs
  /\ pc[r] = "loop"
  /\ taskStatus /= "drafting"
  /\ pc' = [pc EXCEPT ![r] = "exit"]
  /\ TermRow(r)
  /\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, ctxState, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* After the provider, a run whose task settled or was deleted stops
\* cleanly through the shared finish funnel: the guarded writes reject (or
\* the task is gone), failGeneration/the live checks classify it cancelled,
\* and the funnel writes the terminal row. Before #272 the deleted-task
\* live check returned bare without that row — the counterexample variant.
StopWhenSettled(r) ==
  /\ r \in Runs
  /\ pc[r] = "afterProvider"
  /\ taskStatus /= "drafting"
  /\ pc' = [pc EXCEPT ![r] = "exit"]
  /\ TermRow(r)   \* EXIT-FUNNEL-STOPWHEN
  /\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, ctxState, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* A superseded run that reaches a live-task check abandons its turn
\* without writing, but since #272 that exit still goes through the shared
\* finish funnel: the row reaches a final status (an interrupted row is
\* kept) and the stream is closed. Only the pc and the row part of the
\* funnel are modeled here.
AbandonRun(r) ==
  /\ r \in Runs
  /\ pc[r] \in {"loop", "afterProvider"}
  /\ curRun /= r
  /\ pc' = [pc EXCEPT ![r] = "exit"]
  /\ TermRow(r)   \* EXIT-FUNNEL-ABANDON
  /\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, ctxState, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* ApproveSection records writer approval on a finished section (edit path,
\* separate from every run write).
ApproveSection(s) ==
  /\ outlineApproved
  /\ taskStatus /= "cancelled"
  /\ s \in Sections
  /\ secState[s] \in {"done", "approved"}
  /\ secState' = [secState EXCEPT ![s] = "approved"]
  /\ UNCHANGED <<taskStatus, outlineApproved, draftingBy, curRun, pc, ctxState, row, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* RegenerateSection / RewriteSelection / ContinueSection writes a new version in SectionDone.
ReviseSection(s) ==
  /\ outlineApproved
  /\ taskStatus /= "cancelled"
  /\ s \in Sections
  /\ secState[s] \in {"done", "approved"}
  /\ secState' = [secState EXCEPT ![s] = "done"]
  /\ UNCHANGED <<taskStatus, outlineApproved, draftingBy, curRun, pc, ctxState, row, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>

\* ExportReport's first call: InstallExportMarkerIfAbsent installs the
\* marker in one transaction, even while a section is drafting (the UI lock
\* is not modeled; the backend allows it). Only the first export installs;
\* later exports version the same artifact and never touch the marker.
ExportFirst ==
  /\ outlineApproved
  /\ taskStatus /= "deleted"
  /\ ~exported
  /\ exported' = TRUE
  /\ marker' = TRUE
  /\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, pc, ctxState, row, cancelOwed, foreignReset, foreignFail, snapshotHasMarker>>

\* Explicit end-state stutter so TLC checks liveness/deadlock cleanly on terminal states.
Done ==
  /\ taskStatus \in {"completed", "cancelled", "deleted"}
  /\ \A r \in Runs : pc[r] \in {"notStarted", "exit"}
  /\ UNCHANGED vars

Next == ApproveOutline
     \/ ResumeDrafting
     \/ ResumeCompleted
     \/ PauseRecord
     \/ CancelRecord
     \/ DeleteTask
     \/ (\E r \in Runs : CancelContext(r))
     \/ CrashAndRecover
     \/ (\E r \in Runs : \E s \in Sections : BeginSection(r, s))
     \/ (\E r \in Runs : ProviderDone(r))
     \/ (\E r \in Runs : \E s \in Sections : CommitSection(r, s))
     \/ (\E r \in Runs : ResetSection(r))
     \/ (\E r \in Runs : FailTask(r))
     \/ (\E r \in Runs : CompleteTask(r))
     \/ (\E r \in Runs : LoopExit(r))
     \/ (\E r \in Runs : StopWhenSettled(r))
     \/ (\E r \in Runs : AbandonRun(r))
     \/ (\E s \in Sections : ApproveSection(s))
     \/ (\E s \in Sections : ReviseSection(s))
     \/ ExportFirst
     \/ Done

Spec == Init /\ [][Next]_vars

\* Invariants (unchanged in meaning from the single-run model)
DraftingNeedsApprovedOutline ==
  (taskStatus = "drafting" \/ \E s \in Sections : secState[s] = "drafting") => outlineApproved

CompletedAllFinished ==
  (taskStatus = "completed") => \A s \in Sections : secState[s] \in {"done", "approved"}

CancelledHasNoDraftingSection ==
  (taskStatus = "cancelled") => \A s \in Sections : secState[s] /= "drafting"

\* Translated for #271 (see SKILL.md): the single runState "running" becomes
\* the owner run not being left live-and-unstopped. A settled task's owner
\* run has exited, was interrupted by recovery, or its context cancellation
\* is already delivered or owed — Pause/Cancel settle before cancelling in
\* the code, so that window is a stop in progress, never a dangling owner.
NoActiveRunWhenSettled ==
  (taskStatus \in {"paused", "completed", "cancelled", "failed"}) =>
    curRun = 0 \/ pc[curRun] = "exit" \/ row[curRun] = "interrupted"
      \/ ctxState[curRun] = "cancelled" \/ cancelOwed[curRun]

\* Translated for #271 (see SKILL.md): the drafting section's run is the
\* current owner, still in its provider turn or just after it.
NoDraftingSectionWithoutRun ==
  (\E s \in Sections : secState[s] = "drafting") =>
    curRun \in Runs /\ pc[curRun] \in {"provider", "afterProvider"} /\ row[curRun] = "running"
      /\ \A s \in Sections : secState[s] = "drafting" => draftingBy[s] = curRun

\* New for #271: a run never resets sections or fails a task owned by
\* another run. foreignReset/foreignFail latch when such a write happens.
NoForeignReset == ~foreignReset

NoForeignFail == ~foreignFail

\* New for #272: every run that has exited has a final durable row status.
\* interrupted counts as final (startup recovery's terminal-equivalent);
\* a run still in the loop/provider has row "running" and has not exited.
NoLeakedRunRow ==
  \A r \in Runs : pc[r] = "exit" => row[r] \in {"terminal", "interrupted"}

\* New for #273: once the first export has installed its marker, no later
\* commit may erase it. exported latches at ExportFirst; marker is its
\* presence in the stored artifact list. The fixed CommitSection appends
\* to the stored list, so marker survives every commit.
ExportMarkerStable == exported => marker

====
