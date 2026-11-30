# Tanpa provider bawaan: BYOK atau server lokal yang terdeteksi

#63 membuka keputusan default provider untuk pengguna tanpa kunci. Kami memutuskan tidak menyertakan provider, akun, atau kunci bersama: pengguna memakai kunci sendiri untuk endpoint OpenAI-compatible atau Anthropic-compatible, atau memilih server lokal yang terdeteksi saat first run. Probe singkat di loopback menawarkan Ollama dan llama.cpp; LM Studio dipakai sebagai profil OpenAI-compatible tanpa kunci. Kunci masuk macOS Keychain, SQLite hanya menyimpan reference. Tanpa profil, run tidak dimulai dan pesan mengarahkan ke onboarding atau Settings.

## Catatan pembaruan

ADR ini ditulis untuk macOS dan menyebut "kunci masuk macOS Keychain". Implementasi saat ini memakai port `secrets.Store` dengan backend per-OS (Keychain, Windows Credential Manager, libsecret); keputusan tanpa provider bawaan dan aturan `secretRef`/`apiKeyEnv` tidak berubah. Lihat [configuration.md](../configuration.md).

## Dampak web search keyless

Keputusan ini berlaku untuk provider model dan tidak berubah untuk web search. [ADR-0009](0009-keyless-web-search.md) mengizinkan dua jalur web search tanpa kunci pengguna: SearXNG self-host dan Exa MCP. Keduanya bukan provider bawaan, tidak aktif diam-diam, dan tidak memakai kunci milik Sasmita. Exa MCP memakai shared anonymous pool yang harus diaktifkan eksplisit oleh pengguna; itu adalah pengecualian yang disadari, bukan kunci aplikasi bersama yang dibundel. Seperti provider model, web search tetap error `config` sampai pengguna memilih atau mengaktifkan penyedia.

## Considered Options

- Provider bawaan dengan kunci aplikasi bersama: praktis, tapi kuota, ToS, biaya, dan egress melekat pada akun bersama; ditolak untuk distribusi OSS.
- Tier gratis yang disertakan: mengikat UX pada kuota dan kebijakan pihak ketiga yang bisa berubah; ditolak sebagai default.
- Lokal saja: privat dan tanpa biaya, tetapi Mac 8 GB tidak selalu punya server atau model yang mampu menangani attachment; ditolak sebagai satu-satunya jalur.

## Consequences

- Onboarding (ID/EN) menawarkan server lokal sebagai "terdeteksi, belum diuji" atau jalur "Pakai API"; bila tidak ada yang terdeteksi, teks mengarahkan ke API, bukan ke akun Sasmita atau kredit gratis. Label egress tetap hanya untuk provider remote.
- File konfigurasi tetap menolak `apiKey` mentah: hanya `secretRef` dan `apiKeyEnv` yang disalin ke Keychain. Profil lokal tidak memerlukan kunci dan tidak mengirim header credential.
- Kebijakan ini tidak mengubah adapter: pengguna yang sudah punya profil tetap memakai adapter Anthropic-compatible atau OpenAI-compatible yang sama.
