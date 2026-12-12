#!/usr/bin/env bash
# Run every repo TLA+ verification skill. Each prints its invariant report;
# any failure exits non-zero.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
for s in approval-binding chat-run-ui longform-generation mcp-lifecycle; do
  echo "== verify-$s"
  bash ".agents/skills/verify-$s/run.sh"
done
