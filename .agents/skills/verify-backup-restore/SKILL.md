---
name: verify-backup-restore
description: Check live database handle state transitions, snapshot exclusion, and restore cleanup invariants in internal/backup. Use when changing internal/backup/handle.go, internal/backup/backup.go, or internal/backup/autosnapshot.go.
---

# Verify backup and restore

## The promise, in plain words

`Service.Snapshot` only runs while the live database handle is `open` (never during `restoring` or `swapping`), `Service.Restore` always closes the live handle before swapping files, every transition follows `legalHandleTransitions`, and a failed or completed restore leaves the handle cleanly `closed` or `open`. The file swap is journaled (`restore.journal.json` in the data directory, written atomically before the first rename): a crash at any step — including during startup recovery — settles at the next startup to exactly one generation, old if uncommitted and new if committed, and no empty database is opened while a recovery copy exists.

The harm if it breaks: a snapshot races a restore and archives inconsistent files or fails mid-flight, a file swap happens over a live SQLite handle, or the handle gets stuck in `restoring`/`swapping`.

## When to use this

Run it before finishing a change to `internal/backup/handle.go`, `internal/backup/backup.go`, or `internal/backup/autosnapshot.go`.

## How to run

From the repo root:

```sh
bash .agents/skills/verify-backup-restore/run.sh
```

Read **every** result with the `/statechart` skill by name. Do not copy statechart's commands or paths into this skill.

## What the check says

- `SnapshotOnlyWhenOpen` — no `Snapshot` is active while `handleState` is `restoring`, `swapping`, or `closed`.
- `NoLiveDBWhileSwapping` — `s.live` is `nil` during `swapping`.
- `RestoreOwnsSwap` — `swapping` is only entered by `Restore`.
- `ClosedHasNoLiveDB` — `s.live` is `nil` when `handleState = "closed"`.
- `OpenHasLiveDB` — `s.live` is non-nil when `handleState = "open"`.
- `NoIllegalTransition` — every state change matches `legalHandleTransitions` in `internal/backup/handle.go`.
- `SameGeneration` — once a swap settles, every live path is from one generation: all new, or all back to their initial state (a path absent at the start stays absent).
- `NoEmptyDatabase` — no database is opened over a missing live DB while its `.previous` copy still exists.
- `CommittedStaysNew` — after the journal commit, a settled swap is always the new generation.
- `RecoveryCopyKept` — while a swap is uncommitted and the new copy of an originally-present path is installed, its old `.previous` copy is still there to roll back to.
- `NoDeadlock` — every reachable state has an enabled next step.
- `RestoreEventuallySettles` (liveness) — every started `Restore` eventually returns `restorePhase` to `idle`.
- `SnapshotEventuallyEnds` (liveness) — every started `Snapshot` eventually releases the snapshot reservation.
- `RecoveryEventuallySettles` (liveness) — if a journal is on disk, it is eventually removed and the swap settles, provided crashes stop (the model bounds them; see Bounds).

## Status

All invariants and liveness properties pass after `handleState.beginSnapshot`, `endSnapshot`, and `tryBeginRestore` added mutual exclusion between `Snapshot` and `Restore` in `internal/backup/handle.go` and `internal/backup/backup.go` (regression-tested by `TestHandleSnapshotAndRestoreMutualExclusion`).

Since #269 a swap failure splits in two handle outcomes, matching `Restore` in `internal/backup/backup.go`: rollback succeeds → `swapping -> open` with a fresh handle over the previous generation (`RestoreSwapFailRolledBack`); rollback itself fails → `swapping -> closed` with no live handle (`RestoreSwapFailRollbackFailed`). No invariant changed wording (F4): the old `RestoreSwapFail` always settled `closed`, which the code no longer does when rollback succeeds.

