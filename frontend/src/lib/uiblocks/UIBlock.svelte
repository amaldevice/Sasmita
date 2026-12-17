<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import type { UIData, UIBlock } from '../types';
  import { bindingKey, dataKey, displayValue, withState } from '../uiblocks';
  import { i18n } from '../i18n.svelte';
  import { initialCommitState, reduceCommit, type CommitState } from './commitState';
  import Icon from '../Icon.svelte';
  import Callout from './Callout.svelte';
  import Chart from './Chart.svelte';
  import EvidenceStrip from './EvidenceStrip.svelte';
  import FollowUps from './FollowUps.svelte';
  import GuidedForm from './GuidedForm.svelte';
  import Kpi from './Kpi.svelte';
  import Math from './Math.svelte';
  import Mermaid from './Mermaid.svelte';
  import Table from './Table.svelte';
  import Timeline from './Timeline.svelte';

  interface Props {
    block: UIBlock;
    getUIData: (ref: string, limit: number) => Promise<UIData>;
    onStateCommit: (blockId: string, patch: Record<string, unknown>) => void;
    onStateDraft?: (blockId: string, patch: Record<string, unknown>) => void;
    inWorkbench?: boolean;
    expanded?: boolean;
    actionsDisabled?: boolean;
    historicalTurn?: boolean;
    onExpand?: () => void;
    onOpenArtifact?: (artifactId: string) => void;
    onContinueTurn?: (prompt: string) => Promise<void> | void;
  }
  let {
    block,
    getUIData,
    onStateCommit,
    onStateDraft,
    inWorkbench = false,
    expanded = false,
    actionsDisabled = false,
    historicalTurn = false,
    onExpand,
    onOpenArtifact,
    onContinueTurn,
  }: Props = $props();

  // Named uiState: a variable called `state` would make `$state(...)` parse as
  // a store subscription in Svelte. untrack keeps the initial value synchronous
  // so a fast interaction cannot race with a deferred effect.
  let uiState = $state<Record<string, unknown>>(untrack(() => ({ ...(block.spec?.state ?? {}) })));
  let dataRows = $state<Record<string, unknown>[]>([]);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const initialId = untrack(() => block.blockId);
  let currentId = initialId;
  let commitState = $state<CommitState>(initialCommitState(initialId));

  const chartComponent = $derived(block.spec?.components.find((c) => c.type === 'chart'));
  const threshold = $derived(Number(uiState.threshold ?? Number.MAX_SAFE_INTEGER));
  const resolution = $derived(String(uiState.resolution ?? ''));
  const showErrors = $derived(Boolean(uiState.showErrors));
  const chartPoints = $derived(
    (chartComponent?.values ?? []).filter((point) => Number(point.value ?? 0) <= threshold),
  );

  function cancelPending(): void {
    if (timer) clearTimeout(timer);
    timer = undefined;
  }

  $effect(() => {
    const incoming = block.spec?.state;
    if (block.blockId !== currentId) {
      currentId = block.blockId;
      // A patch still waiting for the 300 ms timer must not land on a new block.
      cancelPending();
      commitState = reduceCommit(commitState, { type: 'RESET', blockId: currentId });
      uiState = { ...(incoming ?? {}) };
      dataRows = [];
      return;
    }
    if (!incoming || commitState.phase === 'dirty') return;
    const current = untrack(() => uiState);
    const changed = Object.entries(incoming).some(([key, value]) => current[key] !== value);
    if (changed) {
      uiState = { ...current, ...incoming };
    }
  });

  let loadedDataKey = '';

  $effect(() => {
    const spec = block.spec;
    if (!spec) {
      loadedDataKey = '';
      return;
    }
    const entries = spec.components
      .map((component) => {
        const key = dataKey(component.dataRef);
        const source = key ? spec.data?.[key]?.source : undefined;
        return source ? { source, limit: component.type === 'table' ? 200 : 5000 } : null;
      })
      .filter((entry): entry is { source: string; limit: number } => entry !== null);
    const nextKey = `${block.blockId}|${entries.map((e) => `${e.source}:${e.limit}`).join(',')}`;
    if (nextKey === loadedDataKey) return;
    loadedDataKey = nextKey;
    let cancelled = false;
    for (const entry of entries) {
      void getUIData(entry.source, entry.limit)
        .then((data) => {
          if (!cancelled) dataRows = data.rows;
        })
        .catch(() => {
          if (!cancelled) dataRows = [];
        });
    }
    return () => {
      cancelled = true;
    };
  });

  function flushOnDestroy(): void {
    if (!timer) return;
    cancelPending();
    if (commitState.phase === 'dirty' && commitState.blockId === currentId) {
      onStateCommit(commitState.blockId, commitState.patch);
    }
  }

  onDestroy(flushOnDestroy);

  /** View-local update first, debounced persistence second. Never a model call. */
  function commit(bind: string | undefined, value: unknown): void {
    uiState = withState(uiState, bind, value);
    const key = bindingKey(bind);
    if (!key) return;
    const id = block.blockId;
    onStateDraft?.(id, { [key]: value });
    cancelPending();
    commitState = reduceCommit(commitState, { type: 'EDIT', blockId: id, patch: { [key]: value } });
    timer = setTimeout(() => {
      timer = undefined;
      commitState = reduceCommit(commitState, { type: 'FLUSH' });
      onStateCommit(id, { [key]: value });
      commitState = reduceCommit(commitState, { type: 'SAVED' });
    }, 300);
  }

  function valueOf(bind: string | undefined): unknown {
    const key = bindingKey(bind);
    return key ? uiState[key] : undefined;
  }
