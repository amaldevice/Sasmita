# Report Feature Runtime, State, IPC, and UI Audit (Ticket #168)

Full source audit of Sasmita's **Report** (long-form generation) feature across frontend UI, shell state, IPC bindings, desktop DTOs, application services, SQLite persistence, and migrations, plus an inventory of safe diagnostic metadata available in **Settings › Diagnostics** and **Settings › Data** for an in-app GitHub Bug Report flow.

---

## Summary of Findings

| ID | Severity | Layer | Summary | Location |
|---|---|---|---|---|
| **R-01** | High | UI / CSS | `<section class="view">` in `Report.svelte` lacks scoped `.view` scroll/layout rules (and `.primary` / `.setting-button` styles); long reports clip inside `.panel { overflow: clip }` and cannot scroll | `frontend/src/lib/Report.svelte:115,150,158,183,273,287-326`; `frontend/src/App.svelte:1861-1862,1911,1968-1970,1984` |
| **R-02** | High | IPC / UI State | `streamRun` returns `nil` error on `run.failed`; `draftReport` never populates `reportError`, while `applyEvent` leaks the report's `run.failed` error into Chat's `run.error` | `shell/mygo/main.go:207-209`; `frontend/src/App.svelte:723-743,1053-1067,1585-1586`; `frontend/src/lib/runState.ts:129-264` |
| **R-03** | High | App State | `reportRunActive`, `reportEditBusy`, `reportError`, and `reportNotice` are global instead of conversation-scoped; switching conversations leaks errors/notices, locks out mutations in other chats, and leaves stale `generationTasks` visible during `select(id)` | `frontend/src/App.svelte:110-122,652-663,761-771,1053-1148` |
| **R-04** | High | Persistence | `DeleteConversation` leaks all report section and export artifacts because `scanArtifactRefs` only matches `artifact://...` URLs while `generation_tasks.artifact_ids_json` and `generation_sections.artifact_id` store bare IDs (and `export:<id>`) | `internal/persistence/repositories/deletion.go:21,152-154,171-182`; `internal/appsvc/generation.go:513,531`; `internal/appsvc/generation_edit.go:306` |
| **R-05** | High | Concurrency | `PauseGeneration` / `CancelGeneration` cancel `s.runtime` before committing `SettleGenerationTask`, and `executeGeneration` races with `SettleGenerationTask` post-stream (causing `ErrIllegalTransition` -> `RunFailed`, orphaned artifacts, and lost `UsedTokens`/`ContinuitySummary`) | `internal/appsvc/generation.go:207-250,473-545,600-627`; `internal/persistence/repositories/generation.go:250,289-291` |
| **R-06** | High | Concurrency / Editing | `editableSection` allows editing during `drafting`, and `persistEditedSection` / `ExportReport` write `UpdateGenerationSection` / `Create` before `UpdateGenerationTask` with a stale `task` snapshot, corrupting `ArtifactIDs` (including `export:<id>`) and `ContinuitySummary` | `internal/appsvc/generation_edit.go:32-53,124-139,160-183,189-263,300-310` |
| **R-07** | Medium | App State / IPC | Unawaited `refreshReports` calls from `applyEvent` and control handlers lack sequence guards (allowing stale `drafting` snapshots to overwrite `paused`/`cancelled`) and reset `generationTasks` to `[]` on transient errors | `frontend/src/App.svelte:470-475,737-740,1063-1091` |
| **R-08** | Medium | UI Controls | `Pause`, `Cancel`, and `Create` buttons lack in-flight pending guards, allowing double-clicks to trigger `ErrIllegalTransition`; `Approve outline` and section edit controls remain enabled when `task.status === 'cancelled'` | `frontend/src/lib/Report.svelte:158,183,205-258,264-272`; `frontend/src/App.svelte:1032-1091` |
| **R-09** | Medium | Form / UX | `Report.svelte` silently blocks prompt-only outline generation (`if (outline.length === 0) return`), wipes form inputs before `onCreate` succeeds, lacks provider guard / uses `'gpt-test'` fallback, and locks out creating a second report once any task exists in a conversation | `frontend/src/lib/Report.svelte:77-124,145`; `frontend/src/App.svelte:134,1032-1049,1265,1682-1698`; `frontend/src/lib/Sidebar.svelte:49-52` |
| **R-10** | Medium | Budget / UX | Budget exhaustion pauses the task silently (`exhausted: true` ignored by frontend) and traps the user in an infinite unresumable pause loop; `RegenerateSection`/`ContinueSection` ignore token budgets and usage; report usage never enters `usage_records` | `internal/appsvc/generation.go:436-449`; `internal/appsvc/generation_edit.go:58-86,160-183,234-263`; `frontend/src/App.svelte:737` |
| **R-11** | Medium | Cross-Feature | Startup recovery marks active report runs `interrupted`, causing Chat view to show the `InterruptedRun` "continue this answer" banner for a Report run | `internal/appsvc/run.go:358-399`; `frontend/src/App.svelte:126-133,749-759` |
| **R-12** | Medium | Backend Tx | `beginGenerationRun` inserts a `runs` row (`StartRetryTx`) before `ApproveGenerationOutline` / `ResumeGenerationRun` validates the task transition, leaving orphaned `queued` runs on `ErrIllegalTransition` | `internal/appsvc/generation.go:281-309` |
| **R-13** | Low/Med | Formatting / Export | `ContinueSection` joins Markdown with `" "` instead of `"\n\n"`; `renderReport` wraps raw Markdown inside `<p>{html.EscapeString(...)}</p>`; each section creates a `SourceHTML` artifact cluttering `ArtifactLibrary`; `exportReport` notice is non-interactive text | `internal/appsvc/generation_edit.go:250,331-350`; `internal/appsvc/generation.go:505-513`; `frontend/src/App.svelte:1137-1148`; `frontend/src/lib/Report.svelte:279-281` |
| **R-14** | Low | Backend Edge Cases | `StartGenerationRequest.ModeID` is ignored; empty `OutlineItem.ID` breaks `continuitySummary` plan tracking; `generateOutline` `[...]` slicing breaks on trailing bracketed prose; empty section output succeeds when `Artifacts == nil` | `internal/appsvc/generation.go:89-97,130-140,284,500-516,554-565` |
| **R-15** | Low | FakeIPC Parity | `FakeIPC.startGeneration` fails on prompt-only empty outline; `FakeIPC.draftSections` can overwrite `paused` with `completed`, ignores `budgetTokens`, and diverges on `rewriteSelection` error localization | `frontend/src/lib/ipc.ts:915-950,1100-1107,1149-1218` |

