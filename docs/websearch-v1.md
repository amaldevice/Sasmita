# Web search v1 — spec implementasi

Status: disetujui. Sumber keputusan: [Map: Web search v1](https://github.com/amaldevice/Sasmita/issues/93) dan ticket-ticket di dalamnya. Dokumen ini adalah kontrak untuk [Pecah spec jadi ticket implementasi ready-for-agent](https://github.com/amaldevice/Sasmita/issues/103).

Tujuan: satu tool `websearch` native yang bisa dipanggil model, dengan rantai provider yang dikonfigurasi pengguna, jalur keyless opsional, izin yang jelas, dan hasil yang bisa dikutip tanpa sumber rekaan.

## Ruang lingkup

Termasuk v1:

- Satu tool `websearch` dengan satu `query` per panggilan.
- Rantai provider BYOK: `tinysearch`, `tavily`, `exa`, `parallel`, `firecrawl`.
- Jalur keyless: `searxng` (self-host) dan `exa-mcp` (opt-in, shared anonymous pool).
- Konfigurasi lewat `config.json` yang men-seed SQLite; Settings menulis SQLite.
- Approval first-use per conversation, project grant, dan invalidasi grant saat chain berubah.
- Label egress per call, source chip dari hasil tool, dan budget deep research di Mode Riset.
- UI Settings dengan struktur gabungan: master switch + tabel rantai + kartu keyless.

Tidak termasuk v1 (lihat juga bagian **Out of scope** di map):

- `fetch_content`, PDF/YouTube/video understanding, browser-cookie auth, curator UI, summary model, query rewriting.
- SearXNG publik, DuckDuckGo unofficial, Brave, Tavily/Firecrawl keyless, Parallel MCP Launch.
- Redaksi otomatis isi query, persistensi cooldown antar-restart, token cap terpisah.
- Menjalankan pi-web-access sebagai MCP server sebagai jalur utama.

## Arsitektur

```
model → agent loop → tool registry → websearch tool wrapper → chain → provider adapter → HTTP/MCP
                                      ↓
                              policy + approval + egress label
```

Paket baru:

- `internal/websearch`: `Provider` interface, adapter per provider, `Chain`, error taxonomy, dan resolver kredensial.
- `internal/tools/websearch.go`: implementasi `tools.Tool` yang memanggil chain. `Spec` memakai `RiskReadOnly`, `Egress: "network"`, `Timeout: 20s`, `MaxOutputBytes: 4096`.
- `internal/configfile`: section `websearch` dan seeding ke SQLite.
- `internal/policy`: cabang `case "websearch"`.
- `internal/runtime`: conversation allowance in-memory dan invalidasi grant.
- `internal/appsvc`: plumbing `MaxTurns` per run dan hash rantai provider.
- `frontend/src`: panel Settings web search, egress label, dan source chip.

Alur satu panggilan:

1. Model memanggil `websearch`.
2. Policy mengevaluasi; approval bila belum ada allowance/grant.
3. Tool wrapper memvalidasi argumen, lalu chain memilih provider pertama yang siap (bukan cooldown/disable, punya key bila dibutuhkan).
4. Adapter mengirim request; hasil dinormalisasi; error diklasifikasi.
5. Tool mengembalikan JSON ke model; UI membaca output yang sama untuk source chip dan label egress.

## Kontrak tool `websearch`

Nama tool:**`websearch`** (satu kata). Satu `query` per call; deep research memanggil beberapa kali.

### Input

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["query"],
  "properties": {
    "query": {"type": "string", "minLength": 1, "maxLength": 400},
    "numResults": {"type": "integer", "minimum": 1, "maximum": 10, "default": 10},
    "recency": {"type": "string", "enum": ["day", "week", "month", "year"]},
    "includeDomains": {"type": "array", "maxItems": 5, "items": {"type": "string"}},
    "excludeDomains": {"type": "array", "maxItems": 5, "items": {"type": "string"}}
  }
}
```

Field camelCase mengikuti schema JSON lain di app. Domain berisi host tanpa skema/path, huruf kecil; domain di kedua array diperlakukan sebagai exclude. Tidak ada `objective`, `category`, `provider`, atau `includeContent` di v1.

Validasi: query satu baris tanpa control character; tolak path absolut (`/Users/…`, `C:\…`, `~/…`) dan `file://`. Tidak ada redaksi otomatis.

