<script lang="ts">
  // One element for both states: icons stay in a fixed 48px column and only the
  // labels fade, so collapsing to the 64px rail never moves what the eye tracks.
  import Icon from './Icon.svelte';
  import Mark from './Mark.svelte';
  import { i18n, type StringKey } from './i18n.svelte';
  import type { Conversation, Project, ShellView, SidebarBadge } from './types';

  let {
    collapsed = false,
    view = 'chat',
    conversations = [],
    projects = [],
    projectFilter = 'all',
    selectedId = '',
    badges = {},
    /** Baca switches to the rail instantly; no reading-view transition. */
    instant = false,
    onnewchat,
    onnavigate,
    onselect,
    onfilter,
    ontogglecollapse,
    onrenameconversation = () => {},
    onmoveconversation = () => {},
    ondeleteconversation = () => {},
    onexportconversation = () => {},
  }: {
    collapsed?: boolean;
    view?: ShellView;
    conversations: Conversation[];
    projects?: Project[];
    /** 'all' shows everything; 'none' shows only chats without a project. */
    projectFilter?: string;
    selectedId: string;
    badges?: Record<string, SidebarBadge>;
    instant?: boolean;
    onnewchat: () => void;
    onnavigate: (view: ShellView) => void;
    onselect: (id: string) => void;
    onfilter?: (filter: string) => void;
    ontogglecollapse: () => void;
    /** Recent ⋯ menu actions, acting on any conversation (not only the open one). */
    onrenameconversation?: (id: string, title: string) => void;
    onmoveconversation?: (id: string, projectId: string) => void;
    ondeleteconversation?: (conversation: Conversation) => void;
    onexportconversation?: (id: string) => void;
  } = $props();

  const projectNames = $derived(Object.fromEntries(projects.map((p) => [p.id, p.name])));

  const visibleConversations = $derived(
    projectFilter === 'none' ? conversations.filter((c) => !c.projectId) : conversations,
  );

  // Report (long-form generation) is intentionally hidden from the Sidebar:
  // the view and backend stay wired in App.svelte, so restoring its entry
  // here re-enables the feature. This also removes the Report/Bug Report
  // naming confusion for users.
  const items: { view: ShellView; icon: string; key: StringKey; test: string }[] = [
    { view: 'chat', icon: 'compose', key: 'newChat', test: 'nav-new-chat' },
    { view: 'search', icon: 'search', key: 'search', test: 'nav-search' },
    { view: 'projects', icon: 'folder', key: 'projects', test: 'nav-projects' },
    { view: 'artifacts', icon: 'grid', key: 'artifacts', test: 'nav-artifacts' },
  ];

  // Navigation always goes through the shell reducer; no two-way bind can set
  // `view` or `collapsed` behind its back (#128).
  function choose(next: ShellView) {
    if (next === 'chat') onnewchat();
    else onnavigate(next);
  }

  function open(id: string) {
    onnavigate('chat');
    onselect(id);
  }

  // Recent ⋯ menu: one open menu at a time, expanded in-flow below its row so
  // the scrolling history never clips it. Any outside click (or Escape)
  // closes it via the window handler below.
  let menuForId = $state<string | null>(null);
  let movingForId = $state<string | null>(null);
  let moveDraftProjectId = $state('');
  let renamingId = $state<string | null>(null);
  let renameDraft = $state('');

  function closeMenus() {
    menuForId = null;
  }

  function toggleMenu(id: string) {
    menuForId = menuForId === id ? null : id;
  }

  function startRename(conversation: Conversation) {
    renamingId = conversation.id;
    renameDraft = conversation.title;
    closeMenus();
  }

  function saveRename(event: SubmitEvent, id: string) {
    event.preventDefault();
    const title = renameDraft.trim();
    renamingId = null;
    if (title) onrenameconversation(id, title);
  }

  function startMove(conversation: Conversation) {
    menuForId = null;
    movingForId = conversation.id;
    moveDraftProjectId = conversation.projectId ?? '';
  }

  function saveMove() {
    const id = movingForId;
    movingForId = null;
    if (id) onmoveconversation(id, moveDraftProjectId);
  }

  function focusInput(node: HTMLInputElement) {
    node.focus();
    node.select();
  }