---

## Detailed Findings

### R-01: Unscrollable & Unstyled Report View (`Report.svelte` vs `App.svelte` Scoped CSS)

- **Evidence**:
  - `frontend/src/App.svelte:1861-1862`: `.shell` fixes `height: 100vh`, and `.panel` sets `display: flex; flex: 1; min-width: 0; flex-direction: column; overflow: clip;`.
  - `frontend/src/App.svelte:1968-1970`: `.view { flex: 1; overflow-y: auto; padding: 36px 24px; max-width: 720px; width: 100%; margin: 0 auto; }` and `.view h1` are Svelte-scoped to `App.svelte`. Similarly, `button.primary` (`App.svelte:1911-1912`) and `.setting-button` (`App.svelte:1984`) are scoped to `App.svelte`.
  - `frontend/src/app.css:101-148`: defines global resets (`html, body, #app`, `button`), not `.view`, `.primary`, or `.setting-button`.
  - `frontend/src/lib/Report.svelte:115,150,158,183,273,287-326`: renders `<section class="view" data-testid="report-view">`, `<button class="setting-button">`, and `<button class="primary">`, while `Report.svelte`'s `<style>` block defines none of `.view`, `.view h1`, `.primary`, or `.setting-button`.
- **Impact**: Because `.panel` clips overflow and `Report.svelte`'s `.view` has neither `flex: 1` nor `overflow-y: auto`, any report with multiple sections overflows vertically and cannot be scrolled, hiding later sections and the bottom `.controls` bar (`Pause`, `Resume`, `Cancel`, `Export`). Primary and add-section buttons also lose their design-system styling.
- **Recommended Fix**: Move shared shell layout classes (`.view`, `.view h1`, `button.primary`, `.setting-button`) into `frontend/src/app.css` or add equivalent rules in `Report.svelte`'s `<style>` block.

---

### R-02: Report `run.failed` Errors Are Swallowed by `draftReport` and Leak into Chat's `run.error`

