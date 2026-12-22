import type { UsageData } from './usage';

export type Role = 'system' | 'user' | 'assistant';

export type ShellView =
  | 'chat'
  | 'baca'
  | 'search'
  | 'projects'
  | 'artifacts'
  | 'report'
  | 'settings';

/** Long-form report vocabulary (TAD §12, ticket #86). */
export type SectionState = 'queued' | 'drafting' | 'done' | 'approved';

export type GenerationStatus =
  | 'awaiting_outline'
  | 'drafting'
  | 'paused'
  | 'completed'
  | 'cancelled'
  | 'failed';

export interface OutlineItem {
  id: string;
  title: string;
  requirements?: string;
}

/** One immutable saved version of a section (TAD §12, ticket #87). */
export interface ReportSectionVersion {
  number: number;
  content: string;
  approved?: boolean;
  createdAt?: string;
}

export interface ReportSection {
  id: string;
  taskId: string;
  outlineId: string;
  position: number;
  title: string;
  requirements: string;
  state: SectionState;
  content: string;
  artifactId?: string;
  version: number;
  /** Section concurrency counter (#276): edits/approvals echo the revision
   *  they read; a stale revision is rejected with a conflict. */
  revision?: number;
  /** Present in fake mode so tests can inspect the immutable version history. */
  versions?: ReportSectionVersion[];
}