Since #270 the model also carries the journaled file swap: one action per rename (`Aside`, `Install`), the journal write and commit rewrite as their own actions, per-path cleanup, in-process rollback steps, a `Crash` action (bounded, below) that resets the process to `closed` with files untouched, and stat-based startup recovery actions (`RecRollbackRemove`, `RecRollbackRestore`, `RecRollbackRemoveAbsent`, `RecCleanup`, `RecFinish`) that mirror `recoverAtStartup` in `internal/backup/backup.go`. All four file invariants and `RecoveryEventuallySettles` hold in the model (2,488 states) and in the Go crash-matrix tests (`internal/backup/restore_crash_test.go`). The no-journal variant that breaks `SameGeneration` and `NoEmptyDatabase` is saved with its counterexample in the #270 ticket notes (`270-tla/`), not shipped as a second spec.

## Telling a real bug from a modeling error

- "open live database handle" → `Service.openLive` in `internal/backup/backup.go`
- "external Close releases live handle" → `Service.Close` / `closeLive` in `internal/backup/backup.go`
- "Snapshot begins VACUUM INTO" / "finishes archive" → `Service.Snapshot` in `internal/backup/backup.go`
- "Restore begins validating archive" / "validation fails" / "closes live handle and begins file swap" / "swap fails" / "finishes swap and reopens" → `Service.Restore` in `internal/backup/backup.go`
- "write restore journal" / "mark journal committed" / "remove committed journal" → `Service.writeJournal` / `Service.removeJournal` in `internal/backup/backup.go`
- "move live path to .previous copy" / "install staged path" / "remove .previous copy" → `Service.swapAll` / cleanup loop in `Service.Restore`
- "process crashes" → process death between file actions; in-memory handle state resets to `closed`, files and journal keep their last completed state
- "recovery removes installed path" / "recovery restores .previous copy" / "recovery removes path absent before swap" / "recovery removes .previous copy" / "recovery removes journal" → `Service.recoverAtStartup` in `internal/backup/backup.go` (called by `Open` and `OpenWithAutoSnapshot` before `openLive`)

If a reported step cannot happen in the code, fix the model; if every step can happen, it is a real bug.

## Bounds and assumptions

- Single `Service` instance, one concurrent `Snapshot` and one `Restore` at a time.
- Models `Snapshot` being called with `s.DB()`. Passing a stale external `*sql.DB` pointer after `Close` is out of scope (but would similarly bypass `s.handle.current()` unless `HandleClosed` is rejected).
- `RestoreBeginSwap` guards against `~snapshotActive` only so TLC reports the earliest violation in `SnapshotOnlyWhenOpen`; the real code does not enforce that guard either.
- File-swap bounds (#270): 3 paths (`db`, `art`, `med`), 2 generations (`old`/`new`, plus `none` = absent), at most 2 crashes per behavior, and two initial variants (all paths present; `art` initially absent). A new restore may start only from the baseline generation, so two labels cover one baseline→archive swap (a rolled-back swap may be retried); a second restore over the new generation would need a third label and is covered by Go tests, not this model.
- The database path stands for the DB+WAL+SHM group swapped as one unit (one modeled rename per path). The individual sidecar renames and WAL-only survival are covered by Go tests in `internal/backup/restore_rollback_test.go`.
- Not modeled: `setAsideLeftovers`, which renames journal-less `.previous` copies left by older versions to `.kept-<time>` before the journal is written. It runs only while the live database exists and never deletes; the model starts without such copies. Covered by `TestRestoreKeepsLeftoverPreviousAndProceeds` and `TestRestoreRefusesUntilStartupRecoveryRan`.
- Not modeled: archive contents/checksums, the staged DB's validation and migration, journal corruption (startup refusal is covered by a Go test), `fsync` durability on real power loss (crash mode simulates process death, not hardware failure), legacy-marker migration in `paths.Ensure`, `OpenWithAutoSnapshot` pruning, or a second process touching the files.

## Coverage and sync commit

- `internal/backup/handle.go` (`HandleState`, `legalHandleTransitions`, `handleState`)
- `internal/backup/backup.go` (`openLive`, `closeLive`, `Close`, `Snapshot`, `Restore`, `writeJournal`, `removeJournal`, `recoverAtStartup`, `recoverPrevious`)
- `internal/backup/autosnapshot.go` (`OpenWithAutoSnapshot`)
- Last synced commit: `b63a857`

Move the sync commit forward only after confirming the model still describes these files at the new commit.
