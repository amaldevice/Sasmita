import { expect, test, type Page } from '@playwright/test';
import type { ArtifactRecord } from '../src/lib/artifacts';
import { initialShellState, reduceShell } from '../src/lib/shellState';
import type { Attachment, Conversation } from '../src/lib/types';

/**
 * Ticket #128: one reducer owns the shell view, reading format, artifact panel,
 * sidebar, overlays and inline conversation edits. These cases pin the seams
 * that used to drift when several independent booleans described the same UI.
 */
const artifact = {
  id: 'a1',
  ref: 'artifact://a1/',
  uri: 'artifact://a1/',
  title: 'Rounding explorer',
  sourceKind: 'jsx',
  runtimeVersion: 'v1',
  status: 'ok',
  versions: [],
} satisfies ArtifactRecord;

function conversation(id: string): Conversation {
  return {
    id,
    projectId: 'p1',
    title: `Chat ${id}`,
    activeModeId: 'chat',
    createdAt: '2026-11-30T10:00:00.000Z',
    updatedAt: '2026-11-30T10:00:00.000Z',
  };
}

test('exactly one overlay is open and onboarding blocks settings panels', () => {
  let s = reduceShell(initialShellState(), { type: 'TOGGLE_SETTINGS', panel: 'connections' });
  expect(s.overlay).toEqual({ kind: 'settings', panel: 'connections' });

  s = reduceShell(s, { type: 'TOGGLE_SETTINGS', panel: 'websearch' });
  expect(s.overlay).toEqual({ kind: 'settings', panel: 'websearch' });

  s = reduceShell(s, { type: 'SHOW_ONBOARDING' });
  expect(s.overlay).toEqual({ kind: 'onboarding', panel: null });

  // A settings panel cannot be opened while the first-run dialog is up.
  s = reduceShell(s, { type: 'TOGGLE_SETTINGS', panel: 'mcp' });
  expect(s.overlay).toEqual({ kind: 'onboarding', panel: null });

  s = reduceShell(s, { type: 'COMPLETE_ONBOARDING' });
  expect(s.overlay).toEqual({ kind: 'none', panel: null });

  // Navigating away from Settings closes every panel.
  s = reduceShell(initialShellState(), { type: 'TOGGLE_SETTINGS', panel: 'data' });
  s = reduceShell(s, { type: 'NAVIGATE', view: 'search' });
  expect(s.overlay).toEqual({ kind: 'none', panel: null });
});

test('NAVIGATE blanks the settings overlay for every panel', () => {
  for (const panel of [
    'diagnostics',
    'connections',
    'websearch',
    'mcp',
    'modes',
    'data',
  ] as const) {
    for (const view of ['chat', 'search', 'baca'] as const) {
      let s = reduceShell(initialShellState(), { type: 'NAVIGATE', view: 'settings' });
      s = reduceShell(s, { type: 'TOGGLE_SETTINGS', panel });
      expect(s.overlay).toEqual({ kind: 'settings', panel });
      s = reduceShell(s, { type: 'NAVIGATE', view });
      expect(s.overlay).toEqual({ kind: 'none', panel: null });
    }
  }
});

test('panel status and artifact never contradict, and close is idempotent', () => {
  let s = reduceShell(initialShellState(), { type: 'OPEN_PANEL', artifact });
  expect(s.panel).toMatchObject({ status: 'side', artifact, collapsedBeforePanel: false });
  expect(s.sidebar.collapsed).toBe(true);

  s = reduceShell(s, { type: 'TOGGLE_FULLSCREEN' });
  expect(s.panel.status).toBe('fullscreen');

  s = reduceShell(s, { type: 'CLOSE_PANEL' });
  expect(s.panel.status).toBe('closed');
  expect(s.panel.artifact).toBeNull();
  expect(s.sidebar.collapsed).toBe(false);

  const again = reduceShell(s, { type: 'CLOSE_PANEL' });
  expect(again.sidebar.collapsed).toBe(false);
  expect(again.panel.artifact).toBeNull();
});

