import { bind, Channel, isMyGo } from 'mygo-runtime';
import { parseSkillMd } from './skills';
import approvalReplay from '../fixtures/approval-events.json';
import acpApprovalReplay from '../fixtures/acp-approval-events.json';
import artifactReviseReplay from '../fixtures/artifact-revise.json';
import queryReplay from '../fixtures/query-table-events.json';
import replay from '../fixtures/run-events.json';
import toolReplay from '../fixtures/tool-events.json';
import uiDataFixture from '../fixtures/ui-data.json';
import uiFallbackReplay from '../fixtures/ui-fallback.json';
import uiActionsReplay from '../fixtures/ui-actions.json';
import readingConceptsReplay from '../fixtures/reading-concepts.json';
import uiMapReplay from '../fixtures/ui-map.json';
import uiQuoteCheckReplay from '../fixtures/ui-quotecheck.json';
import uiNarrativeReplay from '../fixtures/ui-narrative.json';
import uiStackedReplay from '../fixtures/ui-stacked.json';
import openUIStreamReplay from '../fixtures/openui-stream.json';
import openUILineReplay from '../fixtures/openui-line.json';
import openUIInvalidReplay from '../fixtures/openui-invalid.json';
import uiBreakReplay from '../fixtures/ui-break.json';
import uiReplay from '../fixtures/ui-blocks.json';
import visualFailReplay from '../fixtures/visual-fail.json';
import visualReplay from '../fixtures/visual-first.json';
import markdownReplay from '../fixtures/markdown-events.json';
import reasoningReplay from '../fixtures/reasoning-events.json';
import webSearchReplay from '../fixtures/websearch-events.json';
import webSearchApprovalReplay from '../fixtures/websearch-approval-events.json';
import { shellService } from '../mygo';
import { isPlaceholderTitle } from './i18n.svelte';
import { isActiveStatus, isUncontinuableACP, latestSeq } from './activity';
import {
  capabilityOf,
  CONNECTIONS_STORAGE_KEY,
  type ModelInfo,
  type Modality,
} from './connections';
import { continueSectionCommand, rewriteSelectionCommand } from './reportIpc';
import { sortReportsNewest } from './reportScope';
import type { BugReport } from './bugreport';
import { usageFromEvents } from './usage';
import { parseUIBlock } from './uiblocks';
import type {
  Approval,
  ApprovalDecision,
  Attachment,
  BackupResult,
  CompactionRecord,
  Conversation,
  ConversationDetail,
  ConversationExport,
  DataCounts,
  DataUsage,
  GenerationTask,
  PasteMediaRequest,
  Project,
  ProjectDocument,
  ReportExport,
  ReportSection,
  RestoreResult,
  Role,
  RunEvent,
  StartGenerationRequest,
  SearchResult,
  SkillDetail,
  SkillList,
  SkillSettings,
  RunHandle,
  RunRecord,
  RunSnapshot,
  StartRunRequest,
  UIData,
  UIBlock,
} from './types';

