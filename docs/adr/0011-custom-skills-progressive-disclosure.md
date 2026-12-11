# Custom SKILL.md (skills.sh) dengan Progressive Disclosure melalui Context Note

Status: accepted

Menindaklanjuti ADR-0001 (prefix prompt cache beku), ADR-0003 (tool discovery), prototipe [#172](https://github.com/amaldevice/Sasmita/issues/172), dan riset [#173](https://github.com/amaldevice/Sasmita/issues/173), Sasmita mendukung paket instruksi portabel `SKILL.md` berstandar `agentskills.io` / `skills.sh` dengan *progressive disclosure* melalui `context_note` dan tool aktivasi terpisah, tanpa memodifikasi `StaticSystemPrompt`, daftar tool beku, maupun kontrak `load_skill` GenUI.

## Considered Options

- **Menyuntikkan isi seluruh skill ke `StaticSystemPrompt` atau `mode.Instructions`**: memutus prefix *prompt cache* setiap kali user memilih `/skill` berbeda atau menambah `SKILL.md` baru, serta memboroskan token; ditolak.
- **Memperluas tool `load_skill` milik GenUI (`internal/genui/tools.go`)**: mencampurkan aturan komponen Tier 1 UI (`enum` tetap, di-gate oleh `LimitedSupport`) dengan skill bebas milik pengguna dan berisiko memecah kontrak tes GenUI; ditolak dan diganti tool baru `activate_skill` berparameter statis `{name: string}`.
- **Memakai `allowed-tools` sebagai filter keras atau pelonggar policy**: memperluas izin dari file `SKILL.md` melanggar model keamanan fail-closed (`TAD §15.3`), sedangkan intersection per skill berisiko saling memblokir saat pengguna memanggil beberapa skill sekaligus lewat `/`; ditolak.

## Consequences

- **Parser & dependensi (`CGO_ENABLED=0`)**: mempromosikan `gopkg.in/yaml.v3` (sudah ada sebagai transitive dependency via Eino di `go.mod`) menjadi direct dependency dengan splitter `---` terbatas (~40–60 LOC), menolak `---js`, dan memvalidasi field wajib `name`/`description` secara lenient dengan sanitasi control chars.
- **Discovery, penyimpanan UI, & prioritas kolisi**: skill yang dibuat atau di-paste lewat drawer UI disimpan ke `~/.sasmita/skills/<name>/SKILL.md`. Saat ada kolisi nama, urutan prioritas adalah Project-level (`.sasmita/skills/` > `.agents/skills/`) di atas User-level (`~/.sasmita/skills/` > `~/.agents/skills/`). Pemindaian global `~/.agents/skills/` dapat dinyalakan/dimatikan lewat pengaturan pengguna (default atau pilihan antara *hanya `.sasmita`* vs *sertakan `.agents`*), dan folder Project eksternal memerlukan persetujuan trust sebelum dimuat otomatis.
- **Progressive disclosure & compaction**:
  - Pilihan `/` (`StartRunRequest.SkillIDs`) dan `Mode.SkillIDs` menyisipkan `<skill_content>` melalui `context_note` (`NoteRegistry`) dan di-re-emit otomatis jika percakapan mengalami *compaction*; chip di composer direset setelah pesan terkirim.
  - Katalog skill ringan (`name` + `description`, kecuali `disable-model-invocation: true`) dikirim sebagai delta di `context_note`, dan model dapat mengaktifkan skill on-demand melalui `activate_skill(name)` (serta membaca file Tier 3 `references/`/`assets/`/`scripts/` secara read-only terkurung melalui `read_skill_resource`).
- **Policy tetap fail-closed**: `allowed-tools` pada `SKILL.md` diperlakukan sebagai hint informasi dan peringatan kompatibilitas di UI; `EnforceToolset`, `Scope.Roots`, dan gerbang `Approval` tetap sepenuhnya dikendalikan Mode dan Policy engine.
