---- MODULE ArtifactLifecycle ----
\* Formal model of Sasmita's live artifact slot allocation, watchdog freeze,
\* and backend status guard.
\*
\* Covers:
\*   - frontend/src/lib/artifactLifecycle.ts (allocate, reduce)
\*   - internal/watchdog/watchdog.go (Detector.escalate)
\*   - internal/artifacts/edit.go (Service.MarkFroze, Recover, applyRevision)
\*   - internal/artifacts/artifacts.go (Status.CanTransitionTo)
EXTENDS Integers, FiniteSets

CONSTANTS Blocks, WebGLBlocks, MaxLive, MaxWebGL

VARIABLES
  visible,        \* [Blocks -> BOOLEAN]
  expanded,       \* [Blocks -> {0, 1}]
  frozen,         \* [Blocks -> BOOLEAN] (frontend reducer state)
  inWindow,       \* [Blocks -> BOOLEAN]
  userRun,        \* [Blocks -> BOOLEAN] (whether user explicitly ran since reload/freeze)
  version,        \* [Blocks -> 1..2] (bounded; models MODEL_EDIT incrementing version)
  backendStatus,  \* [Blocks -> {"ok", "froze_view"}]
  lastReloaded,   \* BOOLEAN: whether the last watchdog escalation called Reload
  markedOffender  \* Blocks \cup {"none"}

vars == <<visible, expanded, frozen, inWindow, userRun, version, backendStatus, lastReloaded, markedOffender>>

\* Mirrors allocate() eligibility filter in frontend/src/lib/artifactLifecycle.ts
Eligible ==
  { b \in Blocks :
      ~frozen[b] /\ ~inWindow[b] /\ visible[b] }

\* Non-deterministically models winning live slots up to MaxLive and MaxWebGL.
\* (The exact sort order is a liveness/fairness preference; safety requires
\* respecting both caps regardless of tie-breaking.)
\* To keep the model deterministic like allocate(), we pick winners via
\* priority: expanded > userRun > id order, bounded by MaxLive and MaxWebGL.
\* With a fixed 2-block WebGL pair plus 1 non-WebGL block, we compute LiveSet
\* as a variable updated atomically by every reducer step via Allocate.

\* Choose any maximal legal live set respecting MaxLive and MaxWebGL.
LegalLive(S) ==
  /\ S \subseteq Eligible
  /\ Cardinality(S) <= MaxLive
  /\ Cardinality(S \intersect WebGLBlocks) <= MaxWebGL
  /\ \A b \in Eligible \ S :
       \/ Cardinality(S) = MaxLive
       \/ (b \in WebGLBlocks /\ Cardinality(S \intersect WebGLBlocks) = MaxWebGL)

\* Since allocate() is a pure function of state, we represent live slots as a
\* state predicate over the current assignment rather than a separate variable.
\* A concrete assignment picks one maximal eligible subset with priority:
\* expanded > userRun > lexicographic id.
HigherPriority(a, b) ==
  \/ expanded[a] > expanded[b]
  \/ (expanded[a] = expanded[b] /\ userRun[a] /\ ~userRun[b])
  \/ (expanded[a] = expanded[b] /\ userRun[a] = userRun[b] /\ a < b)

\* Deterministic priority-respecting allocation matching allocate().
RECURSIVE PickLive(_, _, _)
PickLive(remaining, chosen, webglCount) ==
  IF remaining = {} \/ Cardinality(chosen) >= MaxLive
  THEN chosen
  ELSE LET best == CHOOSE x \in remaining :
                     \A y \in remaining : x = y \/ HigherPriority(x, y)
           rest == remaining \ {best}
       IN IF best \in WebGLBlocks /\ webglCount >= MaxWebGL
          THEN PickLive(rest, chosen, webglCount)
          ELSE PickLive(
                 rest,
                 chosen \union {best},
                 IF best \in WebGLBlocks THEN webglCount + 1 ELSE webglCount)

LiveSet == PickLive(Eligible, {}, 0)

Init ==
  /\ visible = [b \in Blocks |-> TRUE]
  /\ expanded = [b \in Blocks |-> 0]
  /\ frozen = [b \in Blocks |-> FALSE]
  /\ inWindow = [b \in Blocks |-> FALSE]
  /\ userRun = [b \in Blocks |-> FALSE]
  /\ version = [b \in Blocks |-> 1]
  /\ backendStatus = [b \in Blocks |-> "ok"]
  /\ lastReloaded = FALSE
  /\ markedOffender = "none"

ScrollAway(b) ==
  /\ visible[b]
  /\ visible' = [visible EXCEPT ![b] = FALSE]
  /\ expanded' = [expanded EXCEPT ![b] = 0]
  /\ UNCHANGED <<frozen, inWindow, userRun, version, backendStatus, lastReloaded, markedOffender>>

