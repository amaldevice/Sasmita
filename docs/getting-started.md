# Getting started

Sasmita is macOS-first. This guide targets **macOS 12 or later on Apple Silicon**. Windows and Linux are planned for a later release.

## What you need

- **macOS 12+ (Apple Silicon)** and a provider: an OpenAI-compatible or Anthropic-compatible endpoint, or a local server such as Ollama or llama.cpp. No Sasmita account is required.
- **For a source build:** Go 1.27.3 and Node.js 22+. The MyGo CLI is declared as a Go tool in `shell/mygo/go.mod`, so there is no separate CLI installation step.

## Install the release

1. Download the `.dmg` from [GitHub Releases](https://github.com/amaldevice/Sasmita/releases/latest).
2. Open it and move `Sasmita.app` to **Applications**.
3. Right-click `Sasmita.app` → **Open** → **Open** again on first launch. The app is ad-hoc signed rather than notarized, so macOS asks once.
4. If macOS still blocks it: `xattr -dr com.apple.quarantine /Applications/Sasmita.app`
5. Optional: compare `shasum -a 256 ~/Downloads/*.dmg` with `SHA256SUMS.txt` on the release page.

Installation is complete when the welcome screen appears. Updates are manual: download a newer DMG from Releases.

## Build and run from source

```sh
git clone https://github.com/amaldevice/Sasmita.git
cd Sasmita
./scripts/build-app.sh
```

The script builds the frontend, embeds it with the pinned MyGo CLI, and verifies `AppIcon.icns`, `Info.plist`, and the DMG checksum. It succeeds when it prints `OK: build/darwin-arm64/ ...`. Run it only on macOS; Linux is used for CI tests, not packaging.

For live reload while changing code:

```sh
cd shell/mygo
go tool mygo dev
```

Run `go tool mygo` from `shell/mygo` — the tool directive lives in that module. A plain `go build` in `shell/mygo` produces a binary without an embedded frontend and shows a "no frontend" page.

## First run

1. **Choose your language** on the welcome screen (Indonesian or English), or choose **Skip for now** to explore the chat first. With no provider connected, sending a message shows a plain-language notice instead of starting a run.
2. **Connect a provider.** Choose **Use an API** and enter the kind, base URL, and key, then run **Test connection**. A detected local server is offered but never presented as already tested. You can also seed providers from a [configuration file](configuration.md).
3. **Pick a Mode and model** in the composer. Chat, Riset, and Penulisan are available in v1; Analis Data and Coding are listed as coming later. Model capabilities are shown as known or unknown.
4. **Attach a file** if needed, then send your message. Concept and process questions produce an interactive visual before the written explanation.
5. **Answer approvals** when they appear. The card offers Allow once, Always allow in this project, or Deny; the activity timeline separates proposed steps from executed ones.

See [Using Sasmita](using-sasmita.md) for the rest of the interface.

## Where your data is

Sasmita keeps all app state in one home directory: `~/.sasmita/` (`%USERPROFILE%\.sasmita\` on Windows; path resolution is platform-ready, but packaged Windows/Linux builds are still planned). Set `SASMITA_HOME` to an absolute path to move it; the older `SASMITA_DB_PATH` and `SASMITA_CONFIG` overrides still work.

- `sasmita.db` — SQLite: conversations, runs, approvals, artifacts, and usage. Back up this file along with `artifacts/` and `media/`.
- `artifacts/` — saved sandboxed artifacts and their versions.
- `media/` — imported images, audio, and video bytes.
- `automatic-backups/` — snapshots written before a migration; the last three are kept.
- `config.json` — optional provider/model seed file; see [Configuration](configuration.md).
- `.migrated-v1` — marker for the one-time copy from the old `~/Library/Application Support/Sasmita` directory; that directory is kept for rollback, and a failed backup stops startup.
- API keys live in the OS credential store — macOS Keychain, Windows Credential Manager, or Linux libsecret (`secret-tool`). Only opaque references live in SQLite.

## Next

- [Using Sasmita](using-sasmita.md) — chat, artifacts, approvals, and settings
- [Configuration](configuration.md) — providers, model files, and environment variables
- [Current features](../FEATURE.md) — full capability inventory and verification status
- [Development gaps](development.md) — what TAD v0.3 still leaves open
