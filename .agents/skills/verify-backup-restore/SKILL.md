---
name: verify-backup-restore
description: Check live database handle state transitions, snapshot exclusion, and restore cleanup invariants in internal/backup. Use when changing internal/backup/handle.go, internal/backup/backup.go, or internal/backup/autosnapshot.go.
---

# Verify backup and restore

## The promise, in plain words

`Service.Snapshot` only runs while the live database handle is `open` (never during `restoring` or `swapping`), `Service.Restore` always closes the live handle before swapping files, every transition follows `legalHandleTransitions`, and a failed or completed restore leaves the handle cleanly `closed` or `open`.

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
- `NoDeadlock` — every reachable state has an enabled next step.

## Known finding (current code at `d29671d`)

`SnapshotOnlyWhenOpen` currently **breaks** with a 3-step counterexample:

1. `OpenLive` (`closed` → `open[db]`)
2. `SnapshotStart` (`open[db]` → `open[db,snapshot]`)
3. `RestoreStartValidate` (`open[db,snapshot]` → `restoring[db,snapshot,restore:validating]`)

Why this happens in the code: `Service.Snapshot` checks `s.handle.current()` once at entry (lines 227-229 of `internal/backup/backup.go`) and does not track an active snapshot or hold a lock across `VACUUM INTO` / `copyTree`. `Service.Restore` only checks `s.handle.current()` is `open` or `closed` (lines 297-300) and transitions straight to `restoring`, so a concurrent `Restore` can enter `restoring` (and even proceed to `closeLive` / `swapping` if unserialized by callers) while `Snapshot` is still running.

Do **not** weaken `SnapshotOnlyWhenOpen` to hide this finding; if the product code adds snapshot/restore mutual exclusion, re-run this check to confirm it passes.

## Telling a real bug from a modeling error

- "open live database handle" → `Service.openLive` in `internal/backup/backup.go`
- "external Close releases live handle" → `Service.Close` / `closeLive` in `internal/backup/backup.go`
- "Snapshot begins VACUUM INTO" / "finishes archive" → `Service.Snapshot` in `internal/backup/backup.go`
- "Restore begins validating archive" / "validation fails" / "closes live handle and begins file swap" / "swap fails" / "finishes swap and reopens" → `Service.Restore` in `internal/backup/backup.go`

If a reported step cannot happen in the code, fix the model; if every step can happen, it is a real bug.

## Bounds and assumptions

- Single `Service` instance, one concurrent `Snapshot` and one `Restore` at a time.
- Models `Snapshot` being called with `s.DB()`. Passing a stale external `*sql.DB` pointer after `Close` is out of scope (but would similarly bypass `s.handle.current()` unless `HandleClosed` is rejected).
- `RestoreBeginSwap` guards against `~snapshotActive` only so TLC reports the earliest violation in `SnapshotOnlyWhenOpen`; the real code does not enforce that guard either.
- Not modeled: filesystem/rename atomicity, SQLite WAL/SHM sidecar handling, archive checksum verification, or `OpenWithAutoSnapshot` pruning.

## Coverage and sync commit

- `internal/backup/handle.go` (`HandleState`, `legalHandleTransitions`, `handleState`)
- `internal/backup/backup.go` (`openLive`, `closeLive`, `Close`, `Snapshot`, `Restore`)
- `internal/backup/autosnapshot.go` (`OpenWithAutoSnapshot`)
- Last synced commit: `d29671d`

Move the sync commit forward only after confirming the model still describes these files at the new commit.
