# Architecture (current)

Current-state architecture of Sasmita as built. This document is a map, not a
second source of truth: shipped behaviour lives in [FEATURE.md](../FEATURE.md),
locked decisions in [ADRs](adr/), terminology in [GLOSSARY.md](../GLOSSARY.md),
and the original design baseline in the [TAD v0.3](SASMITA_TAD_v0.3.0.md)
(historical — see its banner). Where they disagree, code and tests win.

## System context

Sasmita is a local-first desktop app: a Svelte 5 frontend in a MyGo shell,
a Go core behind a typed IPC boundary, and all state on the user's machine.
Nothing phones home; remote calls happen only to the provider the user
configured (or to a locally installed agent CLI, §Providers).

```mermaid
flowchart LR
    subgraph Client["Desktop app (user's Mac)"]
        UI["Svelte UI<br/>chat · settings · drawers"]
        Shell["MyGo shell<br/>window, menus, notifications"]
        Core["Go core (internal/desktop)<br/>typed IPC surface"]
        Svc["Application services (internal/appsvc)<br/>runs · providers · skills · projects · generation"]
        AgentLoop["Agent loop (internal/agent)<br/>app-owned loop & adapters"]
        Store[("SQLite + media/artifact<br/>files under ~/.sasmita")]
        Keys[("OS credential store<br/>Keychain — secret refs only in SQLite")]
        UI <-->|"generated TS client<br/>commands + streamed events"| Core
        Shell --- Core
        Core --- Svc
        Svc --- AgentLoop
        Svc --- Store
        Svc --- Keys
    end
    AgentLoop -->|"Anthropic / OpenAI-compatible<br/>HTTPS, app-owned adapters"| API["Model APIs"]
    AgentLoop -->|"ACP stdio / headless CLI<br/>user's own login inside the binary"| Agent["Local agent CLI<br/>Codex · Claude Code · Antigravity · …"]
    AgentLoop -->|"tools: files, search, web, MCP"| Tools["Tool registry<br/>(API turns only)"]
```

Load-bearing boundaries, in one place:

- **UI is data, not code.** The frontend renders answers from typed events; it
  cannot reach the filesystem, shell, or secrets except through `desktop`
  commands. Visual answers come in two kinds (see GLOSSARY): UI blocks
  rendered by Sasmita's own Svelte components, and Tier 2 artifacts in a
  same-process sandboxed iframe with no network (ADR-0004).
