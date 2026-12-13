// Safe bug-report helpers (#176). This module is dependency-free on purpose:
// Playwright seam specs import it directly, so it must never pull JSON
// fixtures, Svelte state or the generated IPC client.
export interface BugReportCounts {
  conversations: number;
  approvals: number;
  artifacts: number;
  media: number;
}

export interface BugReportUsageRow {
  key: string;
  requests: number;
  inputTokens: number;
  outputTokens: number;
}

export interface BugReportUsage {
  models: BugReportUsageRow[];
  days: BugReportUsageRow[];
}

/** Mirrors desktop.BugReportDTO: aggregates only, never secrets or content. */
export interface BugReport {
  appVersion: string;
  schemaVersion: number;
  os: string;
  arch: string;
  historyBytes: number;
  artifactsBytes: number;
  mediaBytes: number;
  totalBytes: number;
  counts: BugReportCounts;
  usage: BugReportUsage | null;
}

export const BUG_REPORT_ISSUE_URL = 'https://github.com/amaldevice/Sasmita/issues/new';

/** One-line summary rows shown transparently in the dialog before filing. */
export function bugReportSummaryLines(report: BugReport): string[] {
  const requests = (report.usage?.models ?? []).reduce((sum, row) => sum + row.requests, 0);
  return [
    `App ${report.appVersion} · schema ${report.schemaVersion} · ${report.os}/${report.arch}`,
    `History ${report.historyBytes} B · artifacts ${report.artifactsBytes} B · media ${report.mediaBytes} B`,
    `Conversations ${report.counts.conversations} · approvals ${report.counts.approvals} · artifacts ${report.counts.artifacts} · media ${report.counts.media}`,
    `Logged model requests ${requests}`,
  ];
}

function diagnosticsBlock(report: BugReport): string {
  const lines = bugReportSummaryLines(report);
  const usage = (report.usage?.models ?? [])
    .map(
      (row) =>
        `- ${row.key}: ${row.requests} requests, ${row.inputTokens} in / ${row.outputTokens} out`,
    )
    .join('\n');
  return [
    `### Diagnostics (aggregates only, no content or secrets)`,
    ...lines.map((line) => `- ${line}`),
    usage,
  ]
    .filter((line) => line.length > 0)
    .join('\n');
}

/** Markdown issue body: user text first, safe diagnostics appended. */
export function formatBugReportBody(report: BugReport, title: string, steps: string): string {
  const head = [
    `# ${title.trim() || 'Bug report'}`,
    '',
    steps.trim() || '_No reproduction steps given._',
    '',
  ];
  return [...head, diagnosticsBlock(report)].join('\n');
}

/** Prefilled `issues/new` URL: `labels=bug` plus the title and body above. */
export function buildGitHubIssueURL(report: BugReport, title: string, steps: string): string {
  const params = new URLSearchParams({
    labels: 'bug',
    title: title.trim() || 'Bug report',
    body: formatBugReportBody(report, title, steps),
  });
  return `${BUG_REPORT_ISSUE_URL}?${params.toString()}`;
}

/** Clipboard fallback when the browser cannot be opened. */
export function formatDiagnosticsText(report: BugReport, title: string, steps: string): string {
  return `${BUG_REPORT_ISSUE_URL}?labels=bug\n\n${formatBugReportBody(report, title, steps)}`;
}
