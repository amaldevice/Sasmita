---
name: verify-approval-binding
description: Check that a Sasmita approval authorizes only the exact call the user saw. Use when changing the approval coordinator, policy snapshot or argument hashing, approval/checkpoint storage, the 010 migration, or Mode tool-set enforcement around approvals.
---

# Verify approval binding

## The promise, in plain words

An approval authorizes exactly **one** tool call: the exact arguments shown on the card and the policy snapshot in force when the card was shown. A changed argument or a changed policy must never execute under that approval, including after an app restart.

The harm if it breaks: a tool call the user did not see — an overwrite, an external write, or data leaving the Mac — runs with their approval, and there is no undo.

## When to use this

Run it before finishing a change to any of the covered code below, and after a merge that touched it. If you are in the middle of a change and the property is relevant, run it now. It takes seconds.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-approval-binding/run.sh
```

The script copies the model into a fresh scratch folder and runs the pinned TLC/statechart toolchain. It prints the paths of `report.md` and `chart.mmd` (the scratch folder is removed when the command ends, so copy them out if you want to keep them).

Read **every** result with the `/statechart` skill by name. It turns each invariant violation into the shortest path in the operator's words and draws the state chart when the model passes. Do not copy statechart's commands or paths into this skill.

## What the check says

- `NoStaleAuthority` — a call runs only for arguments and a policy snapshot that were actually approved or granted.
- `ResolvedWasShown` — a recorded decision binds only to a pair that was shown on a card.
- `GrantMatchesDecision` — an `always` grant is never wider than the decision that created it, and stays valid only for the provider chain that created it.
- `ConversationAllowWasShown` — a websearch conversation allowance can only come from a decision on a card the user saw.
- `ConversationExecNeedsAllow` — a call cannot run under a conversation allowance after that allowance was cleared by a restart.
- `NoDeadlock` — there is always a next step (a restart is always possible).

A pass means these four rules hold for every interleaving of the bounded model. It is not a proof about the whole app.

## Telling a real bug from a modeling error

Read each step of the reported path in the code's own words, then open the matching line:

- "the tool asks for approval" → `Authorize`, `CreateApproval`, `OnPending`.
- "the user decides on the card" → `Resolve` and its three checks: exact echoed arguments, stored arguments hash, current policy hash.
- "the request changes" → a new `policy.HashArguments` result or `Engine.Snapshot().Hash`.
- "the stale card is set aside" → `SupersedeApproval`.
- "the approved call runs" → the resumed attempt reusing a resolved approval or `HasGrant`.
- "policy is redeployed" → `Engine.Version` changing `Snapshot().Hash`.

If a step in the path cannot happen in the code, the model is wrong: fix the model or the config, not the product code. If every step can happen, it is a bug: report it, do not weaken the property.

## Bounds and assumptions

- Two argument sets (`a1`, `a2`) and two policy snapshots (`v1`, `v2`). Hashes are modeled as injective tags, which is faithful over this finite domain; SHA-256 collisions are out of scope. An argument tag stands for the whole tool call, including its tool id and resource; the separate `Tools` constant exists only to gate the websearch conversation allowance.
- Three decisions: `allow_once`, `allow_conversation` (websearch only) and `always`. `deny` is left out of the default config to keep the chart small.
- The provider chain is a second invalidation dimension: a chain change revokes a websearch grant without a policy deployment.
- `allow_conversation` is process-local and conversation-keyed, so it bypasses the exact-argument and policy checks for later websearch calls in the same process. This is modelled as an explicit authority class, not as a pair-bound decision. A restart clears it; the evidence that a call ran under it lives in canonical history and persists.
- History sets (`shown`, `resolved`, `grants`, `executed`, `convExec`, `convExecHistory`) are bounded to one pair each by `StateBound`. TLC still checks invariants past that bound.
- Modeled as indivisible code steps: card creation, supersede, resolve, execute, conversation-allow use, request change, tool change, policy change, chain change, restart. Not modeled: Go channel wake-ups, filesystem/symlink races, real SQLite locking, and the frontend approval card.

## Evidence that this check can fail

On scratch variants of the model (never committed):

| Broken variant (what it mirrors) | Invariant that failed |
|---|---|
| resolve with any echoed arguments and bind the decision to them (removing the exact-arguments check and using the echoed value) | `ResolvedWasShown` |
| execute without checking the resolved/granted pair | `NoStaleAuthority` |
| create an `always` grant on a `deny` decision (`deny` added to the config for that run) | `GrantMatchesDecision` |

Each break was applied to the model only, run, and then dropped. The committed model passes all four rules.

## Coverage record

Confirmed against commit `7f0bf59` (the merge of PR #118 into `main`):

- `internal/runtime/approvals.go` — `ApprovalCoordinator.Authorize`, `Resolve`, `wait`, `resourceOf`, `ApprovalStore`.
- `internal/policy/policy.go` — `Engine.Evaluate`, `Engine.Snapshot`, `HashArguments`.
- `internal/domain/approval.go` — `Approval`, `PolicyGrant`, status and decision constants.
- `internal/persistence/migrations/010_init.sql` — approvals/grants/checkpoints tables and the unique binding index.
- `internal/agent/approval.go` — checkpoint key construction (the stable ID used across a retry).
- `internal/domain/approval.go` — the `allow_conversation` decision added by the web search hardening work.
- `internal/runtime/approvals.go` — the process-local conversation allowance and chain-bound grant hash.
- `internal/appsvc/websearch.go` — chain identity used for grant invalidation.

To re-check after a covered file changes, run the command above, confirm the model still describes each changed step, then move `bca7919` forward to the new commit **only** after that confirmation.

When a change adds a new path to a guarded state (for example a new tool-set gate or a new grant source), extend the model before moving the sync commit. Point at `/maintain-formal-verification-skill` for the upkeep loop after changes that skipped this skill.

## Product gaps found during upkeep (fixed in PR #120)

The upkeep pass reported these from source. The verification skill did not change product code; the fixes landed in the product PR:

- A persisted `allow_conversation` decision used to map to **Denied** on resume. It now supersedes the old card and opens a fresh one, as intended for a process-local allowance.
- A websearch conversation allowance used to be keyed only by conversation and checked before policy evaluation. It is now scoped to the policy snapshot and provider chain that created it, so a redeploy or chain change revokes it. A changed argument remains covered by "Allow for this conversation" by design.
- The chain hash used for grant invalidation omitted the configured SearXNG `baseUrl`. It now includes it, so changing that URL revokes existing websearch grants.
