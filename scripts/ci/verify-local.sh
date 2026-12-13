#!/usr/bin/env bash
# ==============================================================================
# Sasmita Local Pre-Commit Verification Guard
# Fast sanity check for staged & modified files. Full build/test gate lives in
# .githooks/pre-push; CI (.github/workflows/ci.yml) remains the final word.
# ==============================================================================

set -eo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

echo "==> Running Sasmita local verification guard..."

# Determine files to inspect: staged files if any, otherwise modified tracked files
TARGET_FILES=$(git diff --cached --name-only --diff-filter=ACM)
if [ -z "$TARGET_FILES" ]; then
    TARGET_FILES=$(git diff --name-only --diff-filter=ACM)
fi

if [ -z "$TARGET_FILES" ]; then
    echo "Notice: No staged or modified files detected. Working tree clean."
    exit 0
fi

# 1. Check for unresolved merge conflict markers
CONFLICT_FILES=$(echo "$TARGET_FILES" | while read -r f; do
    if [ -f "$f" ] && grep -En "^(<<<<<<<|=======|>>>>>>>)" "$f" >/dev/null 2>&1; then
        echo "$f"
    fi
done)
if [ -n "$CONFLICT_FILES" ]; then
    echo "ERROR: Unresolved merge conflict markers found in:"
    echo "$CONFLICT_FILES"
    echo "Resolve all conflict markers before proceeding."
    exit 1
fi

# 2. Check for oversized assets (> 5MB)
MAX_BYTES=5242880
OVERSIZED=$(echo "$TARGET_FILES" | while read -r f; do
    if [ -f "$f" ]; then
        size=$(stat -f%z "$f" 2>/dev/null || stat -c%s "$f" 2>/dev/null || echo 0)
        if [ "$size" -gt "$MAX_BYTES" ]; then echo "$f ($((size/1024/1024))MB)"; fi
    fi
done)
if [ -n "$OVERSIZED" ]; then
    echo "ERROR: The following files exceed 5MB limit:"
    echo "$OVERSIZED"
    echo "Avoid committing large binary assets into git history."
    exit 1
fi

# 3. Guardrail: Protect CI/CD configurations from unauthorized modification
RESTRICTED_FILES=$(echo "$TARGET_FILES" | grep -E "^(\.github/workflows/)" || true)
if [ -n "$RESTRICTED_FILES" ]; then
    # If a merge is in progress, ignore restricted files whose staged content matches MERGE_HEAD
    # (i.e. brought in cleanly from the merged branch such as origin/main without local alteration)
    if git rev-parse -q --verify MERGE_HEAD >/dev/null 2>&1; then
        FILTERED_RESTRICTED=""
        while IFS= read -r f; do
            [ -n "$f" ] || continue
            if ! git diff --quiet --cached MERGE_HEAD -- "$f"; then
                FILTERED_RESTRICTED="${FILTERED_RESTRICTED}${f}"$'\n'
            fi
        done <<< "$RESTRICTED_FILES"
        RESTRICTED_FILES=$(printf "%s" "$FILTERED_RESTRICTED" | sed '/^$/d')
    fi
fi

if [ -n "$RESTRICTED_FILES" ]; then
    CURRENT_USER=$(git config user.name 2>/dev/null || echo "")
    CURRENT_EMAIL=$(git config user.email 2>/dev/null || echo "")
    CURRENT_ACTOR="${GITHUB_ACTOR:-$CURRENT_USER}"

    # Maintainer allowlist for the restricted zone (repository owner).
    MAINTAINERS="amaldevice"
    AUTHORIZED=0
    for maintainer in $MAINTAINERS; do
        case "$CURRENT_ACTOR" in *"$maintainer"*) AUTHORIZED=1 ;; esac
        case "$CURRENT_EMAIL" in *"$maintainer"*) AUTHORIZED=1 ;; esac
    done

    if [ "$AUTHORIZED" -ne 1 ]; then
        echo "======================================================================"
        echo "BLOCKED: Restricted file modification detected!"
        echo "Files:"
        echo "$RESTRICTED_FILES"
        echo ""
        echo "Policy: CI/CD pipelines (.github/workflows/) are maintained by the"
        echo "repository owner (@amaldevice)."
        echo ""
        echo "To add or modify test steps, provide an independent test script in"
        echo "'scripts/ci/' or coordinate via a GitHub issue."
        echo "======================================================================"
        exit 1
    fi
