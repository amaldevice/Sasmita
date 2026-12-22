#!/usr/bin/env bash
# Mutation check for TLA+ skills: confirms each guarded property still fails
# when its protection is removed in a scratch copy. Exits non-zero if any
# mutation unexpectedly passes, cannot be parsed, or breaks the wrong
# invariant.
#
# Adding a mutation (e.g. #274 verify-approval-binding):
#   1. Copy the skill's .tla/.cfg/view.js into "$TMP/<short>/".
#   2. In the python3 block, apply every edit through rep(s, old, new) below,
#      passing this mutation's name as argv[2]. rep() asserts the old text
#      occurs exactly once and exits naming the mutation if it does not (F7),
#      so a drifted model can never silently turn into a no-op mutation.
#   3. Call: expect_fail "<Name>: <what was removed>" "$TMP/<short>" \
#              <Model>.tla <Model>.cfg <InvariantThatMustBreak> [MoreInvariants...]
#      The mutation only counts as caught if statechart's report contains a
#      "## <Invariant> breaks" heading for at least one listed invariant (F6).
#      Parse/runner errors (SANY, exit 2) and models that pass cleanly fail.
set -euo pipefail
REPO="$(git rev-parse --show-toplevel)"
STATECHART="$REPO/.agents/skills/statechart/scripts/statechart"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/sasmita-fv-mut-XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

MUTATIONS_RUN=0

# expect_fail NAME DIR TLA CFG EXPECTED_INVARIANT...
# Caught == statechart ran the model and report.md/stdout contains
# "## <one of EXPECTED_INVARIANT...> breaks". A clean pass (exit 0), a
# parse/runner error (exit 2 / SANY markers), or a break of any other
# invariant is a failure naming the mutation.
expect_fail() {
  local name="$1" dir="$2" tla="$3" cfg="$4"
  shift 4
  local -a expected=("$@")
  MUTATIONS_RUN=$((MUTATIONS_RUN + 1))
  echo "== mutation: $name (expect break: ${expected[*]})"
  local out="$dir/statechart.out" status=0
  (cd "$dir" && "$STATECHART" "$tla" --config "$cfg" --view view.js --out chart) >"$out" 2>&1 || status=$?

  if grep -qE '\*\*\*Parse Error\*\*\*|Could not parse module|SANY could not read' "$out"; then
    echo "ERROR: mutation '$name' broke the model (parse/runner error, statechart exit $status), not invariant '${expected[*]}':"
    sed 's/^/  /' "$out"
    exit 1
  fi
  if [ "$status" -eq 0 ]; then
    echo "ERROR: mutation '$name' unexpectedly PASSED: no invariant violated, expected one of '${expected[*]}' to break."
    exit 1
  fi

  local report="$dir/chart/report.md" matched=()
  local inv
  for inv in "${expected[@]}"; do
    if { [ -f "$report" ] && grep -qFx "## $inv breaks" "$report"; } || grep -qFx "## $inv breaks" "$out"; then
      matched+=("$inv")
    fi
  done
  if [ "${#matched[@]}" -eq 0 ]; then
    echo "ERROR: mutation '$name' failed (statechart exit $status) but did not break expected invariant(s) '${expected[*]}'."
    if [ -f "$report" ]; then
      echo "  invariants that actually broke:"
      grep '^## .* breaks$' "$report" | sed 's/^/  /' || true
    fi
    echo "  statechart output:"
    sed 's/^/  /' "$out"
    exit 1
  fi
  echo "OK: mutation '$name' caught (${matched[*]} violated)"
}

