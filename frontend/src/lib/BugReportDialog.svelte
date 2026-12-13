<script lang="ts">
  // In-app bug-report dialog (#176): optional title and steps, the transparent
  // list of safe diagnostics, an Open-in-GitHub action with a prefilled issue
  // URL, and a copy-diagnostics fallback.
  import { i18n } from './i18n.svelte';
  import {
    buildGitHubIssueURL,
    bugReportSummaryLines,
    formatDiagnosticsText,
    type BugReport,
  } from './bugreport';

  let {
    report,
    onClose,
    onOpenGitHub,
    onCopy,
  }: {
    report: BugReport;
    onClose: () => void;
    /** Opens the prefilled issue in the OS browser; may throw (no browser). */
    onOpenGitHub: (url: string) => Promise<void>;
    /** Clipboard fallback for the diagnostics text. */
    onCopy: (text: string) => Promise<void>;
  } = $props();

  let title = $state('');
  let steps = $state('');
  let copied = $state(false);
  let openFailed = $state(false);

  async function openGitHub() {
    openFailed = false;
    try {
      await onOpenGitHub(buildGitHubIssueURL(report, title, steps));
    } catch {
      openFailed = true;
    }
  }

  async function copy() {
    copied = false;
    openFailed = false;
    try {
      await onCopy(formatDiagnosticsText(report, title, steps));
      copied = true;
    } catch {
      openFailed = true;
    }
  }
</script>

<div
  class="backdrop"
  data-testid="bug-report-dialog"
  role="dialog"
  aria-modal="true"
  aria-label={i18n.t('bugReport')}
>
  <div class="card">
    <h2>{i18n.t('bugReport')}</h2>
    <label
      >{i18n.t('bugReportTitle')}
      <input data-testid="bug-report-title" bind:value={title} maxlength="160" />
    </label>
    <label
      >{i18n.t('bugReportSteps')}
      <textarea data-testid="bug-report-steps" bind:value={steps} rows="4"></textarea>
    </label>
    <h3>{i18n.t('bugReportData')}</h3>
    <ul data-testid="bug-report-diagnostics">
      {#each bugReportSummaryLines(report) as line (line)}
        <li>{line}</li>
      {/each}
    </ul>
    {#if openFailed}
      <p class="error" data-testid="bug-report-open-failed" role="alert">
        {i18n.t('bugReportOpenFailed')}
      </p>
    {/if}
    {#if copied}
      <p class="notice" data-testid="bug-report-copied" role="status">
        {i18n.t('diagnosticsCopied')}
      </p>
    {/if}
    <div class="actions">
      <button data-testid="bug-report-open-github" onclick={() => void openGitHub()}>
        {i18n.t('openInGitHub')}
      </button>
      <button data-testid="bug-report-copy" onclick={() => void copy()}>
        {i18n.t('copyDiagnostics')}
      </button>
      <button data-testid="bug-report-close" onclick={onClose}>{i18n.t('close')}</button>
    </div>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 45%);
    z-index: 60;
    transition: opacity 200ms var(--ease-out);
  }
  @starting-style {
    .backdrop {
      opacity: 0;
    }
    .card {
      opacity: 0;
      transform: scale(0.97);
    }
  }
  .card {
    width: min(560px, calc(100vw - 48px));
    max-height: calc(100vh - 96px);
    overflow: auto;
    display: grid;
    gap: 12px;
    padding: 20px;
    border: 1px solid var(--line);
    border-radius: 14px;
    background: var(--surface);
    transition:
      opacity 200ms var(--ease-out),
      transform 200ms var(--ease-out);
  }
  h2 {
    margin: 0;
    font-size: 17px;
  }
  h3 {
    margin: 4px 0 0;
    color: var(--mute);
    font-size: 13px;
  }
  label {
    display: grid;
    gap: 6px;
    font-size: 13px;
    color: var(--mute);
  }
  input,
  textarea {
    width: 100%;
    padding: 9px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--bg);
    color: var(--text);
    font: inherit;
  }
  ul {
    margin: 0;
    padding-left: 20px;
    font-size: 13px;
  }
  .actions {
    display: flex;
    gap: 8px;
    justify-content: flex-end;
  }
  .error {
    color: var(--attn);
    font-size: 13px;
  }
  .notice {
    color: var(--mute);
    font-size: 13px;
  }
</style>
