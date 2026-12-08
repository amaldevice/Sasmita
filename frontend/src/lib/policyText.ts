import type { Locale } from './i18n.svelte';

/**
 * The policy engine (internal/policy) writes approval words in Indonesian; it
 * carries no locale of its own. English is a display concern, so the approval
 * surface translates the fixed decision vocabulary here and leaves the engine
 * locale-free. Anything not in the table (a path, a query, a tool ID) is user
 * or model data and is shown as-is.
 */
const actions: Record<string, string> = {
  'Menjalankan tool': 'Running tool',
  'Menjalankan tool MCP': 'Running MCP tool',
  'Menjalankan tool ACP': 'Running ACP tool',
  Menghitung: 'Calculating',
  Mencari: 'Searching',
  'Menampilkan visual': 'Showing a visual',
  'Membaca keterampilan': 'Reading skills',
  'Mencari tool': 'Searching tools',
  'Menyimpan versi artifact': 'Saving artifact version',
  'Membaca data': 'Reading data',
  'Membaca dan menghitung data': 'Reading and computing data',
  'Membaca berkas': 'Reading file',
  'Membaca dokumen': 'Reading document',
  'Menimpa artifact': 'Overwriting artifact',
  'Menyimpan artifact': 'Saving artifact',
  'Menjalankan perintah': 'Running command',
  'Mengirim ke luar aplikasi': 'Sending outside the app',
  'Mencari web': 'Searching the web',
  'Menghapus atau memindahkan': 'Deleting or moving',
  'Membaca kredensial': 'Reading credentials',
};

const impacts: Record<string, string> = {
  "Ditolak: tool ini tidak ada dalam daftar tool Mode yang sedang dipakai.":
    "Denied: this tool is not in the active Mode's tool list.",
  'Data akan dikirim ke server; berikan persetujuan hanya jika itu yang diinginkan.':
    'Data will be sent to the server; approve only if that is what you want.',
  'Ditolak: server ini hanya mengizinkan pembacaan.': 'Denied: this server only allows reads.',
  'Hanya membaca melalui server lokal; hasil dibatasi dan dianggap sebagai data.':
    'Read-only through a local server; results are bounded and treated as data.',
  'Ditolak: profil kemampuan server tidak dikenal.':
    'Denied: the server capability profile is not recognized.',
  'Ditolak: profil kemampuan tool ACP tidak dikenal.':
    'Denied: the ACP tool capability profile is not recognized.',
  'Tool dijalankan oleh agen eksternal di workspace lokal; berikan persetujuan hanya jika itu yang diinginkan.':
    'The tool runs via an external agent in the local workspace; approve only if that is what you want.',
  'Hanya menghasilkan angka; tidak menyentuh berkas atau jaringan.':
    'Produces only a number; does not touch files or the network.',
  'Hanya membaca; hasil dibatasi jumlah dan ukurannya.':
    'Read-only; results are bounded in number and size.',
  'Spesifikasi divalidasi; komponen asing atau rusak ditolak menjadi teks.':
    'The spec is validated; unknown or broken components fall back to text.',
  'Hanya membaca petunjuk; tidak menjalankan kode atau mengubah berkas.':
    'Only reads instructions; runs no code and changes no files.',
  'Hanya membaca nama, deskripsi dan schema; tidak mengubah daftar tool.':
    'Only reads names, descriptions and schemas; does not change the tool list.',
  'Ditolak: keputusan harus diambil pada tool yang sebenarnya.':
    'Denied: the decision must be made on the real tool.',
  'Membuat versi baru yang tidak dapat diubah; versi lama tetap tersimpan.':
    'Creates a new immutable version; old versions stay stored.',
  'Ditolak: tool ini hanya tersedia di Mode Analis Data.':
    'Denied: this tool is only available in Analis Data Mode.',
  'Tidak ada berkas atau query yang akan dijalankan.': 'No file or query will run.',
  'Ditolak karena berada di luar workspace yang disetujui.':
    'Denied because it is outside the approved workspace.',
  'Hanya SELECT yang diizinkan; berkas asli tidak diubah.':
    'Only SELECT is allowed; the original file is unchanged.',
  'Tidak ada berkas yang akan dibaca.': 'No file will be read.',
  'Hanya membaca isi berkas ke dalam jawaban; berkas tidak diubah.':
    'Only reads the file into the answer; the file is unchanged.',
  'Tidak ada dokumen yang akan dibaca.': 'No document will be read.',
  'Hanya mengekstrak teks sebagai data; dokumen tidak diubah dan tidak perlu persetujuan.':
    'Only extracts text as data; the document is unchanged and needs no approval.',
  'Isi lama akan diganti; berikan persetujuan hanya jika itu yang diinginkan.':
    'The old content will be replaced; approve only if that is what you want.',
  'Membuat artifact baru di workspace; berkas yang ada tidak ditimpa.':
    'Creates a new artifact in the workspace; existing files are not overwritten.',
  'Tidak dijalankan: Mode ini tidak mengizinkan shell.':
    'Not run: this Mode does not allow a shell.',
  'Perintah dapat mengubah berkas di workspace; izin ini tidak bisa dibuat selamanya.':
    'The command can change files in the workspace; this permission cannot be made permanent.',
  'Data akan keluar dari aplikasi; tidak bisa dibatalkan setelah dikirim.':
    'Data leaves the app; it cannot be undone after sending.',
  'Query dikirim ke provider web search yang aktif; tidak ada berkas atau isi project yang dikirim.':
    'The query is sent to the active web search provider; no files or project content are sent.',
  'Ditolak karena dapat merusak pekerjaan pengguna.':
    "Denied because it can damage the user's work.",
  'Ditolak: kredensial tidak pernah masuk ke jawaban atau tool.':
    'Denied: credentials never enter an answer or tool.',
  'Tidak ada aturan yang mengizinkan tool ini.': 'No rule allows this tool.',
};

export function policyAction(text: string, locale: Locale): string {
  return locale === 'en' ? (actions[text] ?? text) : text;
}

export function policyImpact(text: string, locale: Locale): string {
  return locale === 'en' ? (impacts[text] ?? text) : text;
}
