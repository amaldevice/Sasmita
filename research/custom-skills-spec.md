# Custom SKILL.md (`skills.sh` / Agent Skills) & `/` Slash-Command Integration (Ticket #173)

**Status:** Research complete (2026-12-08)  
**Scope:** Primary specification (`agentskills.io` / `skills.sh`), pure-Go YAML frontmatter parsing (`CGO_ENABLED=0`), and Sasmita codebase integration (`internal/modes`, `internal/genui`, `internal/context`, `internal/agent`, `internal/policy`, `frontend/src/lib/Composer.svelte`).

---

## 1. Spesifikasi Resmi Agent Skills (`agentskills.io`) & `skills.sh`

### 1.1 Sumber Primer yang Diverifikasi

1. **Agent Skills Specification** — [`agentskills/agentskills` `docs/specification.mdx`](https://github.com/agentskills/agentskills/blob/main/docs/specification.mdx) (canonical spec untuk `https://agentskills.io/specification`)
2. **Client Implementation Guide** — [`agentskills/agentskills` `docs/client-implementation/adding-skills-support.mdx`](https://github.com/agentskills/agentskills/blob/main/docs/client-implementation/adding-skills-support.mdx)
3. **Reference Parser & Validator (`skills-ref`)** — [`agentskills/agentskills` `skills-ref/src/skills_ref/parser.py`](https://github.com/agentskills/agentskills/blob/main/skills-ref/src/skills_ref/parser.py), [`validator.py`](https://github.com/agentskills/agentskills/blob/main/skills-ref/src/skills_ref/validator.py), [`models.py`](https://github.com/agentskills/agentskills/blob/main/skills-ref/src/skills_ref/models.py), [`prompt.py`](https://github.com/agentskills/agentskills/blob/main/skills-ref/src/skills_ref/prompt.py)
4. **`skills.sh` CLI & Discovery (`vercel-labs/skills`)** — [`vercel-labs/skills` `README.md`](https://github.com/vercel-labs/skills/blob/main/README.md), [`src/types.ts`](https://github.com/vercel-labs/skills/blob/main/src/types.ts), [`src/skills/frontmatter.ts`](https://github.com/vercel-labs/skills/blob/main/src/skills/frontmatter.ts), [`src/skills/discovery.ts`](https://github.com/vercel-labs/skills/blob/main/src/skills/discovery.ts), [`src/skills/sanitize.ts`](https://github.com/vercel-labs/skills/blob/main/src/skills/sanitize.ts), [`src/sources/skills-sh.ts`](https://github.com/vercel-labs/skills/blob/main/src/sources/skills-sh.ts)

Catatan: Repo Sasmita sendiri sudah menggunakan ekosistem `skills.sh` (`skills-lock.json:1-26`, lockfile v2) dengan skill terpasang di `.agents/skills/` (mis. `.agents/skills/statechart/SKILL.md:1-6`).

### 1.2 Struktur Direktori Skill

Menurut `specification.mdx`, sebuah skill adalah direktori berisi minimal `SKILL.md` (reference parser `find_skill_md` dalam `parser.py` memprioritaskan `SKILL.md` lalu fallback ke `skill.md`, sedangkan `adding-skills-support.mdx` dan `vercel-labs/skills` `discovery.ts` `hasSkillMd` memeriksa persis `SKILL.md`):

```text
skill-name/
├── SKILL.md          # Wajib: YAML frontmatter + instruksi Markdown
├── scripts/          # Opsional: skrip eksekusi
├── references/       # Opsional: dokumentasi on-demand (jaga 1 level dari SKILL.md)
└── assets/           # Opsional: template, gambar, skema/data statis
```

Lokasi scan standar lintas klien (`adding-skills-support.mdx`, "Where to scan"):
- **Project-level** (prioritas lebih tinggi saat kolisi nama): `<project>/.agents/skills/` (lintas klien) dan `<project>/.<client>/skills/` (mis. `.sasmita/skills/`, `.claude/skills/`).
- **User-level**: `~/.agents/skills/` dan `~/.<client>/skills/`.
- **Aturan scan praktis**: lewati `.git/`, `node_modules/`, `dist/`, `build/`, `__pycache__/` (`discovery.ts` `SKIP_DIRS`); batasi kedalaman scan (4–6 level, `maxDepth = 5` di `discovery.ts`) dan jumlah direktori; jaga path tidak keluar dari root via `realpath` (anti-traversal, `isSubpathSafe` di `discovery.ts`).
- **Trust check**: `adding-skills-support.mdx` menyarankan gating project-level skill terhadap status trust folder proyek agar repo asing tidak menginjeksi instruksi diam-diam.

### 1.3 Skema Frontmatter `SKILL.md` & Aturan Validasi

#### A. Field Resmi Core Spec (`agentskills.io` / `skills-ref/validator.py`)

`validator.py` menetapkan `ALLOWED_FIELDS = {"name", "description", "license", "allowed-tools", "metadata", "compatibility"}`:

| Field | Wajib | Tipe & Batas Resmi (`specification.mdx` & `validator.py`) | Keterangan |
|---|---|---|---|
| `name` | **Ya** | String, 1–64 karakter (setelah NFKC normalize & trim). Hanya Unicode lowercase alphanumeric (`c.isalnum()`) dan `-`. Tidak boleh diawali/diakhiri `-` atau mengandung `--`. Harus sama dengan nama direktori induk (`skill_dir.name`). | Identifier unik skill & nama slash command (`/skill-name`). |
| `description` | **Ya** | String non-empty, 1–1024 karakter. | Menjelaskan **apa** yang dilakukan skill dan **kapan** harus dipakai. Dimuat di Tier 1 catalog. |
| `license` | Tidak | String pendek (nama lisensi atau nama file lisensi). | Lisensi skill (mis. `Apache-2.0`, `MIT`). |
| `compatibility` | Tidak | String, 1–500 karakter jika diisi. | Kebutuhan environment (produk target, paket sistem, akses jaringan). |
| `metadata` | Tidak | Map `string -> string` (`dict[str, str]` di `models.py`; nilai non-string di-stringify oleh `parser.py`). | Properti tambahan milik klien/author (mis. `author`, `version`, `internal`). |
| `allowed-tools` | Tidak | String dipisah spasi (mis. `Bash(git:*) Bash(jq:*) Read`). Berstatus **Experimental**. | Daftar pre-approved tools yang diizinkan saat skill aktif. |

#### B. Field Ekstensi Ekosistem (`skills.sh`, Claude Code, klien kompatibel)

Dalam praktik ekosistem `skills.sh` dan klien seperti Claude Code:
1. **`version` & `author`**: Pada core spec `agentskills.io` (`specification.mdx`), `author` dan `version` ditempatkan di dalam `metadata:` (`metadata:\n  author: example-org\n  version: "1.0"`). Namun sejumlah skill publik juga menulis `version:` / `author:` / `tags:` langsung di top-level frontmatter.
2. **`tags`**: Bukan bagian dari `ALLOWED_FIELDS` core `skills-ref/validator.py`, melainkan ekstensi direktori/katalog (`[]string`, mis. untuk filter/pencarian).
3. **`metadata.internal`**: Didukung oleh `vercel-labs/skills` (`discovery.ts` `isInternalSkill`): jika `metadata.internal` bernilai `true`, `"true"`, atau `"1"`, skill disembunyikan dari instalasi/daftar default kecuali diminta eksplisit.
4. **`disable-model-invocation`**: Didokumentasikan eksplisit di `adding-skills-support.mdx` ("Filtering") dan dipakai langsung di repo ini (`.agents/skills/statechart/SKILL.md:4`: `disable-model-invocation: true`). Jika `true`, skill disembunyikan dari katalog Tier 1 agar model tidak memanggilnya otomatis, tetapi tetap dapat dipanggil pengguna secara eksplisit lewat `/skill-name`.
5. **`allowed-tools` format varian**: Core spec mendefinisikannya sebagai string dipisah spasi (`"Read Bash(git:*)"`), sementara beberapa skill klien menulisnya sebagai YAML list (`["Read", "Bash"]`). Parser Sasmita sebaiknya menerima keduanya (`string` maupun `[]string`).

#### C. Validasi Ketat vs Lenient (Rekomendasi Spec untuk Runtime)

`adding-skills-support.mdx` ("Lenient validation") membedakan **validasi authoring** (`skills-ref validate`) dengan **loading runtime klien**:
- **Wajib skip + log error** jika: YAML frontmatter rusak total, `description` kosong/hilang, atau `name` hilang/non-string (tanpa `name` dan `description`, progressive disclosure dan `/skill-name` tidak bisa bekerja).
- **Warn tetapi tetap muat** jika: `name` tidak sama dengan nama folder induk, `name` > 64 karakter, ada field top-level di luar core spec (seperti `tags`, `version`, `author`, `disable-model-invocation`), atau nilai `description` memiliki colon tidak dikutip (`description: Use when: ...`).
- **Sanitasi keamanan**: `vercel-labs/skills` `frontmatter.ts` secara eksplisit menolak `---js` / `---javascript` (mencegah RCE gaya `gray-matter`), dan `sanitize.ts` menghapus control characters / terminal escape codes serta menormalkan whitespace satu baris pada `name`/`description`. Untuk Sasmita, metadata skill berasal dari disk dan masuk ke prompt/UI, sehingga wajib dibatasi panjangnya, dibersihkan dari control chars, dan dicegah path traversal saat membaca resource (`scripts/`, `references/`, `assets/`).

### 1.4 Pola Progressive Disclosure (`adding-skills-support.mdx` & `specification.mdx`)

Tiga tingkat pemuatan agar context window tidak membengkak:

1. **Tier 1 — Catalog (~50–100 tokens/skill):** Di awal sesi, hanya `name` dan `description` (plus opsional `location`) dari skill yang lolos filter (`!disable-model-invocation`, aktif di Mode/Settings) yang diungkapkan ke model (mis. blok XML `<available_skills>` atau di deskripsi tool aktivasi). Jika tidak ada skill yang tersedia, blok dan tool aktivasi **dihilangkan total** (`adding-skills-support.mdx`).
2. **Tier 2 — Instructions (<5.000 tokens, `SKILL.md` body <500 baris):** Isi Markdown setelah penutup `---` (umumnya frontmatter di-strip, atau dipertahankan jika `compatibility` dibutuhkan) hanya dimuat saat diaktifkan:
   - **Model-driven activation**: model memanggil tool khusus (mis. `activate_skill(name)`) atau file-read. `adding-skills-support.mdx` merekomendasikan schema parameter dengan `enum` nama skill yang valid dan membungkus hasil dengan tag terstruktur (mis. `<skill_content name="...">...</skill_content>` plus daftar `<skill_resources>` tanpa membaca isi filenya).
   - **User-explicit activation**: pengguna mengetik `/skill-name` (dengan autocomplete). Harness langsung memuat konten skill ke konteks untuk turn tersebut sehingga model tidak perlu memanggil tool aktivasi lagi.
3. **Tier 3 — Resources (on-demand):** File di `scripts/`, `references/`, `assets/` hanya dibaca satu per satu jika dirujuk oleh instruksi Tier 2, tidak pernah dimuat eager.
4. **Manajemen konteks jangka panjang (Step 5):**
   - **Proteksi saat compaction**: jangan buang instruksi skill aktif secara diam-diam saat history diringkas (`adding-skills-support.mdx`, "Protect skill content from context compaction").
   - **Deduplikasi aktivasi**: lacak skill yang sudah aktif di percakapan agar tidak diinjeksi berulang-ulang dalam turn yang sama/berikutnya.

---

## 2. Opsi Parser YAML Frontmatter Go (`CGO_ENABLED=0`)

### 2.1 Status `go.mod` & Dependency Binary Sasmita Saat Ini

Pemeriksaan langsung pada `go.mod` dan graf dependensi terkompilasi (`go list -deps ./internal/...`):
- `go.mod:62`: `gopkg.in/yaml.v3 v3.0.1 // indirect` **sudah ada** di `go.mod` dan `go.sum:193`.
- `go mod why -m gopkg.in/yaml.v3` dan `go list -deps ./internal/...` membuktikan `gopkg.in/yaml.v3` **sudah terkompilasi masuk** ke paket internal Sasmita melalui rantai `internal/agent -> github.com/cloudwego/eino/schema -> github.com/wk8/go-ordered-map/v2 -> gopkg.in/yaml.v3`.
- `go.mod:38` juga sudah mengompilasi `github.com/pelletier/go-toml/v2 v2.0.9 // indirect` (melalui `eino/schema -> gonja`).
- Kepatuhan `ADR-0007` (`docs/adr/0007-parsing-libraries.md:3,15`): proyek mewajibkan pure Go dengan `CGO_ENABLED=0` dan mencatat dependensi/lisensi di `THIRD_PARTY_NOTICES.md`.

### 2.2 Perbandingan Opsi

| Opsi | Pure Go (`CGO_ENABLED=0`) | Tambahan Ukuran Binary | Lisensi | Keamanan & Kepatuhan Spec | Verdict |
|---|---|---|---|---|---|
| **1. Splitter delimiter (`~40 LOC` stdlib) + `gopkg.in/yaml.v3` (sudah di `go.mod`)** | Ya | **~0 B tambahan** (sudah ter-link via `eino/schema` -> `go-ordered-map/v2`) | MIT + Apache-2.0 | `v3.0.1` memperbaiki CVE-2022-28948 (panic DoS) & membatasi alias/anchor expansion (`excessive aliasing`). Mendukung penuh `metadata` map, block scalars (`>`, `\|`), list/string `allowed-tools`, dan unknown fields. | **Direkomendasikan** |
| **2. `github.com/adrg/frontmatter`** | Ya | **+~2–3 MB baru** (menarik `go.yaml.in/yaml/v3 v3.0.6` + `BurntSushi/toml v1.6.0` **duplikat** di luar `gopkg.in/yaml.v3` dan `pelletier/go-toml/v2`) | MIT | Wrapper frontmatter siap pakai, tetapi menduplikasi mesin YAML dan TOML yang sudah ada di `go.mod`. | **Tolak** (duplikasi dependensi) |
| **3. `github.com/goccy/go-yaml`** | Ya | **+~2.5–3.5 MB baru** | MIT | YAML 1.2 modern & aktif dirawat, tetapi menambah mesin YAML kedua di atas `gopkg.in/yaml.v3` yang tetap dibawa `eino`. | **Tolak** (bloat duplikat) |
| **4. Parser manual `strings.Cut` tanpa library YAML** | Ya | 0 B | Own code (MIT) | Cepat, tetapi rapuh untuk YAML multiline (`>`, `\|`), string ber-quote dengan escape, `metadata` nested map, dan YAML list pada `tags` / `allowed-tools`. | **Tolak** untuk YAML penuh; cukup pakai stdlib hanya untuk membelah delimiter `---` |

### 2.3 Rekomendasi Implementasi Parser di Sasmita

Promosikan `gopkg.in/yaml.v3` menjadi direct dependency (`go get gopkg.in/yaml.v3@v3.0.1` — tidak mengubah versi maupun `go.sum`) dan catat di `THIRD_PARTY_NOTICES.md`, lalu bungkus dengan extractor frontmatter tipis (~40–60 baris):

1. **Bounded read**: baca file `SKILL.md` dengan `io.LimitReader` (mis. maks 512 KiB–1 MiB total file, dan maks 64 KiB untuk blok frontmatter) untuk mencegah resource exhaustion.
2. **BOM & Line-ending normalization**: strip UTF-8 BOM `\xEF\xBB\xBF` (mengikuti `vercel-labs/skills` `frontmatter.test.ts`), normalisasi `\r\n` -> `\n`.
3. **Strict YAML-only delimiter**: harus diawali tepat `---\n` (tolak `---js`, `---toml`, atau teks tanpa frontmatter). Cari baris penutup `---` (`\n---` diikuti `\n` atau EOF). Bagian setelahnya adalah `Body` Markdown (di-trim).
4. **Fleksibilitas `allowed-tools` & `metadata`**:
   - Gunakan custom `UnmarshalYAML` pada tipe `AllowedTools` (`[]string`) agar menerima baik space-separated string (`"Read Bash(git:*)"`, sesuai core spec `agentskills.io`) maupun YAML sequence (`["Read", "Bash"]`).
   - Pada `metadata`, decode sebagai `map[string]any` lalu stringify nilai skalar menjadi `map[string]string` (meniru `skills_ref/parser.py`).
5. **Fallback YAML malformed ringan** (opsional sesuai `adding-skills-support.mdx`): jika `yaml.Unmarshal` gagal pada frontmatter dengan error syntax akibat colon tak dikutip di `description:` (contoh umum dari skill eksternal), hanya skip+log atau lakukan retry dengan quoting nilai `description:` satu baris sebelum menolak file.
6. **Validasi runtime lenient**: wajib tolak jika `name` atau `description` kosong; beri warning (tetapi muat) jika `name` tidak cocok dengan nama folder induk atau melewati 64 karakter; izinkan field non-core (`version`, `author`, `tags`, `disable-model-invocation`) untuk kompatibilitas `skills.sh`.

---

## 3. Analisis Integrasi Codebase Sasmita

### 3.1 `internal/modes/`, `internal/domain/`, `internal/appsvc/`, dan Frontend `Mode` (`SkillIDs`)

`SkillIDs` **sudah terpasang di seluruh lapisan kontrak Mode**, tetapi belum diaktifkan di runtime:
- `internal/modes/catalog.go:31-44`: `Mode` memiliki field `SkillIDs []string \`json:"skillIds"\`` dengan komentar *"Tool and skill IDs are references; their contents are never part of this catalog."* (`catalog.go:29-30`).
- `internal/modes/catalog.go:48-85`: Seluruh 5 built-in Mode (`chat`, `riset`, `penulisan`, `analis-data`, `coding`) saat ini mengisi `SkillIDs: []string{}`.
- `internal/modes/user.go:20-24`: `cloneMode` menyalin `mode.SkillIDs`.
- `internal/domain/modes.go:14`: `UserMode` menyimpan `SkillIDs []string`.
- `internal/persistence/migrations/019_init.sql:10` & `internal/persistence/repositories/modes.go:12,18-31,37,51,87`: Kolom `skill_ids_json TEXT NOT NULL DEFAULT '[]'` sudah ada di tabel `user_modes`, dinormalisasi (`normalizeModeIDs`: trim, dedup, sort) saat `CreateUserMode`/`UpdateUserMode`.
- `internal/appsvc/modes.go:19,46,155,207,226` & `internal/desktop/modes.go:18,33,64,114`: `UserModeInput`, `ModeDTO`, dan `ModeInputDTO` sudah meneruskan `SkillIDs`.
- `frontend/src/lib/modes.ts:11,26,79,87,209,228`: TypeScript interface `Mode`/`ModeInput` sudah memiliki `skillIds: string[]`, dan `frontend/src/fixtures/modes.json:2-6` dijaga sinkron dengan Go oleh `internal/modes/catalog_parity_test.go:15-27`.

**Gap yang ditemukan:** `internal/appsvc/run.go` memanggil `activeMode, err := s.selectMode(persistCtx, run.ModeID)` (`run.go:464`), memakai `activeMode.ToolsetIDs` (`run.go:470`) dan `activeMode.Workspace` (`run.go:495`), tetapi **belum membaca `activeMode.SkillIDs` sama sekali**. Selain itu, `domain.StartRunRequest` (`internal/domain/domain.go:154-163`), `desktop.StartRunRequestDTO` (`internal/desktop/bindings.go:144-152`), dan TS `StartRunRequest` (`frontend/src/lib/types.ts:210-218`) belum memiliki field eksplisit untuk skill yang dipilih per turn dari `/command` (mis. `SkillIDs []string`).

### 3.2 `internal/genui/tools.go` (`load_skill`) & Tool Discovery

Saat ini nama tool `load_skill` sudah dipakai secara khusus oleh Tier 1 GenUI:
- `internal/genui/tools.go:95-128`: `NewSkillTool()` mendaftarkan tool bernama `"load_skill"` dengan deskripsi *"Load the compact authoring rules for one UI block component before calling render_ui."* dan skema tetap `"required":["component"]` (`enum: ["chart","table","mermaid","kpi","math","slider","tabs","toggle"]`).
- `internal/appsvc/service.go:252`: `load_skill` didaftarkan ke `tools.Registry` sebelum `discovery.New(registry, ...)` membekukan daftar tool (`service.go:264-265`).
- `internal/modes/catalog.go:74`: `ModeAnalisData` menyertakan `"load_skill"` di `ToolsetIDs`.
- `internal/policy/policy.go:178-179`: `case "load_skill"` selalu `Allow` (`RiskReadOnly`, *"bounded catalog read"*).
- `internal/agent/engine.go:111-125`: `limitedSupportDefinitions` men-gate out `load_skill` dan `render_ui` untuk model S3 `LimitedSupport`.

**Implikasi desain:**
1. **Jangan tabrak kontrak `load_skill` GenUI** — `load_skill` sudah punya enum komponen UI dan di-gate oleh `LimitedSupport` bersama `render_ui`. Untuk custom `SKILL.md`, gunakan tool terpisah (mis. `activate_skill` atau `load_custom_skill` dengan parameter `name`) atau tetap gunakan `load_skill` hanya jika ingin migrasi breaking, yang lebih berisiko bagi tes `internal/genui/tools_test.go:85,112-115` dan `internal/agent/fixed_bugs_property_test.go:99`. Tool terpisah lebih bersih dan tidak ikut mati saat `LimitedSupport` aktif!
2. **Jaga aturan tool list beku (ADR-0001 & ADR-0003)**: `internal/context/layout.go:68,192` dan `internal/tools/discovery/service.go:45-58` mensyaratkan daftar `ToolDefinition` beku per conversation. Karena itu, jika tool aktivasi skill didaftarkan:
   - Jangan ubah `InputSchema` tool tersebut setiap kali file `SKILL.md` di disk bertambah/berubah di tengah percakapan (`enum` dinamis pada schema tool akan memutus prefix cache jika berubah antar turn, dan `discovery.Service.base` sudah dibekukan saat `Service.New`). Gunakan parameter `{ "name": { "type": "string" } }` dan validasikan terhadap registry skill saat `Execute`, sambil menyingkap daftar skill yang tersedia lewat `context_note` (lihat §3.3).
   - Atau daftarkan ke index discovery (`call_tool`) / native toolset dengan schema statis agar byte-stability prefix tetap terjaga 100%.

### 3.3 `internal/agent/`, `internal/context/`, ADR-0001 (Prompt Caching), Context Note & Compaction

Mekanisme request dan caching Sasmita saat ini:
1. **Layout Request (`internal/context/layout.go:22-24,82-198`, ADR-0001)**:
   - Urutan kawat selalu `[frozen tools][static system][byte-identical history][new user turn + context_note]`.
   - `BasicSystemPrompt` (`layout.go:22`) dan `StaticSystemPrompt` (`layout.go:24`) dilarang mengandung state dinamis per-request (`layout_test.go:61-66`).
   - `ActiveHistory` (`internal/modes/context.go:19-50`) menyisipkan `mode.Instructions` sebagai `RoleSystem` di awal history jika tidak kosong, lalu menyalin canonical messages secara append-only dan memfilter block asing antar provider.
   - `ADR-0001` (`docs/adr/0001-append-only-request-layout-for-prompt-caching.md:9`) menyatakan secara eksplisit: *"Isi skill dimuat lewat tool result, bukan system prompt; instruksi tanpa placeholder per-request."*
   - `GLOSSARY.md:75` juga mendefinisikan **Custom skill**: *"Paket instruksi Markdown `SKILL.md` berformat `skills.sh` (frontmatter metadata + instruksi) yang dapat dimuat selektif oleh pengguna lewat `/` atau folder skill sebagai bagian dari *Context note* (*progressive disclosure*)."*

2. **Context Note (`internal/context/note.go:15-71`, `note_registry.go:11-42`, `internal/appsvc/run.go:235-243`)**:
   - `NoteInput` (`note.go:15-19`) saat ini hanya memiliki `Workspace`, `Attachments`, dan `Memory`.
   - `NoteRegistry` (`note_registry.go:11-42`) menyimpan `NoteBuilder` per `conversationID` agar delta antar-conversation terisolasi.
   - Pada `appsvc/run.go:235-243`, hasil `s.notes.Next(...)` (atau `Observe(...)`) ditempel ke pesan user sebagai `domain.ContentPart{Type: "context_note", Text: note}`.
   - Di `Builder.Build()` (`layout.go:155-186`), karena `rawParts` melihat `Type == "context_note"` sebagai part kedua di pesan user, `Build()` mengonversinya menjadi blok `"text"` pada payload user turn ke provider. Sementara `Message.Text()` (`internal/domain/domain.go:102-110`) hanya menggabungkan `p.Type == "text"`, sehingga `context_note` tidak mengotori ringkasan teks UI/judul percakapan!
   - **Desain paling selaras ADR-0001 & GLOSSARY untuk Progressive Disclosure:**
     - **Tier 1 (Catalog) & User-Explicit Activation (`/skill-name`)**: Masuk melalui `context_note` pada user turn (delta-only melalui `NoteBuilder`), **bukan** lewat `StaticSystemPrompt` maupun `mode.Instructions`.
       - Jika daftar skill yang tersedia di proyek/Mode berubah (atau saat turn pertama ketika ada skill aktif untuk Mode/workspace), `context_note` memancarkan katalog ringkas (`name` + `description`, meniru `<available_skills>` tanpa mengulang di turn berikutnya kecuali ada delta/compaction). Skill dengan `disable-model-invocation: true` **tidak** dimasukkan ke katalog model, hanya tersedia untuk `/skill-name`.
       - Jika pengguna mengaktifkan skill secara eksplisit lewat `/` (atau dari `Mode.SkillIDs`), `context_note` pada user turn menyertakan instruksi penuh `SKILL.md` (terbungkus tag `<skill_content name="...">...</skill_content>` + daftar file di `scripts/`, `references/`, `assets/`), dan `NoteBuilder` / state per-conversation melacaknya agar tidak diinjeksi ulang jika sudah ada di active context (deduplikasi, Step 5 `adding-skills-support.mdx`).
     - **Tier 2 (Model-Driven Activation)**: Model memanggil tool aktivasi skill (mis. `activate_skill`), sehingga isi `SKILL.md` masuk sebagai `tool_result` dalam canonical history (`internal/agent/loop.go:391-408`) — persis memenuhi ADR-0001 baris 9 dan menjaga prefix turn sebelumnya 100% byte-identik.
     - **Tier 3 (Resources)**: File referensi dibaca on-demand oleh model menggunakan `read_project_file` / `read_document` jika berada dalam scope, atau tool read-only khusus root skill yang ter-allowlist di policy (lihat §3.4).

3. **Compaction (`internal/context/compaction.go:119-163`, `internal/appsvc/compaction.go:46-116`)**:
   - `Compact()` membagi history menjadi `omitted` dan `kept` (menyisakan `KeepUserTurns` terakhir) dan mengganti `omitted` dengan `record.SummaryMessage()`.
   - Karena `context_note` atau `tool_result` berisi skill dari turn awal akan masuk ke `omitted`, **compaction akan menghapus instruksi skill aktif** bila tidak dilindungi (`adding-skills-support.mdx` Step 5).
   - **Solusi di Sasmita**: Saat `EventContextCompacted` terjadi (atau saat `appsvc/run.go` memanggil `activeContext` dan mendeteksi ada `Compaction` yang menghilangkan turn tempat skill pernah diinjeksi), `NoteRegistry` / tracker skill aktif per conversation dapat di-reset/re-emit delta untuk skill yang masih aktif (mis. skill dari `Mode.SkillIDs` atau skill yang dipilih user di conversation), sehingga turn berikutnya langsung menyisipkan ulang `<skill_content>` via `context_note` tanpa menyentuh canonical history.

### 3.4 Policy & `allowed-tools` (`internal/policy/policy.go`, `internal/appsvc/run.go:469-505`)

- `internal/appsvc/run.go:469-470`: Saat ini `enforceToolset := !activeMode.BuiltIn` dan `allowedToolIDs := activeMode.ToolsetIDs`.
- `internal/policy/policy.go:117-129`: Jika `req.EnforceToolset == true`, tool di luar `req.AllowedToolIDs` langsung `Deny` (kecuali meta-tool `find_tools`/`call_tool` yang sudah di-resolve ke tool asli di `internal/agent/loop.go:248-259`).
- `internal/policy/policy.go:171-274`: Matrix policy bersifat **fail-closed** (`default: Deny`). Tool berisiko seperti `shell`/`run_script` (`policy.go:248-252`, hanya di `ModeCoding` dan selalu `Approval`), `websearch` (`policy.go:259-266`, `Approval` kecuali ada project grant), `read_project_file` / `read_document` (`policy.go:215-234`, wajib `withinScope(path, req.Scope.Roots)`).
- **Aturan keamanan `allowed-tools` dari `SKILL.md`**:
  1. `allowed-tools` dari file `SKILL.md` (terutama skill project-level yang bisa berasal dari repo eksternal) **TIDAK BOLEH** memperluas izin Mode, membypass `EnforceToolset`, membypass `withinScope`, atau melompati `Approval` (`TAD §15.3`, `GLOSSARY.md` "Approval").
  2. Jika diimplementasikan sebagai batas kebijakan, perlakukan `allowed-tools` hanya sebagai **penyempitan (intersection)** atau **metadata tampilan/peringatan** di UI jika skill meminta tool yang tidak tersedia pada Mode aktif (mis. `Bash` pada `Chat` atau `Analis Data`).
  3. Untuk resource skill di `~/.agents/skills/<name>/...` atau `<project>/.agents/skills/<name>/...`: karena `read_project_file` memvalidasi `withinScope(path, req.Scope.Roots)` (`policy.go:220`) dan di `run.go:495-500` Mode `"none"` mengatur `roots = nil`, pembacaan Tier 3 untuk user-level skills memerlukan jalur read-only terpisah yang terikat ke direktori skill aktif (anti-symlink-escape) atau memasukkan direktori skill yang diaktifkan secara eksplisit ke scope read-only khusus tool skill.

### 3.5 `frontend/src/lib/Composer.svelte` & Alur Submit (`frontend/src/App.svelte`)

Struktur `Composer.svelte` saat ini:
- **Props (`Composer.svelte:29-48`)**: menerima `value` (`$bindable('')`), `onsubmit: (text: string) => void`, `modes`, `models`, `modeId`, `modelId`, `attachments`, `onattach`, `onremoveattachment`, `working`, `oncancel`.
- **Chip area (`Composer.svelte:138-169`)**: `<div class="attachments" data-testid="attachment-list">` sudah merender chip di atas `<textarea data-testid="composer-input">` (`lines 170-178`). Active skill chips dapat dirender di strip ini (atau strip `.skills` tepat di atas/bersama `.attachments`) dengan tombol remove dan badge/tooltip nama skill.
- **Keyboard handler (`Composer.svelte:68-73`)**: `onkeydown` memblokir `Enter` tanpa `Shift` (dan di luar IME `event.isComposing`) lalu memanggil `requestSubmit()`.
  - **Titik integrasi `/` autocomplete**:
    - Ketika popover `/` terbuka (mis. mendeteksi token `/query` di awal baris/teks atau di posisi kursor sebelum spasi), `onkeydown` **harus menangani** `ArrowUp`, `ArrowDown`, `Tab`, `Enter` (memilih skill -> menambahkannya ke `selectedSkills` chip & menghapus token `/query` dari textarea), dan `Escape` (menutup popover) **sebelum** logika `requestSubmit()` di baris 69–72 berjalan.
    - `ready` (`Composer.svelte:50`) tetap memeriksa teks/skill sehingga pengguna bisa mengirim prompt dengan skill chip aktif, sementara `submit()` (`lines 55-65`) perlu meneruskan daftar skill ID aktif (mis. melalui parameter kedua `onsubmit(text, skillIds)` atau prop terpisah) ke `send()` di `frontend/src/App.svelte:912-960` -> `ipc.startRun({ ..., skillIds })`.
- **Toolbar bawah (`Composer.svelte:179-197`)**: `<div class="bar">` memuat tombol attach, `<ModeSwitch />`, spacer, dan tombol Send/Stop. Popover `/` diposisikan relatif terhadap `.composer` (`position: relative`, `Composer.svelte:208`) mengambang di atas composer, konsisten dengan pola `ModeSwitch`.

---

## 4. Ringkasan Keputusan & Rekomendasi untuk Kontrak Implementasi (#174)

1. **Adopsi Skema `SKILL.md` Kompatibel `agentskills.io` + `skills.sh`:**
   - Wajib: `name` (1–64 chars, kebab-case/Unicode alnum + `-`, validasi lenient dengan warning jika mismatch folder) & `description` (1–1024 chars).
   - Opsional core: `license`, `compatibility` (<=500 chars), `metadata` (`map[string]string`), `allowed-tools` (terima string spasi maupun YAML list).
   - Ekstensi `skills.sh` / klien: dukung parsing `disable-model-invocation`, `metadata.internal`, serta `version`, `author`, `tags` (tanpa menolak file). Tolak frontmatter non-YAML (`---js`) dan sanitasi string dari control chars.
2. **Parser Go Murni:** Gunakan stdlib untuk membelah delimiter `---` + `gopkg.in/yaml.v3` (`v3.0.1`, sudah ada di `go.mod:62` dan sudah ter-link di `internal/agent`) — `CGO_ENABLED=0`, 0 bloat binary tambahan, 0 dependency baru.
3. **Progressive Disclosure Tanpa Merusak Prompt Cache (ADR-0001):**
   - Jangan ubah `StaticSystemPrompt` atau `Builder.Tools` per-turn/per-skill.
   - Gunakan `NoteRegistry` / `context_note` untuk Tier 1 catalog delta & aktivasi eksplisit `/skill-name` (serta `Mode.SkillIDs`), dan gunakan tool aktivasi terpisah dari `load_skill` GenUI (`internal/genui/tools.go`) untuk model-driven Tier 2 activation via `tool_result`.
   - Lindungi skill aktif dari penghapusan diam-diam saat compaction (`internal/appsvc/compaction.go`) dengan re-emit delta pasca-compaction.
4. **Policy Fail-Closed (`internal/policy/policy.go`):** `allowed-tools` pada `SKILL.md` tidak boleh melonggarkan Mode toolset, workspace scope, atau approval gate; perlakukan sebagai penyempitan opsional / hint UI.
5. **UI Composer (`frontend/src/lib/Composer.svelte` & `App.svelte`):** Tambahkan `/` autocomplete popover yang mengintersep `onkeydown` sebelum `requestSubmit()`, chip skill aktif di area atas composer, dan teruskan `skillIds` di `StartRunRequest` hingga `internal/appsvc/run.go`.