fi

# 4. Fast Go syntax/format verification (if Go files changed and gofmt available).
# 'gofmt -e' is the local equivalent of a parse-only pass: it fails on syntax
# errors and lists anything not gofmt-clean.
GO_FILES=$(echo "$TARGET_FILES" | grep -E '\.go$' || true)
if [ -n "$GO_FILES" ]; then
    if command -v gofmt >/dev/null 2>&1; then
        UNFORMATTED=$(echo "$GO_FILES" | while read -r f; do
            [ -f "$f" ] && gofmt -e -l "$f" 2>/dev/null
        done)
        if [ -n "$UNFORMATTED" ]; then
            echo "ERROR: Go files are unformatted or have syntax errors:"
            echo "$UNFORMATTED"
            echo "Run 'gofmt -w' on them before committing."
            exit 1
        fi
    else
        echo "Notice: 'gofmt' not found. Skipping Go format check."
    fi
fi

# 5. Frontend gate (Svelte 5 + TypeScript): type check and CSS-motion lint --
# the two frontend steps CI runs without a browser. Only pays that cost when a
# frontend source/config file changed. The production build runs at pre-push
# (scripts/ci/frontend-check.sh without --quick); Playwright e2e stays in CI
# because it needs a browser install.
FRONTEND_FILES=$(echo "$TARGET_FILES" | grep -E '^(frontend/(src/|tests/|index\.html$|svelte\.config\.js$)|package(-lock)?\.json$|vite\.config\.ts$|tsconfig\.json$|playwright\.config\.ts$|scripts/lint-css-motion\.mjs$)' || true)
if [ -n "$FRONTEND_FILES" ]; then
    if command -v npm >/dev/null 2>&1 && [ -d "node_modules" ]; then
        echo "==> Verifying frontend (types, CSS-motion lint)..."
        ./scripts/ci/frontend-check.sh --quick || {
            echo "ERROR: frontend check failed — run 'npm run check' / 'npm run lint:css' for the full log."
            exit 1
        }
    else
        echo "Notice: 'npm' or node_modules missing. Skipping frontend check."
    fi
fi

# 6. Formal verification drift: the TLA+ specs under .agents/skills/verify-*/
# pin invariants for the approval coordinator, chat-run UI, long-form
# generation, and MCP lifecycle. scripts/verify-formal.sh is the single entry
# point (same one formal-verify.yml calls); run it only when files on that
# workflow's path list changed, and only when the statechart toolchain can run.
if echo "$TARGET_FILES" | grep -qE '^(internal/(mcp|domain|runtime|policy|appsvc|persistence|agent)/|\.agents/skills/(verify-|statechart/)|scripts/verify-formal\.sh$|frontend/src/(App\.svelte$|lib/(runState\.ts|run\.svelte\.ts|Activity\.svelte)$))'; then
    if [ -x ".agents/skills/statechart/scripts/statechart" ] && command -v node >/dev/null 2>&1; then
        echo "==> Checking formal (TLA+) invariants..."
        bash scripts/verify-formal.sh >/dev/null 2>&1 || {
            echo "ERROR: formal verification failed — run 'bash scripts/verify-formal.sh' for the full log."
            exit 1
        }
    else
        echo "Notice: statechart toolchain or node missing. Skipping formal verification."
    fi
fi

echo "✅ Local verification passed. Clean to commit & push."
exit 0
