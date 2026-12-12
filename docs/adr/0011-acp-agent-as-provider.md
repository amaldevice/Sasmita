# Agent ACP sebagai provider, bukan sebagai tool

Pengguna yang sudah memakai `codex`, `claude`, `opencode`, atau `gemini` lewat Omniflow-ACP ingin agent itu yang menjawab di Sasmita, bukan hanya dipanggil sebagai tool. Kami memutuskan menambah satu `ProviderKind` baru, `acp`, yang membungkus satu adapter ACP (`pkg/acp.Adapter`) sebagai `model.ModelProvider`. Konsekuensinya tegas: agent ACP adalah *provider*, dan karena itu ia menjalankan tool-nya sendiri — loop tool Sasmita tidak dipakai pada run ACP.

## Keputusan

1. **Satu profil = satu adapter ACP.** `provider_profiles` mendapat kolom `acp_adapter` (nama di registry Omniflow, mis. `codex-acp`), `acp_command` (opsional, untuk server ACP yang tidak terdaftar), dan `acp_model` (opsional). `base_url` dan `secret_ref` boleh kosong: adapter CLI memakai login miliknya sendiri.
2. **Session per run, ephemeral by convention.** `InitSession{WorkDir: project root, Model: …}` yang langsung dipasangkan dengan `defer CloseSession` di akhir `Stream`, jadi setiap panggilan terisolasi. (`SessionOptions` di Omniflow-ACP v0.2.0 tidak punya field `Ephemeral`; tidak ada yang dihilangkan dari wire.) Canonical history tetap sumber kebenaran, jadi setiap run mengirim ulang active context sebagai satu prompt (system + transcript). Tidak ada tabel session dan tidak ada resume mid-turn.
3. **Prompt caching tidak berlaku untuk run ACP.** ADR-0001 tetap berlaku untuk provider wire-format (OpenAI/Anthropic); run ACP sengaja keluar dari jaminan itu karena agent menyimpan konteksnya sendiri. `CanonicalRequest` tidak dipakai untuk kind ini.
4. **Loop tool Sasmita mati untuk run ACP.** Adapter tidak pernah memancarkan `EventToolUse`; tool call agent dipancarkan sebagai `EventToolObserved` (jenis baru) dan hanya mengisi timeline aktivitas, tanpa eksekusi di sisi Sasmita. `StreamRequest.Tools` diabaikan.
5. **Approval agent dijembatani ke kartu Sasmita.** `acp.Request.ApprovalHandler` (diisi dari `StreamRequest.ApprovalBroker`, yang menangkap run `ctx` Sasmita) memanggil `ApprovalCoordinator.Authorize` dengan `Source: "acp"`, `ToolID: "acp:"+name`, `Risk: unknown` (policy mengabaikan risk untuk source ini), `Egress: local`, `PermissionProfile: "acp"`. Policy selalu meminta approval untuk source ini dan tidak memberi project grant di v1.
6. **Cancel nyata.** `ctx` cancel → `adapter.Cancel` lalu `CloseSession`; `Stream` mengembalikan `ctx.Err()` supaya appsvc menandai run `cancelled`, bukan `failed`.
7. **Binary milik pengguna, seperti MCP stdio.** Adapter ACP tidak dibundel dan tidak dideteksi diam-diam; pengguna menyebut command-nya. `PermissionModeAuto`/`--yolo` tidak pernah diekspos ke UI.

## Consequences

- Run ACP kehilangan prompt caching; cache-read/write hanya terisi kalau agent melaporkannya. Resume setelah crash mengulang turn dari canonical history, bukan dari session agent.
- Timeline tetap informatif: tool call agent muncul sebagai langkah yang sudah dieksekusi, dan alasan approval datang dari kartu yang sama.
- `ActiveHistory` untuk kind `acp` membuang semua blok `Raw` (tool_use/tool_result/thinking milik provider lain) dan hanya menerima media `image`, karena prompt ACP hanya membawa teks + gambar.
- Biaya dan hit-rate per jawaban tetap dihitung dari `usage_records` yang sama, jadi Diagnostics tidak butuh jalur baru.
- Menambah dependency MIT (`github.com/Omniflow-id/Omniflow-ACP`) ke `go.mod` dan `THIRD_PARTY_NOTICES.md`.

## Dampak pada ADR lain