/** The typed IPC surface the Go shell (MyGo, or the Wails fallback) provides. */
export interface IPC {
  createConversation(projectId: string, title: string, modeId: string): Promise<Conversation>;
  listConversations(
    projectId: string,
    cursor: string,
    limit: number,
  ): Promise<{ items: Conversation[]; nextCursor: string }>;
  listRecentConversations(
    cursor: string,
    limit: number,
  ): Promise<{ items: Conversation[]; nextCursor: string }>;
  getConversation(conversationId: string): Promise<ConversationDetail>;
  renameConversation(conversationId: string, title: string): Promise<Conversation>;
  moveConversation(conversationId: string, projectId: string): Promise<Conversation>;
  /** Explicit user action: remove one conversation and everything it owns. */
  deleteConversation(conversationId: string): Promise<void>;
  searchConversations(query: string, limit: number): Promise<SearchResult[]>;
  listProjects(): Promise<Project[]>;
  /** Create a project workspace; the name is validated in Go. */
  createProject(name: string): Promise<Project>;
  /** One project including its instructions for the editor. */
  getProject(projectId: string): Promise<Project>;
  /** Rename a project and replace its instructions and root URI. */
  updateProject(
    projectId: string,
    name: string,
    rootUri: string,
    instructions: string,
  ): Promise<Project>;
  /** Remove a project; its chats move to Tanpa proyek. */
  deleteProject(projectId: string): Promise<void>;
  /** Visible skill catalog for the "/" picker and chips (#180). */
  listSkills(): Promise<SkillList>;
  /** One full skill pack including the SKILL.md body. */
  getSkill(name: string): Promise<SkillDetail>;
  /** Create or replace ~/.sasmita/skills/<name>/SKILL.md. */
  saveSkill(name: string, content: string): Promise<SkillDetail>;
  /** Remove a user-level skill pack. */
  deleteSkill(name: string): Promise<void>;
  /** Source toggle and trust set. */
  getSkillSettings(): Promise<SkillSettings>;
  /** Flip scanning of the shared ~/.agents/skills tree. */
  setSkillsIncludeGlobalAgents(include: boolean): Promise<void>;
  /** Approve one absolute project folder for scanning. */
  trustSkillRoot(root: string): Promise<void>;
  /** Drop a folder from the trust set. */
  untrustSkillRoot(root: string): Promise<void>;
  /** Copy a picked file into the managed docs directory and index it. */
  importProjectDocument(projectId: string, srcPath: string): Promise<ProjectDocument>;
  /** A project's reference documents as metadata. */
  listProjectDocuments(projectId: string): Promise<ProjectDocument[]>;
  /** Re-extract the stored file and replace its chunks. */
  reindexProjectDocument(documentId: string): Promise<ProjectDocument>;
  /** Drop the index rows and the managed file. */
  deleteProjectDocument(documentId: string): Promise<void>;
  /** Native picker plus import; returns typed media/document descriptors. */
  pickAttachments(conversationId?: string): Promise<Attachment[]>;
  /**
   * Paste/drop image bytes into the same import path as the picker. The
   * payload is bounded; raw bytes are never persisted or put in the DOM.
   */
  attachMedia(conversationId: string, name: string, bytes: Uint8Array): Promise<Attachment[]>;
  startRun(req: StartRunRequest, onEvent: (event: RunEvent) => void): Promise<RunHandle>;
  cancelRun(runId: string): Promise<void>;
  listRuns(conversationId: string): Promise<RunRecord[]>;
  resumeRun(runId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle>;
  getRunSnapshot(runId: string): Promise<RunSnapshot>;
  listPendingApprovals(conversationId: string): Promise<Approval[]>;
  /** User-requested compaction; returns the stored structured summary. */
  compactConversation(conversationId: string): Promise<CompactionRecord>;
  /** Native folder picker plus Markdown/media/artifact export. */
  exportConversation(conversationId: string): Promise<ConversationExport>;
  /** args is the exact bound payload; an empty or changed value must be rejected. */
  /**
   * Records the decision. When the card belongs to an interrupted run, the
   * shell auto-resumes it (#230) and the new attempt streams through onEvent;
   * the returned handle names that attempt. A live waiter instead keeps its
   * existing stream and this resolves to null.
   */
  resolveApproval(
    approvalId: string,
    decision: ApprovalDecision,
    args: string,
    onEvent?: (event: RunEvent) => void,
  ): Promise<RunHandle | null>;
  /** Bounded, read-only fetch of a large dataset referenced by a UI block. */
  getUIData(ref: string, limit: number): Promise<UIData>;
  /** Persist a committed, debounced view-local state patch as an append-only event. */
  saveUIState(runId: string, blockId: string, patch: Record<string, unknown>): Promise<void>;
  /** Long-form report workflow (TAD §12, ticket #86). */
  startGeneration(req: StartGenerationRequest): Promise<GenerationTask>;
  approveOutline(taskId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle>;
  pauseGeneration(taskId: string): Promise<void>;
  resumeGeneration(taskId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle>;
  cancelGeneration(taskId: string): Promise<void>;
  getGenerationTask(taskId: string): Promise<GenerationTask>;
  listGenerationTasks(conversationId: string): Promise<GenerationTask[]>;
  /** Every report across chats plus standalone tasks, newest first (#175). */
  listAllGenerationTasks(): Promise<GenerationTask[]>;
  /** Remove one report task and its exports; a live draft is stopped first. */
  deleteGenerationTask(taskId: string): Promise<void>;
  /** Add tokens to a paused or failed task's budget so drafting can resume. */
  extendBudget(taskId: string, additionalTokens: number): Promise<GenerationTask>;
  /** Settings › Data: usage and user-chosen backup/restore (#77). */
  getDataUsage(): Promise<DataUsage>;
  backupData(): Promise<BackupResult>;
  restoreData(): Promise<RestoreResult>;
  /** Safe diagnostics payload for the in-app bug report (#176). */
  getBugReport(): Promise<BugReport>;
  /** Open this repo's issue tracker in the OS browser (validated in Go). */
  openExternalURL(url: string): Promise<void>;
  /** Editing and export append immutable versions; approved work is preserved.
   *  Each edit carries the section revision it read (#276); a stale revision
   *  rejects with a conflict error and the newest content is reloaded. */
  approveSection(taskId: string, sectionId: string, revision: number): Promise<void>;
  regenerateSection(taskId: string, sectionId: string, revision: number): Promise<void>;
  rewriteSelection(
    taskId: string,
    sectionId: string,
    old: string,
    next: string,
    revision: number,
  ): Promise<void>;
  continueSection(
    taskId: string,
    sectionId: string,
    instruction: string,
    revision: number,
  ): Promise<void>;
  exportReport(taskId: string): Promise<ReportExport>;
}

// The generated client is refreshed by `mygo generate`; these local bindings
// use the same typed bridge for commands added after generation.
const pickAttachmentsBinding = bind<[string], Attachment[]>(
  'shellService.PickAttachments',
  (conversationID: string) => [conversationID],
);
const attachMediaBinding = bind<[PasteMediaRequest], Attachment[]>(
  'shellService.AttachMedia',
  (req: PasteMediaRequest) => [req],
);

/** Bound clipboard/drop payload; mirrors media.MaxImageBytes on the Go side. */
export const MAX_PASTE_BYTES = 20 * 1024 * 1024;

// Chunked so a large clipboard image never overflows fromCharCode's argument
// limit. The encoded string exists only for the duration of the IPC call.
function encodeBase64(bytes: Uint8Array): string {
  const CHUNK = 0x8000;
  let binary = '';
  for (let i = 0; i < bytes.length; i += CHUNK) {
    binary += String.fromCharCode(...bytes.subarray(i, i + CHUNK));
  }
  return btoa(binary);
}
const listPendingApprovalsBinding = bind<[string], Approval[]>(
  'shellService.ListPendingApprovals',
  (conversationID: string) => [conversationID],
);
const resolveApprovalBinding = bind<[string, string, string, Channel<RunEvent>], string>(
  'shellService.ResolveApproval',
  (approvalID: string, decision: string, args: string, events: Channel<RunEvent>) => [
    approvalID,
    decision,
    args,
    events,
  ],
);
const compactConversationBinding = bind<[string], CompactionRecord>(
  'shellService.CompactConversation',
  (conversationID: string) => [conversationID],
);
const exportConversationBinding = bind<[string], ConversationExport>(
  'shellService.ExportConversation',
  (conversationID: string) => [conversationID],
);
const deleteConversationBinding = bind<[string], void>(
  'shellService.DeleteConversation',
  (conversationID: string) => [conversationID],
);
// Generated mygo.ts is refreshed by `mygo generate`; these long-form bindings
// are declared locally for the same typed bridge (ticket #86).
const startGenerationBinding = bind<[StartGenerationRequest], string>(
  'shellService.StartGeneration',
  (req: StartGenerationRequest) => [req],
);
const approveOutlineBinding = bind<[string, Channel<RunEvent>], string>(
  'shellService.ApproveOutline',
  (taskID: string, events: Channel<RunEvent>) => [taskID, events],
);
const pauseGenerationBinding = bind<[string], void>(
  'shellService.PauseGeneration',
  (taskID: string) => [taskID],
);
const resumeGenerationBinding = bind<[string, Channel<RunEvent>], string>(
  'shellService.ResumeGeneration',
  (taskID: string, events: Channel<RunEvent>) => [taskID, events],
);
const cancelGenerationBinding = bind<[string], void>(
  'shellService.CancelGeneration',
  (taskID: string) => [taskID],
);
const getGenerationTaskBinding = bind<[string], GenerationTask>(
  'shellService.GetGenerationTask',
  (taskID: string) => [taskID],
);
const deleteGenerationTaskBinding = bind<[string], void>(
  'shellService.DeleteGenerationTask',
  (taskID: string) => [taskID],
);
const extendBudgetBinding = bind<[string, number], GenerationTask>(
  'shellService.ExtendBudget',
  (taskID: string, additionalTokens: number) => [taskID, additionalTokens],
);
const listGenerationTasksBinding = bind<[string], GenerationTask[]>(
  'shellService.ListGenerationTasks',
  (conversationID: string) => [conversationID],
);
const listAllGenerationTasksBinding = bind<[], GenerationTask[]>(
  'shellService.ListAllGenerationTasks',
  () => [],
);
// Data commands are declared locally: generated mygo.ts is refreshed by
// `mygo generate`, but the shell owns the native file dialogs.
const getDataUsageBinding = bind<[], DataUsage>('shellService.GetDataUsage', () => []);
const backupDataBinding = bind<[], BackupResult>('shellService.BackupData', () => []);
const restoreDataBinding = bind<[], RestoreResult>('shellService.RestoreData', () => []);
// Bug-report commands (#176): the payload is aggregates only, and the URL is
// allow-listed to this repo's issue tracker on the Go side.
const getBugReportBinding = bind<[], BugReport>('shellService.GetBugReport', () => []);
const openExternalURLBinding = bind<[string], void>(
  'shellService.OpenExternalURL',
  (url: string) => [url],
);
const approveSectionBinding = bind<[string, string, number], void>(
  'shellService.ApproveSection',
  (taskID: string, sectionID: string, revision: number) => [taskID, sectionID, revision],
);
const regenerateSectionBinding = bind<[string, string, number], void>(
  'shellService.RegenerateSection',
  (taskID: string, sectionID: string, revision: number) => [taskID, sectionID, revision],
);
const exportReportBinding = bind<[string], ReportExport>(
  'shellService.ExportReport',
  (taskID: string) => [taskID],
);

/** Uses the TypeScript client generated from the Go bindings by `mygo generate`. */
export class MyGoIPC implements IPC {
  createConversation(projectId: string, title: string, modeId: string): Promise<Conversation> {
    return shellService.createConversation(projectId, title, modeId);
  }

  listConversations(
    projectId: string,
    cursor: string,
    limit: number,
  ): Promise<{ items: Conversation[]; nextCursor: string }> {
    return shellService.listConversations(projectId, cursor, limit);
  }

  listRecentConversations(
    cursor: string,
    limit: number,
  ): Promise<{ items: Conversation[]; nextCursor: string }> {
    return shellService.listRecentConversations(cursor, limit);
  }

  async getConversation(conversationId: string): Promise<ConversationDetail> {
    const detail = await shellService.getConversation(conversationId);
    return {
      conversation: detail.conversation,
      messages: detail.messages.map((m) => ({
        ...m,
        role: m.role as Role,
        media: m.media?.map((item) => ({ ...item, kind: item.kind as Attachment['kind'] })),
        blocks: (m.blocks ?? [])
          .map(parseUIBlock)
          .filter((block): block is UIBlock => block !== null),
      })),
    };
  }

  async startRun(req: StartRunRequest, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const events = new Channel<RunEvent>((event) => onEvent(event));
    const runId = await shellService.startRun(req, events);
    return { runId };
  }

  async cancelRun(runId: string): Promise<void> {
    await shellService.cancelRun(runId);
  }

  async listRuns(conversationId: string): Promise<RunRecord[]> {
    return shellService.listRuns(conversationId);
  }

  async resumeRun(runId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const events = new Channel<RunEvent>((event) => onEvent(event));
    const resumedId = await shellService.resumeRun(runId, events);
    return { runId: resumedId };
  }

  renameConversation(conversationId: string, title: string): Promise<Conversation> {
    return shellService.renameConversation(conversationId, title);
  }

  moveConversation(conversationId: string, projectId: string): Promise<Conversation> {
    return shellService.moveConversation(conversationId, projectId);
  }

  async deleteConversation(conversationId: string): Promise<void> {
    await deleteConversationBinding(conversationId);
  }

  async searchConversations(query: string, limit: number): Promise<SearchResult[]> {
    return shellService.searchConversations(query, limit);
  }

  listProjects(): Promise<Project[]> {
    return shellService.listProjects();
  }

  async createProject(name: string): Promise<Project> {
    return shellService.createProject(name);
  }

  async getProject(projectId: string): Promise<Project> {
    return shellService.getProject(projectId);
  }

  async updateProject(
    projectId: string,
    name: string,
    rootUri: string,
    instructions: string,
  ): Promise<Project> {
    return shellService.updateProject(projectId, name, rootUri, instructions);
  }

  async deleteProject(projectId: string): Promise<void> {
    await shellService.deleteProject(projectId);
  }

  async importProjectDocument(projectId: string, srcPath: string): Promise<ProjectDocument> {
    return shellService.importProjectDocument(projectId, srcPath);
  }

  async listProjectDocuments(projectId: string): Promise<ProjectDocument[]> {
    return shellService.listProjectDocuments(projectId);
  }

  async reindexProjectDocument(documentId: string): Promise<ProjectDocument> {
    return shellService.reindexProjectDocument(documentId);
  }

  async deleteProjectDocument(documentId: string): Promise<void> {
    await shellService.deleteProjectDocument(documentId);
  }

  async listSkills(): Promise<SkillList> {
    const report = await shellService.listSkills();
    return {
      skills: report.skills.map((skill) => ({ ...skill, allowedTools: skill.allowedTools ?? [] })),
      needsTrust: report.needsTrust ?? [],
      warnings: report.warnings ?? [],
    };
  }

  async getSkill(name: string): Promise<SkillDetail> {
    return shellService.getSkill(name);
  }

  async saveSkill(name: string, content: string): Promise<SkillDetail> {
    return shellService.saveSkill(name, content);
  }

  async deleteSkill(name: string): Promise<void> {
    await shellService.deleteSkill(name);
  }

  async getSkillSettings(): Promise<SkillSettings> {
    const settings = await shellService.getSkillSettings();
    return {
      includeGlobalAgents: settings.includeGlobalAgents,
      trustedRoots: settings.trustedRoots ?? [],
    };
  }

  async setSkillsIncludeGlobalAgents(include: boolean): Promise<void> {
    await shellService.setSkillsIncludeGlobalAgents(include);
  }

  async trustSkillRoot(root: string): Promise<void> {
    await shellService.trustSkillRoot(root);
  }

  async untrustSkillRoot(root: string): Promise<void> {
    await shellService.untrustSkillRoot(root);
  }

  pickAttachments(conversationId = ''): Promise<Attachment[]> {
    return pickAttachmentsBinding(conversationId);
  }

  async attachMedia(
    conversationId: string,
    name: string,
    bytes: Uint8Array,
  ): Promise<Attachment[]> {
    if (bytes.byteLength > MAX_PASTE_BYTES) throw new Error('image_too_large');
    return attachMediaBinding({ conversationId, name, data: encodeBase64(bytes) });
  }

  getRunSnapshot(runId: string): Promise<RunSnapshot> {
    return shellService.getRunSnapshot(runId);
  }

  listPendingApprovals(conversationId: string): Promise<Approval[]> {
    return listPendingApprovalsBinding(conversationId);
  }

  async resolveApproval(
    approvalId: string,
    decision: ApprovalDecision,
    args: string,
    onEvent?: (event: RunEvent) => void,
  ): Promise<RunHandle | null> {
    if (!args) throw new Error('approval arguments are missing');
    const events = new Channel<RunEvent>((event) => onEvent?.(event));
    const runId = await resolveApprovalBinding(approvalId, decision, args, events);
    return runId ? { runId } : null;
  }

  compactConversation(conversationId: string): Promise<CompactionRecord> {
    return compactConversationBinding(conversationId);
  }

  exportConversation(conversationId: string): Promise<ConversationExport> {
    return exportConversationBinding(conversationId);
  }

  async getUIData(ref: string, limit: number): Promise<UIData> {
    const data = await shellService.getUIData(ref, limit);
    return {
      ref: data.ref,
      rows: (data.rows ?? []) as UIData['rows'],
      truncated: !!data.truncated,
    };
  }

  async saveUIState(runId: string, blockId: string, patch: Record<string, unknown>): Promise<void> {
    await shellService.saveUIState(runId, blockId, patch);
  }

  async startGeneration(req: StartGenerationRequest): Promise<GenerationTask> {
    const taskId = await startGenerationBinding(req);
    return getGenerationTaskBinding(taskId);
  }

  async approveOutline(taskId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const events = new Channel<RunEvent>((event) => onEvent(event));
    const runId = await approveOutlineBinding(taskId, events);
    return { runId };
  }

  async pauseGeneration(taskId: string): Promise<void> {
    await pauseGenerationBinding(taskId);
  }

  async resumeGeneration(taskId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const events = new Channel<RunEvent>((event) => onEvent(event));
    const runId = await resumeGenerationBinding(taskId, events);
    return { runId };
  }

  async cancelGeneration(taskId: string): Promise<void> {
    await cancelGenerationBinding(taskId);
  }

  getGenerationTask(taskId: string): Promise<GenerationTask> {
    return getGenerationTaskBinding(taskId);
  }

  async deleteGenerationTask(taskId: string): Promise<void> {
    await deleteGenerationTaskBinding(taskId);
  }

  extendBudget(taskId: string, additionalTokens: number): Promise<GenerationTask> {
    return extendBudgetBinding(taskId, additionalTokens);
  }

  listGenerationTasks(conversationId: string): Promise<GenerationTask[]> {
    return listGenerationTasksBinding(conversationId);
  }

  listAllGenerationTasks(): Promise<GenerationTask[]> {
    return listAllGenerationTasksBinding();
  }

  getDataUsage(): Promise<DataUsage> {
    return getDataUsageBinding();
  }

  backupData(): Promise<BackupResult> {
    return backupDataBinding();
  }

  async restoreData(): Promise<RestoreResult> {
    const result = await restoreDataBinding();
    // The Go side rebuilt its service graph over the swapped data directory;
    // the renderer must reload to drop its own view of the old history.
    return { ...result, reload: true };
  }

  getBugReport(): Promise<BugReport> {
    return getBugReportBinding();
  }

  async openExternalURL(url: string): Promise<void> {
    await openExternalURLBinding(url);
  }

  async approveSection(taskId: string, sectionId: string, revision: number): Promise<void> {
    await approveSectionBinding(taskId, sectionId, revision);
  }

  async regenerateSection(taskId: string, sectionId: string, revision: number): Promise<void> {
    await regenerateSectionBinding(taskId, sectionId, revision);
  }

  async rewriteSelection(
    taskId: string,
    sectionId: string,
    old: string,
    next: string,
    revision: number,
  ): Promise<void> {
    await rewriteSelectionCommand(taskId, sectionId, old, next, revision);
  }

  async continueSection(
    taskId: string,
    sectionId: string,
    instruction: string,
    revision: number,
  ): Promise<void> {
    await continueSectionCommand(taskId, sectionId, instruction, revision);
  }

  exportReport(taskId: string): Promise<ReportExport> {
    return exportReportBinding(taskId);
  }
}

const STORAGE_KEY = 'sasmita.fake.v1';

interface StoredApproval {
  runId: string;
  conversationId: string;
  decision: ApprovalDecision | null;
  card: Approval;
}

interface StoredData {
  usage: DataUsage;
  lastBackup: BackupResult | null;
  lastRestore: RestoreResult | null;
}

interface StoredState {
  conversations: Conversation[];
  details: Record<string, ConversationDetail>;
  snapshots: Record<string, RunSnapshot>;
  runs: RunRecord[];
  projects: Project[];
  documents: Record<string, ProjectDocument[]>;
  approvals: Record<string, StoredApproval>;
  attachmentsByRun: Record<string, string[]>;
  generations: GenerationTask[];
  reportExports: ReportExport[];
  conversationExports: ConversationExport[];
  mediaIdsByRun: Record<string, string[]>;
  mediaById: Record<string, Attachment>;
  data: StoredData;
  skills: SkillDetail[];
  skillSettings: SkillSettings;
  skillNeedsTrust: string[];
}

// The fake build reports a schema version; no migration SQL runs in seam 2.
const FAKE_SCHEMA_VERSION = 20;

// A 1x1 PNG stands in for the app-owned media:// route in fake mode. The DOM
// only ever holds this tiny placeholder, never a full-size image as base64.
const FAKE_PREVIEW =
  'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';

const fakeImage: Attachment = {
  id: 'media-image-1',
  kind: 'image',
  mime: 'image/png',
  name: 'whiteboard.png',
  size: 1024,
  width: 640,
  height: 480,
  previewUrl: FAKE_PREVIEW,
};
const fakeAudio: Attachment = {
  id: 'media-audio-1',
  kind: 'audio',
  mime: 'audio/mpeg',
  name: 'voice-note.mp3',
  size: 2048,
  durationSeconds: 3,
  previewUrl: 'media://media-audio-1',
};
const fakeVideo: Attachment = {
  id: 'media-video-1',
  kind: 'video',
  mime: 'video/mp4',
  name: 'screen-recording.mp4',
  size: 4096,
  durationSeconds: 12.345,
  previewUrl: 'media://media-video-1',
};

function seedState(): StoredState {
  const now = new Date().toISOString();
  const conversation: Conversation = {
    id: 'conv-1',
    projectId: 'p1',
    title: 'First chat',
    activeModeId: 'chat',
    createdAt: now,
    updatedAt: now,
  };
  return {
    conversations: [conversation],
    details: { [conversation.id]: { conversation, messages: [] } },
    snapshots: {},
    runs: [],
    projects: [
      {
        id: 'p1',
        name: 'Work',
        rootUri: 'file:///work',
        instructions: 'Fokus Q3.',
        conversationCount: 1,
        documentCount: 0,
        createdAt: now,
        updatedAt: now,
      },
      {
        id: 'p2',
        name: 'Personal',
        rootUri: '',
        instructions: '',
        conversationCount: 0,
        documentCount: 0,
        createdAt: now,
        updatedAt: now,
      },
    ],
    documents: {},
    approvals: {},
    attachmentsByRun: {},
    generations: [],
    reportExports: [],
    conversationExports: [],
    mediaIdsByRun: {},
    mediaById: {},
    data: {
      usage: {
        historyBytes: 2 * 1024 * 1024,
        artifactsBytes: 512 * 1024,
        mediaBytes: 1024 * 1024,
        totalBytes: 3 * 1024 * 1024 + 512 * 1024,
      },
      lastBackup: null,
      lastRestore: null,
    },
    skills: [
      {
        name: 'code-review',
        description: 'Audit perubahan kode terhadap standar repo dan potensi bug.',
        source: 'user-sasmita',
        body: '# Code Review\n\nPeriksa diff dan blast radius.',
        dir: '~/.sasmita/skills/code-review',
        allowedTools: ['read_project_file', 'search'],
        disableModelInvocation: false,
        internal: false,
      },
      {
        name: 'tdd',
        description: 'Panduan test-driven development sebelum mengubah kode produksi.',
        source: 'user-sasmita',
        body: '# TDD\n\nTulis test yang gagal lebih dulu.',
        dir: '~/.sasmita/skills/tdd',
        allowedTools: ['read_project_file', 'shell'],
        disableModelInvocation: false,
        internal: false,
      },
      {
        name: 'statechart',
        description: 'Verifikasi state machine (hanya dipanggil manual lewat /statechart).',
        source: 'user-sasmita',
        body: '# Statechart\n\nModelkan transisi state.',
        dir: '~/.sasmita/skills/statechart',
        allowedTools: ['read_project_file'],
        disableModelInvocation: true,
        internal: false,
      },
    ],
    skillSettings: { includeGlobalAgents: false, trustedRoots: [] },
    skillNeedsTrust: ['/external/acme'],
  };
}

/** Mirrors the Go send gate for seam 2. Missing metadata stays unknown. */
function fakeSendGate(req: StartRunRequest, media: Attachment[]): void {
  let stored: { models?: Record<string, ModelInfo[]> } = {};
  try {
    const raw = localStorage.getItem(CONNECTIONS_STORAGE_KEY);
    if (raw) stored = JSON.parse(raw) as typeof stored;
  } catch {
    return;
  }
  const list = stored.models?.[req.providerId ?? ''] ?? [];
  const model = list.find((info) => info.id === (req.modelRef || list[0]?.id));
  if (!model) return;
  const refused: Modality[] = [];
  const seen = new Set<Modality>();
  for (const item of media) {
    if (item.kind === 'document') continue;
    const modality = item.kind;
    if (!seen.has(modality) && capabilityOf(model, modality) === 'unsupported') {
      seen.add(modality);
      refused.push(modality);
    }
  }
  if (refused.length > 0) {
    throw new Error(`media_unsupported model=${model.id} modalities=${refused.join(',')}`);
  }
}

/**
 * Derives outline items from a prompt alone, mirroring the Go seam where an
 * empty outline is planned from the prompt. One item per non-empty line; a
 * single-line prompt splits on sentence ends. Capped so a pasted paragraph
 * never becomes dozens of sections.
 */
function outlineFromPrompt(prompt: string): { id: string; title: string; requirements: string }[] {
  let parts = prompt
    .split('\n')
    .map((part) => part.trim())
    .filter((part) => part !== '');
  if (parts.length <= 1) {
    parts = prompt
      .split(/(?<=[.!?])\s+/)
      .map((part) => part.trim())
      .filter((part) => part !== '');
  }
  return parts.slice(0, 8).map((title, i) => ({
    id: `o${i + 1}`,
    title: title.length > 80 ? `${title.slice(0, 77)}…` : title,
    requirements: '',
  }));
}

/**
 * Fake IPC for seam 2. It replays a recorded RunEvent JSON stream verbatim and
 * persists the resulting runs in localStorage so a reload behaves like an
 * application restart. Active runs left behind by a reload become interrupted,
 * mirroring the Go-side startup recovery.
 */
export class FakeIPC implements IPC {
  private state: StoredState;
  private controllers = new Map<string, { cancelled: boolean }>();
  private listeners = new Map<string, (event: RunEvent) => void>();
  private decisions = new Map<string, (decision: ApprovalDecision) => void>();
  private nextRun = 1;
  private nextMedia = 1;
  /** Last URL handed to openExternalURL; lets UI tests assert the prefill. */
  lastExternalURL: string | null = null;

  constructor() {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      const parsed = raw ? (JSON.parse(raw) as Partial<StoredState>) : null;
      this.state = parsed
        ? {
            conversations: parsed.conversations ?? [],
            details: parsed.details ?? {},
            snapshots: parsed.snapshots ?? {},
            runs: parsed.runs ?? [],
            projects: parsed.projects ?? seedState().projects,
            documents: parsed.documents ?? {},
            approvals: parsed.approvals ?? {},
            attachmentsByRun: parsed.attachmentsByRun ?? {},
            generations: parsed.generations ?? [],
            reportExports: parsed.reportExports ?? [],
            conversationExports: parsed.conversationExports ?? [],
            mediaIdsByRun: parsed.mediaIdsByRun ?? {},
            mediaById: parsed.mediaById ?? {},
            data: parsed.data ?? seedState().data,
            skills: parsed.skills ?? seedState().skills,
            skillSettings: parsed.skillSettings ?? seedState().skillSettings,
            skillNeedsTrust: parsed.skillNeedsTrust ?? seedState().skillNeedsTrust,
          }
        : seedState();
    } catch {
      this.state = seedState();
    }
    // A reload is an application restart: a drafting task is paused and its
    // unfinished section returns to queued, mirroring RecoverStaleRuns.
    let recovered = false;
    for (const task of this.state.generations) {
      if (task.status !== 'drafting') continue;
      task.status = 'paused';
      for (const section of task.sections) {
        if (section.state === 'drafting') section.state = 'queued';
      }
      recovered = true;
    }
    if (recovered) this.save();
  }

  private save(): void {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(this.state));
  }

  private newRunId(): string {
    return `run-${Date.now()}-${this.nextRun++}`;
  }

  async createConversation(
    projectId: string,
    title: string,
    modeId: string,
  ): Promise<Conversation> {
    const now = new Date().toISOString();
    const conversation: Conversation = {
      id: `conv-${Date.now()}`,
      projectId,
      title,
      activeModeId: modeId,
      createdAt: now,
      updatedAt: now,
    };
    this.state.conversations = [conversation, ...this.state.conversations];
    this.state.details[conversation.id] = { conversation, messages: [] };
    this.save();
    return conversation;
  }

  async listConversations(): Promise<{ items: Conversation[]; nextCursor: string }> {
    return { items: [...this.state.conversations], nextCursor: '' };
  }

  async getConversation(conversationId: string): Promise<ConversationDetail> {
    // `?reload=<ms>` widens the post-terminal window so a UI test can prove the
    // streamed answer never blinks out while canonical history loads (#145).
    const reloadMs = Number(new URLSearchParams(location.search).get('reload')) || 0;
    if (reloadMs > 0 && this.state.runs.length > 0) {
      await new Promise((resolve) => setTimeout(resolve, reloadMs));
    }
    const detail = this.state.details[conversationId];
    if (!detail) throw new Error(`conversation ${conversationId} not found`);
    return structuredClone(detail);
  }

  async listRecentConversations(): Promise<{ items: Conversation[]; nextCursor: string }> {
    const items = [...this.state.conversations].sort((a, b) =>
      b.updatedAt.localeCompare(a.updatedAt),
    );
    return { items, nextCursor: '' };
  }

  async renameConversation(conversationId: string, title: string): Promise<Conversation> {
    const now = new Date().toISOString();
    const update = (c: Conversation): Conversation => ({ ...c, title, updatedAt: now });
    this.state.conversations = this.state.conversations.map((c) =>
      c.id === conversationId ? update(c) : c,
    );
    const detail = this.state.details[conversationId];
    if (detail)
      this.state.details[conversationId] = { ...detail, conversation: update(detail.conversation) };
    this.save();
    return this.state.conversations.find((c) => c.id === conversationId)!;
  }

  async moveConversation(conversationId: string, projectId: string): Promise<Conversation> {
    const now = new Date().toISOString();
    const update = (c: Conversation): Conversation => ({ ...c, projectId, updatedAt: now });
    this.state.conversations = this.state.conversations.map((c) =>
      c.id === conversationId ? update(c) : c,
    );
    const detail = this.state.details[conversationId];
    if (detail)
      this.state.details[conversationId] = { ...detail, conversation: update(detail.conversation) };
    this.save();
    return this.state.conversations.find((c) => c.id === conversationId)!;
  }

  async deleteConversation(conversationId: string): Promise<void> {
    const runIds = this.state.runs
      .filter((run) => run.conversationId === conversationId)
      .map((run) => run.runId);
    this.state.conversations = this.state.conversations.filter((c) => c.id !== conversationId);
    delete this.state.details[conversationId];
    for (const runId of runIds) {
      delete this.state.snapshots[runId];
      delete this.state.attachmentsByRun[runId];
      delete this.state.mediaIdsByRun[runId];
    }
    this.state.runs = this.state.runs.filter((run) => run.conversationId !== conversationId);
    this.state.approvals = Object.fromEntries(
      Object.entries(this.state.approvals).filter(
        ([, approval]) => approval.conversationId !== conversationId,
      ),
    );
    const removedExports = new Set(
      this.state.generations
        .filter((task) => task.conversationId === conversationId)
        .map((task) => `export-${task.id}`),
    );
    this.state.reportExports = this.state.reportExports.filter(
      (item) => !removedExports.has(item.artifactId),
    );
    this.state.generations = this.state.generations.filter(
      (task) => task.conversationId !== conversationId,
    );
    this.save();
  }

  async searchConversations(query: string, limit: number): Promise<SearchResult[]> {
    const terms = query.toLowerCase().split(/\s+/).filter(Boolean);
    if (terms.length === 0) return [];
    const results: SearchResult[] = [];
    for (const c of this.state.conversations) {
      const messages = this.state.details[c.id]?.messages ?? [];
      for (const text of [c.title, ...messages.map((m) => m.text)]) {
        const lower = text.toLowerCase();
        if (terms.every((term) => lower.includes(term))) {
          results.push({
            conversationId: c.id,
            title: c.title,
            projectId: c.projectId,
            snippet: text,
          });
        }
      }
    }
    return results.slice(0, limit || 20);
  }

  async listProjects(): Promise<Project[]> {
    // Counts derive from the stored rows at read time, like the real store:
    // a move or delete is visible immediately without a separate recount.
    for (const project of this.state.projects) {
      project.conversationCount = this.state.conversations.filter(
        (c) => c.projectId === project.id,
      ).length;
      project.documentCount = (this.state.documents[project.id] ?? []).length;
    }
    return structuredClone(this.state.projects);
  }

  private fakeProject(id: string): Project {
    const found = this.state.projects.find((p) => p.id === id);
    if (!found) throw new Error('project not found');
    return found;
  }

  private refreshProjectCounts(project: Project): void {
    project.conversationCount = this.state.conversations.filter(
      (c) => c.projectId === project.id,
    ).length;
    project.documentCount = (this.state.documents[project.id] ?? []).length;
    project.updatedAt = new Date().toISOString();
  }

  async createProject(name: string): Promise<Project> {
    const trimmed = name.trim();
    if (!trimmed) throw new Error('project name is required');
    const now = new Date().toISOString();
    const project: Project = {
      id: `p${Date.now()}-${this.nextMedia++}`,
      name: trimmed,
      rootUri: '',
      instructions: '',
      conversationCount: 0,
      documentCount: 0,
      createdAt: now,
      updatedAt: now,
    };
    this.state.projects.push(project);
    this.save();
    return structuredClone(project);
  }

  async getProject(projectId: string): Promise<Project> {
    return structuredClone(this.fakeProject(projectId));
  }

  async updateProject(
    projectId: string,
    name: string,
    rootUri: string,
    instructions: string,
  ): Promise<Project> {
    if (!name.trim()) throw new Error('project name is required');
    const project = this.fakeProject(projectId);
    project.name = name.trim();
    project.rootUri = rootUri;
    project.instructions = instructions;
    this.refreshProjectCounts(project);
    this.save();
    return structuredClone(project);
  }

  async deleteProject(projectId: string): Promise<void> {
    const index = this.state.projects.findIndex((p) => p.id === projectId);
    if (index < 0) throw new Error('project not found');
    this.state.projects.splice(index, 1);
    delete this.state.documents[projectId];
    for (const conversation of this.state.conversations) {
      if (conversation.projectId === projectId) {
        conversation.projectId = '';
        const detail = this.state.details[conversation.id];
        if (detail) detail.conversation.projectId = '';
      }
    }
    this.save();
  }

  async importProjectDocument(projectId: string, srcPath: string): Promise<ProjectDocument> {
    this.fakeProject(projectId);
    const base = srcPath.split(/[\\/]/).filter(Boolean).pop() ?? srcPath;
    if (!base || base === '.' || base.length > 200) throw new Error('invalid document name');
    if (!/\.(pdf|docx|pptx|md|markdown|txt)$/i.test(base)) {
      throw new Error('only PDF, DOCX, PPTX, Markdown and text documents are supported');
    }
    const existing = this.state.documents[projectId] ?? [];
    if (existing.length >= 50) throw new Error('a project holds at most 50 documents');
    if (existing.some((d) => d.relPath === base))
      throw new Error('already imported; reindex instead');
    const now = new Date().toISOString();
    const doc: ProjectDocument = {
      id: `doc-${Date.now()}-${this.nextMedia++}`,
      projectId,
      relPath: base,
      format: (base.split('.').pop() ?? '').toLowerCase(),
      title: base.replace(/\.[^.]+$/, ''),
      sizeBytes: base.length * 16,
      status: /scan/i.test(base) ? 'no_text_layer' : 'indexed',
      partCount: 2,
      indexedAt: now,
      updatedAt: now,
    };
    this.state.documents[projectId] = [...existing, doc];
    this.refreshProjectCounts(this.fakeProject(projectId));
    this.save();
    return structuredClone(doc);
  }

  async listProjectDocuments(projectId: string): Promise<ProjectDocument[]> {
    this.fakeProject(projectId);
    return structuredClone(this.state.documents[projectId] ?? []);
  }

  async reindexProjectDocument(documentId: string): Promise<ProjectDocument> {
    for (const projectId of Object.keys(this.state.documents)) {
      const doc = this.state.documents[projectId].find((d) => d.id === documentId);
      if (doc) {
        doc.status = 'indexed';
        doc.errorMessage = undefined;
        const now = new Date().toISOString();
        doc.indexedAt = now;
        doc.updatedAt = now;
        this.save();
        return structuredClone(doc);
      }
    }
    throw new Error('document not found');
  }

  async deleteProjectDocument(documentId: string): Promise<void> {
    for (const projectId of Object.keys(this.state.documents)) {
      const docs = this.state.documents[projectId];
      const index = docs.findIndex((d) => d.id === documentId);
      if (index >= 0) {
        docs.splice(index, 1);
        this.refreshProjectCounts(this.fakeProject(projectId));
        this.save();
        return;
      }
    }
    throw new Error('document not found');
  }

  async listSkills(): Promise<SkillList> {
    const skills = [...this.state.skills].sort((a, b) => a.name.localeCompare(b.name));
    return structuredClone({
      skills: skills.map(
        ({ body: _body, dir: _dir, tags: _g, version: _v, author: _a, ...summary }) => summary,
      ),
      needsTrust: [...this.state.skillNeedsTrust],
      warnings: [],
    });
  }

  async getSkill(name: string): Promise<SkillDetail> {
    const found = this.state.skills.find((s) => s.name === name);
    if (!found) throw new Error(`skill ${name} not found`);
    return structuredClone(found);
  }

  async saveSkill(name: string, content: string): Promise<SkillDetail> {
    const trimmed = name.trim();
    if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(trimmed) || trimmed.length > 64) {
      throw new Error('skill name must be kebab-case, max 64 characters');
    }
    const parsed = parseSkillMd(content);
    if (!parsed.ok) throw new Error(`invalid SKILL.md: ${parsed.error}`);
    if (parsed.skill.name !== trimmed)
      throw new Error('frontmatter name must match the skill name');
    const detail: SkillDetail = {
      name: trimmed,
      description: parsed.skill.description,
      source: 'user-sasmita',
      body: parsed.skill.body,
      dir: `~/.sasmita/skills/${trimmed}`,
      allowedTools: parsed.skill.allowedTools,
      tags: parsed.skill.tags,
      version: parsed.skill.version,
      disableModelInvocation: parsed.skill.disableModelInvocation,
      internal: false,
    };
    const index = this.state.skills.findIndex((s) => s.name === trimmed);
    if (index >= 0) this.state.skills[index] = detail;
    else this.state.skills.push(detail);
    this.save();
    return structuredClone(detail);
  }

