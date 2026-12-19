---
name: verify-longform-generation
description: Check long-form report task and section lifecycle invariants (outline approval, crash recovery, pause, cancel, resume, and section editing). Use when changing internal/appsvc/generation.go, generation_edit.go, RecoverStaleRuns, internal/domain/generation.go, or internal/persistence/repositories/generation.go.
---

# Verify long-form generation

## The promise, in plain words

A long-form report never drafts sections without an approved outline, never completes with unfinished sections, never leaves an active run or a `drafting` section dangling after pause/cancel/failure, and never lets a crash-recovered goroutine overwrite a queued section.

The harm if it breaks: a user can pay tokens to draft an unapproved outline, lose or corrupt section states across pause/cancel/restart, or see a completed report missing sections.

## When to use this

Run it before finishing a change to any of the covered code below, and after a merge that touched it.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-longform-generation/run.sh
```

Read **every** result with the `/statechart` skill by name. It shows each broken rule as its shortest path in the operator's words and draws the state chart when the model passes. Do not copy statechart's commands or paths into this skill.

## What the check says

- `DraftingNeedsApprovedOutline` — a task cannot be `drafting` (nor have a `drafting` section) unless `OutlineApproved` is true.
- `CompletedAllFinished` — a `completed` task has every section in `done` or `approved`.
- `NoActiveRunWhenSettled` — a `paused`, `completed`, `cancelled`, or `failed` task never has a live `running` drafter.
- `CancelledHasNoDraftingSection` — a `cancelled` task leaves no section stuck in `drafting`.
- `NoDraftingSectionWithoutRun` — an in-flight section only exists while a live run can finish it.
- `NoDeadlock` — every non-terminal state can progress or terminate cleanly.

## Telling a real bug from a modeling error

Read each step of the reported path in the code's own words, then open the matching function:

- "user approves outline" → `Service.ApproveOutline`
- "drafter starts section" / "drafter commits section" / "all sections finished" → `Service.executeGeneration`
- "user pauses generation" → `Service.PauseGeneration` and `Store.SettleGenerationTask`
- "user cancels generation" → `Service.CancelGeneration` and `Store.SettleGenerationTask`
- "user resumes generation" → `Service.ResumeGeneration`, `Store.ResumeGenerationRun` and `beginGenerationRun`
- "app restarts and recovers stale run" → `Service.RecoverStaleRuns`
- "abandoned goroutine sees interrupted status" → `executeGeneration` checking `live.Status != domain.RunRunning`
- "abandoned goroutine sees settled task" → `executeGeneration` checking the reloaded task status and current run ID
- "writer approves section" / "writer revises section" → `ApproveSection`, `RegenerateSection`, `RewriteSelection`, `ContinueSection`

If a step in the path cannot happen in the code, fix the model or config. If every step can happen, it is a bug in the product code: report it, do not weaken the property.

## Bounds and assumptions

- Bounded to 2 sections (`Sections = {1, 2}`) to keep the state graph small and readable.
- Models section states (`queued`, `drafting`, `done`, `approved`), task statuses, `OutlineApproved`, and one stale goroutine slot (`stale_goroutine`).
- Task and section transitions follow the explicit `legalTransitions` tables in `internal/domain/generation.go`, guarded at the repository boundary. Pause/cancel/fail/recovery settle status and section resets in one durable write; resume requires an approved outline and persists its reset.
- Not modeled: token budget exhaustion (`BudgetTokens`), `continuitySummary` text, SQLite transaction errors, or individual artifact version numbers.

## Coverage and sync commit

- `internal/appsvc/generation.go`
- `internal/appsvc/generation_edit.go`
- `internal/domain/generation.go`
- `internal/persistence/repositories/generation.go`
- Last synced commit: `dba7eae`