# 1. ArtifactLifecycle: ModelEdit clears frozen -> must break FrozenMatchesBackend
mkdir -p "$TMP/art"
cp "$REPO"/.agents/skills/verify-artifact-lifecycle/{ArtifactLifecycle.tla,ArtifactLifecycle.cfg,view.js} "$TMP/art/"
python3 - "$TMP/art/ArtifactLifecycle.tla" "ArtifactLifecycle: ModelEdit clears frozen" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "  /\\ version' = [version EXCEPT ![b] = @ + 1]", "  /\\ version' = [version EXCEPT ![b] = @ + 1]\n  /\\ frozen' = [frozen EXCEPT ![b] = FALSE]")
s = rep(s, "UNCHANGED <<visible, expanded, frozen, inWindow, userRun, backendStatus, lastReloaded, markedOffender>>", "UNCHANGED <<visible, expanded, inWindow, userRun, backendStatus, lastReloaded, markedOffender>>")
open(p, "w").write(s)
PY
expect_fail "ArtifactLifecycle: ModelEdit clears frozen" "$TMP/art" ArtifactLifecycle.tla ArtifactLifecycle.cfg FrozenMatchesBackend

# 2. BackupRestore: Restore ignores active snapshot -> must break SnapshotOnlyWhenOpen
mkdir -p "$TMP/bak"
cp "$REPO"/.agents/skills/verify-backup-restore/{BackupRestore.tla,BackupRestore.cfg,view.js} "$TMP/bak/"
python3 - "$TMP/bak/BackupRestore.tla" "BackupRestore: Restore ignores active snapshot" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "RestoreStartValidate ==\n  /\\ restorePhase = \"idle\"\n  /\\ ~snapshotActive\n", "RestoreStartValidate ==\n  /\\ restorePhase = \"idle\"\n")
open(p, "w").write(s)
PY
expect_fail "BackupRestore: Restore ignores active snapshot" "$TMP/bak" BackupRestore.tla BackupRestore.cfg SnapshotOnlyWhenOpen

# 3. ACPApproval: skip normalizeACPArguments -> must break EmptyArgsNormalized
mkdir -p "$TMP/acp"
cp "$REPO"/.agents/skills/verify-acp-approval/{ACPApproval.tla,ACPApproval.cfg,view.js} "$TMP/acp/"
python3 - "$TMP/acp/ACPApproval.tla" "ACPApproval: skip normalizeACPArguments" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, 'IF argsKind \\in {"empty", "null"} THEN "empty_obj" ELSE "object"', 'IF argsKind = "object" THEN "object" ELSE "none"')
open(p, "w").write(s)
PY
expect_fail "ACPApproval: skip normalizeACPArguments" "$TMP/acp" ACPApproval.tla ACPApproval.cfg EmptyArgsNormalized

# 4. WebSearchChain: RefreshToggleEnabled keeps stale state.
#    This mutation removes the stale-state reset in both the disabled and
#    no-key branches, so (verified experimentally) it breaks BOTH
#    DisabledNeverReadyOrCooling and NoKeyNeverReadyOrCooling. Either break
#    proves the guard is gone, so both are listed as expected; at least one
#    must appear. Breaking only some other invariant still fails.
mkdir -p "$TMP/ws"
cp "$REPO"/.agents/skills/verify-websearch-chain/{WebSearchChain.tla,WebSearchChain.cfg,view.js} "$TMP/ws/"
python3 - "$TMP/ws/WebSearchChain.tla" "WebSearchChain: RefreshToggleEnabled keeps stale state" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
old = "  /\\ state' = BaseState(enabled', hasKey)\n  /\\ cooldownActive' = FALSE\n  /\\ UNCHANGED <<hasKey, callInFlight, startedState, illegalEvent>>"
new = "  /\\ UNCHANGED <<hasKey, state, cooldownActive, callInFlight, startedState, illegalEvent>>"
s = rep(s, old, new)
open(p, "w").write(s)
PY
expect_fail "WebSearchChain: RefreshToggleEnabled keeps stale state" "$TMP/ws" WebSearchChain.tla WebSearchChain.cfg DisabledNeverReadyOrCooling NoKeyNeverReadyOrCooling

