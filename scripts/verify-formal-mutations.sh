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

# 5. LongformGeneration: ResetSection ignores the owner guard (#271, bug 3).
# Must be caught by NoForeignReset. The replacement is strict: a missing
# guard line fails the script instead of silently testing the unmutated model.
mkdir -p "$TMP/lf-reset"
cp "$REPO"/.agents/skills/verify-longform-generation/{LongformGeneration.tla,LongformGeneration.cfg,view.js} "$TMP/lf-reset/"
python3 - "$TMP/lf-reset/LongformGeneration.tla" <<'PY'
import sys
p = sys.argv[1]
s = open(p).read()
old = "  /\\ curRun = r   \\* OWNER-GUARD-RESET\n"
if old not in s:
    sys.exit("mutation 'LongformGeneration: ResetSection owner guard' did not apply: guard text not found")
open(p, "w").write(s.replace(old, "", 1))
PY
expect_fail "LongformGeneration: ResetSection ignores owner guard" "$TMP/lf-reset" LongformGeneration.tla LongformGeneration.cfg

# 6. LongformGeneration: FailTask ignores the owner guard (#271, bug 4).
# Must be caught by NoForeignFail (and, as a consequence, NoActiveRunWhenSettled).
mkdir -p "$TMP/lf-fail"
cp "$REPO"/.agents/skills/verify-longform-generation/{LongformGeneration.tla,LongformGeneration.cfg,view.js} "$TMP/lf-fail/"
python3 - "$TMP/lf-fail/LongformGeneration.tla" <<'PY'
import sys
p = sys.argv[1]
s = open(p).read()
old = "  /\\ curRun = r   \\* OWNER-GUARD-FAIL\n"
if old not in s:
    sys.exit("mutation 'LongformGeneration: FailTask owner guard' did not apply: guard text not found")
open(p, "w").write(s.replace(old, "", 1))
PY
expect_fail "LongformGeneration: FailTask ignores owner guard" "$TMP/lf-fail" LongformGeneration.tla LongformGeneration.cfg

echo "✅ All 6 mutation checks caught their broken variants."