export interface GenerationTask {
  id: string;
  conversationId: string;
  projectId?: string;
  title: string;
  modelRef: string;
  providerId?: string;
  status: GenerationStatus;
  outline: OutlineItem[];
  outlineApproved: boolean;
  sections: ReportSection[];
  budgetTokens: number;
  usedTokens: number;
  continuitySummary?: string;
  references?: string[];
  artifactIds?: string[];
  currentRunId?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface StartGenerationRequest {
  conversationId: string;
  projectId?: string;
  title: string;
  prompt?: string;
  outline: OutlineItem[];
  budgetTokens: number;
  modelRef?: string;
  modeId?: string;
  providerId?: string;
}

export interface ReportExport {
  artifactId: string;
  ref: string;
  uri: string;
  version: number;
  sha256?: string;
}

/** Result of exporting a conversation to a folder chosen in the shell. */
export interface ConversationExport {
  conversationId: string;
  path: string;
  markdownPath: string;
  mediaCount: number;
  artifactCount: number;
}

export interface Conversation {
  id: string;
  projectId: string;
  title: string;
  activeModeId: string;
  createdAt: string;
  updatedAt: string;
}

/** Tier 1 UI block (GLOSSARY): declarative spec rendered by Sasmita components. */
export interface UIComponent {
  id: string;
  type:
    | 'chart'
    | 'table'
    | 'mermaid'
    | 'kpi'
    | 'math'
    | 'slider'
    | 'tabs'
    | 'toggle'
    | 'callout'
    | 'evidence_strip'
    | 'timeline'
    | 'follow_ups'
    | 'guided_form'
    | 'map'
    | 'quote_check';
  tone?: 'info' | 'warning' | 'critical' | string;
  label?: string;
  bind?: string;
  dataRef?: string;
  options?: string[];
  min?: number;
  max?: number;
  step?: number;
  source?: string;
  values?: Record<string, unknown>[];
  series?: number;
  rows?: number;
  columns?: number;
}

export interface UIProvenance {
  source?: string;
  sheet?: string;
  sql?: string;
  rowCount?: number;
}

export interface ProvenanceSelection {
  kind: 'kpi' | 'chart' | 'table';
  key: string;
  label: string;
  value: string;
}

export interface UIBlockSpec {
  schemaVersion: string;
  blockId: string;
  kind?: string;
  title?: string;
  summary: string;
  layout?: { mode?: string; columns?: number };
  state?: Record<string, unknown>;
  data?: Record<string, { source?: string; encoding?: string; sha256?: string }>;
  components: UIComponent[];
  provenance?: UIProvenance;
}

export interface UIBlock {
  blockId: string;
  spec: UIBlockSpec | null;
  reason: string;
}

export interface UIData {
  ref: string;
  rows: Record<string, unknown>[];
  truncated: boolean;
}

/**
 * Bounded byte payload for a pasted or dropped image. Data is base64 so it
 * crosses the JSON IPC bridge safely; the Go side writes it to a temp file
 * and imports through the same media store path as the native picker.
 */
export interface PasteMediaRequest {
  conversationId: string;
  name: string;
  data: string;
}

/** Typed attach result: an opaque media ID for media, a path for documents. */
export interface Attachment {
  id: string;
  kind: 'image' | 'audio' | 'video' | 'document';
  mime: string;
  name: string;
  size: number;
  width?: number;
  height?: number;
  /** Container-reported duration in seconds, for audio and video. */
  durationSeconds?: number;
  /** App-owned read-only media route; never full-size base64. */
  previewUrl?: string;
  path?: string;
}

export interface Message {
  id: string;
  conversationId: string;
  role: Role;
  text: string;
  /** Display-only Reasoning Trace for this turn (ticket #146). */
  reasoning?: string;
  blocks?: UIBlock[];
  /** Image descriptors derived from canonical image parts (ticket #66). */
  media?: Attachment[];
  createdAt: string;
  /** Run that produced an assistant answer; used to attach search sources. */
  runId?: string;
  /** Attached when the answer's run recorded usage; absent otherwise. */
  usage?: UsageData;
  /** This intermediate Turn's tool calls/results, in order (#233). */
  tools?: ToolPart[];
}

/** One tool_use/tool_result block of an intermediate Turn (#233). */
export interface ToolPart {
  kind: 'tool_use' | 'tool_result' | string;
  callId?: string;
  name?: string;
  input?: unknown;
  content?: string;
}

export interface ConversationDetail {
  conversation: Conversation;
  messages: Message[];
}

export interface Project {
  id: string;
  name: string;
  rootUri: string;
  /** Optional brief the model receives as context (ticket #177). */
  instructions: string;
  /** Card counts for the workspace view (ticket #178). */
  conversationCount: number;
  documentCount: number;
  createdAt: string;
  updatedAt: string;
}

/** One reference document of a project: metadata only, never content. */
export interface ProjectDocument {
  id: string;
  projectId: string;
  relPath: string;
  format: string;
  title: string;
  sizeBytes: number;
  /** indexed | no_text_layer | skipped | error */
  status: string;
  errorMessage?: string;
  partCount: number;
  indexedAt: string;
  updatedAt: string;
}

export interface SearchResult {
  conversationId: string;
  title: string;
  projectId: string;
  snippet: string;
}

export interface StartRunRequest {
  conversationId: string;
  text: string;
  modelRef: string;
  modeId: string;
  providerId?: string;
  attachments?: string[];
  mediaIds?: string[];
  /** Explicitly activated custom skills for this turn (the "/" picker and chips). */
  skillIds?: string[];
}

/** One row of the custom-skill catalog: Tier 1 metadata only, never the body. */
export interface SkillSummary {
  name: string;
  description: string;
  source: string;
  /** Declared tools hint (UI warning only); rides along so the drawer needs no per-skill detail fetches. */
  allowedTools?: string[];
  disableModelInvocation: boolean;
  internal: boolean;
}

/** One full skill pack for the drawer: metadata plus the SKILL.md body. */
export interface SkillDetail extends SkillSummary {
  body: string;
  dir: string;
  allowedTools?: string[];
  tags?: string[];
  version?: string;
  author?: string;
}

/** Scan outcome: visible skills plus roots awaiting trust and load warnings. */
export interface SkillList {
  skills: SkillSummary[];
  needsTrust?: string[];
  warnings?: string[];
}

/** Source switch and trust gate. */
export interface SkillSettings {
  includeGlobalAgents: boolean;
  trustedRoots?: string[];
}

// Mirrors domain.RunEvent in internal/domain/events.go. Tags are fixed by TAD §14.2.
export interface RunEvent {
  runId: string;
  seq: number;
  type: string;
  timestamp: string;
  payload: unknown;
}

export interface RunSnapshot {
  runId: string;
  /** The conversation this run belongs to; restore routes by it, not `selectedId`. */
  conversationId?: string;
  status: string;
  answer: string;
  events: RunEvent[];
  providerKind?: string;
  continuable?: boolean;
}

export interface RunHandle {
  runId: string;
}

/** Derived prefix reset record; canonical history is untouched. */
export interface CompactionRecord {
  id: string;
  conversationId: string;
  runId: string;
  summary: string;
  estimatedTokens: number;
}

/** One visible step in the activity timeline (ticket #22). */
export interface SearchSource {
  n: number;
  title: string;
  url: string;
  excerpt?: string;
  published?: string;
  provider?: string;
}

export interface ToolStep {
  callId: string;
  name: string;
  phase: 'proposed' | 'executed' | 'artifact' | 'failed' | 'denied';
  risk?: string;
  /** Exact tool arguments as JSON; query_table's SQL is read from here. */
  input?: string;
  output?: string;
  summary?: string;
  artifactRef?: string;
  egress?: string;
  provider?: string;
  resultCount?: number;
  at: string;
}

/** One pending approval, sent as plain words from the policy engine. */
export interface Approval {
  approvalId: string;
  runId: string;
  callId: string;
  toolId: string;
  projectId?: string;
  status: string;
  action: string;
  resource: string;
  impact: string;
  message: string;
  /** Exact bound arguments, echoed back on resolve for hash revalidation. */
  arguments?: string;
  argsHash: string;
  policyHash: string;
}

export type ApprovalDecision = 'allow_once' | 'allow_conversation' | 'always' | 'deny';

/** Sidebar signal for runs that need attention outside the open chat. */
export type SidebarBadge = 'waiting' | 'finished';

export type RunStatus =
  | 'queued'
  | 'preparing'
  | 'running'
  | 'awaiting_approval'
  | 'awaiting_user'
  | 'paused'
  | 'cancelling'
  | 'completed'
  | 'failed'
  | 'cancelled'
  | 'interrupted';

/** UI-facing lifecycle record from desktop.RunDTO (TAD §8.3). */
export interface RunRecord {
  runId: string;
  conversationId: string;
  status: RunStatus | string;
  answer: string;
  originalRunId?: string;
  /** Wire kind of the run's provider (#232); 'acp' gates Continue. */
  providerKind?: string;
  /** Whether an interrupted run may be continued (#232 derived server-side). */
  continuable?: boolean;
}

/** Settings › Data: bytes held by each part of the app data directory (#77). */
export interface DataUsage {
  historyBytes: number;
  artifactsBytes: number;
  mediaBytes: number;
  totalBytes: number;
}

export interface DataCounts {
  conversations: number;
  approvals: number;
  artifacts: number;
  media: number;
}

/** Mirrors desktop.BackupResultDTO; no archive bytes ever cross IPC. */
export interface BackupResult {
  path: string;
  bytes: number;
  schemaVersion: number;
  counts: DataCounts;
}

/** Mirrors desktop.RestoreResultDTO; reload tells the renderer to refresh. */
export interface RestoreResult {
  path: string;
  schemaVersion: number;
  counts: DataCounts;
  reload: boolean;
}
