<script lang="ts">
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import { parseSkillMd } from './skills';
  import type { SkillDetail, SkillList, SkillSettings, SkillSummary } from './types';

  let {
    open = false,
    report,
    settings,
    modeToolIds = [],
    activeSkills = [],
    toggleBusy = false,
    onclose = () => {},
    onskilltoggle = () => {},
    onloaddetail = async () => null as unknown as SkillDetail,
    onsave = async () => {},
    ondelete = () => {},
    ontoggleglobal = () => {},
    ontrust = () => {},
    onuntrust = () => {},
  }: {
    open?: boolean;
    report: SkillList;
    settings: SkillSettings | null;
    /** Declared toolset of the active Mode; empty means an open built-in. */
    modeToolIds?: string[];
    activeSkills?: string[];
    /** True while the global-source toggle round-trip is in flight. */
    toggleBusy?: boolean;
    onclose?: () => void;
    onskilltoggle?: (name: string) => void;
    onloaddetail?: (name: string) => Promise<SkillDetail>;
    onsave?: (name: string, content: string) => Promise<void>;
    ondelete?: (name: string) => void;
    ontoggleglobal?: (include: boolean) => void;
    ontrust?: (root: string) => void;
    onuntrust?: (root: string) => void;
  } = $props();

  let tab = $state<'installed' | 'import'>('installed');
  let expanded = $state<string | null>(null);
  let details = $state<Record<string, SkillDetail>>({});
  let loadingDetail = $state<string | null>(null);
  let importText = $state('');
  let importBusy = $state(false);
  let importError = $state<string | null>(null);
  let importSaved = $state(false);
  let actionError = $state<string | null>(null);

  const parsed = $derived(importText.trim() ? parseSkillMd(importText) : null);

  // A new drawer session starts clean: a failure from a previous toggle must
  // not stick to the top of the drawer after the catalog has loaded fine.
  $effect(() => {
    if (open) actionError = null;
  });

  function warnTools(skill: SkillSummary): string[] {
    if (modeToolIds.length === 0) return [];
    const tools = skill.allowedTools ?? details[skill.name]?.allowedTools ?? [];
    return tools.filter((tool) => !modeToolIds.includes(tool));
  }

  async function toggleExpand(name: string) {
    if (expanded === name) {
      expanded = null;
      return;
    }
    expanded = name;
    if (!details[name]) {
      loadingDetail = name;
      actionError = null;
      try {
        details[name] = await onloaddetail(name);
        actionError = null;
      } catch (cause) {
        actionError = cause instanceof Error ? cause.message : String(cause);
        expanded = null;
      } finally {
        loadingDetail = null;
      }
    }
  }

  async function saveImport() {
    if (!parsed || !parsed.ok || importBusy) return;
    importBusy = true;
    importError = null;
    importSaved = false;
    try {
      await onsave(parsed.skill.name, importText);
      importSaved = true;
      importText = '';
    } catch (cause) {
      importError = cause instanceof Error ? cause.message : String(cause);
    } finally {
      importBusy = false;
    }
  }

  function errorCopy(code: string): string {
    if (code === 'frontmatter-start') return i18n.t('skillErrStart');
    if (code === 'frontmatter-end') return i18n.t('skillErrEnd');
    if (code === 'skill-name') return i18n.t('skillErrName');
    return i18n.t('skillErrDescription');
  }
</script>