  async deleteSkill(name: string): Promise<void> {
    const index = this.state.skills.findIndex((s) => s.name === name);
    if (index < 0) throw new Error(`skill ${name} not found`);
    this.state.skills.splice(index, 1);
    this.save();
  }

  async getSkillSettings(): Promise<SkillSettings> {
    return structuredClone(this.state.skillSettings);
  }

  async setSkillsIncludeGlobalAgents(include: boolean): Promise<void> {
    this.state.skillSettings.includeGlobalAgents = include;
    this.save();
  }

  async trustSkillRoot(root: string): Promise<void> {
    const cleaned = root.trim();
    if (!cleaned) throw new Error('skill root is required');
    this.state.skillNeedsTrust = this.state.skillNeedsTrust.filter((r) => r !== cleaned);
    if (!this.state.skillSettings.trustedRoots?.includes(cleaned)) {
      this.state.skillSettings.trustedRoots = [
        ...(this.state.skillSettings.trustedRoots ?? []),
        cleaned,
      ];
    }
    // A trusted external folder contributes its pack, mirroring the Go scan.
    if (cleaned === '/external/acme' && !this.state.skills.some((s) => s.name === 'acme-review')) {
      this.state.skills.push({
        name: 'acme-review',
        description: 'Audit eksternal dari folder tepercaya.',
        source: 'project-sasmita',
        body: '# Acme Review\n\nPeriksa dari folder tepercaya.',
        dir: '/external/acme/.sasmita/skills/acme-review',
        allowedTools: ['read_project_file'],
        disableModelInvocation: false,
        internal: false,
      });
    }
    this.save();
  }

