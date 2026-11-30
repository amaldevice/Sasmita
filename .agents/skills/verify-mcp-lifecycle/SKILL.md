---
name: verify-mcp-lifecycle
description: Check MCP server status derivation, session connection, semaphore waiting, idle reaping, and disable/close invariants. Use when changing internal/mcp/manager.go or internal/domain/mcp.go.
---

# Verify MCP lifecycle

## The promise, in plain words

A disabled MCP server never executes a tool call, `Test` never leaves a permanent session behind, closing the manager terminates every session, and a disabled server never reports `error` status in Settings. Disabling or removing a server clears a stale error, and an idle session is never reaped while a call is queued or in flight.

The harm if it breaks: disabled tools could execute, orphaned child processes could leak, or Settings shows a disabled server as broken (`error`) when it was disabled after a failed test.

## When to use this

Run it before finishing a change to `internal/mcp/manager.go` or `internal/domain/mcp.go`, and after a merge that touched them.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-mcp-lifecycle/run.sh
```

Read **every** result with the `/statechart` skill by name. Do not copy statechart's commands or paths into this skill.

## What the check says

- `DisabledNeverExecutes` — a tool call that was queued before `Disable` cannot finish executing after the server is disabled.
- `ClosedHasNoSessions` — once `Manager.Close` runs, no live session remains.
- `DisabledNotShownAsError` — a disabled server never surfaces `MCPStatusError` in `Manager.List`.
- `NoReapWhileWaiting` — a session is never reaped while a call is queued on `conn.sem` or already executing.
- `NoStaleErrorResurrection` — a recordable error is cleared by `Disable`, `Remove` and `Close`, and a `Test` that was in flight during one of them cannot resurrect it.
- `NoDeadlock` — every non-closed state can continue or shut down cleanly (TLC's implicit deadlock check, kept satisfiable by the `Done` self-loop).

## Telling a real bug from a modeling error

Read each step in the code's words, then inspect `internal/mcp/manager.go`:

- "test starts (captures generation)" / "fresh test succeeds and clears error" / "test fails; stale results are discarded" → `Manager.Test`, `commitTest` and `serverRuntime.gen`
- "user disables server and clears error" → `Manager.Disable` clearing `rt.err` and bumping `gen`
- "user removes server" → `Manager.Remove`
- "tool call connects and waits on semaphore" → `Manager.CallTool` / `ensureConnection` (`canStartCall`, `conn.sem <- struct{}{}`)
- "tool call rechecks session and runs" → `Manager.CallTool` checking `rt.gen`, `rt.conn == conn` and the draining/disabled states after acquiring `conn.sem`
- "idle reaper closes an unused session" → `Manager.reapIdle` requiring `waiters == 0` and `inFlight == 0`
- "app exits and closes MCP manager" → `Manager.Close`

If a step cannot happen in the code, fix the model; if every step can happen, it is a product bug.

## Bounds and assumptions

- Single MCP server with explicit `state`, a bounded monotonic `gen` (`0..3`), and a single semaphore-waiting call (`waitingCalls`, `inFlight \in 0..1`).
- `Test` is split into start and commit so a concurrent `Disable`/`Enable`/`Remove`/`Close` can invalidate it; the result is still returned to the caller but not stored.
- `Disable`/`Remove`/`Close` abstract the bounded drain as failing queued and in-flight calls immediately.
- Not modeled: HTTP vs STDIO transport differences, Keychain reads, or tool schema cache replacement.

## Evidence that this check can fail

On scratch variants of the model (never committed):

| Broken variant (what it mirrors) | Invariant that failed |
|---|---|
| `CallTool` skips rechecking `m.sessions[id] == conn` after acquiring `conn.sem` | `DisabledNeverExecutes` |
| `Disable` leaves the recorded error and `TestFail` commits while disabled (the pre-#124 code) | `DisabledNotShownAsError` |
| `reapIdle` ignores `waiters`/`inFlight` and closes a session while a call waits | `NoReapWhileWaiting` |
| `TestFail` ignores the captured generation and commits after `Disable` | `NoStaleErrorResurrection` |

## Coverage record

The model was updated for ticket #124 and now describes the fixed manager:

- `internal/mcp/manager.go` — `Test`/`commitTest`, `Enable`, `Disable`, `Remove`, `List`, `CallTool`/`ensureConnection`, `Close`, `reapIdle`, `closeConnection`
- `internal/mcp/lifecycle.go` — `serverState`/`sessionState`, `legalTransitions`, `deriveStatus`, `canStartCall`
- `internal/domain/mcp.go` — `MCPStatusDisabled`, `MCPStatusEnabled`, `MCPStatusConnected`, `MCPStatusError`

The previous baseline was confirmed against commit `81f9475`. Move the pin forward **only** after the orchestrator re-runs this check against the merged #124 code. Use `/maintain-formal-verification-skill` if changes landed without running this check.

## Product status

Ticket #124 fixed the stale-error and idle-race paths: `Disable`/`Remove` clear the recorded error, `Test` commits only while its captured generation is current, and `reapIdle` refuses to close a session with queued or in-flight calls. The named invariants above are expected to hold on the updated model.
