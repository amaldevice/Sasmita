# Configuration

Sasmita keeps provider profiles in SQLite and credentials in the macOS Keychain. An optional JSON file can **seed** profiles and model lists at startup; it never overwrites a profile you have edited in Settings.

## Config file location

The first existing file wins:

1. `$SASMITA_CONFIG`
2. `<current directory>/.sasmita/config.json`
3. `~/Library/Application Support/Sasmita/config.json` (next to `sasmita.db`)

An app launched from Finder usually has an unpredictable working directory, so use the app config directory or set `SASMITA_CONFIG` explicitly. A project-local file is useful when you launch the app from a terminal inside that project.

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
| `kind` | `openai-compatible` (default) or `anthropic-compatible`. |
| `baseUrl` | Endpoint root. A URL that already contains a version segment (`/v1`, `/v4`, `/v1beta/openai`) is used as is; a bare host or prefix gets `/v1`. So `https://api.openai.com`, `https://openrouter.ai/api/v1`, `https://generativelanguage.googleapis.com/v1beta/openai` and `https://api.z.ai/api/paas/v4` all resolve to their `/chat/completions` and `/models` routes. |
| `secretRef` | Keychain account name. Only this reference is stored in SQLite. |
| `apiKeyEnv` | Optional environment variable whose value is copied into the Keychain at startup. Useful when launching from a terminal. |
| `models` | Model IDs and optional capabilities. Missing capabilities stay unknown. |
| `auth` | Optional header for the key: `bearer` (`Authorization: Bearer`, the OpenAI-compatible default), `x-api-key` (the Anthropic-compatible default), or `api-key` (Azure OpenAI). |
| `headers` | Optional extra, non-secret request headers, at most 16. Credential and transport headers (`Authorization`, `x-api-key`, `api-key`, `Cookie`, `Content-Type`, `Host`, …) are rejected because headers are stored in SQLite, not the Keychain. |

A raw `apiKey` field in the file is rejected.

A local server (Ollama, llama.cpp, LM Studio) needs no key. Leave the key empty in Settings, or omit `apiKeyEnv` and skip the Keychain step below: a profile with no Keychain item sends no credential header.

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
    }
  }
}
```

Azure works through its v1 API path (`/openai/v1`); the older deployment paths with an `api-version` query are not supported.

## MCP servers

The optional `mcpServers` section seeds MCP servers at startup. It follows the same no-raw-secret rule as providers: a seeded server starts **disabled**, is never overwritten once you have edited or enabled it in Settings, and only opaque Keychain references and env/header **names** reach SQLite.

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
| `secretRef` | Keychain account name; defaults to `sasmita-mcp-<id>`. Only this reference is stored in SQLite. |
| `tokenEnv` | Environment variable whose value is copied into the Keychain. For `http` it becomes the credential in `headerName`; for `stdio` it becomes an env var of the same name. |
| `headerName` | Header carrying the `tokenEnv` value; defaults to `Authorization`. |
| `headers` | Optional extra, non-secret request headers. Credential and transport headers are rejected because secret values belong in the Keychain, not the config file or SQLite. |
| `envNames` | STDIO environment variable **names** whose values are copied into the Keychain. |

A raw `token`, `apiKey` or `secret` field in `mcpServers` is rejected, as is a credential value inside `headers`. A server with no credential needs no `tokenEnv`/`envNames`; it connects without an auth header. See [MCP in the development status](development.md#mcp) and the next-phase spec [#63](https://github.com/amaldevice/Sasmita/issues/63).

## Putting a key in the Keychain

Use the same account as `secretRef`:

```sh
security add-generic-password -a orvix -s Sasmita -w -U -T ""
```

The command prompts for the key. Alternatively, set `apiKeyEnv` and launch the app from a terminal with that environment variable; Sasmita copies the value into the Keychain on startup and never writes it to disk.

## How models are resolved

- Configured models appear first in the composer and override provider-reported capabilities for the same ID.
- Live provider models are appended when their IDs differ.
- If the provider's model-list endpoint fails, configured models are used as a fallback.
- `Test connection` uses the same normalized endpoints; `https://api.orvix.id/v1` therefore probes `/v1/models`, not `/v1/v1/models`.

## Environment variables

| Variable | Purpose |
|---|---|
| `SASMITA_CONFIG` | Explicit config file path. |
| `SASMITA_DB_PATH` | Move the SQLite database; artifacts live beside it. |
| `SASMITA_OPENAI_BASE_URL` | Fallback adapter for a fresh install with no profile. Prefer a profile or config file. |
| `SASMITA_MODEL` | Model used with that fallback adapter. |

## Next

- [Getting started](getting-started.md) — install and first run
- [Using Sasmita](using-sasmita.md) — the interface
- [Current features](../FEATURE.md) — full inventory and verification status