# 5. ApprovalBinding: grant persists even when the decision is not "always"
#    -> must break GrantMatchesDecision. The shipped model records the
#    decision and its project grant in one indivisible step, matching the
#    single SQLite transaction in ResolveApprovalWithGrant; this mutation
#    breaks that coupling by minting a grant on every resolution.
mkdir -p "$TMP/apr274"
cp "$REPO"/.agents/skills/verify-approval-binding/{ApprovalBinding.tla,ApprovalBinding.cfg,view.js} "$TMP/apr274/"
python3 - "$TMP/apr274/ApprovalBinding.tla" "ApprovalBinding: grant stored when decision rejected/not always" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
old = """  /\\ grants' = IF d = "always"
               THEN grants \\union {Triple(apArgs, apPolicy, apChain)}
               ELSE grants"""
new = """  /\\ grants' = grants \\union {Triple(apArgs, apPolicy, apChain)}"""
s = rep(s, old, new)
open(p, "w").write(s)
PY
expect_fail "ApprovalBinding: grant stored when decision rejected/not always" "$TMP/apr274" ApprovalBinding.tla ApprovalBinding.cfg GrantMatchesDecision

# 6. LongformGeneration: ResetSection ignores the owner guard (#271, bug 3)
#    -> must break NoForeignReset.
mkdir -p "$TMP/lf-reset"
cp "$REPO"/.agents/skills/verify-longform-generation/{LongformGeneration.tla,LongformGeneration.cfg,view.js} "$TMP/lf-reset/"
python3 - "$TMP/lf-reset/LongformGeneration.tla" "LongformGeneration: ResetSection ignores owner guard" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "  /\\ curRun = r   \\* OWNER-GUARD-RESET\n", "")
open(p, "w").write(s)
PY
expect_fail "LongformGeneration: ResetSection ignores owner guard" "$TMP/lf-reset" LongformGeneration.tla LongformGeneration.cfg NoForeignReset

# 7. LongformGeneration: FailTask ignores the owner guard (#271, bug 4)
#    -> must break NoForeignFail (and, as a consequence, NoActiveRunWhenSettled).
mkdir -p "$TMP/lf-fail"
cp "$REPO"/.agents/skills/verify-longform-generation/{LongformGeneration.tla,LongformGeneration.cfg,view.js} "$TMP/lf-fail/"
python3 - "$TMP/lf-fail/LongformGeneration.tla" "LongformGeneration: FailTask ignores owner guard" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "  /\\ curRun = r   \\* OWNER-GUARD-FAIL\n", "")
open(p, "w").write(s)
PY
expect_fail "LongformGeneration: FailTask ignores owner guard" "$TMP/lf-fail" LongformGeneration.tla LongformGeneration.cfg NoForeignFail NoActiveRunWhenSettled

# 8. LongformGeneration (#272): StopWhenSettled exits without the funnel's
#    terminal row -- the pre-#272 bare return when the task was deleted --
#    -> must break NoLeakedRunRow.
mkdir -p "$TMP/lf272"
cp "$REPO"/.agents/skills/verify-longform-generation/{LongformGeneration.tla,LongformGeneration.cfg,view.js} "$TMP/lf272/"
python3 - "$TMP/lf272/LongformGeneration.tla" "LongformGeneration: StopWhenSettled exits without terminal row" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "  /\\ TermRow(r)   \\* EXIT-FUNNEL-STOPWHEN\n  /\\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, ctxState, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>",
           "  /\\ UNCHANGED <<taskStatus, outlineApproved, secState, draftingBy, curRun, ctxState, row, cancelOwed, foreignReset, foreignFail, exported, marker, snapshotHasMarker>>")
open(p, "w").write(s)
PY
expect_fail "LongformGeneration: StopWhenSettled exits without terminal row (#272)" "$TMP/lf272" LongformGeneration.tla LongformGeneration.cfg NoLeakedRunRow

# 9. BackupRestore (#270): rollback completion check removed (rollback gone)
#    -> must break SameGeneration. RollbackComplete is replaced by TRUE, so
#    both the in-process rollback and startup recovery declare the swap
#    settled without putting any path back.
mkdir -p "$TMP/bak270-rollback"
cp "$REPO"/.agents/skills/verify-backup-restore/{BackupRestore.tla,BackupRestore.cfg,view.js} "$TMP/bak270-rollback/"
python3 - "$TMP/bak270-rollback/BackupRestore.tla" "BackupRestore (#270): rollback removed" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "RollbackComplete ==\n  /\\ \\A p \\in Paths : prevGen[p] = \"none\"\n  /\\ \\A p \\in Paths : liveGen[p] = initGen[p]", "RollbackComplete == TRUE")
open(p, "w").write(s)
PY
expect_fail "BackupRestore (#270): rollback removed" "$TMP/bak270-rollback" BackupRestore.tla BackupRestore.cfg SameGeneration

