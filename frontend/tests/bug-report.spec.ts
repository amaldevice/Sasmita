import { expect, test } from '@playwright/test';
import {
  BUG_REPORT_ISSUE_URL,
  buildGitHubIssueURL,
  formatBugReportBody,
  formatDiagnosticsText,
  type BugReport,
} from '../src/lib/bugreport';

function sampleReport(): BugReport {
  return {
    appVersion: '0.1.0',
    schemaVersion: 25,
    os: 'darwin',
    arch: 'arm64',
    historyBytes: 1024,
    artifactsBytes: 2048,
    mediaBytes: 4096,
    totalBytes: 7168,
    counts: { conversations: 3, approvals: 1, artifacts: 2, media: 5 },
    usage: {
      models: [{ key: 'gpt-test', requests: 7, inputTokens: 100, outputTokens: 50 }],
      days: [],
    },
  };
}

/** The prefilled URL targets this repo's tracker with labels=bug. */
test('bug report URL points at the repo tracker with labels=bug', () => {
  const url = new URL(buildGitHubIssueURL(sampleReport(), 'Crash on launch', '1. Open the app'));
  expect(`${url.origin}${url.pathname}`).toBe(BUG_REPORT_ISSUE_URL);
  expect(url.searchParams.get('labels')).toBe('bug');
  expect(url.searchParams.get('title')).toBe('Crash on launch');
  const body = url.searchParams.get('body') ?? '';
  expect(body).toContain('# Crash on launch');
  expect(body).toContain('1. Open the app');
  expect(body).toContain('App 0.1.0 · schema 25 · darwin/arm64');
  expect(body).toContain('Conversations 3');
  expect(body).toContain('gpt-test: 7 requests');
});

/** Empty fields degrade to placeholders instead of breaking the prefill. */
test('bug report URL tolerates an empty title and steps', () => {
  const url = new URL(buildGitHubIssueURL(sampleReport(), '  ', ''));
  expect(url.searchParams.get('title')).toBe('Bug report');
  expect(url.searchParams.get('body')).toContain('No reproduction steps given');
});

/** The clipboard fallback carries the tracker URL plus the same body. */
test('bug report copy text carries the issue URL and diagnostics', () => {
  const text = formatDiagnosticsText(sampleReport(), 'Frozen view', '');
  expect(text).toContain('https://github.com/amaldevice/Sasmita/issues/new?labels=bug');
  expect(text).toContain('# Frozen view');
  expect(formatBugReportBody(sampleReport(), 'T', 'S')).toContain('aggregates only');
});

/** Settings › bug report dialog opens in Indonesian with safe diagnostics. */
test('settings opens the bug report dialog (ID)', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();
  await expect(page.getByTestId('open-bug-report')).toContainText('Laporkan bug');
  await page.getByTestId('open-bug-report').click();
  const dialog = page.getByTestId('bug-report-dialog');
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('Laporan bug');
  await expect(page.getByTestId('bug-report-diagnostics')).toContainText('App 0.1.0');
  await page.getByTestId('bug-report-title').fill('Crash on launch');
  await page.getByTestId('bug-report-steps').fill('1. Open the app');
  await page.getByTestId('bug-report-copy').click();
  await expect(page.getByTestId('bug-report-copied')).toBeVisible();
  await page.getByTestId('bug-report-open-github').click();
  await expect(page.getByTestId('bug-report-open-failed')).toHaveCount(0);
  await page.getByTestId('bug-report-close').click();
  await expect(dialog).toHaveCount(0);
});

/** The same dialog renders in English after the language toggle. */
test('settings opens the bug report dialog (EN)', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('toggle-language').click();
  await page.getByTestId('nav-settings').click();
  await expect(page.getByTestId('open-bug-report')).toContainText('Report bug');
  await page.getByTestId('open-bug-report').click();
  const dialog = page.getByTestId('bug-report-dialog');
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('Bug report');
  await expect(page.getByTestId('bug-report-open-github')).toContainText('Open in GitHub');
  await expect(page.getByTestId('bug-report-copy')).toContainText('Copy diagnostics');
});