</script>

<svelte:window
  onclick={closeMenus}
  onkeydown={(event) => {
    if (event.key === 'Escape') {
      closeMenus();
      movingForId = null;
      renamingId = null;
    }
  }}
/>

<aside
  class={['sidebar', { collapsed }]}
  data-testid="sidebar"
  data-state={collapsed ? 'rail' : 'expanded'}
  data-instant={instant ? 'true' : undefined}
>
  <div class="brand-row">
    <div class="brand-group" aria-hidden={collapsed}>
      <span class="mark-cell"><Mark size={22} /></span>
      <span class="brand label-text">Sasmita</span>
    </div>
    <button
      class="collapse"
      data-testid="collapse-button"
      aria-label={collapsed ? i18n.t('expand') : i18n.t('collapse')}
      title={`${collapsed ? i18n.t('expand') : i18n.t('collapse')} (⌘\\)`}
      onclick={ontogglecollapse}
    >
      <Icon name="panel" size={18} />
    </button>
  </div>

  <nav aria-label={i18n.t('newChat')}>
    {#each items as item (item.view)}
      <button
        class={['row', { active: item.view !== 'chat' && view === item.view }]}
        data-testid={item.test}
        aria-label={i18n.t(item.key)}
        title={collapsed ? i18n.t(item.key) : undefined}
        onclick={() => choose(item.view)}
      >
        <span class="icon-cell"><Icon name={item.icon} size={19} /></span>
        <span class="label-text">{i18n.t(item.key)}</span>
      </button>
    {/each}
  </nav>

  <div class="history" aria-hidden={collapsed}>
    <div class="section-label">{i18n.t('recent')}</div>
    <div class="filter-row">
      <button
        class={['filter-chip', { active: projectFilter === 'all' }]}
        data-testid="filter-all"
        aria-pressed={projectFilter === 'all'}
        onclick={() => onfilter?.('all')}>{i18n.t('filterAll')}</button
      >
      <button
        class={['filter-chip', { active: projectFilter === 'none' }]}
        data-testid="filter-no-project"
        aria-pressed={projectFilter === 'none'}
        onclick={() => onfilter?.('none')}>{i18n.t('filterNoProject')}</button
      >
    </div>
    {#each visibleConversations as conversation (conversation.id)}
      <div class="conversation-wrap" data-testid="recent-conversation-item">
        {#if renamingId === conversation.id}
          <form class="rename-form" onsubmit={(event) => saveRename(event, conversation.id)}>
            <input
              data-testid="sidebar-rename-input"
              value={renameDraft}
              use:focusInput
              aria-label={i18n.t('rename')}
              oninput={(event) => (renameDraft = event.currentTarget.value)}
            />
            <button type="submit" data-testid="sidebar-rename-save">{i18n.t('save')}</button>
            <button
              type="button"
              data-testid="sidebar-rename-cancel"
              onclick={() => (renamingId = null)}>{i18n.t('cancel')}</button
            >
          </form>
        {:else}
          <div class="conversation-line">
            <button
              class={[
                'row',
                'conversation',
                { active: conversation.id === selectedId && view === 'chat' },
              ]}
              data-testid="recent-conversation"
              title={conversation.title}
              tabindex={collapsed ? -1 : 0}
              aria-current={conversation.id === selectedId ? 'true' : undefined}
              onclick={() => open(conversation.id)}
            >
              <span class="label-text">{conversation.title}</span>
              {#if conversation.projectId && projectNames[conversation.projectId]}
                <span class="project-badge" data-testid="project-badge"
                  >{projectNames[conversation.projectId]}</span
                >
              {/if}
              {#if badges[conversation.id]}
                <span
                  class={['badge', { finished: badges[conversation.id] === 'finished' }]}
                  data-testid="sidebar-badge"
                  data-kind={badges[conversation.id]}
                  title={badges[conversation.id] === 'waiting'
                    ? i18n.t('waitingElsewhere')
                    : i18n.t('finishedElsewhere')}
                ></span>
              {/if}
            </button>
            <button
              class="dots-button"
              data-testid="recent-conversation-menu"
              aria-label={i18n.t('conversationActions')}
              aria-haspopup="menu"
              aria-expanded={menuForId === conversation.id}
              title={i18n.t('conversationActions')}
              onclick={(event) => {
                event.stopPropagation();
                toggleMenu(conversation.id);
              }}><Icon name="dots" size={16} /></button
            >
          </div>
        {/if}
        {#if menuForId === conversation.id}
          <div class="recent-menu" role="menu" data-testid="sidebar-conversation-menu">
            <button
              role="menuitem"
              data-testid="sidebar-menu-rename"
              onclick={() => startRename(conversation)}
              ><Icon name="pencil" size={15} />{i18n.t('rename')}</button
            >
            <button
              role="menuitem"
              data-testid="sidebar-menu-move"
              onclick={() => startMove(conversation)}
              ><Icon name="folder" size={15} />{i18n.t('moveConversation')}</button
            >
            <button
              role="menuitem"
              data-testid="sidebar-menu-export"
              onclick={() => {
                closeMenus();
                onexportconversation(conversation.id);
              }}><Icon name="file" size={15} />{i18n.t('exportConversation')}</button
            >
            <button
              role="menuitem"
              class="danger"
              data-testid="sidebar-menu-delete"
              onclick={() => {
                closeMenus();
                ondeleteconversation(conversation);
              }}><Icon name="trash" size={15} />{i18n.t('deleteConversation')}</button
            >
          </div>
        {/if}
      </div>
    {/each}
  </div>

  <div class="foot">
    <button
      class={['row', { active: view === 'settings' }]}
      data-testid="nav-settings"
      aria-label={i18n.t('settings')}
      title={collapsed ? i18n.t('settings') : undefined}
      onclick={() => choose('settings')}
    >
      <span class="icon-cell"><Icon name="settings" size={19} /></span>
      <span class="label-text">{i18n.t('settings')}</span>
    </button>
  </div>
</aside>

{#if movingForId}
  <button
    type="button"
    class="move-backdrop"
    aria-label={i18n.t('cancel')}
    onclick={() => (movingForId = null)}
  ></button>
  <div
    class="move-dialog"
    role="dialog"
    aria-modal="true"
    aria-label={i18n.t('moveConversation')}
    data-testid="sidebar-move-dialog"
  >
    <h2>{i18n.t('moveConversation')}</h2>
    <select
      data-testid="sidebar-move-select"
      value={moveDraftProjectId}
      aria-label={i18n.t('project')}
      onchange={(event) => (moveDraftProjectId = event.currentTarget.value)}
    >
      <option value="">{i18n.t('noProject')}</option>
      {#each projects as project (project.id)}
        <option value={project.id}>{project.name}</option>
      {/each}
    </select>
    <div class="move-actions">
      <button data-testid="sidebar-move-save" onclick={saveMove}>{i18n.t('save')}</button>
      <button data-testid="sidebar-move-cancel" onclick={() => (movingForId = null)}
        >{i18n.t('cancel')}</button
      >
    </div>
  </div>
{/if}

<style>
  .sidebar {
    width: 272px;
    flex: none;
    display: flex;
    flex-direction: column;
    padding: 0 8px 10px;
    background: var(--side-ground);
    color: var(--side-ink);
    overflow: hidden;
    transition: width 280ms var(--ease-drawer);
  }
  .sidebar.collapsed {
    width: 64px;
  }
  .sidebar[data-instant='true'] {
    transition: none;
  }

  .label-text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    transition: opacity 180ms var(--ease-out);
  }
  .collapsed .label-text {
    opacity: 0;
    pointer-events: none;
  }

  .brand-row {
    position: relative;
    height: 56px;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .brand-group {
    display: flex;
    align-items: center;
    gap: 2px;
    min-width: 0;
  }
  .mark-cell {
    width: 48px;
    display: grid;
    place-items: center;
    flex: none;
  }
  .brand {
    font: 400 21px var(--serif);
    letter-spacing: 0.01em;
  }
  .collapse {
    width: 34px;
    height: 34px;
    flex: none;
    display: grid;
    place-items: center;
    border-radius: var(--r-control);
    color: var(--side-mute);
    transition:
      opacity 160ms var(--ease-out),
      background-color 120ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .collapse:hover:not(:disabled) {
      background: var(--side-hover);
      color: var(--side-ink);
    }
  }
  /* In the rail the whole mark cell is the expand button. */
  .collapsed .collapse {
    position: absolute;
    inset: 11px 0 11px 0;
    width: 48px;
    height: 34px;
    opacity: 0;
  }
  .collapsed .collapse:focus-visible {
    opacity: 1;
    background: var(--side-hover);
  }
  @media (hover: hover) and (pointer: fine) {
    .collapsed .collapse:hover {
      opacity: 1;
      background: var(--side-hover);
    }
  }

  nav,
  .foot {
    display: grid;
    gap: 2px;
    flex: none;
  }
  nav {
    padding: 4px 0 8px;
  }
  .foot {
    padding-top: 8px;
    border-top: 1px solid var(--side-line);
  }
  .row {
    width: 100%;
    height: 38px;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 0 10px 0 0;
    border-radius: var(--r-control);
    color: var(--side-ink);
    font-size: 14px;
    text-align: left;
    white-space: nowrap;
    overflow: hidden;
    transition:
      background-color 120ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .row:hover:not(:disabled) {
      background: var(--side-hover);
    }
  }
  .row.active {
    background: var(--side-on);
  }
  .icon-cell {
    width: 48px;
    display: grid;
    place-items: center;
    flex: none;
    color: var(--side-mute);
  }
  .row.active .icon-cell {
    color: var(--side-ink);
  }
  @media (hover: hover) and (pointer: fine) {
    .row:hover .icon-cell {
      color: var(--side-ink);
    }
  }

  .history {
    flex: 1;
    min-height: 0;
    overflow: auto;
    transition: opacity 180ms var(--ease-out);
  }
  .collapsed .history {
    opacity: 0;
    pointer-events: none;
    overflow: hidden;
  }
  .section-label {
    padding: 12px 12px 4px;
    font-size: 12.5px;
    color: var(--side-faint);
    white-space: nowrap;
  }
  .filter-row {
    display: flex;
    gap: 6px;
    padding: 0 12px 6px;
  }
  .filter-chip {
    height: 26px;
    padding: 0 10px;
    border: 1px solid var(--side-line);
    border-radius: 999px;
    color: var(--side-mute);
    font-size: 12.5px;
    white-space: nowrap;
  }
  @media (hover: hover) and (pointer: fine) {
    .filter-chip:hover:not(:disabled) {
      background: var(--side-hover);
      color: var(--side-ink);
    }
  }
  .filter-chip.active {
    background: var(--side-on);
    color: var(--side-ink);
  }
  .project-badge {
    flex: none;
    max-width: 96px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 1px 7px;
    border: 1px solid var(--side-line);
    border-radius: 999px;
    color: var(--side-mute);
    font-size: 11px;
  }
  .conversation {
    height: 34px;
    padding-left: 12px;
    color: color-mix(in oklab, var(--side-ink) 86%, transparent);
  }
  .conversation .label-text {
    flex: 1;
  }
  .badge {
    width: 7px;
    height: 7px;
    flex: none;
    border-radius: 50%;
    background: var(--gold);
  }
  .badge.finished {
    background: var(--ok);
  }

  .conversation-wrap {
    position: relative;
  }
  .conversation-line {
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .conversation-line .conversation {
    flex: 1;
    min-width: 0;
  }
  .dots-button {
    width: 28px;
    height: 28px;
    flex: none;
    display: grid;
    place-items: center;
    border-radius: var(--r-control);
    color: var(--side-mute);
    opacity: 0.55;
  }
  .dots-button[aria-expanded='true'] {
    background: var(--side-hover);
    color: var(--side-ink);
    opacity: 1;
  }
  @media (hover: hover) and (pointer: fine) {
    .dots-button:hover {
      background: var(--side-hover);
      color: var(--side-ink);
      opacity: 1;
    }
  }
  .rename-form {
    display: flex;
    gap: 4px;
    align-items: center;
    padding: 3px 0 3px 8px;
  }
  .rename-form input {
    flex: 1;
    min-width: 0;
    height: 30px;
    padding: 0 8px;
    font-size: 13px;
    background: transparent;
    border: 1px solid var(--side-line);
    border-radius: var(--r-control);
    color: var(--side-ink);
  }
  .rename-form button {
    height: 30px;
    padding: 0 8px;
    flex: none;
    font-size: 12.5px;
    border: 1px solid var(--side-line);
    border-radius: var(--r-control);
    color: var(--side-ink);
  }
  @media (hover: hover) and (pointer: fine) {
    .rename-form button:hover {
      background: var(--side-hover);
    }
  }
  .recent-menu {
    display: grid;
    gap: 2px;
    margin: 2px 0 6px 12px;
    padding: 6px;
    border: 1px solid var(--side-line);
    border-radius: var(--r-control);
    background: var(--surface);
    box-shadow: var(--shadow);
  }
  .recent-menu button {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    padding: 0 8px;
    border-radius: var(--r-control);
    font-size: 13px;
    text-align: left;
    color: var(--side-ink);
  }
  @media (hover: hover) and (pointer: fine) {
    .recent-menu button:hover {
      background: var(--side-hover);
    }
  }
  .recent-menu button.danger {
    color: var(--danger);
  }
  .move-backdrop {
    position: fixed;
    inset: 0;
    z-index: 59;
    border: 0;
    padding: 0;
    background: rgb(0 0 0 / 45%);
    transition: opacity 200ms var(--ease-out);
  }
  .move-backdrop:active:not(:disabled) {
    transform: none;
  }
  .move-dialog {
    position: fixed;
    top: 50%;
    left: 50%;
    transform: translate(-50%, -50%);
    z-index: 60;
    width: min(340px, 90vw);
    display: grid;
    gap: 12px;
    padding: 20px;
    background: var(--surface);
    border: 1px solid var(--side-line);
    border-radius: var(--r-control);
    box-shadow: var(--shadow);
    color: var(--side-ink);
    transition: opacity 200ms var(--ease-out);
  }
  /* Centered dialog: fade only — a transform here would drop the
     translate(-50%, -50%) centering during the entrance. */
  @starting-style {
    .move-dialog {
      opacity: 0;
    }
  }
  .move-dialog h2 {
    font-size: 16px;
  }
  .move-dialog select {
    height: 36px;
    padding: 0 10px;
    font-size: 14px;
    background: transparent;
    border: 1px solid var(--side-line);
    border-radius: var(--r-control);
    color: var(--side-ink);
  }
  .move-actions {
    display: flex;
    gap: 8px;
    justify-content: flex-end;
  }
  .move-actions button {
    height: 32px;
    padding: 0 14px;
    font-size: 13px;
    border: 1px solid var(--side-line);
    border-radius: var(--r-control);
    color: var(--side-ink);
  }
  @media (hover: hover) and (pointer: fine) {
    .move-actions button:hover {
      background: var(--side-hover);
    }
  }
</style>
