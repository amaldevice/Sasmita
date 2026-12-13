#!/usr/bin/env bash
# ==============================================================================
# Sasmita frontend check: the frontend steps of .github/workflows/ci.yml.
#   --quick   type check + CSS-motion lint + oxfmt check (pre-commit, via verify-local.sh)
#   (default) --quick plus the production build (pre-push)
# Playwright e2e (npm run test:e2e) is deliberately not here: it needs a
# browser install, so CI owns it.
# ==============================================================================

set -eo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

echo "==> [frontend-check] svelte-check (types)..."
npm run check

echo "==> [frontend-check] CSS-motion lint..."
npm run lint:css

echo "==> [frontend-check] oxfmt format check..."
npm run fmt:check

if [ "${1:-}" != "--quick" ]; then
    echo "==> [frontend-check] Production build..."
    npm run build
fi

echo "✅ [frontend-check] Passed."