</script>

{#if !block.spec}
  <article class="block fallback" data-testid="ui-block-fallback">
    <p>{block.reason || i18n.t('uiBlockUnavailable')}</p>
    <p class="hint">{i18n.t('textAnswerKept')}</p>
  </article>
{:else}
  <article
    class="block"
    class:workbench={inWorkbench}
    data-testid="ui-block"
    data-block-id={block.blockId}
    data-commit-state={commitState.phase}
    aria-label={block.spec.title || block.spec.summary}
  >
    <div class="block-head">
      <div class="block-intro">
        {#if block.spec.title}<h2>{block.spec.title}</h2>{/if}
        <p class="summary">{block.spec.summary}</p>
      </div>
      {#if !inWorkbench && onExpand}
        <button
          type="button"
          class="panel-trigger"
          data-testid="ui-block-expand"
          aria-expanded={expanded}
          aria-label={i18n.t('openInWorkbench')}
          title={i18n.t('openInWorkbench')}
          onclick={onExpand}
        >
          <Icon name="canvas" size={14} />
        </button>
      {/if}
    </div>

    <div class="controls">
      {#each block.spec.components.filter( (c) => ['tabs', 'slider', 'toggle'].includes(c.type) ) as component (component.id)}
        {#if component.type === 'tabs'}
          <div class="control" data-testid="ui-control-tabs">
            <span class="label">{component.label}</span>
            <div class="segmented" role="group" aria-label={component.label}>
              {#each component.options ?? [] as option (option)}
                <button
                  type="button"
                  class:active={String(valueOf(component.bind) ?? '') === option}
                  data-testid={`ui-tab-${option}`}
                  onclick={() => commit(component.bind, option)}>{option}</button
                >
              {/each}
            </div>
          </div>
        {:else if component.type === 'slider'}
          <label class="control" data-testid="ui-control-slider">
            <span class="label"
              >{component.label}
              <span class="num">{displayValue(valueOf(component.bind))}</span></span
            >
            <input
              type="range"
              data-testid="ui-slider"
              min={component.min ?? 0}
              max={component.max ?? 100}
              step={component.step ?? 1}
              value={Number(valueOf(component.bind) ?? component.min ?? 0)}
              oninput={(event) => commit(component.bind, Number(event.currentTarget.value))}
            />
          </label>
        {:else if component.type === 'toggle'}
          <label class="control" data-testid="ui-control-toggle">
            <input
              type="checkbox"
              data-testid="ui-toggle"
              checked={Boolean(valueOf(component.bind))}
              onchange={(event) => commit(component.bind, event.currentTarget.checked)}
            />
            <span class="label">{component.label}</span>
          </label>
        {/if}
      {/each}
    </div>

    <div class="visuals">
      {#each block.spec.components.filter((c) => !['tabs', 'slider', 'toggle'].includes(c.type)) as component (`${block.blockId}:${component.id}`)}
        {#if component.type === 'chart'}
          <Chart
            label={`${component.label ?? ''}${resolution ? ` (${resolution})` : ''}`}
            points={chartPoints}
          />
        {:else if component.type === 'table'}
          <Table
            label={component.label}
            rows={component.dataRef ? dataRows : (component.values ?? [])}
          />
        {:else if component.type === 'mermaid'}
          <Mermaid label={component.label} source={component.source} />
        {:else if component.type === 'kpi'}
          <Kpi label={component.label} metrics={component.values ?? []} />
        {:else if component.type === 'math'}
          <Math label={component.label} source={component.source} />
        {:else if component.type === 'callout'}
          <Callout label={component.label} source={component.source} tone={component.tone} />
        {:else if component.type === 'evidence_strip'}
          <EvidenceStrip label={component.label} items={component.values ?? []} {onOpenArtifact} />
        {:else if component.type === 'timeline'}
          <Timeline label={component.label} steps={component.values ?? []} />
        {:else if component.type === 'follow_ups'}
          <FollowUps
            label={component.label}
            items={component.values ?? []}
            disabled={actionsDisabled}
            historical={historicalTurn}
            onTrigger={onContinueTurn}
          />
        {:else if component.type === 'guided_form'}
          <GuidedForm
            blockId={block.blockId}
            label={component.label}
            source={component.source}
            fields={component.values ?? []}
            disabled={actionsDisabled}
            historical={historicalTurn}
            onTrigger={onContinueTurn}
          />
        {/if}
      {/each}
    </div>

    {#if showErrors}<p class="note" data-testid="ui-local-note">{i18n.t('localErrors')}</p>{/if}
  </article>
{/if}

<style>
  .block {
    max-width: 760px;
    margin: 0 0 20px;
    padding: 16px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--surface);
  }
  .block.workbench {
    flex: none;
    max-width: none;
    margin: 0;
  }
  .block-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 14px;
  }
  .block-intro {
    min-width: 0;
  }
  h2 {
    margin: 0 0 4px;
    font-size: 17px;
    font-weight: 600;
  }
  .summary {
    margin: 0;
    color: var(--mute);
    font-size: 13px;
    line-height: 1.5;
  }
  .panel-trigger {
    flex: none;
    width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--ground);
    color: var(--mute);
    transition:
      color 140ms var(--ease-out),
      border-color 140ms var(--ease-out),
      background-color 140ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .panel-trigger:hover {
      color: var(--text);
      border-color: var(--line-strong);
      background: var(--raise);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .panel-trigger {
      transition: none;
    }
  }
  .controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 16px;
    margin-bottom: 14px;
  }
  .control {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
  }
  .label {
    color: var(--mute);
  }
  .num {
    color: var(--text);
    font-family: var(--mono);
    font-size: 11px;
  }
  .segmented {
    display: inline-flex;
    border: 1px solid var(--line);
    border-radius: 6px;
    overflow: hidden;
  }
  .segmented button {
    padding: 5px 10px;
    color: var(--mute);
    font-size: 12px;
  }
  .segmented button.active {
    background: var(--raise);
    color: var(--text);
  }
  input[type='range'] {
    width: 150px;
    accent-color: var(--accent);
  }
  input[type='checkbox'] {
    accent-color: var(--accent);
  }
  .visuals {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .note,
  .hint {
    margin: 10px 0 0;
    color: var(--mute);
    font-size: 12px;
  }
  .fallback {
    color: var(--danger);
  }
</style>