- **ADR-0001** (append-only request layout): tidak berlaku untuk run ACP, dengan alasan di atas. Provider wire-format tetap tunduk pada ADR ini.
- **ADR-0002** (adapter milik aplikasi): diperluas. Adapter ACP tetap milik aplikasi dan tetap satu-satunya tempat logika wire, tetapi wire-nya JSON-RPC ACP, bukan HTTP chat completion.
- **ADR-0005** (tanpa shell host tak-tersandbox): ACP stdio menjalankan proses yang dipilih pengguna. Presedennya sudah ada pada MCP stdio server; batasnya sama — eksplisit, tidak dibundel, dan setiap tool call agent `acp-stdio` melewati kartu approval Allow once/Deny. Adapter `cli` (headless) tidak bisa diintersepsi secara interaktif: tool-nya berjalan di bawah kebijakan agent itu sendiri, tanpa kartu, tanpa gambar, tanpa usage — dan itu dinyatakan eksplisit di Settings, bukan disamarkan sebagai setara.

## Alternatif yang ditolak

- **`acp-cli mcp-serve` sebagai tool** (`acp_run`): nol kode dan tetap didukung sebagai jalur delegasi, tetapi hasilnya satu blok teks, tanpa streaming, tanpa cancel, dan agent berjalan di dalam tool — bukan menjawab sebagai Sasmita.
- **Facade OpenAI `acp-cli serve`**: `messages[].content` hanya string, `role: "tool"` ditolak, `tools` diabaikan, dan setiap request membuat session baru. Attachment dan tool turn Sasmita langsung patah. (Dianalisis dari `main`; `pkg/server/openai.go` belum ada di tag v0.2.0 yang kita pin — lihat [rencana](../acp-provider-plan.md#referensi-ke-omniflow-acp).)
- **Session per conversation (stateful)**: biaya lebih murah dan kontinuitas agent lebih baik, tetapi menjadikan agent sebagai sumber kebenaran kedua, butuh tabel session + invalidasi saat ganti provider/model + recovery crash, dan resume antar adapter tidak seragam. Boleh dibuka lagi kalau pemakaian ACP terbukti panjang.

## Amandemen #232 — pengecualian kontinuitas native (crash recovery)

Keputusan 2 di atas ("tidak ada resume mid-turn", crash recovery = replay transcript) kini punya satu pengecualian eksplisit dan sempit, bukan replay umum:

- **Tanpa bukti, tidak ada replay dan tidak ada Continue.** Run ACP yang terinterupsi tetap `interrupted`; observasi tool eksternal dicatat sebagai `outcome_unknown` di checkpoint ACP terpisah. Pesan pengguna baru memulai run baru dengan context note ketidakpastian — event ACP mentah tidak pernah diputar ulang sebagai tool call/tool_result native.
- **Kontinuitas hanya lewat kontrak kapabilitas eksplisit.** Resume mensyaratkan `model.ACPContinuationGuarantee.Valid()` — keempat syarat sekaligus: identitas kontinuitas stabil, token cursor, pemulihan state agent & tool, dan konfirmasi status terminal. Transport reconnect atau session ID saja tidak memenuhi satu pun syarat itu.
- **Session ID bukan bukti.** Continuation ref harus berupa referensi opak dari provider yang berbeda dari session ID, disertai cursor terakhir; adapter hanya mengisi ref dari metadata session/event provider (kosong bila provider tidak menyediakannya), dan appsvc menolak ref yang sama dengan session ID. Cursor diteruskan ke `InitSession` saat provider melanjutkan sesi native-nya.
- **Checkpoint ACP dibersihkan di terminal.** Blob `acp.<rootRunID>` dihapus saat run mencapai terminal (completed/failed/cancelled) dan saat conversation dihapus — sama seperti checkpoint native (#228). Observasi tetap dapat diaudit dari run events `tool.*` yang sudah tersimpan (session/attempt/outcome/seq + input mentah), jadi blob tidak perlu dipertahankan untuk audit.

Konsekuensi pada bagian "Consequences" di atas: kalimat "Resume setelah crash mengulang turn dari canonical history, bukan dari session agent" sekarang hanya berlaku untuk provider wire-format dan untuk run ACP yang *tidak* terinterupsi di tengah stream. Untuk run ACP terinterupsi, default-nya tidak ada resume sama sekali kecuali kontrak di atas terpenuhi.

## Belum diputuskan

- Menjembatani tool Sasmita ke agent lewat `SessionOptions.MCPServers` (agent memanggil tool Sasmita sebagai MCP) — v2 kalau dibutuhkan.
- Apakah "selalu izinkan" perlu ada untuk tool ACP, atau setiap panggilan tetap satu kartu.
