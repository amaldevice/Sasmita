# Web search dengan rantai fallback BYOK dan jalur keyless opsional

TAD §24 membuka keputusan provider web search, dan Sasmita local-first serta tidak memungut biaya. Kami memutuskan satu tool `websearch` native dengan rantai provider yang bisa dikonfigurasi: BYOK dulu (**TinySearch → Tavily → Exa → Parallel**, Firecrawl sebagai tier 4 opsional), lalu **SearXNG self-host**, lalu **Exa MCP keyless yang opt-in**. Kunci tetap milik pengguna di `secrets.Store`; keyless Exa MCP adalah pengecualian yang disetujui pengguna (ADR-0009), bukan kunci bersama milik Sasmita. Query dikirim tanpa file/project, hasil diperlakukan sebagai data tidak tepercaya menurut TAD §11.6 dan §15, dan label egress plus source chip ditampilkan per pencarian.

## Catatan pembaruan

ADR ini ditulis ketika hanya macOS yang didukung, sehingga menyebut "kunci di macOS Keychain". Implementasi saat ini memakai port `secrets.Store` dengan backend per-OS (Keychain, Windows Credential Manager, libsecret); keputusan BYOK dan larangan kunci bersama tidak berubah. Lihat [configuration.md](../configuration.md).

## Pembaruan v1 (30 Nov 2026)

- Rantai default mengutamakan provider dengan key milik pengguna; provider tanpa key atau sedang cooldown dilewati. Semua Mode boleh memanggil `websearch`, dengan Riset mendapat budget lebih besar.
- `websearch.providers[]` di `config.json` men-seed SQLite; Keychain menang atas env, `apiKeyEnv` menyalin hanya bila kosong, dan env global dikenal hanya dideteksi di Settings.
- Hasil dinormalisasi menjadi URL, title, excerpt, `published`, dan provider; output dibatasi 4096 byte dengan maksimal 10 hasil; error dikembalikan sebagai JSON bertipe. Model tidak bisa memilih provider per panggilan.
- Approval first-use per conversation + project grant; grant dibatalkan saat rantai berubah. Semua provider gagal menghasilkan label "web search unavailable" tanpa sumber rekaan.
- Kesehatan provider adalah state eksplisit (`disabled`, `no_key`, `ready`, `cooling_down`, `disabled_for_session`). Refresh mempertahankan cooldown/disable sesi untuk provider dengan identitas yang sama; reset memerlukan keputusan eksplisit. `ChainHash` hanya mencakup identitas rantai yang tersimpan (id, `enabled`, `secretRef`, `baseUrl`, urutan): rotasi nilai kunci di bawah `secretRef` yang sama dan perubahan kesehatan tidak membatalkan allowance conversation maupun project grant.
- Detail kontrak dan urutan implementasi ada di [spec web search v1](../websearch-v1.md).

## Considered Options

- Satu key aplikasi bersama lewat MCP hosted seperti pola opencode: praktis, tetapi kuota dan ToS melekat pada akun bersama; ditolak untuk distribusi OSS.
- Google Custom Search JSON API: 100 query/hari gratis, tapi ditutup untuk pelanggan baru dan berhenti 1 Januari 2027; ditolak.
- Brave sebagai primary: sekarang $5 credit/bulan atau ~1.000 query, bukan 2.000 seperti dulu; layak sebagai fallback tambahan.
- Serper sebagai primary: 2.500 query sekali daftar, bukan kuota bulanan; cocok sebagai fallback ketiga atau keempat.
- SearXNG publik: instansi publik sering mematikan JSON dan/atau memblokir bot; ditolak. Self-host diterima sebagai jalur keyless privat, dengan syarat `format=json` diaktifkan.
- Scraping HTML Google/Bing/DuckDuckGo: rapuh dan berisiko melanggar ToS; ditolak.
- Exa MCP / Parallel Launch tanpa key: Exa MCP diterima sebagai jalur keyless **opt-in** (shared anonymous pool, 3 QPS/150 call per hari, IPv4 langsung); Parallel MCP Launch ditunda. Tidak ada kunci aplikasi bersama milik Sasmita.
