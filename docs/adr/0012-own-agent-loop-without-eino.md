# Loop agent milik aplikasi, tanpa Eino ADK

TAD v0.3.0 (ADR-003) memilih Eino ADK untuk loop agent, streaming, cancel, dan interrupt/resume di balik `AgentEngine`, dengan fallback "loop single-agent minimal di balik interface yang sama". Dalam praktiknya fallback itulah yang berjalan: komponen model Eino sudah ditolak (ADR-0002), loop, approval, dan checkpoint ditulis sendiri, dan ADK hanya membungkus loop itu dalam `Runner` dengan checkpoint store `nil`, tanpa interrupt/resume. Kami memutuskan melepas Eino sepenuhnya: `agent.Engine` menjalankan loop milik Sasmita secara langsung, cancel memakai Go `context` yang sudah dipegang `runtime.Manager`, dan lifecycle run tetap di `appsvc`.

## Considered Options

- **Memakai Eino ADK sungguhan** (`ChatModelAgent`, `adk.Interrupt`/`Resume`): checkpoint ADK hanya menyimpan state agent bawaan ADK, sedangkan resume Sasmita butuh turn yang sedang berjalan dan status per call; memakainya berarti kembali ke komponen model Eino yang ditolak ADR-0002 dan menempelkan approval terikat, revision budget, discovery, dan toolset Mode lewat hook.
- **Membiarkan ADK sebagai pembungkus:** tidak memberi apa pun selain sinyal cancel yang sudah ada di `context`, tetapi menambah goroutine, iterator, pemetaan error, dan sekitar 36 paket dependensi (API v0.x).

## Consequences

- Interrupt/resume, checkpoint, dan at-most-once eksekusi tool sepenuhnya tanggung jawab Sasmita (lihat map "Wayfinder: run agent yang tahan restart", #219).
- Eino atau framework sejenis layak dipertimbangkan lagi hanya bila **ketiganya** terpenuhi: Sasmita butuh multi-agent (supervisor/sub-agent, plan-execute) yang jelas lebih mahal ditulis sendiri; framework itu bisa memakai `model.ModelProvider` Sasmita tanpa mengubah byte request (ADR-0001); dan checkpoint-nya bisa menyimpan state milik aplikasi.
