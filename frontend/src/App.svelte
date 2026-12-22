<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Activity from './lib/Activity.svelte';
  import ApprovalCard from './lib/ApprovalCard.svelte';
  import AnswerText from './lib/AnswerText.svelte';
  import ReasoningTrace from './lib/ReasoningTrace.svelte';
  import Sources from './lib/Sources.svelte';
  import ArtifactFrame from './lib/ArtifactFrame.svelte';
  import ArtifactLibrary from './lib/ArtifactLibrary.svelte';
  import ArtifactLifecycle from './lib/ArtifactLifecycle.svelte';
  import InlineArtifact from './lib/InlineArtifact.svelte';
  import { MAX_LIVE } from './lib/artifactLifecycle';
  import { installArtifactNavigationGuard } from './lib/ArtifactNavigation';
  import {
    artifactIdFromRef,
    createArtifactIPC,
    extractArtifactIdsFromText,
    fixtureArtifactData,
    reportLiveArtifacts,
    type ArtifactRecord,
  } from './lib/artifacts';
  import Composer from './lib/Composer.svelte';
  import CursorField from './lib/CursorField.svelte';
  import DataSettings from './lib/DataSettings.svelte';
  import Connections from './lib/Connections.svelte';
  import WebSearchSettings from './lib/WebSearchSettings.svelte';
  import Diagnostics from './lib/Diagnostics.svelte';
  import BugReportDialog from './lib/BugReportDialog.svelte';
  import type { BugReport } from './lib/bugreport';
  import {
    capabilityOf,
    connectionResultMessage,
    createConnectionIPC,
    type ACPAgent,
    type ModelInfo,
    type Modality,
    type ProviderProfile,
  } from './lib/connections';
  import { egressProviderLabel } from './lib/egress';
  import EmptyState from './lib/EmptyState.svelte';
  import InterruptedRun from './lib/InterruptedRun.svelte';
  import TurnTools from './lib/TurnTools.svelte';
  import { canContinue } from './lib/activity';
  import Icon from './lib/Icon.svelte';
  import Onboarding from './lib/Onboarding.svelte';
  import Report from './lib/Report.svelte';
  import { type ReportPhase } from './lib/reportPhase';
  import {
    forgetReportUI,
    nextReportSeq,
    reportEditFailure,
    reportScopeKey,
    reportUIFor,
    setReportActing,
    setReportCreating,
    setReportEditBusy,
    setReportError,
    setReportNotice,
    standaloneReportScope,
    setReportRunActive,
    type ReportUIStates,
  } from './lib/reportScope';
  import Sidebar from './lib/Sidebar.svelte';
  import SkillsDrawer from './lib/SkillsDrawer.svelte';
  import { toggleSelected } from './lib/skills';
  import Spark from './lib/Spark.svelte';
  import { i18n, isPlaceholderTitle } from './lib/i18n.svelte';
  import { createIPC, type IPC } from './lib/ipc';
  import { readingMode } from './lib/layouts';
  import { isActiveStatus } from './lib/runStatus';
  import { isSendBusy, rollbackOptimistic, type SendAction, type SendState } from './lib/sendState';
  import {
    isBlankRun,
    reduceScopedSend,
    reduceSourcePanels,
    sendStateFor,
    type SendStates,
    type SourcePanels,
  } from './lib/conversationScope';
  import {
    initialShellState,
    reduceShell,
    type ShellAction,
    type ShellState,
  } from './lib/shellState';
  import {
    completeOnboarding,
    createOnboardingIPC,
    shouldShowOnboarding,
    type ExamplePrompt,
  } from './lib/onboarding';
  import { mediaVisibility } from './lib/mediaVisibility';
  import { createModeIPC, modeLabel, type Mode, type ModeIPC } from './lib/modes';
  import MCPServers from './lib/MCPServers.svelte';
  import ModeEditor from './lib/ModeEditor.svelte';
  import { notifyOnApproval } from './lib/notifications.svelte';
  import { ChatRuns } from './lib/run.svelte';
  import { theme } from './lib/theme.svelte';
  import { recordUsageEvent } from './lib/usage';
  import { usageSettings } from './lib/usage-settings.svelte';
  import { sourcesFromOutput } from './lib/websearch';
  import Usage from './lib/Usage.svelte';
  import VideoBubble from './lib/VideoBubble.svelte';
  import type {
    Approval,
    ApprovalDecision,
    Attachment,
    Conversation,
    ConversationDetail,
    GenerationTask,
    Message,
    Project,
    ProjectDocument,
    RunEvent,
    RunRecord,
    SearchResult,
    SearchSource,
    SidebarBadge,
    SkillDetail,
    SkillList,
    SkillSettings,
  } from './lib/types';
  import UIBlock from './lib/uiblocks/UIBlock.svelte';

  let ipc = $state<IPC | null>(null);
  let conversations = $state<Conversation[]>([]);
  let projects = $state<Project[]>([]);
  // Projects workspace (#178): list/detail selection plus the detail's docs.
  // `selectedProjectId` null means the list; otherwise the detail loads its own
  // project record and document metadata (never content) from IPC.
  let selectedProjectId = $state<string | null>(null);
  let projectDetail = $state<Project | null>(null);
  let projectDocs = $state<ProjectDocument[]>([]);
  let projectFilter = $state('all');
  let projectError = $state('');
  let docsError = $state('');
  let instructionsDraft = $state('');
  let createName = $state('');
  let creatingProject = $state(false);
  let renamingProjectId = $state<string | null>(null);
  let renameProjectDraft = $state('');
  let deleteProjectTarget = $state<Project | null>(null);
  let dragOverDocs = $state(false);
  let selectedId = $state('');
  let detail = $state<ConversationDetail | null>(null);
  let draft = $state('');
  let attachments = $state<Attachment[]>([]);
  // Custom skills (#180): catalog for the "/" popover, active chips owned
  // here (reset after the message is sent), and the drawer state.
  let skillsReport = $state<SkillList>({ skills: [] });
  let skillSettings = $state<SkillSettings | null>(null);
  let selectedSkills = $state<string[]>([]);
  let skillsOpen = $state(false);
  let skillsToggleBusy = $state(false);
  // Ticket #147: every conversation owns its ChatRun. Switching chats swaps the
  // view; live events keep landing in the run they belong to.
  const runStore = new ChatRuns();
  let run = $derived(runStore.for(selectedId));
  let runs = $state<RunRecord[]>([]);
  let generationTasks = $state<GenerationTask[]>([]);
  // Ticket #175 T3 (R-03): every conversation owns its report controller UI.
  // The reducers stay pure in reportScope.ts; this is the one mutable copy,
  // exactly like `lifecycles` and `ChatRuns`.
  let reportUIs = $state<ReportUIStates>({});
  // The report view selects among this conversation's tasks; '' means the
  // "new report" form even while older tasks exist (T3 R-09).
  let reportSelection = $state<Record<string, string>>({});
  // Every live report run id, so report events never reach a ChatRun and the
  // chat banner never offers to continue one (T3 R-02/R-11).
  const knownReportRunIds = new Set<string>();
  let reportPhase = $derived.by<ReportPhase>(() => {
    if (reportEditBusy) return 'editing';
    if (reportRunActive || activeReport?.status === 'drafting') return 'streaming';
    return 'idle';
  });
  let badges = $state<Record<string, SidebarBadge>>({});
  const seenRuns = new Set<string>();
  let badgesSeeded = false;
  // In-app bug report (#176): the dialog loads the safe diagnostics payload
  // on open and stays local state until closed.
  let bugReportData = $state<BugReport | null>(null);
  let bugReportOpen = $state(false);

  async function openBugReport() {
    if (!ipc) return;
    try {
      bugReportData = await ipc.getBugReport();
      bugReportOpen = true;
    } catch {
      bugReportData = null;
      bugReportOpen = false;
    }
  }

  function closeBugReport() {
    bugReportOpen = false;
  }

  async function openGitHubIssue(url: string) {
    await ipc?.openExternalURL(url);
  }

  async function copyDiagnostics(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Clipboard API is unavailable (permissions, insecure context):
      // fall back to a selected textarea + execCommand.
    }
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    try {
      document.execCommand('copy');
    } finally {
      document.body.removeChild(area);
    }
  }
  let interrupted = $derived.by(() => {
    const stale = runs.find(
      (record) => record.conversationId === selectedId && record.status === 'interrupted',
    );
    // Once a retry is tied to the original run, Continue is no longer offered.
    if (!stale || runs.some((record) => record.originalRunId === stale.runId)) return null;
    // Report runs resume from the report view, never from the chat banner
    // (T3 R-11): a stale run owned by a generation task stays out of here.
    if (reportRunIds.has(stale.runId)) return null;
    if (stale.originalRunId && reportRunIds.has(stale.originalRunId)) return null;
    return stale;
  });
  // Every report run id known anywhere: live handles plus each loaded task's
  // current run, so late events still route to the report path (T3 R-02).
  let reportRunIds = $derived.by(() => {
    const ids = new Set(knownReportRunIds);
    for (const task of generationTasks) {
      if (task.currentRunId) ids.add(task.currentRunId);
    }
    return ids;
  });
  let activeReport = $derived.by(() => {
    if (generationTasks.length === 0) return null;
    const selected = reportSelection[selectedId];
    // An explicit empty selection opens the "new report" form (T3 R-09).
    if (selected === '') return null;
    if (selected) {
      return (
        generationTasks.find((task) => task.id === selected) ??
        generationTasks[generationTasks.length - 1]
      );
    }
    return generationTasks[generationTasks.length - 1];
  });
  let reportBudgetExhausted = $derived(
    activeReport?.status === 'paused' &&
      (activeReport?.usedTokens ?? 0) >= (activeReport?.budgetTokens ?? 0),
  );
  // The visible report owns the projection: a chat-linked task reads its
  // conversation's scope, a standalone task its per-task scope, and the
  // pre-task form the standalone scope — never a bare selectedId (R-03).
  let reportScope = $derived(reportScopeKey(selectedId, activeReport));
  let reportUI = $derived(reportUIFor(reportUIs, reportScope));
  let reportError = $derived(reportUI.error);
  let reportNotice = $derived(reportUI.notice);
  let reportEditBusy = $derived(reportUI.editBusy);
  let reportRunActive = $derived(reportUI.runActive);
  let reportCreating = $derived(reportUI.creating);
  let reportActing = $derived(reportUI.acting);
  let reportExportArtifactId = $derived(reportUI.exportArtifactId);
  // Section/export artifacts are report internals, not library items: hide the
  // section bodies and export markers from the ArtifactLibrary (T3 R-13).
  let hiddenReportArtifactIds = $derived.by(() => {
    const ids = new Set<string>();
    for (const task of generationTasks) {
      for (const ref of task.artifactIds ?? []) {
        ids.add(ref.startsWith('export:') ? ref.slice('export:'.length) : ref);
      }
    }
    return ids;
  });

  // Ticket #128: the shell's mutually exclusive UI is one reducer. Every flag
  // below is a projection of that state, never an independent boolean.
  let shell = $state(initialShellState());

  function dispatch(action: ShellAction): ShellState {
    shell = reduceShell(shell, action);
    return shell;
  }

  // Ticket #145/#147: one explicit lifecycle per send attempt, keyed by the
  // conversation it belongs to. The reducers are pure; these are their only
  // mutable owners, exactly like `shell` and `ChatRuns`.
  let lifecycles = $state<SendStates>({});
  let lifecycle = $derived(sendStateFor(lifecycles, selectedId));

  function sendFor(conversationId: string): SendState {
    return sendStateFor(lifecycles, conversationId);
  }

  function dispatchLifecycle(action: SendAction): SendState {
    lifecycles = reduceScopedSend(lifecycles, action);
    return sendFor(action.conversationId);
  }

  let view = $derived(shell.view);
  let format = $derived(shell.format);
  let collapsed = $derived(shell.sidebar.collapsed);
  let panelArtifact = $derived(shell.panel.artifact);
  let panelUIBlock = $derived(findUIBlock(shell.panel.uiBlockId));
  let panelState = $derived(shell.panel.status === 'fullscreen' ? 'fullscreen' : 'side');
  let menuOpen = $derived(shell.menu === 'conversation');
  let lightbox = $derived(shell.lightbox);
  let renaming = $derived(shell.conversationEdit.kind === 'renaming');
  let renameDraft = $derived(shell.conversationEdit.draft);
  let moving = $derived(shell.conversationEdit.kind === 'moving');
  let moveProject = $derived(shell.conversationEdit.projectId);
  let deleteTarget = $derived(
    shell.conversationEdit.kind === 'deleting' ? shell.conversationEdit.target : null,
  );
  let deleteError = $derived(shell.conversationEdit.error);
  let showOnboarding = $derived(shell.overlay.kind === 'onboarding');
  // One data-driven map drives the settings cascade (#12): panel id -> modal
  // title i18n key. The named showX deriveds stay (template/testid seam).
  const SETTINGS_TITLES: Record<
    string,
    | 'diagnostics'
    | 'providerConnections'
    | 'webSearch'
    | 'mcpServers'
    | 'customModes'
    | 'dataSection'
  > = {
    diagnostics: 'diagnostics',
    connections: 'providerConnections',
    websearch: 'webSearch',
    mcp: 'mcpServers',
    modes: 'customModes',
    data: 'dataSection',
  };
  let settingsPanel = $derived(shell.overlay.kind === 'settings' ? shell.overlay.panel : null);
  let showConnections = $derived(settingsPanel === 'connections');
  let showWebSearch = $derived(settingsPanel === 'websearch');
  let showMCP = $derived(settingsPanel === 'mcp');
  let showModes = $derived(settingsPanel === 'modes');
  let showData = $derived(settingsPanel === 'data');
  let showDiagnostics = $derived(settingsPanel === 'diagnostics');
  // The one shell overlay drives a single modal shell (#210); the active
  // panel's own testids and close buttons stay untouched inside it.
  let settingsPanelTitle = $derived(
    settingsPanel && SETTINGS_TITLES[settingsPanel] ? i18n.t(SETTINGS_TITLES[settingsPanel]) : '',
  );
  let showSettingsModal = $derived(settingsPanel !== null && settingsPanel in SETTINGS_TITLES);
  let sendNotice = $derived(shell.notice);
  let sendRefusal = $derived(shell.refusal);

  let sourcesByRun = $state<Record<string, SearchSource[]>>({});
  let unavailableByRun = $state<Record<string, boolean>>({});
  // Sources open/closed and citation highlight are per assistant answer, not one
  // shared toggle for the whole thread (#147).
  let sourcePanels = $state<SourcePanels>({});

  function toggleSources(key: string): void {
    sourcePanels = reduceSourcePanels(sourcePanels, { type: 'toggle', key });
  }

  function citeSource(key: string, n: number): void {
    sourcePanels = reduceSourcePanels(sourcePanels, { type: 'cite', key, n });
  }

  function citeSourceByUrl(key: string, sources: SearchSource[], targetUrl: string): void {
    const hit = sources.find((item) => item.url === targetUrl);
    if (hit) citeSource(key, hit.n);
  }
  // Ticket #136: the thread follows streaming output while the reader stays at
  // the bottom; scrolling up pins the view so new text does not yank it away.
  const STICK_THRESHOLD_PX = 72;
  let threadEl = $state<HTMLDivElement | null>(null);
  let stickToBottom = $state(true);

  function trackThreadScroll(event: Event) {
    const el = event.currentTarget as HTMLElement;
    stickToBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= STICK_THRESHOLD_PX;
  }

  $effect(() => {
    // Read the streaming answer, reasoning and message count so every delta re-runs.
    void run.answer;
    void run.reasoning;
    void run.streaming;
    void (detail?.messages.length ?? 0);
    if (!threadEl || !stickToBottom) return;
    threadEl.scrollTop = threadEl.scrollHeight;
  });
  let searchQuery = $state('');
  let searchResults = $state<SearchResult[]>([]);
  let searched = $state(false);
  let examplePrompts = $state<ExamplePrompt[]>([]);
  let hoveredAnswer = $state('');
  let compactionSummary = $state('');
  let modes = $state<Mode[]>([]);
  let models = $state<ModelInfo[]>([]);
  let profiles = $state<ProviderProfile[]>([]);
  let acpCatalog = $state<ACPAgent[]>([]);

  // An ACP profile whose agent binary is known-missing gets marked and
  // disabled in the picker (like Orqestra's installed-only agent list).
  // Custom commands and unknown catalogs stay selectable: we cannot tell.
  function acpMissingEntry(profile: ProviderProfile): ACPAgent | undefined {
    if (profile.kind !== 'acp' || (profile.acpCommand ?? '').trim()) return undefined;
    const entry = acpCatalog.find(
      (item) => item.name === (profile.acpAdapter ?? '').trim().toLowerCase(),
    );
    return entry && !entry.installed ? entry : undefined;
  }
  // Before sending, name the remote provider beside attached media (TAD §15).
  let egressLabel = $derived(egressProviderLabel(profiles.find((item) => item.id === providerId)));
  let artifacts = $state<ArtifactRecord[]>([]);
  let artifactsByRun = $state<Record<string, string[]>>({});
  let activatedArtifactId = $state('');
  let inlineLiveIds = $state<Record<string, boolean>>({});
  let uiStateByBlock = $state<Record<string, Record<string, unknown>>>({});
  let uiSelectionByBlock = $state<Record<string, import('./lib/types').ProvenanceSelection | null>>(
    {},
  );
  let uiHydratedByRun = $state<Record<string, boolean>>({});
  const artifactIPC = createArtifactIPC();
  let modeId = $state('chat');
  let modelId = $state('');
  let providerId = $state('');
  let composerRef = $state<ReturnType<typeof Composer> | null>(null);
  // Export reports the folder it wrote to; the Markdown lives there with links.
  let exportPath = $state('');
  // Injected once at mount. Reactive so Settings can open the Mode editor
  // after the IPC bridge is available (the shell never swaps it).
  let modeIPC = $state<ModeIPC | null>(null);
  let connectionIPC: ReturnType<typeof createConnectionIPC> | null = null;

  let readingView = $derived(readingMode(view));
  // Intermediate Turns render as timeline entries (#233); the filter only
  // drops records with nothing to show (no prose, reasoning, tools, or media),
  // so an older stored detail never renders an empty bubble either.
  let threadMessages = $derived(
    (detail?.messages ?? []).filter(
      (message) =>
        (message.text ?? '').trim() !== '' ||
        (message.reasoning ?? '').trim() !== '' ||
        (message.tools?.length ?? 0) > 0 ||
        (message.blocks?.length ?? 0) > 0 ||
        (message.media?.length ?? 0) > 0,
    ),
  );
  let isEmpty = $derived(threadMessages.length === 0 && !run.answer && !run.streaming);
  // The streamed answer outlives `run.streaming`: it stays until canonical
  // history from GetConversation replaces it, so settling never flashes empty.
  let streamedVisible = $derived(run.streaming || lifecycle.phase === 'reloading');

  function upsertArtifact(record: ArtifactRecord): void {
    const idx = artifacts.findIndex((item) => item.id === record.id);
    if (idx === -1) artifacts = [record, ...artifacts];
    else artifacts = artifacts.map((item, i) => (i === idx ? record : item));
    if (panelArtifact?.id === record.id) dispatch({ type: 'OPEN_PANEL', artifact: record });
  }

  async function refreshArtifacts(): Promise<void> {
    artifacts = await safe(() => artifactIPC.listArtifacts(), artifacts);
    if (panelArtifact) {
      const updated = artifacts.find((item) => item.id === panelArtifact.id);
      if (updated) dispatch({ type: 'OPEN_PANEL', artifact: updated });
    }
  }

  async function ensureArtifact(id: string, refresh = false): Promise<ArtifactRecord | null> {
    if (!id) return null;
    const existing = artifacts.find((item) => item.id === id) ?? null;
    if (existing && !refresh) return existing;
    const loaded = await safe(() => artifactIPC.openArtifact(id), null);
    if (loaded) {
      upsertArtifact(loaded);
      return loaded;
    }
    await refreshArtifacts();
    return artifacts.find((item) => item.id === id) ?? null;
  }

  function artifactsForMessage(message: Message): ArtifactRecord[] {
    if (message.role !== 'assistant') return [];
    const ids = [
      ...(message.runId ? (artifactsByRun[message.runId] ?? []) : []),
      ...extractArtifactIdsFromText(message.text),
    ];
    const seen = new Set<string>();
    const out: ArtifactRecord[] = [];
    for (const id of ids) {
      if (!id || seen.has(id)) continue;
      seen.add(id);
      const found = artifacts.find((artifact) => artifact.id === id);
      if (found) out.push(found);
    }
    return out;
  }

  let shownArtifactIds = $derived.by(() => {
    const ids = new Set<string>();
    for (const message of threadMessages) {
      for (const item of artifactsForMessage(message)) ids.add(item.id);
    }
    return ids;
  });

  let spotArtifact = $derived.by(() => {
    const candidates = [
      ...(run.artifactRef ? [artifactIdFromRef(run.artifactRef)] : []),
      ...extractArtifactIdsFromText(run.answer),
    ];
    for (const id of candidates) {
      if (!id || shownArtifactIds.has(id)) continue;
      const found = artifacts.find((artifact) => artifact.id === id);
      if (found) return found;
    }
    return null;
  });

  // Cap concurrent live iframes across inline cards + side panel (MAX_LIVE = 2)
  // so long threads park older items instead of overloading the WebView thread.
  let liveInlineIds = $derived.by(() => {
    const panelBusy = panelArtifact && panelArtifact.status === 'ok' ? 1 : 0;
    const budget = Math.max(0, MAX_LIVE - panelBusy);
    const ordered: string[] = [];
    for (const message of threadMessages) {
      for (const item of artifactsForMessage(message)) {
        if (item.status === 'ok' && item.id !== panelArtifact?.id && !ordered.includes(item.id)) {
          ordered.push(item.id);
        }
      }
    }
    if (
      spotArtifact &&
      spotArtifact.status === 'ok' &&
      spotArtifact.id !== panelArtifact?.id &&
      !ordered.includes(spotArtifact.id)
    ) {
      ordered.push(spotArtifact.id);
    }
    const winners = new Set<string>();
    if (activatedArtifactId && ordered.includes(activatedArtifactId) && winners.size < budget) {
      winners.add(activatedArtifactId);
    }
    for (let i = ordered.length - 1; i >= 0 && winners.size < budget; i--) {
      winners.add(ordered[i]);
    }
    return winners;
  });

  function setInlineLive(id: string, live: boolean): void {
    if (Boolean(inlineLiveIds[id]) === live) return;
    const next = { ...inlineLiveIds };
    if (live) next[id] = true;
    else delete next[id];
    inlineLiveIds = next;
  }

  $effect(() => {
    if (view !== 'chat') return;
    const live = new Set<string>();
    for (const [id, active] of Object.entries(inlineLiveIds)) {
      if (active) live.add(id);
    }
    if (panelArtifact?.status === 'ok') live.add(panelArtifact.id);
    reportLiveArtifacts([...live]);
  });

  $effect(() => {
    const ids = new Set<string>();
    for (const message of threadMessages) {
      for (const id of extractArtifactIdsFromText(message.text)) ids.add(id);
    }
    for (const id of extractArtifactIdsFromText(run.answer)) ids.add(id);
    if (run.artifactRef) {
      const id = artifactIdFromRef(run.artifactRef);
      if (id) ids.add(id);
    }
    for (const id of ids) {
      if (!artifacts.some((a) => a.id === id)) void ensureArtifact(id);
    }
  });

  // A conversation without a project has no root_uri, so no folder action.
  let hasFolder = $derived.by(() => {
    const id = detail?.conversation.projectId;
    if (!id) return false;
    const project = projects.find((p) => p.id === id);
    return !!project && project.rootUri !== '';
  });

  // One failed IPC call must not blank the first-run screen. Every read has a
  // usable empty/placeholder fallback; the UI can recover on the next action.
  async function safe<T>(call: () => Promise<T>, fallback: T): Promise<T> {
    try {
      return await call();
    } catch (cause) {
      console.error('Sasmita IPC call failed', cause);
      return fallback;
    }
  }

  onMount(async () => {
    const shell = createIPC();
    ipc = shell;
    // The native menu creates a chat through desktop.Bindings and tells us
    // which conversation to select; the shell never mutates page state.
    window.addEventListener('sasmita:native-new-chat', (event: Event) => {
      const id = (event as CustomEvent<string>).detail;
      if (!id) return;
      void (async () => {
        const created = await safe(() => shell.getConversation(id), null);
        if (!created) return;
        conversations = [created.conversation, ...conversations.filter((c) => c.id !== id)];
        activateNewConversation(created);
      })();
    });
    // Reconnect to a live run: rebuild its UI from the persisted snapshot and
    // reconcile the approval card with what is still pending. The native shell
    // asks through the event; startup asks from the persisted run record.
    window.addEventListener('sasmita:restore-run', (event: Event) => {
      const id = (event as CustomEvent<string>).detail;
      if (id) void restoreRun(id);
    });
    installArtifactNavigationGuard();
    artifacts = await safe(() => artifactIPC.listArtifacts(), []);
    modeIPC = createModeIPC(shell);
    const onboarding = createOnboardingIPC();
    const connections = createConnectionIPC();
    connectionIPC = connections;
    const [recent, projectList, prompts, modeList, profilesFromOnboarding, catalogFromOnboarding] =
      await Promise.all([
        safe(() => shell.listRecentConversations('', 50), { items: [], nextCursor: '' }),
        safe(() => shell.listProjects(), []),
        onboarding.listExamplePrompts(),
        safe(() => modeIPC!.listModes(), []),
        safe(() => connections.listProfiles(), []),
        safe(() => connections.listACPAgentCatalog(), []),
      ]);
    examplePrompts = prompts;
    modes = modeList;
    profiles = profilesFromOnboarding;
    acpCatalog = catalogFromOnboarding;
    providerId = profiles[0]?.id ?? '';
    if (providerId) {
      models = await safe(() => connections.listModels(providerId), []);
      const wanted = (profiles.find((item) => item.id === providerId)?.acpModel ?? '').trim();
      modelId =
        wanted && models.some((item) => item.id === wanted) ? wanted : (models[0]?.id ?? '');
    }
    if (shouldShowOnboarding()) dispatch({ type: 'SHOW_ONBOARDING' });
    conversations = recent.items;
    projects = projectList;
    if (conversations.length === 0) {
      const created = await safe(
        () => shell.createConversation('p1', i18n.t('newTitle'), 'chat'),
        null,
      );
      if (created) conversations = [created];
    }
    const first = conversations[0];
    if (!first) return;
    selectedId = first.id;
    detail = await safe(() => shell.getConversation(first.id), null);
    await refreshRuns();
    await refreshReports();
    await refreshSkills();
    // A reload mid-run must rebuild the live UI from the persisted snapshot,
    // not just show a card. Conversations without an active run still hydrate
    // a pending card so an approval left behind at shutdown stays actionable.
    await hydrateConversation(first.id, runs);
    await refreshBadges();
  });

  async function refreshRuns(conversationId = selectedId): Promise<RunRecord[]> {
    if (!ipc || !conversationId) return [];
    const records = await ipc.listRuns(conversationId);
    // Only the visible chat's list drives its interrupted banner.
    if (conversationId === selectedId) runs = records;
    return records;
  }

  async function refreshReports(conversationId = selectedId) {
    const client = ipc;
    if (!client) return;
    // An empty conversation means the standalone view: list every report
    // (spec #175 pt.1, #169 decision 1). The scope follows the same rule.
    const scope = conversationId || standaloneReportScope;
    // Claim a sequence first: a slow earlier response must not wipe a newer
    // list, and an IPC failure must surface instead of blanking (T3 R-07).
    reportUIs = nextReportSeq(reportUIs, scope);
    const seq = reportUIFor(reportUIs, scope).seq;
    let tasks: GenerationTask[];
    try {
      tasks = conversationId
        ? await client.listGenerationTasks(conversationId)
        : await client.listAllGenerationTasks();
    } catch (cause) {
      if (reportUIFor(reportUIs, scope).seq !== seq) return;
      reportUIs = setReportError(
        reportUIs,
        scope,
        cause instanceof Error ? cause.message : String(cause),
      );
      return;
    }
    if (reportUIFor(reportUIs, scope).seq !== seq) return;
    if ((selectedId || standaloneReportScope) !== scope) return;
    generationTasks = tasks;
    for (const task of tasks) {
      if (task.currentRunId) knownReportRunIds.add(task.currentRunId);
    }
  }

  // Reconnect to a live run: rebuild its UI from the persisted snapshot and
  // reconcile the approval card with what is still pending.
  async function restoreRun(id: string, conversationId?: string): Promise<void> {
    if (!ipc) return;
    const snapshot = await safe(() => ipc!.getRunSnapshot(id), null);
    if (!snapshot) return;
    // The snapshot names its own conversation; `selectedId` is only a fallback
    // for an older payload, never the assumption (#147).
    const owner = conversationId || snapshot.conversationId || selectedId;
    if (!owner) return;
    const pending = await safe(() => ipc!.listPendingApprovals(owner), []);
    runStore.for(owner).restore(snapshot, pending.find((item) => item.runId === id) ?? null);
    const active = isActiveStatus(snapshot.status);
    dispatchLifecycle({ type: 'restored', conversationId: owner, runId: id, active });
    // A settled snapshot still needs its canonical history on screen.
    if (!active) void reloadCanonical(owner, id);
  }

  // Opening a chat shows what persistence already knows about it: its Source
  // chips, a pending Approval card and an interrupted run. Live state from this
  // session wins over the snapshot, so a background stream is never clobbered.
  async function hydrateConversation(conversationId: string, records?: RunRecord[]): Promise<void> {
    if (!ipc) return;
    await hydrateSources(conversationId);
    if (!isBlankRun(runStore.stateOf(conversationId))) return;
    const known = records ?? (await safe(() => ipc!.listRuns(conversationId), []));
    const activeRun = known.find((record) => isActiveStatus(record.status));
    if (activeRun) {
      await restoreRun(activeRun.runId, conversationId);
      return;
    }
    const pending = await safe(() => ipc!.listPendingApprovals(conversationId), []);
    if (pending.length > 0) {
      runStore.for(conversationId).hydrateApproval(pending[0]);
      dispatchLifecycle({
        type: 'restored',
        conversationId,
        runId: pending[0].runId,
        active: true,
      });
    }
  }

  // Sidebar badges reflect work that happened in another conversation. The
  // first pass only records known run IDs; later passes show newly finished work.
  async function refreshBadges() {
    if (!ipc) return;
    const next: Record<string, SidebarBadge> = {};
    const known: string[] = [];
    for (const conversation of conversations) {
      const records = await ipc.listRuns(conversation.id);
      known.push(...records.map((record) => record.runId));
      const waiting = records.some(
        (record) => record.status === 'awaiting_approval' || record.status === 'awaiting_user',
      );
      const fresh = records.some(
        (record) =>
          badgesSeeded &&
          conversation.id !== selectedId &&
          ['completed', 'failed', 'cancelled'].includes(record.status) &&
          !seenRuns.has(record.runId),
      );
      if (waiting) next[conversation.id] = 'waiting';
      else if (fresh) next[conversation.id] = 'finished';
    }
    for (const id of known) seenRuns.add(id);
    badgesSeeded = true;
    badges = next;
  }

  // Projects workspace (#178). Counts come from the backend card fields;
  // conversation membership is derived locally for the detail lists.
  let selectedProject = $derived(
    projects.find((p) => p.id === selectedProjectId) ?? projectDetail ?? null,
  );
  let projectConversations = $derived(
    selectedProjectId ? conversations.filter((c) => c.projectId === selectedProjectId) : [],
  );

  function docStatusLabel(status: string): string {
    if (status === 'indexed') return i18n.t('statusIndexed');
    if (status === 'no_text_layer') return i18n.t('statusNoText');
    if (status === 'skipped') return i18n.t('statusSkipped');
    return i18n.t('statusError');
  }

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${i18n.formatNumber(bytes)} B`;
    if (bytes < 1024 * 1024) return `${i18n.formatNumber(Math.round(bytes / 1024))} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  async function refreshProjects(): Promise<void> {
    if (!ipc) return;
    projects = await safe(() => ipc!.listProjects(), projects);
  }

  // Custom skills (#180): catalog for the "/" popover plus the source switch
  // and trust set for the drawer. Failures keep the previous values so the
  // composer stays usable without a skill catalog.
  async function refreshSkills(): Promise<void> {
    if (!ipc) return;
    const [report, settings] = await Promise.all([
      safe(() => ipc!.listSkills(), skillsReport),
      safe(() => ipc!.getSkillSettings(), skillSettings),
    ]);
    skillsReport = report;
    skillSettings = settings;
    // A saved pack may have disappeared; drop chips that no longer resolve.
    const visible = new Set(skillsReport.skills.map((s) => s.name));
    selectedSkills = selectedSkills.filter((name) => visible.has(name));
  }

  async function openProject(id: string): Promise<void> {
    if (!ipc) return;
    selectedProjectId = id;
    projectError = '';
    docsError = '';
    projectDetail = await safe(() => ipc!.getProject(id), null);
    if (projectDetail) instructionsDraft = projectDetail.instructions ?? '';
    projectDocs = await safe(() => ipc!.listProjectDocuments(id), []);
  }

  function backToProjects(): void {
    selectedProjectId = null;
    projectDetail = null;
    projectDocs = [];
    projectError = '';
    docsError = '';
    renamingProjectId = null;
    deleteProjectTarget = null;
    void refreshProjects();
  }

  async function submitCreateProject(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!ipc || !createName.trim()) return;
    creatingProject = true;
    projectError = '';
    try {
      const created = await ipc.createProject(createName.trim());
      createName = '';
      await refreshProjects();
      await openProject(created.id);
    } catch {
      projectError = i18n.t('projectSaveFailed');
    } finally {
      creatingProject = false;
    }
  }

  function startRenameProject(project: Project): void {
    renamingProjectId = project.id;
    renameProjectDraft = project.name;
  }

  async function saveRenameProject(project: Project): Promise<void> {
    if (!ipc || !renameProjectDraft.trim()) return;
    projectError = '';
    try {
      const updated = await ipc.updateProject(
        project.id,
        renameProjectDraft.trim(),
        project.rootUri ?? '',
        project.instructions ?? '',
      );
      projects = projects.map((p) => (p.id === updated.id ? updated : p));
      if (projectDetail?.id === updated.id) {
        projectDetail = updated;
        instructionsDraft = updated.instructions ?? '';
      }
      renamingProjectId = null;
    } catch {
      projectError = i18n.t('projectSaveFailed');
    }
  }

  function askDeleteProject(project: Project): void {
    deleteProjectTarget = project;
  }

  async function confirmDeleteProject(): Promise<void> {
    const client = ipc;
    const target = deleteProjectTarget;
    if (!client || !target) return;
    try {
      await client.deleteProject(target.id);
    } catch {
      projectError = i18n.t('deleteProjectFailed');
      deleteProjectTarget = null;
      return;
    }
    deleteProjectTarget = null;
    // Deleting a project moves its chats to Tanpa proyek; reload both models.
    const recent = await safe(() => client.listRecentConversations('', 50), {
      items: [] as Conversation[],
      nextCursor: '',
    });
    conversations = recent.items;
    await refreshProjects();
    if (selectedProjectId === target.id) {
      selectedProjectId = null;
      projectDetail = null;
      projectDocs = [];
    }
  }

  async function saveInstructions(): Promise<void> {
    const current = selectedProject;
    if (!ipc || !current) return;
    projectError = '';
    try {
      const updated = await ipc.updateProject(
        current.id,
        current.name,
        current.rootUri ?? '',
        instructionsDraft,
      );
      projects = projects.map((p) => (p.id === updated.id ? updated : p));
      projectDetail = updated;
    } catch {
      projectError = i18n.t('projectSaveFailed');
    }
  }

  async function newChatInProject(): Promise<void> {
    if (!ipc || !selectedProjectId) return;
    const created = await safe(
      () => ipc!.createConversation(selectedProjectId ?? '', i18n.t('newTitle'), 'chat'),
      null,
    );
    if (!created) return;
    conversations = [created, ...conversations];
    await refreshProjects();
    activateNewConversation(await ipc.getConversation(created.id));
  }

  async function moveConversationToProject(
    conversationId: string,
    projectId: string,
  ): Promise<void> {
    if (!ipc) return;
    projectError = '';
    try {
      const updated = await ipc.moveConversation(conversationId, projectId);
      conversations = conversations.map((c) => (c.id === updated.id ? updated : c));
      if (detail?.conversation.id === updated.id) {
        detail = { ...detail, conversation: updated };
      }
      await refreshProjects();
    } catch {
      projectError = i18n.t('moveFailed');
    }
  }

  async function importDocFiles(files: FileList | File[]): Promise<void> {
    const current = selectedProjectId;
    if (!ipc || !current || files.length === 0) return;
    docsError = '';
    let failed = false;
    for (const file of Array.from(files)) {
      // FakeIPC keys imports by file name; the desktop shell resolves the
      // native picker path on its side for the same command.
      try {
        await ipc.importProjectDocument(current, file.name);
      } catch {
        failed = true;
      }
    }
    projectDocs = await safe(() => ipc!.listProjectDocuments(current), projectDocs);
    await refreshProjects();
    if (failed) docsError = i18n.t('documentImportFailed');
  }

  async function reindexDoc(documentId: string): Promise<void> {
    if (!ipc || !selectedProjectId) return;
    docsError = '';
    try {
      const updated = await ipc.reindexProjectDocument(documentId);
      projectDocs = projectDocs.map((d) => (d.id === updated.id ? updated : d));
    } catch {
      docsError = i18n.t('documentImportFailed');
    }
  }

  async function deleteDoc(documentId: string): Promise<void> {
    if (!ipc || !selectedProjectId) return;
    docsError = '';
    try {
      await ipc.deleteProjectDocument(documentId);
      projectDocs = projectDocs.filter((d) => d.id !== documentId);
      await refreshProjects();
    } catch {
      docsError = i18n.t('documentDeleteFailed');
    }
  }

  async function resolveApproval(approval: Approval, decision: ApprovalDecision) {
    if (!ipc) return;
    const client = ipc;
    const owner = run;
    owner.clearApproval();
    // A card hydrated from persistence belongs to an interrupted run (#230):
    // the shell auto-resumes it on a new attempt's stream. Open that stream
    // first (begin clears the stale runId/seq guards, like continueRun) so
    // new-attempt events are not dropped as belonging to the old attempt.
    const before = await safe(() => client.getRunSnapshot(approval.runId), null);
    const conversationId = before?.conversationId || selectedId;
    const resuming = before?.status === 'interrupted';
    if (resuming) {
      owner.begin();
      dispatchLifecycle({ type: 'submit', conversationId, optimisticMessageId: '' });
    }
    try {
      const handle = await client.resolveApproval(
        approval.approvalId,
        decision,
        approval.arguments ?? '',
        listenerFor(conversationId),
      );
      if (handle?.runId) {
        // The new attempt's stream replaced the old one; follow it.
        if (!owner.runId) owner.setRunId(handle.runId);
        await refreshRuns(conversationId);
        return;
      }
      await settleResolvedApproval(approval);
    } catch (cause) {
      // The decision did not reach the shell: put the card back so the user
      // can retry instead of staring at a run that waits forever.
      if (resuming && before) owner.restore(before, null);
      owner.approvalResolveFailed(approval);
      handleSendError(cause);
    }
  }

  // Fallback when no new attempt was started: a live waiter keeps streaming
  // on its existing listener (snapshot still active, nothing to do), and a
  // run that did not resume reconciles from its snapshot and settles.
  async function settleResolvedApproval(approval: Approval) {
    const client = ipc;
    if (!client) return;
    const snapshot = await safe(() => client.getRunSnapshot(approval.runId), null);
    // The run names its own conversation; the visible chat is only a fallback.
    const conversationId = snapshot?.conversationId || selectedId;
    await refreshRuns(conversationId);
    if (snapshot && !isActiveStatus(snapshot.status)) {
      runStore.for(conversationId).restore(snapshot, null);
      // The decision ended the run: reload its canonical history once.
      if (sendFor(conversationId).phase !== 'reloading') {
        dispatchLifecycle({
          type: 'restored',
          conversationId,
          runId: approval.runId,
          active: false,
        });
        void reloadCanonical(conversationId, approval.runId);
      }
    }
  }

  // One explicit settling edge (#145): the terminal event moves the lifecycle
  // to `reloading`, and only then is canonical history fetched. The streamed
  // answer keeps rendering until `canonicalLoaded` lands, so nothing flashes.
  function settleTurn(conversationId: string, runId: string): void {
    const before = sendFor(conversationId).phase;
    dispatchLifecycle({ type: 'terminal', conversationId });
    if (before !== 'submitting' && before !== 'streaming') return;
    void reloadCanonical(conversationId, runId);
  }

  async function reloadCanonical(conversationId: string, runId: string): Promise<void> {
    const client = ipc;
    if (!client) return;
    const loaded = await safe(() => client.getConversation(conversationId), null);
    // Replace the streamed answer in the same update that settles the
    // lifecycle, so there is no frame with neither answer on screen.
    if (loaded && selectedId === conversationId) detail = loaded;
    dispatchLifecycle({ type: 'canonicalLoaded', conversationId });
    if (runId) {
      const snapshot = await safe(() => client.getRunSnapshot(runId), null);
      for (const event of snapshot?.events ?? []) recordSnapshotEvent(event);
    }
    await refreshRuns(conversationId);
    void refreshBadges();
  }

  function openPanel(artifact: ArtifactRecord) {
    dispatch({ type: 'OPEN_PANEL', artifact });
  }

  async function openArtifactById(id: string) {
    if (!id) return;
    const target = await ensureArtifact(id);
    if (target) openPanel(target);
  }

  async function openArtifactWindow(uri: string) {
    if (!uri) return;
    await safe(() => artifactIPC.openArtifactWindow(uri), undefined);
  }

  // The only user-driven edge out of froze_view. Never called on load, frame
  // visibility changes or watchdog callbacks.
  async function recoverArtifact(id: string) {
    const recovered = await safe(() => artifactIPC.recoverArtifact(id).then(() => true), false);
    if (!recovered) return;
    await refreshArtifacts();
  }

  // #262: docking/undocking a UI block shrinks/grows it in the thread.
  // WebKit has no scroll anchoring, so keep the block head at the same
  // viewport offset by correcting threadEl.scrollTop after the swap.
  // The stick-to-bottom effect only reacts to stream/message changes, so
  // this correction never forces a scroll-to-bottom on dock/undock.
  function threadBlockEl(blockId: string): HTMLElement | null {
    if (!threadEl) return null;
    for (const el of threadEl.querySelectorAll<HTMLElement>('[data-block-id]')) {
      if (el.getAttribute('data-block-id') === blockId) return el;
    }
    return null;
  }

  function captureBlockHeadTop(blockId: string): number | null {
    return threadBlockEl(blockId)?.getBoundingClientRect().top ?? null;
  }

  async function settleThreadAnchor(blockId: string, headTopBefore: number | null): Promise<void> {
    await tick();
    if (!threadEl || headTopBefore === null) return;
    const el = threadBlockEl(blockId);
    if (!el) return;
    threadEl.scrollTop += el.getBoundingClientRect().top - headTopBefore;
  }

  function focusBlockTrigger(blockId: string): void {
    threadBlockEl(blockId)?.querySelector<HTMLElement>('[data-testid="ui-block-expand"]')?.focus();
  }

  async function restoreDockedBlock(blockId: string, headTopBefore: number | null) {
    await settleThreadAnchor(blockId, headTopBefore);
    focusBlockTrigger(blockId);
  }

  async function openUIBlockInWorkbench(blockId: string): Promise<void> {
    const headTopBefore = captureBlockHeadTop(blockId);
    dispatch({ type: 'OPEN_UI_PANEL', blockId });
    await settleThreadAnchor(blockId, headTopBefore);
  }

  async function closePanel() {
    const closingBlockId = panelUIBlock?.blockId ?? null;
    const headTopBefore = closingBlockId ? captureBlockHeadTop(closingBlockId) : null;
    dispatch({ type: 'CLOSE_PANEL' });
    if (!closingBlockId) return;
    await restoreDockedBlock(closingBlockId, headTopBefore);
  }

  function focusOnMount(node: HTMLElement) {
    node.focus();
  }

  // Tab trap for the settings modal (#18): cycle focus within the modal card
  // instead of letting it reach the page behind. Background `inert` was
  // rejected — the Settings list stays mounted/interactive under the modal
  // in existing flows, and the trap alone keeps keyboard users inside.
  function trapSettingsTab(event: KeyboardEvent) {
    if (event.key !== 'Tab') return;
    const shell = event.currentTarget as HTMLElement;
    const focusable = [
      ...shell.querySelectorAll<HTMLElement>(
        'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    ].filter((el) => el.getClientRects().length > 0 && el.tabIndex >= 0);
    if (focusable.length === 0) {
      event.preventDefault();
      return;
    }
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    const active = document.activeElement;
    if (event.shiftKey && (active === first || !shell.contains(active))) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && (active === last || !shell.contains(active))) {
      event.preventDefault();
      first.focus();
    }
  }

  function shortcut(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      event.preventDefault();
      // #262: if Escape closes a UI-block panel, restore scroll anchor + focus.
      const closingBlockId = panelUIBlock?.blockId ?? null;
      const headTopBefore = closingBlockId ? captureBlockHeadTop(closingBlockId) : null;
      dispatch({ type: 'DISMISS_TOP' });
      if (closingBlockId && shell.panel.uiBlockId !== closingBlockId) {
        void restoreDockedBlock(closingBlockId, headTopBefore);
      }
      return;
    }
    if ((event.metaKey || event.ctrlKey) && event.key === '\\') {
      event.preventDefault();
      dispatch({ type: 'TOGGLE_SIDEBAR' });
    }
  }

  /** Chat and Baca are header views; each starts at its own reading format. */
  function setReadingView(next: 'chat' | 'baca') {
    dispatch({ type: 'NAVIGATE', view: next });
  }

  async function select(id: string) {
    if (!ipc || id === selectedId) return;
    selectedId = id;
    const loaded = await ipc.getConversation(id);
    // A second selection may have landed while the first was in flight; only
    // the latest one paints (T3 R-07: stale responses never write).
    if (id !== selectedId) return;
    detail = loaded;
    stickToBottom = true;
    uiStateByBlock = {};
    uiSelectionByBlock = {};
    uiHydratedByRun = {};
    dispatch({ type: 'RESET_FOR_CONVERSATION' });
    // A conversation keeps its own lifecycle and run UI, so switching only
    // projects what that chat already has; it never resets or hydrates over it.
    await refreshRuns(id);
    if (id !== selectedId) return;
    await refreshReports(id);
    if (id !== selectedId) return;
    await hydrateConversation(id);
  }

  async function cancel() {
    if (!ipc || !run.runId) return;
    await ipc.cancelRun(run.runId);
  }

  function recordWebSearchOutput(runId: string, payload: unknown): void {
    const step = payload as { name?: string; output?: string };
    if (step?.name !== 'websearch') return;
    const { sources, unavailable } = sourcesFromOutput(step.output);
    if (unavailable) {
      unavailableByRun = { ...unavailableByRun, [runId]: true };
    } else {
      sourcesByRun = { ...sourcesByRun, [runId]: sources };
    }
  }

  function recordArtifactOutput(runId: string, payload: unknown): void {
    const step = payload as { name?: string; artifactRef?: string };
    if (!step?.artifactRef) return;
    const id = artifactIdFromRef(step.artifactRef);
    if (!id) return;
    const existing = artifactsByRun[runId] ?? [];
    if (!existing.includes(id)) {
      artifactsByRun = { ...artifactsByRun, [runId]: [...existing, id] };
    }
    const refresh =
      step.name === 'create_artifact' ||
      step.name === 'edit_artifact' ||
      step.name === 'rewrite_artifact';
    void ensureArtifact(id, refresh);
  }

  function recordSnapshotEvent(event: RunEvent): void {
    if (event.type === 'tool.executed') {
      recordWebSearchOutput(event.runId, event.payload);
      recordArtifactOutput(event.runId, event.payload);
      return;
    }
    if (event.type === 'tool.artifact' || event.type === 'artifact.rejected') {
      recordArtifactOutput(event.runId, event.payload);
      return;
    }
    if (event.type === 'ui.state') {
      const payload = (event.payload ?? {}) as { blockId?: unknown; patch?: unknown };
      if (
        typeof payload.blockId === 'string' &&
        payload.patch &&
        typeof payload.patch === 'object'
      ) {
        applyUIStatePatch(payload.blockId, payload.patch as Record<string, unknown>);
      }
    }
  }

  async function hydrateSources(conversationId = selectedId): Promise<void> {
    if (!ipc || !detail || detail.conversation.id !== conversationId) return;
    for (const message of detail.messages) {
      if (selectedId !== conversationId) return;
      if (message.role !== 'assistant' || !message.runId) continue;
      if (
        sourcesByRun[message.runId] &&
        artifactsByRun[message.runId] &&
        uiHydratedByRun[message.runId]
      ) {
        continue;
      }
      const snapshot = await ipc.getRunSnapshot(message.runId);
      if (selectedId !== conversationId) return;
      for (const event of snapshot.events) recordSnapshotEvent(event);
      uiHydratedByRun = { ...uiHydratedByRun, [message.runId]: true };
    }
  }

  // Report-owned events take the report path only: they refresh the task
  // list and populate the scoped report error/notice. They never reach a
  // ChatRun, so a failed draft cannot surface as a chat error (T3 R-02).
  function applyReportEvent(conversationId: string, event: RunEvent): void {
    // Standalone tasks own no conversation: resolve the per-task scope from
    // the run handle so error/notice/run flags land on the visible report.
    const task = generationTasks.find((item) => item.currentRunId === event.runId);
    const scope = reportScopeKey(conversationId, task ?? null);
    const payload = (event.payload ?? {}) as { message?: unknown; exhausted?: unknown };
    if (event.type === 'generation.budget' && payload.exhausted === true) {
      reportUIs = setReportNotice(reportUIs, scope, i18n.t('reportBudgetExhausted'));
    }
    if (event.type === 'run.failed') {
      const message =
        typeof payload.message === 'string' && payload.message ? payload.message : 'run failed';
      reportUIs = setReportError(reportUIs, scope, message);
      reportUIs = setReportRunActive(reportUIs, scope, false);
    } else if (event.type === 'run.cancelled' || event.type === 'run.completed') {
      reportUIs = setReportRunActive(reportUIs, scope, false);
    }
    void refreshReports(conversationId);
  }

  function isReportEvent(event: RunEvent): boolean {
    return event.type.startsWith('generation.') || reportRunIds.has(event.runId);
  }

  // Live events feed the ChatRun of the conversation they belong to, plus the
  // Diagnostics usage log. Restore replays go through run.restore instead, so
  // history is never double-counted. The owner is always explicit (#147): a
  // background stream must never write into the chat the reader is viewing.
  function applyEvent(conversationId: string, event: RunEvent): void {
    // Report runs have their own path: scoped error/notice plus a task-list
    // refresh, never a ChatRun write and never a chat settle (T3 R-02).
    if (isReportEvent(event)) {
      applyReportEvent(conversationId, event);
      return;
    }
    const owner = runStore.for(conversationId);
    owner.apply(event);
    // The first event adopts the run id (#134); mirror it so the settling edge
    // and Stop read the same id. A stale event cannot adopt over a new attempt.
    if (sendFor(conversationId).phase === 'submitting' && owner.runId) {
      dispatchLifecycle({ type: 'streamStarted', conversationId, runId: owner.runId });
    }
    recordSnapshotEvent(event);
    recordUsageEvent(event);
    if (event.type === 'tool.approval_required' && owner.approval) {
      notifyOnApproval(owner.approval);
      void refreshBadges();
    }
    if (event.type.startsWith('generation.')) void refreshReports(conversationId);
    if (
      event.type === 'run.completed' ||
      event.type === 'run.failed' ||
      event.type === 'run.cancelled'
    ) {
      void refreshBadges();
      void refreshReports(conversationId);
      settleTurn(conversationId, event.runId);
    }
  }

  function listenerFor(conversationId: string): (event: RunEvent) => void {
    return (event) => applyEvent(conversationId, event);
  }

  async function continueRun() {
    // ACP without proven continuation (#232) must never be continued here.
    if (!ipc || !interrupted || !canContinue(interrupted)) return;
    const original = interrupted;
    const conversationId = selectedId;
    const owner = runStore.for(conversationId);
    owner.begin();
    dispatchLifecycle({ type: 'submit', conversationId, optimisticMessageId: '' });
    const handle = await ipc.resumeRun(original.runId, listenerFor(conversationId));
    if (!owner.runId) owner.setRunId(handle.runId);
    await refreshRuns(conversationId);
  }

  function activateNewConversation(loaded: ConversationDetail) {
    setReadingView('chat');
    selectedId = loaded.conversation.id;
    detail = loaded;
    stickToBottom = true;
    uiStateByBlock = {};
    uiSelectionByBlock = {};
    uiHydratedByRun = {};
    dispatch({ type: 'RESET_FOR_CONVERSATION' });
    // A brand-new chat owns no run history, so no interrupted banner or report
    // card from the previous chat may linger.
    runs = [];
    generationTasks = [];
  }

  async function newChat() {
    if (!ipc) return;
    const created = await ipc.createConversation('p1', i18n.t('newTitle'), 'chat');
    conversations = [created, ...conversations];
    await refreshProjects();
    activateNewConversation(await ipc.getConversation(created.id));
  }

  async function estimateSelection(kind: 'mode' | 'model', value: string) {
    if (!modeIPC) return { estimatedTokens: 0, warn: false, estimated: true };
    return modeIPC.estimateSwitch({
      conversationId: selectedId,
      modelRef: kind === 'model' ? value : modelId,
      modeId: kind === 'mode' ? value : modeId,
    });
  }

  function selectChoice(kind: 'mode' | 'model', value: string) {
    if (kind === 'mode') modeId = value;
    else modelId = value;
  }

  function fillTemplate(text: string, templateModeId: string): void {
    draft = text;
    if (templateModeId && templateModeId !== modeId) {
      modeId = templateModeId;
    }
    void tick().then(() => composerRef?.focusInput());
  }

  // Go returns stable rejection codes; the UI owns the plain-language copy.
  function attachErrorNotice(cause: unknown): string {
    const message = cause instanceof Error ? cause.message : String(cause);
    if (message.includes('audio_too_large')) return i18n.t('audioTooLarge');
    if (message.includes('audio_unsupported')) return i18n.t('audioUnsupported');
    if (message.includes('image_heic')) return i18n.t('heicNotSupported');
    if (message.includes('image_too_large')) return i18n.t('imageTooLarge');
    if (message.includes('video_too_large')) return i18n.t('videoTooLarge');
    if (message.includes('video_unsupported')) return i18n.t('videoUnsupported');
    return i18n.t('imageUnsupported');
  }

  function refusalCopy(modality: string): string {
    if (modality === 'image') return i18n.t('mediaUnsupportedImage');
    if (modality === 'video') return i18n.t('mediaUnsupportedVideo');
    return i18n.t('mediaUnsupportedAudio');
  }

  // The Go send gate returns a stable code; all user-facing copy lives here.
  function handleSendError(cause: unknown) {
    const message = cause instanceof Error ? cause.message : String(cause);
    if (!message.includes('media_unsupported')) {
      dispatch({ type: 'SET_NOTICE', notice: message });
      return;
    }
    const raw = message.match(/modalities=([a-z,]+)/)?.[1] ?? '';
    const modalities = raw
      .split(',')
      .filter((m): m is Modality => m === 'image' || m === 'audio' || m === 'video');
    const selected = models.find((model) => model.id === (modelId || ''));
    const candidates = models
      .filter((model) => model.id !== selected?.id)
      .filter((model) => modalities.every((m) => capabilityOf(model, m) === 'supported'))
      .map((model) => model.id);
    dispatch({ type: 'SET_REFUSAL', refusal: { modalities, candidates } });
    dispatch({
      type: 'SET_NOTICE',
      notice: [...modalities.map(refusalCopy), i18n.t('chooseAnotherModel')].join(' '),
    });
  }

  function switchModelTo(id: string) {
    selectChoice('model', id);
    dispatch({ type: 'CLEAR_NOTICE' });
  }

  // Picker, paste and drop all converge here: one deduplicated list of typed
  // descriptors, with image bytes crossing IPC only for the latter two.
  function addAttachments(picked: Attachment[]) {
    const known = new Set(attachments.map((item) => item.id));
    attachments = [...attachments, ...picked.filter((item) => !known.has(item.id))];
  }

  async function attachFiles() {
    if (!ipc) return;
    try {
      addAttachments(await ipc.pickAttachments(selectedId));
      dispatch({ type: 'CLEAR_NOTICE' });
    } catch (cause) {
      dispatch({ type: 'SET_NOTICE', notice: attachErrorNotice(cause) });
    }
  }

  async function attachFileBytes(file: File) {
    if (!ipc) return;
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      addAttachments(await ipc.attachMedia(selectedId, file.name || 'clipboard.png', bytes));
      dispatch({ type: 'CLEAR_NOTICE' });
    } catch (cause) {
      dispatch({ type: 'SET_NOTICE', notice: attachErrorNotice(cause) });
    }
  }

  async function attachDroppedFiles(files: File[]) {
    const media = files.filter(
      (file) =>
        file.type.startsWith('image/') || file.type === 'video/mp4' || file.type === 'video/webm',
    );
    if (media.length === 0) {
      dispatch({ type: 'SET_NOTICE', notice: i18n.t('imageUnsupported') });
      return;
    }
    for (const file of media) await attachFileBytes(file);
  }

  function removeAttachment(id: string) {
    attachments = attachments.filter((item) => item.id !== id);
  }

  // A provider switch changes the adapter for the next run, not just the model.
  // Model loading never throws: an ACP adapter that cannot list keeps an empty
  // model identity instead of falling back to a synthetic placeholder.
  async function selectProfile(id: string) {
    providerId = id;
    dispatch({ type: 'CLEAR_NOTICE' });
    models = [];
    modelId = '';
    if (!id || !connectionIPC) return;
    try {
      models = await connectionIPC.listModels(id);
    } catch (cause) {
      // Surface the failure (e.g. ACP agent not signed in / binary missing)
      // instead of an silently empty model dropdown.
      const message = cause instanceof Error ? cause.message : String(cause);
      const profile = profiles.find((item) => item.id === id);
      const binary =
        (profile?.acpCommand ?? '').trim().split(/\s+/)[0] ||
        acpCatalog.find((entry) => entry.name === (profile?.acpAdapter ?? '').trim().toLowerCase())
          ?.binary ||
        (profile?.acpAdapter ?? '').trim() ||
        '';
      dispatch({
        type: 'SET_NOTICE',
        notice: connectionResultMessage(
          {
            ok: false,
            code: /not found/i.test(message) ? 'acp_binary_missing' : undefined,
            message,
          },
          (key) => i18n.t(key),
          binary,
        ),
      });
      return;
    }
    // A profile's configured ACP model wins over the first listed model.
    const wanted = (profiles.find((item) => item.id === id)?.acpModel ?? '').trim();
    modelId = wanted && models.some((item) => item.id === wanted) ? wanted : (models[0]?.id ?? '');
  }

  // Onboarding and Settings › Connections mutate profiles behind the shell's
  // back. Re-read them and keep a valid selection so the next send uses the
  // profile the user just created instead of a stale or deleted ID (#139).
  async function refreshConnections() {
    const connections = connectionIPC;
    if (!connections) return;
    profiles = await safe(() => connections.listProfiles(), profiles);
    acpCatalog = await safe(() => connections.listACPAgentCatalog(), acpCatalog);
    if (!profiles.some((profile) => profile.id === providerId)) {
      providerId = profiles[0]?.id ?? '';
      models = [];
      modelId = '';
    }
    if (!providerId) return;
    models = await safe(() => connections.listModels(providerId), []);
    if (!models.some((item) => item.id === modelId)) {
      modelId = models[0]?.id ?? '';
    }
  }

  async function send(text: string) {
    if (!ipc || !detail || run.streaming || isSendBusy(lifecycle)) return;
    if (!providerId) {
      dispatch({ type: 'SET_NOTICE', notice: i18n.t('connectProviderFirst') });
      return;
    }
    dispatch({ type: 'CLEAR_NOTICE' });
    const refs = modelId || '';
    const model = models.find((item) => item.id === refs);
    const media = attachments.filter(
      (item): item is Attachment & { kind: Modality } => item.kind !== 'document',
    );
    const mediaIds = media.map((item) => item.id);
    const paths = attachments
      .filter((item) => item.kind === 'document')
      .map((item) => item.path ?? item.id);
    // Unknown support is not a refusal: the run proceeds with a gentle notice.
    if (media.some((item) => capabilityOf(model, item.kind) === 'unknown')) {
      dispatch({ type: 'SET_NOTICE', notice: i18n.t('mediaUnknownNotice') });
    }
    const conversationId = selectedId;
    const optimisticMessageId = `local-${Date.now()}`;
    const userMessage = {
      id: optimisticMessageId,
      conversationId,
      role: 'user' as const,
      text,
      media: media.length > 0 ? media : undefined,
      createdAt: new Date().toISOString(),
    };
    detail.messages = [...detail.messages, userMessage];
    // Read the placeholder state before the run: the run may replace `detail`
    // with the renamed conversation before the stream settles, which would make
    // a post-hoc check always false.
    const autoTitled = isPlaceholderTitle(detail.conversation.title);
    // Every write names the conversation the attempt belongs to, so a switch
    // while `startRun` is pending cannot land in another chat's run UI.
    const owner = runStore.for(conversationId);
    owner.begin();
    dispatchLifecycle({ type: 'submit', conversationId, optimisticMessageId });
    // The send is accepted from the composer's point of view as soon as the
    // run begins; a refused send puts the attachments back for a retry.
    const pendingAttachments = attachments;
    const pendingSkills = selectedSkills;
    attachments = [];
    selectedSkills = [];
    try {
      const handle = await ipc.startRun(
        {
          conversationId,
          text,
          modelRef: refs,
          modeId,
          providerId,
          attachments: paths,
          mediaIds,
          skillIds: pendingSkills,
        },
        listenerFor(conversationId),
      );
      // The run id arrived with the stream's first event; this is only a
      // fallback for a stream that produced none.
      if (!owner.runId) owner.setRunId(handle.runId);
    } catch (cause) {
      // A refused send rolls back only the optimistic turn this attempt made;
      // the attachments stay so a one-click switch can retry immediately.
      if (detail.conversation.id === conversationId) {
        detail.messages = rollbackOptimistic(detail.messages, optimisticMessageId);
        attachments = pendingAttachments;
        selectedSkills = pendingSkills;
      }
      const message = cause instanceof Error ? cause.message : String(cause);
      owner.sendFailed(message);
      dispatchLifecycle({ type: 'refused', conversationId, message });
      handleSendError(cause);
      return;
    }
    if (autoTitled) void refreshAutoTitle(conversationId);
  }

  // The first turn auto-titles a conversation still on the localized
  // placeholder (ticket #138). Go persists the rename through the canonical
  // path before the run returns; refresh the read models without disturbing
  // the streamed answer.
  async function refreshAutoTitle(id: string) {
    if (!ipc) return;
    try {
      const refreshed = await ipc.getConversation(id);
      if (detail?.conversation.id === id) {
        detail = { ...detail, conversation: refreshed.conversation };
      }
      conversations = conversations.map((c) => (c.id === id ? refreshed.conversation : c));
    } catch {
      // A title refresh must never surface as a send failure.
    }
  }

  function getUIData(ref: string, limit: number) {
    if (!ipc) return Promise.resolve({ ref, rows: [], truncated: false });
    return ipc.getUIData(ref, limit);
  }

  // A committed view-local change is persisted as a small event, never sent to
  // the model. The debounce lives in UIBlock; this is only the typed IPC call.
  function selectUIDatum(
    blockId: string,
    selection: import('./lib/types').ProvenanceSelection | null,
  ): void {
    uiSelectionByBlock = { ...uiSelectionByBlock, [blockId]: selection };
  }

  function applyUIStatePatch(blockId: string, patch: Record<string, unknown>): void {
    uiStateByBlock = {
      ...uiStateByBlock,
      [blockId]: { ...(uiStateByBlock[blockId] ?? {}), ...patch },
    };
  }

  function resolvedUIBlock(block: import('./lib/types').UIBlock): import('./lib/types').UIBlock {
    if (!block.spec) return block;
    const overrides = uiStateByBlock[block.blockId];
    if (!overrides) return block;
    return {
      ...block,
      spec: { ...block.spec, state: { ...(block.spec.state ?? {}), ...overrides } },
    };
  }

  function findUIBlock(blockId: string | null): import('./lib/types').UIBlock | null {
    if (!blockId) return null;
    const live = run.blocks.find((item) => item.blockId === blockId);
    if (live) return resolvedUIBlock(live);
    for (const message of detail?.messages ?? []) {
      const saved = message.blocks?.find((item) => item.blockId === blockId);
      if (saved) return resolvedUIBlock(saved);
    }
    return null;
  }

  function owningRunId(blockId: string): string | undefined {
    if (run.runId && run.blocks.some((item) => item.blockId === blockId)) {
      return run.runId;
    }
    const owner = detail?.messages.find(
      (message) => message.runId && message.blocks?.some((item) => item.blockId === blockId),
    );
    if (owner?.runId) return owner.runId;
    return run.runId || runs.find((record) => record.conversationId === selectedId)?.runId;
  }

  function citeSourceForBlock(blockId: string, url: string): void {
    const owner = detail?.messages.find((message) =>
      message.blocks?.some((item) => item.blockId === blockId),
    );
    if (owner && !streamedVisible) {
      citeSourceByUrl(owner.id, sourcesByRun[owner.runId ?? ''] ?? [], url);
      return;
    }
    if (run.blocks.some((item) => item.blockId === blockId)) {
      citeSourceByUrl(`live:${selectedId}`, run.sources, url);
      return;
    }
    if (owner) {
      citeSourceByUrl(owner.id, sourcesByRun[owner.runId ?? ''] ?? [], url);
    }
  }

  function isHistoricalBlock(blockId: string): boolean {
    const index = threadMessages.findIndex((item) =>
      item.blocks?.some((b) => b.blockId === blockId),
    );
    return index >= 0 && index < threadMessages.length - 1;
  }

  function saveUIState(blockId: string, patch: Record<string, unknown>) {
    applyUIStatePatch(blockId, patch);
    if (!ipc) return;
    const runId = owningRunId(blockId);
    if (!runId) return;
    void ipc.saveUIState(runId, blockId, patch).catch(() => {});
  }

  async function compactNow() {
    if (!ipc || !selectedId) return;
    const record = await ipc.compactConversation(selectedId);
    compactionSummary = record.summary;
  }

  async function exportConversationById(conversationId: string) {
    if (!ipc || !conversationId) return;
    dispatch({ type: 'CLOSE_MENU' });
    const result = await ipc.exportConversation(conversationId);
    if (result.path) exportPath = result.markdownPath;
  }

  async function exportConversation() {
    return exportConversationById(selectedId);
  }

  // Built-in slash commands from the "/" popover run shell actions directly,
  // never the model (#180). /new keeps the current workspace project.
  async function runBuiltin(id: 'compact' | 'export' | 'new'): Promise<void> {
    if (id === 'compact') {
      await compactNow();
    } else if (id === 'export') {
      await exportConversation();
    } else {
      await newChat();
    }
  }

  function toggleSkill(name: string): void {
    selectedSkills = toggleSelected(selectedSkills, name);
  }

  async function loadSkillDetail(name: string): Promise<SkillDetail> {
    if (!ipc) throw new Error('no ipc');
    return ipc.getSkill(name);
  }

  async function saveSkillContent(name: string, content: string): Promise<void> {
    if (!ipc) return;
    await ipc.saveSkill(name, content);
    await refreshSkills();
  }

  async function deleteSkillPack(name: string): Promise<void> {
    if (!ipc) return;
    await ipc.deleteSkill(name);
    selectedSkills = selectedSkills.filter((s) => s !== name);
    await refreshSkills();
  }

  async function setGlobalAgents(include: boolean): Promise<void> {
    if (!ipc || skillsToggleBusy) return;
    // Optimistic: flip now so the controlled checkbox never looks frozen
    // while the IPC round-trip runs; revert if the write fails.
    const previous = skillSettings?.includeGlobalAgents ?? false;
    if (skillSettings) skillSettings = { ...skillSettings, includeGlobalAgents: include };
    skillsToggleBusy = true;
    try {
      await ipc.setSkillsIncludeGlobalAgents(include);
      await refreshSkills();
    } catch {
      if (skillSettings) skillSettings = { ...skillSettings, includeGlobalAgents: previous };
    } finally {
      skillsToggleBusy = false;
    }
  }

  async function trustSkillRoot(root: string): Promise<void> {
    if (!ipc) return;
    await ipc.trustSkillRoot(root);
    await refreshSkills();
  }

  async function untrustSkillRoot(root: string): Promise<void> {
    if (!ipc) return;
    await ipc.untrustSkillRoot(root);
    await refreshSkills();
  }

  type ReportCreateRequest = {
    title: string;
    prompt: string;
    projectId: string;
    outline: { id: string; title: string; requirements: string }[];
    budgetTokens: number;
  };

  // Creates are scoped to the visible report scope and report success back so
  // the form resets only after the task exists (T3 R-09). A missing provider
  // is refused up front; there is no 'gpt-test' fallback in the report path.
  // With no chat selected the task is standalone (conversationId '').
  async function createReport(req: ReportCreateRequest): Promise<boolean> {
    const owner = selectedId || standaloneReportScope;
    if (!ipc) return false;
    if (!providerId) {
      reportUIs = setReportError(reportUIs, owner, i18n.t('connectProviderFirst'));
      return false;
    }
    reportUIs = setReportCreating(reportUIs, owner, true);
    reportUIs = setReportError(reportUIs, owner, '');
    try {
      await ipc.startGeneration({
        conversationId: selectedId,
        projectId: req.projectId || undefined,
        title: req.title,
        prompt: req.prompt,
        outline: req.outline,
        budgetTokens: req.budgetTokens,
        modelRef: modelId || undefined,
        providerId,
      });
      await refreshReports(selectedId);
      return true;
    } catch (cause) {
      reportUIs = setReportError(
        reportUIs,
        owner,
        cause instanceof Error ? cause.message : String(cause),
      );
      return false;
    } finally {
      reportUIs = setReportCreating(reportUIs, owner, false);
    }
  }

  // Streaming promises stay pending until a terminal event; section events
  // arrive through applyEvent while the buttons remain usable.
  function draftReport(action: 'approve' | 'resume') {
    const task = activeReport;
    if (!ipc || !task) return;
    const owner = reportScopeKey(selectedId, task);
    reportUIs = setReportRunActive(reportUIs, owner, true);
    reportUIs = setReportError(reportUIs, owner, '');
    const pending =
      action === 'approve'
        ? ipc.approveOutline(task.id, listenerFor(task.conversationId))
        : ipc.resumeGeneration(task.id, listenerFor(task.conversationId));
    void Promise.resolve(pending)
      .then((handle) => {
        if (handle?.runId) knownReportRunIds.add(handle.runId);
      })
      .catch((cause) => {
        reportUIs = setReportError(
          reportUIs,
          owner,
          cause instanceof Error ? cause.message : String(cause),
        );
      })
      .finally(() => {
        reportUIs = setReportRunActive(reportUIs, owner, false);
        void refreshReports(owner);
      });
  }

  // Pause and Cancel share one in-flight guard per conversation: both buttons
  // stay disabled until the first one lands, so a double click cannot issue
  // two settles for the same task (T3 R-08).
  async function settleReport(kind: 'pause' | 'cancel') {
    const task = activeReport;
    if (!ipc || !task) return;
    const owner = reportScopeKey(selectedId, task);
    if (reportUIFor(reportUIs, owner).acting) return;
    reportUIs = setReportActing(reportUIs, owner, true);
    reportUIs = setReportError(reportUIs, owner, '');
    try {
      if (kind === 'pause') await ipc.pauseGeneration(task.id);
      else await ipc.cancelGeneration(task.id);
      await refreshReports(owner);
    } catch (cause) {
      reportUIs = setReportError(
        reportUIs,
        owner,
        cause instanceof Error ? cause.message : String(cause),
      );
    } finally {
      reportUIs = setReportActing(reportUIs, owner, false);
    }
  }

  function pauseReport() {
    void settleReport('pause');
  }

  function cancelReport() {
    void settleReport('cancel');
  }

  // Editing commands append immutable versions; the section list is reloaded
  // from the canonical task after each one so the UI shows the newest version.
  // A stale-section conflict (#276) shows the conflict copy and reloads too:
  // the writer sees the newest content and can retry from it.
  async function reportEdit(action: () => Promise<void>, owner = selectedId) {
    if (!ipc) return;
    reportUIs = setReportEditBusy(reportUIs, owner, true);
    reportUIs = setReportError(reportUIs, owner, '');
    try {
      await action();
      await refreshReports(owner);
    } catch (cause) {
      const failure = reportEditFailure(cause, i18n.t('reportSectionConflict'));
      reportUIs = setReportError(reportUIs, owner, failure.message);
      if (failure.reload) await refreshReports(owner);
    } finally {
      reportUIs = setReportEditBusy(reportUIs, owner, false);
    }
  }

  function approveReportSection(sectionId: string, revision: number) {
    const task = activeReport;
    const client = ipc;
    if (!client || !task) return;
    void reportEdit(
      () => client.approveSection(task.id, sectionId, revision),
      reportScopeKey(selectedId, task),
    );
  }

  function regenerateReportSection(sectionId: string, revision: number) {
    const task = activeReport;
    const client = ipc;
    if (!client || !task) return;
    void reportEdit(
      () => client.regenerateSection(task.id, sectionId, revision),
      reportScopeKey(selectedId, task),
    );
  }

  function rewriteReportSection(req: {
    sectionId: string;
    old: string;
    next: string;
    revision: number;
  }) {
    const task = activeReport;
    const client = ipc;
    if (!client || !task) return;
    void reportEdit(
      () => client.rewriteSelection(task.id, req.sectionId, req.old, req.next, req.revision),
      reportScopeKey(selectedId, task),
    );
  }

  function continueReportSection(req: {
    sectionId: string;
    instruction: string;
    revision: number;
  }) {
    const task = activeReport;
    const client = ipc;
    if (!client || !task) return;
    void reportEdit(
      () => client.continueSection(task.id, req.sectionId, req.instruction, req.revision),
      reportScopeKey(selectedId, task),
    );
  }

  function exportReport() {
    const task = activeReport;
    const client = ipc;
    if (!client || !task) return;
    const owner = reportScopeKey(selectedId, task);
    void reportEdit(async () => {
      const result = await client.exportReport(task.id);
      reportUIs = setReportNotice(
        reportUIs,
        owner,
        `${result.ref} — ${i18n.t('reportVersion')} ${result.version}`,
        result.artifactId,
      );
    }, owner);
  }

  function openReportExport() {
    const id = reportUI.exportArtifactId;
    if (id) void openArtifactById(id);
  }

  function selectReportTask(taskId: string) {
    reportSelection = { ...reportSelection, [selectedId]: taskId };
  }

  async function deleteReport(taskId: string) {
    const client = ipc;
    if (!client) return;
    const task = generationTasks.find((item) => item.id === taskId);
    const owner = reportScopeKey(selectedId, task ?? null);
    try {
      await client.deleteGenerationTask(taskId);
      await refreshReports(owner);
    } catch (cause) {
      reportUIs = setReportError(
        reportUIs,
        owner,
        cause instanceof Error ? cause.message : String(cause),
      );
    }
  }

  function extendReportBudget(req: { taskId: string; additionalTokens: number }) {
    const client = ipc;
    if (!client) return;
    const task = generationTasks.find((item) => item.id === req.taskId);
    const owner = reportScopeKey(selectedId, task ?? null);
    void reportEdit(async () => {
      await client.extendBudget(req.taskId, req.additionalTokens);
      await refreshReports(owner);
    }, owner);
  }

  async function search() {
    if (!ipc) return;
    searched = true;
    searchResults = await ipc.searchConversations(searchQuery.trim(), 20);
  }

  async function openResult(result: SearchResult) {
    setReadingView('chat');
    await select(result.conversationId);
  }

  function startRename() {
    if (!detail) return;
    dispatch({ type: 'START_RENAME', draft: detail.conversation.title });
  }

  // Rename works for ANY conversation (header form or Recent ⋯ menu), not
  // only the open one; read models update only when the target is open.
  async function renameConversationById(conversationId: string, title: string): Promise<void> {
    if (!ipc) return;
    const updated = await ipc.renameConversation(conversationId, title);
    conversations = conversations.map((c) => (c.id === updated.id ? updated : c));
    if (detail?.conversation.id === updated.id) {
      detail = { ...detail, conversation: updated };
    }
    searchResults = searchResults.map((r) =>
      r.conversationId === updated.id ? { ...r, title: updated.title } : r,
    );
  }

  async function saveRename(event: SubmitEvent) {
    event.preventDefault();
    if (!ipc || !detail) return;
    const title = renameDraft.trim();
    if (!title) return;
    await renameConversationById(detail.conversation.id, title);
    dispatch({ type: 'EDIT_SUCCEEDED' });
  }

  async function saveMove() {
    if (!ipc || !detail) return;
    const updated = await ipc.moveConversation(
      detail.conversation.id,
      shell.conversationEdit.projectId,
    );
    detail = { ...detail, conversation: updated };
    conversations = conversations.map((c) => (c.id === updated.id ? updated : c));
    dispatch({ type: 'EDIT_SUCCEEDED' });
  }

  // Deletion is always confirmed by the user, never inferred or automatic.
  // The header menu deletes the open conversation; the Recent ⋯ menu passes
  // its own target. confirmDelete already handles any target.
  function askDelete(target?: Conversation) {
    const conversation = target ?? detail?.conversation;
    if (!conversation) return;
    dispatch({ type: 'ASK_DELETE', target: conversation });
  }

  function cancelDelete() {
    dispatch({ type: 'CANCEL_EDIT' });
  }

  async function refreshSearch() {
    if (!ipc || !searched || !searchQuery.trim()) {
      searchResults = [];
      return;
    }
    searchResults = await ipc.searchConversations(searchQuery.trim(), 20);
  }

  async function confirmDelete() {
    const client = ipc;
    const target = deleteTarget;
    if (!client || !target) return;
    try {
      await client.deleteConversation(target.id);
    } catch {
      dispatch({ type: 'DELETE_FAILED', error: i18n.t('deleteConversationFailed') });
      return;
    }
    dispatch({ type: 'DELETE_SUCCEEDED' });
    // Drop every read model owned by the conversation before the next paint.
    const removedRuns = runs
      .filter((record) => record.conversationId === target.id)
      .map((record) => record.runId);
    for (const runId of removedRuns) seenRuns.delete(runId);
    runs = runs.filter((record) => record.conversationId !== target.id);
    generationTasks = generationTasks.filter((task) => task.conversationId !== target.id);
    searchResults = searchResults.filter((result) => result.conversationId !== target.id);
    delete badges[target.id];
    // A deleted conversation takes its run UI, send lifecycle and report UI with it.
    runStore.forget(target.id);
    reportUIs = forgetReportUI(reportUIs, target.id);
    if (target.id in reportSelection) {
      const { [target.id]: _goneReport, ...keptSelection } = reportSelection;
      reportSelection = keptSelection;
    }
    if (target.id in lifecycles) {
      const { [target.id]: _gone, ...rest } = lifecycles;
      lifecycles = rest;
    }
    const recent = await safe(() => client.listRecentConversations('', 50), {
      items: [] as Conversation[],
      nextCursor: '',
    });
    conversations = recent.items;
    if (target.id === selectedId) {
      const next = conversations[0];
      selectedId = next?.id ?? '';
      detail = next ? await safe(() => client.getConversation(next.id), null) : null;
      await refreshRuns();
      await refreshReports();
      if (next) await hydrateConversation(next.id);
    }
    await refreshBadges();
    await refreshProjects();
    await refreshSearch();
  }
