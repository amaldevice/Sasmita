<script lang="ts">
  import { onMount } from 'svelte';
  import { i18n } from './i18n.svelte';
  import type { IPC } from './ipc';
  import type { BackupResult, DataUsage, RestoreResult } from './types';

  let { ipc, onClose }: { ipc: IPC; onClose: () => void } = $props();

  let usage = $state<DataUsage>({
    historyBytes: 0,
    artifactsBytes: 0,
    mediaBytes: 0,
    totalBytes: 0,
  });
  let status = $state('');
  let error = $state('');
  let busy = $state(false);

  onMount(async () => {
    usage = await ipc.getDataUsage();
  });

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  async function backup(): Promise<void> {
    busy = true;
    error = '';
    status = i18n.t('dataBusy');
    try {
      const result: BackupResult = await ipc.backupData();
      if (!result.path) {
        status = ''; // native dialog cancelled
        return;
      }
      status = `${i18n.t('dataBackupDone')} ${result.path}`;
    } catch {
      status = '';
      error = i18n.t('dataBackupInvalid');
    } finally {
      busy = false;
    }
  }

  async function restore(): Promise<void> {
    busy = true;
    error = '';
    status = i18n.t('dataBusy');
    try {
      const result: RestoreResult = await ipc.restoreData();
      if (!result.path) {
        status = ''; // native dialog cancelled
        return;
      }
      status = i18n.t('dataRestoreDone');
      if (result.reload) window.location.reload();
    } catch (cause) {
      status = '';
      // The Go side marks a failed file swap (and a restore refused while a
      // run is active) in its error text; both differ from a damaged archive,
      // which never reached the swap.
      const message = cause instanceof Error ? cause.message : String(cause);
      if (message.includes('restore swap failed')) {
        error = i18n.t('dataRestoreSwapFailed');
      } else if (message.includes('cannot restore while a run is active')) {
        error = i18n.t('dataRestoreRunActive');
      } else {
        error = i18n.t('dataRestoreInvalid');
      }
    } finally {
      busy = false;
    }
  }
</script>

<section class="data-panel" data-testid="data-panel" aria-label={i18n.t('dataSection')}>
  <div class="data-head">
    <h2>{i18n.t('dataSection')}</h2>
    <button class="setting-button" data-testid="data-close" onclick={onClose}
      >{i18n.t('close')}</button
    >
  </div>
  <dl class="usage" data-testid="data-usage">
    <div class="usage-row">
      <dt>{i18n.t('dataHistory')}</dt>
      <dd data-testid="data-history-bytes">{formatBytes(usage.historyBytes)}</dd>
    </div>
    <div class="usage-row">
      <dt>{i18n.t('dataArtifacts')}</dt>
      <dd data-testid="data-artifacts-bytes">{formatBytes(usage.artifactsBytes)}</dd>
    </div>
    <div class="usage-row">
      <dt>{i18n.t('dataMedia')}</dt>
      <dd data-testid="data-media-bytes">{formatBytes(usage.mediaBytes)}</dd>
    </div>
    <div class="usage-row total">
      <dt>{i18n.t('dataTotal')}</dt>
      <dd data-testid="data-total-bytes">{formatBytes(usage.totalBytes)}</dd>
    </div>
  </dl>
  <p class="note">{i18n.t('dataNoAutoDelete')}</p>
  <div class="data-actions">
    <button
      class="setting-button"
      data-testid="data-backup"
      disabled={busy}
      onclick={() => void backup()}>{i18n.t('dataBackup')}</button
    >
    <button
      class="setting-button"
      data-testid="data-restore"
      disabled={busy}
      onclick={() => void restore()}>{i18n.t('dataRestore')}</button
    >
  </div>
  {#if status}<p class="status" data-testid="data-status">{status}</p>{/if}
  {#if error}<p class="error" data-testid="data-error">{error}</p>{/if}
</section>

<style>
  .data-panel {
    margin: 8px 0 18px;
    padding: 16px 18px;
    border: 1px solid var(--line);
    border-radius: var(--r-card, 12px);
    background: var(--surface);
  }
  .data-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h2 {
    margin: 0;
    font-family: var(--serif);
    font-size: 20px;
  }
  .usage {
    margin: 12px 0 0;
  }
  .usage-row {
    display: flex;
    justify-content: space-between;
    gap: 16px;
    padding: 6px 0;
    border-bottom: 1px solid var(--line);
  }
  .usage-row dt,
  .usage-row dd {
    margin: 0;
  }
  .usage-row.total {
    border-bottom: 0;
    font-weight: 600;
  }
  .note {
    margin: 10px 0 14px;
    opacity: 0.7;
    font-size: 13px;
  }
  .data-actions {
    display: flex;
    gap: 10px;
  }
  .status {
    margin: 12px 0 0;
    color: var(--violet);
  }
  .error {
    margin: 12px 0 0;
    color: var(--danger);
  }
  button:disabled {
    opacity: 0.5;
    cursor: default;
  }
</style>