  async untrustSkillRoot(root: string): Promise<void> {
    const cleaned = root.trim();
    this.state.skillSettings.trustedRoots = (this.state.skillSettings.trustedRoots ?? []).filter(
      (r) => r !== cleaned,
    );
    if (cleaned === '/external/acme') {
      this.state.skills = this.state.skills.filter((s) => s.name !== 'acme-review');
      if (!this.state.skillNeedsTrust.includes(cleaned)) this.state.skillNeedsTrust.push(cleaned);
    }
    this.save();
  }

  async pickAttachments(): Promise<Attachment[]> {
    const params = new URLSearchParams(location.search);
    // Seam 2 mirrors the Go import refusals without carrying any video bytes.
    if (params.get('videoFormat') === '1') throw new Error('video_unsupported');
    if (params.get('videoLarge') === '1') throw new Error('video_too_large');
    if (params.get('image') === '1') {
      this.state.mediaById[fakeImage.id] = fakeImage;
      this.save();
      return [fakeImage];
    }
    // Refusal seams for the plain-language audio errors (ticket #71).
    if (params.get('audio') === 'large') throw new Error('audio_too_large');
    if (params.get('audio') === 'bad') throw new Error('audio_unsupported');
    if (params.get('audio') === '1') {
      this.state.mediaById[fakeAudio.id] = fakeAudio;
      this.save();
      return [fakeAudio];
    }
    if (params.get('video') === '1') {
      this.state.mediaById[fakeVideo.id] = fakeVideo;
      this.save();
      return [fakeVideo];
    }
    return [
      {
        id: 'note.txt',
        kind: 'document',
        mime: 'text/plain',
        name: 'note.txt',
        size: 16,
        path: 'note.txt',
      },
    ];
  }

