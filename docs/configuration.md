# Configuration

Sasmita keeps provider profiles in SQLite and credentials in the OS credential store — macOS Keychain, Windows Credential Manager, or Linux libsecret (`secret-tool`). The Windows and Linux backends are platform-ready code; packaged builds for those systems are still planned (issue #14), so today's supported release remains macOS. An optional JSON file can **seed** profiles and model lists at startup; it never overwrites a profile you have edited in Settings.

## Config file location

Sasmita keeps all app state in one home directory: `~/.sasmita` on macOS and Linux, `%USERPROFILE%\.sasmita` on Windows. It contains `config.json`, `sasmita.db`, `artifacts/`, `media/`, `automatic-backups/` (pre-migration snapshots), and the `.migrated-v1` marker. Set `SASMITA_HOME` to an **absolute** path to move the home; the older `SASMITA_DB_PATH` and `SASMITA_CONFIG` overrides still work.

When `SASMITA_DB_PATH` is set, the database and its sibling `artifacts/`, `media/` and `automatic-backups/` directories stay beside that file instead of inside the home; only `config.json` remains in the home. This legacy override is kept for compatibility — prefer `SASMITA_HOME` for new setups.

The first existing config file wins:

1. `$SASMITA_CONFIG`
2. `<current directory>/.sasmita/config.json`
3. `<home>/config.json` — `~/.sasmita/config.json` by default, or `$SASMITA_HOME/config.json` when set

An app launched from Finder usually has an unpredictable working directory, so use the app home or set `SASMITA_CONFIG` explicitly. A project-local file is useful when you launch the app from a terminal inside that project.

On first run, an existing `os.UserConfigDir()/Sasmita` directory (on macOS, `~/Library/Application Support/Sasmita`) is copied into the new home after a backup snapshot is written. The legacy directory is kept for rollback and the `.migrated-v1` marker makes the copy one-time; a failed backup stops startup.

## Format

```json
{
  "providers": {
    "orvix": {
      "name": "Orvix",
      "kind": "openai-compatible",
      "baseUrl": "https://api.orvix.id/v1",
      "secretRef": "orvix",
      "apiKeyEnv": "ORVIX_API_KEY",
      "models": [
        { "id": "orvix/auto", "supportsTools": true },
        { "id": "orvix/claude-sonnet-5", "contextWindow": 200000 }
      ]
    }
  }
}
```

Fields:

| Field | Meaning |
|---|---|
| `name` | Display name; defaults to the provider ID. |
| `kind` | `openai-compatible` (default), `anthropic-compatible`, or `acp` (external agent; uses `acpAdapter`/`acpCommand`/`acpModel` instead of `baseUrl`). |
| `baseUrl` | Endpoint root. A URL that already contains a version segment (`/v1`, `/v4`, `/v1beta/openai`) is used as is; a bare host or prefix gets `/v1`. So `https://api.openai.com`, `https://openrouter.ai/api/v1`, `https://generativelanguage.googleapis.com/v1beta/openai` and `https://api.z.ai/api/paas/v4` all resolve to their `/chat/completions` and `/models` routes. |
| `secretRef` | Credential-store account name (Keychain on macOS). Only this reference is stored in SQLite. |
| `apiKeyEnv` | Optional environment variable whose value is copied into the OS credential store at startup. Useful when launching from a terminal. |
| `models` | Model IDs and optional capabilities. Missing capabilities stay unknown. |
| `auth` | Optional header for the key: `bearer` (`Authorization: Bearer`, the OpenAI-compatible default), `x-api-key` (the Anthropic-compatible default), or `api-key` (Azure OpenAI). |
| `headers` | Optional extra, non-secret request headers, at most 16. Credential and transport headers (`Authorization`, `x-api-key`, `api-key`, `Cookie`, `Content-Type`, `Host`, …) are rejected because headers are stored in SQLite, not the credential store. |

A raw `apiKey` field in the file is rejected.

A local server (Ollama, llama.cpp, LM Studio) needs no key. Leave the key empty in Settings, or omit `apiKeyEnv` and skip the credential-store step below: a profile with no stored credential sends no credential header.

### More provider examples

```json
{
  "providers": {
    "openrouter": {
      "baseUrl": "https://openrouter.ai/api/v1",
      "apiKeyEnv": "OPENROUTER_API_KEY",
      "headers": { "HTTP-Referer": "https://sasmita.app", "X-Title": "Sasmita" }
    },
    "gemini": {
      "baseUrl": "https://generativelanguage.googleapis.com/v1beta/openai",
      "apiKeyEnv": "GEMINI_API_KEY"
    },
    "azure": {
      "baseUrl": "https://YOUR-RESOURCE.openai.azure.com/openai/v1",
      "auth": "api-key",
      "apiKeyEnv": "AZURE_OPENAI_API_KEY"
    },
    "kimi": {
      "kind": "anthropic-compatible",
      "baseUrl": "https://api.moonshot.ai/anthropic",
      "apiKeyEnv": "MOONSHOT_API_KEY"
    },
    "ollama": {
      "baseUrl": "http://localhost:11434/v1",
      "models": [{ "id": "qwen3:8b" }]
    },
    "codex": {
      "kind": "acp",
      "acpAdapter": "codex-acp",
      "acpModel": "gpt-5"
    },
    "opencode-custom": {
      "kind": "acp",
      "acpCommand": "my-agent --acp",
      "acpModel": "my-model"
    }
  }
}
```

An `acp` profile names an external agent instead of an HTTP endpoint: `acpAdapter` picks a registered Omniflow-ACP adapter (for example `codex-acp`, an `acp-stdio` transport with interactive approvals, images, and usage) or `acpCommand` wraps a custom executable as a generic `acp-stdio` adapter; `acpModel` is the optional default model. `baseUrl` must be empty and no API key is stored — the CLI keeps its own local login/subscription and executes its own tools under the user's explicit per-call approval (Allow once / Deny). `cli`-transport adapters (for example `codex`, `claude`, `opencode`) run headless: no approval interception, no images, no usage. See [Using Sasmita](using-sasmita.md) for the v1 constraints.

Azure works through its v1 API path (`/openai/v1`); the older deployment paths with an `api-version` query are not supported.

## MCP servers

The optional `mcpServers` section seeds MCP servers at startup. It follows the same no-raw-secret rule as providers: a seeded server starts **disabled**, is never overwritten once you have edited or enabled it in Settings, and only opaque credential-store references and env/header **names** reach SQLite.

```json
{
  "mcpServers": {
    "remote": {
      "name": "Remote tools",
      "transport": "http",
      "url": "https://mcp.example.com/mcp",
      "tokenEnv": "REMOTE_MCP_TOKEN",
      "headerName": "Authorization",
      "headers": { "X-Title": "Sasmita" }
    },
    "local": {
      "name": "Local tools",
      "transport": "stdio",
      "command": "/usr/bin/local-mcp",
      "args": ["--stdio"],
      "envNames": ["LOCAL_MCP_TOKEN"]
    }
  }
}
```

| Field | Meaning |
|---|---|
| `name` | Display name; defaults to the server ID. |
| `transport` | `stdio` (default when a `command` is given) or `http` (Streamable HTTP; inferred when only a `url` is given). |
| `url` | Streamable HTTP endpoint; required for `http`, and exclusive with `command`. |
| `command`, `args` | STDIO executable and arguments; exclusive with `url`. |
| `secretRef` | Credential-store account name; defaults to `sasmita-mcp-<id>`. Only this reference is stored in SQLite. |
| `tokenEnv` | Environment variable whose value is copied into the OS credential store. For `http` it becomes the credential in `headerName`; for `stdio` it becomes an env var of the same name. |
| `headerName` | Header carrying the `tokenEnv` value; defaults to `Authorization`. |
| `headers` | Optional extra, non-secret request headers. Credential and transport headers are rejected because secret values belong in the OS credential store, not the config file or SQLite. |
| `envNames` | STDIO environment variable **names** whose values are copied into the OS credential store. |

A raw `token`, `apiKey` or `secret` field in `mcpServers` is rejected, as is a credential value inside `headers`. A server with no credential needs no `tokenEnv`/`envNames`; it connects without an auth header. See [MCP in the development status](development.md#mcp) and the next-phase spec [#63](https://github.com/amaldevice/Sasmita/issues/63).

## Putting a key in the OS credential store

Use the same account as `secretRef`. On macOS:

```sh
security add-generic-password -a orvix -s Sasmita -w -U -T ""
```

The command prompts for the key. The prompt reads through the `getpass` buffer, which silently keeps only the first 128 bytes, so a longer key (an Orvix key is over 500 characters) is stored truncated and every request comes back as a rejected key. For those, pass the command to `security -i` instead, which reads the whole line from stdin:

```sh
printf 'add-generic-password -a orvix -s Sasmita -T "" -U -w "%s"\n' "$ORVIX_API_KEY" | security -i
```

Sasmita itself writes credentials this way and reads each one back after writing, so a truncated write fails loudly instead of leaving a profile that answers 401.

On Windows and Linux the same account lives in Windows Credential Manager and libsecret (`secret-tool`) respectively — those backends are code-complete but their packaged builds are still planned (issue #14). Alternatively, set `apiKeyEnv` and launch the app from a terminal with that environment variable; Sasmita copies the value into the credential store on startup and never writes it to disk.

## How models are resolved

- Configured models appear first in the composer and override provider-reported capabilities for the same ID.
- Live provider models are appended when their IDs differ.
- If the provider's model-list endpoint fails, configured models are used as a fallback.
- `Test connection` uses the same normalized endpoints; `https://api.orvix.id/v1` therefore probes `/v1/models`, not `/v1/v1/models`.

## Environment variables

| Variable | Purpose |
|---|---|
| `SASMITA_HOME` | App home directory; must be absolute. Defaults to `~/.sasmita` (`%USERPROFILE%\.sasmita` on Windows). |
| `SASMITA_CONFIG` | Explicit config file path. |
| `SASMITA_DB_PATH` | Move the SQLite database; artifacts live beside it. |
| `SASMITA_OPENAI_BASE_URL` | Fallback adapter for a fresh install with no profile. Prefer a profile or config file. |
| `SASMITA_MODEL` | Model used with that fallback adapter. |

`SASMITA_HOME` is the canonical way to relocate app state; the older `SASMITA_DB_PATH` and `SASMITA_CONFIG` overrides remain supported.

## Next

- [Getting started](getting-started.md) — install and first run
- [Using Sasmita](using-sasmita.md) — the interface
- [Current features](../FEATURE.md) — full inventory and verification status
