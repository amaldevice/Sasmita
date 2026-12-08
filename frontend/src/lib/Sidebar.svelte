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
  } = $props();

  const projectNames = $derived(Object.fromEntries(projects.map((p) => [p.id, p.name])));

  const visibleConversations = $derived(
    projectFilter === 'none' ? conversations.filter((c) => !c.projectId) : conversations,
  );

  const items: { view: ShellView; icon: string; key: StringKey; test: string }[] = [
    { view: 'chat', icon: 'compose', key: 'newChat', test: 'nav-new-chat' },
    { view: 'search', icon: 'search', key: 'search', test: 'nav-search' },
    { view: 'projects', icon: 'folder', key: 'projects', test: 'nav-projects' },
    { view: 'artifacts', icon: 'grid', key: 'artifacts', test: 'nav-artifacts' },
    { view: 'report', icon: 'file', key: 'report', test: 'nav-report' },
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
</script>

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
        onclick={() => onfilter?.('all')}
      >{i18n.t('filterAll')}</button>
      <button
        class={['filter-chip', { active: projectFilter === 'none' }]}
        data-testid="filter-no-project"
        aria-pressed={projectFilter === 'none'}
        onclick={() => onfilter?.('none')}
      >{i18n.t('filterNoProject')}</button>
    </div>
    {#each visibleConversations as conversation (conversation.id)}
      <button
        class={['row', 'conversation', { active: conversation.id === selectedId && view === 'chat' }]}
        data-testid="recent-conversation"
        title={conversation.title}
        tabindex={collapsed ? -1 : 0}
        aria-current={conversation.id === selectedId ? 'true' : undefined}
        onclick={() => open(conversation.id)}
      >
        <span class="label-text">{conversation.title}</span>
        {#if conversation.projectId && projectNames[conversation.projectId]}
          <span class="project-badge" data-testid="project-badge">{projectNames[conversation.projectId]}</span>
        {/if}
        {#if badges[conversation.id]}
          <span
            class={['badge', { finished: badges[conversation.id] === 'finished' }]}
            data-testid="sidebar-badge"
            data-kind={badges[conversation.id]}
            title={badges[conversation.id] === 'waiting' ? i18n.t('waitingElsewhere') : i18n.t('finishedElsewhere')}
          ></span>
        {/if}
      </button>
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
    transition: width 300ms var(--ease-out);
  }
  .sidebar.collapsed { width: 64px; }
  .sidebar[data-instant='true'] { transition: none; }

  .label-text { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; transition: opacity 180ms var(--ease-out); }
  .collapsed .label-text { opacity: 0; pointer-events: none; }

  .brand-row { position: relative; height: 56px; flex: none; display: flex; align-items: center; justify-content: space-between; }
  .brand-group { display: flex; align-items: center; gap: 2px; min-width: 0; }
  .mark-cell { width: 48px; display: grid; place-items: center; flex: none; }
  .brand { font: 400 21px var(--serif); letter-spacing: 0.01em; }
  .collapse {
    width: 34px; height: 34px; flex: none; display: grid; place-items: center;
    border-radius: var(--r-control); color: var(--side-mute);
    transition: opacity 160ms var(--ease-out), background-color 120ms var(--ease-out);
  }
  .collapse:hover:not(:disabled) { background: var(--side-hover); color: var(--side-ink); }
  /* In the rail the whole mark cell is the expand button. */
  .collapsed .collapse { position: absolute; inset: 11px 0 11px 0; width: 48px; height: 34px; opacity: 0; }
  .collapsed .collapse:hover, .collapsed .collapse:focus-visible { opacity: 1; background: var(--side-hover); }

  nav, .foot { display: grid; gap: 2px; flex: none; }
  nav { padding: 4px 0 8px; }
  .foot { padding-top: 8px; border-top: 1px solid var(--side-line); }
  .row {
    width: 100%; height: 38px; display: flex; align-items: center; gap: 4px;
    padding: 0 10px 0 0; border-radius: var(--r-control);
    color: var(--side-ink); font-size: 14px; text-align: left; white-space: nowrap; overflow: hidden;
    transition: background-color 120ms var(--ease-out);
  }
  .row:hover:not(:disabled) { background: var(--side-hover); }
  .row.active { background: var(--side-on); }
  .icon-cell { width: 48px; display: grid; place-items: center; flex: none; color: var(--side-mute); }
  .row:hover .icon-cell, .row.active .icon-cell { color: var(--side-ink); }

  .history { flex: 1; min-height: 0; overflow: auto; transition: opacity 180ms var(--ease-out); }
  .collapsed .history { opacity: 0; pointer-events: none; overflow: hidden; }
  .section-label { padding: 12px 12px 4px; font-size: 12.5px; color: var(--side-faint); white-space: nowrap; }
  .filter-row { display: flex; gap: 6px; padding: 0 12px 6px; }
  .filter-chip {
    height: 26px; padding: 0 10px; border: 1px solid var(--side-line);
    border-radius: 999px; color: var(--side-mute); font-size: 12.5px; white-space: nowrap;
  }
  .filter-chip:hover:not(:disabled) { background: var(--side-hover); color: var(--side-ink); }
  .filter-chip.active { background: var(--side-on); color: var(--side-ink); }
  .project-badge {
    flex: none; max-width: 96px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    padding: 1px 7px; border: 1px solid var(--side-line); border-radius: 999px;
    color: var(--side-mute); font-size: 11px;
  }
  .conversation { height: 34px; padding-left: 12px; color: color-mix(in oklab, var(--side-ink) 86%, transparent); }
  .conversation .label-text { flex: 1; }
  .badge { width: 7px; height: 7px; flex: none; border-radius: 50%; background: var(--gold); }
  .badge.finished { background: var(--ok); }
</style>
