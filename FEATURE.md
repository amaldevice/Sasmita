# Features

This is the inventory of Sasmita's current early-preview build. It describes shipped behaviour, not planned work. Release notes live on [GitHub Releases](https://github.com/amaldevice/Sasmita/releases/latest); the current architecture map is [docs/architecture.md](docs/architecture.md), locked decisions live in [docs/adr/](docs/adr/), and [SASMITA_TAD_v0.3.0.md](docs/SASMITA_TAD_v0.3.0.md) is the historical design baseline.

## Conversations

- Streaming answers with cancel, persisted locally, and recovered as interrupted after an app restart.
- Conversation search by title and message text (SQLite FTS5).
- Rename conversations and move them into projects.
- Projects define the folder roots available to file tools. A conversation without a project sees only its attachments; no folder access is granted implicitly.
- Native file picker: attach files as chips, scoped to the message and run.
- Sidebar with New chat, Search, Projects, Artifacts, and recent conversations; collapse to a 64 px rail with the button or ⌘\\.
- Every recent conversation carries a per-row ⋯ menu — rename in place, move to a project, export, and delete behind the same confirmation as the header menu — for any chat, not only the open one, and from any view.
- A run waiting or finishing in another conversation shows a sidebar badge; macOS notifications fire only while the app is not frontmost.

## Modes and providers

- Modes available now: Chat, Riset, Penulisan. Analis Data and Coding are listed as coming later and cannot be selected.
- Multiple provider profiles: OpenAI-compatible, Anthropic-compatible, and local endpoints. Each stores a base URL and a Keychain-backed secret reference. A profile may pick the key header (Bearer, x-api-key, or Azure's api-key), add non-secret extra headers, or have no key at all for a local server.
- ACP agent profiles (kind `acp`): an external subscription-backed CLI agent (Codex, Claude, OpenCode, Gemini, … via Omniflow-ACP v0.2.0) answers as the provider. No base URL or API key is stored — the CLI uses its own local login/subscription and executes its own tools; Sasmita's built-in tool dispatcher never runs on ACP turns.
- ACP v1 constraints: no prompt-caching guarantees (every turn replays the active context); sessions are ephemeral, so crash recovery replays turns from canonical history. `acp-stdio` adapters show interactive approval cards (Allow once / Deny only, never Always allow), forward attached images, and report token usage; `cli` adapters are headless — no approval interception, no images, no usage. Long-form Reports cannot use an ACP profile.
- Connecting an ACP agent is guided: Settings › Connections presets are detected from PATH on this machine (missing binaries are marked and cannot be selected in chat), install and sign-in open the fixed official commands in the user's own terminal — Sasmita never performs the sign-in or sees credentials — and "Check again" re-detects the agent and reloads the models the signed-in account offers, which are tier-scoped. The same agents are offered during onboarding.
- Test connection failures for ACP agents are coded (binary missing / not signed in / unknown adapter) and shown in the UI language with the binary named and the next step.
- An optional JSON config file seeds provider profiles and model lists at startup; keys stay in the Keychain via `secretRef` or `apiKeyEnv`, never in the file.
- Test connection returns plain-language results; model capability (tools, vision, context size) is shown as known or unknown.
- Mode and model chips in the composer. Switching past roughly 4,000 tokens warns about the re-read cost; switching providers preserves canonical history while dropping provider-specific content blocks.
- First run offers detection of local Ollama and llama.cpp endpoints and a **Use an API** path. Detected endpoints are never presented as already tested, and four example prompts seed an empty chat.

## Agent tools and approvals

- Built-in tools: calculator, project/attachment file reader, bounded search over conversations and files, artifact writer, artifact create/edit/rewrite, and `websearch` with a configurable provider chain of own-key and opt-in keyless providers.
- Discovery meta-tools: `find_tools` ranks enabled tools from a local index under a size cap; `call_tool` validates the real tool's schema before execution; `load_skill` returns skill content as a tool result.
- Each tool carries a risk level, timeout, output cap, and egress label; file roots come from the conversation's project and attachments.
- One-line activity summary above each answer expands into a timeline of steps, distinguishing proposed from executed tool calls.
- Approvals offer Allow once, Always allow in this project, and Deny. A decision is bound to the exact arguments and policy snapshot, and is revalidated at resolve time and on resume after restart. Web search adds "Allow for this conversation" and treats results as untrusted data, never instructions.
- Cancellation stops a streaming run; an interrupted run offers a Continue action.

## Skills

- Custom skills are `SKILL.md` packs the user can author, import, activate from the composer's `/` picker as chips, or let the model load on demand. Only the catalog (name + description) enters context by default; an activated pack's body follows.
- Skill sources are the user's own `~/.sasmita/skills`, the shared `~/.agents/skills` tree behind an opt-in toggle in the Skills drawer, and project trees after the user trusts that root. Scanning is cached, so toggling the global source is instant.

## Visual answers

- Visual-first order: a UI block or artifact streams first, then the paragraph explanation. Simple answers remain text-only.
- UI blocks: chart, table, Mermaid diagram, KPI view, and math, using Sasmita's own components. Sliders, tabs, and toggles update locally without a model call; invalid specs fall back to text with a short reason and re-render from stored spec after reopen.
- Sandboxed artifacts: immutable versions with create/edit/rewrite, served from an `artifact://` handler with `sandbox allow-scripts; default-src 'none'; connect-src 'none'`. The frontend bridge accepts only a whitelisted message set: resize, error report, save/load state, bounded data requests, and suggested prompt.
- Artifact lifecycle: up to two live artifacts and one WebGL artifact. They auto-run when visible, park as cards when off-screen, and show a frozen state with Retry, Open in separate window, and View code if they hang. State is preserved across park and restart within a 32 KB cap.
- Artifacts library lists saved artifacts; an artifact can open beside the chat and go full screen, with Esc to exit.
- Answer formats: one column, visual on top with two text columns below, or side by side. Chat and Baca (reading) views differ in rail and column width.

## Context, cost, and persistence

- Requests are built append-only with deterministic JSON and a stable session key so provider prompt caching keeps hitting.
- Automatic compaction near the context budget plus a manual control in Settings; canonical history is preserved and recent turns stay verbatim.
- Per-answer usage popover shows input/output tokens, cache-hit rate, and estimated cost. An optional setting keeps the usage line visible. Diagnostics aggregates usage per model and per day, flags cache-rate drops, and shows web search calls and degraded outcomes by provider and by day.
- SQLite with WAL and versioned migrations stores conversations, runs, approvals, artifacts, and usage. History, artifacts, and settings remain on the device; `SASMITA_DB_PATH` relocates the database.

## Platform and accessibility

- macOS 12 or later on Apple Silicon, distributed as an ad-hoc signed DMG.
- Full Indonesian and English copy, dark default theme with a light option, and reduced-motion behaviour.
- API keys are stored in the macOS Keychain; only secret references appear in SQLite. Remote requests are marked in the UI, and risky tool calls require approval.

## Verification status

- Covered by automated checks: Go unit and seam-1 integration tests, Playwright seam-2 tests (`frontend/tests/`), `svelte-check`, the CSS motion lint (`npm run lint:css`), frontend build, and an arm64 cross-compile in CI.
- Still manual on the packaged app: WKWebView enforcement of the artifact CSP and bridge isolation, real freeze detection and reload recovery, per-iframe memory, idle/chat RSS, and startup time. Evidence and remaining checks are in `docs/benchmarks/`.
- Not in this build: Windows/Linux, auto-update, and Developer ID notarization. (MCP servers, Data Analyst Mode with spreadsheet/PDF parsing, and long-form generation ship in this build — see the sections above.)
