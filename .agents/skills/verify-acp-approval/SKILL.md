---
name: verify-acp-approval
description: Check ACP approval broker normalization, checkpoint ordering, allow-once verdict restriction, and run-cancellation unblocking invariants. Use when changing internal/agent/acp_approval.go or internal/runtime/manager.go.
---

# Verify ACP approval

## The promise, in plain words

An ACP permission request normalizes empty or `null` arguments to `{}`, persists its separate ACP checkpoint before emitting `AgentApprovalRequired`, only ever grants `allow_once` or `deny` (never `always`), and always unblocks with `deny` when `runCtx` is cancelled via `runtime.Manager.Cancel`.

The harm if it breaks: cancelling a run deadlocks the ACP transport `readLoop`, an empty-argument call fails resolution with `ErrApprovalStale`, a card appears before its checkpoint is saved, or an ACP tool gains a persistent grant in v1.

## When to use this

Run it before finishing a change to `internal/agent/acp_approval.go` or `internal/runtime/manager.go`, and after a merge that touched them.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-acp-approval/run.sh
```

Read **every** result with the `/statechart` skill by name. Do not copy statechart's commands or paths into this skill.

## What the check says

- `EmptyArgsNormalized` — once a request enters `pending`, `resolved`, or `returned`, empty or `null` arguments have been mapped to `{}`.
- `OnlyAllowOnceOrDeny` — the broker only ever returns `allow_once` or `deny`.
- `SavedBeforeEmittedRequired` — `AgentApprovalRequired` is never emitted before `saveACP` persists the pending ACP approval.
- `ResolvedSignalMatchesDecision` — `AgentApprovalResolved` is only emitted after a real decision exists.
- `CancelledWithoutDecisionDenies` — a request that settles after cancellation without a user decision returns `deny`.
- `NoDeadlock` — every state (including cancelled pending requests) can settle cleanly.
- `CancelledEventuallySettles` (liveness) — every request whose `runCtx` is cancelled eventually returns.

## Telling a real bug from a modeling error

- "normalizeACPArguments maps empty/null to {}" → `normalizeACPArguments` in `internal/agent/acp_approval.go`
- "saveACP persists checkpoint then emits AgentApprovalRequired" → `OnPending` inside `acpApprovalBroker.RequestApproval`
- "runtime.Manager.Cancel cancels runCtx" → `Manager.Cancel` in `internal/runtime/manager.go`
- "runtime.Manager.Finish removes active run" → `Manager.Finish` in `internal/runtime/manager.go`
- "cancelled runCtx unblocks Authorize and returns deny" → `b.gate.Authorize(b.runCtx, ...)` error path in `acpApprovalBroker.RequestApproval`
- "user answers approval card" / "broker returns verdict" → `ApprovalAllowOnce` / `ApprovalDeny` returns in `acpApprovalBroker.RequestApproval`

If a reported step cannot happen in the code, fix the model; if every step can happen, it is a product bug.

## Bounds and assumptions

- Single ACP approval request and single active run in `runtime.Manager`.
- Models the broker seam itself; core coordinator argument/policy hash binding is covered separately by `verify-approval-binding`.
- Assumes `b.gate != nil`; when `b.gate == nil`, `RequestApproval` returns `ApprovalDeny` immediately without entering `pending`.
- Not modeled: stdio framing in `internal/model/adapters/acp/adapter.go`, multiple concurrent ACP tool calls, or `saveACP` returning an error (which aborts `OnPending` before emitting).

## Coverage and sync commit

- `internal/agent/acp_approval.go` (`acpApprovalBroker.RequestApproval`, `normalizeACPArguments`)
- `internal/runtime/manager.go` (`Manager.Register`, `Manager.Cancel`, `Manager.Finish`)
- Last synced commit: `d29671d`

Move the sync commit forward only after confirming the model still describes these files at the new commit.