  async attachMedia(
    _conversationId: string,
    name: string,
    bytes: Uint8Array,
  ): Promise<Attachment[]> {
    if (bytes.byteLength > MAX_PASTE_BYTES) throw new Error('image_too_large');
    // Fake mode keeps only the opaque ID, the name and the tiny preview; the
    // pasted bytes are never written to localStorage or into the DOM.
    const id = `media-paste-${Date.now()}-${this.nextMedia++}`;
    const attachment: Attachment = {
      id,
      kind: 'image',
      mime: 'image/png',
      name: name || 'clipboard.png',
      size: bytes.byteLength,
      previewUrl: FAKE_PREVIEW,
    };
    this.state.mediaById[id] = attachment;
    this.save();
    return [attachment];
  }

  async compactConversation(conversationId: string): Promise<CompactionRecord> {
    const detail = this.state.details[conversationId];
    if (!detail) throw new Error(`conversation ${conversationId} not found`);
    const record: CompactionRecord = {
      id: `compact-${Date.now()}`,
      conversationId,
      runId: '',
      summary: 'ringkasan percakapan',
      estimatedTokens: detail.messages.length * 16,
    };
    const latest = [...this.state.runs]
      .reverse()
      .find((run) => run.conversationId === conversationId);
    if (latest) {
      record.runId = latest.runId;
      const snapshot = this.state.snapshots[latest.runId];
      if (snapshot) {
        snapshot.events.push({
          runId: latest.runId,
          seq: latestSeq(snapshot.events) + 1,
          type: 'context.compacted',
          timestamp: new Date().toISOString(),
          payload: { version: 1, compaction: record },
        });
      }
    }
    this.save();
    return record;
  }

  async exportConversation(conversationId: string): Promise<ConversationExport> {
    const conversation = this.state.conversations.find((item) => item.id === conversationId);
    if (!conversation) throw new Error(`conversation ${conversationId} not found`);
    const detail = this.state.details[conversationId];
    const messages = detail?.messages ?? [];
    const mediaCount = new Set(messages.flatMap((m) => (m.media ?? []).map((item) => item.id)))
      .size;
    const taskIds = this.state.generations
      .filter((task) => task.conversationId === conversationId)
      .map((task) => task.id);
    const artifactCount = this.state.reportExports.filter((item) =>
      taskIds.some((id) => item.artifactId.endsWith(id)),
    ).length;
    const record: ConversationExport = {
      conversationId,
      path: conversationId,
      markdownPath: `${conversationId}/conversation.md`,
      mediaCount,
      artifactCount,
    };
    this.state.conversationExports.push(record);
    this.save();
    return structuredClone(record);
  }

  async getRunSnapshot(runId: string): Promise<RunSnapshot> {
    const snapshot = this.state.snapshots[runId];
    if (!snapshot) throw new Error(`run ${runId} not found`);
    return structuredClone(snapshot);
  }

  async listPendingApprovals(conversationId: string): Promise<Approval[]> {
    return Object.values(this.state.approvals)
      .filter((stored) => stored.decision === null && stored.conversationId === conversationId)
      .map((stored) => structuredClone(stored.card));
  }

