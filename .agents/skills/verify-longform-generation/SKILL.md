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
- `NoDeadlock` — every non-terminal state can progress or terminate cleanly.

## Telling a real bug from a modeling error

Read each step of the reported path in the code's own words, then open the matching function:

- "user approves outline" → `Service.ApproveOutline`
- "drafter starts section" / "drafter commits section" / "all sections finished" → `Service.executeGeneration`
- "user pauses generation" → `Service.PauseGeneration` and `resetDraftingSection`
- "user cancels generation" → `Service.CancelGeneration`
- "user resumes generation" → `Service.ResumeGeneration` and `beginGenerationRun`
- "app restarts and recovers stale run" → `Service.RecoverStaleRuns`
- "abandoned goroutine sees interrupted status" → `executeGeneration` checking `live.Status != domain.RunRunning`
- "writer approves section" / "writer revises section" → `ApproveSection`, `RegenerateSection`, `RewriteSelection`, `ContinueSection`

If a step in the path cannot happen in the code, fix the model or config. If every step can happen, it is a bug in the product code: report it, do not weaken the property.

## Bounds and assumptions

- Bounded to 2 sections (`Sections = {1, 2}`) to keep the state graph small and readable.
- Models section states (`queued`, `drafting`, `done`, `approved`), task statuses, `OutlineApproved`, and one stale goroutine slot (`stale_goroutine`).
- Not modeled: token budget exhaustion (`BudgetTokens`), `continuitySummary` text, SQLite transaction errors, or individual artifact version numbers.

## Evidence that this check can fail

On scratch variants of the model (never committed):

| Broken variant (what it mirrors) | Invariant that failed |
|---|---|
| `CompleteTask` fires without checking all sections are `done` or `approved` | `CompletedAllFinished` |
| Faithful model of current `PauseGeneration` + `ResumeGeneration` (no `OutlineApproved` check) | `DraftingNeedsApprovedOutline` |
| Faithful model of current `CancelGeneration` (no `resetDraftingSection`) | `CancelledHasNoDraftingSection` |

## Coverage record

Confirmed against commit `81f9475`:

- `internal/domain/generation.go` — `GenerationStatus`, `SectionState`, `GenerationTask`, `ReportSection`
- `internal/appsvc/generation.go` — `ApproveOutline`, `ResumeGeneration`, `PauseGeneration`, `CancelGeneration`, `beginGenerationRun`, `executeGeneration`, `failGeneration`, `resetDraftingSection`
- `internal/appsvc/generation_edit.go` — `editableSection`, `ApproveSection`, `RegenerateSection`, `RewriteSelection`, `ContinueSection`
- `internal/appsvc/run.go` — `RecoverStaleRuns`
- `internal/persistence/repositories/generation.go` — `UpdateGenerationSection`, `UpdateGenerationTask`

Move `81f9475` forward **only** after confirming the model describes the updated code. Use `/maintain-formal-verification-skill` if changes landed without running this check.

## Product findings on current code (at `81f9475`)

1. **`DraftingNeedsApprovedOutline` fails** (2 steps): `awaiting_outline` → `PauseGeneration` (allowed on `awaiting_outline`) → `ResumeGeneration` (only checks `task.Status`, not `task.OutlineApproved`) moves the task into `drafting` with `OutlineApproved == false`.
2. **`CancelledHasNoDraftingSection` fails** (3 steps): `ApproveOutline` → `executeGeneration` sets section `drafting` → `CancelGeneration` sets `GenerationCancelled` without calling `resetDraftingSection`.