- **Evidence**:
  - `shell/mygo/main.go:207-209`: `streamRun` returns `(handle.RunID, nil)` whenever `ev.Type` is `domain.EventRunCompleted`, `domain.EventRunFailed`, or `domain.EventRunCancelled`. It never turns `EventRunFailed` into a Go error return.
  - `frontend/src/App.svelte:1053-1067` (`draftReport`): awaits `ipc.approveOutline` / `ipc.resumeGeneration` and sets `reportError` only inside `.catch(...)` (`App.svelte:1062`).
  - `frontend/src/App.svelte:723-743` (`applyEvent`): sends **all** events to `runStore.for(conversationId).apply(event)` (`App.svelte:724-725`), and only calls `refreshReports(conversationId)` on `generation.*` and terminal `run.*` events (`App.svelte:737-740`).
  - `frontend/src/lib/runState.ts:132,256-257`: if the conversation's `ChatRunState` has `runId === ''` (no prior chat run), `reduceEvent` accepts the report run's events and on `run.failed` executes `settle(next, 'failed', payload.message ?? 'Run stopped')`, writing the report failure into `ChatRun.error` (rendered in the Chat thread at `App.svelte:1585-1586`).
- **Impact**: When `executeGeneration` fails mid-run (provider error, empty output, API auth failure), `draftReport`'s `.catch()` never triggers, `reportError` stays `''`, and the Report view shows `status: failed` with no error explanation, while the Chat view unexpectedly renders the report error under `data-testid="run-error"`.
- **Recommended Fix**: Use a report-specific event listener in `draftReport` (or branch in `applyEvent` / track active report `runId`s) that does not feed report events into `runStore.for(conversationId)`, extracts `payload.message` from `run.failed` into scoped `reportError`, and handles `generation.budget` (`exhausted: true`).

---

### R-03: Global Report State Leaks Across Conversations and Races During `select(id)`

- **Evidence**:
  - `frontend/src/App.svelte:110-122`: `generationTasks`, `reportError`, `reportNotice`, `reportEditBusy`, and `reportRunActive` are single top-level `$state` variables, not keyed by `conversationId`.
  - `frontend/src/App.svelte:652-663` (`select`):
    - Sets `selectedId = id` at line 654 before `await ipc.getConversation(id)`, `await refreshRuns(id)`, and `await refreshReports(id)` (lines 655-661), without clearing `generationTasks` first.
    - Never resets `reportError` or `reportNotice`.
  - `frontend/src/App.svelte:761-771` (`activateNewConversation`): clears `generationTasks = []`, but does not reset `reportError` or `reportNotice`.
  - `frontend/src/App.svelte:1053-1067` (`draftReport`): sets global `reportRunActive = true`, clears `reportRunActive = false` in `.finally()` regardless of which conversation is currently active or streaming, sets global `reportError`, and calls `refreshReports()` with no arguments (defaulting to current `selectedId`, not `task.conversationId`).
  - `frontend/src/App.svelte:1095-1107` (`reportEdit`): sets global `reportEditBusy = true`, locking out `canMutate(reportPhase)` across all conversations while a synchronous `RegenerateSection` / `ContinueSection` LLM call is running in another chat.
- **Impact**: Switching conversations while a report is drafting/editing disables Approve/Edit/Export in unrelated reports, exposes stale `generationTasks` during async `select(id)` loads, and carries `reportError`/`reportNotice` across chats.
- **Recommended Fix**: Scope `reportRunActive`, `reportEditBusy`, `reportError`, and `reportNotice` in a `Record<string, ...>` keyed by `conversationId` (matching `ChatRuns` and `SendStates` in `frontend/src/lib/conversationScope.ts`), clear `generationTasks = []` at the start of `select(id)`, and guard `select(id)` against out-of-order completion (`id === selectedId`).

---

### R-04: `DeleteConversation` Orphans All Report Section and Export Artifacts

- **Evidence**:
  - `internal/appsvc/generation.go:513,531`: `section.ArtifactID = created.ID` and `task.ArtifactIDs = append(task.ArtifactIDs, section.ArtifactID)` store bare artifact IDs (no `artifact://` prefix).
  - `internal/appsvc/generation_edit.go:306`: `task.ArtifactIDs = append(task.ArtifactIDs, reportExportMarker+artifact.ID)` stores `"export:<id>"` (no `artifact://` prefix).
  - `internal/persistence/repositories/deletion.go:21,152-154,171-182`: `referencedArtifacts` queries `generation_tasks.artifact_ids_json` and `generation_sections.artifact_id`, then passes every row to `scanArtifactRefs`, which only matches `artifactRefPattern = regexp.MustCompile("artifact://([a-z0-9]{1,128})")`.
