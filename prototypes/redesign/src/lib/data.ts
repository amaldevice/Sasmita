// PROTOTYPE content. Scenarios come from PRODUCT.md (neural network flow, sales workbook,
// comparison research). Sources are real public references used as sample citations.

export const user = { name: 'Amalan' };

export const history = [
  { group: 'Hari ini', items: ['Alur training neural network', 'Ringkas notulen rapat Senin'] },
  {
    group: '7 hari terakhir',
    items: ['Tren penjualan Q3 dari workbook', 'Bandingkan SQLite dan DuckDB', 'Draf email ke vendor', 'Rumus margin per produk'],
  },
  { group: 'Oktober', items: ['Belajar regresi linear', 'Outline laporan tahunan'] },
];

export const suggestions = [
  { icon: 'shapes', title: 'Jelaskan alur training neural network', hint: 'Sebagai diagram yang bisa diikuti' },
  { icon: 'file', title: 'Ringkas workbook penjualan', hint: 'Lampirkan Excel atau CSV' },
  { icon: 'globe', title: 'Bandingkan dua pendekatan', hint: 'Riset dengan sumber' },
  { icon: 'compose', title: 'Tulis draf laporan', hint: 'Dari catatan Anda' },
];

export const modes = ['Chat', 'Riset', 'Analis Data', 'Penulisan', 'Coding'];
export const models = ['claude-sonnet-4.5', 'gpt-5.1', 'qwen3-8b (lokal)'];

export const question = 'Jelaskan alur training neural network';

export const answer = {
  title: 'Alur training neural network',
  summary: 'Model menebak, mengukur seberapa salah tebakannya, lalu menggeser bobotnya sedikit. Putaran ini diulang ribuan kali.',
  intro:
    'Bayangkan model sebagai murid yang belajar dari latihan soal. Di setiap putaran ia menjawab sekumpulan contoh (batch), mencocokkan jawabannya dengan kunci, lalu memperbaiki cara berpikirnya sedikit demi sedikit.',
  steps: [
    ['Forward pass', 'data dilewatkan lapis demi lapis sampai keluar sebuah prediksi.'],
    ['Loss', 'satu angka yang mengukur seberapa jauh prediksi dari jawaban yang benar.'],
    ['Backpropagation', 'kesalahan ditelusuri mundur untuk mengetahui bobot mana yang paling berpengaruh.'],
    ['Update bobot', 'optimizer seperti Adam menggeser setiap bobot sebesar learning rate.'],
  ],
  outro:
    'Satu kali melewati seluruh data disebut epoch. Training biasanya dihentikan saat loss di data validasi berhenti turun, tanda model mulai menghafal, bukan memahami.',
  sources: [
    { name: 'Deep Learning, Bab 6', host: 'deeplearningbook.org' },
    { name: 'CS231n: Backprop', host: 'cs231n.github.io' },
    { name: 'Training a classifier', host: 'pytorch.org' },
  ],
  activity: [
    { tool: null, text: 'Memahami pertanyaan' },
    { tool: 'render_ui', text: 'Menggambar diagram alur' },
    { tool: null, text: 'Menulis penjelasan' },
  ],
  seconds: 5,
  usage: { time: '4,2 dtk', input: '1.240', output: '386', cache: '62%' },
};

export const followUp = 'Simpan diagram ini ke folder proyek';

export const approval = {
  action: 'Menyimpan file baru',
  resource: '~/Dokumen/Belajar ML/alur-training.svg',
  impact: 'Sasmita akan membuat satu file baru di folder proyek. Tidak ada file lain yang diubah atau dikirim keluar.',
};
