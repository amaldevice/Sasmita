---
name: verify-chat-run-ui
description: Check frontend ChatRun UI state invariants (streaming, cancelling, visualPending skeleton, approval card hydration, and terminal cleanup). Use when changing frontend/src/lib/runState.ts, frontend/src/lib/run.svelte.ts, frontend/src/App.svelte run/approval handlers, or frontend/src/lib/Activity.svelte.
---

# Verify ChatRun UI

## The promise, in plain words

A single reducer (`reduceRun` in `frontend/src/lib/runState.ts`) owns every ChatRun transition. A settled run never stays `streaming`, never leaves the visual skeleton or an approval card hanging on screen, a failed or denied visual tool clears the skeleton immediately, and an approval card always agrees with `status = "awaiting_approval"`.

The harm if it breaks: the user sees an infinite loading skeleton after a failed visual tool, a stuck approval card without matching run status on restart, or conflicting stop/send controls.

## When to use this

Run it before finishing a change to `frontend/src/lib/runState.ts`, `frontend/src/lib/run.svelte.ts`, or the run/approval lifecycle handlers in `frontend/src/App.svelte`.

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
- `NoDeadlock` — a settled run may stand still and an idle run can begin, but every active run keeps a live surface so a terminal action is always available.

## Telling a real bug from a modeling error

The TLA actions are named after the `RunUIAction` variants. Read each step in the code's words, then open the matching reducer branch:

- `HydratePendingApproval` → `App.svelte` `onMount` (`listPendingApprovals`) dispatching `hydrateApproval`
- `Begin` → `send()` / `continueRun()` dispatching `begin`
- `SendCatchError` → `App.svelte` `send()` `catch` dispatching `sendFailed`
- `Event*` → `reduceRun(state, { type: 'event', event })` (`event.seq` dedupe is assumed)
- `ResolveApprovalOptimistic` / `ApprovalResolveFailed` → `App.svelte` `resolveApproval()`
- `RestoreActive` / `RestoreSettled` → `App.svelte` `sasmita:restore-run` listener dispatching `restore`

If a step cannot happen in the code, fix the model; if every step can happen, it is a product bug.

## Bounds and assumptions

- Models one active `ChatRun` instance (`status`, `streaming`, `cancelling`, `visualPending`, `hasApproval`, and `lastVisualEvent`).
- `streaming` is the observable getter (`liveStream && isActiveStatus(status)`) and `cancelling` is `status = "cancelling"`; they are modeled directly rather than as independent booleans.
- Monotonic `seq` deduplication (`event.seq <= state.seq`) is assumed to hold and is not modeled as out-of-order replay.
- Not modeled: multiple conversations, sidebar badges, `sourcesByRun`, or the exact `artifactRejection` text.

## Evidence that this check can fail

On scratch variants of the model (never committed):

| Broken variant (what it mirrors) | Invariant that failed |
|---|---|
| `EventTerminal` leaves `streaming` and `hasApproval` unchanged | `TerminalNotStreaming`, `TerminalClearsApproval` |
| Hydration sets a card without `status = "awaiting_approval"` | `ApprovalCardHasAwaitingStatus` |
| A visual tool's `failed` / `denied` result leaves `visualPending` true | `VisualFailureClearsPending` |
| `RestoreActive` forces `streaming = FALSE` | `NoDeadlock` |

## Coverage record

Confirmed against the ticket #123 reducer seam:

- `frontend/src/lib/runState.ts` — `reduceRun`, `reduceEvent`, `settle`, `visualResult`
- `frontend/src/lib/run.svelte.ts` — `ChatRun` as the sole `$state` owner and its dispatch wrappers
- `frontend/src/App.svelte` — `onMount` hydration and `sasmita:restore-run`, `send`, `resolveApproval`, `applyEvent`, `continueRun`

Move this marker forward only after confirming the model describes the updated code. Use `/maintain-formal-verification-skill` if changes landed without running this check.

## Findings fixed by #123

1. `ApprovalCardHasAwaitingStatus` — hydration now dispatches `hydrateApproval`, which sets the card and `awaiting_approval` together.
2. `VisualFailureClearsPending` — every visual-tool result (`executed`, `artifact`, `failed`, `denied`) closes the skeleton through `visualResult`.
3. `restore()` no longer force-clears `streaming`: active snapshots stay live, settled snapshots clear stale approval and skeleton artifacts.
