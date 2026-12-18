# Spike #253: `@openuidev/svelte-lang` (1.3.0) untuk Progressive Streaming & Visual Provider ACP

Tanggal: 18 Des 2026
Mesin ukur: Apple A18 Pro, RAM 8 GB (`hw.memsize = 8589934592`), macOS 27.2 (`26B123`), `darwin/arm64`
Paket diuji: `@openuidev/svelte-lang@1.3.0`, `@openuidev/lang-core@1.3.1`, `zod@^4.0.0`, `svelte@5.59.2`

## Ringkasan Eksperimen

Spike ini menguji integrasi dual-path OpenUI Lang pada Sasmita tanpa menjalankan Node.js di aplikasi produksi:

1. **Build-time generator ([spec.mjs](../../frontend/src/lib/openui/spec.mjs) & [generate-openui-prompt.mjs](../../scripts/generate-openui-prompt.mjs)):** Menghasilkan [openui_prompt.txt](../../internal/genui/openui_prompt.txt) (**5.462 bytes**) yang di-embed ke binary Go melalui `//go:embed` di [openui_prompt.go](../../internal/genui/openui_prompt.go). Skema Zod dibagi langsung (single source of truth) antara generator prompt build-time dan runtime Svelte lazy library.
2. **Routing provider `acp` & gate `LimitedSupport` ([engine.go](../../internal/agent/engine.go)):**
   - Provider `acp` dengan `LimitedSupport == false` menerima `BasicSystemPrompt + OpenUIInlinePrompt()` sehingga agen ACP dapat merender blok Tier 1 (`UIBlock`, `KPI`, `Chart`, `Table`, `Callout`, `Timeline`, `EvidenceStrip`, `Mermaid`, `Math`, `Map`, `QuoteCheck`) inline dalam pagar ```` ```openui-lang ```` saat streaming.
   - Model dengan `LimitedSupport == true` (baik native maupun ACP) tetap hanya menerima `BasicSystemPrompt` — diverifikasi oleh [openui_gate_test.go](../../internal/agent/openui_gate_test.go).
   - Provider tool-calling native tetap mempertahankan `StaticSystemPrompt` (`render_ui` JSON + SQLite provenance) tanpa perubahan byte prefix.
3. **Lazy-load & Guardrail Markdown fallback ([detect.ts](../../frontend/src/lib/openui/detect.ts), [AnswerText.svelte](../../frontend/src/lib/AnswerText.svelte), [OpenUILazyBlock.svelte](../../frontend/src/lib/openui/OpenUILazyBlock.svelte)):**
   - Percakapan teks/Markdown biasa tidak pernah mengunduh chunk `@openuidev/svelte-lang` maupun `zod`.
   - Saat streaming, pagar ```` ```openui-lang ```` yang belum tertutup sudah di-parse inkremental; komponen muncul bertahap segera setelah `root = UIBlock(...)` terbaca (`streamed` → `completed` → `reload` persisten).
   - Jika sintaks rusak, komponen tak dikenal (mis. model lokal tanpa OpenUI Gateway Autofix), atau `root` null, renderer jatuh kembali mulus ke `<Markdown>` (`openui-fallback-markdown`) tanpa banner error atau flicker.

## Hasil Pengukuran

### 1. Ukuran Bundle Produksi (`vite build` + `mygo build`)

| Artefak | Sebelum (`49e4013`) | Sesudah Spike `#253` | Delta |
|---|---:|---:|---:|
| Main JS (`assets/index-*.js`) | `509.74 kB` (`156.14 kB` gzip) | `515.10 kB` (`157.76 kB` gzip) | `+5.36 kB` (`+1.62 kB` gzip) |
| Lazy chunk OpenUI (`assets/OpenUILazyBlock-*.js`) | `—` | `208.95 kB` (`66.99 kB` gzip) | Dimuat hanya saat ada blok OpenUI |
| Lazy CSS (`assets/OpenUILazyBlock-*.css`) | `—` | `0.75 kB` (`0.39 kB` gzip) | Dimuat hanya saat ada blok OpenUI |
| Embedded Go prompt (`internal/genui/openui_prompt.txt`) | `0` | `5.462 bytes` | Statis build-time, `0` Node runtime |
| Paket desktop macOS (`Sasmita.app` / `.dmg`) | `—` | `27.8 MB` / `9.8 MB` | Termasuk aset & binary Go+MyGo |