# 10. BackupRestore (#270): database opened before startup recovery settles
#    the journal -> must break NoEmptyDatabase.
mkdir -p "$TMP/bak270-open"
cp "$REPO"/.agents/skills/verify-backup-restore/{BackupRestore.tla,BackupRestore.cfg,view.js} "$TMP/bak270-open/"
python3 - "$TMP/bak270-open/BackupRestore.tla" "BackupRestore (#270): open database before recovery" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "OpenLive ==\n  /\\ handleState = \"closed\"\n  /\\ restorePhase = \"idle\"\n  /\\ ~snapshotActive\n  /\\ journal = \"none\"\n", "OpenLive ==\n  /\\ handleState = \"closed\"\n  /\\ restorePhase = \"idle\"\n  /\\ ~snapshotActive\n")
open(p, "w").write(s)
PY
expect_fail "BackupRestore (#270): open database before recovery" "$TMP/bak270-open" BackupRestore.tla BackupRestore.cfg NoEmptyDatabase

# 11. BackupRestore (#270): cleanup allowed before commit -> must break
#     RecoveryCopyKept (the old copy is deleted while the swap can still be
#     rolled back).
mkdir -p "$TMP/bak270-cleanup"
cp "$REPO"/.agents/skills/verify-backup-restore/{BackupRestore.tla,BackupRestore.cfg,view.js} "$TMP/bak270-cleanup/"
python3 - "$TMP/bak270-cleanup/BackupRestore.tla" "BackupRestore (#270): cleanup before commit" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "Cleanup(p) ==\n  /\\ restorePhase = \"swapping\"\n  /\\ journal = \"committed\"\n", "Cleanup(p) ==\n  /\\ restorePhase = \"swapping\"\n")
open(p, "w").write(s)
PY
expect_fail "BackupRestore (#270): cleanup before commit" "$TMP/bak270-cleanup" BackupRestore.tla BackupRestore.cfg RecoveryCopyKept

# 12. LongformGeneration (#273): CommitSection writes the run's snapshot list
#     back absolutely instead of appending to the stored list -- the pre-#273
#     behavior that erased an export marker installed mid-draft
#     -> must break ExportMarkerStable.
mkdir -p "$TMP/lf273"
cp "$REPO"/.agents/skills/verify-longform-generation/{LongformGeneration.tla,LongformGeneration.cfg,view.js} "$TMP/lf273/"
python3 - "$TMP/lf273/LongformGeneration.tla" "LongformGeneration: CommitSection overwrites stored list with snapshot" <<'PY'
import sys
p, name = sys.argv[1], sys.argv[2]
s = open(p).read()
def rep(s, old, new):
    n = s.count(old)
    if n != 1:
        sys.exit(f"ERROR: mutation '{name}': mutation text not found exactly once (found {n}): {old!r}")
    return s.replace(old, new)
s = rep(s, "  /\\ marker' = marker   \\* COMMIT-APPEND-MARKER\n  /\\ UNCHANGED <<taskStatus, outlineApproved, ctxState, row, curRun, cancelOwed, foreignReset, foreignFail, exported, snapshotHasMarker>>",
           "  /\\ marker' = snapshotHasMarker   \\* mutated: snapshot list written back absolutely\n  /\\ UNCHANGED <<taskStatus, outlineApproved, ctxState, row, curRun, cancelOwed, foreignReset, foreignFail, exported, snapshotHasMarker>>")
open(p, "w").write(s)
PY
expect_fail "LongformGeneration: CommitSection overwrites stored list with snapshot (#273)" "$TMP/lf273" LongformGeneration.tla LongformGeneration.cfg ExportMarkerStable
