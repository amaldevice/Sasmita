# Web search keyless opsional: Exa MCP bersama dan SearXNG self-host

Status: accepted

ADR-0006 memakai kunci milik pengguna dan ADR-0008 menolak provider bawaan atau kunci bersama. Untuk pengguna yang tidak punya API key, kami mengizinkan dua jalur keyless yang **harus diaktifkan eksplisit**: SearXNG self-host dan Exa MCP. SearXNG menjaga query di mesin pengguna sendiri; Exa MCP memakai endpoint publik tanpa akun (shared anonymous pool, 3 QPS/150 call per hari, wajib IPv4 langsung). Keduanya bukan default, tidak dibundel, dan tidak pernah dipakai diam-diam: sebelum diaktifkan, `websearch` mengembalikan error `config`.

## Considered Options

- Exa MCP sebagai jalur default saat tidak ada key: praktis, tapi kuota bersama, tanpa SLA, tanpa isolasi per user, dan query dikirim ke endpoint publik; ditolak sebagai default, diterima hanya sebagai opt-in dengan peringatan.
- SearXNG publik: nyaman tanpa server, tetapi sering mematikan `format=json` dan memblokir bot; ditolak. Self-host diterima karena privat dan tidak ada biaya per query.
- DuckDuckGo unofficial / scraping HTML: rapuh dan berisiko terhadap ToS; ditolak.
- Menyertakan kunci aplikasi bersama: melanggar ADR-0008 dan memindahkan kuota/ToS ke akun Sasmita; ditolak.

## Consequences

- Exa MCP diberi label egress **remote shared pool**; SearXNG loopback diberi label **local** dengan catatan bahwa instance dapat meneruskan query ke mesin pencari upstream. Keduanya tetap memerlukan approval web search.
- Project grant web search dibatalkan saat rantai provider berubah, sehingga izin untuk satu tujuan tidak diam-diam mencakup provider baru.
- ADR-0006 diperbarui dengan kedua jalur ini; ADR-0008 tetap berlaku untuk provider model dan untuk larangan kunci bawaan.
- Kontrak detail ada di [spec web search v1](../websearch-v1.md).
