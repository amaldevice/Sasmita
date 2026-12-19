---
name: verify-websearch-chain
description: Check websearch provider health state transitions, cooldown expiry, and refresh health-preservation invariants. Use when changing internal/websearch/chain_state.go, internal/websearch/websearch.go, or internal/appsvc/websearch.go.
---

# Verify websearch chain

## The promise, in plain words

Only a `ready` provider is ever called by a search, failure transitions only leave `ready`, an expired cooldown returns to the config-derived base state (`disabled`, `no_key`, or `ready`), and refreshing with `HealthPolicyPreserve` keeps failure state when identity is unchanged while dropping stale failure state when `enabled` changes or the resolved key rotates.

The harm if it breaks: disabled or keyless providers are called, a rotated API key stays stuck in `disabled_for_session`, or an expired cooldown silently resets a keyless provider back to `ready`.

## When to use this

Run it before finishing a change to `internal/websearch/chain_state.go`, `internal/websearch/websearch.go`, or `internal/appsvc/websearch.go`.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-websearch-chain/run.sh
```

Read **every** result with the `/statechart` skill by name. Do not copy statechart's commands or paths into this skill.

## What the check says

- `CallOnlyStartedWhenReady` — a search attempt only starts from `state = "ready"`.
- `CooldownFlagMatchesState` — `cooldownActive` is true if and only if `state = "cooling_down"`.
- `DisabledNeverReadyOrCooling` — when `enabled = FALSE`, the provider state is always `disabled`.
- `NoKeyNeverReadyOrCooling` — when `enabled = TRUE` and `hasKey = FALSE`, the provider state is always `no_key`.
- `NoIllegalEvent` — every mutation stays within `legalProviderTransitions`.
- `NoDeadlock` — every reachable state has an enabled next step.

## Telling a real bug from a modeling error

- "Search starts call on ready provider" → `Chain.Search` / `stateLocked` in `internal/websearch/chain_state.go`
- "auth/config error disables provider for session" / "quota/transient/network error starts cooldown" → `applyError`, `eventForError`, `transitionLocked` in `internal/websearch/chain_state.go`
- "cooldown expires" → lazy expiry in `stateLocked` in `internal/websearch/chain_state.go`
- "refresh preserves failure health" / "toggles enabled flag" / "rotates resolved key" → `WebSearchService.RefreshWithPolicy` in `internal/appsvc/websearch.go` and `NewWithHealth` / `ResetProviderHealth` in `internal/websearch/chain_state.go`
- "ResetProviderHealth / ResetSessionHealth clears failure state" → `resetProviderHealthLocked` in `internal/websearch/chain_state.go`

If a reported step cannot happen in the code, fix the model; if every step can happen, it is a product bug.

## Bounds and assumptions

- Single provider requiring an API key (`NeedsKey() = true`), modeling `appsvc.RefreshWithPolicy`'s identity check and key-digest rotation reset.
- Direct callers of `websearch.NewWithHealth` with `HealthPolicyPreserve` and a changed `enabled` flag must omit `prior[id]` (as `appsvc.RefreshWithPolicy` does); `NewWithHealth` itself trusts `prior` for `cooling_down` and `disabled_for_session`.
- Cooldown durations (30s, 1m, 15m, `RetryAfter`) are abstracted to a boolean `cooldownActive`.
- Not modeled: multi-provider fallback ordering, result deduplication, `Test()` creating a throwaway chain, or `ChainHash` approval-grant invalidation (covered by `verify-approval-binding`).

## Coverage and sync commit

- `internal/websearch/chain_state.go` (`ProviderState`, `legalProviderTransitions`, `stateLocked`, `transitionLocked`, `applyError`, `NewWithHealth`, `ResetProviderHealth`, `ResetSessionHealth`)
- `internal/appsvc/websearch.go` (`RefreshWithPolicy`)
- Last synced commit: `d29671d`

Move the sync commit forward only after confirming the model still describes these files at the new commit.
