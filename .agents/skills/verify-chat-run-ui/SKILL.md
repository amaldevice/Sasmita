---
name: verify-chat-run-ui
description: Check frontend ChatRun UI state invariants (streaming, cancelling, visualPending skeleton, approval card hydration, and terminal cleanup). Use when changing frontend/src/lib/run.svelte.ts, frontend/src/App.svelte run/approval handlers, or frontend/src/lib/Activity.svelte.
---

# Verify ChatRun UI

## The promise, in plain words

A settled run never stays `streaming`, never leaves the visual skeleton or an approval card hanging on screen, a failed or denied visual tool clears the visual skeleton immediately, and an approval card always agrees with `status = "awaiting_approval"`.

The harm if it breaks: the user sees an infinite loading skeleton after a failed visual tool, a stuck approval card without matching run status on restart, or conflicting stop/send controls.

## When to use this

Run it before finishing a change to `frontend/src/lib/run.svelte.ts` or the run/approval lifecycle handlers in `frontend/src/App.svelte`.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-chat-run-ui/run.sh
```

Read **every** result with the `/statechart` skill by name. Do not copy statechart's commands or paths into this skill.

## What the check says

- `TerminalNotStreaming` — once `status` is `completed`, `failed`, `cancelled`, or `interrupted`, `streaming` is false.
- `TerminalClearsVisualPending` — settled runs leave `visualPending` false.
- `TerminalClearsApproval` — `completed`, `failed`, and `cancelled` runs clear `approval`.
- `VisualFailureClearsPending` — `tool.failed` or `tool.denied` after a visual tool leaves `visualPending` false.
- `ApprovalCardHasAwaitingStatus` — whenever an approval card is shown (`hasApproval`), `status` is `awaiting_approval`.
- `NoDeadlock` — every active state can settle.

## Telling a real bug from a modeling error

Read each step in the code's words, then open the matching code:

- "app hydrates pending approval on mount" → `App.svelte` `onMount` (`listPendingApprovals`)
- "user starts or continues a run" → `ChatRun.begin()`
- "startRun rejects at send gate" → `App.svelte` `send()` `catch` block
- "run.* / tool.* arrives" → `ChatRun.apply(event)` in `frontend/src/lib/run.svelte.ts`
- "user clicks approval decision" → `App.svelte` `resolveApproval()` calling `run.clearApproval()`
- "snapshot restores active run" → `ChatRun.restore(snapshot)`

If a step cannot happen in the code, fix the model; if every step can happen, it is a product bug.

## Bounds and assumptions

- Models one active `ChatRun` instance (`status`, `streaming`, `cancelling`, `visualPending`, `hasApproval`, and `lastVisualEvent`).
- Monotonic `seq` deduplication (`event.seq <= this.seq`) is assumed to hold and is not modeled as out-of-order replay.
- Not modeled: multiple conversations, sidebar badges, `sourcesByRun`, or `artifactRejection` text.

## Evidence that this check can fail

On scratch variants of the model (never committed):

| Broken variant (what it mirrors) | Invariant that failed |
|---|---|
| `EventTerminal` leaves `streaming` and `hasApproval` unchanged | `TerminalNotStreaming`, `TerminalClearsApproval` |
| Faithful model of current `App.svelte` `onMount` pending-approval hydration | `ApprovalCardHasAwaitingStatus` |
| Faithful model of current `ChatRun.apply` for `tool.failed` / `tool.denied` | `VisualFailureClearsPending` |

## Coverage record

Confirmed against commit `81f9475`:

- `frontend/src/lib/run.svelte.ts` — `ChatRun.begin`, `ChatRun.restore`, `ChatRun.apply`, `ChatRun.clearApproval`
- `frontend/src/App.svelte` — `onMount` (`listPendingApprovals`), `send`, `resolveApproval`, `applyEvent`, `continueRun`

Move `81f9475` forward **only** after confirming the model describes the updated code. Use `/maintain-formal-verification-skill` if changes landed without running this check.

## Product findings on current code (at `81f9475`)

1. **`ApprovalCardHasAwaitingStatus` fails** (1 step): `App.svelte` `onMount` sets `run.approval = pending[0]` without setting `run.status = 'awaiting_approval'`.
2. **`VisualFailureClearsPending` fails** (4 steps): after `tool.proposed` sets `visualPending = true`, a `tool.failed` (or `tool.denied`) event leaves `visualPending = true` until run completion.