### Output sukses

```json
{
  "query": "…",
  "provider": "tavily",
  "results": [
    {"title": "…", "url": "https://…", "excerpt": "…", "published": "2026-11-29"}
  ],
  "truncated": false
}
```

- Maksimal 10 hasil; excerpt target ±150 karakter.
- Total output ≤4096 byte. Bila kepanjangan, perkecil excerpt merata, jangan buang hasil, dan set `truncated: true`.
- Dedupe URL kanonik (host lowercase, fragment/trailing slash dibuang); pertahankan kemunculan pertama; tanpa re-ranking.
- `title` dan `url` wajib; URL harus `http`/`https` absolut. `excerpt`/`published` dihilangkan bila tidak tersedia; `published` berformat `YYYY-MM-DD` dan tidak ditebak.

### Output error

```json
{"query": "…", "error": {"kind": "quota", "message": "…"}, "results": []}
```

Hanya argumen tidak valid yang menjadi Go error. Kind: `auth`, `config`, `quota`, `transient`, `network`, `unsupported`, `invalid_response`. Saat semua provider gagal, pakai kind paling actionable dengan prioritas `auth` > `config` > `quota` > `transient` > `network` > `invalid_response` > `unsupported`, dan pesan "all web search providers failed; check Settings".

## Rantai provider

### Daftar provider

| Id | Akses | Endpoint / tool | Catatan |
|---|---|---|---|
| `tinysearch` | BYOK | `GET https://api.search.tinyfish.ai` (`X-API-Key`) | Gratis, 30/menit, 500/jam, 12.000/hari |
| `tavily` | BYOK | `POST https://api.tavily.com/search` (`Bearer`) | 1.000 credit/bulan; `Retry-After`; 432/433/434 |
| `exa` | BYOK | `POST https://api.exa.ai/search` (`Bearer`) | $10/bulan; kualitas content terbaik |
| `parallel` | BYOK | `POST https://api.parallel.ai/v1/search` (`x-api-key`) | Termurah saat paid; butuh kartu untuk API Build |
| `firecrawl` | BYOK | `POST https://api.firecrawl.dev/v2/search` (`Bearer`) | Tier 4 opsional; 500 search/bulan gratis |
| `searxng` | keyless | `GET <baseUrl>/search?format=json` | Self-host; wajib `format=json` |
| `exa-mcp` | keyless | `POST https://mcp.exa.ai/mcp`, `web_search_advanced_exa` | Opt-in; shared pool; 3 QPS/150 per hari; IPv4 langsung |

### Konfigurasi

```json
"websearch": {
  "providers": [
    {"id": "tinysearch", "secretRef": "sasmita-websearch-tinysearch", "apiKeyEnv": "TINYFISH_API_KEY"},
    {"id": "tavily",     "secretRef": "sasmita-websearch-tavily",     "apiKeyEnv": "TAVILY_API_KEY"},
    {"id": "exa",        "secretRef": "sasmita-websearch-exa",        "apiKeyEnv": "EXA_API_KEY"},
    {"id": "parallel",   "secretRef": "sasmita-websearch-parallel",   "apiKeyEnv": "PARALLEL_API_KEY"},
    {"id": "firecrawl",  "secretRef": "sasmita-websearch-firecrawl",  "apiKeyEnv": "FIRECRAWL_API_KEY"},
    {"id": "searxng",    "baseUrl": "http://127.0.0.1:8888"},
    {"id": "exa-mcp"}
  ]
}
```

- Urutan array = urutan chain; `enabled` default `true`; `secretRef` default `sasmita-websearch-<id>`.
- Raw `apiKey` ditolak. Id asing di-skip dengan peringatan; startup tidak gagal.
- `searxng` wajib `baseUrl`; `exa-mcp` tidak butuh key.
- Config hanya menambah baris yang belum ada; Settings yang menang setelah itu.

