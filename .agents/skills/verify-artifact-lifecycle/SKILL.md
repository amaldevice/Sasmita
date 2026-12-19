---
name: verify-artifact-lifecycle
description: Check live artifact slot caps, watchdog freeze-before-reload ordering, and backend status guard invariants across frontend slot allocation and Go artifact/watchdog services. Use when changing frontend/src/lib/artifactLifecycle.ts, frontend/src/lib/ArtifactLifecycle.svelte, internal/watchdog/watchdog.go, internal/artifacts/edit.go, or internal/artifacts/artifacts.go.
---

# Verify artifact lifecycle

## The promise, in plain words

Live inline artifacts never exceed the slot caps (`MAX_LIVE = 2`, `MAX_WEBGL = 1`), a frozen or windowed artifact is never allocated a live slot, a model edit or rewrite never clears a watchdog freeze, and the watchdog never reloads the renderer without first marking a live offender as `froze_view`.

The harm if it breaks: too many live iframes or WebGL contexts stall or crash the webview, a model turn silently re-runs a hanging artifact the watchdog froze, or the UI reloads and loses state with no artifact marked as the cause.

## When to use this

Run it before finishing a change to any of the covered code below, and after a merge that touched it.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-artifact-lifecycle/run.sh
```

Read **every** result with the `/statechart` skill by name. Do not copy statechart's commands or paths into this skill.

## What the check says

- `LiveWithinCap` — the allocated live slot count never exceeds `MaxLive` (`2`).
- `WebGLWithinCap` — the allocated live WebGL slot count never exceeds `MaxWebGL` (`1`).
- `FrozenNeverLive` — a block in `frozen` state is never allocated a live slot.
- `FrozenMatchesBackend` — frontend `frozen` agrees with backend `backendStatus = "froze_view"`.
- `WindowNeverLive` — a block open in an Untrusted window is never allocated a live inline slot.
- `ReloadedOnlyAfterMark` — the watchdog never reloads without first recording a live offender id.
- `NoDeadlock` — every reachable state has an enabled next step.

## Telling a real bug from a modeling error

Read each step in the code's words, then inspect the matching file:

- "user scrolls artifact offscreen" / "user scrolls artifact into view" → `reduce` (`SCROLL_AWAY` / `SCROLL_INTO_VIEW`) and `allocate` in `frontend/src/lib/artifactLifecycle.ts`
- "user clicks Run to recover frozen artifact" → `USER_RUN` in `frontend/src/lib/artifactLifecycle.ts` and `Service.Recover` in `internal/artifacts/edit.go`
- "model edits artifact" → `MODEL_EDIT` in `frontend/src/lib/artifactLifecycle.ts` and `Service.Edit` / `Rewrite` / `applyRevision` in `internal/artifacts/edit.go`
- "user opens/closes artifact in Untrusted window" → `OPEN_WINDOW` / `CLOSE_WINDOW` in `frontend/src/lib/artifactLifecycle.ts`
- "watchdog marks live artifact froze_view and reloads" / "sees no live artifact and skips reload" → `Detector.escalate` in `internal/watchdog/watchdog.go` and `Service.MarkFroze` in `internal/artifacts/edit.go`
- "conversation reloads" → `RELOAD_CONVERSATION` in `frontend/src/lib/artifactLifecycle.ts`

If a reported step cannot happen in the code, fix the model; if every step can happen, it is a product bug. Do not weaken the invariants to make the check pass.

## Bounds and assumptions

- Three artifacts: `1` (non-WebGL), `2` and `3` (WebGL), with `MaxLive = 2` and `MaxWebGL = 1`.
- `version` is bounded to `1..2` (enough to exercise a model revision after freeze without unbounded state growth).
- `PickLive` models `allocate()`'s eligibility filter and caps deterministically using priority `expanded > userRun > id`.
- `WatchdogFreeze` models marking the live offender and reloading atomically; partial failures (where `MarkFroze` succeeds and `Reload` returns an error) are handled by `Detector.escalate` returning early with `err`.
- Not modeled: iframe `src` rendering, `localStorage` state persistence, real Go/JS IPC latency between `reportLive` and `LiveArtifacts`, or streaming/interrupted phases.

## Coverage and sync commit

- `frontend/src/lib/artifactLifecycle.ts` (`allocate`, `reduce`)
- `frontend/src/lib/ArtifactLifecycle.svelte` (`liveIds`, `reportLive`)
- `internal/watchdog/watchdog.go` (`Detector.escalate`)
- `internal/artifacts/edit.go` (`Service.MarkFroze`, `Service.Recover`, `applyRevision`)
- `internal/artifacts/artifacts.go` (`Status.CanTransitionTo`)
- Last synced commit: `d29671d`

Move the sync commit forward only after confirming the model still describes these files at the new commit.
