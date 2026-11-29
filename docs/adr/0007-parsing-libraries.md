# Pustaka parsing dokumen murni Go untuk PDF, DOCX, dan XLSX

#63 memutuskan lampiran dokumen diekstrak menjadi teks terstruktur, bukan dikirim sebagai byte mentah atau native part ke model, dan #73 meminta keputusan pustaka serta lisensinya dicatat. Kami memutuskan seluruh jalur parsing memakai Go murni agar `CGO_ENABLED=0` tetap berlaku (ADR-0005, batas memori 8 GB, tanpa CPython/wheel native): **PDF** dibaca lapisan teksnya dengan `github.com/ledongthuc/pdf` (BSD-3-Clause, turunan `rsc.io/pdf`, tanpa CGO), **DOCX** dibaca langsung dari `word/document.xml` di dalam paket ZIP memakai `archive/zip` dan `encoding/xml` dari standard library (judul, paragraf, daftar, tabel), dan **XLSX** akan memakai `github.com/xuri/excelize/v2` (BSD-3-Clause) untuk #74/#75. OCR tidak masuk cakupan: PDF tanpa lapisan teks menghasilkan hasil bertipe `no_text_layer` yang bisa dijelaskan model, bukan gambar yang dikirim ke provider. `read_document` mengembalikan teks dengan anchor halaman (PDF) atau bagian/judul (DOCX), memuat per halaman/bagian, mematuhi scope proyek+lampiran dan output cap, serta tidak memerlukan approval karena bersifat read-only; `read_project_file` tetap untuk teks biasa.

## Considered Options

- `github.com/gen2brain/go-fitz` (MuPDF) untuk PDF: cepat dan menangani OCR, tetapi butuh CGO dan biner native berat; ditolak karena merusak `CGO_ENABLED=0` dan budget memori.
- `rsc.io/pdf` langsung untuk PDF: murni Go dan BSD-3-Clause juga, tetapi tidak dirawat lagi; dipakai lewat fork `ledongthuc/pdf` yang tetap murni Go dan mendukung ekstraksi per halaman.
- Konversi DOCX lewat LibreOffice/pandoc: hasil rapi, tetapi butuh process eksternal dan dependensi sistem; ditolak. Membaca `word/document.xml` langsung cukup untuk judul, paragraf, daftar, dan tabel tanpa CGO.
- `github.com/tealeg/xlsx` atau parser XLSX buatan sendiri: yang pertama kurang terawat, yang kedua rapuh terhadap format; excelize (BSD-3-Clause) dipilih untuk XLSX di #74/#75.
- OCR (misalnya Tesseract) untuk PDF scan: ditolak untuk fase ini; pengguna diberi hasil `no_text_layer`, bukan gambar yang dikirim ke model.

## Consequences

- `CGO_ENABLED=0` tetap berlaku untuk build aplikasi; tidak ada library native yang masuk rantai build atau distribusi.
- `go.mod` dan `THIRD_PARTY_NOTICES.md` mencatat `github.com/ledongthuc/pdf` sebagai dependensi langsung berlisensi BSD-3-Clause; excelize dicatat sebagai keputusan untuk XLSX ketika #74/#75 menambahkannya.
- Teks hasil ekstraksi selalu berada di dalam field data JSON yang diberi label tidak tepercaya, bukan instruksi sistem; teks dokumen yang menyamar sebagai perintah tetap menjadi data (TAD §20).
- PDF tidak pernah dikirim sebagai native file part ke provider, termasuk provider yang mendukungnya; tidak ada provider file-upload API pada fase ini.
- Batas halaman/bagian dan output cap menjaga dokumen panjang tetap dalam budget; dokumen yang melebihi batas dipaginasi, bukan dibuang sekaligus.
- Konsekuensi yang diterima: PDF dengan font yang tidak lazim atau CMap kompleks mungkin menghasilkan teks lebih sedikit; ini lebih baik daripada memasang parser native, dan dapat diperbaiki di dalam batas murni Go kemudian.