{#if open}
  <div
    class="drawer-backdrop"
    data-testid="skills-drawer-backdrop"
    onclick={onclose}
    aria-hidden="true"
  ></div>
  <aside class="drawer" data-testid="skills-drawer" aria-label={i18n.t('skillsTitle')}>
    <div class="drawer-head">
      <h2>{i18n.t('skillsTitle')}</h2>
      <button
        type="button"
        data-testid="skills-drawer-close"
        aria-label={i18n.t('cancel')}
        onclick={onclose}
      >
        <Icon name="close" size={16} />
      </button>
    </div>
    <div class="tabs" role="tablist">
      <button
        type="button"
        role="tab"
        aria-selected={tab === 'installed'}
        data-testid="skills-tab-installed"
        class:active={tab === 'installed'}
        onclick={() => (tab = 'installed')}>{i18n.t('skillsTabInstalled')}</button
      >
      <button
        type="button"
        role="tab"
        aria-selected={tab === 'import'}
        data-testid="skills-tab-import"
        class:active={tab === 'import'}
        onclick={() => (tab = 'import')}>{i18n.t('skillsTabImport')}</button
      >
    </div>
    <div class="drawer-body">
      {#if actionError}
        <p class="notice" role="alert">{actionError}</p>
      {/if}
      {#if tab === 'installed'}
        <label class="global-toggle">
          <input
            type="checkbox"
            data-testid="skills-global-toggle"
            checked={settings?.includeGlobalAgents ?? false}
            disabled={toggleBusy}
            onchange={(e) => ontoggleglobal(e.currentTarget.checked)}
          />
          <span>{i18n.t('skillGlobalToggle')}</span>
          {#if toggleBusy}<span
              class="loading"
              data-testid="skills-global-toggle-busy"
              aria-live="polite">…</span
            >{/if}
        </label>
        {#if (report.needsTrust ?? []).length > 0}
          <section aria-label={i18n.t('skillTrustTitle')}>
            <h3>{i18n.t('skillTrustTitle')}</h3>
            {#each report.needsTrust ?? [] as root (root)}
              <div class="trust-row" data-testid="skill-trust-row" data-root={root}>
                <span class="trust-root">{root}</span>
                <button
                  type="button"
                  data-testid="skill-trust-approve"
                  onclick={() => ontrust(root)}
                >
                  {i18n.t('skillTrustApprove')}
                </button>
              </div>
            {/each}
          </section>
        {/if}
        {#if (settings?.trustedRoots ?? []).length > 0}
          <section>
            <h3>{i18n.t('skillTrusted')}</h3>
            {#each settings?.trustedRoots ?? [] as root (root)}
              <div class="trust-row" data-testid="skill-trusted-row" data-root={root}>
                <span class="trust-root">{root}</span>
                <button
                  type="button"
                  data-testid="skill-trust-revoke"
                  onclick={() => onuntrust(root)}
                >
                  {i18n.t('skillTrustRemove')}
                </button>
              </div>
            {/each}
          </section>
        {/if}
        {#if report.skills.length === 0}
          <p class="empty" data-testid="skills-empty">{i18n.t('skillsEmpty')}</p>
        {/if}
        {#each report.skills as skill (skill.name)}
          {@const active = activeSkills.includes(skill.name)}
          {@const outside = warnTools(skill)}
          <article class="skill-card" data-testid="skill-row" data-name={skill.name}>
            <div class="skill-top">
              <div>
                <div class="skill-name">/{skill.name}</div>
                <div class="skill-desc">{skill.description}</div>
                <div class="skill-badges">
                  <span class="src-badge">{skill.source}</span>
                  {#if active}<span class="badge-active">{i18n.t('skillActive')}</span>{/if}
                  {#if skill.disableModelInvocation}<span class="badge-manual"
                      >{i18n.t('skillManualOnly')}</span
                    >{/if}
                </div>
              </div>
              <button
                type="button"
                data-testid="skill-toggle"
                data-name={skill.name}
                class:active
                aria-pressed={active}
                title={active ? i18n.t('skillDeactivate') : i18n.t('skillActivate')}
                onclick={() => onskilltoggle(skill.name)}
                >{active ? i18n.t('skillDeactivate') : i18n.t('skillActivate')}</button
              >
            </div>
            {#if outside.length > 0}
              <p class="warn" data-testid="skill-tools-warning" role="alert">
                {i18n.t('skillToolsWarning').replace('{tools}', outside.join(', '))}
              </p>
            {/if}
            {#if expanded === skill.name && details[skill.name]}
              <pre class="skill-body" data-testid="skill-body">{details[skill.name].body}</pre>
            {/if}
            <div class="skill-actions">
              <button
                type="button"
                data-testid="skill-view-body"
                onclick={() => void toggleExpand(skill.name)}
              >
                {expanded === skill.name ? i18n.t('skillHideBody') : i18n.t('skillShowBody')}
              </button>
              {#if skill.source === 'user-sasmita'}
                <button
                  type="button"
                  data-testid="skill-delete"
                  onclick={() => ondelete(skill.name)}
                >
                  {i18n.t('skillDelete')}
                </button>
              {/if}
              {#if loadingDetail === skill.name}<span class="loading">…</span>{/if}
            </div>
          </article>
        {/each}
      {:else}
        <label class="import-label" for="skill-import-text">{i18n.t('skillImportLabel')}</label>
        <textarea
          id="skill-import-text"
          data-testid="skill-import-text"
          bind:value={importText}
          rows="14"
          placeholder={i18n.t('skillImportPlaceholder')}
          aria-label={i18n.t('skillImportLabel')}></textarea>
        {#if parsed && !parsed.ok}
          <p class="notice" role="alert" data-testid="skill-import-error">
            {errorCopy(parsed.error)}
          </p>
        {/if}
        {#if importError}
          <p class="notice" role="alert" data-testid="skill-import-error">{importError}</p>
        {/if}
        {#if importSaved}
          <p class="ok" data-testid="skill-import-saved">{i18n.t('skillImportSaved')}</p>
        {/if}
        <button
          type="button"
          class="primary"
          data-testid="skill-import-save"
          disabled={!parsed || !parsed.ok || importBusy}
          onclick={() => void saveImport()}>{i18n.t('skillImportSave')}</button
        >
      {/if}
    </div>
  </aside>
{/if}

<style>
  .drawer-backdrop {
    position: fixed;
    inset: 0;
    z-index: 40;
    background: rgb(0 0 0 / 0.45);
    transition: opacity 240ms var(--ease-out);
  }
  .drawer {
    position: fixed;
    top: 0;
    right: 0;
    bottom: 0;
    z-index: 41;
    width: min(420px, 100vw);
    background: var(--surface);
    border-left: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    box-shadow: var(--shadow);
    transition: transform 320ms var(--ease-drawer);
  }
  @starting-style {
    .drawer-backdrop {
      opacity: 0;
    }
    .drawer {
      transform: translateX(100%);
    }
  }
  .drawer-head {
    padding: 14px 18px;
    border-bottom: 1px solid var(--line);
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .drawer-head h2 {
    margin: 0;
    font-size: 16px;
  }
  .tabs {
    display: flex;
    gap: 4px;
    padding: 10px 18px 0;
    border-bottom: 1px solid var(--line);
  }
  .tabs button {
    padding: 8px 12px;
    border-radius: 10px 10px 0 0;
    color: var(--mute);
  }
  .tabs button.active {
    color: var(--text);
    background: var(--raise);
  }
  .drawer-body {
    flex: 1;
    overflow-y: auto;
    padding: 16px 18px;
    display: grid;
    gap: 12px;
    align-content: start;
  }
  .notice {
    color: var(--danger);
    font-size: 13.5px;
    margin: 0;
  }
  .ok {
    color: var(--ok);
    font-size: 13.5px;
    margin: 0;
  }
  .empty {
    color: var(--faint);
  }
  h3 {
    font-size: 13px;
    color: var(--faint);
    margin: 4px 0 0;
  }
  .global-toggle {
    display: flex;
    gap: 8px;
    align-items: center;
    font-size: 14px;
  }
  .trust-row {
    display: flex;
    gap: 8px;
    align-items: center;
    justify-content: space-between;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: 10px;
  }
  .trust-root {
    font-family: var(--mono);
    font-size: 12.5px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .skill-card {
    border: 1px solid var(--line);
    border-radius: 12px;
    padding: 12px;
    display: grid;
    gap: 8px;
  }
  .skill-top {
    display: flex;
    gap: 10px;
    justify-content: space-between;
    align-items: flex-start;
  }
  .skill-name {
    font-family: var(--mono);
    color: var(--accent);
  }
  .skill-desc {
    color: var(--mute);
    font-size: 13.5px;
  }
  .skill-badges {
    display: flex;
    gap: 6px;
    margin-top: 4px;
  }
  .src-badge {
    font-size: 11px;
    color: var(--faint);
    border: 1px solid var(--line);
    border-radius: 999px;
    padding: 1px 8px;
  }
  .badge-active {
    font-size: 11px;
    color: var(--ok);
  }
  .badge-manual {
    font-size: 11px;
    color: var(--gold);
  }
  .warn {
    color: var(--gold);
    font-size: 13px;
    margin: 0;
  }
  .skill-body {
    white-space: pre-wrap;
    font-size: 12.5px;
    background: var(--raise);
    border-radius: 8px;
    padding: 10px;
    margin: 0;
    max-height: 240px;
    overflow-y: auto;
  }
  .skill-actions {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .skill-actions button {
    color: var(--mute);
    font-size: 13px;
  }
  @media (hover: hover) and (pointer: fine) {
    .skill-actions button:hover {
      color: var(--text);
    }
  }
  .import-label {
    font-size: 13px;
    color: var(--faint);
  }
  textarea {
    width: 100%;
    resize: vertical;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--raise);
    color: var(--text);
    font-family: var(--mono);
    font-size: 12.5px;
    padding: 10px;
  }
  .primary {
    background: var(--ink-btn);
    color: var(--ink-btn-text);
    border-radius: 10px;
    padding: 10px;
    font-weight: 600;
  }
  .primary:disabled {
    opacity: 0.45;
  }
</style>
