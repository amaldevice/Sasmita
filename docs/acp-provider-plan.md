# Rencana: provider ACP (agent sebagai penjawab)

Status: **sudah diimplementasikan** di cabang `feat/acp-provider-195` (PR #201), per tiket #196–#200. Keputusan yang mengikat ada di [ADR-0011](adr/0011-acp-agent-as-provider.md). Dokumen ini menjabarkan cara mengerjakannya dan dipertahankan selaras dengan kode.

## Tujuan

Pengguna bisa menambah satu provider profile berjenis `acp` yang menjalankan agent eksternal (codex, claude, opencode, gemini, …) lewat [Omniflow-ACP](https://github.com/Omniflow-id/Omniflow-ACP), lalu memilihnya di composer seperti provider lain. Jawaban agent streaming ke thread, usage-nya tercatat, run bisa di-cancel, dan setiap tool call agent melewati kartu approval Sasmita.

## Non-goal (v1)

- Session per conversation (stateful). Lihat ADR-0011 poin 2.
- Menjembatani tool Sasmita ke agent lewat `SessionOptions.MCPServers`.
- `PermissionModeAuto` / `--yolo` di UI.
- Membundel binary agent atau mendeteksinya diam-diam.
- Prompt caching untuk run ACP (ADR-0001 sengaja tidak berlaku di sini).

## Referensi ke Omniflow-ACP

Repo: <https://github.com/Omniflow-id/Omniflow-ACP> · versi yang dipin: **v0.2.0**

```bash
go get github.com/Omniflow-id/Omniflow-ACP@v0.2.0
```

Semua tautan di bawah menunjuk ke tag `v0.2.0` supaya tetap valid saat `main` bergerak.

| Yang diklaim dokumen ini | Bukti di repo |
|---|---|
| Interface yang dibungkus: `Name`, `Capabilities`, `Doctor`, `InitSession`, `SendPrompt`, `Cancel`, `CloseSession` | [`pkg/acp/adapter.go#L12`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/acp/adapter.go#L12) |
| `SessionOptions` membawa `WorkDir`, `Model`, `MCPServers` (tidak ada `Ephemeral` di v0.2.0; ephemeral dicapai dengan `InitSession` + `CloseSession` per turn) | [`pkg/acp/types.go#L102`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/acp/types.go#L102) |
| `Request` membawa `Prompt`, `SystemPrompt`, `Images`, `PermissionMode`, `ApprovalHandler` | [`pkg/acp/types.go#L124`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/acp/types.go#L124) |
| `Usage` sudah punya `CacheReadTokens`/`CacheWriteTokens`, jadi map langsung ke `model.Usage` | [`pkg/acp/types.go#L146`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/acp/types.go#L146) |
| Event stream: `message.delta`, `tool.call`, `tool.approval_required`, `session.completed`, `error` | [`pkg/acp/types.go#L13`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/acp/types.go#L13) |
| Permission request ACP: handler `nil` + mode default = **deny** (dasar slice 4 wajib) | [`pkg/adapters/acp_stdio.go#L897`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/adapters/acp_stdio.go#L897) |
| `Request.Images` adalah **path file**, bukan base64 (dasar temp-file di slice 2) | [`pkg/adapters/acp_stdio_helpers.go#L57`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/adapters/acp_stdio_helpers.go#L57) |
| `DefaultRegistry()` mendaftarkan seluruh adapter bawaan | [`pkg/adapters/registry.go#L11`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/adapters/registry.go#L11) |
| `ListModels` hanya ada di adapter acp-stdio (dan mock) | [`pkg/adapters/acp_stdio.go#L268`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/adapters/acp_stdio.go#L268) |
| Jalur MCP (`acp_adapters`, `acp_doctor`, `acp_run`, `acp_compare`) yang jadi alternatif ditolak | [`pkg/mcpserver/mcpserver.go#L268`](https://github.com/Omniflow-id/Omniflow-ACP/blob/v0.2.0/pkg/mcpserver/mcpserver.go#L268) |

### Adapter yang tersedia di v0.2.0

- **`cli`** (9): `agy`, `claude`, `codex`, `commandcode`, `dsh`, `grok`, `omp`, `opencode`, `pi` — jalan penuh setelah slice 2.
- **`acp-stdio`** (12): `agy-acp`, `cline`, `codex-acp`, `commandcode-acp`, `cursor`, `dsh-acp`, `gemini`, `goose`, `grok-acp`, `kimi`, `opencode-acp`, `qwen` — butuh slice 4; tanpa jembatan approval semua permission di-deny.
- **`http`** (2): `anthropic-compat`, `openai-compat` — setara provider yang sudah ada, tidak menambah nilai.
- **`mock`** (1): dipakai test slice 2.

### Catatan versi

`pkg/server/openai.go` (facade OpenAI) dan mode `chat` untuk `commandcode-acp` **belum ada di v0.2.0**; keduanya baru di `main`. Jalur itu memang ditolak (ADR-0011), jadi pin ke v0.2.0 tidak menghilangkan apa pun yang dibutuhkan. Kalau facade OpenAI dipertimbangkan lagi, analisisnya harus diambil dari `main`, bukan tag ini.

## Bentuk akhir

```
composer: provider "Codex (ACP)" + model
   │
appsvc.StartRun ── providerForRun ── ProviderService.AdapterFor
   │                                      └── adapters.New(Config{Kind:"acp", ACPAdapter:"codex-acp"})
   ▼
agent.loopAgent.execute
   │  request.WorkDir  = ScopeRoots[0]
   │  request.ApprovalBroker = broker(run context)
   ▼
internal/model/adapters/acp.Stream
   │  InitSession{WorkDir, Model} + defer CloseSession (tanpa Ephemeral di v0.2.0)
   │  SendPrompt{Prompt: transcript, SystemPrompt, Images, ApprovalHandler}
   │  map Event* → model.StreamEvent
   ▼
pkg/acp.Adapter (cli | acp-stdio | http)
```

## Perubahan port (3 hal, semuanya kecil)

| Perubahan | Alasan | File |
|---|---|---|
| `StreamRequest.WorkDir string` | Agent butuh direktori kerja; `StreamRequest` belum punya. Diisi `loopAgent` dari `ScopeRoots[0]`, kosong untuk compaction. | `internal/model/ports.go` |
| `StreamRequest.ApprovalBroker ApprovalBroker` + tipe netral `ToolApprovalRequest`/`ApprovalVerdict` | Permission request ACP datang **di tengah** `provider.Stream`, jadi harus bisa memblokir dan memunculkan kartu. `nil` = deny (fail closed). | `internal/model/ports.go` |
| `EventToolObserved` | Tool call agent dieksekusi oleh agent, bukan Sasmita. Butuh jenis event yang mengisi timeline tanpa memicu `dispatchCalls`. | `internal/model/ports.go`, `internal/agent/loop.go` |

`ApprovalBroker` sengaja tidak membawa `domain.Approval`: `internal/model` tetap tidak mengimpor `internal/domain`. Broker konkret dibuat di `internal/agent` karena di situlah konteks run (RunID, CheckpointID, Mode, ProjectID, ScopeRoots, AllowedToolIDs) tersedia.

## Data model

Migrasi `028_init.sql`, `migrations.Latest = 28`:

```sql
-- Profil ACP menamai adapter/command, bukan base URL (ADR-0011).
ALTER TABLE provider_profiles ADD COLUMN acp_adapter TEXT NOT NULL DEFAULT '';
ALTER TABLE provider_profiles ADD COLUMN acp_command TEXT NOT NULL DEFAULT '';
ALTER TABLE provider_profiles ADD COLUMN acp_model   TEXT NOT NULL DEFAULT '';
```

`base_url` dan `secret_ref` tetap NOT NULL; profil ACP mengisinya dengan string kosong dan `secretRef` tetap dibuat (tanpa item Keychain), sama seperti profil lokal tanpa key hari ini.

## Slice

Setiap slice harus bisa di-merge sendiri, dengan test yang gagal sebelum dan lulus sesudah. Pemetaan ke tiket: slice 1–2 → #196, streaming/cancel/compaction/Reports-guard → #197, slice 3–4 → #198, slice 5–6 → #199, slice 7 → #200.

### Slice 1 — kind `acp` dan profil

File: `internal/domain/providers.go`, `internal/persistence/migrations/028_init.sql` + `migrations.go`, `internal/persistence/repositories/providers.go`, `internal/desktop/providers.go`, `internal/appsvc/providers.go`, `internal/model/adapters/registry.go`.

- `ProviderACP ProviderKind = "acp"` masuk `Valid()`.
- `ProviderProfile` + request structs dapat `ACPAdapter`, `ACPCommand`, `ACPModel`.
- `validateProfile`: untuk kind `acp`, wajib ada `acpAdapter` **atau** `acpCommand`, dan `baseUrl` harus kosong. Kind lain tidak berubah.
- `adapterFor` meneruskan ketiga field ke `adapters.Config`.
- `adapters.New` mengembalikan error bertipe (`ErrACPAdapterNotBuilt`) sampai slice 2 mendarat — supaya tidak ada jalur yang diam-diam memakai adapter salah.

Verifikasi: `go test ./internal/persistence/... ./internal/appsvc/... ./internal/domain/...`; test baru: profil ACP tanpa adapter/command ditolak, profil ACP dengan baseUrl ditolak, profil ACP valid tersimpan dan terbaca kembali lewat `ListProviderProfiles`.

### Slice 2 — adapter inti

File baru: `internal/model/adapters/acp/adapter.go`, `adapter_test.go`. Ubah `internal/model/adapters/registry.go`, `go.mod`, `THIRD_PARTY_NOTICES.md`.

- Dependency: `github.com/Omniflow-id/Omniflow-ACP@v0.2.0` (MIT, klaim zero-dependency; verifikasi dengan `go mod tidy` bahwa tidak ada transitive baru yang berat).
- `Adapter` menerima **instance** `acp.Adapter` (bukan hanya nama) supaya test memakai `adapters.MockAdapter` tanpa menyentuh binary. `adapters.New` yang me-resolve nama dari `adapters.DefaultRegistry()`.
- `Stream`:
  - `InitSession{WorkDir: req.WorkDir, Model: …}`, `defer CloseSession` (v0.2.0 tidak punya `Ephemeral`; ephemeral dicapai lewat pasangan ini).
  - `Prompt` = transcript dari `req.Messages` (system digabung ke `SystemPrompt`, sisanya dirender sebagai teks), karena satu `Stream` = satu turn.
  - `Images` = media `image` di turn terakhir, ditulis ke temp file (pkg/acp membaca **path**, bukan base64), dihapus setelah `SendPrompt`.
  - `ApprovalHandler` = `req.Approvals` (nil → `ApprovalDeny`).
  - Mapping event: `EventMessageDelta`→`EventTextDelta`, `EventToolCall`→`EventToolObserved`, `EventSessionCompleted`→`EventUsage`, `EventError`→return error, `EventToolApprovalRequired`→diabaikan (keputusan sudah diambil handler).
  - Cancel: goroutine `<-ctx.Done()` → `adapter.Cancel(context.WithoutCancel(ctx), sessionID)`; `Stream` mengembalikan `ctx.Err()`.
  - `Name()` = `"acp:"+adapterName`, `ProviderKind()` = `acp`, `ListModels` hanya kalau adapter punya method-nya (acp-stdio, mock); selain itu satu entri dengan semua capability `unknown`.

Verifikasi: `go test ./internal/model/adapters/acp/` dengan `MockAdapter` — 1 `Stream` = 1 `InitSession` + 1 `SendPrompt` + 1 `CloseSession`; delta masuk berurutan; usage terpetakan; cancel memanggil `Cancel`; error agent dikembalikan; tidak ada test yang men-spawn proses (CI tetap offline).

### Slice 3 — `EventToolObserved` di timeline

File: `internal/model/ports.go`, `internal/agent/loop.go`, test seam.

- `loopAgent.execute` menangani `EventToolObserved` dengan memancarkan `AgentToolExecuted` (Executed: true, Egress: local), **tanpa** menambah ke `calls` sehingga `dispatchCalls` tidak pernah berjalan untuk run ACP.
- `request.WorkDir` diisi dari `ScopeRoots[0]`; `request.Approvals` diisi broker yang membungkus `l.engine.cfg.Approvals`.

Verifikasi: seam test — run dengan provider palsu yang memancarkan `EventToolObserved` menghasilkan `run.tool.executed` dan **tidak** memanggil registry tool.

### Slice 4 — jembatan approval + policy `source: acp`

File: `internal/policy/policy.go`, `internal/agent/approval.go`, `internal/agent/loop.go`, test.

- Broker memanggil `Authorize` dengan `Source: "acp"`, `ToolID: "acp:"+name`, `Arguments` persis dari agent, `Risk: unknown` (policy mengabaikan risk untuk source ini), `Egress: local`, `PermissionProfile: "acp"`.
- Policy: cabang baru `source == "acp"` → selalu `Approval`, tidak pernah memakai project grant, dan `Deny` kalau profile tidak dikenal. Tidak ada hard deny untuk nama tool tertentu (agent bebas menamai tool-nya).
- `OnPending` memancarkan `AgentApprovalRequired`; setelah verdict, `AgentApprovalResolved` (sama seperti `dispatchCalls`, lewat helper bersama supaya tidak duplikat).
- Checkpoint disimpan sebelum menunggu, seperti jalur tool biasa.

Verifikasi: checklist skill `verify-approval-binding` — hash argumen berubah kalau argumen berubah, policy snapshot terikat, approval tidak bisa dipakai ulang untuk call lain, resume setelah restart tidak meminta dua kali.

### Slice 5 — active context dan gate media untuk kind `acp`

File: `internal/modes/context.go`, `internal/appsvc/compaction.go`, `internal/appsvc/run.go`, test.

- `isForeignBlock` untuk target `acp`: setiap part ber-`Raw` dibuang (tool_use/tool_result/thinking milik provider wire-format tidak bisa direplay ke agent), text tetap.
- `mediaAcceptance("acp")` = image saja; audio/video jadi satu baris catatan teks.
- `gateMedia` memakai capability yang sama, jadi audio/video ditolak sebelum run kalau model ACP menyatakan `unsupported`.

Verifikasi: switch test — conversation yang punya history tool OpenAI lalu dijalankan dengan provider ACP: tidak ada blok `Raw` yang lolos, audio jadi catatan, image lolos.

### Slice 6 — UI

File: `frontend/src/lib/connections.ts`, `Connections.svelte`, `App.svelte`, `egress.ts`, `i18n.svelte.ts`.

- Form profil: pilih kind `acp`, isi adapter (teks bebas, dengan daftar saran dari `acp-cli adapters` bila tersedia) **atau** command, plus model opsional. Tidak ada field base URL / API key untuk kind ini.
- `ModelInfo` untuk ACP: semua capability `unknown` kecuali dilaporkan.
- Egress label: ACP selalu lokal; tidak ada label remote.
- Copy ID/EN untuk pesan error `acp_adapter_missing`, `acp_binary_missing`.

Verifikasi: `npm run check` (svelte-check), seam-2 Playwright dengan `FakeConnectionIPC` yang menambah profil ACP.

### Slice 7 — dokumentasi dan lisensi

- `docs/configuration.md`: contoh profil ACP di `config.json` (`kind: "acp"`, `acpAdapter`/`acpCommand`, `acpModel`), catatan bahwa agent memakai login sendiri dan tool-nya dijalankan agent.
- `FEATURE.md`: baris provider + batasan (tanpa prompt caching, resume mengulang turn).
- `THIRD_PARTY_NOTICES.md`: Omniflow-ACP (MIT).
- `docs/README.md`: tautan ke dokumen ini dan ADR-0011.

## Risiko yang harus dijaga

1. **Proses eksternal.** `pkg/adapters` men-spawn binary. Presedennya MCP stdio, tapi ADR-0005 harus tetap dihormati: tidak dibundel, tidak dideteksi diam-diam, command terlihat di Settings. Test CI hanya boleh memakai `mock`.
2. **Approval menggantung.** `Authorize` memblokir handler ACP; kalau agent punya timeout sendiri, tool call bisa gagal saat pengguna masih membaca kartu. Perlu diukur dan, kalau perlu, batas waktu di sisi broker dengan pesan yang jelas.
3. **Crash saat menunggu approval.** Session ACP ephemeral, jadi resume mengulang turn dari canonical history. Harus ditulis di FEATURE.md supaya tidak mengejutkan.
4. **Biaya membengkak.** Transcript penuh dikirim setiap run tanpa cache. Compaction tetap berlaku, tapi pengguna perlu melihat angka usage seperti provider lain — sudah otomatis karena `usage_records` sama.
5. **Adapter `acp-stdio` tanpa slice 4 tidak berguna** (semua permission di-deny). Urutan slice 1–4 harus mendarat sebelum fitur diumumkan; `cli` transport (claude, codex, opencode, grok, agy, dsh, omp, pi) sudah jalan setelah slice 2.
6. **Ketergantungan versi.** Pin `v0.2.0` di `go.mod`; API `pkg/acp` masih v0.x dan `main` sudah menambah file yang tidak ada di tag (`pkg/server/openai.go`). Jangan memakai pseudo-version `main` tanpa menjalankan ulang analisis di [Referensi](#referensi-ke-omniflow-acp).

## Perintah verifikasi

```bash
go build ./...
go test ./...
go vet ./...
npm run check          # svelte-check
npx playwright test    # seam 2
```

## Rollback

Semua perubahan aditif: kind baru, kolom baru dengan DEFAULT, event baru, package baru. Menghapus slice 6 (UI) membuat fitur tidak bisa dipilih tanpa menyentuh data. Profil ACP yang sudah tersimpan tetap valid sebagai baris dengan `provider_id = 'acp'` dan tidak mempengaruhi profil lain.