### 2. Latensi Parser (`@openuidev/lang-core` `createParser`)

- Rata-rata waktu parse 1 siklus chunk (`UIBlock` + `KPI` + `Chart`, 200 iterasi di Node v24.16.0): **`0.034 ms/parse`** (jauh di bawah budget frame `16 ms`).

### 3. Pengukuran Memori & RSS (`≤250 MB` Chat Target)

**Baseline packaged MyGo desktop (`Sasmita.app` idle, `ps -Ao pid,ppid,rss,comm`):**

| Proses | RSS | Target S1 |
|---|---:|---|
| `Sasmita.app` | `70,032 KB` (`~68.4 MB`) | — |
| `com.apple.WebKit.WebContent` | `50,624 KB` (`~49.4 MB`) | — |
| **Total pohon proses packaged (idle)** | **`120,656 KB` (`~117.8 MB`)** | **`≤150 MB` idle / `≤250 MB` chat** |

**Delta WebEngine / JS Heap saat render OpenUI aktif (`vite preview` + Playwright Chromium):**

| Skenario | `usedJSHeapMB` | `totalJSHeapMB` | Delta Heap vs Plain | Process Tree RSS | Delta RSS vs Plain |
|---|---:|---:|---:|---:|---:|
| Chat Markdown biasa (`?fake=1`) | `5.07 MB` | `6.83 MB` | `baseline` | `417.9 MB` | `baseline` |
| Render OpenUI Lang (`?fake=1&ui=openui`) | `6.86 MB` | `10.14 MB` | **`+1.79 MB`** | `428.5 MB` | **`+10.6 MB`** |
| OpenUI invalid -> fallback Markdown (`?fake=1&ui=openui-invalid`) | `5.91 MB` | `9.03 MB` | `+0.84 MB` | `422.3 MB` | `+4.4 MB` |

Proyeksi total chat packaged MyGo saat OpenUI aktif (`~117.8 MB` baseline + `+10.6 MB` delta render OpenUI ≈ **`~128.4 MB`**) berada jauh di bawah batas `250 MB` pada target S1 (`docs/spike-plan.md`).

> **Catatan kejujuran:** Pengukuran RSS packaged `Sasmita.app` menggunakan kondisi idle dengan database kosong (WebKit XPC process sharing macOS membuat atribusi XPC bersifat inferensial), sedangkan delta aktif OpenUI diukur melalui production preview bundle pada Chromium. Tingkat kepatuhan generasi OpenUI Lang oleh model ACP nyata tanpa OpenUI Gateway (mis. Claude CLI / Codex CLI / model lokal) masih memerlukan run live terpisah seperti gate S3 (`docs/benchmarks/s3-tool-visual.md`).

## Rekomendasi: **GO (Scoped)**

**Keputusan: GO dengan batasan ruang lingkup yang sudah diimplementasikan:**

1. **Pertahankan jalur `acp` (`!LimitedSupport`) + lazy-load `@openuidev/svelte-lang` (`1.3.0`):**
   - Biaya bundle awal nyaris nol (`+1.62 kB` gzip), chunk `OpenUILazyBlock` (`66.99 kB` gzip) hanya diunduh ketika jawaban berisi blok OpenUI, dan memori tambahan (`+1.79 MB` JS heap / `+10.6 MB` RSS delta) menjaga chat tetap jauh di bawah `250 MB`.
2. **Jangan menggantikan jalur tool `render_ui` native untuk provider non-ACP:**
   - Jalur native (`sasmita.ui/v1` JSON lewat `render_ui`) tetap unggul untuk validasi ketat koordinat `Map`, binding URL `QuoteCheck` (`EnforceQuoteCheckSources`), provenance SQLite `query_table`, serta state interaktif dua arah di Workbench.
3. **Pertahankan guardrail `LimitedSupport` dan fallback Markdown:**
   - Model `LimitedSupport` tidak pernah menerima prompt OpenUI Lang, dan respons yang gagal parse langsung jatuh ke `<Markdown>` tanpa memecah UI.
