# Retrieval lokal Project document dengan SQLite FTS5 BM25 dan parsing murni Go

Status: accepted

Menindaklanjuti ADR-0005 (`CGO_ENABLED=0`, batas memori 8 GB), ADR-0007 (parsing dokumen murni Go), dan riset [#170](https://github.com/amaldevice/Sasmita/issues/170), dokumen referensi milik Project (**Project document**: PDF, DOCX, PPTX, Markdown, teks) diekstrak menjadi potongan per halaman/slide/bagian menggunakan Go murni dan diindeks pada SQLite external-content FTS5 (`project_doc_fts`, `unicode61 remove_diacritics 2`, `prefix='2 3'`, `bm25()`). Agent mengambil konteks secara *lazy* melalui `search_project_docs` dan `read_document`, bukan injeksi otomatis ke setiap turn (`ADR-0001`), dan seluruh teks dokumen serta snippet dibungkus label batas data tidak tepercaya (`TAD §20`).

## Considered Options

- **Vector database / local embedding model di proses aplikasi**: memberikan pencarian semantik, tetapi mengonsumsi ratusan MB hingga GB RAM di macOS lokal dan menambah runtime/model eksternal yang melanggar batas memori ADR-0005; ditolak untuk v1.
- **SQLite FTS5 contentless (`content=''`)**: lebih hemat penyimpanan, tetapi FTS5 melarang `snippet()` pada tabel contentless sehingga agent tidak mendapat cuplikan relevan tanpa baca penuh; ditolak dan diganti external-content (`content='project_doc_chunks'`).
- **Auto-inject ringkasan dokumen ke system prompt atau setiap turn**: merusak prefix *prompt cache* (`ADR-0001`) dan memboroskan anggaran token; ditolak. *Project instructions* dan metadata ringan masuk lewat *Context note* delta, sedangkan isi dokumen lewat panggilan tool.

## Consequences

- Nol MB tambahan RAM untuk runtime embedding/vector; seluruh biner tetap `CGO_ENABLED=0` dengan tambahan parser PPTX memakai `archive/zip` dan `encoding/xml` dari standard library.
- Batas v1 per Project: maksimal 32 MB per file (8 MB per XML entry pada DOCX/PPTX) dan 50 dokumen per Project; PDF tanpa lapisan teks ditandai `no_text_layer` (`Tanpa teks (scan)`).
- `tools.Scope` wajib membawa `ProjectID` untuk isolasi kueri SQLite per Project, dan `ctxlayout.labelUntrustedResult` diperluas agar melabeli output `search_project_docs` maupun `read_document`.
- Menghapus Project memindahkan percakapan di dalamnya kembali ke `NoProjectID` (*Tanpa proyek*) alih-alih menghapus riwayat chat pengguna.
- Pencarian semantik (mis. hybrid embedding API opsional) tetap mungkin ditambahkan pasca-v1 tanpa mengubah kontrak tool `search_project_docs` maupun chunk `part_index` yang selaras 1:1 dengan `read_document`.