- **Impact**: Deleting a conversation cascades `generation_tasks` and `generation_sections` rows in SQLite, but `scanArtifactRefs` extracts zero IDs from those tables. Every drafted section artifact and exported report artifact stays behind in `artifacts`, `artifact_versions`, `ArtifactLibrary`, and the filesystem `artifacts/` directory forever.
- **Recommended Fix**: In `referencedArtifacts` (`deletion.go`), decode `generation_tasks.artifact_ids_json` (stripping `reportExportMarker` `"export:"`) and read non-empty `generation_sections.artifact_id` directly as bare artifact IDs (matching `internal/appsvc/export.go:134-139`), rather than applying `artifactRefPattern` to those columns.

---

### R-05: `PauseGeneration` / `CancelGeneration` vs. `executeGeneration` Concurrency Races

- **Evidence**:
  - `internal/appsvc/generation.go:215-225` (`PauseGeneration`) and `239-249` (`CancelGeneration`): call `s.runtime.Cancel(runID)` **before** calling `s.store.SettleGenerationTask(...)`.
  - `internal/appsvc/generation.go:473-482`: upon `ctx.Err() != nil`, `executeGeneration` calls `ResetDraftingSections` and `finishGenerationRun(..., domain.RunCancelled, domain.EventRunCancelled, ErrorPayload{..., Message: "report paused"})` (note: also emits `"report paused"` even for cancellation).
    1. If `SettleGenerationTask` fails after `s.runtime.Cancel(runID)`, the `runs` row is already `RunCancelled`, so `RecoverStaleRuns` (`ListActiveRuns`) will never recover the task on restart while `generation_tasks.status` remains `drafting` with no live goroutine.
    2. Even when `SettleGenerationTask` succeeds, `finishGenerationRun` can close the event stream before `SettleGenerationTask` commits, causing frontend `draftReport.finally` / `applyEvent` to fetch `task.status === 'drafting'`.
  - `internal/appsvc/generation.go:487-545`: `executeGeneration` verifies `live.Status == RunRunning` and `liveTask.Status == GenerationDrafting` at lines 487-494, then proceeds through non-atomic steps:
    1. If `PauseGeneration` / `CancelGeneration` runs **between line 494 and line 519**: `SettleGenerationTask` sets `task.status = paused/cancelled` and resets the section in DB to `queued`. `executeGeneration` still calls `s.cfg.Artifacts.Create` (`generation.go:506`, creating an orphaned artifact) and then `UpdateGenerationSection` (`generation.go:519`), which fails with `ErrIllegalTransition` (`SectionQueued -> SectionDone` is illegal at `internal/domain/generation.go:25`, `repositories/generation.go:250`). Line 520 then invokes `failGeneration` (`generation.go:611-627`), which ignores `SettleGenerationTask`'s `ErrIllegalTransition` and calls `finishGenerationRun(..., RunFailed, EventRunFailed, "illegal run transition")` (`generation.go:625`), overwriting the `runs` row to `failed` and emitting a spurious error!
    2. If `PauseGeneration` / `CancelGeneration` runs **between line 519 and line 539**: `UpdateGenerationSection` commits `SectionDone`, `SettleGenerationTask` commits `paused/cancelled`, and then `UpdateGenerationTask` (`generation.go:539`) fails with `ErrIllegalTransition` (`repositories/generation.go:289-291`), calling `failGeneration` -> `RunFailed` and **losing** `UsedTokens`, `ArtifactIDs`, `References`, and `ContinuitySummary` for that finished section.
- **Recommended Fix**:
  1. In `PauseGeneration` / `CancelGeneration`, commit `SettleGenerationTask` **before** calling `s.runtime.Cancel(runID)`.
  2. Commit section completion (`SectionDone`) and task progress (`UsedTokens`, `ArtifactIDs`, `References`, `ContinuitySummary`) together in one repository transaction guarded by `status = 'drafting' AND current_run_id = ?`, returning `ErrIllegalTransition` cleanly before touching sections; in `executeGeneration`, treat `ErrIllegalTransition` when the task is already `paused`/`cancelled` as a normal stop rather than calling `failGeneration` with `RunFailed`.

---

### R-06: Non-Atomic & Stale-Snapshot Section Editing and Export (`generation_edit.go`)

