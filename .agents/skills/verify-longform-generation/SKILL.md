---
name: verify-longform-generation
description: Check long-form report task and section lifecycle invariants (outline approval, crash recovery, pause, cancel, resume, section editing, and per-run ownership). Use when changing internal/appsvc/generation.go, generation_edit.go, RecoverStaleRuns, internal/domain/generation.go, or internal/persistence/repositories/generation.go.
---

# Verify long-form generation

## The promise, in plain words

A long-form report never drafts sections without an approved outline, never completes with unfinished sections, never leaves an active run or a `drafting` section dangling after pause/cancel/failure, and never lets a crash-recovered goroutine overwrite a queued section. Only the run that currently owns the task may write to it: a stale run that was paused and superseded by a resume stops as `cancelled` without resetting the successor's sections or failing the successor's task (#271). Deleting a report that is drafting cancels its run: every run exit goes through one finish funnel that writes a final run status and closes the stream, so no exited run is ever left without a final row (#272). Every export versions the same stable artifact: once the first export installs its marker, no section commit can erase it, even when the export lands mid-draft (#273).

The harm if it breaks: a user can pay tokens to draft an unapproved outline, lose or corrupt section states across pause/cancel/restart, see a completed report missing sections, or pause-and-resume quickly and watch the report fail because the old run reset the new run's work.

## When to use this

Run it before finishing a change to any of the covered code below, and after a merge that touched it.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-longform-generation/run.sh
```

Read **every** result with the `/statechart` skill by name. It shows each broken rule as its shortest path in the operator's words and draws the state chart when the model passes. Do not copy statechart's commands or paths into this skill.

Mutation checks for the two #271 owner guards live in `scripts/verify-formal-mutations.sh` (the LongformGeneration entries): deleting the `OWNER-GUARD-RESET` line must break `NoForeignReset`, and deleting `OWNER-GUARD-FAIL` must break `NoForeignFail`. The #272 entry (marked `#272` at the end of the same script) removes the `EXIT-FUNNEL-STOPWHEN` terminal row and must break `NoLeakedRunRow`. The #273 entry replaces the `COMMIT-APPEND-MARKER` assignment with the run's snapshot copy (the pre-#273 absolute write-back) and must break `ExportMarkerStable`.

## What the check says

- `DraftingNeedsApprovedOutline` — a task cannot be `drafting` (nor have a `drafting` section) unless `OutlineApproved` is true.
- `CompletedAllFinished` — a `completed` task has every section in `done` or `approved`.
- `NoActiveRunWhenSettled` — a `paused`, `completed`, `cancelled`, or `failed` task never leaves its owner run live and unstopped (see the translation table below).
- `CancelledHasNoDraftingSection` — a `cancelled` task leaves no section stuck in `drafting`.
- `NoDraftingSectionWithoutRun` — an in-flight section only exists while its owner run is in (or just after) its provider turn (see the translation table below).
- `NoForeignReset` — a run never returns another run's drafting section to `queued` (#271, bug 3).
- `NoForeignFail` — a run never settles another run's task to `failed` (#271, bug 4).
- `NoLeakedRunRow` — every run that has exited (`pc = "exit"`) has a final durable row status (`terminal`, or `interrupted` from recovery) (#272, bug 5). A run still in its loop/provider legitimately has row `running`; the invariant only bites once it has exited.
- `ExportMarkerStable` — once the first export has happened (`exported`), the export marker is present in the stored artifact list (`marker`) in every later state (#273, bug 8). A section commit appends to the stored list, so it can never erase the marker.
- `NoDeadlock` — every non-terminal state can progress or terminate cleanly.

### Invariant translations for #271 (F4)

The pre-#271 model had one scalar `runState`, so two invariants were stated against a single run. They are translated to the owner run, not weakened:

| Invariant | Old version (single run) | New version (per run) | Reason |
|---|---|---|---|
| `NoActiveRunWhenSettled` | settled task ⇒ `runState /= "running"`. The old `Pause` was one atomic step that also set `runState = "none"`, hiding the real two-step settle-then-cancel. | settled task ⇒ owner (`curRun`) is exited, `interrupted` by recovery, its context already cancelled, or its cancellation is owed (`cancelOwed`). | In the code, `PauseGeneration`/`CancelGeneration` settle durably first and cancel the context second; between the steps the old goroutine is still physically running but already unable to write. The new form says exactly that the owner is never left live *and* unstopped: the stop is either delivered, owed, or done. |
| `NoDraftingSectionWithoutRun` | a `drafting` section ⇒ `runState = "running"`. | a `drafting` section ⇒ `curRun` is in its provider turn or just after it (`pc \in {"provider", "afterProvider"}`), its row is `running`, and every drafting section's `draftingBy` is `curRun`. | With several runs, "a run is running" is meaningless; the section must belong to the current owner, and the owner is between `BeginSection` and its commit/reset/fail decision — including the moment the provider has returned but the section is not committed yet. |

All other pre-#271 invariants keep their exact old statements.

## Telling a real bug from a modeling error

Read each step of the reported path in the code's own words, then open the matching function:

- "user approves outline" → `Service.ApproveOutline`
- "drafter starts section" → `executeGeneration` committing `SectionDrafting` via `Store.BeginGenerationSection`
- "provider finishes turn" → the `provider.Stream` call returning in `executeGeneration` (not a write)
- "drafter commits section" → `Store.CommitFinishedSection`
- "drafter returns in-flight section to queued" → `Store.ResetDraftingSectionsForRun` on the ctx-cancelled paths
- "drafter fails the task" → `failGeneration` → `Store.SettleGenerationTask(..., run.ID, ...)`
- "all sections finished" → `Store.CompleteGenerationTaskForRun`
- "user pauses generation (settle recorded)" → `Service.PauseGeneration` step 1 (`SettleGenerationTask`)
- "user cancels generation (settle recorded)" → `Service.CancelGeneration` step 1
- "pause/cancel delivers the context cancellation" → `PauseGeneration`/`CancelGeneration` step 2 (`runtime.Cancel`), or the cancel in `RecoverStaleRuns`
- "user resumes generation" → `Service.ResumeGeneration`, `Store.StartGenerationRunTx` and `beginGenerationRun`
- "app restarts and recovers stale run" → `Service.RecoverStaleRuns`
- "drafter sees settled task and stops" → `executeGeneration`'s loop-top `task.Status != drafting` check
- "drafter stops without writing" → the guarded writes rejecting, then `failGeneration` classifying the run `cancelled`
- "superseded drafter abandons its turn" → `executeGeneration`'s live-task check (`CurrentRunID != run.ID`), exiting through `finishGenerationRun`
- "user deletes the report (task removed)" → `Service.DeleteGenerationTask` → `Store.DeleteGenerationTaskWithRun` (one transaction: read `current_run_id`, delete sections and task)
- "delete delivers the context cancellation" → `Service.DeleteGenerationTask` step 2 (`runtime.Cancel` of the run read in step 1), modeled by `CancelContext` for the owed run
- "drafter stops after its task was deleted" → `executeGeneration`'s post-provider live checks / `failGeneration` on `ErrNotFound`, both exiting through `finishGenerationRun` as `cancelled`
- "writer approves section" / "writer revises section" → `ApproveSection`, `RegenerateSection`, `RewriteSelection`, `ContinueSection`. Since #276 each edit/approval carries the section revision it read and is rejected with `ErrSectionConflict` if the revision moved; a rejected edit never changes `secState` and never writes the section, so the model's `ApproveSection`/`ReviseSection` steps (state-only, no revision) still match the committed path. The conflict check itself is not modeled (single-row transaction; covered by Go tests against real SQLite).
- "user exports the report for the first time" → `ExportReport` → `Store.InstallExportMarkerIfAbsent` (marker installed in one transaction), modeled by `ExportFirst`
- "drafter commits section (export progress)" → `Store.CommitFinishedSection` appending the section's artifact ID and token delta to the stored task row; `snapshotHasMarker` is the run's loop-top snapshot of the stored list

If a step in the path cannot happen in the code, fix the model or config. If every step can happen, it is a bug in the product code: report it, do not weaken the property.

## Bounds and assumptions

- Bounded to 2 sections (`Sections = {1, 2}`), 3 runs (`Runs = {1, 2, 3}`), exactly 1 deletion (a deleted task cannot be deleted again, and its section rows become `gone`), and exactly 1 first-export marker install (`ExportFirst` latches `exported`; later exports only append versions and do not touch the marker, so they need no separate action); the green check reaches 253,968 states in about 10 seconds, well under the 60-second budget — no bound had to shrink for #273. Runs spawn in order (approval spawns run 1; each resume spawns the next), so permutations of run identities do not multiply the graph.
- The export snapshot is one scalar (`snapshotHasMarker`), captured at `BeginSection` (just after the loop-top task read in `executeGeneration`). Only the owner run can begin or commit a section, and its `pc` leaves `loop` until it commits, so no other run's snapshot can intervene between capture and commit — a per-run snapshot family would be equivalent here and only multiplies the graph.
- Per-run state: `pc` (execution position: `loop` → `provider` → `afterProvider` → `exit`), `ctxState` (`live`/`cancelled`), and `row` (durable run-row status), plus the owner's identity `curRun` and `draftingBy` per section. Provider outcomes are nondeterministic choices at `afterProvider` (commit, fail, or — when cancelled — reset): the model does not care what text or error the provider produced.
- Pause and Cancel are two actions (`PauseRecord`/`CancelRecord`, then `CancelContext` for the owed run), matching the code's settle-then-cancel order. Resume may land between them, which is the #271 race window.
- `foreignReset` latches only when a non-owner reset actually returns a drafting section to `queued`; `foreignFail` latches when a non-owner settles the task to `failed`. Both are unreachable while the owner guards are present.
- `AbandonRun` models the superseded goroutine retiring at the live-task check without writing to the task; since #272 its exit also writes the terminal row through the shared funnel (`TermRow`, keeping `interrupted`), which is what `NoLeakedRunRow` checks. The stream-half of the funnel (closing the Go channel exactly once) is covered by Go tests, not the model.
- Delete is two steps like Pause/Cancel: `DeleteTask` records the deletion (task `deleted`, sections `gone`, context cancellation owed to the owner), then `CancelContext` delivers it; the provider may still return in between, and the exits (`StopWhenSettled`/`LoopExit`/`AbandonRun`) then write the final row without touching the deleted task.
- Not modeled: section text, token counts and budget exhaustion (`BudgetTokens`), `continuitySummary` text, SQLite transaction errors (including a failed write of the final run status — startup recovery remains the safety net), individual artifact version numbers or export contents, two concurrent first exports racing to install the marker (closed by Go tests against real SQLite, since one `InstallExportMarkerIfAbsent` transaction admits exactly one winner), the loser's orphaned artifact on disk, the section revision counter and stale-edit conflicts (#276, closed by Go tests against real SQLite: a rejected edit leaves `secState` unchanged and records its tokens), or more than 3 runs / 1 deletion / 1 first-export install.

## Coverage and sync commit

- `internal/appsvc/generation.go`
- `internal/appsvc/generation_edit.go`
- `internal/domain/generation.go`
- `internal/persistence/repositories/generation.go`
- Last synced commit: `d127b46`

Note: the section revision counter and stale-edit conflict (#276) are not
modeled — a rejected edit leaves `secState` unchanged and records its tokens;
the conflict check is a single-row SQLite transaction, covered by Go tests.
The model's `ApproveSection`/`ReviseSection` steps stay state-only (no
revision).
