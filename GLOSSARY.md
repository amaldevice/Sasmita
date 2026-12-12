# Glossary

**Canonical history**: Seluruh pesan dan event tool sebuah conversation, disimpan permanen. Tidak pernah diubah setelah ditulis.
_Avoid_: memory, context

**Active context**: Isi yang dikirim ke model untuk satu langkah. Turunan dari canonical history, bukan sumber kebenaran.
_Avoid_: history, prompt

**Context note**: Informasi dinamis (pergantian tanggal, perubahan workspace, lampiran, memory hasil retrieval) yang ditempel ke user turn, berisi hanya apa yang berubah sejak note sebelumnya. Setelah terkirim menjadi bagian canonical history dan tidak diubah.
_Avoid_: system reminder, injected context

**Mode**: Lingkungan kerja sebuah run: instruksi, tools, skills, workspace, izin, dan kebijakan context, misalnya Mode Chat, Riset, Analis Data, Penulisan, Coding. Model hanya salah satu field-nya.
_Avoid_: harness, harness profile, agent, asisten

**UI block** (Tier 1): Visual inline yang dideskripsikan sebagai data deklaratif dan dirender oleh komponen milik Sasmita.
_Avoid_: widget, GenUI component

**Sandboxed artifact** (Tier 2): Kode HTML/JS buatan model yang dijalankan terisolasi dari aplikasi, tanpa akses ke data atau kemampuan desktop.
_Avoid_: preview, app, canvas

**Artifact runtime**: Kumpulan library berversi tetap yang boleh dipakai sandboxed artifact. Setiap artifact mencatat versi runtime-nya.
_Avoid_: CDN, dependencies

**Compaction**: Penggantian bagian lama canonical history di active context dengan ringkasan terstruktur, dipicu saat mendekati batas budget.
_Avoid_: truncation, sliding window

**Approval**: Persetujuan pengguna untuk satu panggilan tool berisiko. Terikat pada hash argumen yang persis dan snapshot policy; mengubah argumen membatalkannya. Bukan izin umum untuk tool tersebut.
_Avoid_: permission, izin tool selamanya

**Policy snapshot**: Versi dari aturan policy (TAD §15.3) yang disimpan bersama approval. Perubahan policy membuat approval dan grant lama tidak berlaku.
_Avoid_: config, setting

**Run**: Satu pekerjaan agent untuk menjawab satu pesan pengguna, dari antre sampai selesai, gagal, atau dibatalkan. Run yang dilanjutkan setelah restart adalah attempt baru yang terikat ke run asalnya.
_Avoid_: request, job, session

**Turn**: Satu panggilan model di dalam run, beserta eksekusi tool yang diminta model pada panggilan itu.
_Avoid_: step, iteration, round

**Checkpoint**: Rekaman turn yang sedang berjalan dalam sebuah run, termasuk status tiap tool call-nya. Memungkinkan run dilanjutkan setelah aplikasi dimulai ulang tanpa memanggil model ulang, tanpa meminta approval yang sama dua kali, dan tanpa menjalankan tool dua kali.
_Avoid_: cache, session

**Web search**: Pencarian web remote yang dibatasi satu query per panggilan dan mengembalikan hasil ternormalisasi; bukan pengambilan halaman penuh.
_Avoid_: browse, crawl, scraping

**Search result**: Satu hasil web search berisi title, URL absolut, excerpt pendek, dan tanggal terbit opsional; hanya URL dari hasil ini yang boleh dikutip.
_Avoid_: link, source tanpa URL

**Source chip**: Chip sitasi di jawaban yang diturunkan dari `results[].url`/`title` sebuah web search, bukan dari teks model.
_Avoid_: citation badge, footnote

**Deep research**: Beberapa panggilan web search berurutan dalam satu run di Mode Riset, dengan batas total query yang ditetapkan Mode.
_Avoid_: long search, multi-search

**Provider chain**: Urutan provider web search yang dipakai satu per satu; provider tanpa key atau sedang cooldown dilewati, dan model tidak memilih provider per panggilan.
_Avoid_: fallback list, provider pool

**Cooldown**: Jendela waktu di mana satu provider web search tidak dicoba lagi setelah error quota atau transient. Disimpan in-memory per sesi.
_Avoid_: backoff, retry delay

**BYOK**: Key milik pengguna yang disimpan di OS credential store dan dikirim langsung dari app ke provider, tanpa server Sasmita di tengah.
_Avoid_: shared key, bundled key

**Keyless provider**: Provider web search yang bisa dipakai tanpa key pengguna, yaitu SearXNG self-host dan Exa MCP.
_Avoid_: free provider, anonymous search

**Conversation allowance**: Izin web search in-memory untuk sisa satu conversation setelah pengguna memilih "Allow for this conversation"; hilang saat restart atau conversation dihapus.
_Avoid_: session grant, temporary permission

**Shared pool**: Endpoint keyless tanpa akun yang membagi kuota antar pengguna anonim, seperti Exa MCP; bukan akun pengguna dan tidak punya SLA atau isolasi per user.
_Avoid_: free tier, anonymous account

**Project grant**: Izin persisten per project untuk satu tool, terikat pada policy snapshot dan resource; grant web search dibatalkan saat rantai provider berubah.
_Avoid_: permanent permission, global allow

**Egress label**: Label yang menyebut tujuan dan isi data yang keluar, misalnya query web search dan provider yang menerimanya; ditampilkan sebelum dan sesudah call.
_Avoid_: privacy badge, network notice

