#!/usr/bin/env bash
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(git -C "$SKILL_DIR" rev-parse --show-toplevel)"
STATECHART="$REPO/.agents/skills/statechart/scripts/statechart"
SCRATCH="$(mktemp -d "${TMPDIR:-/tmp}/sasmita-verify-artifact-XXXXXX")"
trap 'rm -rf "$SCRATCH"' EXIT

cp "$SKILL_DIR/ArtifactLifecycle.tla" "$SKILL_DIR/ArtifactLifecycle.cfg" "$SKILL_DIR/view.js" "$SCRATCH/"
cd "$SCRATCH"
"$STATECHART" ArtifactLifecycle.tla --config ArtifactLifecycle.cfg --view view.js --out chart
cat chart/report.md