ScrollIntoView(b) ==
  /\ ~visible[b]
  /\ visible' = [visible EXCEPT ![b] = TRUE]
  /\ UNCHANGED <<expanded, frozen, inWindow, userRun, version, backendStatus, lastReloaded, markedOffender>>

\* Mirrors USER_RUN + artifacts.Service.Recover (froze_view -> ok).
UserRun(b) ==
  /\ frozen[b]
  /\ backendStatus[b] = "froze_view"
  /\ frozen' = [frozen EXCEPT ![b] = FALSE]
  /\ backendStatus' = [backendStatus EXCEPT ![b] = "ok"]
  /\ userRun' = [userRun EXCEPT ![b] = TRUE]
  /\ visible' = [visible EXCEPT ![b] = TRUE]
  /\ UNCHANGED <<expanded, inWindow, version, lastReloaded, markedOffender>>

\* Mirrors MODEL_EDIT + artifacts.Service.Edit/Rewrite: version bumps, freeze stays.
ModelEdit(b) ==
  /\ version[b] < 2
  /\ version' = [version EXCEPT ![b] = @ + 1]
  /\ UNCHANGED <<visible, expanded, frozen, inWindow, userRun, backendStatus, lastReloaded, markedOffender>>

OpenWindow(b) ==
  /\ ~inWindow[b]
  /\ inWindow' = [inWindow EXCEPT ![b] = TRUE]
  /\ expanded' = [expanded EXCEPT ![b] = 0]
  /\ UNCHANGED <<visible, frozen, userRun, version, backendStatus, lastReloaded, markedOffender>>

CloseWindow(b) ==
  /\ inWindow[b]
  /\ inWindow' = [inWindow EXCEPT ![b] = FALSE]
  /\ UNCHANGED <<visible, expanded, frozen, userRun, version, backendStatus, lastReloaded, markedOffender>>

\* Mirrors watchdog.Detector.escalate when LiveArtifacts returns a non-empty list.
\* Marks offender first (ok -> froze_view), then reloads UI (clearing userRun/expanded/inWindow).
WatchdogFreeze(b) ==
  /\ b \in LiveSet
  /\ backendStatus[b] = "ok"
  /\ frozen' = [frozen EXCEPT ![b] = TRUE]
  /\ backendStatus' = [backendStatus EXCEPT ![b] = "froze_view"]
  /\ userRun' = [x \in Blocks |-> FALSE]
  /\ expanded' = [x \in Blocks |-> 0]
  /\ inWindow' = [x \in Blocks |-> FALSE]
  /\ lastReloaded' = TRUE
  /\ markedOffender' = b
  /\ UNCHANGED <<visible, version>>

\* Mirrors watchdog.Detector.escalate when LiveArtifacts is empty: no reload.
WatchdogNoLive ==
  /\ LiveSet = {}
  /\ lastReloaded' = FALSE
  /\ markedOffender' = "none"
  /\ UNCHANGED <<visible, expanded, frozen, inWindow, userRun, version, backendStatus>>

\* Mirrors RELOAD_CONVERSATION: drops transient UI state, preserves frozen/backendStatus.
ReloadConversation ==
  /\ (inWindow # [x \in Blocks |-> FALSE] \/ userRun # [x \in Blocks |-> FALSE] \/ expanded # [x \in Blocks |-> 0])
  /\ userRun' = [x \in Blocks |-> FALSE]
  /\ expanded' = [x \in Blocks |-> 0]
  /\ inWindow' = [x \in Blocks |-> FALSE]
  /\ UNCHANGED <<visible, frozen, version, backendStatus, lastReloaded, markedOffender>>

Next ==
  \/ \E b \in Blocks :
       \/ ScrollAway(b)
       \/ ScrollIntoView(b)
       \/ UserRun(b)
       \/ ModelEdit(b)
       \/ OpenWindow(b)
       \/ CloseWindow(b)
       \/ WatchdogFreeze(b)
  \/ WatchdogNoLive
  \/ ReloadConversation

Spec == Init /\ [][Next]_vars

\* ---- Invariants ----

LiveWithinCap ==
  Cardinality(LiveSet) <= MaxLive

WebGLWithinCap ==
  Cardinality(LiveSet \intersect WebGLBlocks) <= MaxWebGL

FrozenNeverLive ==
  \A b \in Blocks : frozen[b] => b \notin LiveSet

FrozenMatchesBackend ==
  \A b \in Blocks : frozen[b] <=> (backendStatus[b] = "froze_view")

WindowNeverLive ==
  \A b \in Blocks : inWindow[b] => b \notin LiveSet

ReloadedOnlyAfterMark ==
  lastReloaded => markedOffender \in Blocks

====
