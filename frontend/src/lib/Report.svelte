<script lang="ts">
  // Long-form report view: outline approval, persisted sections, pause/resume/
  // cancel and the enforced budget (#86), plus per-section revision and a
  // versioned export that preserves approved work (#87).
  import { i18n } from './i18n.svelte';
  import Icon from './Icon.svelte';
  import Markdown from './Markdown.svelte';
  import { canCancel, canMutate, canPause, canResume, type ReportPhase } from './reportPhase';
  import type { GenerationTask, SectionState } from './types';

  type OutlineDraft = { title: string; requirements: string };
  type CreateRequest = {
    title: string;
    prompt: string;
    outline: { id: string; title: string; requirements: string }[];
    budgetTokens: number;
  };
  type RewriteRequest = { sectionId: string; old: string; next: string };
  type ContinueRequest = { sectionId: string; instruction: string };

  let {
    task = null,
    phase = 'idle',
    error = '',
    notice = '',
    onCreate,
    onApprove,
    onPause,
    onResume,
    onCancel,
    onApproveSection,
    onRegenerateSection,
    onRewriteSelection,
    onContinueSection,
    onExport,
  }: {
    task: GenerationTask | null;
    /** Streaming runs and synchronous edits are distinct; Pause and Cancel stay
     *  usable in both, document mutations only in `idle` (ticket #141). */
    phase?: ReportPhase;
    error?: string;
    notice?: string;
    onCreate: (req: CreateRequest) => void;
    onApprove: () => void;
    onPause: () => void;
    onResume: () => void;
    onCancel: () => void;
    onApproveSection: (sectionId: string) => void;
    onRegenerateSection: (sectionId: string) => void;
    onRewriteSelection: (req: RewriteRequest) => void;
    onContinueSection: (req: ContinueRequest) => void;
    onExport: () => void;
  } = $props();

  // Draft fields are keyed by section so revising one section never clears
  // another section's in-progress selection.
  let rewriteOld = $state<Record<string, string>>({});
  let rewriteNew = $state<Record<string, string>>({});
  let continueNote = $state<Record<string, string>>({});

  let title = $state('');
  let prompt = $state('');
  let budget = $state(32000);
  let entries = $state<OutlineDraft[]>([
    { title: '', requirements: '' },
    { title: '', requirements: '' },
  ]);

  function addEntry() {
    entries = [...entries, { title: '', requirements: '' }];
  }

  function removeEntry(index: number) {
    entries = entries.filter((_, i) => i !== index);
  }

  function submit(event: SubmitEvent) {
    event.preventDefault();
    const outline = entries
      .map((entry, i) => ({
        id: `o${i + 1}`,
        title: entry.title.trim(),
        requirements: entry.requirements.trim(),
      }))
      .filter((entry) => entry.title !== '');
    if (outline.length === 0) return;
    onCreate({
      title: title.trim(),
      prompt: prompt.trim(),
      outline,
      budgetTokens: Number(budget) || 32_000,
    });
    title = '';
    prompt = '';
    entries = [
      { title: '', requirements: '' },
      { title: '', requirements: '' },
    ];
  }

  function sectionLabel(state: SectionState): string {
    switch (state) {
      case 'drafting':
        return i18n.t('sectionDrafting');
      case 'done':
        return i18n.t('sectionDone');
      case 'approved':
        return i18n.t('sectionApproved');
      default:
        return i18n.t('sectionQueued');
    }
  }
</script>

