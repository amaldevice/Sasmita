# Using Sasmita

This is a guide to the interface. For a checkable list of shipped capabilities, see [FEATURE.md](../FEATURE.md).

## The chat surface

- The sidebar has New chat, Search, Projects, Artifacts, and recent conversations. A badge marks a run in another conversation that is waiting for approval or has finished.
- Collapse the sidebar to a 64 px rail with the button or **⌘\\**. In the rail, the Sasmita mark is the expand control.
- **Search** finds conversations by title and by message text. Rename a conversation or move it into a project from the sidebar.
- A conversation without a project has no folder access; only files you attach are visible to file tools.

## Composer and answers

- The composer carries the Mode and model chips plus attachments. Switching past roughly 4,000 tokens warns about the full-price re-read; switching providers preserves canonical history while dropping provider-specific blocks.
- A simple question gets a text answer. A concept or process question streams a **UI block** or **sandboxed artifact** first, then the explanation.
- Answer formats are one column, visual on top with two text columns below, or side by side. **Chat** and **Baca** switch reading width; artifacts can open beside the chat and go full screen (**Esc** exits).
- UI blocks include chart, table, Mermaid, KPI, and math. Sliders, tabs, and toggles update locally without another model call.
- Sandboxed artifacts are immutable versions. They auto-run while visible, park as cards off-screen, and show a frozen state with Retry, Open in separate window, and View code if they hang.

## Activity, tools, and approvals

- A one-line activity summary above each answer expands into a timeline. Proposed tool calls are visually distinct from executed ones.
- Built-in tools include a calculator, bounded project/attachment file reader, conversation/file search, and artifact writers. Meta-tools `find_tools` and `call_tool` let the model reach other enabled tools under the same policy.
- Risky actions pause at an approval card: **Allow once**, **Always allow in this project**, or **Deny**. The decision is bound to the exact arguments and revalidated on resume after restart.
- A cancelled run stops streaming; a run interrupted by quitting the app offers Continue.
- ACP agent profiles answer through an external subscription CLI instead of Sasmita's built-in tools: its tool steps appear on the timeline as already executed, and each permission request pauses at an approval card offering **Allow once** or **Deny** only. `acp-stdio` agents support interactive approval, attached images, and token usage; `cli` agents run headless without them. ACP turns never use prompt caching, sessions are ephemeral (a crash replays the turn from history), and long-form Reports are unavailable with an ACP profile.

## Settings and diagnostics

- Settings holds theme (dark by default, light available), language, connection profiles, manual compaction, and diagnostics.
- Hover an answer for input/output tokens, cache-hit rate, and estimated cost. A setting keeps the usage line visible. Diagnostics aggregates by model and day and flags cache-rate drops.
- Native notifications fire only when the app is not frontmost.

## Privacy

- Remote requests are marked in the interface. Risky tool calls require approval before execution.
- API keys stay in the macOS Keychain; only references are stored in SQLite.
- Sandboxed artifacts run in an isolated frame with network access disabled by policy. Packaged-app verification of WKWebView isolation is recorded in [docs/benchmarks/](benchmarks/).

## Next

- [Getting started](getting-started.md) — install, build, and first run
- [Configuration](configuration.md) — provider profiles and model files
- [Current features](../FEATURE.md) — full inventory and verification status
