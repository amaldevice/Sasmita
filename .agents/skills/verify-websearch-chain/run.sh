#!/usr/bin/env bash
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(git -C "$SKILL_DIR" rev-parse --show-toplevel)"
STATECHART="$REPO/.agents/skills/statechart/scripts/statechart"
SCRATCH="$(mktemp -d "${TMPDIR:-/tmp}/sasmita-verify-websearch-XXXXXX")"
trap 'rm -rf "$SCRATCH"' EXIT

cp "$SKILL_DIR/WebSearchChain.tla" "$SKILL_DIR/WebSearchChain.cfg" "$SKILL_DIR/view.js" "$SCRATCH/"
cd "$SCRATCH"
"$STATECHART" WebSearchChain.tla --config WebSearchChain.cfg --view view.js --out chart
cat chart/report.md
