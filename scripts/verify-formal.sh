#!/usr/bin/env bash
# Run every repo TLA+ verification skill. Each prints its invariant report;
# any failure exits non-zero.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

for s in approval-binding chat-run-ui longform-generation mcp-lifecycle artifact-lifecycle backup-restore acp-approval websearch-chain; do
  echo "== verify-$s"
  bash ".agents/skills/verify-$s/run.sh"
done

echo "== drift check (Last synced commit)"
for skill in .agents/skills/verify-*/SKILL.md; do
  sync="$(sed -n 's/^- Last synced commit: `\([0-9a-f]*\)`/\1/p' "$skill" | head -n 1)"
  [ -n "$sync" ] || continue
  git cat-file -e "$sync^{commit}" 2>/dev/null || continue
  files="$(awk '/^## Coverage and sync commit/{f=1;next} /^## /{f=0} f && /^- `/{sub(/^- `/,""); sub(/`.*/,""); if($0 !~ /Last synced/) print}' "$skill")"
  [ -n "$files" ] || continue
  # shellcheck disable=SC2086
  changed="$(git diff --name-only "$sync"..HEAD -- $files 2>/dev/null || true)"
  if [ -n "$changed" ]; then
    echo "::warning::$(dirname "$skill" | xargs basename) covered files changed since $sync: $(echo "$changed" | tr '\n' ' ')"
  fi
done
