# Development gaps

Current state of Sasmita against [TAD v0.3](../SASMITA_TAD_v0.3.0.md) — a historical baseline; the current architecture map is [Architecture](architecture.md). TAD owns the requirements; this file owns the **gap**: current state and the observable "done when" bound for closing it. Shipped behaviour lives in [FEATURE.md](../FEATURE.md). Windows, Linux, auto-update, and crash reporting are tracked in issue #14 and intentionally absent here.

## Trigger → section

| Trigger | Section |
|---|---|
| Implement a deferred capability | Phase 4, Phase 5, Phase 6 |
| Close the first public beta | Beta gates |
| Run or evaluate a spike | Gate evidence |
| Settle product scope | Open decisions |
| Move or share app state across platforms | App home and cross-platform state |

## Phase 4 — integration and computation

Phase 4 also lists approval/resume and Keychain. Both shipped in v1 and sit outside this gap.

### Modality capabilities and the send gate (#68, part of [#63](https://github.com/amaldevice/Sasmita/issues/63))

- **Requirement:** `ModelCapabilities` distinguishes supported, unsupported and unknown for images (`Vision`), audio and video without guessing from a model name (TAD §9.1). Provider metadata (for example OpenRouter input modalities) and the JSON config (`supportsVision`, `supportsAudio`, `supportsVideo`, configured values winning) feed the profile. `StartRun` refuses media the selected model cannot read with a typed error before any provider request or stored run; the composer turns it into plain ID/EN copy with a one-click switch to capable models, while unknown support sends with a non-blocking notice. The Anthropic-compatible adapter reports audio and video unsupported.
- **Current:** [#68](https://github.com/amaldevice/Sasmita/issues/68) adds `AudioInput`/`VideoInput` across `model.ModelCapabilities`, config, adapters, DTOs and the frontend. The send gate lives in `appsvc.start`, after media resolution and before `StartRunTx`, returning `domain.ErrUnsupportedMedia`; the composer keeps the attachment and offers `models` whose capabilities cover every refused modality. Settings lists image/audio/video support per model. The existing `LimitedSupport` flag from #88 and imported-media code from #66 are unchanged. Go seam 1: `tests/integration/send_gate_seam1_test.go`; seam 2: `frontend/tests/send-gate.spec.ts`.
- **Done when:** supported media sends, unsupported media is refused with a working switch action and no stored run or provider request, unknown media sends with a notice, and Settings plus both locales show all three capability states.

### Attachments and media

- **Requirement:** imported images reach the model as native media parts, and switching to a target that cannot carry a media part — or compacting an older turn — never sends unusable media. A one-line note stands in for the stored media while canonical history and the bubble keep it (user stories 20 and 23 in [#63](https://github.com/amaldevice/Sasmita/issues/63)).
- **Current:** ticket #66 (parent #63) stores images in an app-owned content-addressed store and sends base64 `image_url` data URLs through the OpenAI-compatible adapter. Ticket [#67](https://github.com/amaldevice/Sasmita/issues/67) adds base64 `image` source blocks to the Anthropic-compatible adapter, a one-line placeholder in `modes.ActiveHistory` when the target cannot accept a media kind, and a one-line description for media folded by compaction. Encoding is deterministic from stored bytes, so the canonical golden prefix holds with media. Seam-1 tests cover text+image, the turn-2 prefix, a provider switch, and compaction with an image; canonical history is never rewritten and the UI still renders the media preview. Audio wire encoding is delivered by [#71](https://github.com/amaldevice/Sasmita/issues/71) below and video wire encoding by [#72](https://github.com/amaldevice/Sasmita/issues/72) below; documents remain open. The pre-send support gate is delivered by #68 above.
- **Done when:** every supported media kind and provider has a golden request test plus a seam-1 switch/compaction case, and the send gate reports unsupported media before a run starts.

### Audio input (#71, part of [#63](https://github.com/amaldevice/Sasmita/issues/63))

- **Requirement:** a user attaches a voice memo and a model with audio-input support answers about it. WAV and MP3 up to 25 MB enter the app-owned media store with a recorded duration; larger files and other formats are refused in plain ID/EN language. The OpenAI-compatible adapter sends `input_audio` with base64 data and a format tag, no transcoding happens, and models without audio support refuse the send before a provider request (TAD §9.1, §15).
- **Current:** [#71](https://github.com/amaldevice/Sasmita/issues/71) adds `internal/media/audio.go`: content sniffing, byte-exact content-addressed import, WAV `fmt`/`data` duration and MPEG Layer III frame duration. Migration `020_init.sql` adds the nullable `media_items.duration_seconds REAL` column shared with video (#72), `migrations.Latest` is 20, and the repository stores/reads the value (old rows read as zero). `wireMessageOf` emits `{"type":"input_audio","input_audio":{"data":…,"format":"mp3"|"wav"}}` from stored bytes. The composer chip shows name, size and duration; the bubble keeps a native `<audio controls>` player pointed at the app-owned `media://<id>` route, so it survives a restart without base64 in SQLite, canonical history or IPC. Every Anthropic-compatible model reports `AudioInput: unsupported` from its own `/models` metadata, so the #68 send gate refuses audio. Seam 1: `tests/integration/audio_input_seam1_test.go` and `internal/model/adapters/openai/audio_test.go` (exact golden request and turn-2 prefix); seam 2: `frontend/tests/audio-input.spec.ts` (ID/EN chip, player after restart and refusals).
- **Done when:** WAV/MP3 imports keep the original bytes and the right duration, oversized or unsupported audio is refused in both locales, the golden request and canonical golden prefix hold with audio, an Anthropic-compatible send never reaches the provider, and the chip plus keyboard-accessible player render after a restart.

### Video input (#72, part of [#63](https://github.com/amaldevice/Sasmita/issues/63))

- **Requirement:** a user attaches a short screen recording and a model that reports video input answers about it (user stories in [#63](https://github.com/amaldevice/Sasmita/issues/63)). MP4 and WebM up to 20 MB import into the content-addressed media store with the container's duration recorded; other formats and larger files are refused in plain ID/EN language. No transcoding and no frame sampling happen on import or render.
- **Current:** [#72](https://github.com/amaldevice/Sasmita/issues/72) adds `internal/media/video.go` (byte sniffing, MP4 `mvhd`/WebM `Info` duration, unchanged bytes on disk) and a repository seam for `media_items.duration_seconds` from migration 020 (shared with the audio lane, ticket #71). The OpenAI-compatible adapter emits a `video_url` data URL, which OpenRouter and Gemini's compatibility layer accept. Canonical history keeps only a video part with an opaque ID; the send gate from #68 refuses video for models reporting no video input. The bubble shows a static poster and creates the app-owned `media://` player only on play; the composer chip shows name, size and duration. Go seam 1: `tests/integration/video_seam1_test.go` and `internal/media/video_test.go`; golden wire: `internal/model/adapters/openai/video_test.go`; seam 2: `frontend/tests/video.spec.ts`.
- **Done when:** MP4/WebM import with the right duration and no byte changes, oversized/other files get plain-language refusals in both locales, the golden request and turn-2 prefix hold with video, a no-video model cannot start a run, and the bubble never loads the player before play.

### Media egress notice (#69, part of #63)

- **Requirement:** before sending, the user sees that media leaves the Mac and which named provider receives it; a local server shows nothing (TAD §15; user stories 14–15 in [#63](https://github.com/amaldevice/Sasmita/issues/63)).
- **Current:** [#69](https://github.com/amaldevice/Sasmita/issues/69) records a `run.egress` event on the run when media is sent to a non-loopback base URL — `localhost`, `127.0.0.1` and `::1` are treated as local — and the composer shows "dikirim ke <provider>" / "sent to <provider>" beside media attachments for a remote profile. The label lives in the versioned run-event stream, so no migration is needed.
- **Done when:** Go seam 1 (`tests/integration/egress_seam1_test.go`) records the provider label for a remote media run and none for loopback hosts or a text-only run; Playwright (`frontend/tests/egress.spec.ts`) shows the notice in both languages for a remote profile and nothing for a loopback profile.

### Analis Data (`query_table` + Pyodide)

- **Requirement:** `query_table` is the first path for CSV/JSON/tabular data, returning schema, row count, aggregates, and a small sample with paging (TAD §11.6). Python is a fallback in a hidden `Untrusted` window: WebContent process + WASM, `connect-src 'none'`, files copied as bytes, no host filesystem per run, and code visible in an expandable panel (TAD §5, §20). Gate: cold start ≤3 s, idle shutdown after 10 min, timeout 60 s, input 200 MB, ~0.4–0.55 GB while pandas is loaded, no `fetch`, OOM isolation.
- **Current:** ticket #74 (parent [#63](https://github.com/amaldevice/Sasmita/issues/63)) ships the no-Python path: Analis Data is selectable with `query_table` (CSV, TSV, JSON arrays), read-only `SELECT`, paging and a bounded sample. Data lives in a per-run in-memory SQLite database discarded at run end; source files are never modified. The SQL is shown in the folded activity timeline and results render through table/chart UI blocks. The read-only `read_document` tool from #73 extracts page/section-anchored text from PDF and DOCX, with parsing libraries recorded in [ADR-0007](adr/0007-parsing-libraries.md). Ticket [#75](https://github.com/amaldevice/Sasmita/issues/75) adds XLSX: each non-empty sheet loads as its own table named from the sheet, with header detection and inferred types, through the pure-Go `excelize/v2` loader (BSD-3-Clause, recorded in [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md)). Blank sheets are skipped; header-only sheets become empty tables. The Python fallback remains open.
- **Done when:** a 50 MB workbook query returns bounded schema, sample, and paging through `query_table` (fixture tests cover several sheets, a join across sheets and an empty sheet, part of [#63](https://github.com/amaldevice/Sasmita/issues/63)); a Python fallback runs in the hidden Untrusted window with no network and no host filesystem; and the S4 gate is recorded.

### Image input, paste/drop and lightbox (#66, #70, part of [#63](https://github.com/amaldevice/Sasmita/issues/63))

- **Requirement:** images attach through one bounded, app-owned import path — native picker, clipboard paste, or files dropped on the composer (TAD §15). Raw bytes stay in the media store; SQLite, canonical history and IPC carry only opaque media IDs and preview URLs. A turn may hold several images, shown as a grid; a sent image opens in a lightbox reachable by keyboard and dismissed with Esc; off-screen media unloads under the artifact lifecycle rule. [Ticket #66](https://github.com/amaldevice/Sasmita/issues/66) shipped picker import and provider image blocks; [#70](https://github.com/amaldevice/Sasmita/issues/70) adds paste, drop, multiple images and the lightbox.
- **Current:** `desktop.Bindings.AttachMedia` accepts a bounded base64 byte payload, writes it to a temp file and calls the same `media.Service.ImportPaths` used by the picker. The renderer reads clipboard/drop `File` bytes only for that call; neither localStorage nor the DOM keeps the bytes. `Composer.svelte` shows a visible drop target, the bubble renders a grid of app-owned `media://` previews, and `shortcut()` closes the lightbox on Esc. `mediaVisibility.ts` parks off-screen images and restores the same preview URL when they re-enter. Seam 1: `tests/integration/media_seam1_test.go`, `tests/integration/paste_media_seam1_test.go`; seam 2: `frontend/tests/attach-image.spec.ts`, `frontend/tests/paste-lightbox.spec.ts`.
- **Done when:** pasted, dropped and picked bytes deduplicate to the same media ID; a multi-image bubble stays renderable after restart with no base64 in IPC or history; the lightbox opens by keyboard and closes with Esc; and off-screen images unload and reload without losing their descriptor.

### MCP

- **Requirement:** official Go MCP SDK behind `ToolRegistry` and `MCPManager` (TAD §10.3). Add/edit/remove servers, enable/disable, and test connection. STDIO and Streamable HTTP transports. Discover tools only after explicit connection; bind each tool to a permission profile and output/time limits; terminate local processes on disable or exit; apply startup/call/idle timeouts, concurrency caps, and cancellation; treat descriptions and results as data; require explicit consent before sending private data; show connection status and actionable errors; keep secrets in the OS credential store with only references in SQLite. Tables: `mcp_servers`, `mcp_tool_cache`.
- **Current:** [#80](https://github.com/amaldevice/Sasmita/issues/80) ships the official Go SDK behind `internal/mcp.Manager` with the disabled-by-default add → test → enable → call → disable → remove lifecycle over STDIO, the `mcp_servers` / `mcp_tool_cache` tables (migration 017) and Keychain-only secrets. [#81](https://github.com/amaldevice/Sasmita/issues/81) wires cached tools into `find_tools`/`call_tool` through `RegisterDiscovery`: each tool carries a `source`/`egress` label and its server's permission profile; the policy broker gates risky calls and network egress through the existing approval card; the dispatcher and registry bound concurrency, timeouts, cancellation and output. Tool descriptions and results stay DATA, never instructions. [#82](https://github.com/amaldevice/Sasmita/issues/82) adds the Streamable HTTP transport with header-based auth: the Keychain envelope supplies request headers, the endpoint reuses migration 017's `command` column (no new migration), and the JSON config gains an optional `mcpServers` section that seeds disabled servers without overwriting edited ones and rejects raw secrets. Enabling a server mid-conversation does not refresh the frozen index until a new service is built; MCP Apps and secrets sent to remote servers remain open. All three are part of the next-phase spec [#63](https://github.com/amaldevice/Sasmita/issues/63). Seam 1: `tests/integration/mcp_stdio_seam1_test.go`, `tests/integration/mcp_tools_seam1_test.go` and `tests/integration/mcp_http_seam1_test.go`; config seeding and raw-secret rejection are in `internal/configfile/config_test.go`.
- **Done when:** the add → test → enable → disable → disconnect cycle passes for both transports against fake servers; secrets are absent from SQLite; server processes terminate on disable and exit; unknown servers stay disabled; discovered tools are findable and callable under policy with consent, bounded output and cancellation. Still open: UI fields for adding an HTTP URL and an explicit consent step before private data reaches a remote server.

### Custom Modes and permission scopes (#83, part of [#63](https://github.com/amaldevice/Sasmita/issues/63))

- **Requirement:** user-defined Modes with an explicit tool set, scope, and policy, alongside the built-ins (TAD §10, §22 Phase 4).
- **Current:** [#83](https://github.com/amaldevice/Sasmita/issues/83) persists user Modes in `user_modes` (migration 019): name, instructions, a sorted/deduplicated JSON array of explicit built-in and MCP tool IDs, workspace scope (`none`/`attached`/`project`) and a permission profile. Settings › Custom Modes creates, edits, duplicates and deletes them; the five built-ins stay read-only in `internal/modes/catalog.go` and the fixture parity test is unchanged in substance. `modes.Resolver` overlays user Modes for `appsvc.ListModes`/`Select`, so they appear in the Mode chip and keep the re-read warning on switch. At call time the run passes the active Mode's tool set through `agent.Request` → `runtime.ApprovalRequest` → `policy.Request`; policy denies any built-in or MCP tool outside that set with a plain-language reason before the normal matrix. A user Mode's workspace further narrows tool roots to no folder, attached files only, or the project. Desktop DTOs, `desktop.Bindings`, the MyGo shell, and both fake and real IPC carry the commands. Seam 1: `tests/integration/custom_modes_seam1_test.go` and `internal/policy/mode_toolset_test.go`; seam 2: `frontend/tests/custom-modes.spec.ts`. Built-in tool schemas and MCP descriptions remain data, never instructions.
- **Done when:** a user-created Mode with an explicit tool set and scope is selectable, and tools outside that set are denied by policy.

## Phase 5 — long-form and coding

### Long-form generation

- **Requirement:** a generation task has its own ID, plan, section states, token/cost budget, and artifact IDs (TAD §12). Each section is persisted when complete; active context holds the outline, local section requirements, a continuity summary, and selected references instead of every previous paragraph. Provide pause/resume, cancel, regenerate section, rewrite selection, continue, and export. Store versions rather than overwriting approved work; clamp budgets to provider capability and safety limits; continue from partial output only through a controlled flow.
- **Current:** [#86](https://github.com/amaldevice/Sasmita/issues/86) ships the core workflow: `generation_tasks` + `generation_sections` (migration 018), a `context.Summary`-shaped continuity summary and `modes.EstimateSwitch` preflight, a token budget clamped to a provider-advertised context window, pause/resume/cancel, and recovery of an interrupted report through `appsvc.RecoverStaleRuns`. The report view shows outline approval, per-section state and budget. [#87](https://github.com/amaldevice/Sasmita/issues/87) adds section approval, regenerate, rewrite-selection, continue and versioned export: every edit appends an immutable artifact version through `artifacts.Service`, so an approved version is never overwritten. The report view exposes each action and shows the current version; desktop DTOs and both fake and real IPC carry them. Both tickets belong to the next-phase spec [#63](https://github.com/amaldevice/Sasmita/issues/63). No new migration was needed: #87 reuses migration 018's tables and the existing artifact/version tables from migration 013.
- **Done when:** a long report interrupted mid-run restores completed sections, resumes at the next queued section, and exports a versioned artifact without overwriting approved versions. Interruption/restart is covered by Go seam 1 (`tests/integration/longform_seam1_test.go`); editing, version preservation and versioned export are covered by Go seam 1 (`tests/integration/longform_edit_seam1_test.go`) and Playwright (`frontend/tests/report.spec.ts`). The cost/latency budget is measured but not yet a hard CI gate.

### Mode Coding and Seatbelt shell

- **Requirement:** structured operations preferred over raw commands. When an executable is invoked: fixed path or allowlist, argument array, clean environment, working-directory scope, timeout, output cap, and cancellation (TAD §15.4). The shell is opt-in inside Mode Coding under `/usr/bin/sandbox-exec` with `(deny default)`, writes limited to workspace and temp, `.git` read-only, network off, and per-command allow/ask/deny (TAD §5, ADR-0005).
- **Current:** no shell. ADR-0005 keeps it disabled; there is no unsandboxed fallback.
- **Done when:** the Seatbelt allow/deny cases pass with network and out-of-workspace writes denied, and the Mode remains disabled when `sandbox-exec` is unavailable.

## Phase 6 — advanced capabilities

### Code Mode `run_script`

- **Requirement:** a fixed `run_script` tool executes model-written JS in QuickJS-WASM with an empty filesystem; host functions go through the tool dispatcher only (TAD §10.4). Per-tool concurrency, per-call timeout, script deadline and output cap, per-call policy with batched approvals, and egress labels. The tool description never contains the tool catalog. Off by default and enabled only for models that pass S3.
- **Current:** the dispatcher is designed for reuse by `run_script`; the tool itself is absent.
- **Done when:** a script calling N tools respects concurrency caps, deadline, output cap, batched approvals, and egress labels; filesystem and network are unreachable; the tool stays off for models that fail S3.

### MCP Apps

- **Requirement:** server-provided UI rendered as a third-party trust domain in an isolated frame with a narrow message bridge (TAD §12A.10). No host DOM, app state, cookies, Keychain, filesystem, MyGo IPC, or native APIs. Network deny by default. Validate origin, source window, message schema, and resource identity. No top navigation, popups, clipboard, downloads, or external links without explicit policy. UI-to-tool requests pass through the normal broker. Deferred until the WebView isolation and bridge threat-model spike passes.
- **Current:** disabled; no isolation spike has passed.
- **Done when:** a packaged-app test proves no frame message reaches Go, CSP and network policy hold, and the isolation spike is recorded. Until then the capability stays disabled.

### AI-powered artifacts

- **Requirement:** a bounded write → validate → reject with reason → revise loop for model-written artifacts, preserving previous versions ([ticket #84](https://github.com/amaldevice/Sasmita/issues/84), part of [#63](https://github.com/amaldevice/Sasmita/issues/63)).
- **Current:** create/edit/rewrite store immutable versions. A rejected source comes back to the model as a tool result carrying the plain-language reason and an attempt hint, at most three attempts per artifact per run. Accepted revisions append new versions; a rejection never overwrites the last valid one. When the limit is reached an `artifact.rejected` RunEvent shows the reason beside the artifact (`ToolActivity.Error` also carries it), without rewriting canonical history. Seam 1: `tests/integration/artifact_revise_seam1_test.go`; seam 2: `frontend/tests/artifact-revise.spec.ts`. Attempt counts are scoped to a run and are not persisted across a resumed run; no schema migration was added.
- **Done when:** an invalid model-written artifact is rejected with a reason and revised within a bounded attempt limit, with earlier versions intact.

### Vector retrieval and memory

- **Requirement:** FTS first; embeddings only when an evaluation shows a meaningful improvement over FTS (TAD §16). Retrieval is optional, lazy, and process-independent when resource costs warrant it. Every item carries provenance, timestamp, project scope, and relevance rationale. Table: `memory_items`.
- **Current:** SQLite FTS conversation search ships; `memory_items` and embeddings do not exist.
- **Done when:** an evaluation records a measurable improvement over FTS, and optional retrieval returns scoped items with provenance, timestamp, and relevance rationale.

### Multi-agent

- **Requirement:** multi-agent orchestration remains optional. Launching a swarm for every request is an explicit non-goal (TAD §6).
- **Current:** no orchestration layer.
- **Done when:** an opt-in multi-agent run is bounded by a task budget and the default path stays single-agent.

## Cross-cutting gaps

### Web search hardening and observability (#115, #116, #117)

- **Requirement:** Search results are untrusted data, never instructions (TAD §11.6, §15). The static system prefix stays byte-identical so prompt caching holds (ADR-0001), and every web search call is observable in Diagnostics without persisting query text.
- **Current:** [#116](https://github.com/amaldevice/Sasmita/issues/116) adds an explicit provenance marker to the tool result and a closed, labelled data block in the derived active context; canonical history is unchanged. [#117](https://github.com/amaldevice/Sasmita/issues/117) appends one `websearch_usage` row per call with provider, Egress from the configured base URL, result count, and a typed outcome, then aggregates by provider and day in both locales. Estimated and measured figures are labelled.
- **Done when:** an injected excerpt produces neither a tool call nor an approval and never enters the static instruction; an Approval bound to a query is stale when the query changes; a tool-registry seam drives success, quota, and budget calls through to the Diagnostics report with no query text in storage.

### Conversation deletion (#76, part of #63)

- **Requirement:** an explicit user action deletes one conversation with its messages, runs, approvals, checkpoints, artifacts and media; shared content-addressed media survives while another conversation still references it, and Sasmita never deletes history on its own (user stories 43–44 in [#63](https://github.com/amaldevice/Sasmita/issues/63)).
- **Current:** [#76](https://github.com/amaldevice/Sasmita/issues/76) adds a confirmed delete action to the conversation menu, with ID/EN copy naming what will be removed. The typed `DeleteConversation` binding runs through `desktop.Bindings` → `appsvc.DeleteConversation` → one repository transaction: existing foreign keys cascade messages, runs, run events, usage, media, and generation rows, while approvals, checkpoints and the artifact mirror are deleted explicitly. Artifact and media files are removed after commit only when no other conversation references them; the sidebar and search read models refresh immediately. No migration was added.
- **Done when:** Go seam 1 (`tests/integration/delete_conversation_seam1_test.go`) leaves no owned row or file and keeps shared media/artifacts; Playwright (`frontend/tests/delete-conversation.spec.ts`) covers confirmation, cancel, sidebar and search updates in ID and EN.

### Backup, restore, and data lifecycle ([#77](https://github.com/amaldevice/Sasmita/issues/77), part of [#63](https://github.com/amaldevice/Sasmita/issues/63))

- **Requirement:** consistent snapshot of database and artifact files, user-facing export and deletion, retention controls, and no automatic deletion of session history (TAD §13). Encryption at rest is evaluated only after backup/restore exists.
- **Current:** WAL and versioned migrations ship. [#77](https://github.com/amaldevice/Sasmita/issues/77) ships `internal/backup`: one `tar.gz` with a `VACUUM INTO` database copy, the artifact and media directories, and a manifest (schema version, app version, counts, SHA-256 per file). Restore extracts into a fresh directory, verifies checksums and record counts, runs migrations forward, then swaps each path with an atomic rename; a damaged or foreign archive is refused with one plain message and leaves live data untouched. Settings › Data shows bytes used by history, artifacts and media and offers backup/restore through `desktop.Bindings` and fake IPC. Ticket [#78](https://github.com/amaldevice/Sasmita/issues/78) adds the automatic pre-migration snapshot: on startup with pending migrations, `backup.OpenWithAutoSnapshot` writes an archive under `<data dir>/automatic-backups/` before the first migration, keeps the last three `auto-*.tar.gz` files and never prunes user-made backups (even in that folder); a failed snapshot returns a plain error and stops the upgrade. [#79](https://github.com/amaldevice/Sasmita/issues/79) (part of [#63](https://github.com/amaldevice/Sasmita/issues/63)) ships conversation export from the conversation menu: the shell asks for a folder, then writes `conversation.md` with relative links plus the referenced media bytes and artifact versions. Canonical history is read-only throughout; no migration was added for either ticket. A confirmed per-conversation deletion already exists ([#76](https://github.com/amaldevice/Sasmita/issues/76)). History is never deleted automatically.
- **Done when:** a restore of a snapshot taken before a migration reproduces conversations, approvals, artifacts and media; a pending migration is preceded by an automatic snapshot and a failed snapshot prevents the migration; export and deletion are reachable in Settings; history is never deleted automatically. Deletion is covered by Go seam 1 (`tests/integration/delete_conversation_seam1_test.go`) and Playwright (`frontend/tests/delete-conversation.spec.ts`); export is covered by Go seam 1 (`tests/integration/export_seam1_test.go`, which checks the Markdown, links and copied files) and Playwright (`frontend/tests/export.spec.ts`); backup/restore is covered by a Go seam test that restores a pre-migration snapshot and finds conversations, an approval, artifact bytes and an imported image intact; the automatic snapshot order, failure path and retention are covered by `internal/backup/autosnapshot_test.go` and `shell/mygo/main_test.go`.

### Native tray and menu (#85, part of #63)

- **Requirement:** the MyGo spike must prove tray and menu alongside IPC, window lifecycle, file dialogs, permissions, and packaging (TAD §4; user stories 66–67 in #63).
- **Current (#85):** the shell installs App, Edit, View, Window and Help menus with standard roles/accelerators, plus a tray item reusing `shell/mygo/resources/icon.png`. New chat and Open window route through `internal/desktop` bindings and the shell's window seam; the tray badge counts waiting approvals via `ListPendingApprovals`, refreshing when an approval notification arrives and when the window is shown or focused. `shell/mygo/menu_test.go` exercises the labels, roles, accelerators, routed actions and badge wiring without native UI. A `sasmita:native-new-chat` DOM event lets the renderer select the chat the shell created; packaged-app menu-bar placement still needs a manual check.
- **Done when:** tray and menu actions are wired through `internal/desktop` and exercised by the shell seam.

### App home and cross-platform state (part of [#63](https://github.com/amaldevice/Sasmita/issues/63))

- **Requirement:** one canonical app home per user — `~/.sasmita` on macOS and Linux, `%USERPROFILE%\.sasmita` on Windows — holding `config.json`, `sasmita.db`, `artifacts/`, `media/`, `automatic-backups/` and the `.migrated-v1` marker. `SASMITA_HOME` overrides the home and must be absolute; the older `SASMITA_DB_PATH` and `SASMITA_CONFIG` overrides keep working and config precedence is unchanged. Secrets go through the `secrets.Store` port to macOS Keychain, Windows Credential Manager and Linux libsecret (`secret-tool`); raw secrets never enter config, SQLite or logs.
- **Current:** path resolution and the credential backends are platform-ready. On first run an existing `os.UserConfigDir()/Sasmita` directory is copied into the new home after a backup snapshot is written; the legacy directory is kept for rollback and `.migrated-v1` makes the copy one-time. A failed backup stops startup. Packaged Windows and Linux builds, MyGo/WebView/tray checks and auto-update/notarization remain open (issue #14).
- **Done when:** path-resolution tests create the documented layout on each platform and `SASMITA_HOME` overrides it, an existing v1 install migrates once with a verified backup and an intact rollback copy, and packaged Windows/Linux smoke checks pass before either platform is called released.

## Gate evidence

Gate definitions live in [spike-plan.md](spike-plan.md); automated coverage is summarised in [FEATURE.md](../FEATURE.md). The table records **status only**.

| Gate | Status |
|---|---|
| Golden prefix, both adapters | Closed by seam-1 tests |
| ≥80% cache hit from turn 3 on DeepSeek/OpenRouter | Partial — Orvix `deepseek-v4.1-flash` 93.5% over 30 turns; DeepSeek direct and OpenRouter open; see [S2](benchmarks/s2-adapters-cache.md) |
| RSS idle ≤150 MB, chat ≤250 MB, startup ≤2 s | Open — see [packaged build](benchmarks/package-build-final.md) |
| WKWebView CSP and bridge isolation | Open — see [ticket 28](benchmarks/ticket-28-artifact-isolation.md) |
| Freeze detection and UI recovery ≤5 s in packaged app | Open — see [ticket 29](benchmarks/ticket-29-live-artifacts.md) |
| `find_tools`/`call_tool` ≥90%, visual-first ≥90% | Defined, not measured — live harness with the 20+20 fixed prompts and thresholds exists behind `//go:build live`; marking and feature-off wiring verified with fake providers. See [S3](benchmarks/s3-tool-visual.md) and #88 |
| Pyodide cold start ≤3 s, idle shutdown, OOM isolation | Open — Phase 4 |
| Seatbelt allow/deny cases | Open — Phase 5 |
| MCP add/test/enable/disable/disconnect | Both transports implemented (#80 STDIO, #82 Streamable HTTP) with fake-server seam tests; policy-gated discovery/calls, consent, caps and cancellation covered by #81 seam 1; mid-conversation enable refresh and UI URL fields remain open — part of [#63](https://github.com/amaldevice/Sasmita/issues/63) |
| Long-form pause/resume/sections | Partial — persisted sections, token budget, pause/resume including restart covered by #86 seam tests; regenerate/rewrite/continue and versioned export shipped in #87 with immutable versions and seam tests |
| Prompt injection, output bombs, MCP responses, GenUI XSS, cross-origin MCP App injection | Partial — TAD §20 MCP descriptions/results and output bombs covered by #81 seam 1; path traversal, approval binding, cancellation and restart covered; document injection, GenUI XSS and cross-origin MCP App injection remain open |

## Open decisions

| Decision | Recorded when |
|---|---|
| Default provider for users without an API key | Recorded in [ADR-0008](adr/0008-default-provider.md): no bundled provider; bring your own key or use a detected local server ([#63](https://github.com/amaldevice/Sasmita/issues/63)) |
| Web search provider | Recorded in [ADR-0006](adr/0006-web-search-fallback-chain.md): TinySearch → Tavily → Exa → Parallel, BYOK keys in Keychain, explicit egress label, and a degraded answer on total failure |
| PDF/DOCX/XLSX parsing library | Recorded in [ADR-0007](adr/0007-parsing-libraries.md): pure-Go PDF text layer (`ledongthuc/pdf`, BSD-3-Clause), DOCX `word/document.xml`, excelize for XLSX; OCR out of scope (#63, #73) |
| `run_script` threshold per model | S3 defines the threshold and the enablement policy |
| "Limited support" model marking | Defined by #88: per-model flag in config/model metadata, mirrored to the model list and Mode chip; flagged models lose `find_tools`/`call_tool` and visual-first. Live per-model results still open — [S3](benchmarks/s3-tool-visual.md), parent #63 |
| Encryption at rest (SQLCipher) | Evaluated after backup/restore; an ADR records the decision |
| A2UI / AG-UI adapters | A second frontend or interoperability requirement is recorded; until then `sasmita.ui/v1` is the only contract |