<section class="view" data-testid="report-view">
  <h1>{i18n.t('report')}</h1>

  {#if !task}
    <form class="report-form" onsubmit={submit}>
      <h2 data-testid="report-new">{i18n.t('reportNew')}</h2>
      <label>
        <span>{i18n.t('reportTitleField')}</span>
        <input data-testid="report-title" bind:value={title} aria-label={i18n.t('reportTitleField')} />
      </label>
      <label>
        <span>{i18n.t('reportPrompt')}</span>
        <textarea data-testid="report-prompt" bind:value={prompt} aria-label={i18n.t('reportPrompt')} rows="3"></textarea>
      </label>
      <fieldset data-testid="report-outline-editor">
        <legend>{i18n.t('reportOutline')}</legend>
        {#each entries as entry, index (index)}
          <div class="outline-entry" data-testid="report-outline-entry">
            <input
              data-testid="report-outline-title"
              bind:value={entry.title}
              placeholder={i18n.t('reportSectionTitle')}
              aria-label={i18n.t('reportSectionTitle')}
            />
            <input
              data-testid="report-outline-requirements"
              bind:value={entry.requirements}
              placeholder={i18n.t('reportRequirements')}
              aria-label={i18n.t('reportRequirements')}
            />
            <button type="button" data-testid="report-remove-outline" aria-label={i18n.t('reportCancel')} onclick={() => removeEntry(index)}>
              <Icon name="close" size={16} />
            </button>
          </div>
        {/each}
        <button type="button" class="setting-button" data-testid="report-add-outline" onclick={addEntry}>
          {i18n.t('reportAddSection')}
        </button>
      </fieldset>
      <label>
        <span>{i18n.t('reportBudget')}</span>
        <input data-testid="report-budget-input" type="number" min="1" bind:value={budget} aria-label={i18n.t('reportBudget')} />
      </label>
      <button type="submit" class="primary" data-testid="report-create">{i18n.t('reportCreate')}</button>
    </form>
  {:else}
    <div class="report-head">
      <div>
        <h2 data-testid="report-task-title">{task.title}</h2>
        <span class="status" data-testid="report-status">{task.status}</span>
      </div>
      <div class="budget" data-testid="report-budget" aria-label={i18n.t('reportBudget')}>
        <span>{i18n.t('reportUsed')}</span>
        <strong data-testid="report-budget-used">{i18n.formatNumber(task.usedTokens)}</strong>
        <span>/</span>
        <span data-testid="report-budget-total">{i18n.formatNumber(task.budgetTokens)}</span>
      </div>
    </div>

    {#if !task.outlineApproved}
      <div class="outline" data-testid="report-outline">
        <h3>{i18n.t('reportOutline')}</h3>
        {#each task.outline as item (item.id)}
          <div class="outline-item" data-testid="report-outline-item">
            <span>{item.title}</span>
            {#if item.requirements}<small>{item.requirements}</small>{/if}
          </div>
        {/each}
        <button class="primary" data-testid="report-approve" disabled={!canMutate(phase)} onclick={onApprove}>
          {i18n.t('reportApprove')}
        </button>
      </div>
    {/if}

    <div class="sections" data-testid="report-sections">
      <h3>{i18n.t('reportSections')}</h3>
      {#each task.sections as section (section.id)}
        <article class="section" data-testid="report-section" data-state={section.state}>
          <header>
            <span class="position">{section.position}</span>
            <strong>{section.title}</strong>
            <span class="state" data-testid="report-section-state">{sectionLabel(section.state)}</span>
          </header>
          {#if section.state === 'done' || section.state === 'approved'}
            <div class="section-content" data-testid="report-section-content">
              <Markdown text={section.content} />
            </div>
            <span class="version" data-testid="report-section-version">
              {i18n.t('reportVersion')} {section.version}
            </span>
            <div class="section-edit" data-testid="report-section-edit">
              <button
                data-testid="report-section-approve"
                disabled={!canMutate(phase) || section.state === 'approved'}
                onclick={() => onApproveSection(section.id)}
              >{i18n.t('reportApproveSection')}</button>
              <button
                data-testid="report-section-regenerate"
                disabled={!canMutate(phase)}
                onclick={() => onRegenerateSection(section.id)}
              >{i18n.t('reportRegenerate')}</button>
              <label>
                <span>{i18n.t('reportFindText')}</span>
                <input
                  data-testid="report-rewrite-old"
                  bind:value={rewriteOld[section.id]}
                  aria-label={`${i18n.t('reportFindText')} ${section.position}`}
                />
              </label>
              <label>
                <span>{i18n.t('reportReplacement')}</span>
                <input
                  data-testid="report-rewrite-new"
                  bind:value={rewriteNew[section.id]}
                  aria-label={`${i18n.t('reportReplacement')} ${section.position}`}
                />
              </label>
              <button
                data-testid="report-rewrite"
                disabled={!canMutate(phase) || !rewriteOld[section.id]}
                onclick={() => onRewriteSelection({
                  sectionId: section.id,
                  old: rewriteOld[section.id] ?? '',
                  next: rewriteNew[section.id] ?? '',
                })}
              >{i18n.t('reportRewriteSelection')}</button>
              <label>
                <span>{i18n.t('reportContinueInstruction')}</span>
                <input
                  data-testid="report-continue-note"
                  bind:value={continueNote[section.id]}
                  aria-label={`${i18n.t('reportContinueInstruction')} ${section.position}`}
                />
              </label>
              <button
                data-testid="report-continue"
                disabled={!canMutate(phase)}
                onclick={() => onContinueSection({
                  sectionId: section.id,
                  instruction: continueNote[section.id] ?? '',
                })}
              >{i18n.t('reportContinue')}</button>
            </div>
          {/if}
        </article>
      {/each}
    </div>

    <div class="controls">
      <button data-testid="report-pause" disabled={!canPause(task.status)} onclick={onPause}>
        {i18n.t('reportPause')}
      </button>
      <button data-testid="report-resume" disabled={!canResume(task.status)} onclick={onResume}>
        {i18n.t('reportResume')}
      </button>
      <button data-testid="report-cancel" disabled={!canCancel(task.status)} onclick={onCancel}>
        {i18n.t('reportCancel')}
      </button>
      <button class="primary" data-testid="report-export" disabled={!canMutate(phase) || !task.outlineApproved} onclick={onExport}>
        {i18n.t('reportExport')}
      </button>
    </div>
  {/if}

  {#if notice}
    <p class="notice" data-testid="report-notice" role="status">{notice}</p>
  {/if}
  {#if error}
    <p class="error" data-testid="report-error" role="alert">{i18n.t('reportError')}: {error}</p>
  {/if}
</section>

<style>
  .report-form { display: grid; gap: 14px; max-width: 640px; }
  .report-form h2 { margin: 0; font: 400 24px/1.2 var(--serif); }
  .report-form label { display: grid; gap: 6px; color: var(--mute); font-size: 13.5px; }
  .report-form input, .report-form textarea {
    width: 100%; padding: 9px 12px; border: 1px solid var(--line); border-radius: var(--r-control);
    background: var(--surface); color: var(--text); font: inherit;
  }
  fieldset { display: grid; gap: 8px; margin: 0; padding: 12px; border: 1px solid var(--line); border-radius: var(--r-card); }
  legend { padding: 0 6px; color: var(--mute); font-size: 13px; }
  .outline-entry { display: grid; grid-template-columns: 1fr 1fr auto; gap: 8px; align-items: center; }
  .outline-entry button { width: 32px; height: 32px; border-color: var(--line); border-radius: var(--r-control); }
  .report-form > button { justify-self: start; }

  .report-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 20px; margin-bottom: 24px; }
  .report-head h2 { margin: 0 0 4px; font: 400 28px/1.15 var(--serif); }
  .status { color: var(--mute); font: 12px var(--mono); }
  .budget { display: flex; align-items: baseline; gap: 6px; padding: 8px 12px; border: 1px solid var(--line); border-radius: var(--r-card); color: var(--mute); font-size: 13px; }
  .budget strong { color: var(--text); font-variant-numeric: tabular-nums; }
  h3 { margin: 24px 0 10px; font-size: 15px; }
  .outline, .sections { max-width: 760px; }
  .outline-item { display: flex; justify-content: space-between; gap: 12px; padding: 9px 12px; border-bottom: 1px solid var(--line); }
  .outline-item small { color: var(--mute); }
  .outline button { margin-top: 12px; }
  .section { margin-bottom: 10px; padding: 12px 14px; border: 1px solid var(--line); border-radius: var(--r-card); background: var(--surface); }
  .section header { display: flex; align-items: center; gap: 10px; }
  .section .position { color: var(--faint); font: 12px var(--mono); }
  .section .state { margin-left: auto; color: var(--mute); font-size: 12.5px; }
  .section-content { margin-top: 10px; line-height: 1.65; }
  .section[data-state='drafting'] { border-color: var(--violet); }
  .version { display: inline-block; margin-top: 8px; color: var(--mute); font: 12px var(--mono); }
  .section-edit { display: flex; flex-wrap: wrap; align-items: end; gap: 8px; margin-top: 10px; padding-top: 10px; border-top: 1px solid var(--line); }
  .section-edit label { display: grid; gap: 4px; color: var(--mute); font-size: 12.5px; }
  .section-edit input { min-width: 160px; padding: 6px 9px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--surface); color: var(--text); font: inherit; }
  .section-edit button { height: 32px; padding: 0 12px; border-color: var(--line-strong); border-radius: var(--r-control); }
  .controls { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 20px; }
  .controls button { height: 34px; padding: 0 14px; border-color: var(--line-strong); border-radius: var(--r-control); }
  .notice { margin-top: 14px; color: var(--mute); font-size: 13px; }
  .error { color: var(--danger); }
</style>