- **Evidence**:
  - `internal/appsvc/generation_edit.go:32-53` (`editableSection`): checks `if !task.OutlineApproved || task.Status == domain.GenerationCancelled`, but **does not reject `domain.GenerationDrafting`**. If invoked directly while a run is drafting, edits race with `executeGeneration` over `UpdateGenerationTask`.
  - `internal/appsvc/generation_edit.go:160-183` (`RegenerateSection`) and `234-263` (`ContinueSection`): load `task` at the start via `editableSection`, then stream from the LLM via `draftSectionText` (`generation_edit.go:167,246`), then call `persistEditedSection` (`generation_edit.go:124-139`).
  - `internal/appsvc/generation_edit.go:124-139` (`persistEditedSection`): calls `UpdateGenerationSection` (line 133) **first**, then `UpdateGenerationTask(ctx, task)` (line 138) using the **stale `task` snapshot** read before the LLM call (or before `editor.Edit` in `RewriteSelection` at line 214).
    - If `task.Status` changed in the meantime (e.g., user resumed or cancelled), `UpdateGenerationSection` succeeds while `UpdateGenerationTask` fails with `ErrIllegalTransition`, leaving DB half-updated (section mutated, `continuity_summary` stale, error returned).
    - If `ExportReport` (or another edit) ran concurrently and appended `"export:<id>"` to `task.ArtifactIDs`, the stale `task` in `persistEditedSection` overwrites `artifact_ids_json` and erases `"export:<id>"`, causing subsequent exports to create duplicate artifacts instead of new versions of the existing export artifact.
  - `internal/appsvc/generation_edit.go:300-310` (`ExportReport`): on first export, calls `editor.Create` before `UpdateGenerationTask`; if `UpdateGenerationTask` fails, an orphan export artifact remains unlinked.
- **Recommended Fix**: Reject `domain.GenerationDrafting` in `editableSection`; perform `persistEditedSection` and `ExportReport`'s task update against a freshly reloaded task (or a dedicated atomic repository transaction that guards `status NOT IN ('drafting', 'cancelled')` and updates only `continuity_summary` / `artifact_ids_json` alongside the section).

---

### R-07: Out-of-Order `refreshReports` Races & Error Fallback Wiping Tasks

- **Evidence**:
  - `frontend/src/App.svelte:737-740`: `applyEvent` triggers unawaited `void refreshReports(conversationId)` on every `generation.*` and terminal `run.*` event; `draftReport.finally`, `pauseReport`, `cancelReport`, and `reportEdit` also trigger `refreshReports()`.
  - `frontend/src/App.svelte:470-475`: `refreshReports` has no monotonic request ID/sequence check, so an earlier in-flight `listGenerationTasks` response can resolve after `pauseReport()` or `cancelReport()` and revert `generationTasks` back to `'drafting'`.
  - `frontend/src/App.svelte:473`: `safe(() => client.listGenerationTasks(conversationId), [])` falls back to `[]` on IPC error, which switches `<Report>` back to the blank "New report" form (`Report.svelte:118`).
- **Recommended Fix**: Track a per-conversation monotonically increasing fetch generation counter in `refreshReports` and discard stale responses; surface read errors into `reportError` instead of replacing `generationTasks` with `[]`.

---

### R-08: Missing Control Pending Guards & Cancelled-Task Buttons Staying Enabled

- **Evidence**:
  - `frontend/src/lib/Report.svelte:264-272` & `frontend/src/App.svelte:1069-1091`: `report-pause` and `report-cancel` depend only on `canPause(task.status)` / `canCancel(task.status)`. While `pauseReport()` or `cancelReport()` is awaiting IPC, `task.status` is still `'drafting'`, so a second click fires another `pauseGeneration` / `cancelGeneration` call and surfaces `ErrIllegalTransition` in `reportError`.
  - `frontend/src/lib/Report.svelte:158` & `frontend/src/App.svelte:1032-1049`: `createReport` has no busy flag while `startGeneration` (including LLM `generateOutline`) is in flight.
  - `frontend/src/lib/Report.svelte:183`: `{#if !task.outlineApproved}` renders `data-testid="report-approve"` with `disabled={!canMutate(phase)}`. If a task is cancelled before outline approval (`status === 'cancelled'`, `outlineApproved === false`), `phase` is `'idle'`, leaving **Approve outline** enabled; clicking it fails with `ErrIllegalTransition`.
  - `frontend/src/lib/Report.svelte:205-258`: section edit buttons (`report-section-approve`, `report-section-regenerate`, `report-rewrite`, `report-continue`) check only `!canMutate(phase)`, so on a `cancelled` report (`phase === 'idle'`) all section edit controls stay enabled, even though `editableSection` (`internal/appsvc/generation_edit.go:39`) rejects `GenerationCancelled` with `ErrIllegalTransition`.
- **Recommended Fix**: Add an in-flight control/create state so `Pause`, `Cancel`, and `Create` disable while pending; disable/hide `report-approve` unless `task.status === 'awaiting_outline'`; disable/hide `.section-edit` controls when `task.status === 'cancelled'`.

