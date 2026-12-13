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

## Providers

Connect a provider in Settings with **Use an API**, or seed one from a config file. API keys go to the OS credential store (macOS Keychain) — never into the config file.

There are three provider kinds:

| Kind | Use it for | Config |
|---|---|---|
| `openai-compatible` (default) | OpenAI, OpenRouter, Gemini, Azure, Ollama, … | `baseUrl` + key |
| `anthropic-compatible` | Anthropic-style endpoints (e.g. Moonshot/Kimi) | `baseUrl` + key |
| `acp` | Local agent CLIs via Omniflow-ACP (e.g. Codex) — uses the CLI's own login, no API key | `acpAdapter` or `acpCommand` |

Example `config.json`:

```json
{
  "providers": {
    "openrouter": {
      "baseUrl": "https://openrouter.ai/api/v1",
      "apiKeyEnv": "OPENROUTER_API_KEY"
    },
    "ollama": {
      "baseUrl": "http://localhost:11434/v1",
      "models": [{ "id": "qwen3:8b" }]
    },
    "codex": {
      "kind": "acp",
      "acpAdapter": "codex-acp",
      "acpModel": "gpt-5"
    }
  }
}
```

Notes:

- Local servers (Ollama, llama.cpp, LM Studio) need no key — leave the key empty.
- Models listed in the config appear first in the composer; live provider models are appended automatically.
- Full reference (every field, auth headers, credential-store how-to, environment variables): [Configuration](docs/configuration.md).

## Documentation

| If you want to… | Read |
|---|---|
| Install, build, or complete a first run | [Getting started](docs/getting-started.md) |
| Understand the chat surface, artifacts, approvals, and settings | [Using Sasmita](docs/using-sasmita.md) |
| Add providers, model files, or environment variables | [Configuration](docs/configuration.md) |
| Understand how Sasmita is built today | [Architecture](docs/architecture.md) |
| See exactly what ships and what is verified | [FEATURE.md](FEATURE.md) |
| Understand product intent and terminology | [PRODUCT.md](PRODUCT.md) and [GLOSSARY.md](GLOSSARY.md) |

The full documentation index is [docs/README.md](docs/README.md).

## Contributing

Want to contribute? Read these first:

| If you want to… | Read |
|---|---|
| Review design and locked decisions | [DESIGN.md](DESIGN.md), [Architecture](docs/architecture.md), [TAD v0.3 (historical baseline)](docs/SASMITA_TAD_v0.3.0.md), and [ADRs](docs/adr/) |
| See what is still open | [Development gaps](docs/development.md) |

Local git hooks live in `.githooks/`. Activate them once per clone:

```bash
git config core.hooksPath .githooks
```

`pre-commit` runs the fast staged-file guard in `scripts/ci/verify-local.sh` (conflict markers, oversized files, protected `.github/workflows/`, `gofmt`, frontend types/CSS lint/oxfmt format check, and the TLA+ formal checks when their areas change). Frontend formatting is oxfmt (`.oxfmtrc.json`); run `npm run fmt` to apply it. `pre-push` runs the frontend check plus `go test -count=1 ./...` and the macOS arm64 cross-compile — the same gates as CI, minus Playwright e2e. Bypass a hook in an emergency with `git commit --no-verify` / `git push --no-verify`.

## Privacy and data

- App home: `~/.sasmita/` (`%USERPROFILE%\.sasmita\` on Windows), holding `sasmita.db`, `artifacts/`, `media/`, and `config.json`. Set `SASMITA_HOME` (absolute) to move it; `SASMITA_DB_PATH` and `SASMITA_CONFIG` still work.
- API keys live in the OS credential store — macOS Keychain, Windows Credential Manager, or Linux libsecret (`secret-tool`); only secret references are stored in SQLite.
- Requests sent to a remote provider are marked in the interface. Risky tool calls require approval before execution.
- Sandboxed artifacts run in an isolated frame with network access disabled by policy.

## License

MIT — see [LICENSE](LICENSE). Third-party dependencies and their licenses are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