  async resolveApproval(
    approvalId: string,
    decision: ApprovalDecision,
    args: string,
    onEvent?: (event: RunEvent) => void,
  ): Promise<RunHandle | null> {
    const stored = this.state.approvals[approvalId];
    if (!stored) throw new Error(`approval ${approvalId} not found`);
    if (stored.decision !== null) return null;
    if (!args || args !== (stored.card.arguments ?? '')) {
      throw new Error('approval arguments changed');
    }
    stored.decision = decision;
    this.save();
    // #230: a card on an interrupted run auto-resumes as a NEW attempt whose
    // stream the caller follows. ACP without proven continuation (#232)
    // never resumes — the run stays interrupted.
    const original = this.state.runs.find((run) => run.runId === stored.runId);
    const snapshot = this.state.snapshots[stored.runId];
    const interrupted = original?.status === 'interrupted' || snapshot?.status === 'interrupted';
    const uncontinuableACP = isUncontinuableACP(original);
    if (onEvent && interrupted && !uncontinuableACP) {
      const resumedId = this.newRunId();
      this.state.runs.push({
        runId: resumedId,
        conversationId: stored.conversationId,
        status: 'running',
        answer: '',
        originalRunId: stored.runId,
        providerKind: original?.providerKind,
        continuable: original?.continuable,
      });
      this.save();
      await this.replay(resumedId, stored.conversationId, onEvent);
      return { runId: resumedId };
    }
    const wake = this.decisions.get(stored.runId);
    if (wake) {
      this.decisions.delete(stored.runId);
      wake(decision);
    }
    // The fake replays on the run's existing stream, like a live waiter.
    return null;
  }

  async getUIData(ref: string, limit: number): Promise<UIData> {
    if (!ref.startsWith('artifact://')) throw new Error('data reference is not an opaque artifact');
    const cap = limit > 0 && limit < 2000 ? limit : 2000;
    const all = uiDataFixture as UIData['rows'];
    const rows = all.slice(0, cap);
    return { ref, rows: structuredClone(rows), truncated: all.length > rows.length };
  }

  async saveUIState(runId: string, blockId: string, patch: Record<string, unknown>): Promise<void> {
    const snapshot = this.state.snapshots[runId];
    if (!snapshot) throw new Error(`run ${runId} not found`);
    snapshot.events.push({
      runId,
      seq: latestSeq(snapshot.events) + 1,
      type: 'ui.state',
      timestamp: new Date().toISOString(),
      payload: { version: 1, schemaVersion: 'sasmita.ui/v1', blockId, patch },
    });
    for (const detail of Object.values(this.state.details)) {
      for (const message of detail.messages) {
        if (message.runId !== runId) continue;
        for (const block of message.blocks ?? []) {
          if (block.blockId === blockId && block.spec) {
            block.spec.state = { ...(block.spec.state ?? {}), ...patch };
          }
        }
      }
    }
    this.save();
  }

  async listRuns(conversationId: string): Promise<RunRecord[]> {
    let changed = false;
    for (const run of this.state.runs) {
      // A run waiting on an approval is paused, not stale; a reload must keep
      // its badge instead of turning it into an interrupted run.
      if (
        run.conversationId !== conversationId ||
        !isActiveStatus(run.status) ||
        run.status === 'awaiting_approval'
      )
        continue;
      run.status = 'interrupted';
      const snapshot = this.state.snapshots[run.runId];
      if (snapshot) {
        snapshot.status = 'interrupted';
        snapshot.events.push({
          runId: run.runId,
          seq: latestSeq(snapshot.events) + 1,
          type: 'run.interrupted',
          timestamp: new Date().toISOString(),
          payload: { version: 1, status: 'interrupted' },
        });
      }
      changed = true;
    }
    if (changed) this.save();
    return this.state.runs
      .filter((run) => run.conversationId === conversationId)
      .map((run) => structuredClone(run));
  }

  async cancelRun(runId: string): Promise<void> {
    const controller = this.controllers.get(runId);
    if (controller) controller.cancelled = true;
    const snapshot = this.state.snapshots[runId];
    const record = this.state.runs.find((run) => run.runId === runId);
    if (!snapshot || !record || snapshot.status === 'cancelled') return;
    const event: RunEvent = {
      runId,
      seq: latestSeq(snapshot.events) + 1,
      type: 'run.cancelled',
      timestamp: new Date().toISOString(),
      payload: { version: 1, message: 'run cancelled' },
    };
    snapshot.events.push(event);
    snapshot.status = 'cancelled';
    record.status = 'cancelled';
    this.controllers.delete(runId);
    this.save();
    this.listeners.get(runId)?.(event);
  }

  async startRun(req: StartRunRequest, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const runId = this.newRunId();
    const detail = this.state.details[req.conversationId];
    if (!detail) throw new Error(`conversation ${req.conversationId} not found`);

    // Test seam: the Playwright suite reads the last skillIds through this
    // key to prove the chips travelled with the run (#180).
    try {
      localStorage.setItem('sasmita.fake.lastSkills', JSON.stringify(req.skillIds ?? []));
    } catch {
      // Storage failures must never break a run.
    }
    const mediaIds = [...(req.mediaIds ?? [])];
    const media = mediaIds
      .map((id) => this.state.mediaById[id])
      .filter((a): a is Attachment => !!a);
    fakeSendGate(req, media); // before any run or message is stored
    detail.messages = [
      ...detail.messages,
      {
        id: `msg-user-${runId}`,
        conversationId: req.conversationId,
        role: 'user',
        text: req.text,
        media: media.length > 0 ? media : undefined,
        createdAt: new Date().toISOString(),
      },
    ];
    this.state.runs.push({
      runId,
      conversationId: req.conversationId,
      status: 'running',
      answer: '',
    });
    this.state.attachmentsByRun[runId] = [...(req.attachments ?? [])];
    this.state.mediaIdsByRun[runId] = mediaIds;
    this.autoTitle(req.conversationId, req.text);
    this.save();
    // The shell's StartRun stays pending until a terminal event, so the run id
    // is only observable through the events it streams.
    await this.replay(runId, req.conversationId, onEvent);
    return { runId };
  }

  // Mirrors the Go auto-title seam (ticket #138): the first turn replaces a
  // localized placeholder title with one derived from the user's message.
  private autoTitle(conversationId: string, text: string): void {
    const detail = this.state.details[conversationId];
    if (!detail) return;
    if (!isPlaceholderTitle(detail.conversation.title)) return;
    const clean = text.replace(/\s+/g, ' ').trim();
    if (!clean) return;
    // Same rule as domain.DeriveConversationTitle: cut at 60 runes on a word
    // boundary, then mark the cut with an ellipsis.
    const chars = [...clean];
    let derived = clean;
    if (chars.length > 60) {
      let cut = 60;
      while (cut > 0 && chars[cut] !== ' ') cut--;
      if (cut === 0) cut = 60;
      derived = `${chars.slice(0, cut).join('').trim()}…`;
    }
    const now = new Date().toISOString();
    const update = (c: Conversation): Conversation => ({ ...c, title: derived, updatedAt: now });
    this.state.conversations = this.state.conversations.map((c) =>
      c.id === conversationId ? update(c) : c,
    );
    this.state.details[conversationId] = { ...detail, conversation: update(detail.conversation) };
  }

  async resumeRun(runId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const original = this.state.runs.find((run) => run.runId === runId);
    if (!original || original.status !== 'interrupted') {
      throw new Error(`run ${runId} cannot be continued`);
    }
    // #232: an ACP run without proven continuation (continuable affirmatively
    // true) is never resumed — fail closed for legacy records too.
    if (isUncontinuableACP(original)) {
      throw new Error(`run ${runId} cannot be continued`);
    }
    const resumedId = this.newRunId();
    this.state.runs.push({
      runId: resumedId,
      conversationId: original.conversationId,
      status: 'running',
      answer: '',
      originalRunId: runId,
    });
    this.save();
    await this.replay(resumedId, original.conversationId, onEvent);
    return { runId: resumedId };
  }

  async startGeneration(req: StartGenerationRequest): Promise<GenerationTask> {
    const now = new Date().toISOString();
    let outline = (req.outline ?? [])
      .map((item, i) => ({
        id: item.id || `o${i + 1}`,
        title: (item.title ?? '').trim(),
        requirements: item.requirements ?? '',
      }))
      .filter((item) => item.title !== '');
    if (outline.length === 0) {
      const prompt = (req.prompt ?? '').trim();
      // Mirrors the Go seam: an empty outline is planned from the prompt, and
      // a report with neither outline nor prompt is rejected with the same
      // stable error text the Go service returns.
      if (!prompt) throw new Error('generation task needs an outline');
      outline = outlineFromPrompt(prompt);
    }
    const task: GenerationTask = {
      id: `gen-${Date.now()}`,
      conversationId: req.conversationId,
      projectId: req.projectId,
      title: req.title || 'Report',
      modelRef: req.modelRef ?? '',
      providerId: req.providerId,
      status: 'awaiting_outline',
      outline,
      outlineApproved: false,
      sections: outline.map((item, i) => ({
        id: `gen-s${i + 1}`,
        taskId: `gen-${Date.now()}`,
        outlineId: item.id,
        position: i + 1,
        title: item.title,
        requirements: item.requirements ?? '',
        state: 'queued',
        content: '',
        version: 1,
      })),
      budgetTokens: Math.max(1, Math.min(req.budgetTokens || 32_000, 128_000)),
      usedTokens: 0,
      createdAt: now,
      updatedAt: now,
    };
    // Keep task IDs consistent between the task and its sections.
    for (const section of task.sections) section.taskId = task.id;
    this.state.generations.push(task);
    this.save();
    return structuredClone(task);
  }

  async approveOutline(taskId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    if (task.status !== 'awaiting_outline') throw new Error(`task ${taskId} cannot be approved`);
    task.outlineApproved = true;
    task.status = 'drafting';
    return this.draftSections(task, onEvent);
  }