Presedensi key: **Keychain/Settings > `apiKeyEnv` di config > env global dikenal > keyless**. `apiKeyEnv` disalin ke Keychain hanya bila kosong. Env global (`TINYFISH_API_KEY`, `TAVILY_API_KEY`, `EXA_API_KEY`, `PARALLEL_API_KEY`, `FIRECRAWL_API_KEY`) dibaca saat request, tidak dipersist; provider yang belum dikonfigurasi hanya dideteksi dan butuh satu klik di Settings.

Urutan default: BYOK dulu, lalu `searxng`, lalu `exa-mcp`. Provider tanpa key atau sedang cooldown di-skip. Tanpa provider siap → error `config`.

### Error → aksi

| Sinyal | Kind | Aksi |
|---|---|---|
| 401/403 | `auth` | disable untuk sesi; periksa key; Test/update key mengaktifkan lagi |
| 402/429; Tavily 432/433/434 | `quota` | cooldown `Retry-After`; fallback 60 s (429) / 15 mnt (402) |
| 408/425/5xx | `transient` | cooldown 30 s; lanjut |
| timeout / network | `network` | cooldown 30 s; lanjut |
| 404/405/501; 400/422 | `unsupported` | lanjut tanpa cooldown |
| 200 dengan JSON/isi rusak | `invalid_response` | lanjut tanpa cooldown |
| SearXNG 403 | `config` | disable + pesan "enable format=json in settings.yml" |
| Exa MCP 200 `_meta.ai.exa/rateLimited` | `quota` | cooldown |

Cooldown dan status disable **in-memory per sesi**; restart mereset. Tiap provider dapat `min(8 s, sisa waktu)` dari total 20 s; fallback sekuensial. Test connection memakai satu query `numResults=1`, tidak masuk history, dan tidak mengubah cooldown.

## Mode, approval, egress, dan budget

| Mode | Posisi | Maks call/run | Maks waktu search/run | MaxTurns |
|---|---|---|---|---|
| Chat | boleh | 2 | 30 s | 4 |
| Riset | didorong | 6 | 90 s | 10 |
| Penulisan | fact-check | 2 | 30 s | 4 |
| Analis Data | boleh | 2 | 30 s | 4 |
| Coding | boleh | 2 | 30 s | 4 |

Approval:

- First use per conversation → kartu approval.
- "Allow for this conversation" → allowance in-memory, hilang saat restart/hapus conversation.
- "Always allow in this project" → grant persisten; dibatalkan saat rantai provider berubah. `resourceOf("websearch", …)` mengembalikan `"websearch"`, sehingga satu grant mencakup semua query. Approval tetap terikat pada `ArgsHash` query yang persis.
- Conversation tanpa project hanya punya "Allow for this conversation" dan "Deny".
- Budget habis → tool error "web search budget exhausted for this run"; model menjawab dengan sumber yang ada.

Egress:

- Per call, bukan event run-level.
- Kartu approval: query + "akan dikirim ke provider web search yang aktif; tidak ada berkas atau isi project".
- Activity step: provider aktual + jumlah hasil.
- Source chip: provider asal.
- SearXNG loopback berlabel **local** dengan catatan instance dapat meneruskan query ke upstream; Exa MCP berlabel **remote shared pool**.

`websearch` selalu terdaftar di tool list sejak startup, termasuk tanpa provider; tidak ada hide/show dinamis. Mode gating lewat policy. Model `limitedSupport` tetap mendapat tool ini.

## Jalur keyless

**Exa MCP** (`exa-mcp`): opt-in, off by default, peringatan inline wajib terlihat sebelum enable. Tanpa akun, tanpa key, shared anonymous pool, 3 QPS/150 call per hari, IPv4 langsung, proxy environment diabaikan. Pakai `web_search_advanced_exa`; kalau gagal, jangan fallback ke tool basic dengan `site:`/`past week` — lanjut provider berikut. Search-only.

