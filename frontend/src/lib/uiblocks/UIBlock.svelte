<script lang="ts">
  import { onDestroy, untrack, type Component } from 'svelte';
  import type { ProvenanceSelection, UIData, UIBlock } from '../types';
  import { bindingKey, dataKey, displayValue, rowLabel, rowValue, withState } from '../uiblocks';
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
  import ProvenanceInspector from './ProvenanceInspector.svelte';
  import QuoteCheck, { type QuoteCheckItem } from './QuoteCheck.svelte';
  import Table from './Table.svelte';
  import Timeline from './Timeline.svelte';

  type MapComponentType = Component<{
    label?: string;
    markers?: Record<string, unknown>[];
    activeStepKey?: string | null;
    onSelectStep?: (stepKey: string) => void;
  }>;

  interface Props {
    block: UIBlock;
    getUIData: (ref: string, limit: number) => Promise<UIData>;
    onStateCommit: (blockId: string, patch: Record<string, unknown>) => void;
    onStateDraft?: (blockId: string, patch: Record<string, unknown>) => void;
    inWorkbench?: boolean;
    expanded?: boolean;
    actionsDisabled?: boolean;
    historicalTurn?: boolean;
    selectedDatum?: ProvenanceSelection | null;
    onSelectDatum?: (blockId: string, selection: ProvenanceSelection | null) => void;
    onExpand?: () => void;
    onCollapse?: () => void;
    onOpenArtifact?: (artifactId: string) => void;
    onCiteUrl?: (url: string) => void;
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
    selectedDatum = undefined,
    onSelectDatum,
    onExpand,
    onCollapse,
    onOpenArtifact,
    onCiteUrl,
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
  let localSelectedDatum = $state<ProvenanceSelection | null>(null);
  let MapViewComp = $state<MapComponentType | null>(null);
  let activeMapStepKey = $state<string | null>(null);
  let selectedQuoteIndex = $state<number | null>(null);
  let selectedEvidenceIndex = $state<number | null>(null);
  const activeSelection = $derived(
    selectedDatum !== undefined ? selectedDatum : localSelectedDatum,
  );

  // #262: in the thread while this block is open in the workbench, render
  // only the head + a docked notice. This component stays mounted so
  // uiState/commitState/loadedDataKey survive; heavy children unmount.
  const docked = $derived(expanded && !inWorkbench);

  const provenance = $derived(block.spec?.provenance ?? null);
  const hasMapComponent = $derived(Boolean(block.spec?.components.some((c) => c.type === 'map')));
  const threshold = $derived(Number(uiState.threshold ?? Number.MAX_SAFE_INTEGER));
  const resolution = $derived(String(uiState.resolution ?? ''));
  const showErrors = $derived(Boolean(uiState.showErrors));
  const hasThresholdFilter = $derived(
    block.spec?.state !== undefined && 'threshold' in (block.spec.state ?? {}),
  );

  function chartPointsFor(component: {
    dataRef?: string;
    values?: Record<string, unknown>[];
  }): Record<string, unknown>[] {
    const sourcePoints = component.dataRef ? dataRows : (component.values ?? []);
    if (!hasThresholdFilter) return sourcePoints;
    return sourcePoints.filter((point) => rowValue(point) <= threshold);
  }

  function rowMetricValue(row: Record<string, unknown>): number | null {
    const num = row.value ?? row.total ?? row.y ?? row.count;
    if (typeof num === 'number') return num;
    const firstNum = Object.values(row).find((v) => typeof v === 'number');
    return typeof firstNum === 'number' ? firstNum : null;
  }

  function filteredTableRows(rows: Record<string, unknown>[]): Record<string, unknown>[] {
    if (!provenance || !hasThresholdFilter) return rows;
    return rows.filter((row) => {
      const value = rowMetricValue(row);
      return value === null || value <= threshold;
    });
  }

  function updateSelection(next: ProvenanceSelection | null): void {
    localSelectedDatum = next;
    onSelectDatum?.(block.blockId, next);
  }

  function selectDatum(item: ProvenanceSelection): void {
    const next = activeSelection?.key === item.key ? null : item;
    updateSelection(next);
  }

  $effect(() => {
    const sel = activeSelection;
    const spec = block.spec;
    if (!sel || !provenance || !spec || sel.kind === 'kpi' || !hasThresholdFilter) return;
    const visibleKeys = new Set<string>();
    for (const c of spec.components) {
      if (c.type === 'chart') {
        if (c.dataRef && dataRows.length === 0) return;
        for (const p of chartPointsFor(c)) {
          visibleKeys.add(`chart:${rowLabel(p)}:${rowValue(p)}`);
        }
      } else if (c.type === 'table') {
        if (c.dataRef && dataRows.length === 0) return;
        const rows = filteredTableRows(c.dataRef ? dataRows : (c.values ?? []));
        const firstCol = rows.length > 0 ? Object.keys(rows[0])[0] : '';
        rows.forEach((r, idx) => {
          visibleKeys.add(`table:${firstCol ? displayValue(r[firstCol]) : `#${idx + 1}`}`);
        });
      }
    }
    if (!visibleKeys.has(sel.key)) {
      untrack(() => updateSelection(null));
    }
  });

  $effect(() => {
    if (!hasMapComponent || MapViewComp) return;
    let cancelled = false;
    void import('./MapView.svelte').then((mod) => {
      if (!cancelled) MapViewComp = mod.default;
    });
    return () => {
      cancelled = true;
    };
  });

  function selectQuoteItem(item: QuoteCheckItem, index: number): void {
    selectedQuoteIndex = selectedQuoteIndex === index ? null : index;
    if (selectedQuoteIndex === null) {
      selectedEvidenceIndex = null;
      return;
    }
    const evidenceComp = block.spec?.components.find((c) => c.type === 'evidence_strip');
    const evItems = evidenceComp?.values ?? [];
    if (typeof item.evidenceIndex === 'number' && evItems[item.evidenceIndex]) {
      selectedEvidenceIndex = item.evidenceIndex;
    } else if (evItems.length > 0 && item.source) {
      const idx = evItems.findIndex(
        (ev) => String(ev.source ?? ev.title ?? ev.label ?? '') === item.source,
      );
      selectedEvidenceIndex = idx >= 0 ? idx : null;
    } else {
      selectedEvidenceIndex = null;
    }
    if (item.url && onCiteUrl) {
      onCiteUrl(item.url);
    }
  }

  function selectEvidenceItem(index: number | null): void {
    selectedEvidenceIndex = index;
    if (index === null) {
      selectedQuoteIndex = null;
      return;
    }
    const quoteComp = block.spec?.components.find((c) => c.type === 'quote_check');
    const quoteItems = quoteComp?.values ?? [];
    const evComp = block.spec?.components.find((c) => c.type === 'evidence_strip');
    const evItem = evComp?.values?.[index];
    const evSource = evItem ? String(evItem.source ?? evItem.title ?? evItem.label ?? '') : '';
    const quoteIdx = quoteItems.findIndex((q) => {
      if (typeof q.evidenceIndex === 'number' && q.evidenceIndex === index) return true;
      return evSource !== '' && String(q.source ?? '') === evSource;
    });
    selectedQuoteIndex = quoteIdx >= 0 ? quoteIdx : null;
  }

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
      localSelectedDatum = null;
      activeMapStepKey = null;
      selectedQuoteIndex = null;
      selectedEvidenceIndex = null;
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

  // #262: docking must not lose an edit still inside the 300ms debounce.
  $effect(() => {
    if (!docked) return;
    untrack(() => flushOnDestroy());
  });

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
          aria-label={docked ? i18n.t('closeWorkbench') : i18n.t('openInWorkbench')}
          title={docked ? i18n.t('closeWorkbench') : i18n.t('openInWorkbench')}
          onclick={docked ? onCollapse : onExpand}
        >
          <Icon name="canvas" size={14} />
        </button>
      {/if}
    </div>

    {#if docked}
      <p class="docked-note" data-testid="ui-block-docked">{i18n.t('workbenchDocked')}</p>
    {:else}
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
              points={chartPointsFor(component)}
              selectable={Boolean(provenance)}
              selectedKey={activeSelection?.key ?? null}
              onSelect={selectDatum}
            />
          {:else if component.type === 'table'}
            {@const rows = filteredTableRows(
              component.dataRef ? dataRows : (component.values ?? []),
            )}
            <Table
              label={component.label}
              {rows}
              selectable={Boolean(provenance)}
              selectedKey={activeSelection?.key ?? null}
              onSelect={selectDatum}
            />
          {:else if component.type === 'mermaid'}
            <Mermaid label={component.label} source={component.source} />
          {:else if component.type === 'kpi'}
            <Kpi
              label={component.label}
              metrics={component.values ?? []}
              selectable={Boolean(provenance)}
              selectedKey={activeSelection?.key ?? null}
              onSelect={selectDatum}
            />
          {:else if component.type === 'math'}
            <Math label={component.label} source={component.source} />
          {:else if component.type === 'callout'}
            <Callout label={component.label} source={component.source} tone={component.tone} />
          {:else if component.type === 'evidence_strip'}
            <EvidenceStrip
              label={component.label}
              items={component.values ?? []}
              selectedIndex={selectedEvidenceIndex}
              onSelect={selectEvidenceItem}
              {onOpenArtifact}
            />
          {:else if component.type === 'timeline'}
            <Timeline
              label={component.label}
              steps={component.values ?? []}
              selectable={hasMapComponent}
              selectedKey={activeMapStepKey}
              onSelectStep={(key) => (activeMapStepKey = key)}
            />
          {:else if component.type === 'map'}
            {#if MapViewComp}
              <MapViewComp
                label={component.label}
                markers={component.values ?? []}
                activeStepKey={activeMapStepKey}
                onSelectStep={(key) => (activeMapStepKey = key)}
              />
            {/if}
          {:else if component.type === 'quote_check'}
            <QuoteCheck
              label={component.label}
              items={component.values ?? []}
              selectedIndex={selectedQuoteIndex}
              onSelectItem={selectQuoteItem}
            />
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

      {#if provenance}
        {@const primaryTable = block.spec.components.find((c) => c.type === 'table')}
        {@const visibleRows = primaryTable
          ? filteredTableRows(primaryTable.dataRef ? dataRows : (primaryTable.values ?? [])).length
          : null}
        <ProvenanceInspector {provenance} selected={activeSelection} {visibleRows} />
      {/if}

      {#if showErrors}<p class="note" data-testid="ui-local-note">{i18n.t('localErrors')}</p>{/if}
    {/if}
  </article>
{/if}

<style>
  .block {
    max-width: 760px;
    margin: 16px 0 20px;
    padding: 14px 0;
    border-top: 1px solid var(--line);
    border-bottom: 1px solid var(--line);
  }
  .block.workbench {
    flex: none;
    max-width: none;
    margin: 0;
    padding: 0;
    border: none;
    background: transparent;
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
  .docked-note {
    margin: 0;
    padding: 6px 0;
    color: var(--mute);
    font-size: 13px;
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
