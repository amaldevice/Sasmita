import type { ArtifactRecord } from './artifacts';
import type { Modality } from './connections';
import { DEFAULT_FORMATS, readingMode, type AnswerFormat } from './layouts';
import type { Attachment, Conversation, ShellView } from './types';

/**
 * The single explicit reducer for the application shell (#128). View, reading
 * format, artifact panel, sidebar, overlays and inline conversation edits are
 * one state tree, so mutually exclusive UI can never be described by two
 * contradictory booleans. IPC stays outside: every action is synchronous and
 * the module is rune-free and unit-testable, like `artifactLifecycle.ts`.
 */
export type SettingsPanel = 'connections' | 'websearch' | 'mcp' | 'modes' | 'data' | 'diagnostics';
export type PanelStatus = 'closed' | 'side' | 'fullscreen';
export type ConversationEditKind = 'none' | 'renaming' | 'moving' | 'deleting';

export interface ShellPanel {
  status: PanelStatus;
  artifact: ArtifactRecord | null;
  uiBlockId: string | null;
  collapsedBeforePanel: boolean;
}

export interface ShellOverlay {
  kind: 'none' | 'onboarding' | 'settings';
  panel: SettingsPanel | null;
}

export interface ConversationEdit {
  kind: ConversationEditKind;
  draft: string;
  projectId: string;
  target: Conversation | null;
  error: string;
}

export interface ShellState {
  view: ShellView;
  format: AnswerFormat;
  panel: ShellPanel;
  sidebar: { collapsed: boolean };
  overlay: ShellOverlay;
  conversationEdit: ConversationEdit;
  /** The conversation actions menu is not a second overlay kind. */
  menu: 'none' | 'conversation';
  lightbox: Attachment | null;
  notice: string;
  refusal: { modalities: Modality[]; candidates: string[] } | null;
}

export type ShellAction =
  | { type: 'NAVIGATE'; view: ShellView }
  | { type: 'SET_FORMAT'; format: AnswerFormat }
  | { type: 'TOGGLE_SIDEBAR' }
  | { type: 'TOGGLE_MENU' }
  | { type: 'CLOSE_MENU' }
  | { type: 'OPEN_PANEL'; artifact: ArtifactRecord }
  | { type: 'OPEN_UI_PANEL'; blockId: string }
  | { type: 'CLOSE_PANEL' }
  | { type: 'TOGGLE_FULLSCREEN' }
  | { type: 'TOGGLE_SETTINGS'; panel: SettingsPanel }
  | { type: 'CLOSE_OVERLAY' }
  | { type: 'SHOW_ONBOARDING' }
  | { type: 'COMPLETE_ONBOARDING' }
  | { type: 'OPEN_LIGHTBOX'; attachment: Attachment }
  | { type: 'CLOSE_LIGHTBOX' }
  | { type: 'START_RENAME'; draft: string }
  | { type: 'DRAFT_RENAME'; draft: string }
  | { type: 'TOGGLE_MOVE'; projectId: string }
  | { type: 'DRAFT_MOVE'; projectId: string }
  | { type: 'CANCEL_EDIT' }
  | { type: 'EDIT_SUCCEEDED' }
  | { type: 'ASK_DELETE'; target: Conversation }
  | { type: 'DELETE_FAILED'; error: string }
  | { type: 'DELETE_SUCCEEDED' }
  | { type: 'DISMISS_TOP' }
  | { type: 'SET_NOTICE'; notice: string }
  | { type: 'SET_REFUSAL'; refusal: ShellState['refusal'] }
  | { type: 'CLEAR_NOTICE' }
  | { type: 'RESET_FOR_CONVERSATION' };

function blankPanel(): ShellPanel {
  return { status: 'closed', artifact: null, uiBlockId: null, collapsedBeforePanel: false };
}

function openSidePanel(
  state: ShellState,
  content: { artifact: ArtifactRecord | null; uiBlockId: string | null },
): ShellState {
  return {
    ...state,
    panel: {
      status: 'side',
      artifact: content.artifact,
      uiBlockId: content.uiBlockId,
      collapsedBeforePanel:
        state.panel.status === 'closed'
          ? state.sidebar.collapsed
          : state.panel.collapsedBeforePanel,
    },
    sidebar: { collapsed: true },
  };
}

function blankOverlay(): ShellOverlay {
  return { kind: 'none', panel: null };
}

function blankEdit(): ConversationEdit {
  return { kind: 'none', draft: '', projectId: '', target: null, error: '' };
}

export function initialShellState(): ShellState {
  return {
    view: 'chat',
    format: DEFAULT_FORMATS.chat,
    panel: blankPanel(),
    sidebar: { collapsed: false },
    overlay: blankOverlay(),
    conversationEdit: blankEdit(),
    menu: 'none',
    lightbox: null,
    notice: '',
    refusal: null,
  };
}

/** Closing the panel restores the sidebar state remembered when it opened. */
function closePanel(panel: ShellPanel, sidebar: ShellState['sidebar']): ShellState['sidebar'] {
  if (panel.status === 'closed') return sidebar;
  return { collapsed: panel.collapsedBeforePanel };
}

