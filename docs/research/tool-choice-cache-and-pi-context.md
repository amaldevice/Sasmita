# tool_choice, prompt cache, dan cara pi menjaga context (#220)

Riset untuk keputusan "turn terakhir harus memaksa jawaban teks (mis. `tool_choice: none`)".
Semua klaim di bawah berasal dari dokumentasi resmi provider atau kode yang terpasang; tiap
klaim menyertakan sumbernya. Bagian yang tidak bisa dibuktikan ditandai eksplisit.

## TL;DR

| Provider | Auto -> `tool_choice: none` | Hapus `tools` | Sumber |
|---|---|---|---|
| Anthropic Messages | Cache **messages** batal, tools+system tetap hit; perlu satu cache write baru untuk seluruh prefix pesan | Seluruh cache batal (tools, system, messages) | [prompt-caching](https://platform.claude.com/docs/en/build-with-claude/prompt-caching), [tool-use-with-prompt-caching](https://platform.claude.com/docs/en/agents-and-tools/tool-use/tool-use-with-prompt-caching) |
| OpenAI Chat Completions (auto prefix caching) | Tidak merusak prefix. Docs justru menyarankan `tool_choice: "none"` sebagai cara mematikan tool tanpa mengubah daftar tool | Miss (`tools_changed`) | [prompt-caching](https://developers.openai.com/api/docs/guides/prompt-caching), [diagnostics](https://developers.openai.com/api/docs/guides/prompt-caching/diagnostics), [keep-prefix-unchanged](https://developers.openai.com/api/docs/guides/keep-prefix-unchanged) |
| DeepSeek (Context Caching) | **Tidak didokumentasikan** — tidak ada pernyataan `tool_choice` ikut prefix atau tidak; ukur lewat `prompt_cache_hit_tokens` | Prefix berubah -> tidak match cache prefix unit | [kv_cache](https://api-docs.deepseek.com/guides/kv_cache/), [api reference](https://api-docs.deepseek.com/api/create-chat-completion) |
| OpenRouter | Prefix cache = aturan provider tujuan (pass-through). Response cache OpenRouter (opt-in) memakai SHA-256 seluruh request body, jadi `tool_choice` ikut jadi cache key | idem | [prompt-caching](https://openrouter.ai/docs/features/prompt-caching), [response-caching](https://openrouter.ai/docs/features/response-caching) |

Kesimpulan: **jangan pakai `tool_choice: none` sebagai mekanisme utama**. Di Anthropic itu
membatalkan cache seluruh riwayat pesan (persis bagian termahal dari satu run riset), dan di
OpenRouter mematikan response cache. Satu-satunya cara yang gratis di keempat jalur adalah
menambah instruksi sebagai **user turn baru** (append-only), karena itu hanya memperpanjang
prefix.

---

## 1. Dampak `tool_choice` ke prompt cache

### 1.1 Anthropic Messages API

Cache mengikuti hierarki render `tools` -> `system` -> `messages`. Tabel "What invalidates the
cache" menyatakan:

> | **Tool choice** | ✓ | ✓ | ✘ | Changes to the `tool_choice` parameter only affect message blocks |

— <https://platform.claude.com/docs/en/build-with-claude/prompt-caching>

Halaman tool-use menegaskan hal yang sama dan memberi saran workaround:

> | Changing `tool_choice` | Messages cache |
> *If you need to vary `tool_choice` mid-conversation, consider placing cache breakpoints before the variation point.*

— <https://platform.claude.com/docs/en/agents-and-tools/tool-use/tool-use-with-prompt-caching>

API reference juga memasukkan `tool_choice` sebagai "prompt-affecting parameter": cache
diagnostics punya alasan miss `unavailable` untuk "a request whose `model`, `system`, and `tools`
match the previous request's but whose other prompt-affecting parameters, such as `thinking` or
`tool_choice`, differ" — <https://platform.claude.com/docs/en/api/messages> (tipe
`CacheMissUnavailable`).

Konsekuensi untuk layout Sasmita saat ini (`internal/model/adapters/anthropic/adapter.go:181-233`):

- breakpoint 1h di akhir blok system (`adapter.go:202`) — entry ini hanya mencakup `tools`+`system`,
  jadi **tetap hit** saat `tool_choice` berubah;
- breakpoint 5m di blok terakhir (`adapter.go:226`) dan breakpoint tambahan di blok ke-20 dari
  belakang (`adapter.go:229-230`) — keduanya berada di wilayah `messages`, jadi **hash-nya berubah
  dan miss**;
- artinya turn yang memaksa jawaban harus **memproses ulang seluruh riwayat pesan** dan menulis
  entry baru. Harga tulis: 1.25x harga input untuk TTL 5 menit, 2x untuk TTL 1 jam; baca 0.1x
  (<https://platform.claude.com/docs/en/build-with-claude/prompt-caching#pricing>).

Catatan penting: dokumen tidak mempublikasikan di titik mana `tool_choice` dirender ke dalam
prompt, sehingga saran "breakpoint sebelum titik variasi" tidak bisa diterjemahkan menjadi
perhitungan pasti. Yang aman: anggap semua entry level-`messages` miss. Verifikasi empiris bisa
dipakai lewat cache diagnostics (<https://platform.claude.com/docs/en/build-with-claude/cache-diagnostics>)
atau rasio `cache_read_input_tokens` per turn.

**Menghapus `tools` berbeda dan lebih buruk.** Baris tabel "Tool definitions" menandai ✘ untuk
ketiga level: "Modifying tool definitions (names, descriptions, parameters) invalidates the entire
cache" (sumber yang sama). Jadi `tools: []` membatalkan juga cache tools dan system — dua entry
yang tadinya selamat.

Alternatif cache-netral yang didokumentasikan Anthropic untuk "memaksa" arah jawaban adalah
**prefill**: "If the final message uses the `assistant` role, the response content will continue
immediately from the content in that message." (<https://platform.claude.com/docs/en/api/messages>).
Ini hanya menambah blok di akhir, bukan mengubah parameter prompt. Tapi tidak portabel: model yang
tidak mendukung prefill mengembalikan 400 (halaman yang sama), dan OpenAI-compatible/DeepSeek tidak
punya prefill sama sekali.

### 1.2 OpenAI Chat Completions (automatic prefix caching)

`tools` adalah bagian dari prefix yang dirender ("Tools — Definitions and schemas"), dan daftar
"Which settings affect the cached prefix?" memuat `model`, `tools`, `parallel_tool_calls`,
`text.format`, `reasoning.effort`, `text.verbosity`, `image.context_compression`,
`context_management` — **`tool_choice` tidak ada di daftar itu**
(<https://developers.openai.com/api/docs/guides/prompt-caching>).

Lebih kuat lagi, panduan itu secara eksplisit menjadikan `tool_choice` sebagai cara yang benar
untuk mematikan tool tanpa merusak cache:

> **Disable tool use for a request.** Set `tool_choice` to `"none"` instead of removing the tool definitions.

— <https://developers.openai.com/api/docs/guides/prompt-caching> ("Manage tools with append-only
updates"). Diagnostik cache juga memakai `tools_changed` ("Tools were added, removed, or
reordered...") dengan saran yang sama
(<https://developers.openai.com/api/docs/guides/prompt-caching/diagnostics>). Panduan
"Keep the prefix unchanged" mengulang pola ini untuk mengganti tool set
(<https://developers.openai.com/api/docs/guides/keep-prefix-unchanged>).

OpenAI juga mendokumentasikan pola instruksi turn-terakhir yang cache-netral: "Use top-level
`instructions` for developer guidance that applies only to the current request. For example, you
can ask the model to summarize findings on the final turn of a workflow. Models starting with
GPT-6.2 ... append these instructions after `input`, beyond eligible cache breakpoints"
(<https://developers.openai.com/api/docs/guides/prompt-caching>). Token instruksi itu ditagih
sebagai uncached input setiap request, tapi prefix lama tetap bisa dipakai ulang — persis bentuk
yang setara dengan menambah user turn di layout Sasmita.

### 1.3 DeepSeek Context Caching

Docs hanya mendefinisikan mekanisme prefix: "If subsequent requests have overlapping prefixes with
previous requests, the overlapping part will only be fetched from the cache" dan "A subsequent
request can only hit the cache if it fully matches a cache prefix unit"; unit dipersist di batas
request (akhir input user dan akhir output model), lewat deteksi common prefix, dan pada interval
token tetap (<https://api-docs.deepseek.com/guides/kv_cache/>).

Tidak ada satu pun pernyataan di docs itu tentang `tool_choice`. Yang ada hanya definisi parameter:
"`none` means the model will not call any tool... `none` is the default when no tools are present.
`auto` is the default if tools are present", dan catatan bahwa `tool_choice: none` mematikan tool
calling walaupun `tools` diberikan
(<https://api-docs.deepseek.com/api/create-chat-completion>).

Jadi untuk DeepSeek statusnya **belum diketahui dari dokumentasi**. Karena `tools` diserialisasi ke
dalam input (dan karena itu bagian dari prefix), menghapus `tools` hampir pasti miss; `tool_choice`
tidak jelas apakah dirender ke prompt. Cara membuktikannya murah: dua request dengan riwayat dan
`tools` identik, `tool_choice` berbeda, lalu bandingkan `prompt_cache_hit_tokens` /
`prompt_cache_miss_tokens` (field yang didokumentasikan di halaman kv_cache).

### 1.4 OpenRouter

Ada tiga lapisan yang berbeda dan sering tertukar:

1. **Provider prefix caching** — pass-through; aturan provider tujuan berlaku (kalau rutenya ke
   Claude, aturan Anthropic di §1.1).
2. **Sticky routing** — dipakai untuk menjaga cache tetap hangat: "By default, OpenRouter
   identifies conversations by hashing the first system (or developer) message and the first
   non-system message"; bisa dipaksa lewat `session_id`; sesi sticky kedaluwarsa setelah 60 menit
   idle (<https://openrouter.ai/docs/features/prompt-caching>).
3. **Response caching OpenRouter** (opt-in `X-OpenRouter-Cache: true`) — "Cache key is derived from
   your API key, model, endpoint type, streaming mode, and a SHA-256 hash of the request body,
   ... including all parameters" (<https://openrouter.ai/docs/features/response-caching>). Di
   lapisan ini `tool_choice` **ikut** jadi cache key, jadi mengubahnya = miss.

---

## 2. Cara pi menjaga context

Sumber: dokumentasi terpasang di
`/Users/amalanfadil/.local/share/fnm/node-versions/v24.16.0/installation/lib/node_modules/@earendil-works/pi-coding-agent/`
(pi-coding-agent 1.9.1, dirujuk sebagai `$PI`), plus source TypeScript yang diekstrak dari
`sourcesContent` di `dist/**/*.js.map` (dirujuk sebagai `src/...` = `packages/coding-agent/src/...`).
Adapter provider (`packages/ai`) tidak ikut dalam sourcemap; klaim wire diambil dari byte
`dist/bundle/chunks/*.js` yang diminifikasi dan ditandai demikian.

### 2.1 Layout request dan session

"Pi builds a model request from the system prompt, active branch, available tools, and model
settings" (`$PI/docs/how-pi-works.md`). Session adalah file JSONL berisi tree entry `id`/`parentId`;
branch aktif menyuplai history (`$PI/docs/session-format.md`). Satu turn = satu respons asisten +
eksekusi tool + perekaman hasil; loop berlanjut hanya kalau ada tool result atau pesan antre
(`$PI/docs/how-pi-works.md`). **Tidak ada turn cap**: tidak ditemukan `maxSteps`/`maxTurns`/
`turnLimit` di bundle maupun di `src/`.

### 2.2 System prompt: sections + patch, bukan tulis ulang

System prompt dibangun sebagai sections bernama (`preamble`, `model`, `cwd`, project context files
seperti `AGENTS.md`, skills, dll) di `src/core/system-prompt.ts` (`BuildSystemPromptOptions`,
`SystemPromptSections`). Saat isinya berubah di tengah sesi, pi **tidak** menulis ulang system
message pertama; ia menghitung delta dan menambahkan satu system message baru:

```ts
const sections = diffSystemPromptSections(
    getCurrentSystemMessage(messages)?.sections ?? {},
    buildSystemPromptSections(options),
);
return sections ? { role: "system", content: "", sections, timestamp: Date.now() } : undefined;
```

— `src/core/agent-session.ts:1879-1883`, dengan `diffSystemPromptSections` di
`src/core/system-prompt.ts:237` (nilai `null` = section dihapus).

Kontraknya dinyatakan di docs:

> Prefer changing `sections`, `selectedTools`, or `promptGuidelines`: Pi diffs the resulting prompt
> sections against what the model already has and appends one system message patching only the
> changed sections. ... Models that accept system messages mid-conversation receive the patch in
> place and keep their cached prefix; other models get the replayed prompt as their system prompt,
> which is a cache miss once per change.

— `$PI/docs/extensions.md:657`

Dan `forceSystemPrompt` (mengganti seluruh prompt) secara eksplisit disebut "a cache miss when it
changes" (halaman yang sama).

### 2.3 Tools: loadout di system message pertama, delta ditambahkan

> Pi stores the initial prompt and tool loadout in the transcript's first system message, then
> appends tool and prompt deltas before the next model request. Providers that cannot represent a
> transition receive a complete transcript checkpoint, which may invalidate the cached prefix.

— `$PI/docs/extensions.md:2670`

Implementasinya: `SystemMessage` membawa `toolsAdded`/`toolsRemoved`, dan loadout bisa dipulihkan
dari transcript (`_restoreToolsFromTranscript`, `src/core/agent-session.ts:1939-1960`). Di adapter
Anthropic, delta itu dikirim sebagai blok di dalam system message, bukan dengan mengubah array
`tools`:

```
... blocks.push({type:"tool_removal",tool:{type:"tool_reference",name:...}});
    for(let definition of convertToolDefinitions(added)) blocks.push({type:"tool_addition",tool:{type:"tool_definition",definition}})
    blocks.length>0&&pendingSystemMessages.push({role:"system",content:blocks})
```

— `$PI/dist/bundle/chunks/anthropic-messages-PQS772LM.js` (minified; blok `tool_addition` /
`tool_removal`). Adapter OpenAI-compatible tidak punya jalur ini; tool tambahan hanya bisa dikirim
sebagai pesan `role:"system"` bergaya Kimi (`kimiToolMessage`) atau lewat checkpoint penuh
(`$PI/dist/bundle/chunks/openai-completions-CPU6U7AT.js`).

### 2.4 Breakpoint `cache_control` pi

Adapter Anthropic menaruh `cache_control` di tiga tempat (minified, file yang sama):

1. **tool definitions terakhir**: `...cacheControl&&index===tools.length-1?{cache_control:cacheControl}:{}`
   di dalam `convertTools`;
2. **blok system**: `params.system=[{type:"text",text:...,...cacheControl?{cache_control:cacheControl}:{}}]`;
3. **blok terakhir pesan terakhir**, hanya kalau tipenya `text`/`image`/`tool_result`/
   `tool_addition`/`tool_removal`.

Jadi pi memisahkan tiga entry cache (tools / system / messages), bukan satu. TTL/retensi diatur per
model lewat `promptCache.short`/`promptCache.long` (`$PI/docs/models.md:104-112`,
`$PI/docs/custom-provider.md:149`).

### 2.5 Cache warming (idle refresh)

`cacheWarming` (`"off" | "streaming" | "idle"`, default `"idle"`) menjaga cache tetap hangat sampai
30 menit antar-run, hanya jalan kalau model mendeklarasikan lifetime cache dan estimasi penghematan
>= $0.05; usage refresh dihitung ke total sesi tapi tidak masuk context
(`$PI/docs/settings.md:24-26`, implementasi `src/core/cache-warmer.ts`, keputusan
`evaluateCacheWarming` dari `@earendil-works/pi-ai`).

### 2.6 Thread continuation Anthropic (dan kenapa `tool_choice` relevan di sini)

Untuk Anthropic, pi bisa mengirim hanya pesan baru memakai `thread: {type:"create"}` /
`{type:"continue", previous_message_id}`. Sebelum continue, ia memverifikasi hash prefix:

```js
function hashThreadPrefix(model,params,messages){
  let {system,tools,thinking,output_config,tool_choice,betas,fallbacks}=params,
      settings=JSON.stringify([model.provider,model.baseUrl,params.model,system,tools,thinking,output_config,tool_choice,betas,fallbacks]),
      conversation=JSON.stringify(messages,(key,value)=>{ if(key!=="cache_control") ... });
  return shortHash(settings+conversation)
}
```

— `$PI/dist/bundle/chunks/anthropic-messages-PQS772LM.js`. Perhatikan: `cache_control` dibuang dari
hash (dekorasi wire), tetapi **`tool_choice` ikut di-hash**. Konsekuensinya, mengubah `tool_choice`
di tengah conversation membuat pi menganggap prefix berbeda dan memulai thread baru (mengirim ulang
seluruh riwayat). Ini konfirmasi tidak langsung dari sisi klien bahwa `tool_choice` adalah bagian
dari identitas prompt di Anthropic.

### 2.7 Compaction

Trigger: `contextTokens > contextWindow - reserveTokens`, default `reserveTokens` 16384,
`keepRecentTokens` 20k. Pi memotong di batas user-message, memanggil LLM untuk ringkasan
terstruktur, lalu **append** `CompactionEntry` berisi summary + `firstKeptEntryId`; request
berikutnya dibangun dari summary + pesan sejak entry itu. Entry asli tetap di session tree
(`$PI/docs/compaction.md:31-100`, `$PI/docs/how-pi-works.md`). Detail yang relevan untuk cache:

> Both use closely related structured formats and track file operations cumulatively. Summarization
> requests disable prompt-cache writes because these one-off prompts are unlikely to be reused.

— `$PI/docs/compaction.md:23`

### 2.8 Yang tidak dilakukan pi

- **Tidak ada pemaksaan jawaban final**: `tool_choice` hanya diteruskan kalau caller mengisinya
  (`options?.toolChoice&&(...params.tool_choice=options.toolChoice)` di kedua adapter; tidak ada
  pemakaian `toolChoice` di `src/`). Loop berhenti karena tidak ada tool call / ada pesan antre.
- **Tidak ada penguncian "tools beku per conversation"**: perubahan tool set adalah fitur
  (`pi.setActiveTools()`), diselesaikan dengan delta append-only di Anthropic dan checkpoint penuh
  di provider lain.

### 2.9 Relevansi dan konflik dengan ADR-0001

| ADR-0001 | pi | Catatan |
|---|---|---|
| Tools beku per conversation | Tool loadout bisa berubah; delta di-append (`tool_addition`/`tool_removal`) | pi lebih longgar, dan hanya "gratis" di Anthropic (beta). ADR lebih aman lintas provider: di OpenAI-compatible transisi = checkpoint penuh = miss |
| System statis, tanpa state per-request | System prompt memuat `cwd`, `model`, skills; perubahan dikirim sebagai patch system message | Patch append-only setara secara cache, tapi menambah system message mid-conversation; ADR melarangnya. Untuk Sasmita, larangan ADR lebih ketat dan konsisten dengan "instruksi tanpa placeholder per-request" |
| History append-only byte-identik | Session JSONL append-only + proyeksi per request | Selaras |
| Prefix hanya berubah lewat compaction | idem + cache warming + transisi tool | Selaras untuk compaction |
| Isi skill via tool result, bukan system prompt | Hanya name/description/path masuk system prompt, isi penuh on demand | Selaras (`$PI/docs/skills.md:43`) |
| (tidak ada) | Thread continuation Anthropic: kirim hanya pesan baru, verifikasi hash prefix | Bisa jadi arah optimisasi lanjutan; butuh dukungan beta dan `tool_choice` di hash |
| (tidak ada) | Cache warming idle (TTL refresh, ambang $0.05) | Kandidat untuk Sasmita (gap idle > 5 menit) |

---

## 3. Rekomendasi untuk Sasmita

Urutan pilihan, dari yang paling murah ke paling mahal:

### Opsi A (rekomendasi): instruksi pada user turn baru, `tool_choice` tidak disentuh

Pada turn terakhir (`internal/agent/loop.go:172`, saat ini langsung
`fmt.Errorf("agent exceeded %d tool turns")`), sebelum request dikirim, append satu user turn baru
berisi instruksi teks pendek, mis. "Tool budget habis. Jawab sekarang memakai hasil yang ada; jangan
memanggil tool lagi." Karena ini penambahan di ekor history, prefix tetap utuh dan hanya turn baru
yang diproses — sama dengan cara pi mengirim patch, dan sama dengan pola `instructions` "summarize
findings on the final turn" yang didokumentasikan OpenAI (§1.2).

Biaya: ~0 write tambahan, hanya token turn baru (read harga cache 0.1x untuk prefix lama).
Kelemahan: sifatnya instruksi, bukan jaminan.

### Opsi B (pengaman untuk Opsi A): tool result "budget habis", bukan eksekusi

Kalau model tetap mengeluarkan tool call pada turn final itu, jangan eksekusi dan jangan ubah
`tool_choice`: append `tool_result` (lewat `toolResultBlock`, `internal/agent/loop.go`) berisi
"tool budget exhausted; answer in text", lalu izinkan **satu** request terakhir di luar `maxTurns`.
Ini tetap append-only, jadi prefix tetap hit. Turn tambahan ini menggantikan error yang sekarang,
dan lebih jujur daripada `tool_choice: none` yang membatalkan cache seluruh riwayat.

### Opsi C: `tool_choice: "none"` sebagai flag per-provider

Pakai hanya kalau A+B terbukti tidak cukup untuk model tertentu. Profil biayanya:

- Anthropic: satu cache write untuk seluruh prefix pesan (1.25x untuk 5m, 2x untuk 1h); entry
  tools+system (breakpoint 1h di `adapter.go:202`) tetap terbaca.
- OpenAI Chat Completions: gratis menurut docs.
- DeepSeek: belum diketahui (§1.3) — ukur `prompt_cache_hit_tokens`.
- OpenRouter: mematikan response cache untuk request itu; prefix cache provider ikut aturan tujuan.

Kalau dipakai, jangan pernah menghapus `tools` (§1.1) dan jangan mengubah `tool_choice` bolak-balik
dalam satu conversation. Implementasi minimal: field baru di `requestBody`, mis.
`ToolChoice json.RawMessage \`json:"tool_choice,omitempty"\`` yang diletakkan setelah `System` dan
sebelum `Messages` (`internal/model/adapters/anthropic/adapter.go:168-179`), disetel hanya pada turn
final; `CanonicalRequest` tetap harus byte-stabil untuk turn lain.

### Estimasi biaya (ilustrasi, bukan angka pasti)

Asumsikan prefix pesan P = 60k token dan harga input $3/MTok. Opsi A menambah ~0 write; prefix lama
dibaca pada 0.1x. Opsi C menulis ulang seluruh prefix pesan pada 1.25x (TTL 5m): selisihnya
~60k x 1.15 x $3/MTok ≈ $0.21 per run, sekali per run, dan seluruh riwayat juga harus diproses ulang
(latensi). Harga mengikuti tabel di
<https://platform.claude.com/docs/en/build-with-claude/prompt-caching#pricing>.

### Verifikasi (goal-driven)

1. Golden test: request turn N harus prefix byte-exact dari turn N+1 **termasuk** turn final di
   mode "paksa jawaban" — perpanjang `internal/context/layout_test.go`
   (`TestBuildUsesFrozenToolsStaticSystemAndAppendOnlyHistory`) dengan satu kasus turn final.
2. Test adapter: `CanonicalRequest` pada turn final hanya menambah blok/pesan di ekor (tidak ada
   perubahan bytes sebelum `messages` terakhir) — `internal/model/adapters/anthropic/layout_test.go`,
   `internal/model/adapters/openai/layout_test.go`.
3. Di runtime, log `usage` per turn (`cache_read`/`cache_write`; Anthropic
   `cache_read_input_tokens`, OpenAI `prompt_tokens_details.cached_tokens`, DeepSeek
   `prompt_cache_hit_tokens`) dan pastikan turn final tidak menurunkan rasio hit.

---

## Sisa ketidakpastian (jangan diklaim lebih kuat dari ini)

- Anthropic tidak mempublikasikan di mana `tool_choice` dirender ke prompt; tabel invalidasinya
  menyiratkan seluruh cache `messages` batal, tapi saran "breakpoint sebelum titik variasi" bisa
  berarti sebagian entry awal masih selamat. Ukur dengan cache diagnostics.
- DeepSeek tidak mendokumentasikan interaksi `tool_choice` dengan Context Caching.
- Panduan prompt caching OpenAI yang dikutip membedakan model GPT-5.6+ dan model sebelumnya;
  pernyataan "`tool_choice` tidak mengubah prefix" konsisten di kedua bagian, tapi untuk model lama
  buktinya bersifat "tidak ada di daftar faktor prefix" + rekomendasi eksplisit, bukan tabel
  invalidation.
- Klaim wire pi di §2.3-2.6 berasal dari bundle minified (tanpa sourcemap), bukan source asli;
  perilaku tingkat tingginya dikonfirmasi oleh docs resmi pi yang dikutip berdampingan.
- Catatan samping (di luar lingkup #220): adapter Anthropic Sasmita mengirim field `session_id`
  (`internal/model/adapters/anthropic/adapter.go:172,186`). Field itu terdokumentasi di OpenRouter
  untuk sticky routing (<https://openrouter.ai/docs/features/prompt-caching>), tetapi tidak muncul
  di referensi Messages API Anthropic (<https://platform.claude.com/docs/en/api/messages>) — layak
  dicek terpisah.
