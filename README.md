# Sasmita

Sasmita is a local-first AI workspace for macOS. Ask a question and get an interactive visual with the explanation underneath. Conversations, artifacts, and settings stay on your Mac; you choose the model provider.

The current build is an early preview published on [GitHub Releases](https://github.com/amaldevice/Sasmita/releases/latest). macOS on Apple Silicon is supported first; Windows and Linux are planned for a later release.

## Features

- **Visual-first answers.** Interactive UI blocks and sandboxed artifacts appear before the written explanation.
- **Your provider, your data.** OpenAI-compatible, Anthropic-compatible, or local endpoints; conversation history and artifacts stay on your Mac.
- **Agent with approvals.** Bounded built-in tools, an expandable activity timeline, and approvals before risky actions.
- **Long-session workflow.** Conversation search, projects, compaction, restart recovery, and visible token/cache/cost figures.
- **Bilingual interface.** Full Indonesian and English copy, dark and light themes, and reduced-motion support.

The complete current inventory — tools, Modes, artifact lifecycle, and verification status — is in [FEATURE.md](FEATURE.md).

## Requirements

- macOS 12 or later on Apple Silicon
- An OpenAI-compatible or Anthropic-compatible endpoint, or a local model server
- No Sasmita account is required

## Install

Download the `.dmg` from [Releases](https://github.com/amaldevice/Sasmita/releases/latest), move `Sasmita.app` to **Applications**, and right-click → **Open** on first launch (the app is ad-hoc signed). Installation is complete when the welcome screen appears.

For Gatekeeper fallback, checksum verification, and source builds, see [Getting started](docs/getting-started.md).

## Quick start

1. Choose a language on the welcome screen, or **Skip for now** to explore the chat first.
2. Connect a provider with **Use an API**, or seed one from a [config file](docs/configuration.md). The key goes to the OS credential store.
3. Pick a Mode and model in the composer, attach a file if needed, and send your message.

The full first-run walkthrough is in [Getting started](docs/getting-started.md).

## Documentation

| If you want to… | Read |
|---|---|
| Install, build, or complete a first run | [Getting started](docs/getting-started.md) |
| Understand the chat surface, artifacts, approvals, and settings | [Using Sasmita](docs/using-sasmita.md) |
| Add providers, model files, or environment variables | [Configuration](docs/configuration.md) |
| See exactly what ships and what is verified | [FEATURE.md](FEATURE.md) |
| See what TAD v0.3 still leaves open | [Development gaps](docs/development.md) |
| Understand product intent and terminology | [PRODUCT.md](PRODUCT.md) and [GLOSSARY.md](GLOSSARY.md) |
| Review design and locked decisions | [DESIGN.md](DESIGN.md), [TAD v0.3](SASMITA_TAD_v0.3.0.md), and [ADRs](docs/adr/) |
| Follow repository conventions | [Agent conventions](docs/agents/) |

The full documentation index is [docs/README.md](docs/README.md).

## Privacy and data

- App home: `~/.sasmita/` (`%USERPROFILE%\.sasmita\` on Windows), holding `sasmita.db`, `artifacts/`, `media/`, and `config.json`. Set `SASMITA_HOME` (absolute) to move it; `SASMITA_DB_PATH` and `SASMITA_CONFIG` still work.
- API keys live in the OS credential store — macOS Keychain, Windows Credential Manager, or Linux libsecret (`secret-tool`); only secret references are stored in SQLite.
- Requests sent to a remote provider are marked in the interface. Risky tool calls require approval before execution.
- Sandboxed artifacts run in an isolated frame with network access disabled by policy.

## Scope

Sasmita v1 covers core chat, the agent runtime, and visual answers on macOS. MCP, the Data Analyst Mode with spreadsheet and PDF parsing, long-form generation, Windows and Linux builds, auto-update, and Developer ID notarization are planned for later releases. App-home path resolution and the credential backends are platform-ready; packaged Windows/Linux builds, MyGo/WebView/tray checks and release gates stay open (issue #14). Packaged-app checks for WKWebView isolation and memory targets are recorded in [`docs/benchmarks/`](docs/benchmarks/).

## License

MIT — see [LICENSE](LICENSE). Third-party dependencies and their licenses are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