test('UI block workbench panel collapses sidebar to rail, restores memory, and stays exclusive with artifacts', () => {
  let s = reduceShell(initialShellState(), { type: 'OPEN_UI_PANEL', blockId: 'uib_demo' });
  expect(s.panel).toMatchObject({
    status: 'side',
    artifact: null,
    uiBlockId: 'uib_demo',
    collapsedBeforePanel: false,
  });
  expect(s.sidebar.collapsed).toBe(true);

  // Fullscreen toggle and two-step Escape follow the same lifecycle.
  s = reduceShell(s, { type: 'TOGGLE_FULLSCREEN' });
  expect(s.panel.status).toBe('fullscreen');
  s = reduceShell(s, { type: 'DISMISS_TOP' });
  expect(s.panel.status).toBe('side');

  // Switching from a UI block directly to an artifact preserves the initial pre-panel sidebar memory.
  s = reduceShell(s, { type: 'OPEN_PANEL', artifact });
  expect(s.panel).toMatchObject({
    status: 'side',
    artifact,
    uiBlockId: null,
    collapsedBeforePanel: false,
  });

  // Closing restores the expanded sidebar.
  s = reduceShell(s, { type: 'DISMISS_TOP' });
  expect(s.panel).toMatchObject({ status: 'closed', artifact: null, uiBlockId: null });
  expect(s.sidebar.collapsed).toBe(false);

  // Opening from an already-collapsed rail keeps it collapsed after close.
  s = reduceShell(s, { type: 'TOGGLE_SIDEBAR' });
  s = reduceShell(s, { type: 'OPEN_UI_PANEL', blockId: 'uib_narrative' });
  expect(s.sidebar.collapsed).toBe(true);
  s = reduceShell(s, { type: 'CLOSE_PANEL' });
  expect(s.sidebar.collapsed).toBe(true);
  expect(s.panel.uiBlockId).toBeNull();
});

test('navigating closes the panel and restores the sidebar memory exactly once', () => {
  let s = reduceShell(initialShellState(), { type: 'TOGGLE_SIDEBAR' });
  expect(s.sidebar.collapsed).toBe(true);

  s = reduceShell(s, { type: 'OPEN_PANEL', artifact });
  expect(s.panel.collapsedBeforePanel).toBe(true);

  s = reduceShell(s, { type: 'NAVIGATE', view: 'chat' });
  expect(s.panel.artifact).toBeNull();
  expect(s.sidebar.collapsed).toBe(true); // the user's manual rail survives

  s = reduceShell(s, { type: 'OPEN_PANEL', artifact });
  s = reduceShell(s, { type: 'NAVIGATE', view: 'baca' });
  expect(s.panel.artifact).toBeNull();
  expect(s.sidebar.collapsed).toBe(true); // Baca always uses the rail
  expect(s.format).toBe('twoBelow');
});

test('reading format follows the view; DISMISS_TOP follows modal precedence', () => {
  let s = reduceShell(initialShellState(), { type: 'NAVIGATE', view: 'chat' });
  expect(s.format).toBe('one');
  s = reduceShell(s, { type: 'NAVIGATE', view: 'baca' });
  expect(s.format).toBe('twoBelow');
  s = reduceShell(s, { type: 'NAVIGATE', view: 'chat' });
  expect(s.format).toBe('one');

  s = reduceShell(s, { type: 'START_RENAME', draft: 'Old title' });
  s = reduceShell(s, { type: 'TOGGLE_MENU' });
  s = reduceShell(s, { type: 'OPEN_LIGHTBOX', attachment: {} as Attachment });
  s = reduceShell(s, { type: 'DISMISS_TOP' });
  expect(s.lightbox).toBeNull();
  expect(s.menu).toBe('conversation');
  expect(s.conversationEdit.kind).toBe('renaming');

  s = reduceShell(s, { type: 'DISMISS_TOP' });
  expect(s.menu).toBe('none');
  expect(s.conversationEdit.kind).toBe('renaming');
  s = reduceShell(s, { type: 'DISMISS_TOP' });
  expect(s.conversationEdit.kind).toBe('none');
});

test('conversation edits are exclusive and conversation switches clear stale state', () => {
  let s = reduceShell(initialShellState(), { type: 'START_RENAME', draft: 'Draft' });
  expect(s.conversationEdit).toMatchObject({ kind: 'renaming', draft: 'Draft' });

  s = reduceShell(s, { type: 'ASK_DELETE', target: conversation('conv-1') });
  expect(s.conversationEdit.kind).toBe('deleting');
  expect(s.conversationEdit.target?.id).toBe('conv-1');

  s = reduceShell(s, { type: 'DELETE_FAILED', error: 'failed' });
  expect(s.conversationEdit.error).toBe('failed');
  s = reduceShell(s, { type: 'DELETE_SUCCEEDED' });
  expect(s.conversationEdit.kind).toBe('none');

  s = reduceShell(s, { type: 'TOGGLE_MENU' });
  s = reduceShell(s, { type: 'SET_NOTICE', notice: 'stale' });
  s = reduceShell(s, { type: 'RESET_FOR_CONVERSATION' });
  expect(s.menu).toBe('none');
  expect(s.notice).toBe('');
  expect(s.conversationEdit.kind).toBe('none');
});