export function reduceShell(state: ShellState, action: ShellAction): ShellState {
  switch (action.type) {
    case 'NAVIGATE': {
      // Navigating away closes the panel once. A manual rail survives only
      // when a panel was open; Baca always uses the rail, Chat expands again.
      const restored =
        state.panel.status === 'closed' ? false : closePanel(state.panel, state.sidebar).collapsed;
      return {
        ...state,
        view: action.view,
        format: DEFAULT_FORMATS[readingMode(action.view)],
        panel: blankPanel(),
        sidebar: { collapsed: action.view === 'baca' ? true : restored },
        overlay: blankOverlay(),
        conversationEdit: blankEdit(),
        menu: 'none',
        lightbox: null,
      };
    }
    case 'SET_FORMAT':
      return { ...state, format: action.format };
    case 'TOGGLE_SIDEBAR': {
      const collapsed = !state.sidebar.collapsed;
      return {
        ...state,
        sidebar: { collapsed },
        // While the panel is open the manual choice is the value to restore.
        panel:
          state.panel.status === 'closed'
            ? state.panel
            : { ...state.panel, collapsedBeforePanel: collapsed },
      };
    }
    case 'TOGGLE_MENU':
      return { ...state, menu: state.menu === 'conversation' ? 'none' : 'conversation' };
    case 'CLOSE_MENU':
      return state.menu === 'none' ? state : { ...state, menu: 'none' };
    case 'OPEN_PANEL':
      return openSidePanel(state, { artifact: action.artifact, uiBlockId: null });
    case 'OPEN_UI_PANEL':
      return openSidePanel(state, { artifact: null, uiBlockId: action.blockId });
    case 'CLOSE_PANEL': {
      const sidebar = closePanel(state.panel, state.sidebar);
      return { ...state, panel: blankPanel(), sidebar };
    }
    case 'TOGGLE_FULLSCREEN':
      if (state.panel.status === 'closed') return state;
      return {
        ...state,
        panel: {
          ...state.panel,
          status: state.panel.status === 'fullscreen' ? 'side' : 'fullscreen',
        },
      };
    case 'TOGGLE_SETTINGS':
      if (state.overlay.kind === 'onboarding') return state;
      if (state.overlay.kind === 'settings' && state.overlay.panel === action.panel) {
        return { ...state, overlay: blankOverlay() };
      }
      return { ...state, overlay: { kind: 'settings', panel: action.panel } };
    case 'CLOSE_OVERLAY':
      return { ...state, overlay: blankOverlay() };
    case 'SHOW_ONBOARDING':
      return { ...state, overlay: { kind: 'onboarding', panel: null }, menu: 'none' };
    case 'COMPLETE_ONBOARDING':
      return state.overlay.kind === 'onboarding' ? { ...state, overlay: blankOverlay() } : state;
    case 'OPEN_LIGHTBOX':
      return { ...state, lightbox: action.attachment };
    case 'CLOSE_LIGHTBOX':
      return { ...state, lightbox: null };
    case 'START_RENAME':
      return {
        ...state,
        menu: 'none',
        conversationEdit: { ...blankEdit(), kind: 'renaming', draft: action.draft },
      };
    case 'DRAFT_RENAME':
      if (state.conversationEdit.kind !== 'renaming') return state;
      return { ...state, conversationEdit: { ...state.conversationEdit, draft: action.draft } };
    case 'TOGGLE_MOVE':
      if (state.conversationEdit.kind === 'moving') {
        return { ...state, conversationEdit: blankEdit() };
      }
      return {
        ...state,
        menu: 'none',
        conversationEdit: { ...blankEdit(), kind: 'moving', projectId: action.projectId },
      };
    case 'DRAFT_MOVE':
      if (state.conversationEdit.kind !== 'moving') return state;
      return {
        ...state,
        conversationEdit: { ...state.conversationEdit, projectId: action.projectId },
      };
    case 'CANCEL_EDIT':
      return { ...state, conversationEdit: blankEdit() };
    case 'EDIT_SUCCEEDED':
      return { ...state, conversationEdit: blankEdit() };
    case 'ASK_DELETE':
      return {
        ...state,
        menu: 'none',
        conversationEdit: { ...blankEdit(), kind: 'deleting', target: action.target },
      };
    case 'DELETE_FAILED':
      if (state.conversationEdit.kind !== 'deleting') return state;
      return { ...state, conversationEdit: { ...state.conversationEdit, error: action.error } };
    case 'DELETE_SUCCEEDED':
      return { ...state, conversationEdit: blankEdit() };
    case 'DISMISS_TOP': {
      // Escape closes one layer at a time, in the same order the user sees it.
      if (state.lightbox) return { ...state, lightbox: null };
      if (state.menu !== 'none') return { ...state, menu: 'none' };
      if (state.conversationEdit.kind !== 'none')
        return { ...state, conversationEdit: blankEdit() };
      if (state.panel.status === 'fullscreen') {
        return { ...state, panel: { ...state.panel, status: 'side' } };
      }
      if (state.panel.status === 'side') {
        return { ...state, panel: blankPanel(), sidebar: closePanel(state.panel, state.sidebar) };
      }
      if (state.overlay.kind !== 'none') return { ...state, overlay: blankOverlay() };
      return state;
    }
    case 'SET_NOTICE':
      return { ...state, notice: action.notice };
    case 'SET_REFUSAL':
      return { ...state, refusal: action.refusal };
    case 'CLEAR_NOTICE':
      return { ...state, notice: '', refusal: null };
    case 'RESET_FOR_CONVERSATION':
      return {
        ...state,
        panel: state.panel.uiBlockId ? blankPanel() : state.panel,
        sidebar: state.panel.uiBlockId ? closePanel(state.panel, state.sidebar) : state.sidebar,
        conversationEdit: blankEdit(),
        menu: 'none',
        notice: '',
        refusal: null,
      };
  }
}
