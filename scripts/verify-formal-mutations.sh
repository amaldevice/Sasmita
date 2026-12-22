#!/usr/bin/env bash
# Mutation check for TLA+ skills: confirms each guarded property still fails
# when its protection is removed in a scratch copy. Exits non-zero if any
# mutation unexpectedly passes.
set -euo pipefail
REPO="$(git rev-parse --show-toplevel)"
STATECHART="$REPO/.agents/skills/statechart/scripts/statechart"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/sasmita-fv-mut-XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

expect_fail() {
  local name="$1"
  local dir="$2"
  local tla="$3"
  local cfg="$4"
  echo "== mutation: $name"
  if (cd "$dir" && "$STATECHART" "$tla" --config "$cfg" --view view.js --out chart >/dev/null 2>&1); then
    echo "ERROR: mutation '$name' unexpectedly PASSED!"
    exit 1
  fi
  echo "OK: mutation '$name' caught"
}

# 1. ArtifactLifecycle: ModelEdit clears frozen
mkdir -p "$TMP/art"
cp "$REPO"/.agents/skills/verify-artifact-lifecycle/{ArtifactLifecycle.tla,ArtifactLifecycle.cfg,view.js} "$TMP/art/"
python3 - "$TMP/art/ArtifactLifecycle.tla" <<'PY'
import sys
p = sys.argv[1]
s = open(p).read()
s = s.replace("  /\\ version' = [version EXCEPT ![b] = @ + 1]", "  /\\ version' = [version EXCEPT ![b] = @ + 1]\n  /\\ frozen' = [frozen EXCEPT ![b] = FALSE]")
s = s.replace("UNCHANGED <<visible, expanded, frozen, inWindow, userRun, backendStatus, lastReloaded, markedOffender>>", "UNCHANGED <<visible, expanded, inWindow, userRun, backendStatus, lastReloaded, markedOffender>>")
open(p, "w").write(s)
PY
expect_fail "ArtifactLifecycle: ModelEdit clears frozen" "$TMP/art" ArtifactLifecycle.tla ArtifactLifecycle.cfg

# 2. BackupRestore: Restore ignores active snapshot
mkdir -p "$TMP/bak"
cp "$REPO"/.agents/skills/verify-backup-restore/{BackupRestore.tla,BackupRestore.cfg,view.js} "$TMP/bak/"
python3 - "$TMP/bak/BackupRestore.tla" <<'PY'
import sys
p = sys.argv[1]
s = open(p).read()
s = s.replace("RestoreStartValidate ==\n  /\\ restorePhase = \"idle\"\n  /\\ ~snapshotActive\n", "RestoreStartValidate ==\n  /\\ restorePhase = \"idle\"\n")
open(p, "w").write(s)
PY
expect_fail "BackupRestore: Restore ignores active snapshot" "$TMP/bak" BackupRestore.tla BackupRestore.cfg

# 3. ACPApproval: skip normalizeACPArguments
mkdir -p "$TMP/acp"
cp "$REPO"/.agents/skills/verify-acp-approval/{ACPApproval.tla,ACPApproval.cfg,view.js} "$TMP/acp/"
python3 - "$TMP/acp/ACPApproval.tla" <<'PY'
import sys
p = sys.argv[1]
s = open(p).read()
s = s.replace(r'IF argsKind \in {"empty", "null"} THEN "empty_obj" ELSE "object"', 'IF argsKind = "object" THEN "object" ELSE "none"')
open(p, "w").write(s)
PY
expect_fail "ACPApproval: skip normalizeACPArguments" "$TMP/acp" ACPApproval.tla ACPApproval.cfg

# 4. WebSearchChain: RefreshToggleEnabled keeps stale state
mkdir -p "$TMP/ws"
cp "$REPO"/.agents/skills/verify-websearch-chain/{WebSearchChain.tla,WebSearchChain.cfg,view.js} "$TMP/ws/"
python3 - "$TMP/ws/WebSearchChain.tla" <<'PY'
import sys
p = sys.argv[1]
s = open(p).read()
old = "  /\\ state' = BaseState(enabled', hasKey)\n  /\\ cooldownActive' = FALSE\n  /\\ UNCHANGED <<hasKey, callInFlight, startedState, illegalEvent>>"
new = "  /\\ UNCHANGED <<hasKey, state, cooldownActive, callInFlight, startedState, illegalEvent>>"
open(p, "w").write(s.replace(old, new))
PY
expect_fail "WebSearchChain: RefreshToggleEnabled keeps stale state" "$TMP/ws" WebSearchChain.tla WebSearchChain.cfg

# === #274 block (separate for merger with #267's tightened script) ==========
# 5. ApprovalBinding: grant persists even when the decision is not "always"
#    (target invariant: GrantMatchesDecision). The shipped model records the
#    decision and its project grant in one indivisible step, matching the
#    single SQLite transaction in ResolveApprovalWithGrant; this mutation
#    breaks that coupling by minting a grant on every resolution.
mkdir -p "$TMP/apr274"
cp "$REPO"/.agents/skills/verify-approval-binding/{ApprovalBinding.tla,ApprovalBinding.cfg,view.js} "$TMP/apr274/"
python3 - "$TMP/apr274/ApprovalBinding.tla" <<'PY'
import sys
p = sys.argv[1]
s = open(p).read()
old = """  /\\ grants' = IF d = "always"
               THEN grants \\union {Triple(apArgs, apPolicy, apChain)}
               ELSE grants"""
new = """  /\\ grants' = grants \\union {Triple(apArgs, apPolicy, apChain)}"""
assert s.count(old) == 1, "ApprovalBinding grant block not found (model drifted?)"
open(p, "w").write(s.replace(old, new))
PY
expect_fail "ApprovalBinding: grant stored when decision rejected/not always (#274)" "$TMP/apr274" ApprovalBinding.tla ApprovalBinding.cfg
# === end #274 block =========================================================

echo "✅ All mutation checks caught their broken variants."
