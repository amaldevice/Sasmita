---
name: verify-mcp-lifecycle
description: Check MCP server status derivation, session connection, semaphore waiting, idle reaping, and disable/close invariants. Use when changing internal/mcp/manager.go or internal/domain/mcp.go.
---

# Verify MCP lifecycle

## The promise, in plain words

A disabled MCP server never executes a tool call, `Test` never leaves a permanent session behind, closing the manager terminates every session, and a disabled server never reports `error` status in Settings.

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
- `NoDeadlock` — every non-closed state can continue or shut down cleanly.

## Telling a real bug from a modeling error

Read each step in the code's words, then inspect `internal/mcp/manager.go`:

- "test succeeds" / "test fails and records error" → `Manager.Test` and `failedTest`
- "user enables server" → `Manager.Enable`
- "user disables server" → `Manager.Disable`
- "tool call connects and waits on semaphore" → `Manager.CallTool` (`server.Enabled`, `connect`, `conn.sem <- struct{}{}`)
- "tool call checks session and runs" → `Manager.CallTool` checking `current := m.sessions[serverID]; current == conn`
- "idle reaper closes session" → `Manager.reapIdle` calling `closeSession`
- "app exits and closes MCP manager" → `Manager.Close`

If a step cannot happen in the code, fix the model; if every step can happen, it is a product bug.

## Bounds and assumptions

- Single MCP server (`enabled`, `hasSession`, `hasError`) and single in-flight semaphore-waiting call (`waitingCalls \in 0..1`).
- `Test` is modeled atomically because its session is local to `Test` (`defer conn.session.Close()`) and never enters `m.sessions`.
- Not modeled: HTTP vs STDIO transport differences, Keychain reads, or tool schema cache replacement.

## Evidence that this check can fail

On scratch variants of the model (never committed):

| Broken variant (what it mirrors) | Invariant that failed |
|---|---|
| `CallTool` skips rechecking `m.sessions[id] == conn` after acquiring `conn.sem` | `DisabledNeverExecutes` |
| Faithful model of current `Test` + `Disable` (`m.errors` not cleared on `Disable`, `TestFail` allowed while disabled) | `DisabledNotShownAsError` |

## Coverage record

Confirmed against commit `81f9475`:

- `internal/mcp/manager.go` — `Test`, `failedTest`, `Enable`, `Disable`, `List`, `CallTool`, `Close`, `closeSession`, `reapIdle`
- `internal/domain/mcp.go` — `MCPStatusDisabled`, `MCPStatusEnabled`, `MCPStatusConnected`, `MCPStatusError`

Move `81f9475` forward **only** after confirming the model describes the updated code. Use `/maintain-formal-verification-skill` if changes landed without running this check.

## Product findings on current code (at `81f9475`)

1. **`DisabledNotShownAsError` fails** (1 step): `Manager.Test` records `m.errors[id]` even when the server is disabled (and `Manager.Disable` never deletes `m.errors[id]`), so `Manager.List` returns `status = "error"` for a disabled server.