**SearXNG** (`searxng`): auto-probe `127.0.0.1:8888` dan tampilkan "terdeteksi, belum diuji"; URL manual tetap tersedia. `recency` → `time_range`; domain filter diabaikan; `numResults` dipotong lokal. `baseUrl`: HTTPS remote atau HTTP loopback; tanpa credentials/query/fragment; IP privat non-loopback ditolak. Test connection mendeteksi 403/JSON.

## Settings UI

Struktur gabungan dari prototype [Settings web search](https://github.com/amaldevice/Sasmita/issues/101):

1. Master switch "Pencarian web aktif".
2. Tabel rantai provider: urutan, akses/egress, key, status, tombol Uji, switch per provider.
3. Dua kartu keyless: SearXNG (URL + Test + deteksi) dan Exa MCP (peringatan + enable).
4. Catatan Mode Riset berupa chip, **bukan toggle deep research**.

Prototype: `prototypes/websearch-settings.html`, varian pemenang **D — Merged**, capture di branch `prototype/websearch-settings` (commit `9728969`). Saat implementasi, tulis ulang dengan benar di `frontend/src`; jangan promosikan kode prototype apa adanya.

## Sitasi

Model wajib mengutip URL yang benar-benar ada di `results`. UI menampilkan penanda `[n]` inline — hanya untuk nomor yang ada di `results` — dan satu tombol ringkas "**N sumber**" di bawah jawaban. Tombol itu membuka panel sumber: daftar bernomor berisi judul dan domain, dengan setiap item sebagai tautan yang membuka URL asli. Mengklik penanda inline membuka panel dan menyorot item yang sesuai. URL yang disebut model tetapi tidak ada di `results` tetap teks biasa, bukan chip maupun tautan sumber. Saat `error`/kosong, tampilkan "web search unavailable" tanpa penanda maupun tombol sumber.

Keputusan visual ini berasal dari [Prototype: source chip dan sitasi di jawaban](https://github.com/amaldevice/Sasmita/issues/105), varian **D — A + reveal** (inline citations dengan panel sumber yang bisa dibuka). Prototype: `prototypes/source-chips.html`, capture di branch `prototype/source-chips` (commit `887e6a6`). Saat implementasi, tulis ulang komponennya dengan benar di `frontend/src`.

## Keputusan arsitektur terkait

- [ADR-0002](../adr/0002-app-owned-model-adapters.md): adapter milik app, bukan SDK.
- [ADR-0006](../adr/0006-web-search-fallback-chain.md): rantai fallback, diperbarui untuk keyless.
- [ADR-0008](../adr/0008-default-provider.md): tanpa provider bawaan untuk model; tidak berubah.
- [ADR-0009](../adr/0009-keyless-web-search.md): pengecualian keyless opsional.

## Seam dan tes

- Unit: classifier error taxonomy (termasuk 200 rate-limited Exa MCP), normalisasi hasil, dedupe, budget, dan resolver key.
- Integrasi seam 1: chain dengan provider mock (BYOK → SearXNG → Exa MCP), fallback dan cooldown, tanpa jaringan nyata.
- Integrasi seam 1: tool contract dengan fixture merah hijau — output ≤4096 byte, 10 hasil, error JSON.
- Integrasi seam 2: approval first-use, grant project, invalidasi saat chain berubah, label egress, dan source chip.
- Playwright: Settings web search (master switch, reorder, Test, enable keyless) dan chip sesuai kontrak hasil.

## Kriteria selesai

- Tidak ada pertanyaan desain terbuka untuk v1; detail visual sitasi hanya refinement #105.
- [Pecah spec jadi ticket implementasi ready-for-agent](https://github.com/amaldevice/Sasmita/issues/103) bisa dibuat tanpa mengulang diskusi keputusan di atas.


## Lanjutan

Hardening dan observability sudah disjointkan di [Spec: Web search hardening & observability](https://github.com/amaldevice/Sasmita/issues/115): hasil web search dibungkus sebagai blok data tidak tepercaya di active context, dan setiap panggilan dicatat ke Diagnostics tanpa menyimpan teks query.
