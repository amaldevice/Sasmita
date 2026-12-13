<script lang="ts">
  import { onMount } from 'svelte';
  import { i18n } from './i18n.svelte';
  import { createWebSearchIPC, type ConnectionResult, type WebSearchProvider } from './websearch';

  let { onClose }: { onClose: () => void } = $props();

  const ipc = createWebSearchIPC();
  let providers = $state<WebSearchProvider[]>([]);
  let results = $state<Record<string, ConnectionResult | null>>({});
  let error = $state('');
  let searxngUrl = $state('http://127.0.0.1:8888');
  let searxngDetected = $state(false);

  const copy = {
    id: {
      title: 'Pencarian web',
      master: 'Pencarian web aktif',
      masterHint: 'Saat mati, tool websearch tetap terlihat tetapi mengembalikan error config.',
      chain: 'Rantai provider',
      chainHint: 'Provider dicoba dari atas ke bawah. Yang mati atau cooldown dilewati.',
      provider: 'Provider',
      access: 'Akses',
      key: 'Key',
      status: 'Status',
      actions: 'Aksi',
      keyless: 'Tanpa key',
      keylessHint: 'Opsional, tidak aktif diam-diam.',
      test: 'Uji',
      ready: 'Siap',
      missing: 'Key belum ada',
      detected: 'Terdeteksi dari env',
      off: 'Mati',
      remote: 'Remote',
      local: 'Lokal',
      shared: 'Pool bersama',
      noKey: 'Tanpa key',
      searxngHint: 'Wajib mengaktifkan format=json di settings.yml.',
      detectedLocal: 'Terdeteksi di 127.0.0.1:8888',
      exaWarning:
        'Query dikirim ke endpoint publik Exa. Tanpa akun, 150 call/hari, wajib IPv4. Jangan kirim data sensitif.',
      close: 'Tutup',
      up: 'Naikkan',
      down: 'Turunkan',
      useEnv: 'Pakai key dari env',
      modeRiset: 'Mode Riset',
      modeNote: 'Enam pencarian per run, diatur oleh Mode Riset (bukan toggle).',
      notDetected: 'Tidak terdeteksi di port lokal.',
    },
    en: {
      title: 'Web search',
      master: 'Web search on',
      masterHint: 'When off, the websearch tool stays visible but returns a config error.',
      chain: 'Provider chain',
      chainHint: 'Providers are tried top to bottom. Off or cooling providers are skipped.',
      provider: 'Provider',
      access: 'Access',
      key: 'Key',
      status: 'Status',
      actions: 'Actions',
      keyless: 'Without a key',
      keylessHint: 'Optional, never silently enabled.',
      test: 'Test',
      ready: 'Ready',
      missing: 'Key missing',
      detected: 'Detected from env',
      off: 'Off',
      remote: 'Remote',
      local: 'Local',
      shared: 'Shared pool',
      noKey: 'No key needed',
      searxngHint: 'Enable format=json in settings.yml.',
      detectedLocal: 'Detected at 127.0.0.1:8888',
      exaWarning:
        'Queries go to Exa’s public endpoint. No account, 150 calls/day, IPv4 only. Do not send sensitive data.',
      close: 'Close',
      up: 'Up',
      down: 'Down',
      useEnv: 'Use key from env',
      modeRiset: 'Mode Riset',
      modeNote: 'Six searches per run, controlled by Mode Riset (no toggle).',
      notDetected: 'Not detected on the local port.',
    },
  };
  const t = $derived(copy[i18n.locale]);
  const master = $derived(providers.some((item) => item.enabled));

  async function reload() {
    const rows = await ipc.listProviders();
    providers = [...rows].sort((a, b) => a.position - b.position);
    const searxng = providers.find((item) => item.id === 'searxng');
    if (searxng?.baseUrl) searxngUrl = searxng.baseUrl;
  }

  onMount(() => {
    void reload();
    void ipc.detectSearxng().then((found) => (searxngDetected = found));
  });

  async function toggleMaster(event: Event) {
    const enabled = (event.currentTarget as HTMLInputElement).checked;
    try {
      await ipc.setEnabled(enabled);
      await reload();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function toggleProvider(id: string, enabled: boolean) {
    await ipc.updateProvider(id, { enabled });
    await reload();
  }

  async function move(id: string, delta: number) {
    const index = providers.findIndex((item) => item.id === id);
    const other = index + delta;
    if (index < 0 || other < 0 || other >= providers.length) return;
    const a = providers[index];
    const b = providers[other];
    await ipc.updateProvider(a.id, { position: b.position });
    await ipc.updateProvider(b.id, { position: a.position });
    await reload();
  }

  async function test(id: string) {
    results = { ...results, [id]: await ipc.test(id) };
  }

  async function adoptEnv(id: string) {
    await ipc.adoptEnv(id);
    await reload();
  }

  async function saveSearxng() {
    await ipc.updateProvider('searxng', { baseUrl: searxngUrl.trim() });
    await reload();
  }
</script>

<section class="websearch" data-testid="websearch-settings" aria-label={t.title}>
  <header>
    <h2>{t.title}</h2>
    <div class="head-actions">
      <button onclick={onClose} aria-label={t.close}>{t.close}</button>
    </div>
  </header>

  <div class="master">
    <div>
      <strong>{t.master}</strong>
      <p>{t.masterHint}</p>
    </div>
    <label class="switch">
      <input
        type="checkbox"
        data-testid="websearch-master"
        checked={master}
        onchange={(e) => void toggleMaster(e)}
      />
      <span></span>
    </label>
  </div>

  <h3>{t.chain}</h3>
  <p class="hint">{t.chainHint}</p>
  <table>
    <thead>
      <tr
        ><th>#</th><th>{t.provider}</th><th>{t.access}</th><th>{t.key}</th><th>{t.status}</th><th
        ></th></tr
      >
    </thead>
    <tbody>
      {#each providers as row, index (row.id)}
        <tr data-testid={`websearch-row-${row.id}`} class:off={!row.enabled}>
          <td class="num">{row.position + 1}</td>
          <td><strong>{row.id}</strong></td>
          <td
            ><span class="chip" class:local={row.egress === 'local'}
              >{row.egress === 'local' ? t.local : t.remote}</span
            >{#if row.id === 'exa-mcp'}<span class="chip warn">{t.shared}</span>{/if}</td
          >
          <td class="muted">
            {row.keyless
              ? t.noKey
              : row.hasKey
                ? t.ready
                : row.detectedEnv
                  ? t.detected
                  : t.missing}
            {#if row.detectedEnv && !row.hasKey}
              <button
                data-testid={`websearch-adopt-${row.id}`}
                onclick={() => void adoptEnv(row.id)}>{t.useEnv}</button
              >
            {/if}
          </td>
          <td>
            <span class="dot" class:on={row.enabled}></span>{row.enabled ? t.ready : t.off}
            {#if results[row.id]}<span class="result" class:bad={!results[row.id]?.ok}
                >{results[row.id]?.message}</span
              >{/if}
          </td>
          <td>
            <button
              data-testid={`websearch-up-${row.id}`}
              disabled={index === 0}
              onclick={() => void move(row.id, -1)}>{t.up}</button
            >
            <button
              data-testid={`websearch-down-${row.id}`}
              disabled={index === providers.length - 1}
              onclick={() => void move(row.id, 1)}>{t.down}</button
            >
            <button data-testid={`websearch-test-${row.id}`} onclick={() => void test(row.id)}
              >{t.test}</button
            >
            <label class="switch small">
              <input
                type="checkbox"
                data-testid={`websearch-toggle-${row.id}`}
                checked={row.enabled}
                onchange={(e) => void toggleProvider(row.id, e.currentTarget.checked)}
              />
              <span></span>
            </label>
          </td>
        </tr>
      {/each}
    </tbody>
  </table>

  <div class="mode-row">
    <span class="mode-chip">{t.modeRiset} · 6</span><span>{t.modeNote}</span>
  </div>
  <h3>{t.keyless}</h3>
  <p class="hint">{t.keylessHint}</p>
  <div class="keyless">
    <article class="tile">
      <strong>SearXNG</strong>
      <p>{t.searxngHint}</p>
      <div class="field">
        <input
          data-testid="websearch-searxng-url"
          bind:value={searxngUrl}
          onchange={() => void saveSearxng()}
        />
        <button data-testid="websearch-searxng-test" onclick={() => void test('searxng')}
          >{t.test}</button
        >
      </div>
      <p class="hint">{searxngDetected ? t.detectedLocal : t.notDetected}</p>
      {#if results['searxng']}<p class="result" class:bad={!results['searxng']?.ok}>
          {results['searxng']?.message}
        </p>{/if}
    </article>
    <article class="tile warn">
      <strong>Exa MCP</strong>
      <p>{t.exaWarning}</p>
      <div class="tile-foot">
        <span class="chip warn">{t.shared}</span>
        <label class="switch small">
          <input
            type="checkbox"
            data-testid="websearch-card-toggle-exa-mcp"
            checked={providers.find((p) => p.id === 'exa-mcp')?.enabled ?? false}
            onchange={(e) => void toggleProvider('exa-mcp', e.currentTarget.checked)}
          />
          <span></span>
        </label>
      </div>
    </article>
  </div>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
</section>

<style>
  .websearch {
    margin-top: 12px;
    padding-top: 12px;
    border-top: 1px solid var(--line);
  }
  header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
  }
  h2 {
    font: 400 20px/1.1 var(--serif);
    margin: 0;
  }
  h3 {
    margin: 18px 0 4px;
    color: var(--mute);
    font-size: 13px;
    font-weight: 600;
  }
  .head-actions {
    display: flex;
    gap: 6px;
  }
  button {
    padding: 6px 10px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--surface);
    color: var(--text);
    font-size: 12px;
  }
  @media (hover: hover) and (pointer: fine) {
    button:hover:not(:disabled) {
      background: var(--raise);
    }
  }
  button:disabled {
    opacity: 0.4;
  }
  .hint {
    margin: 2px 0 10px;
    color: var(--faint);
    font-size: 12px;
  }
  .master {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 18px;
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: 14px;
    background: var(--surface);
  }
  .master p {
    margin: 3px 0 0;
    color: var(--mute);
    font-size: 12px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th {
    text-align: left;
    font-size: 11px;
    color: var(--faint);
    padding: 8px;
    border-bottom: 1px solid var(--line);
  }
  td {
    padding: 9px 8px;
    border-bottom: 1px solid var(--line);
    vertical-align: middle;
    font-size: 13px;
  }
  tr.off {
    opacity: 0.6;
  }
  .num {
    color: var(--faint);
    font-family: var(--mono);
  }
  .muted {
    color: var(--mute);
  }
  .chip {
    display: inline-block;
    border: 1px solid var(--line-strong);
    border-radius: 999px;
    padding: 2px 8px;
    color: var(--mute);
    font-size: 11px;
    margin-right: 4px;
  }
  .chip.local {
    color: var(--ok);
    border-color: rgba(123, 216, 164, 0.45);
  }
  .chip.warn {
    color: var(--gold);
    border-color: rgba(246, 193, 119, 0.45);
  }
  .dot {
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--line-strong);
    margin-right: 5px;
  }
  .dot.on {
    background: var(--ok);
  }
  .result {
    display: block;
    margin-top: 4px;
    color: var(--ok);
    font-size: 11px;
  }
  .result.bad {
    color: var(--danger);
  }
  .switch {
    position: relative;
    display: inline-block;
    width: 36px;
    height: 20px;
    flex: 0 0 36px;
  }
  .switch.small {
    width: 30px;
    height: 18px;
    flex-basis: 30px;
  }
  .switch input {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    margin: 0;
    opacity: 0;
    cursor: pointer;
    z-index: 1;
  }
  .switch span {
    position: absolute;
    inset: 0;
    border-radius: 999px;
    background: var(--line-strong);
    transition: background-color 180ms var(--ease-in-out);
  }
  .switch span::after {
    content: '';
    position: absolute;
    width: 14px;
    height: 14px;
    border-radius: 50%;
    background: var(--text);
    top: 3px;
    left: 3px;
    transition: transform 180ms var(--ease-in-out);
  }
  .switch.small span::after {
    width: 12px;
    height: 12px;
  }
  .switch input:checked + span {
    background: var(--violet);
  }
  .switch input:checked + span::after {
    transform: translateX(16px);
  }
  .switch.small input:checked + span::after {
    transform: translateX(12px);
  }
  .mode-row {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-top: 18px;
    color: var(--mute);
    font-size: 12px;
  }
  .mode-chip {
    border: 1px solid rgba(179, 155, 255, 0.45);
    color: var(--accent);
    border-radius: 999px;
    padding: 3px 9px;
    white-space: nowrap;
  }
  .keyless {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }
  .tile {
    padding: 14px;
    border: 1px solid var(--line);
    border-radius: 14px;
    background: var(--surface);
  }
  .tile.warn {
    border-color: rgba(246, 193, 119, 0.35);
  }
  .tile p {
    color: var(--mute);
    font-size: 12px;
    margin: 5px 0 10px;
  }
  .tile-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .field {
    display: flex;
    gap: 8px;
  }
  .field input {
    flex: 1;
    min-width: 0;
    background: var(--ground);
    border: 1px solid var(--line-strong);
    border-radius: 8px;
    padding: 7px 9px;
    font-family: var(--mono);
    font-size: 12px;
  }
  .error {
    color: var(--danger);
    font-size: 12px;
  }
  @media (max-width: 860px) {
    .keyless {
      grid-template-columns: 1fr;
    }
  }
</style>