- **Canonical history is append-only** (ADR-0001). Context sent to a model is
  a deterministic view built per turn; history is never rewritten, which is
  what makes crash recovery a replay from stored turns. One explicit
  exception (#232, ADR-0011 amendment): an interrupted **ACP** run is never
  replayed unless the provider proves native continuation (all four
  guarantee terms, plus a provider-supplied opaque continuation ref distinct
  from the session ID and its cursor). Without that proof the run stays
  interrupted with its observations recorded as `outcome_unknown`; a new
  user message starts a new run carrying an uncertainty note instead.
- **Tools are privileged operations.** Every tool carries a risk level,
  timeout, output cap, and egress label. Approvals bind the decision to the
  exact arguments and the policy snapshot taken at request time
  (GLOSSARY, "Policy snapshot"); the broker revalidates on resolve and resume.
  There is no unsandboxed shell tool (ADR-0005).
- **Secrets never enter SQLite or IPC payloads.** Profiles store an opaque
  secret reference; the credential lives in the OS store.
- **Project folder roots gate file access.** A conversation without a
  project sees only its attachments; roots are never granted implicitly.

## One turn, end to end

```mermaid
sequenceDiagram
    participant U as User
    participant UI as Svelte UI
    participant Svc as appsvc
    participant Agent as Agent loop / ACP adapter
    participant P as Provider or local agent
    U->>UI: send (text + attachments)
    UI->>Svc: StartRun (conversation, model, media refs)
    Svc->>Svc: resolve media, run the send gate<br/>(refuse media the model cannot read)
    alt media unsupported
        Svc-->>UI: typed refusal + switch suggestion (no run stored)
    end
    Svc->>Agent: build context (canonical history,<br/>Mode instructions, context notes,<br/>skills catalog)
    Agent->>P: stream request
    loop until answer completes
        P-->>Agent: text / tool-call events
        opt tool needs approval
            Agent-->>UI: approval card (exact args + policy snapshot)
            U->>UI: allow once / always (project) / deny
            UI-->>Agent: decision
        end
        Agent-->>UI: streamed events (persisted as run journal)
    end
    Agent-->>Svc: usage + final state
    Svc-->>UI: settled answer, usage line
```

Two things the diagram hides, both deliberate:

- **Compaction** keeps the beginning and recent turns verbatim and replaces
  the middle with a summary when the context budget is near; canonical
  history in storage is untouched either way.
- **Skills** are progressive disclosure: the catalog (name + description) is
  injected as a context note, and a pack's body enters the prompt only when
  the user activates that skill for the turn. Scanning skill roots is cached
  in the provider service (30s TTL, invalidated on save/delete/toggle/trust),
  so opening drawers never rescans the filesystem per call.

## Providers

Provider profiles come in three kinds. The profile—not the model name—
decides how a turn runs (ADR-0002 app-owned adapters, ADR-0011 for ACP):

| Kind | Who owns the agent loop | Tools | Approvals | Images | Model listing | Usage |
|---|---|---|---|---|---|---|
| `openai-compatible` / `anthropic-compatible` | Sasmita | Sasmita registry (+ MCP) | Sasmita broker | if model supports it | provider `/models` | per-token |
| `acp` — acp-stdio transport | the local agent | the agent's own | bridged to Sasmita cards (allow-once v1) | final user turn only | reported by the agent (account/tier-scoped) | as reported |
| `acp` — cli transport | the local agent (headless) | the agent's own | agent's own rules | no | none — profile model or `default` | none |

ACP specifics that shape the UI:

- **Sasmita never signs the user in.** Subscription agents (Codex/ChatGPT,
  Claude Code, Antigravity, …) authenticate inside their own binaries under
  the user's login, obtained once in a terminal. Sasmita only spawns the
  unmodified binary and speaks ACP (or its headless CLI mode) to it. The connect wizard
  opens the user's terminal on fixed catalog commands for install/sign-in;
  credentials never pass through Sasmita.
- **Sessions are ephemeral per turn.** Each turn opens a session, replays the
  active transcript, and closes it; long chats therefore cost more than API
  turns. There is no prompt-caching guarantee on ACP turns. Crash recovery
  is the exception (#232): an interrupted ACP turn is **not** replayed by
  default — replay could repeat a side effect whose outcome is unknown.
  Resume happens only through a provider-proven native continuation
  (explicit capability contract: stable continuation identity, cursor token,
  restored agent/tool state, terminal-status confirmation, plus a distinct
  opaque continuation ref and cursor); otherwise the run remains
  interrupted and uncontinuable in the UI.
- **Model lists are account-scoped.** stdio agents report the models the
  signed-in plan offers; that list is what the picker shows. CLI adapters
  have no listing endpoint at all.
- **Detection is PATH-only.** The agent catalog (`ListACPAgentCatalog`)
  resolves binaries after the login-shell PATH augmentation used by adapter
  resolution on macOS GUI launches. Listing agents never spawns one; Doctor
  (binary + ACP handshake) runs only on Test connection and on turns.

## Persistence and app home

All state lives under `~/.sasmita` (relocatable via `SASMITA_DB_PATH` for the
database): `sasmita.db` (SQLite, WAL, versioned migrations — conversations,
runs, approvals, artifacts, usage, provider profiles with secret *references*),
plus file-backed stores for media (content-addressed; history carries only
opaque media IDs), artifacts, project data, user skills
(`~/.sasmita/skills/<name>/SKILL.md`), and automatic backups. Stored profile
JSON from older versions may omit the ACP fields — readers must treat missing
ACP fields as empty, never assume their presence.

## IPC contract and code map

The typed surface is `desktop.Bindings` in `internal/desktop/bindings.go`;
the TypeScript client in `frontend/src/mygo.ts` is generated from it
(`cd shell/mygo && go tool mygo generate`) — never hand-edit the client.
Streaming uses channels/events; the UI run state (streaming, cancelling,
pending approvals, terminal cleanup) is owned by `frontend/src/lib/runState.ts`
and its reducer tests.

| Area | Owns |
|---|---|
| `frontend/src` | Svelte UI; FakeIPC mirrors the Go surface for seam-2 tests |
| `shell/mygo` | MyGo shell wiring; pinned MyGo tool; macOS packaging via `scripts/build-app.sh` |
| `internal/desktop` | DTOs and the typed command surface |
| `internal/appsvc` | Use cases: runs, providers, skills, projects, long-form generation, settings |
| `internal/agent`, `internal/model` | Agent loop and app-owned model adapters (incl. the ACP adapter over Omniflow-ACP) |
| `internal/skills`, `internal/modes`, `internal/context` | Skill scan/parse, Mode catalog, context construction & compaction |
| `internal/persistence`, `internal/paths` | SQLite store and migrations; app-home layout |
| `internal/mcp`, `internal/websearch`, `internal/media`, `internal/secrets` | MCP manager, web-search provider chain, media store, credential port |

## Verification seams

- **Seam 1** — Go integration tests against real stores/adapters
  (`tests/integration`), including golden wire formats.
- **Seam 2** — Playwright tests against FakeIPC (`frontend/tests`), covering
  UI state machines without a Go process.
- **Packaged app** — a short list of checks still done manually on the built
  `.app` (WebView sandbox enforcement, memory, startup); see
  [FEATURE.md](../FEATURE.md) and [benchmarks](benchmarks/).

Known gaps against the TAD baseline live in
[Development gaps](development.md); that file owns the delta, FEATURE.md owns
shipped behaviour.
