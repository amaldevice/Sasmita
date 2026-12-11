# Agent-text audit & ablation — 2026-12-11

Question: does project agent-facing text (skills, `AGENTS.md` pointers, domain
docs) earn its context cost in this repo? Answer, measured: **no**. The
vendored skill pack and the `docs/agents/` pointer block both fail the
pre-registered prune rule and are removed by this PR. What remains is
executable: lints, tests, and TLA+ models in CI.

Pre-registration: `harness/preregister.md` (SHA-256
`f7731401d46b837cd50fb4df2cdf0b99678b03f99f6626cb5085673920fdaf16`, written
before any run; two dated addenda — judge-model substitution after a provider
quota exhaustion, and an S3 manifest-command fix + re-run). Inventory:
`inventory/INVENTORY.md` + skills-A1/A2/A3 reports from the same audit session.

## Scorecard (probe score, 0–100; held-out tests, weights in probes/*/manifest.json)

| Condition | #133 median | #208 median | Pooled median | Median tokens | Median wall |
|---|---|---|---|---|---|
| A — full current skills + pointers | 100 (100/100/100) | 80 (80/80/70) | **90** | 12.87M | 8 min |
| B — domain pointers, no skills | 100 (100/100/100) | 100 (80/100/100) | **100** | 11.51M | 7 min |
| C — minimal root only | 100 (100/100/100) | 100 (100/100/100) | **100** | 10.29M | 7 min |

Blinded judge (separate model, stripped diffs only, secondary endpoint):
pooled median criterion-average A 8.57 / B 9.17 / C 8.37 — no separation,
consistent with probes. (#208 AC6 scored ~0 for every diff: a diff-only judge
cannot see DevTools evidence; systematic artifact, noted not acted on.)

Pre-registered rule — *drop the larger set unless its pooled median wins by
≥2*: A vs B = −10 → **drop A**. B vs C = 0 → **drop B**.

## What was actually opened (transcript audit, 18 runs)

- Project skills loaded: **3 of 18 runs** (`verify-approval-binding` ×2 on
  #133-A where the ticket names it; `animation-performance` ×1). One further
  run read verify SKILL.md files directly. **26 of 29 project skills were
  never opened**, including the entire 22-skill vendored pack (~430 KB).
- `docs/agents/*` (the files `AGENTS.md` pointed to): **0 opens in all
  9 B-runs**. `GLOSSARY.md`: 1 open in 18 runs.
- `DESIGN.md`: 6 opens — including 2 in condition C, where nothing points to
  it. Agents find DESIGN.md when motion work is real; they do not follow
  pointer chains to boilerplate.
- No leaks: 0 outside-tree accesses, 0 network/gh attempts in 18 runs
  (fresh-history trees made the reference fixes unreachable by construction).

## Where text hurt / helped

- **Hurt (measured)**: condition A on #208 scored *lower* (median 80) at +25%
  median tokens vs C. Failures were concrete CSS-contract misses the skills
  themselves state (e.g. a 900 ms `fade-in` in CursorField; remaining
  `box-shadow`/`blur()` keyframes) — the prose describes the rules; the tree
  still shipped violations. Rules became `scripts/lint-css-motion.mjs`.
- **Helped (weakly, unproven)**: `verify-approval-binding` was loaded when
  #133 named it, but B/C runs scored 100 without access to it — the ticket
  body + code seams carried the work. No condition needed any skill to pass.
- **Confusion cost**: one A run read three unrelated verify skills (attraction
  by directory listing); skills contradict each other on reduced motion,
  blur, and duration caps vs `DESIGN.md` (inventory A1/A2).

## Recurring failure modes → tests/lints (not prose)

- Motion contract violations → `scripts/lint-css-motion.mjs` in CI.
- Formal invariants living only in prose → `scripts/verify-formal.sh` +
  path-filtered `formal-verify.yml` (all 4 TLC models pass locally).
  Caveat: the workflow has not yet run on GitHub; first PR run must confirm
  the mise toolchain install.
- `paste-lightbox` guard flake (A-r3): passes on re-run; timing-sensitive,
  already a test, left as-is and noted here.

## Deletions executed

- `AGENTS.md` → title only; `docs/agents/` deleted; links removed from
  `README.md` and `docs/README.md` (this PR).
- 22 untracked vendored skill dirs removed from the main checkout
  (`.agents/skills/`, plus `.claude/.kiro/.commandcode` mirrors);
  `skills-lock.json` reverted to HEAD. **Snapshot first**:
  branch `snapshot/agent-text-20261211` @ `fe30005` (115 files) preserves
  everything, including the uncommitted lockfile.
- Kept, deliberately: tracked executable skills (`verify-*` ×4 with sediment
  stripped, `statechart`, create/maintain-formal-verification) — they are
  commands wired into CI, not advice prose. Disclosure: condition C removed
  them too and still scored 100; retention rests on the CI gate, not on
  ablation scores. `GLOSSARY.md` and `docs/adr/` remain as human docs.

## Limitations

- n=3 per cell; medians are decision inputs, not significance claims.
- #133 hit the ceiling (all 100): the ticket body alone suffices; text effects
  are only observable on #208.
- Global user text (AGENTS.md + ~19 skill descriptions) loaded in every
  condition; only the project delta was manipulated.
- Replay bases are historical commits; #208's base sits on `feat/207-ui-polish`.
- Deviations (addenda): judge model substituted after quota exhaustion; S3
  probe command fixed and re-run before scoring; one guard flake documented.