</script>

<svelte:window onkeydown={shortcut} onclick={() => dispatch({ type: 'CLOSE_MENU' })} />

<div class="shell">
  <Sidebar
    {collapsed}
    {view}
    {conversations}
    {projects}
    {projectFilter}
    {selectedId}
    {badges}
    instant={view === 'baca'}
    onnewchat={() => void newChat()}
    onnavigate={(next) => dispatch({ type: 'NAVIGATE', view: next })}
    onselect={(id) => void select(id)}
    onfilter={(next) => (projectFilter = next)}
    ontogglecollapse={() => dispatch({ type: 'TOGGLE_SIDEBAR' })}
    onrenameconversation={(id, title) => void renameConversationById(id, title)}
    onmoveconversation={(id, projectId) => void moveConversationToProject(id, projectId)}
    ondeleteconversation={(conversation) => askDelete(conversation)}
    onexportconversation={(id) => void exportConversationById(id)}
  />

  <main class={['panel', { hidden: panelArtifact && panelState === 'fullscreen' }]}>
    {#if (view === 'chat' || view === 'baca') && isEmpty}
      <CursorField />
    {/if}
    {#if view === 'chat' || view === 'baca'}
      <header class="top">
        <div class="title-block">
          <h1 data-testid="conversation-title">
            {detail?.conversation.title ?? i18n.t('newChat')}
          </h1>
          <span class="mode"
            >{modeLabel(
              modes.find((m) => m.id === modeId),
              i18n.locale,
            )}</span
          >
        </div>
        <div class="actions">
          <div class="segmented view-switch" role="group" aria-label={i18n.t('readingView')}>
            <button
              data-testid="view-chat"
              aria-pressed={readingView === 'chat'}
              onclick={() => setReadingView('chat')}
              ><Icon name="chat" size={15} />{i18n.t('chatView')}</button
            >
            <button
              data-testid="view-baca"
              aria-pressed={readingView === 'baca'}
              onclick={() => setReadingView('baca')}
              ><Icon name="book" size={15} />{i18n.t('bacaView')}</button
            >
          </div>
          <div class="segmented icons format-bar" role="group" aria-label={i18n.t('readingFormat')}>
            <button
              data-testid="format-one"
              aria-pressed={format === 'one'}
              aria-label={i18n.t('formatOne')}
              title={i18n.t('formatOne')}
              onclick={() => dispatch({ type: 'SET_FORMAT', format: 'one' })}
              ><Icon name="layoutOne" size={16} /></button
            >
            <button
              data-testid="format-two-below"
              aria-pressed={format === 'twoBelow'}
              aria-label={i18n.t('formatTwoBelow')}
              title={i18n.t('formatTwoBelow')}
              onclick={() => dispatch({ type: 'SET_FORMAT', format: 'twoBelow' })}
              ><Icon name="layoutTwo" size={16} /></button
            >
            <button
              data-testid="format-side-by-side"
              aria-pressed={format === 'sideBySide'}
              aria-label={i18n.t('formatSideBySide')}
              title={i18n.t('formatSideBySide')}
              onclick={() => dispatch({ type: 'SET_FORMAT', format: 'sideBySide' })}
              ><Icon name="layoutSide" size={16} /></button
            >
          </div>
          <select
            class="provider-select"
            data-testid="provider-select"
            aria-label={i18n.t('provider')}
            title={i18n.t('provider')}
            value={providerId}
            onchange={(event) => void selectProfile(event.currentTarget.value)}
          >
            {#each profiles as profile (profile.id)}
              {@const missing = acpMissingEntry(profile)}
              <option value={profile.id} disabled={missing !== undefined}>
                {profile.displayName}{missing
                  ? ` — ${i18n.t('acpNotInstalled').replace('{binary}', missing.binary)}`
                  : ''}
              </option>
            {/each}
          </select>
          <button
            class="icon-button"
            data-testid="toggle-theme"
            aria-label={i18n.t('theme')}
            title={i18n.t('theme')}
            onclick={() => theme.toggle()}
          >
            <Icon name={theme.theme === 'dark' ? 'sun' : 'moon'} size={17} />
          </button>
          <button
            class="icon-button lang"
            data-testid="toggle-language"
            aria-label={`${i18n.t('language')}: ${i18n.locale === 'id' ? i18n.t('indonesian') : i18n.t('english')}`}
            title={i18n.t('language')}
            onclick={() => i18n.toggle()}
          >
            {i18n.locale === 'id' ? 'ID' : 'EN'}
          </button>
          <div class="menu-wrap">
            <button
              class="icon-button"
              data-testid="conversation-menu"
              aria-label={i18n.t('conversationActions')}
              title={i18n.t('conversationActions')}
              aria-haspopup="menu"
              aria-expanded={menuOpen}
              onclick={(event) => {
                event.stopPropagation();
                dispatch({ type: 'TOGGLE_MENU' });
              }}><Icon name="dots" size={18} /></button
            >
            {#if menuOpen}
              <div class="menu" role="menu">
                <button role="menuitem" data-testid="rename-button" onclick={startRename}
                  ><Icon name="pencil" size={16} />{i18n.t('rename')}</button
                >
                <button
                  role="menuitem"
                  data-testid="move-button"
                  onclick={() =>
                    dispatch({
                      type: 'TOGGLE_MOVE',
                      projectId: detail?.conversation.projectId ?? '',
                    })}
                >
                  <Icon name="folder" size={16} />{i18n.t('move')}
                </button>
                {#if hasFolder}
                  <button
                    role="menuitem"
                    data-testid="open-folder"
                    onclick={() => dispatch({ type: 'CLOSE_MENU' })}
                  >
                    <Icon name="expand" size={16} />{i18n.t('openFolder')}
                  </button>
                {/if}
                <button
                  role="menuitem"
                  data-testid="export-conversation"
                  onclick={() => void exportConversation()}
                >
                  <Icon name="file" size={16} />{i18n.t('exportConversation')}
                </button>
                <button
                  role="menuitem"
                  class="danger"
                  data-testid="delete-button"
                  onclick={() => askDelete()}
                >
                  <Icon name="trash" size={16} />{i18n.t('deleteConversation')}
                </button>
              </div>
            {/if}
          </div>
        </div>
      </header>

      {#if renaming}
        <form class="inline-edit" onsubmit={saveRename}>
          <input
            data-testid="rename-input"
            value={renameDraft}
            oninput={(event) =>
              dispatch({ type: 'DRAFT_RENAME', draft: event.currentTarget.value })}
            aria-label={i18n.t('rename')}
          />
          <button type="submit" class="primary" data-testid="rename-save">{i18n.t('save')}</button>
          <button
            type="button"
            data-testid="rename-cancel"
            onclick={() => dispatch({ type: 'CANCEL_EDIT' })}>{i18n.t('cancel')}</button
          >
        </form>
      {/if}
      {#if moving}
        <div class="inline-edit" data-testid="move-editor">
          <select
            data-testid="move-select"
            value={moveProject}
            onchange={(event) =>
              dispatch({ type: 'DRAFT_MOVE', projectId: event.currentTarget.value })}
            aria-label={i18n.t('project')}
          >
            <option value="">{i18n.t('noProject')}</option>
            {#each projects as project (project.id)}
              <option value={project.id}>{project.name}</option>
            {/each}
          </select>
          <button class="primary" data-testid="move-save" onclick={() => void saveMove()}
            >{i18n.t('save')}</button
          >
          <button data-testid="move-cancel" onclick={() => dispatch({ type: 'CANCEL_EDIT' })}
            >{i18n.t('cancel')}</button
          >
        </div>
      {/if}
      <div class="thread" data-testid="thread" bind:this={threadEl} onscroll={trackThreadScroll}>
        {#if interrupted}
          <InterruptedRun run={interrupted} onContinue={() => void continueRun()} />
        {/if}

        <div
          class="reading-column"
          data-testid="reading-column"
          data-view={readingView}
          data-format={format}
        >
          {#if isEmpty}
            <EmptyState
              prompts={examplePrompts}
              {modes}
              activeModeId={modeId}
              onsuggest={(text) => void send(text)}
              onTemplateSelect={fillTemplate}
            />
          {/if}

          {#each threadMessages as message (message.id)}
            {#if message.tools && message.tools.length > 0}
              <!-- Intermediate Turn (#233): its thinking, text, tool calls and
                   results render separately, in canonical order, never as an
                   extra Answer heading or user bubble. -->
              <div class="answer-group turn-group" data-testid="intermediate-turn">
                {#if message.reasoning}
                  <ReasoningTrace text={message.reasoning} />
                {/if}
                {#if (message.text ?? '').trim() !== ''}
                  <AnswerText text={message.text} />
                {/if}
                <TurnTools tools={message.tools} />
              </div>
            {:else if message.role === 'assistant'}
              {@const panel = sourcePanels[message.id] ?? { open: false, highlight: 0 }}
              {@const messageArtifacts = artifactsForMessage(message)}
              <div class="answer-group" data-testid="answer-group" data-format={format}>
                {#if message.blocks && message.blocks.length > 0}
                  <div class="visual-grid" data-testid="visual-grid" data-format={format}>
                    {#each message.blocks as block (block.blockId)}
                      <UIBlock
                        block={resolvedUIBlock(block)}
                        {getUIData}
                        expanded={panelUIBlock?.blockId === block.blockId}
                        actionsDisabled={run.streaming || isSendBusy(lifecycle)}
                        historicalTurn={isHistoricalBlock(block.blockId)}
                        selectedDatum={uiSelectionByBlock[block.blockId] ?? null}
                        onSelectDatum={selectUIDatum}
                        onStateDraft={applyUIStatePatch}
                        onStateCommit={saveUIState}
                        onExpand={() => void openUIBlockInWorkbench(block.blockId)}
                        onCollapse={() => void closePanel()}
                        onOpenArtifact={(id) => void openArtifactById(id)}
                        onCiteUrl={(url) =>
                          citeSourceByUrl(message.id, sourcesByRun[message.runId ?? ''] ?? [], url)}
                        onContinueTurn={(prompt) => send(prompt)}
                      />
                    {/each}
                  </div>
                {/if}
                {#each messageArtifacts as item (item.id)}
                  <InlineArtifact
                    artifact={item}
                    inPanel={panelArtifact?.id === item.id}
                    slotsFull={item.status === 'ok' &&
                      panelArtifact?.id !== item.id &&
                      !liveInlineIds.has(item.id)}
                    onOpenPanel={openPanel}
                    onClosePanel={closePanel}
                    onActivate={(id) => (activatedArtifactId = id)}
                    onRecover={(id) => void recoverArtifact(id)}
                    onOpenWindow={(uri) => void openArtifactWindow(uri)}
                    onSuggestPrompt={(prompt) => void send(prompt)}
                    onLiveChange={setInlineLive}
                  />
                {/each}
                <article
                  class="message answer"
                  data-testid="assistant-answer"
                  role="group"
                  aria-label="Sasmita"
                  onmouseenter={() => (hoveredAnswer = message.id)}
                  onmouseleave={() => (hoveredAnswer = '')}
                >
                  <h2 class="answer-title" data-testid="answer-title">{i18n.t('answer')}</h2>
                  {#if message.reasoning}
                    <ReasoningTrace text={message.reasoning} />
                  {/if}
                  <AnswerText
                    text={message.text}
                    sources={sourcesByRun[message.runId ?? ''] ?? []}
                    enableConcepts={readingView === 'baca'}
                    onCite={(n) => citeSource(message.id, n)}
                    onArtifact={(id) => void openArtifactById(id)}
                  />
                  <Sources
                    sources={sourcesByRun[message.runId ?? ''] ?? []}
                    unavailable={unavailableByRun[message.runId ?? ''] ?? false}
                    open={panel.open}
                    highlight={panel.highlight}
                    ontoggle={() => toggleSources(message.id)}
                  />
                  <Usage
                    usage={message.usage ?? null}
                    alwaysShow={usageSettings.alwaysShow}
                    open={hoveredAnswer === message.id}
                  />
                </article>
              </div>
            {:else}
              <article
                class="message user"
                data-testid="user-message"
                role="group"
                aria-label={i18n.t('you')}
              >
                {#if message.media && message.media.length > 0}
                  <div class="bubble-media" data-testid="bubble-media">
                    {#each message.media.filter((item) => item.kind === 'image') as image (image.id)}
                      <button
                        type="button"
                        class="bubble-image-open"
                        data-testid="bubble-image-open"
                        aria-label={`${i18n.t('imageLightbox')}: ${image.name}`}
                        onclick={() => dispatch({ type: 'OPEN_LIGHTBOX', attachment: image })}
                      >
                        <img
                          data-testid="bubble-image"
                          src={image.previewUrl ?? ''}
                          alt={image.name}
                          loading="lazy"
                          use:mediaVisibility={image.previewUrl ?? ''}
                        />
                      </button>
                    {/each}
                    {#each message.media.filter((item) => item.kind === 'audio') as audio (audio.id)}
                      <audio
                        class="bubble-audio"
                        data-testid="bubble-audio"
                        controls
                        preload="metadata"
                        src={audio.previewUrl ?? ''}
                        aria-label={`${i18n.t('audioPlayer')}: ${audio.name}`}
                      ></audio>
                    {/each}
                    {#each message.media.filter((item) => item.kind === 'video') as video (video.id)}
                      <VideoBubble attachment={video} />
                    {/each}
                  </div>
                {/if}
                <p>{message.text}</p>
              </article>
            {/if}
          {/each}

          {#if spotArtifact}
            <InlineArtifact
              artifact={spotArtifact}
              inPanel={panelArtifact?.id === spotArtifact.id}
              slotsFull={spotArtifact.status === 'ok' &&
                panelArtifact?.id !== spotArtifact.id &&
                !liveInlineIds.has(spotArtifact.id)}
              onOpenPanel={openPanel}
              onClosePanel={closePanel}
              onActivate={(id) => (activatedArtifactId = id)}
              onRecover={(id) => void recoverArtifact(id)}
              onOpenWindow={(uri) => void openArtifactWindow(uri)}
              onSuggestPrompt={(prompt) => void send(prompt)}
              onLiveChange={setInlineLive}
            />
          {/if}

          {#if run.artifactRejection}
            {@const rejection = run.artifactRejection}
            <div class="artifact-rejection" data-testid="artifact-rejection" role="status">
              <span class="rejection-title"
                >{i18n.t('artifactRevisionFailed')} ({rejection.attempts}×)</span
              >
              <span class="rejection-reason" data-testid="artifact-rejection-reason"
                >{rejection.reason}</span
              >
            </div>
          {/if}

          {#if run.streaming}
            <Activity
              status={run.status}
              cancelling={run.cancelling}
              steps={run.steps}
              elapsedSeconds={run.elapsedSeconds}
              onCancel={() => void cancel()}
            />
          {/if}
          {#if streamedVisible}
            {@const livePanelKey = `live:${selectedId}`}
            {@const livePanel = sourcePanels[livePanelKey] ?? { open: false, highlight: 0 }}
            <div class="answer-group" data-testid="answer-group" data-format={format}>
              {#if run.visualPending}
                <div
                  class="visual-skeleton"
                  data-testid="visual-skeleton"
                  role="status"
                  aria-label={i18n.t('buildingVisual')}
                >
                  <span class="sk-status"><Spark size={13} live />{i18n.t('buildingVisual')}</span>
                  <span class="sk vis"></span>
                  <span class="sk" style:width="70%"></span>
                  <span class="sk" style:width="45%"></span>
                </div>
              {/if}
              {#if run.blocks.length > 0}
                <div class="visual-grid" data-testid="visual-grid" data-format={format}>
                  {#each run.blocks as block (block.blockId)}
                    <UIBlock
                      block={resolvedUIBlock(block)}
                      {getUIData}
                      expanded={panelUIBlock?.blockId === block.blockId}
                      actionsDisabled={run.streaming || isSendBusy(lifecycle)}
                      selectedDatum={uiSelectionByBlock[block.blockId] ?? null}
                      onSelectDatum={selectUIDatum}
                      onStateDraft={applyUIStatePatch}
                      onStateCommit={saveUIState}
                      onExpand={() => void openUIBlockInWorkbench(block.blockId)}
                      onCollapse={() => void closePanel()}
                      onOpenArtifact={(id) => void openArtifactById(id)}
                      onCiteUrl={(url) => citeSourceByUrl(livePanelKey, run.sources, url)}
                      onContinueTurn={(prompt) => send(prompt)}
                    />
                  {/each}
                </div>
              {/if}
              {#if run.reasoning || run.answer}
                <article class="message answer streaming" data-testid="streaming-answer">
                  <h2 class="answer-title" data-testid="answer-title">{i18n.t('answer')}</h2>
                  {#if run.reasoning}
                    <ReasoningTrace text={run.reasoning} live />
                  {/if}
                  {#if run.answer}
                    <AnswerText
                      text={run.answer}
                      sources={run.sources}
                      enableConcepts={readingView === 'baca'}
                      streaming={true}
                      onCite={(n) => citeSource(livePanelKey, n)}
                      onArtifact={(id) => void openArtifactById(id)}
                    />
                    <Sources
                      sources={run.sources}
                      unavailable={run.webSearchUnavailable}
                      open={livePanel.open}
                      highlight={livePanel.highlight}
                      ontoggle={() => toggleSources(livePanelKey)}
                    />
                    <Usage usage={run.usage} alwaysShow={usageSettings.alwaysShow} />
                  {/if}
                </article>
              {/if}
            </div>
          {/if}

          {#if run.turnBudgetMaxTurns > 0}
            <div class="turn-budget" data-testid="turn-budget" role="status">
              <strong>{i18n.t('turnBudgetReached')}</strong>
              <span
                >{i18n.t('turnBudgetBody').replace('{max}', String(run.turnBudgetMaxTurns))}</span
              >
            </div>
          {/if}

          {#if run.approval}
            {@const approval = run.approval}
            <ApprovalCard
              {approval}
              onresolve={(decision) => void resolveApproval(approval, decision)}
            />
          {/if}

          {#if run.error}
            <p class="error" data-testid="run-error">
              {run.error}
              <button
                type="button"
                class="link-button"
                data-testid="report-bug-from-run-error"
                onclick={() => void openBugReport()}>{i18n.t('reportBug')}</button
              >
            </p>
          {/if}
        </div>
      </div>

      <div class="dock" data-view={readingView}>
        {#if sendNotice && !sendRefusal}
          <p class="notice" data-testid="send-notice" role="status">{sendNotice}</p>
        {/if}
        {#if exportPath}
          <p class="notice" data-testid="export-status" role="status">
            {i18n.t('exportDone')} <code>{exportPath}</code>
          </p>
        {/if}
        {#if sendRefusal}
          <div class="send-refusal" data-testid="send-refusal" role="alert">
            <p>{sendNotice}</p>
            {#if sendRefusal.candidates.length > 0}
              <div class="switch-actions">
                {#each sendRefusal.candidates as candidate (candidate)}
                  <button
                    type="button"
                    data-testid={`switch-model-${candidate}`}
                    onclick={() => switchModelTo(candidate)}
                    >{i18n.t('switchModelAction')} · {candidate}</button
                  >
                {/each}
              </div>
            {:else}
              <p>{i18n.t('noCapableModel')}</p>
            {/if}
          </div>
        {/if}
        <div class="composer-toolbar">
          <button
            type="button"
            class="skills-button"
            data-testid="skills-manage"
            onclick={() => (skillsOpen = true)}
            ><Icon name="blocks" size={15} />{i18n.t('skillsManage')}</button
          >
        </div>
        <Composer
          bind:this={composerRef}
          bind:value={draft}
          onsubmit={send}
          {modes}
          {models}
          {modeId}
          {modelId}
          estimate={estimateSelection}
          onselect={selectChoice}
          {attachments}
          {egressLabel}
          onattach={attachFiles}
          onremoveattachment={removeAttachment}
          onpastefile={(file) => void attachFileBytes(file)}
          ondropfiles={(files) => void attachDroppedFiles(files)}
          working={run.streaming}
          oncancel={() => void cancel()}
          skills={skillsReport.skills}
          {selectedSkills}
          onskilltoggle={toggleSkill}
          onbuiltin={(id) => void runBuiltin(id)}
        />
      </div>
    {:else if view === 'search'}
      <section class="view" data-testid="search-view">
        <h1>{i18n.t('searchConversations')}</h1>
        <form
          class="search-form"
          onsubmit={(e) => {
            e.preventDefault();
            void search();
          }}
        >
          <span class="search-icon"><Icon name="search" size={17} /></span>
          <input
            data-testid="search-input"
            bind:value={searchQuery}
            aria-label={i18n.t('searchConversations')}
          />
          <button type="submit" class="primary" data-testid="search-submit"
            >{i18n.t('search')}</button
          >
        </form>
        <div class="results" data-testid="search-results">
          {#each searchResults as result (result.conversationId + result.snippet)}
            <button
              class="result"
              data-testid="search-result"
              onclick={() => void openResult(result)}
            >
              <span class="result-title">{result.title}</span>
              <span class="result-snippet">{result.snippet}</span>
            </button>
          {/each}
          {#if searched && searchResults.length === 0}
            <p class="empty-note" data-testid="search-empty">{i18n.t('noResults')}</p>
          {/if}
        </div>
      </section>
    {:else if view === 'projects'}
      <section class="view" data-testid="projects-view">
        {#if !selectedProject}
          <h1>{i18n.t('projects')}</h1>
          <h2 class="subhead" data-testid="project-new-heading">{i18n.t('newProject')}</h2>
          <form class="search-form" onsubmit={(e) => void submitCreateProject(e)}>
            <input
              data-testid="project-name-input"
              bind:value={createName}
              placeholder={i18n.t('projectNamePlaceholder')}
              aria-label={i18n.t('projectName')}
            />
            <button
              type="submit"
              class="primary"
              data-testid="project-create"
              disabled={creatingProject || !createName.trim()}
            >
              {i18n.t('createProject')}
            </button>
          </form>
          {#if projectError}
            <p class="notice" role="alert">{projectError}</p>
          {/if}
          <div class="project-list">
            {#each projects as project (project.id)}
              <article class="project-card" data-testid="project-row">
                <button
                  class="project-open"
                  data-testid="project-open"
                  onclick={() => void openProject(project.id)}
                  aria-label={`${i18n.t('openProject')}: ${project.name}`}
                >
                  <span class="project-name"><Icon name="folder" size={17} />{project.name}</span>
                </button>
                <p class="project-meta">
                  <span
                    >{i18n.formatNumber(project.conversationCount)}
                    {i18n.t('conversationsLabel')}</span
                  >
                  <span aria-hidden="true">·</span>
                  <span>{i18n.formatNumber(project.documentCount)} {i18n.t('documentsLabel')}</span>
                </p>
                {#if project.instructions}
                  <p class="project-instructions">{project.instructions}</p>
                {/if}
                {#if renamingProjectId === project.id}
                  <form
                    class="inline-edit"
                    onsubmit={(e) => {
                      e.preventDefault();
                      void saveRenameProject(project);
                    }}
                  >
                    <input
                      data-testid="project-rename-input"
                      bind:value={renameProjectDraft}
                      aria-label={i18n.t('projectName')}
                    />
                    <button type="submit" class="primary" data-testid="project-rename-save"
                      >{i18n.t('save')}</button
                    >
                    <button
                      type="button"
                      data-testid="project-rename-cancel"
                      onclick={() => (renamingProjectId = null)}>{i18n.t('cancel')}</button
                    >
                  </form>
                {:else}
                  <div class="project-actions">
                    <button data-testid="project-rename" onclick={() => startRenameProject(project)}
                      >{i18n.t('renameProject')}</button
                    >
                    <button
                      class="danger-text"
                      data-testid="project-delete"
                      onclick={() => askDeleteProject(project)}>{i18n.t('deleteProject')}</button
                    >
                  </div>
                {/if}
              </article>
            {/each}
          </div>
          {#if projects.length === 0}
            <p class="empty-note">{i18n.t('noProjects')}</p>
          {/if}
          {#if deleteProjectTarget && !selectedProjectId}
            <div class="confirm-backdrop">
              <div
                class="confirm"
                role="dialog"
                aria-modal="true"
                aria-label={i18n.t('deleteProject')}
                data-testid="delete-project-confirm"
              >
                <h2>{i18n.t('deleteProject')}</h2>
                <p>
                  {i18n
                    .t('deleteProjectBody')
                    .replace('{name}', deleteProjectTarget.name)
                    .replace('{count}', i18n.formatNumber(deleteProjectTarget.conversationCount))}
                </p>
                <div class="confirm-actions">
                  <button
                    data-testid="delete-project-cancel"
                    onclick={() => (deleteProjectTarget = null)}>{i18n.t('cancel')}</button
                  >
                  <button
                    class="danger"
                    data-testid="delete-project-confirm-button"
                    onclick={() => void confirmDeleteProject()}>{i18n.t('deleteProject')}</button
                  >
                </div>
              </div>
            </div>
          {/if}
        {:else}
          <div data-testid="project-detail">
            <button data-testid="project-back" onclick={backToProjects}
              >← {i18n.t('backToProjects')}</button
            >
            <h1 data-testid="project-detail-name">{selectedProject.name}</h1>
            {#if projectError}
              <p class="notice" role="alert">{projectError}</p>
            {/if}
            {#if renamingProjectId === selectedProject.id}
              <form
                class="inline-edit"
                onsubmit={(e) => {
                  e.preventDefault();
                  void saveRenameProject(selectedProject);
                }}
              >
                <input
                  data-testid="project-rename-input"
                  bind:value={renameProjectDraft}
                  aria-label={i18n.t('projectName')}
                />
                <button type="submit" class="primary" data-testid="project-rename-save"
                  >{i18n.t('save')}</button
                >
                <button
                  type="button"
                  data-testid="project-rename-cancel"
                  onclick={() => (renamingProjectId = null)}>{i18n.t('cancel')}</button
                >
              </form>
            {:else}
              <div class="project-actions">
                <button
                  data-testid="project-rename"
                  onclick={() => startRenameProject(selectedProject)}
                  >{i18n.t('renameProject')}</button
                >
                <button
                  class="danger-text"
                  data-testid="project-delete"
                  onclick={() => askDeleteProject(selectedProject)}
                  >{i18n.t('deleteProject')}</button
                >
              </div>
            {/if}

            <h2>{i18n.t('projectConversations')}</h2>
            <button
              class="primary"
              data-testid="new-chat-in-project"
              onclick={() => void newChatInProject()}
            >
              {i18n.t('newChatInProject')}
            </button>
            <div class="project-chat-list">
              {#each projectConversations as conversation (conversation.id)}
                <button
                  class="result"
                  data-testid="project-conversation"
                  onclick={() => {
                    setReadingView('chat');
                    void select(conversation.id);
                  }}
                >
                  <span class="result-title">{conversation.title}</span>
                </button>
              {/each}
              {#if projectConversations.length === 0}
                <p class="empty-note">{i18n.t('conversationsEmpty')}</p>
              {/if}
            </div>
            {#if conversations.some((c) => c.projectId !== selectedProjectId)}
              <details class="move-box">
                <summary>{i18n.t('moveToProject')}</summary>
                {#each conversations.filter((c) => c.projectId !== selectedProjectId) as conversation (conversation.id)}
                  <div class="move-row">
                    <span class="move-title">{conversation.title}</span>
                    <button
                      data-testid="move-to-project"
                      onclick={() =>
                        void moveConversationToProject(conversation.id, selectedProjectId ?? '')}
                    >
                      {i18n.t('moveToProject')}
                    </button>
                  </div>
                {/each}
              </details>
            {/if}

            <h2>{i18n.t('projectDocuments')}</h2>
            <div
              class="dropzone"
              data-testid="doc-dropzone"
              role="region"
              aria-label={i18n.t('projectDocuments')}
              data-active={dragOverDocs ? 'true' : undefined}
              ondragover={(e) => {
                e.preventDefault();
                dragOverDocs = true;
              }}
              ondragleave={() => (dragOverDocs = false)}
              ondrop={(e) => {
                e.preventDefault();
                dragOverDocs = false;
                if (e.dataTransfer?.files) void importDocFiles(e.dataTransfer.files);
              }}
            >
              <p>{i18n.t('dragDropHint')}</p>
              <label class="primary file-label" data-testid="doc-choose">
                {i18n.t('chooseFile')}
                <input
                  type="file"
                  data-testid="doc-import-input"
                  accept=".pdf,.docx,.pptx,.md,.markdown,.txt"
                  multiple
                  hidden
                  onchange={(e) => {
                    if (e.currentTarget.files) void importDocFiles(e.currentTarget.files);
                    e.currentTarget.value = '';
                  }}
                />
              </label>
            </div>
            {#if docsError}
              <p class="notice" role="alert">{docsError}</p>
            {/if}
            <div data-testid="project-docs">
              {#each projectDocs as doc (doc.id)}
                <article class="doc-card" data-testid="doc-row">
                  <span class="doc-title">{doc.title}</span>
                  <span class="doc-meta" data-testid="doc-meta">
                    {doc.format.toUpperCase()} · {formatBytes(doc.sizeBytes)} · {i18n.formatNumber(
                      doc.partCount,
                    )} · {docStatusLabel(doc.status)}
                  </span>
                  {#if doc.status === 'no_text_layer'}
                    <p class="empty-note">{i18n.t('noTextTip')}</p>
                  {/if}
                  {#if doc.errorMessage}
                    <p class="notice" role="alert">{doc.errorMessage}</p>
                  {/if}
                  <div class="project-actions">
                    <button data-testid="doc-reindex" onclick={() => void reindexDoc(doc.id)}
                      >{i18n.t('reindex')}</button
                    >
                    <button
                      class="danger-text"
                      data-testid="doc-delete"
                      onclick={() => void deleteDoc(doc.id)}>{i18n.t('deleteDocument')}</button
                    >
                  </div>
                </article>
              {/each}
              {#if projectDocs.length === 0}
                <p class="empty-note">{i18n.t('docEmpty')}</p>
              {/if}
            </div>

            <h2>{i18n.t('projectInstructions')}</h2>
            <textarea
              data-testid="project-instructions"
              bind:value={instructionsDraft}
              placeholder={i18n.t('instructionsPlaceholder')}
              rows={4}
              aria-label={i18n.t('projectInstructions')}></textarea>
            <button
              class="primary"
              data-testid="project-instructions-save"
              onclick={() => void saveInstructions()}
            >
              {i18n.t('save')}
            </button>

            {#if deleteProjectTarget}
              <div class="confirm-backdrop">
                <div
                  class="confirm"
                  role="dialog"
                  aria-modal="true"
                  aria-label={i18n.t('deleteProject')}
                  data-testid="delete-project-confirm"
                >
                  <h2>{i18n.t('deleteProject')}</h2>
                  <p>
                    {i18n
                      .t('deleteProjectBody')
                      .replace('{name}', deleteProjectTarget.name)
                      .replace('{count}', i18n.formatNumber(deleteProjectTarget.conversationCount))}
                  </p>
                  <div class="confirm-actions">
                    <button
                      data-testid="delete-project-cancel"
                      onclick={() => (deleteProjectTarget = null)}>{i18n.t('cancel')}</button
                    >
                    <button
                      class="danger"
                      data-testid="delete-project-confirm-button"
                      onclick={() => void confirmDeleteProject()}>{i18n.t('deleteProject')}</button
                    >
                  </div>
                </div>
              </div>
            {/if}
          </div>
        {/if}
      </section>
    {:else if view === 'artifacts'}
      <section class="view wide" data-testid="artifacts-view">
        <h1>{i18n.t('artifacts')}</h1>
        <ArtifactLibrary
          artifacts={artifacts.filter((item) => !hiddenReportArtifactIds.has(item.id))}
          onRecover={(id) => void recoverArtifact(id)}
          data={fixtureArtifactData}
          pendingSource={new URLSearchParams(location.search).get('stream') === '1'
            ? 'export default () => <div className="pending">streaming…</div>;'
            : ''}
          onSuggestPrompt={(prompt) => void send(prompt)}
        />
        <ArtifactLifecycle />
      </section>
    {:else if view === 'report'}
      <Report
        task={activeReport}
        tasks={generationTasks}
        phase={reportPhase}
        error={reportError}
        notice={reportNotice}
        exportArtifactId={reportExportArtifactId}
        creating={reportCreating}
        acting={reportActing}
        budgetExhausted={reportBudgetExhausted}
        conversationTitle={detail?.conversation.title ?? ''}
        projectName={projects.find((p) => p.id === detail?.conversation.projectId)?.name ?? ''}
        {projects}
        projectId={detail?.conversation.projectId ?? ''}
        {profiles}
        {providerId}
        {models}
        {modelId}
        onCreate={(req) => createReport(req)}
        onApprove={() => draftReport('approve')}
        onPause={() => void pauseReport()}
        onResume={() => draftReport('resume')}
        onCancel={() => void cancelReport()}
        onApproveSection={(sectionId, revision) => approveReportSection(sectionId, revision)}
        onRegenerateSection={(sectionId, revision) => regenerateReportSection(sectionId, revision)}
        onRewriteSelection={(req) => rewriteReportSection(req)}
        onContinueSection={(req) => continueReportSection(req)}
        onExport={() => exportReport()}
        onOpenExport={() => openReportExport()}
        onSelectTask={(id) => selectReportTask(id)}
        onDeleteTask={(id) => void deleteReport(id)}
        onSelectProvider={(id) => void selectProfile(id)}
        onSelectModel={(id) => selectChoice('model', id)}
        onExtendBudget={(req) => extendReportBudget(req)}
        onBugReport={() => void openBugReport()}
      />
    {:else}
      <section class="view" data-testid="settings-view">
        <h1>{i18n.t('settings')}</h1>
        <div class="setting-row">
          <span>{i18n.t('theme')}</span>
          <div class="segmented">
            <button
              data-testid="theme-dark"
              class={{ active: theme.theme === 'dark' }}
              aria-pressed={theme.theme === 'dark'}
              onclick={() => theme.set('dark')}
              ><Icon name="moon" size={15} />{i18n.t('dark')}</button
            >
            <button
              data-testid="theme-light"
              class={{ active: theme.theme === 'light' }}
              aria-pressed={theme.theme === 'light'}
              onclick={() => theme.set('light')}
              ><Icon name="sun" size={15} />{i18n.t('light')}</button
            >
          </div>
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="language" size={17} /><span>{i18n.t('language')}</span></span
          >
          <div class="segmented">
            <button
              data-testid="lang-id"
              class={{ active: i18n.locale === 'id' }}
              aria-pressed={i18n.locale === 'id'}
              onclick={() => i18n.set('id')}>{i18n.t('indonesian')}</button
            >
            <button
              data-testid="lang-en"
              class={{ active: i18n.locale === 'en' }}
              aria-pressed={i18n.locale === 'en'}
              onclick={() => i18n.set('en')}>{i18n.t('english')}</button
            >
          </div>
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="chart" size={17} /><span>{i18n.t('alwaysShowUsage')}</span></span
          >
          <button
            class="switch"
            data-testid="toggle-always-usage"
            aria-pressed={usageSettings.alwaysShow}
            onclick={() => usageSettings.toggle()}
            ><span class="knob" aria-hidden="true"></span><span class="switch-text"
              >{usageSettings.alwaysShow ? i18n.t('enabled') : i18n.t('disabled')}</span
            ></button
          >
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="shrink" size={17} /><span>{i18n.t('compact')}</span></span
          >
          <button
            class="setting-button"
            data-testid="compact-button"
            onclick={() => void compactNow()}>{i18n.t('compactNow')}</button
          >
        </div>
        {#if compactionSummary}
          <p class="compaction-note" data-testid="compaction-status">{compactionSummary}</p>
        {/if}
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="activity" size={17} /><span>{i18n.t('diagnostics')}</span></span
          >
          <button
            class="setting-button"
            data-testid="open-diagnostics"
            onclick={() => dispatch({ type: 'TOGGLE_SETTINGS', panel: 'diagnostics' })}
            >{showDiagnostics ? i18n.t('close') : i18n.t('open')}</button
          >
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="bug" size={17} /><span>{i18n.t('bugReport')}</span></span
          >
          <button
            class="setting-button"
            data-testid="open-bug-report"
            onclick={() => void openBugReport()}>{i18n.t('reportBug')}</button
          >
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="link" size={17} /><span>{i18n.t('providerConnections')}</span></span
          >
          <button
            class="setting-button"
            data-testid="open-connections"
            onclick={() => dispatch({ type: 'TOGGLE_SETTINGS', panel: 'connections' })}
            >{showConnections ? i18n.t('close') : i18n.t('manage')}</button
          >
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="globe" size={17} /><span>{i18n.t('webSearch')}</span></span
          >
          <button
            class="setting-button"
            data-testid="open-websearch"
            onclick={() => dispatch({ type: 'TOGGLE_SETTINGS', panel: 'websearch' })}
            >{showWebSearch ? i18n.t('close') : i18n.t('manage')}</button
          >
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="server" size={17} /><span>{i18n.t('mcpServers')}</span></span
          >
          <button
            class="setting-button"
            data-testid="open-mcp"
            onclick={() => dispatch({ type: 'TOGGLE_SETTINGS', panel: 'mcp' })}
            >{showMCP ? i18n.t('close') : i18n.t('manage')}</button
          >
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="layers" size={17} /><span>{i18n.t('customModes')}</span></span
          >
          <button
            class="setting-button"
            data-testid="open-modes"
            onclick={() => dispatch({ type: 'TOGGLE_SETTINGS', panel: 'modes' })}
            >{showModes ? i18n.t('close') : i18n.t('manage')}</button
          >
        </div>
        <div class="setting-row">
          <span class="setting-label"
            ><Icon name="database" size={17} /><span>{i18n.t('dataSection')}</span></span
          >
          <button
            class="setting-button"
            data-testid="open-data"
            onclick={() => dispatch({ type: 'TOGGLE_SETTINGS', panel: 'data' })}
            >{showData ? i18n.t('close') : i18n.t('manage')}</button
          >
        </div>
      </section>
    {/if}
  </main>

  {#if showSettingsModal}
    <div
      class="settings-modal-backdrop"
      data-testid="settings-modal"
      role="dialog"
      aria-modal="true"
      aria-label={settingsPanelTitle}
      tabindex="-1"
      onkeydown={trapSettingsTab}
    >
      <button
        type="button"
        class="settings-modal-backdrop-hit"
        data-testid="settings-modal-backdrop"
        aria-label={i18n.t('closeSettingsPanel')}
        aria-hidden="true"
        tabindex="-1"
        onclick={() => dispatch({ type: 'CLOSE_OVERLAY' })}
      ></button>
      <div class="settings-modal-card">
        <div class="settings-modal-head">
          <span class="settings-modal-title">{settingsPanelTitle}</span>
          <button
            type="button"
            class="icon-button"
            data-testid="settings-modal-close"
            aria-label={i18n.t('closeSettingsPanel')}
            title={i18n.t('closeSettingsPanel')}
            onclick={() => dispatch({ type: 'CLOSE_OVERLAY' })}
            {@attach focusOnMount}><Icon name="close" size={17} /></button
          >
        </div>
        <div class="settings-modal-body" data-testid="settings-modal-body">
          {#if showDiagnostics}<Diagnostics />{/if}
          {#if showConnections}<Connections
              onClose={() => dispatch({ type: 'CLOSE_OVERLAY' })}
              onChanged={() => void refreshConnections()}
            />{/if}
          {#if showWebSearch}<WebSearchSettings
              onClose={() => dispatch({ type: 'CLOSE_OVERLAY' })}
            />{/if}
          {#if showMCP}<MCPServers onClose={() => dispatch({ type: 'CLOSE_OVERLAY' })} />{/if}
          {#if showModes && modeIPC}
            <ModeEditor
              ipc={modeIPC}
              {modes}
              onChanged={(list) => (modes = list)}
              onClose={() => dispatch({ type: 'CLOSE_OVERLAY' })}
            />
          {/if}
          {#if showData && ipc}<DataSettings
              {ipc}
              onClose={() => dispatch({ type: 'CLOSE_OVERLAY' })}
            />{/if}
        </div>
      </div>
    </div>
  {/if}

  {#if panelArtifact || panelUIBlock}
    <aside
      class="artifact-panel"
      data-testid="artifact-panel"
      data-state={panelState}
      data-kind={panelArtifact ? 'artifact' : 'ui-block'}
      aria-label={panelArtifact
        ? panelArtifact.title
        : panelUIBlock?.spec?.title || panelUIBlock?.spec?.summary || i18n.t('openInWorkbench')}
    >
      <div class="panel-bar">
        <span class="panel-icon"><Icon name={panelArtifact ? 'grid' : 'canvas'} size={16} /></span>
        <span class="panel-title">
          {panelArtifact
            ? panelArtifact.title
            : panelUIBlock?.spec?.title || panelUIBlock?.spec?.summary || ''}
        </span>
        <span class="grow"></span>
        <button
          type="button"
          class="icon-button"
          data-testid="artifact-fullscreen"
          aria-pressed={panelState === 'fullscreen'}
          aria-label={panelState === 'fullscreen' ? i18n.t('exitFullScreen') : i18n.t('fullScreen')}
          title={panelState === 'fullscreen'
            ? `${i18n.t('exitFullScreen')} (Esc)`
            : i18n.t('fullScreen')}
          onclick={() => dispatch({ type: 'TOGGLE_FULLSCREEN' })}
          ><Icon name={panelState === 'fullscreen' ? 'shrink' : 'expand'} size={16} /></button
        >
        <button
          type="button"
          class="icon-button"
          data-testid="artifact-close"
          aria-label={panelUIBlock ? i18n.t('closeWorkbench') : i18n.t('close')}
          title={`${panelUIBlock ? i18n.t('closeWorkbench') : i18n.t('close')} (Esc)`}
          onclick={closePanel}><Icon name="close" size={17} /></button
        >
      </div>
      <div class="panel-body">
        {#if panelArtifact}
          <ArtifactFrame artifact={panelArtifact} onRecover={(id) => void recoverArtifact(id)} />
        {:else if panelUIBlock}
          {#key panelUIBlock.blockId}
            <UIBlock
              block={panelUIBlock}
              inWorkbench={true}
              {getUIData}
              actionsDisabled={run.streaming || isSendBusy(lifecycle)}
              historicalTurn={isHistoricalBlock(panelUIBlock.blockId)}
              selectedDatum={uiSelectionByBlock[panelUIBlock.blockId] ?? null}
              onSelectDatum={selectUIDatum}
              onStateDraft={applyUIStatePatch}
              onStateCommit={saveUIState}
              onOpenArtifact={(id) => void openArtifactById(id)}
              onCiteUrl={(url) => citeSourceForBlock(panelUIBlock.blockId, url)}
              onContinueTurn={(prompt) => send(prompt)}
            />
          {/key}
        {/if}
      </div>
    </aside>
  {/if}

  {#if lightbox}
    <div
      class="lightbox"
      data-testid="lightbox"
      role="dialog"
      aria-modal="true"
      aria-label={i18n.t('imageLightbox')}
    >
      <img data-testid="lightbox-image" src={lightbox.previewUrl ?? ''} alt={lightbox.name} />
      <button
        type="button"
        class="lightbox-close"
        data-testid="lightbox-close"
        aria-label={i18n.t('closeLightbox')}
        title={`${i18n.t('closeLightbox')} (Esc)`}
        onclick={() => dispatch({ type: 'CLOSE_LIGHTBOX' })}
        {@attach focusOnMount}><Icon name="close" size={20} /></button
      >
    </div>
  {/if}

  {#if showOnboarding}
    <Onboarding
      onDone={() => {
        completeOnboarding();
        dispatch({ type: 'COMPLETE_ONBOARDING' });
        void refreshConnections();
      }}
    />
  {/if}
  {#if bugReportOpen && bugReportData}
    <BugReportDialog
      report={bugReportData}
      onClose={closeBugReport}
      onOpenGitHub={(url) => openGitHubIssue(url)}
      onCopy={(text) => copyDiagnostics(text)}
    />
  {/if}
  {#if deleteTarget}
    <div class="confirm-backdrop">
      <div
        class="confirm"
        role="dialog"
        aria-modal="true"
        aria-label={i18n.t('deleteConversation')}
        data-testid="delete-confirm"
      >
        <h2>{i18n.t('deleteConversation')}</h2>
        <p>{i18n.t('deleteConversationBody').replace('{title}', deleteTarget.title)}</p>
        {#if deleteError}
          <p class="notice" role="alert">{deleteError}</p>
        {/if}
        <div class="confirm-actions">
          <button data-testid="delete-cancel" onclick={cancelDelete}>{i18n.t('cancel')}</button>
          <button
            class="danger"
            data-testid="delete-confirm-button"
            onclick={() => void confirmDelete()}
          >
            {i18n.t('deleteConversationConfirm')}
          </button>
        </div>
      </div>
    </div>
  {/if}
  {#if exportPath && view !== 'chat' && view !== 'baca'}
    <p class="notice export-notice" data-testid="export-status" role="status">
      {i18n.t('exportDone')} <code>{exportPath}</code>
    </p>
  {/if}
  {#if skillsOpen}
    <SkillsDrawer
      open={skillsOpen}
      report={skillsReport}
      settings={skillSettings}
      modeToolIds={modes.find((m) => m.id === modeId)?.toolsetIds ?? []}
      activeSkills={selectedSkills}
      toggleBusy={skillsToggleBusy}
      onclose={() => (skillsOpen = false)}
      onskilltoggle={toggleSkill}
      onloaddetail={loadSkillDetail}
      onsave={saveSkillContent}
      ondelete={(name) => void deleteSkillPack(name)}
      ontoggleglobal={(include) => void setGlobalAgents(include)}
      ontrust={(root) => void trustSkillRoot(root)}
      onuntrust={(root) => void untrustSkillRoot(root)}
    />
  {/if}
</div>

<style>
  .shell {
    display: flex;
    height: 100vh;
    background: var(--ground);
  }
  .panel {
    position: relative;
    isolation: isolate;
    display: flex;
    flex: 1;
    min-width: 0;
    flex-direction: column;
    overflow: clip;
  }
  .panel.hidden {
    visibility: hidden;
  }

  .top {
    height: 56px;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 0 12px 0 22px;
  }
  .title-block {
    display: flex;
    align-items: baseline;
    gap: 10px;
    flex: 1 1 120px;
    min-width: 0;
  }
  h1 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .mode {
    color: var(--faint);
    font-size: 13px;
    white-space: nowrap;
  }
  .actions {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 6px;
    flex: none;
  }
  .icon-button {
    width: 34px;
    height: 34px;
    display: grid;
    place-items: center;
    flex: none;
    border-radius: var(--r-control);
    color: var(--mute);
    transition:
      background-color 120ms var(--ease-out),
      color 120ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .icon-button:hover:not(:disabled) {
      color: var(--text);
    }
  }
  .icon-button.lang {
    font-family: var(--mono);
    font-size: 11.5px;
    letter-spacing: 0.04em;
  }
  .provider-select {
    max-width: 150px;
    height: 32px;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: transparent;
    color: var(--mute);
    font-size: 13px;
  }
  @media (hover: hover) and (pointer: fine) {
    .provider-select:hover {
      border-color: var(--line-strong);
      color: var(--text);
    }
  }

  .segmented {
    display: inline-flex;
    flex: none;
    padding: 3px;
    gap: 2px;
    border-radius: 12px;
    background: color-mix(in oklab, var(--surface) 70%, transparent);
    border: 1px solid var(--line);
  }
  .segmented button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 28px;
    padding: 0 11px;
    border-radius: 9px;
    color: var(--mute);
    font-size: 13px;
    white-space: nowrap;
    transition:
      background-color 140ms var(--ease-out),
      color 140ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  .segmented.icons button {
    width: 30px;
    padding: 0;
    justify-content: center;
  }
  .segmented button[aria-pressed='true'],
  .segmented button.active {
    background: var(--raise);
    color: var(--text);
    box-shadow: 0 1px 2px rgb(0 0 0 / 0.18);
  }

  .menu-wrap {
    position: relative;
  }
  .menu {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    z-index: 30;
    min-width: 220px;
    padding: 6px;
    background: var(--surface);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-card);
    box-shadow: var(--shadow);
    transform-origin: top right;
    transition:
      opacity 160ms var(--ease-out),
      transform 160ms var(--ease-out);
  }
  @starting-style {
    .menu {
      opacity: 0;
      transform: scale(0.96) translateY(-4px);
    }
  }
  .menu button {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border-radius: 8px;
    font-size: 14px;
    text-align: left;
  }
  .menu button :global(svg) {
    color: var(--mute);
  }

  .confirm-backdrop {
    position: fixed;
    inset: 0;
    z-index: 40;
    display: grid;
    place-items: center;
    padding: 24px;
    background: rgb(0 0 0 / 35%);
    transition: opacity 200ms var(--ease-out);
  }
  .export-notice {
    position: fixed;
    bottom: 16px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 45;
  }
  .confirm {
    width: min(460px, 100%);
    padding: 22px;
    background: var(--surface);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-card);
    box-shadow: var(--shadow);
    transition:
      opacity 200ms var(--ease-out),
      transform 200ms var(--ease-out);
  }
  /* Centered confirm: scale about its own center, never a trigger origin. */
  @starting-style {
    .confirm-backdrop {
      opacity: 0;
    }
    .confirm {
      opacity: 0;
      transform: scale(0.97);
    }
  }
  .confirm h2 {
    margin: 0 0 10px;
    font-family: var(--serif);
    font-size: 22px;
  }
  .confirm p {
    margin: 0 0 16px;
    font-size: 14px;
    line-height: 1.6;
  }
  .confirm-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  button.danger {
    border-color: transparent;
    background: var(--attn);
    color: var(--surface);
  }
  .menu button.danger {
    color: var(--attn);
    background: transparent;
  }

  .inline-edit {
    display: flex;
    gap: 8px;
    width: min(720px, 100% - 48px);
    margin: 0 auto 8px;
  }
  .inline-edit input,
  .inline-edit select,
  .search-form input {
    flex: 1;
    min-width: 0;
    height: 38px;
    padding: 0 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--text);
    font: inherit;
  }
  .inline-edit button,
  .search-form button {
    height: 38px;
    padding: 0 14px;
    border-radius: var(--r-control);
    border-color: var(--line-strong);
    color: var(--text);
  }

  .thread {
    flex: 1;
    overflow-y: auto;
    padding: 8px 24px 40px;
  }
  .reading-column {
    width: 100%;
    max-width: 720px;
    margin: 0 auto;
  }
  .reading-column[data-view='baca'] {
    max-width: 1040px;
  }

  .message {
    position: relative;
    margin: 0 0 22px;
    animation: rise 260ms var(--ease-out) both;
  }
  .message p {
    margin: 0;
    white-space: pre-wrap;
    line-height: 1.7;
    font-size: 16px;
  }
  .message.user {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
  }
  .message.user p {
    max-width: 78%;
    padding: 10px 16px;
    border-radius: 18px;
    background: var(--raise);
    font-size: 15.5px;
    line-height: 1.55;
  }
  .bubble-media {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(132px, 1fr));
    gap: 8px;
    max-width: 420px;
    margin-bottom: 8px;
  }
  .bubble-image-open {
    display: block;
    padding: 0;
    overflow: hidden;
    aspect-ratio: 4 / 3;
    border: 1px solid var(--line);
    border-radius: 14px;
    background: var(--surface);
  }
  @media (hover: hover) and (pointer: fine) {
    .bubble-image-open:hover:not(:disabled) {
      border-color: var(--accent);
    }
  }
  .bubble-image-open :global(img) {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .bubble-audio {
    grid-column: 1 / -1;
    width: 100%;
    max-width: 360px;
    height: 38px;
  }
  .answer-title {
    margin: 4px 0 10px;
    font: 400 30px/1.15 var(--serif);
    letter-spacing: -0.01em;
  }
  .reading-column[data-view='baca'] .answer-title {
    font-size: 42px;
  }

  .error {
    color: var(--danger);
  }
  .error .link-button {
    margin-left: 8px;
    padding: 0;
    border: none;
    background: none;
    color: inherit;
    font: inherit;
    text-decoration: underline;
    cursor: pointer;
  }
  .dock {
    flex: none;
    width: min(720px, 100% - 48px);
    margin: 0 auto;
    padding-bottom: 18px;
  }
  .dock[data-view='baca'] {
    width: min(1040px, 100% - 48px);
  }
  .composer-toolbar {
    display: flex;
    justify-content: flex-end;
    padding: 0 4px 8px;
  }
  .skills-button {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    white-space: nowrap;
    font-size: 13px;
    color: var(--mute);
    border: 1px solid var(--line);
    border-radius: 999px;
    padding: 4px 12px;
  }
  @media (hover: hover) and (pointer: fine) {
    .skills-button:hover:not(:disabled) {
      color: var(--text);
      background: var(--raise);
    }
  }
  .notice {
    margin: 0 0 8px;
    padding: 8px 12px;
    border-radius: var(--r-control);
    background: var(--gold-wash);
    color: var(--attn);
    font-size: 13.5px;
  }
  .send-refusal {
    margin: 0 0 8px;
    padding: 10px 12px;
    border: 1px solid var(--danger);
    border-radius: var(--r-card);
    background: var(--surface);
    font-size: 13.5px;
  }
  .send-refusal p {
    margin: 0 0 8px;
  }
  .send-refusal p:last-child {
    margin-bottom: 0;
  }
  .switch-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .switch-actions button {
    height: 32px;
    padding: 0 12px;
    border: 1px solid var(--line-strong);
    border-radius: var(--r-control);
    color: var(--text);
    font-size: 13px;
  }
  @media (hover: hover) and (pointer: fine) {
    .switch-actions button:hover {
      background: var(--raise);
    }
  }

  .answer-group {
    display: grid;
    grid-template-columns: 1fr;
    gap: 16px;
    margin-bottom: 8px;
  }
  .answer-group[data-format='sideBySide'] {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .visual-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 12px;
    animation: rise 280ms var(--ease-out) both;
  }
  .visual-grid[data-format='twoBelow'] {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  /* Quiet Inline (#260): blocks stacked in one column share one hairline.
     The -12px cancels the grid gap so the line sits evenly between them. */
  .visual-grid:not([data-format='twoBelow']) > :global(.block:has(+ .block)) {
    margin-bottom: 0;
  }
  .visual-grid:not([data-format='twoBelow']) > :global(.block + .block) {
    margin-top: -12px;
    border-top: none;
  }
  .visual-skeleton {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .sk-status {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    color: var(--mute);
    font-size: 13.5px;
  }
  .sk {
    display: block;
    height: 13px;
    border-radius: 8px;
    background: linear-gradient(90deg, var(--surface) 0%, var(--raise) 50%, var(--surface) 100%) 0
      0 / 200% 100%;
    animation: shimmer 1.6s linear infinite;
  }
  .sk.vis {
    height: 132px;
    border-radius: var(--r-card);
  }

  .artifact-rejection {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 18px;
    padding: 12px 14px;
    border: 1px solid var(--line-strong);
    border-left: 3px solid var(--danger);
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .turn-budget {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 18px;
    padding: 12px 14px;
    border: 1px solid var(--line-strong);
    border-left: 3px solid var(--gold);
    border-radius: var(--r-control);
    background: var(--surface);
    font-size: 14px;
  }
  .turn-budget span {
    color: var(--mute);
  }
  .turn-group {
    margin-bottom: 18px;
  }

  .rejection-title {
    font-weight: 600;
    color: var(--danger);
  }
  .rejection-reason {
    font-size: 13.5px;
    color: var(--mute);
    overflow-wrap: anywhere;
  }

  .search-form {
    position: relative;
    display: flex;
    gap: 8px;
    margin-bottom: 16px;
  }
  .subhead {
    margin: 12px 0 4px;
    font-size: 14px;
    font-weight: 600;
  }
  .search-form input {
    padding-left: 38px;
  }
  .search-icon {
    position: absolute;
    left: 12px;
    top: 10px;
    color: var(--faint);
    pointer-events: none;
  }
  .results {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .result {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 12px 14px;
    border-radius: var(--r-control);
    text-align: left;
  }
  .result-title {
    color: var(--text);
    font-weight: 500;
  }
  .result-snippet {
    color: var(--mute);
    font-size: 13.5px;
  }
  .empty-note {
    color: var(--mute);
  }
  .compaction-note {
    margin: 8px 0 16px;
    color: var(--mute);
    font-size: 13.5px;
  }
  .setting-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 24px;
    min-height: 60px;
    padding: 10px 0;
    border-bottom: 1px solid var(--line);
  }
  .setting-label {
    display: inline-flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }
  .setting-label > span {
    min-width: 0;
  }
  .setting-label :global(svg) {
    color: var(--mute);
    flex: none;
  }
  .settings-modal-backdrop {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    padding: 24px;
    background: rgb(0 0 0 / 45%);
    transition: opacity 200ms var(--ease-out);
  }
  .settings-modal-backdrop-hit {
    position: absolute;
    inset: 0;
    border: 0;
    padding: 0;
    background: transparent;
    cursor: default;
  }
  /* The full-screen backdrop is a button only so it is clickable; the global
     press scale must never shrink it (same fix as Sidebar .move-backdrop). */
  .settings-modal-backdrop-hit:active:not(:disabled) {
    transform: none;
  }
  .settings-modal-card {
    position: relative;
    width: min(920px, 100%);
    max-height: calc(100dvh - 48px);
    display: flex;
    flex-direction: column;
    background: var(--surface);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-card);
    box-shadow: var(--shadow);
    overflow: hidden;
    transition:
      opacity 200ms var(--ease-out),
      transform 200ms var(--ease-out);
  }
  .settings-modal-head {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 10px 8px 20px;
    border-bottom: 1px solid var(--line);
  }
  /* Settings titles are serif per DESIGN.md ("Settings: serif title"). */
  .settings-modal-title {
    font-family: var(--serif);
    font-size: 16px;
    font-weight: 600;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-modal-body {
    overflow-y: auto;
    min-height: 0;
    padding: 4px 20px 20px;
  }
  @starting-style {
    .settings-modal-backdrop {
      opacity: 0;
    }
    .settings-modal-card {
      opacity: 0;
      transform: scale(0.97) translateY(6px);
    }
  }
  @media (max-width: 640px) {
    .settings-modal-backdrop {
      padding: 12px;
    }
    .settings-modal-card {
      max-height: calc(100dvh - 24px);
    }
    .settings-modal-body {
      padding: 4px 14px 14px;
    }
  }
  .project-list {
    display: grid;
    gap: 12px;
    margin: 12px 0 16px;
  }
  .project-card {
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface);
  }
  .project-open {
    display: block;
    width: 100%;
    padding: 0;
    text-align: left;
  }
  .project-meta {
    display: flex;
    gap: 8px;
    margin: 6px 0;
    color: var(--mute);
    font-size: 13px;
  }
  .project-instructions {
    margin: 0 0 10px;
    color: var(--mute);
    font-size: 13.5px;
    line-height: 1.6;
  }
  .project-actions {
    display: flex;
    gap: 8px;
    margin: 8px 0;
  }
  .project-actions button {
    height: 32px;
    padding: 0 12px;
    border: 1px solid var(--line-strong);
    border-radius: var(--r-control);
    font-size: 13px;
  }
  .danger-text {
    color: var(--attn);
  }
  .project-chat-list {
    display: grid;
    gap: 2px;
    margin: 8px 0;
  }
  .move-box {
    margin: 8px 0 16px;
  }
  .move-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 6px 0;
  }
  .move-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13.5px;
  }
  .move-row button {
    height: 30px;
    padding: 0 10px;
    border: 1px solid var(--line-strong);
    border-radius: var(--r-control);
    font-size: 12.5px;
  }
  .dropzone {
    margin: 8px 0 12px;
    padding: 16px;
    border: 1px dashed var(--line-strong);
    border-radius: var(--r-card);
    text-align: center;
  }
  .dropzone[data-active='true'] {
    border-color: var(--accent);
    background: var(--raise);
  }
  .file-label {
    display: inline-block;
    height: 32px;
    line-height: 32px;
    padding: 0 14px;
    border-radius: var(--r-control);
    cursor: pointer;
  }
  .doc-card {
    padding: 10px 12px;
    margin-bottom: 8px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
  }
  .doc-title {
    font-weight: 600;
  }
  .doc-meta {
    display: block;
    margin: 4px 0;
    color: var(--mute);
    font-size: 12.5px;
  }
  textarea[data-testid='project-instructions'] {
    width: 100%;
    min-height: 96px;
    margin: 8px 0;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--text);
    font: inherit;
  }
  .project-name {
    display: inline-flex;
    align-items: center;
    gap: 10px;
  }
  .project-name :global(svg) {
    color: var(--mute);
  }
  .switch {
    position: relative;
    width: 40px;
    height: 24px;
    flex: none;
    padding: 0;
    border-radius: 999px;
    background: var(--line-strong);
    transition:
      background-color 180ms var(--ease-in-out),
      transform 150ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .switch:hover:not(:disabled) {
      background: var(--line-strong);
    }
  }
  .switch[aria-pressed='true'] {
    background: var(--violet);
  }
  .knob {
    position: absolute;
    top: 3px;
    left: 3px;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    background: #fff;
    transition: transform 180ms var(--ease-in-out);
  }
  .switch[aria-pressed='true'] .knob {
    transform: translateX(16px);
  }
  .switch-text {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  .artifact-panel {
    width: min(48%, 640px);
    min-width: 380px;
    flex: none;
    display: flex;
    flex-direction: column;
    background: var(--side);
    border-left: 1px solid var(--line);
    transition:
      transform 320ms var(--ease-drawer),
      opacity 320ms var(--ease-drawer);
  }
  @starting-style {
    .artifact-panel {
      opacity: 0;
      transform: translateX(32px);
    }
  }
  .artifact-panel[data-state='fullscreen'] {
    position: fixed;
    inset: 0 0 0 64px;
    z-index: 25;
    width: auto;
    min-width: 0;
    border-left-color: var(--line);
  }
  .panel-bar {
    height: 56px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 0 10px 0 18px;
    border-bottom: 1px solid var(--line);
  }
  .panel-icon {
    display: grid;
    color: var(--accent);
  }
  .panel-title {
    min-width: 0;
    font-weight: 600;
    font-size: 14px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .grow {
    flex: 1;
  }
  .panel-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 16px;
    display: flex;
    flex-direction: column;
  }
  .panel-body > :global(*) {
    flex: 1;
  }
  .lightbox {
    position: fixed;
    inset: 0;
    z-index: 40;
    display: grid;
    place-items: center;
    padding: 48px;
    background: rgba(12, 10, 18, 0.78);
    backdrop-filter: blur(8px);
    transition: opacity 200ms var(--ease-out);
  }
  .lightbox img {
    max-width: min(92vw, 1400px);
    max-height: 88vh;
    object-fit: contain;
    border-radius: 16px;
    box-shadow: var(--shadow);
    background: var(--surface);
    transition:
      transform 200ms var(--ease-out),
      opacity 200ms var(--ease-out);
  }
  @starting-style {
    .lightbox {
      opacity: 0;
    }
    .lightbox img {
      opacity: 0;
      transform: scale(0.97);
    }
  }
  .lightbox-close {
    position: absolute;
    top: 20px;
    right: 24px;
    width: 40px;
    height: 40px;
    display: grid;
    place-items: center;
    border: 1px solid var(--line-strong);
    border-radius: 50%;
    background: var(--surface);
    color: var(--text);
  }

  @media (max-width: 900px) {
    .format-bar,
    .provider-select {
      display: none;
    }
  }
</style>