---

### R-09: `Report.svelte` Form Validation, Premature Clear, Missing Provider Guard, & Single-Report Lockout

- **Evidence**:
  - `frontend/src/lib/Report.svelte:86`: `if (outline.length === 0) return;` silently returns when outline entries are blank, making backend prompt-only outline generation (`internal/appsvc/generation.go:75-80`, `generateOutline`) unreachable from the UI and providing zero error feedback when submitting an empty form.
  - `frontend/src/lib/Report.svelte:118-123`: `submit()` resets `title`, `prompt`, and `entries` immediately after calling `onCreate(...)`, before knowing whether `createReport` succeeded. Any IPC or outline-generation error wipes the user's draft form.
  - `frontend/src/App.svelte:1032-1044`: `createReport` does not guard `!providerId` (unlike `send()` at `App.svelte:914-917`) and falls back to `modelRef: modelId || 'gpt-test'` (which fails against real providers).
  - `frontend/src/App.svelte:1265,1682-1698` & `frontend/src/lib/Sidebar.svelte:49-52`: `view === 'report'` has no top header, conversation indicator, or provider selector, and clicking any conversation in the sidebar forces `onnavigate('chat')`.
  - `frontend/src/App.svelte:134` & `frontend/src/lib/Report.svelte:118`: `activeReport = $derived(generationTasks.length > 0 ? generationTasks[generationTasks.length - 1] : null)`. Once a conversation has any report (even `completed` or `cancelled`), the creation form `{#if !task}` can never be reached again in that conversation, nor can older reports in `generationTasks` be selected.
  - `frontend/src/lib/Report.svelte:145`: `report-remove-outline` uses `aria-label={i18n.t('reportCancel')}` ("Cancel") instead of a remove-section label.
  - `frontend/src/lib/Report.svelte:234`: `!rewriteOld[section.id]` treats whitespace-only strings as non-empty, hitting backend `ErrInvalidArgument` (`internal/appsvc/generation_edit.go:196`); `rewriteOld`/`rewriteNew`/`continueNote` are also never cleared on success, and `reportNotice` is not cleared on subsequent section edits.
- **Recommended Fix**: Allow empty `outline` when `prompt.trim() !== ''` (and show validation copy if both are empty); reset the form only after `onCreate` resolves without error; guard `!providerId` and omit `'gpt-test'` fallback when empty; add a "New report" action / task switcher for completed or cancelled reports.

---

### R-10: Silent Budget Exhaustion Loop & Unaccounted Edit/Report Token Usage

- **Evidence**:
  - `internal/appsvc/generation.go:436-449`: when `remaining <= 0 || estimate >= remaining`, `executeGeneration` emits `generation.budget` (`exhausted: true`), pauses the task (`GenerationPaused`), and completes the run (`RunCompleted`).
  - `frontend/src/App.svelte:737`: `applyEvent` ignores `generation.budget` payload fields (`exhausted`), only calling `refreshReports`. There is no UI to increase `budgetTokens`, so the user sees `status: paused` with no explanation and clicking Resume loops into an immediate pause again.
  - `internal/appsvc/generation_edit.go:58-86,160-183,234-263`: `draftSectionText` ignores `model.EventUsage`, never adds tokens to `task.UsedTokens`, and never checks `task.BudgetTokens` in `RegenerateSection` / `ContinueSection`.
  - `internal/appsvc/generation.go` & `generation_edit.go`: neither drafting nor editing records rows in `usage_records` (`persistUsage`), so report token/cost usage is invisible in **Settings › Diagnostics**.
- **Recommended Fix**: Surface `generation.budget` (`exhausted: true`) in `reportError`/`reportNotice`, allow extending `budgetTokens` on paused tasks (or warn before resume), accumulate `UsedTokens` in `draftSectionText`, and record report provider calls in `usage_records`.

---

### R-11: Interrupted Report Runs Surface Chat's `InterruptedRun` Banner

- **Evidence**:
  - `internal/appsvc/run.go:358-399` (`RecoverStaleRuns`): marks active report runs `domain.RunInterrupted` in `runs` and pauses the owning `GenerationTask`.
  - `frontend/src/App.svelte:126-133,749-759`: `interrupted` finds any `runs` entry with `status === 'interrupted'` and no `originalRunId` retry, without excluding runs owned by `generationTasks` (`currentRunId`).
