---- MODULE BackupRestore ----
\* Formal model of Sasmita's live database handle lifecycle during snapshots
\* and restores, plus the journaled file swap and startup recovery (#270).
\*
\* Covers:
\*   - internal/backup/handle.go (HandleState, legalHandleTransitions, handleState)
\*   - internal/backup/backup.go (openLive, closeLive, Close, Snapshot, Restore,
\*     writeJournal, recoverAtStartup)
\*   - internal/backup/autosnapshot.go (OpenWithAutoSnapshot)
\*
\* One action is one code step: each rename/removal of a path is a separate
\* action, the journal write and the commit rewrite are separate actions,
\* and a crash can land between any two actions, including during recovery.
\* The database path stands for the DB+WAL+SHM group swapped as one unit.
EXTENDS TLC, Naturals

Paths == {"db", "art", "med"}

VARIABLES
  handleState,    \* "closed" | "open" | "restoring" | "swapping"
  liveDB,         \* BOOLEAN: whether s.live != nil
  snapshotActive, \* BOOLEAN: whether a Snapshot call is currently executing
  restorePhase,   \* "idle" | "validating" | "swapping"
  restoreStartedOpen, \* BOOLEAN: whether Restore began while handleState = "open"
  illegalAttempt, \* BOOLEAN: set TRUE if an action would cross an illegal edge
  \* --- file swap / journal state ---
  liveGen,        \* [Paths -> "old" | "new" | "none"]: generation at the live path
  prevGen,        \* [Paths -> "old" | "new" | "none"]: generation at path+".previous" ("none" = no copy)
  initGen,        \* [Paths -> "old" | "none"]: generation before any restore ("none" = path absent)
  journal,        \* "none" | "uncommitted" | "committed"
  fileStage,      \* "idle" | "inProgress": a journaled swap owns the files between write and removal
  existedBefore,  \* [Paths -> BOOLEAN]: recorded in the journal at write time
  movedAside,     \* [Paths -> BOOLEAN]: live path renamed to ".previous"
  installed,      \* [Paths -> BOOLEAN]: staged path renamed into place
  rollingBack,    \* BOOLEAN: a pre-commit failure is rolling the swap back in-process
  settled,        \* BOOLEAN: no swap is in flight; live paths are one whole generation
  committedEver,  \* BOOLEAN: the current swap reached its commit rewrite
  swapOutcome,    \* "none" | "committed" | "rolledback": how the journal was removed
  crashesUsed,    \* 0..2: crashes are bounded by the model (see Bounds)
  emptyDBCreated  \* BOOLEAN: a database was opened over a missing live DB with a copy behind it

vars == <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen, illegalAttempt,
  liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside, installed,
  rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

fileVars == <<liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
  installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

LegalEdge(from, to) ==
  CASE from = "closed"    -> to \in {"open", "swapping"}
    [] from = "open"      -> to \in {"closed", "restoring"}
    [] from = "restoring" -> to \in {"open", "closed"}
    [] from = "swapping"  -> to \in {"open", "closed"}
    [] OTHER              -> FALSE

InitFiles ==
  \/ /\ initGen = [p \in Paths |-> "old"]
     /\ liveGen = [p \in Paths |-> "old"]
  \/ /\ initGen = [p \in Paths |-> IF p = "art" THEN "none" ELSE "old"]
     /\ liveGen = [p \in Paths |-> IF p = "art" THEN "none" ELSE "old"]

Init ==
  /\ handleState = "closed"
  /\ liveDB = FALSE
  /\ snapshotActive = FALSE
  /\ restorePhase = "idle"
  /\ restoreStartedOpen = FALSE
  /\ illegalAttempt = FALSE
  /\ InitFiles
  /\ prevGen = [p \in Paths |-> "none"]
  /\ journal = "none"
  /\ fileStage = "idle"
  /\ existedBefore = [p \in Paths |-> TRUE]
  /\ movedAside = [p \in Paths |-> FALSE]
  /\ installed = [p \in Paths |-> FALSE]
  /\ rollingBack = FALSE
  /\ settled = TRUE
  /\ committedEver = FALSE
  /\ swapOutcome = "none"
  /\ crashesUsed = 0
  /\ emptyDBCreated = FALSE

\* Gate for startup recovery work: a journal is on disk and no process holds
\* the files (the handle was closed for the swap, or a crash/restart reset it).
RecoveryEnabled ==
  /\ journal # "none"
  /\ handleState = "closed"
  /\ restorePhase = "idle"
  /\ ~liveDB

RollbackComplete ==
  /\ \A p \in Paths : prevGen[p] = "none"
  /\ \A p \in Paths : liveGen[p] = initGen[p]

AllAsideDone == \A q \in Paths : ~existedBefore[q] \/ movedAside[q]
AllInstalled == \A p \in Paths : installed[p]

\* Mirrors Service.openLive() called by Open / OpenWithAutoSnapshot, after
\* startup recovery (recoverAtStartup) has settled any journal. Opening over
\* a missing live database whose ".previous" copy exists would fabricate an
\* empty database (NoEmptyDatabase tracks that).
OpenLive ==
  /\ handleState = "closed"
  /\ restorePhase = "idle"
  /\ ~snapshotActive
  /\ journal = "none"
  /\ illegalAttempt' = ~LegalEdge(handleState, "open")
  /\ emptyDBCreated' = (emptyDBCreated \/ (liveGen["db"] = "none" /\ prevGen["db"] # "none"))
  /\ handleState' = "open"
  /\ liveDB' = TRUE
  /\ UNCHANGED <<snapshotActive, restorePhase, restoreStartedOpen,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed>>

\* Mirrors Service.Close() (external close refused during restoring/swapping).
CloseExternal ==
  /\ handleState = "open"
  /\ ~snapshotActive
  /\ restorePhase = "idle"
  /\ illegalAttempt' = ~LegalEdge(handleState, "closed")
  /\ handleState' = "closed"
  /\ liveDB' = FALSE
  /\ UNCHANGED <<snapshotActive, restorePhase, restoreStartedOpen,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors Service.Snapshot(s.DB(), dest):
\* requires non-nil liveDB and refuses HandleRestoring / HandleSwapping.
SnapshotStart ==
  /\ liveDB
  /\ handleState \notin {"restoring", "swapping"}
  /\ ~snapshotActive
  /\ snapshotActive' = TRUE
  /\ UNCHANGED <<handleState, liveDB, restorePhase, restoreStartedOpen, illegalAttempt,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

SnapshotEnd ==
  /\ snapshotActive
  /\ snapshotActive' = FALSE
  /\ UNCHANGED <<handleState, liveDB, restorePhase, restoreStartedOpen, illegalAttempt,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors entry into Service.Restore() via handleState.tryBeginRestore():
\* refuses when snapshotActive is TRUE.
RestoreStartValidate ==
  /\ restorePhase = "idle"
  /\ ~snapshotActive
  /\ handleState \in {"open", "closed"}
  /\ journal = "none"
  /\ fileStage = "idle"
  \* Two generation labels cover one baseline->archive swap; a new restore
  \* may start only from the baseline generation (e.g. after a rollback).
  /\ \A p \in Paths : liveGen[p] = initGen[p]
  /\ IF handleState = "open"
     THEN /\ illegalAttempt' = ~LegalEdge("open", "restoring")
          /\ handleState' = "restoring"
          /\ restoreStartedOpen' = TRUE
     ELSE /\ illegalAttempt' = FALSE
          /\ handleState' = "closed"
          /\ restoreStartedOpen' = FALSE
  /\ restorePhase' = "validating"
  /\ UNCHANGED <<liveDB, snapshotActive,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors validation failure: deferred reset returns restoring -> open.
RestoreValidateFail ==
  /\ restorePhase = "validating"
  /\ fileStage = "idle"
  /\ IF restoreStartedOpen
     THEN /\ illegalAttempt' = ~LegalEdge(handleState, "open")
          /\ handleState' = "open"
     ELSE /\ illegalAttempt' = FALSE
          /\ handleState' = "closed"
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ UNCHANGED <<liveDB, snapshotActive,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors validation success: if restoring, closeLive() first, then -> swapping.
RestoreBeginSwap ==
  /\ restorePhase = "validating"
  /\ ~snapshotActive
  /\ IF restoreStartedOpen
     THEN /\ illegalAttempt' = (~LegalEdge("restoring", "closed") \/ ~LegalEdge("closed", "swapping"))
          /\ liveDB' = FALSE
     ELSE /\ illegalAttempt' = ~LegalEdge("closed", "swapping")
          /\ UNCHANGED liveDB
  /\ handleState' = "swapping"
  /\ restorePhase' = "swapping"
  /\ UNCHANGED <<snapshotActive, restoreStartedOpen,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* ---- the journaled swap (one action per file operation) ----

\* Mirrors the atomic journal write (tmp + fsync + rename + dir fsync),
\* before the first live path moves. Records existedBefore per path.
JournalWrite ==
  /\ restorePhase = "swapping"
  /\ fileStage = "idle"
  /\ journal = "none"
  /\ swapOutcome = "none"
  /\ fileStage' = "inProgress"
  /\ journal' = "uncommitted"
  /\ existedBefore' = [p \in Paths |-> liveGen[p] # "none"]
  /\ movedAside' = [p \in Paths |-> FALSE]
  /\ installed' = [p \in Paths |-> FALSE]
  /\ rollingBack' = FALSE
  /\ settled' = FALSE
  /\ committedEver' = FALSE
  /\ swapOutcome' = "none"
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, prevGen, initGen, crashesUsed, emptyDBCreated>>

\* Mirrors one aside rename: live -> ".previous". Skipped for paths that did
\* not exist before the swap.
Aside(p) ==
  /\ restorePhase = "swapping"
  /\ journal = "uncommitted"
  /\ ~rollingBack
  /\ existedBefore[p]
  /\ ~movedAside[p]
  /\ liveGen' = [liveGen EXCEPT ![p] = "none"]
  \* The generation being moved aside is the live value before the move.
  /\ prevGen' = [q \in Paths |-> IF q = p THEN liveGen[p] ELSE prevGen[q]]
  /\ movedAside' = [movedAside EXCEPT ![p] = TRUE]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, initGen, journal, fileStage, existedBefore, installed,
       rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors one install rename: staged (new generation) -> live. Runs only
\* after every existing path has been moved aside, as in swapAll.
Install(p) ==
  /\ restorePhase = "swapping"
  /\ journal = "uncommitted"
  /\ ~rollingBack
  /\ AllAsideDone
  /\ ~installed[p]
  /\ liveGen' = [liveGen EXCEPT ![p] = "new"]
  /\ installed' = [installed EXCEPT ![p] = TRUE]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors the commit rewrite of the journal (committed=true, fsynced).
CommitJournal ==
  /\ restorePhase = "swapping"
  /\ journal = "uncommitted"
  /\ ~rollingBack
  /\ AllInstalled
  /\ journal' = "committed"
  /\ committedEver' = TRUE
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, prevGen, initGen, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors one cleanup removal of a ".previous" copy after commit. Only the
\* committed journal may reach this; an uncommitted copy is the only way back.
Cleanup(p) ==
  /\ restorePhase = "swapping"
  /\ journal = "committed"
  /\ prevGen[p] # "none"
  /\ prevGen' = [prevGen EXCEPT ![p] = "none"]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors removing the committed journal once every copy is gone.
ForwardJournalRemove ==
  /\ restorePhase = "swapping"
  /\ journal = "committed"
  /\ \A p \in Paths : prevGen[p] = "none"
  /\ journal' = "none"
  /\ fileStage' = "idle"
  /\ settled' = TRUE
  /\ swapOutcome' = "committed"
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, prevGen, initGen, existedBefore, movedAside,
       installed, rollingBack, committedEver, crashesUsed, emptyDBCreated>>

\* Mirrors a pre-commit swap step failing: in-process rollback begins.
SwapFail ==
  /\ restorePhase = "swapping"
  /\ journal = "uncommitted"
  /\ ~rollingBack
  /\ rollingBack' = TRUE
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, prevGen, initGen, journal, fileStage, existedBefore,
       movedAside, installed, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

RollbackRemove(p) ==
  /\ rollingBack
  /\ installed[p]
  /\ liveGen[p] = "new"
  /\ liveGen' = [liveGen EXCEPT ![p] = "none"]
  /\ installed' = [installed EXCEPT ![p] = FALSE]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

RollbackRestore(p) ==
  /\ rollingBack
  /\ prevGen[p] # "none"
  /\ liveGen[p] = "none"
  /\ liveGen' = [liveGen EXCEPT ![p] = prevGen[p]]
  /\ prevGen' = [prevGen EXCEPT ![p] = "none"]
  /\ movedAside' = [movedAside EXCEPT ![p] = FALSE]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, initGen, journal, fileStage, existedBefore, installed,
       rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors removing the journal after a successful in-process rollback.
RollbackJournalRemove ==
  /\ rollingBack
  /\ RollbackComplete
  /\ journal' = "none"
  /\ fileStage' = "idle"
  /\ settled' = TRUE
  /\ swapOutcome' = "rolledback"
  /\ rollingBack' = FALSE
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, prevGen, initGen, existedBefore, movedAside,
       installed, committedEver, crashesUsed, emptyDBCreated>>

\* Mirrors swap failure whose rollback succeeds (#269): openLive moves
\* swapping -> open over the previous generation (journal already removed).
RestoreSwapFailRolledBack ==
  /\ restorePhase = "swapping"
  /\ handleState = "swapping"
  /\ swapOutcome = "rolledback"
  /\ journal = "none"
  /\ illegalAttempt' = ~LegalEdge("swapping", "open")
  /\ handleState' = "open"
  /\ liveDB' = TRUE
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ swapOutcome' = "none"
  /\ rollingBack' = FALSE
  /\ UNCHANGED <<snapshotActive,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, settled, committedEver, crashesUsed, emptyDBCreated>>

\* Mirrors swap failure whose rollback also fails: swapping -> closed, the
\* uncommitted journal and recovery copies stay for startup recovery.
RestoreSwapFailRollbackFailed ==
  /\ restorePhase = "swapping"
  /\ handleState = "swapping"
  /\ rollingBack
  /\ illegalAttempt' = ~LegalEdge("swapping", "closed")
  /\ handleState' = "closed"
  /\ liveDB' = FALSE
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ rollingBack' = FALSE
  /\ UNCHANGED <<snapshotActive,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Mirrors swap success: openLive() moves swapping -> open (journal removed).
RestoreComplete ==
  /\ restorePhase = "swapping"
  /\ handleState = "swapping"
  /\ swapOutcome = "committed"
  /\ journal = "none"
  /\ illegalAttempt' = ~LegalEdge("swapping", "open")
  /\ handleState' = "open"
  /\ liveDB' = TRUE
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ swapOutcome' = "none"
  /\ UNCHANGED <<snapshotActive,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, crashesUsed, emptyDBCreated>>

\* ---- crash and startup recovery ----

\* The process dies: in-memory state is gone, a fresh Service starts closed.
\* Files and the journal are exactly as the last completed action left them.
Crash ==
  /\ crashesUsed < 2
  /\ fileStage = "inProgress"
  /\ crashesUsed' = crashesUsed + 1
  /\ handleState' = "closed"
  /\ liveDB' = FALSE
  /\ snapshotActive' = FALSE
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ rollingBack' = FALSE
  /\ swapOutcome' = "none"
  /\ UNCHANGED <<illegalAttempt,
       liveGen, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, settled, committedEver, emptyDBCreated>>

\* Uncommitted recovery, one installed path at a time (stat-based, so a
\* crash between the two renames re-runs safely).
RecRollbackRemove(p) ==
  /\ RecoveryEnabled
  /\ journal = "uncommitted"
  /\ prevGen[p] # "none"
  /\ liveGen[p] # "none"
  /\ liveGen' = [liveGen EXCEPT ![p] = "none"]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

RecRollbackRestore(p) ==
  /\ RecoveryEnabled
  /\ journal = "uncommitted"
  /\ prevGen[p] # "none"
  /\ liveGen[p] = "none"
  /\ liveGen' = [liveGen EXCEPT ![p] = prevGen[p]]
  /\ prevGen' = [prevGen EXCEPT ![p] = "none"]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* A path that did not exist before the swap: its installed copy goes away.
RecRollbackRemoveAbsent(p) ==
  /\ RecoveryEnabled
  /\ journal = "uncommitted"
  /\ ~existedBefore[p]
  /\ prevGen[p] = "none"
  /\ liveGen[p] # "none"
  /\ liveGen' = [liveGen EXCEPT ![p] = "none"]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, prevGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Committed recovery: finish removing the old copies, keep the new paths.
RecCleanup(p) ==
  /\ RecoveryEnabled
  /\ journal = "committed"
  /\ prevGen[p] # "none"
  /\ prevGen' = [prevGen EXCEPT ![p] = "none"]
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, initGen, journal, fileStage, existedBefore, movedAside,
       installed, rollingBack, settled, committedEver, swapOutcome, crashesUsed, emptyDBCreated>>

\* Recovery is done only when the journal says so: uncommitted means every
\* path is back to its initial state; committed means the new generation is
\* in place and no copy remains. Removing the journal settles the swap.
RecFinish ==
  /\ RecoveryEnabled
  /\ \/ /\ journal = "uncommitted"
        /\ RollbackComplete
     \/ /\ journal = "committed"
        /\ \A p \in Paths : liveGen[p] = "new" /\ prevGen[p] = "none"
  /\ journal' = "none"
  /\ fileStage' = "idle"
  /\ settled' = TRUE
  /\ swapOutcome' = "none"
  /\ UNCHANGED <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen,
       illegalAttempt, liveGen, prevGen, initGen, existedBefore, movedAside,
       installed, rollingBack, committedEver, crashesUsed, emptyDBCreated>>

Next ==
  \/ OpenLive
  \/ CloseExternal
  \/ SnapshotStart
  \/ SnapshotEnd
  \/ RestoreStartValidate
  \/ RestoreValidateFail
  \/ RestoreBeginSwap
  \/ JournalWrite
  \/ (\E p \in Paths : Aside(p))
  \/ (\E p \in Paths : Install(p))
  \/ CommitJournal
  \/ (\E p \in Paths : Cleanup(p))
  \/ ForwardJournalRemove
  \/ SwapFail
  \/ (\E p \in Paths : RollbackRemove(p))
  \/ (\E p \in Paths : RollbackRestore(p))
  \/ RollbackJournalRemove
  \/ RestoreSwapFailRolledBack
  \/ RestoreSwapFailRollbackFailed
  \/ RestoreComplete
  \/ Crash
  \/ (\E p \in Paths : RecRollbackRemove(p))
  \/ (\E p \in Paths : RecRollbackRestore(p))
  \/ (\E p \in Paths : RecRollbackRemoveAbsent(p))
  \/ (\E p \in Paths : RecCleanup(p))
  \/ RecFinish

Spec ==
  /\ Init
  /\ [][Next]_vars
  /\ WF_vars(SnapshotEnd)
  /\ WF_vars(RestoreValidateFail)
  /\ WF_vars(RestoreBeginSwap)
  /\ WF_vars(JournalWrite)
  /\ WF_vars(\E p \in Paths : Aside(p))
  /\ WF_vars(\E p \in Paths : Install(p))
  /\ WF_vars(CommitJournal)
  /\ WF_vars(\E p \in Paths : Cleanup(p))
  /\ WF_vars(ForwardJournalRemove)
  /\ WF_vars(SwapFail)
  /\ WF_vars(\E p \in Paths : RollbackRemove(p))
  /\ WF_vars(\E p \in Paths : RollbackRestore(p))
  /\ WF_vars(RollbackJournalRemove)
  /\ WF_vars(RestoreSwapFailRolledBack)
  /\ WF_vars(RestoreSwapFailRollbackFailed)
  /\ WF_vars(RestoreComplete)
  /\ WF_vars(\E p \in Paths : RecRollbackRemove(p))
  /\ WF_vars(\E p \in Paths : RecRollbackRestore(p))
  /\ WF_vars(\E p \in Paths : RecRollbackRemoveAbsent(p))
  /\ WF_vars(\E p \in Paths : RecCleanup(p))
  /\ WF_vars(RecFinish)

\* ---- Invariants ----

SnapshotOnlyWhenOpen ==
  snapshotActive => (handleState = "open" /\ liveDB)

NoLiveDBWhileSwapping ==
  handleState = "swapping" => ~liveDB

RestoreOwnsSwap ==
  handleState = "swapping" => restorePhase = "swapping"

ClosedHasNoLiveDB ==
  handleState = "closed" => ~liveDB

OpenHasLiveDB ==
  handleState = "open" => liveDB

NoIllegalTransition ==
  ~illegalAttempt

\* Once a swap settles, every live path is from one generation: all new, or
\* all back to their initial state (a path absent at the start is absent).
SameGeneration ==
  settled =>
    \/ (\A p \in Paths : liveGen[p] = "new")
    \/ (\A p \in Paths : liveGen[p] = initGen[p])

\* No database was opened over a missing live DB while its copy still existed.
NoEmptyDatabase ==
  ~emptyDBCreated

\* A committed swap never comes back as the old generation.
CommittedStaysNew ==
  (committedEver /\ settled) => (\A p \in Paths : liveGen[p] = "new")

\* While a swap is uncommitted and the new copy of an originally-present path
\* is installed, its old ".previous" copy must still be there to roll back to.
RecoveryCopyKept ==
  \A p \in Paths :
    (journal = "uncommitted" /\ existedBefore[p] /\ liveGen[p] = "new") => prevGen[p] = "old"

\* ---- Liveness ----

RestoreEventuallySettles ==
  restorePhase # "idle" ~> restorePhase = "idle"

SnapshotEventuallyEnds ==
  snapshotActive ~> ~snapshotActive

RecoveryEventuallySettles ==
  journal # "none" ~> (journal = "none" /\ settled)

====
