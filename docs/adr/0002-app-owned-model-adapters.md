# Adapter model milik aplikasi

Komponen model eino-ext me-reshape message Anthropic, membuang sebagian tool schema, tidak membaca field cache DeepSeek, dan komponen OpenRouter membuang extra fields per-call (research ticket #3). Karena invarian byte-stable prefix (ADR-0001) harus dijamin dan mayoritas pemakaian adalah provider OpenAI-compatible, kami menulis adapter sendiri untuk Anthropic dan OpenAI-compatible yang mengimplementasikan port milik aplikasi `model.ModelProvider`, tanpa bergantung pada serialisasi library.

Catatan: versi awal ADR ini menyebut adapter mengimplementasikan `ToolCallingChatModel` Eino agar ADK tetap dipakai untuk loop dan interrupt/resume. Eino ADK kemudian dilepas sepenuhnya; lihat ADR-0012.

## Considered Options

- eino-ext + response modifier untuk OpenAI-compatible: lebih sedikit kode, tapi invarian serialisasi bergantung pada perilaku library yang bisa berubah antar versi.