- **Impact**: After a crash mid-report, opening the Chat view for that conversation displays `<InterruptedRun>` ("This run stopped when the app closed. You can continue this answer."). Clicking Continue calls `ResumeRun` (`internal/appsvc/run.go:87-117`), which either fails (`ErrInvalidArgument` when no user chat message exists) or re-runs the last chat message instead of resuming the report.
- **Recommended Fix**: Exclude runs whose `runId` matches a `GenerationTask.currentRunId` (or mark/tag report runs so Chat's `interrupted` selector ignores them).

---

### R-12: `beginGenerationRun` Creates Orphaned `runs` Rows When Transition Fails

- **Evidence**:
  - `internal/appsvc/generation.go:281-309`: `beginGenerationRun` calls `s.store.StartRetryTx(ctx, run, now)` (inserting a `runs` row with `status = 'queued'`) **before** calling `ApproveGenerationOutline` or `ResumeGenerationRun`. If the guarded transition returns `ErrIllegalTransition` (e.g., concurrent approve/resume), the `runs` row stays `queued` permanently. Additionally, if `s.emit` at lines 306-309 fails after `ApproveGenerationOutline`/`ResumeGenerationRun`, the task stays `drafting` with no goroutine.
- **Recommended Fix**: Insert the `runs` row inside the same transaction as `ApproveGenerationOutline` / `ResumeGenerationRun` (or check transition preconditions first), and construct/emit initial events before launching or handle rollback cleanly.

---

### R-13: Formatting, Export Rendering, and Artifact Library Pollution

- **Evidence**:
  - `internal/appsvc/generation_edit.go:250`: `ContinueSection` joins with `" "` (`strings.TrimRight(section.Content, "\n") + " " + continuation`), even though `Report.svelte:200` renders sections with `<Markdown text={section.content} />`; a single space merges the continuation into trailing Markdown lists/headings/fences.
  - `internal/appsvc/generation_edit.go:331-350` (`renderReport`): places raw Markdown inside `<p>{html.EscapeString(section.Content)}</p>`, collapsing paragraphs and displaying raw Markdown syntax in the exported HTML document.
  - `internal/appsvc/generation.go:505-513` & `generation_edit.go:99-114`: creates a top-level `SourceHTML` artifact per section in `s.cfg.Artifacts`, which appears in `ArtifactLibrary` (`ListArtifacts`) as `"HTML artifact · <shortID>"` (`internal/artifacts/artifacts.go:170-198`).
  - `frontend/src/App.svelte:1137-1148` & `frontend/src/lib/Report.svelte:279-281`: `exportReport` writes `artifact://export-... — Version N` only to plain `<p>` text (`reportNotice`), with no button to open the exported artifact in the side panel (`openArtifactById`) or isolated window (`openArtifactWindow`).
- **Recommended Fix**: Join `ContinueSection` with `"\n\n"`; render/escape Markdown blocks properly in `renderReport`; allow opening the exported artifact from `reportNotice`; consider keeping internal section version artifacts hidden from the user's `ArtifactLibrary` or giving them structured titles.

---

### R-14: Backend Edge Cases in `StartGeneration`, `generateOutline`, and `executeGeneration`

- **Evidence**:
  - `internal/appsvc/generation.go:56-109,284`: `StartGenerationRequest.ModeID` (`internal/domain/generation.go:132`, `internal/desktop/generation.go:57`) is never persisted or used; `beginGenerationRun` hardcodes `modes.ModePenulisan`.
  - `internal/appsvc/generation.go:89-97,554-565`: if `req.Outline` or `generateOutline` leaves `OutlineItem.ID` empty (or duplicated), `continuitySummary` checks `section.OutlineID == item.ID` (`"" == ""`), causing all empty-ID items to be treated as finished as soon as one finishes.
  - `internal/appsvc/generation.go:130-140` (`generateOutline`): `strings.Index(raw, "[")` + `strings.LastIndex(raw, "]")` fails if trailing text after the JSON array contains `[...]` (e.g., `[1]`).
  - `internal/appsvc/generation.go:500-516`: when `s.cfg.Artifacts == nil`, empty model output is accepted as `SectionDone` with `Content == ""` (unlike `draftSectionText` at `generation_edit.go:82-84`).
- **Recommended Fix**: Assign default unique `o{i+1}` IDs when `item.ID == ""`; balance `[` / `]` brackets (or scan JSON array) in `generateOutline`; reject empty section text before artifact creation in `executeGeneration`.

---

### R-15: `FakeIPC` Parity Gaps (`frontend/src/lib/ipc.ts`)

- **Evidence**:
  - `frontend/src/lib/ipc.ts:915-950` (`startGeneration`): creates 0 sections if `req.outline` is empty instead of generating a fake outline from `req.prompt`.
  - `frontend/src/lib/ipc.ts:1203-1205` (`draftSections`): `if (!controller.cancelled) { task.status = task.status === 'cancelled' ? 'cancelled' : 'completed'; ... }` can overwrite `'paused'` with `'completed'` if status was mutated without cancelling the controller.
  - `frontend/src/lib/ipc.ts:1149-1218`: does not check `budgetTokens` exhaustion, and `rewriteSelection` (`ipc.ts:1100-1107`) uses localized `rewriteSelectionMismatch` while Go returns English `EditError` / `ErrInvalidArgument`.

---

## Safe Diagnostic Info for In-App Bug Report to GitHub Issues

Checked `frontend/src/lib/Diagnostics.svelte`, `frontend/src/lib/usage.ts`, `frontend/src/lib/DataSettings.svelte`, `internal/desktop/bindings.go`, `internal/desktop/data.go`, `internal/usage/usage.go`, `internal/backup/backup.go`, `internal/persistence/migrations/migrations.go`, and `shell/mygo/mygo.json`.

### Available & Safe to Include (Zero Secrets, Zero User Content, Zero Local Paths)

1. **Application & Runtime Metadata**
   - App version & identifier: `shell/mygo/mygo.json:3,5` (`"0.1.0"`, `"dev.sasmita.app"`) and `backup.BuildVersion` (`internal/backup/backup.go:45`).
   - Database schema version: `migrations.Latest` (`23`, `internal/persistence/migrations/migrations.go:14`).
   - OS / architecture (via Go `runtime.GOOS` / `runtime.GOARCH`, not currently exposed to frontend) and UI locale/theme (`i18n.locale` `'id' | 'en'`, `theme.theme` `'dark' | 'light'`).
2. **Storage & Aggregate Counts (`Settings › Data`)**
   - `DataUsage` byte sizes (`DataSettings.svelte:9,16-17`; `internal/desktop/data.go:16-21`): `historyBytes`, `artifactsBytes`, `mediaBytes`, `totalBytes`.
   - Aggregate entity counts (`backup.Counts` in `internal/backup/backup.go:63-68`): `conversations`, `approvals`, `artifacts`, `media` (not currently exposed outside backup manifests, safe as raw integers).
3. **Diagnostics Read Model (`Settings › Diagnostics` — `Diagnostics.svelte:6-15`, `usage.ts:59-65`, `internal/usage/usage.go:59-65`)**
   - `GetUsageReport()` returns exclusively aggregated, query-free metrics:
     - `models[]`: `key` (model ID), `providerId`, `requests`, `inputTokens`, `outputTokens`, `cacheReadTokens`, `hitRate`, `costUsd`, `costEstimated`.
     - `days[]`: daily totals (`YYYY-MM-DD`, requests, tokens, hit rate, cost).
     - `drop`: cache hit-rate drop warning (`day`, `from`, `to`), if present.
     - `webSearchProviders[]` & `webSearchDays[]`: provider key, `calls`, `results`, and outcome counters (`success`, `quota`, `cooldown`, `budget`, `auth`, `config`, `other`) — explicitly excludes query text and page content (`internal/usage/usage.go:146-147`, `022_init.sql:1`).
4. **In-App Bridge Diagnostics (Client-Side)**
   - `ArtifactBridge` bounded decision log (`frontend/src/lib/ArtifactBridge.ts:55-59`, max 64 entries) — safe if error strings are sanitized.

### Must Be Redacted / Excluded Before Pre-Filling a GitHub Issue

- **Never include**: OS keychain API keys, `ProviderProfile.baseUrl` / `headers` (may contain LAN/Tailscale hosts or auth headers), `MCPServer` `command`/`args`/`env`/`headers`, `BackupResult.path` / `RestoreResult.path` / `exportPath` / `Project.rootUri` (leak `/Users/<username>/...` paths), conversation titles/messages, report titles/prompts/section content, or raw error messages containing filesystem paths.
- **Navigation gap**: `shell/mygo/main.go:428-433` guards `OnWillNavigate` against `artifact://`, and there is currently **no** `OpenExternalURL` binding in `shell/mygo/` to open `https://github.com/amaldevice/sasmita/issues/new` in the user's default browser (opening an external URL inside the MyGo WebView would navigate the app window away unless explicitly opened externally, or paired with a "Copy diagnostic summary" button in `Diagnostics.svelte`).
