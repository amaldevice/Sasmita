export interface PromptTemplateItem {
  id: string;
  titleId: string;
  titleEn: string;
  promptId: string;
  promptEn: string;
}

const TEMPLATES_BY_MODE: Record<string, PromptTemplateItem[]> = {
  chat: [
    {
      id: 'chat-analogy',
      titleId: 'Pahami konsep baru',
      titleEn: 'Understand a concept',
      promptId: 'Jelaskan konsep [topik] secara sederhana dengan analogi [konteks sehari-hari].',
      promptEn: 'Explain [topic] simply using an everyday analogy about [context].',
    },
    {
      id: 'chat-decision',
      titleId: 'Bandingkan dua opsi',
      titleEn: 'Compare two choices',
      promptId:
        'Bandingkan [opsi A] vs [opsi B] dari sisi kelebihan, risiko, dan kapan memilih masing-masing.',
      promptEn: 'Compare [option A] vs [option B] across pros, risks, and when to pick each.',
    },
  ],
  riset: [
    {
      id: 'riset-benchmark',
      titleId: 'Riset perbandingan sumber',
      titleEn: 'Compare with sources',
      promptId:
        'Bandingkan [topik/produk A] dan [topik/produk B] berdasarkan data terbaru beserta sumber utamanya.',
      promptEn: 'Compare [topic A] and [topic B] with recent evidence and primary citations.',
    },
    {
      id: 'riset-brief',
      titleId: 'Ringkasan regulasi atau tren',
      titleEn: 'Summarize rules or trends',
      promptId:
        'Rangkum perubahan penting seputar [topik] dalam [rentang waktu] dan dampaknya bagi [target].',
      promptEn: 'Summarize key changes in [topic] over [timeframe] and the impact on [audience].',
    },
  ],
  penulisan: [
    {
      id: 'penulisan-draft',
      titleId: 'Draf dokumen atau email',
      titleEn: 'Draft a note or document',
      promptId:
        'Tulis draf [jenis dokumen] untuk [penerima] membahas [poin utama] dengan nada [formal/ringkas].',
      promptEn:
        'Draft a [document type] for [recipient] covering [key points] in a [formal/concise] tone.',
    },
    {
      id: 'penulisan-edit',
      titleId: 'Sunting dan rapikan teks',
      titleEn: 'Refine existing copy',
      promptId:
        'Perbaiki struktur dan kejelasan teks berikut agar lebih cocok untuk [audiens]: [tempel teks].',
      promptEn: 'Edit the structure and clarity of this draft for [audience]: [paste text].',
    },
  ],
  'analis-data': [
    {
      id: 'data-breakdown',
      titleId: 'Ringkas metrik per kategori',
      titleEn: 'Summarize metrics by group',
      promptId:
        'Hitung total dan rata-rata [metrik] per [kategori/periode] dari data terlampir, lalu soroti anomali terbesar.',
      promptEn:
        'Calculate total and average [metric] by [category/period] from the attached file and highlight anomalies.',
    },
    {
      id: 'data-variance',
      titleId: 'Bandingkan dua periode',
      titleEn: 'Compare two periods',
      promptId:
        'Bandingkan [metrik] antara [periode 1] dan [periode 2] dari file [nama file] dan jelaskan penyebab selisihnya.',
      promptEn:
        'Compare [metric] between [period 1] and [period 2] in [file name] and explain the variance.',
    },
  ],
};

export function templatesForMode(modeId: string): PromptTemplateItem[] {
  return TEMPLATES_BY_MODE[modeId] ?? TEMPLATES_BY_MODE.chat;
}