async function openArtifactPanel(page: Page): Promise<void> {
  await page.goto('/?fake=1&tools=1');
  await page.getByTestId('composer-input').fill('Jelaskan dengan artifact');
  await page.getByTestId('send-button').click();
  await page.getByTestId('open-beside-chat').click();
  await expect(page.getByTestId('artifact-panel')).toHaveAttribute('data-state', 'side');
}

/** Seam 2: navigation, panel and settings overlays stay consistent in the DOM. */
test('navigation keeps data-view and data-format consistent with the active view', async ({
  page,
}) => {
  await page.goto('/?fake=1');
  const column = page.getByTestId('reading-column');
  await expect(column).toHaveAttribute('data-view', 'chat');
  await expect(column).toHaveAttribute('data-format', 'one');

  await page.getByTestId('view-baca').click();
  await expect(column).toHaveAttribute('data-view', 'baca');
  await expect(column).toHaveAttribute('data-format', 'twoBelow');

  await page.getByTestId('nav-settings').click();
  await expect(page.getByTestId('settings-view')).toBeVisible();

  await page.getByTestId('nav-new-chat').click();
  await expect(page.getByTestId('thread')).toBeVisible();
  await expect(page.getByTestId('reading-column')).toHaveAttribute('data-view', 'chat');
  await expect(page.getByTestId('reading-column')).toHaveAttribute('data-format', 'one');
});

test('fullscreen restores to side and Escape returns the sidebar memory', async ({ page }) => {
  await openArtifactPanel(page);
  const panel = page.getByTestId('artifact-panel');
  await expect(page.getByTestId('sidebar')).toHaveAttribute('data-state', 'rail');

  await page.getByTestId('artifact-fullscreen').click();
  await expect(panel).toHaveAttribute('data-state', 'fullscreen');
  await page.getByTestId('artifact-fullscreen').click();
  await expect(panel).toHaveAttribute('data-state', 'side');

  await page.keyboard.press('Escape');
  await expect(panel).toHaveCount(0);
  await expect(page.getByTestId('sidebar')).toHaveAttribute('data-state', 'expanded');
});

test('navigating with a panel open closes it and keeps the pre-panel rail', async ({ page }) => {
  await page.goto('/?fake=1&tools=1');
  await page.getByTestId('collapse-button').click();
  await expect(page.getByTestId('sidebar')).toHaveAttribute('data-state', 'rail');

  await page.getByTestId('composer-input').fill('Jelaskan dengan artifact');
  await page.getByTestId('send-button').click();
  await page.getByTestId('open-beside-chat').click();
  await expect(page.getByTestId('artifact-panel')).toBeVisible();

  await page.getByTestId('view-chat').click();
  await expect(page.getByTestId('artifact-panel')).toHaveCount(0);
  await expect(page.getByTestId('sidebar')).toHaveAttribute('data-state', 'rail');
});

test('only one settings panel is open and leaving Settings closes it', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('nav-settings').click();

  await page.getByTestId('open-connections').click();
  await expect(page.getByTestId('connections-panel')).toBeVisible();
  // Panels now live in the settings modal (#210): dismiss it before the
  // next trigger, which sits behind the backdrop.
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('connections-panel')).toHaveCount(0);

  await page.getByTestId('open-websearch').click();
  await expect(page.getByTestId('connections-panel')).toHaveCount(0);
  await expect(page.getByTestId('websearch-settings')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('websearch-settings')).toHaveCount(0);

  await page.getByTestId('nav-search').click();
  await page.getByTestId('nav-settings').click();
  await expect(page.getByTestId('websearch-settings')).toHaveCount(0);
  await expect(page.getByTestId('connections-panel')).toHaveCount(0);
});

test('rename and move are exclusive and Escape dismisses the inline editor', async ({ page }) => {
  await page.goto('/?fake=1');
  await page.getByTestId('conversation-menu').click();
  await page.getByTestId('rename-button').click();
  await expect(page.getByTestId('rename-input')).toBeVisible();

  await page.getByTestId('conversation-menu').click();
  await page.getByTestId('move-button').click();
  await expect(page.getByTestId('rename-input')).toHaveCount(0);
  await expect(page.getByTestId('move-editor')).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(page.getByTestId('move-editor')).toHaveCount(0);
});
