## Summary

<!-- Describe what changed and why using terms from GLOSSARY.md (Mode, Run, Turn, Approval, Policy snapshot, Checkpoint, UI block, Sandboxed artifact, Provider chain). For feat, fix, or architecture changes, add a Mermaid diagram, call/component tree, or diff sketch. -->

## Evidence

- **Before:** <!-- screenshot / failing test / symptom -->
- **After:** <!-- screenshot for UI changes; passing test / verification output for logic or model changes -->

## Merge Danger

**Door:** <!-- two-way | one-way -->

**Blast Radius:** <!-- low | moderate | high — describe affected subsystems -->

## Checklist

- [ ] `go test -count=1 ./...` passes locally
- [ ] `npm run check && npm run lint:css && npm run fmt:check` pass locally
- [ ] `npm run test:e2e` passes when frontend UI or flows changed
- [ ] `bash scripts/verify-formal.sh` passes when changing areas covered by `.agents/skills/verify-*`
- [ ] UI/design changes include before/after evidence in **Evidence**
- [ ] Commit messages follow Conventional Commits