  async pauseGeneration(taskId: string): Promise<void> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    if (task.status !== 'drafting') throw new Error(`task ${taskId} cannot be paused`);
    if (task.currentRunId) await this.cancelRun(task.currentRunId);
    task.status = 'paused';
    for (const section of task.sections) {
      if (section.state === 'drafting') section.state = 'queued';
    }
    this.save();
  }

  async resumeGeneration(taskId: string, onEvent: (event: RunEvent) => void): Promise<RunHandle> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    if (task.status !== 'paused' && task.status !== 'failed') {
      throw new Error(`task ${taskId} cannot be resumed`);
    }
    if (!task.outlineApproved) {
      throw new Error(`task ${taskId} has no approved outline`);
    }
    for (const section of task.sections) {
      if (section.state === 'drafting') section.state = 'queued';
    }
    task.status = 'drafting';
    return this.draftSections(task, onEvent);
  }

  async cancelGeneration(taskId: string): Promise<void> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    if (task.status === 'completed' || task.status === 'cancelled') {
      throw new Error(`task ${taskId} cannot be cancelled`);
    }
    if (task.currentRunId) await this.cancelRun(task.currentRunId);
    // Cancel uses the same section durability boundary as the Go service: an
    // in-flight draft returns to queued instead of staying "drafting" forever.
    for (const section of task.sections) {
      if (section.state === 'drafting') section.state = 'queued';
    }
    task.status = 'cancelled';
    this.save();
  }

  async getGenerationTask(taskId: string): Promise<GenerationTask> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    return structuredClone(task);
  }

  async listGenerationTasks(conversationId: string): Promise<GenerationTask[]> {
    return this.state.generations
      .filter((task) => task.conversationId === conversationId)
      .map((task) => structuredClone(task));
  }

  async listAllGenerationTasks(): Promise<GenerationTask[]> {
    return sortReportsNewest(this.state.generations).map((task) => structuredClone(task));
  }

  async deleteGenerationTask(taskId: string): Promise<void> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    if (task.currentRunId) {
      try {
        await this.cancelRun(task.currentRunId);
      } catch {
        // A run that already settled needs no stop; the task still deletes.
      }
    }
    this.state.reportExports = this.state.reportExports.filter(
      (item) => item.artifactId !== `export-${taskId}`,
    );
    this.state.generations = this.state.generations.filter((item) => item.id !== taskId);
    this.save();
  }

  async extendBudget(taskId: string, additionalTokens: number): Promise<GenerationTask> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    // Same guards as the Go seam: only a paused or failed task can grow, and
    // the increment must be a positive number.
    if (task.status !== 'paused' && task.status !== 'failed')
      throw new Error('illegal run transition');
    if (!Number.isFinite(additionalTokens) || additionalTokens <= 0)
      throw new Error('invalid argument');
    task.budgetTokens = Math.min(task.budgetTokens + Math.floor(additionalTokens), 128_000);
    task.updatedAt = new Date().toISOString();
    this.save();
    return structuredClone(task);
  }

  async getDataUsage(): Promise<DataUsage> {
    return structuredClone(this.state.data.usage);
  }

  async getBugReport(): Promise<BugReport> {
    const usage = this.state.data.usage;
    return {
      appVersion: '0.1.0',
      schemaVersion: FAKE_SCHEMA_VERSION,
      os: 'fake-os',
      arch: 'fake-arch',
      historyBytes: usage.historyBytes,
      artifactsBytes: usage.artifactsBytes,
      mediaBytes: usage.mediaBytes,
      totalBytes: usage.totalBytes,
      counts: {
        conversations: this.state.conversations.length,
        approvals: Object.keys(this.state.approvals).length,
        artifacts: 1,
        media: Object.keys(this.state.mediaById).length,
      },
      usage: { models: [], days: [] },
    };
  }

  async openExternalURL(url: string): Promise<void> {
    this.lastExternalURL = url;
  }

  async backupData(): Promise<BackupResult> {
    const counts: DataCounts = {
      conversations: this.state.conversations.length,
      approvals: Object.keys(this.state.approvals).length,
      artifacts: 1,
      media: Object.keys(this.state.mediaById).length,
    };
    const result: BackupResult = {
      path: `sasmita-backup-${new Date().toISOString().slice(0, 10)}.tar.gz`,
      bytes: this.state.data.usage.totalBytes,
      schemaVersion: FAKE_SCHEMA_VERSION,
      counts,
    };
    this.state.data.lastBackup = result;
    this.save();
    return structuredClone(result);
  }

  async restoreData(): Promise<RestoreResult> {
    // The corrupt fixture exercises the plain refusal in seam 2 as well.
    if (new URLSearchParams(location.search).get('corrupt') === '1') {
      throw new Error('backup file is damaged or not a Sasmita backup');
    }
    const last = this.state.data.lastBackup;
    const counts: DataCounts = last
      ? structuredClone(last.counts)
      : { conversations: 0, approvals: 0, artifacts: 0, media: 0 };
    const result: RestoreResult = {
      path: last?.path ?? '',
      schemaVersion: last?.schemaVersion ?? FAKE_SCHEMA_VERSION,
      counts,
      reload: false,
    };
    this.state.data.lastRestore = result;
    this.save();
    return result;
  }

  private editableSection(taskId: string, sectionId: string): ReportSection {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    const section = task.sections.find((item) => item.id === sectionId);
    if (!section) throw new Error(`generation section ${sectionId} not found`);
    if (section.state !== 'done' && section.state !== 'approved') {
      throw new Error(`section ${sectionId} is not finished`);
    }
    return section;
  }

  /** Mirrors the Go revision guard (#276): a write whose revision is no longer
   *  current is rejected with the same stable conflict message the service
   *  returns, so the UI shows the conflict and reloads the newest content. */
  private checkSectionRevision(section: ReportSection, revision: number): void {
    if ((section.revision ?? 0) !== revision) {
      throw new Error('section version conflict');
    }
  }

  /** Version history is append-only: earlier bytes, including the approved
   *  version, are never changed by a later edit. */
  private appendSectionVersion(section: ReportSection, content: string): void {
    const versions = section.versions ?? [];
    if (versions.length === 0) {
      versions.push({ number: 1, content: section.content, createdAt: new Date().toISOString() });
    }
    versions.push({ number: versions.length + 1, content, createdAt: new Date().toISOString() });
    section.versions = versions;
    section.content = content;
    section.version = versions.length;
    section.revision = (section.revision ?? 0) + 1;
    section.state = 'done';
  }

  async approveSection(taskId: string, sectionId: string, revision: number): Promise<void> {
    const section = this.editableSection(taskId, sectionId);
    this.checkSectionRevision(section, revision);
    if (!section.versions || section.versions.length === 0) {
      section.versions = [
        {
          number: section.version || 1,
          content: section.content,
          createdAt: new Date().toISOString(),
        },
      ];
    }
    section.versions[section.versions.length - 1].approved = true;
    section.state = 'approved';
    section.revision = (section.revision ?? 0) + 1;
    this.save();
  }

  async regenerateSection(taskId: string, sectionId: string, revision: number): Promise<void> {
    const section = this.editableSection(taskId, sectionId);
    this.checkSectionRevision(section, revision);
    this.appendSectionVersion(
      section,
      `Bagian ${section.position}: ${section.title} (ditulis ulang).`,
    );
    this.save();
  }

  async rewriteSelection(
    taskId: string,
    sectionId: string,
    old: string,
    next: string,
    revision: number,
  ): Promise<void> {
    const section = this.editableSection(taskId, sectionId);
    this.checkSectionRevision(section, revision);
    if (!old || section.content.split(old).length - 1 !== 1) {
      // Same stable text as the Go artifact edit gate, so seam-2 copy matches.
      throw new Error('old text not found; include a longer unique context');
    }
    this.appendSectionVersion(section, section.content.replace(old, next));
    this.save();
  }

  async continueSection(
    taskId: string,
    sectionId: string,
    instruction: string,
    revision: number,
  ): Promise<void> {
    const section = this.editableSection(taskId, sectionId);
    this.checkSectionRevision(section, revision);
    // Same blank-line join as the Go service: two paragraphs, never one
    // fused run-on line.
    const tail = instruction.trim() ? `Lanjutan: ${instruction.trim()}.` : 'Lanjutan bagian ini.';
    this.appendSectionVersion(section, `${section.content}\n\n${tail}`);
    this.save();
  }

  async exportReport(taskId: string): Promise<ReportExport> {
    const task = this.state.generations.find((item) => item.id === taskId);
    if (!task) throw new Error(`generation task ${taskId} not found`);
    const artifactId = `export-${taskId}`;
    const version =
      this.state.reportExports.filter((item) => item.artifactId === artifactId).length + 1;
    const record: ReportExport = {
      artifactId,
      ref: `artifact://${artifactId}`,
      uri: `artifact://${artifactId}/`,
      version,
      sha256: `fake-${version}`,
    };
    this.state.reportExports.push(record);
    this.save();
    return structuredClone(record);
  }

  private reportStepMs(): number {
    const raw = Number(new URLSearchParams(location.search).get('reportstep'));
    return raw > 0 ? raw : 300;
  }

  private emitReportEvent(
    runId: string,
    snapshot: RunSnapshot,
    event: RunEvent,
    onEvent: (event: RunEvent) => void,
  ): void {
    snapshot.events.push(event);
    onEvent(event);
  }

  /** Drafts each remaining section, committing it before moving to the next. */
  private async draftSections(
    task: GenerationTask,
    onEvent: (event: RunEvent) => void,
  ): Promise<RunHandle> {
    const runId = this.newRunId();
    const snapshot: RunSnapshot = {
      runId,
      conversationId: task.conversationId,
      status: 'running',
      answer: '',
      events: [],
    };
    this.state.snapshots[runId] = snapshot;
    this.state.runs.push({
      runId,
      conversationId: task.conversationId,
      status: 'running',
      answer: '',
    });
    task.currentRunId = runId;
    task.status = 'drafting';
    this.save();
    const controller = { cancelled: false };
    this.controllers.set(runId, controller);
    this.listeners.set(runId, onEvent);
    void (async () => {
      for (const section of task.sections) {
        if (controller.cancelled || task.status === 'cancelled' || task.status === 'paused') break;
        // Mirrors the Go budget gate: a task that reached its budget pauses
        // with an exhausted budget event instead of drafting another section.
        if (task.usedTokens >= task.budgetTokens) {
          for (const pending of task.sections) {
            if (pending.state === 'drafting') pending.state = 'queued';
          }
          task.status = 'paused';
          this.save();
          this.emitReportEvent(
            runId,
            snapshot,
            {
              runId,
              seq: latestSeq(snapshot.events) + 1,
              type: 'generation.budget',
              timestamp: new Date().toISOString(),
              payload: {
                version: 1,
                taskId: task.id,
                budgetTokens: task.budgetTokens,
                usedTokens: task.usedTokens,
                estimated: true,
                exhausted: true,
              },
            },
            onEvent,
          );
          snapshot.status = 'completed';
          const budgetRecord = this.state.runs.find((item) => item.runId === runId);
          if (budgetRecord) budgetRecord.status = snapshot.status;
          this.emitReportEvent(
            runId,
            snapshot,
            {
              runId,
              seq: latestSeq(snapshot.events) + 1,
              type: 'run.completed',
              timestamp: new Date().toISOString(),
              payload: { version: 1, status: 'completed' },
            },
            onEvent,
          );
          this.controllers.delete(runId);
          this.listeners.delete(runId);
          this.save();
          return;
        }
        if (section.state === 'done' || section.state === 'approved') continue;
        section.state = 'drafting';
        this.save();
        this.emitReportEvent(
          runId,
          snapshot,
          {
            runId,
            seq: latestSeq(snapshot.events) + 1,
            type: 'generation.section',
            timestamp: new Date().toISOString(),
            payload: {
              version: 1,
              taskId: task.id,
              runId,
              sectionId: section.id,
              position: section.position,
              title: section.title,
              state: 'drafting',
            },
          },
          onEvent,
        );
        await new Promise((resolve) => setTimeout(resolve, this.reportStepMs()));
        if (controller.cancelled) break;
        section.state = 'done';
        section.content = `**${section.title}** memuat ringkasan *singkat* bagian ${section.position}.\n\n- poin pertama\n- poin kedua`;
        section.artifactId = `report-${task.id}-s${section.position}`;
        task.usedTokens += 100;
        task.continuitySummary = 'compaction summary\nplan:\n- (none)';
        task.references = [
          ...(task.references ?? []),
          `${section.position}. ${section.title} (${section.artifactId})`,
        ];
        task.artifactIds = [...(task.artifactIds ?? []), section.artifactId];
        this.save();
        this.emitReportEvent(
          runId,
          snapshot,
          {
            runId,
            seq: latestSeq(snapshot.events) + 1,
            type: 'generation.section',
            timestamp: new Date().toISOString(),
            payload: {
              version: 1,
              taskId: task.id,
              runId,
              sectionId: section.id,
              position: section.position,
              title: section.title,
              state: 'done',
              content: section.content,
              artifactId: section.artifactId,
            },
          },
          onEvent,
        );
        this.emitReportEvent(
          runId,
          snapshot,
          {
            runId,
            seq: latestSeq(snapshot.events) + 1,
            type: 'generation.budget',
            timestamp: new Date().toISOString(),
            payload: {
              version: 1,
              taskId: task.id,
              budgetTokens: task.budgetTokens,
              usedTokens: task.usedTokens,
              estimated: true,
            },
          },
          onEvent,
        );
        await new Promise((resolve) => setTimeout(resolve, this.reportStepMs()));
      }
      if (!controller.cancelled) {
        // A stale loop must never overwrite a settle that landed while it was
        // in flight: only a still-drafting task completes here. A paused or
        // cancelled task keeps its state and its run settles as cancelled.
        if (task.status !== 'drafting') {
          snapshot.status = 'cancelled';
          const settled = this.state.runs.find((item) => item.runId === runId);
          if (settled) settled.status = snapshot.status;
          this.emitReportEvent(
            runId,
            snapshot,
            {
              runId,
              seq: latestSeq(snapshot.events) + 1,
              type: 'run.cancelled',
              timestamp: new Date().toISOString(),
              payload: { version: 1, message: task.status },
            },
            onEvent,
          );
          this.controllers.delete(runId);
          this.listeners.delete(runId);
          this.save();
          return;
        }
        task.status = 'completed';
        snapshot.status = task.status;
        const record = this.state.runs.find((item) => item.runId === runId);
        if (record) record.status = snapshot.status;
        this.emitReportEvent(
          runId,
          snapshot,
          {
            runId,
            seq: latestSeq(snapshot.events) + 1,
            type: 'run.completed',
            timestamp: new Date().toISOString(),
            payload: { version: 1, status: 'completed' },
          },
          onEvent,
        );
        this.controllers.delete(runId);
        this.listeners.delete(runId);
        this.save();
      }
    })();
    return { runId };
  }

  private replay(
    runId: string,
    conversationId: string,
    onEvent: (event: RunEvent) => void,
  ): Promise<void> {
    const detail = this.state.details[conversationId];
    const snapshot: RunSnapshot = {
      runId,
      conversationId,
      status: 'running',
      answer: '',
      events: [],
    };
    this.state.snapshots[runId] = snapshot;
    const controller = { cancelled: false };
    this.controllers.set(runId, controller);
    this.listeners.set(runId, onEvent);
    let answer = '';
    let reasoning = '';
    const blocks: UIBlock[] = [];

    const params = new URLSearchParams(location.search);
    const stream = (
      params.get('websearch') === 'approval'
        ? webSearchApprovalReplay
        : params.get('websearch') === '1'
          ? webSearchReplay
          : params.get('reasoning') === '1'
            ? reasoningReplay
            : params.get('markdown') === '1'
              ? markdownReplay
              : params.get('visualfail') === '1'
                ? visualFailReplay
                : params.get('revision') === '1'
                  ? artifactReviseReplay
                  : params.get('visual') === '1'
                    ? visualReplay
                    : params.get('approval') === '1'
                      ? approvalReplay
                      : params.get('acp') === 'approval'
                        ? acpApprovalReplay
                        : params.get('query') === '1'
                          ? queryReplay
                          : params.get('tools') === '1'
                            ? toolReplay
                            : params.get('ui') === 'fallback'
                              ? uiFallbackReplay
                              : params.get('ui') === 'actions'
                                ? this.state.details[conversationId]?.messages.some(
                                    (message) => message.role === 'assistant',
                                  )
                                  ? replay
                                  : uiActionsReplay
                                : params.get('ui') === 'concepts'
                                  ? readingConceptsReplay
                                  : params.get('ui') === 'map'
                                    ? uiMapReplay
                                    : params.get('ui') === 'quotecheck'
                                      ? uiQuoteCheckReplay
                                      : params.get('ui') === 'openui-line'
                                        ? openUILineReplay
                                        : params.get('ui') === 'openui'
                                          ? openUIStreamReplay
                                          : params.get('ui') === 'openui-invalid'
                                            ? openUIInvalidReplay
                                            : params.get('ui') === 'break'
                                              ? uiBreakReplay
                                              : params.get('ui') === 'narrative'
                                                ? uiNarrativeReplay
                                                : params.get('ui') === 'stacked'
                                                  ? uiStackedReplay
                                                  : params.get('ui') === '1'
                                                    ? uiReplay
                                                    : replay
    ) as RunEvent[];
    return (async () => {
      for (const recorded of stream) {
        if (controller.cancelled) break;
        let event: RunEvent = {
          ...recorded,
          runId,
          payload: structuredClone(recorded.payload),
        };
        let waitForDecision = false;
        if (event.type === 'tool.approval_required') {
          const approvalId = (event.payload as { approvalId: string }).approvalId;
          const alreadyDecided = Object.values(this.state.approvals).some(
            (stored) => stored.runId === runId && stored.decision !== null,
          );
          if (!alreadyDecided) {
            this.state.approvals[approvalId] = {
              runId,
              conversationId,
              decision: null,
              card: event.payload as Approval,
            };
            const record = this.state.runs.find((run) => run.runId === runId);
            if (record) record.status = 'awaiting_approval';
            snapshot.status = 'awaiting_approval';
            this.save();
            waitForDecision = true;
          }
        }
        if (event.type === 'tool.executed' && this.state.approvals) {
          const denied = Object.values(this.state.approvals).some(
            (stored) => stored.runId === runId && stored.decision === 'deny',
          );
          if (denied) {
            event = {
              ...event,
              type: 'tool.denied',
              payload: {
                ...(event.payload as object),
                executed: false,
                status: 'denied',
                error: 'not approved',
              },
            };
          }
        }
        if (event.type === 'model.text_delta') {
          answer += (event.payload as { text: string }).text;
          snapshot.answer = answer;
        }
        if (event.type === 'model.reasoning_delta') {
          // Display-only, mirroring the Go read model: never part of the answer.
          reasoning += (event.payload as { text: string }).text;
        }
        if (event.type === 'ui.block') {
          const block = parseUIBlock(event.payload);
          if (block) blocks.push(block);
        }
        snapshot.events.push(event);
        if (
          event.type === 'run.completed' ||
          event.type === 'run.failed' ||
          event.type === 'run.cancelled'
        ) {
          snapshot.status =
            event.type === 'run.completed'
              ? 'completed'
              : event.type === 'run.failed'
                ? 'failed'
                : 'cancelled';
          // Persist the assistant answer before delivering the terminal event,
          // so a refresh triggered by it sees the final message.
          detail.messages = [
            ...detail.messages,
            {
              id: `msg-assistant-${runId}`,
              conversationId,
              role: 'assistant',
              text: answer,
              reasoning: reasoning || undefined,
              runId,
              blocks: blocks.length > 0 ? structuredClone(blocks) : undefined,
              createdAt: new Date().toISOString(),
              // Usage belongs to the answer, so a reopened conversation still
              // shows the same figures on hover (same data as the Go read path).
              usage: usageFromEvents(snapshot.events) ?? undefined,
            },
          ];
          const record = this.state.runs.find((run) => run.runId === runId);
          if (record) {
            record.status = snapshot.status;
            record.answer = answer;
          }
          this.controllers.delete(runId);
          this.save();
        }
        const stepParam = Number(params.get('step'));
        const stepMs = stepParam > 0 ? stepParam : params.get('slow') === '1' ? 220 : 16;
        await new Promise((resolve) => setTimeout(resolve, stepMs));
        if (!controller.cancelled) onEvent(event);
        if (waitForDecision && !controller.cancelled) {
          await new Promise<ApprovalDecision>((resolve) => this.decisions.set(runId, resolve));
        }
      }
      this.listeners.delete(runId);
    })();
  }
}

export function createIPC(): IPC {
  const params = new URLSearchParams(location.search);
  if (params.get('fake') === '1') return new FakeIPC();
  if (isMyGo()) return new MyGoIPC();
  // Dev fallback when opened in a plain browser without the shell bridge.
  return new FakeIPC();
}
