---- MODULE BackupRestore ----
\* Formal model of Sasmita's live database handle lifecycle during snapshots
\* and restores.
\*
\* Covers:
\*   - internal/backup/handle.go (HandleState, legalHandleTransitions, handleState)
\*   - internal/backup/backup.go (openLive, closeLive, Close, Snapshot, Restore)
EXTENDS TLC

VARIABLES
  handleState,    \* "closed" | "open" | "restoring" | "swapping"
  liveDB,         \* BOOLEAN: whether s.live != nil
  snapshotActive, \* BOOLEAN: whether a Snapshot call is currently executing
  restorePhase,   \* "idle" | "validating" | "swapping"
  restoreStartedOpen, \* BOOLEAN: whether Restore began while handleState = "open"
  illegalAttempt  \* BOOLEAN: set TRUE if an action would cross an illegal edge

vars == <<handleState, liveDB, snapshotActive, restorePhase, restoreStartedOpen, illegalAttempt>>

LegalEdge(from, to) ==
  CASE from = "closed"    -> to \in {"open", "swapping"}
    [] from = "open"      -> to \in {"closed", "restoring"}
    [] from = "restoring" -> to \in {"open", "closed"}
    [] from = "swapping"  -> to \in {"open", "closed"}
    [] OTHER              -> FALSE

Init ==
  /\ handleState = "closed"
  /\ liveDB = FALSE
  /\ snapshotActive = FALSE
  /\ restorePhase = "idle"
  /\ restoreStartedOpen = FALSE
  /\ illegalAttempt = FALSE

\* Mirrors Service.openLive() called by Open / OpenWithAutoSnapshot.
OpenLive ==
  /\ handleState = "closed"
  /\ restorePhase = "idle"
  /\ ~snapshotActive
  /\ illegalAttempt' = ~LegalEdge(handleState, "open")
  /\ handleState' = "open"
  /\ liveDB' = TRUE
  /\ UNCHANGED <<snapshotActive, restorePhase, restoreStartedOpen>>

\* Mirrors Service.Close() (external close refused during restoring/swapping).
CloseExternal ==
  /\ handleState = "open"
  /\ ~snapshotActive
  /\ restorePhase = "idle"
  /\ illegalAttempt' = ~LegalEdge(handleState, "closed")
  /\ handleState' = "closed"
  /\ liveDB' = FALSE
  /\ UNCHANGED <<snapshotActive, restorePhase, restoreStartedOpen>>

\* Mirrors Service.Snapshot(s.DB(), dest):
\* requires non-nil liveDB and refuses HandleRestoring / HandleSwapping.
SnapshotStart ==
  /\ liveDB
  /\ handleState \notin {"restoring", "swapping"}
  /\ ~snapshotActive
  /\ snapshotActive' = TRUE
  /\ UNCHANGED <<handleState, liveDB, restorePhase, restoreStartedOpen, illegalAttempt>>

SnapshotEnd ==
  /\ snapshotActive
  /\ snapshotActive' = FALSE
  /\ UNCHANGED <<handleState, liveDB, restorePhase, restoreStartedOpen, illegalAttempt>>

\* Mirrors entry into Service.Restore() via handleState.tryBeginRestore():
\* refuses when snapshotActive is TRUE.
RestoreStartValidate ==
  /\ restorePhase = "idle"
  /\ ~snapshotActive
  /\ handleState \in {"open", "closed"}
  /\ IF handleState = "open"
     THEN /\ illegalAttempt' = ~LegalEdge("open", "restoring")
          /\ handleState' = "restoring"
          /\ restoreStartedOpen' = TRUE
     ELSE /\ illegalAttempt' = FALSE
          /\ handleState' = "closed"
          /\ restoreStartedOpen' = FALSE
  /\ restorePhase' = "validating"
  /\ UNCHANGED <<liveDB, snapshotActive>>

\* Mirrors validation failure: deferred reset returns restoring -> open.
RestoreValidateFail ==
  /\ restorePhase = "validating"
  /\ IF restoreStartedOpen
     THEN /\ illegalAttempt' = ~LegalEdge(handleState, "open")
          /\ handleState' = "open"
     ELSE /\ illegalAttempt' = FALSE
          /\ handleState' = "closed"
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ UNCHANGED <<liveDB, snapshotActive>>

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
  /\ UNCHANGED <<snapshotActive, restoreStartedOpen>>

\* Mirrors swap failure whose rollback succeeds (#269): every path is put
\* back from its ".previous" copy and openLive() moves swapping -> open
\* with a fresh handle over the old data. The file renames inside the
\* rollback are not steps here (see Bounds); the handle transition is.
RestoreSwapFailRolledBack ==
  /\ restorePhase = "swapping"
  /\ handleState = "swapping"
  /\ illegalAttempt' = ~LegalEdge("swapping", "open")
  /\ handleState' = "open"
  /\ liveDB' = TRUE
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ UNCHANGED snapshotActive

\* Mirrors swap failure whose rollback also fails: the deferred reset moves
\* swapping -> closed with liveDB nil and recovery copies stay on disk.
RestoreSwapFailRollbackFailed ==
  /\ restorePhase = "swapping"
  /\ handleState = "swapping"
  /\ illegalAttempt' = ~LegalEdge("swapping", "closed")
  /\ handleState' = "closed"
  /\ liveDB' = FALSE
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ UNCHANGED snapshotActive

\* Mirrors swap success: openLive() moves swapping -> open and sets liveDB.
RestoreComplete ==
  /\ restorePhase = "swapping"
  /\ handleState = "swapping"
  /\ illegalAttempt' = ~LegalEdge("swapping", "open")
  /\ handleState' = "open"
  /\ liveDB' = TRUE
  /\ restorePhase' = "idle"
  /\ restoreStartedOpen' = FALSE
  /\ UNCHANGED snapshotActive

Next ==
  \/ OpenLive
  \/ CloseExternal
  \/ SnapshotStart
  \/ SnapshotEnd
  \/ RestoreStartValidate
  \/ RestoreValidateFail
  \/ RestoreBeginSwap
  \/ RestoreSwapFailRolledBack
  \/ RestoreSwapFailRollbackFailed
  \/ RestoreComplete

Spec ==
  /\ Init
  /\ [][Next]_vars
  /\ WF_vars(SnapshotEnd)
  /\ WF_vars(RestoreValidateFail)
  /\ WF_vars(RestoreBeginSwap)
  /\ WF_vars(RestoreSwapFailRolledBack)
  /\ WF_vars(RestoreSwapFailRollbackFailed)
  /\ WF_vars(RestoreComplete)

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

\* ---- Liveness ----

RestoreEventuallySettles ==
  restorePhase # "idle" ~> restorePhase = "idle"

SnapshotEventuallyEnds ==
  snapshotActive ~> ~snapshotActive

====
