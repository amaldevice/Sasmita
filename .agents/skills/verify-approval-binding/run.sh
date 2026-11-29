#!/usr/bin/env bash
# One-command check for the approval-binding property.
# Requires the pinned toolchain: mise, java@temurin-25 and tla2tools 1.7.4
# (the statechart skill installs these on first use; no version is hard-coded here).
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(git -C "$SKILL_DIR" rev-parse --show-toplevel)"
STATECHART="$REPO/.agents/skills/statechart/scripts/statechart"
SCRATCH="$(mktemp -d "${TMPDIR:-/tmp}/sasmita-verify-approval-XXXXXX")"
trap 'rm -rf "$SCRATCH"' EXIT

cp "$SKILL_DIR/ApprovalBinding.tla" "$SKILL_DIR/ApprovalBinding.cfg" "$SKILL_DIR/view.js" "$SCRATCH/"
cd "$SCRATCH"
"$STATECHART" ApprovalBinding.tla --config ApprovalBinding.cfg --view view.js --out chart
printf '\nReport: %s/chart/report.md\n' "$SCRATCH"
printf 'Chart:  %s/chart/chart.mmd\n' "$SCRATCH"
