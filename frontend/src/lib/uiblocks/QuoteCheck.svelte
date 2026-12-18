<script lang="ts">
  import Icon from '../Icon.svelte';
  import { i18n } from '../i18n.svelte';
  import { displayValue } from '../uiblocks';

  export interface QuoteCheckItem {
    claim: string;
    status: 'verified' | 'needs_check';
    source: string;
    location?: string;
    url?: string;
    quote?: string;
    evidenceIndex?: number;
  }

  interface Props {
    label?: string;
    items?: Record<string, unknown>[];
    selectedIndex?: number | null;
    onSelectItem?: (item: QuoteCheckItem, index: number) => void;
  }
  let { label = '', items = [], selectedIndex = null, onSelectItem }: Props = $props();

  function safeHttpUrl(raw: unknown): string | undefined {
    if (typeof raw !== 'string') return undefined;
    const trimmed = raw.trim();
    if (!trimmed) return undefined;
    try {
      const parsed = new URL(trimmed);
      return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? parsed.href : undefined;
    } catch {
      return undefined;
    }
  }

  const normalizedItems = $derived(
    items.map((raw): QuoteCheckItem => ({
      claim: displayValue(raw.claim ?? ''),
      status: raw.status === 'verified' ? 'verified' : 'needs_check',
      source: displayValue(raw.source ?? ''),
      location: displayValue(raw.location ?? ''),
      url: safeHttpUrl(raw.url),
      quote: displayValue(raw.quote ?? ''),
      evidenceIndex: typeof raw.evidenceIndex === 'number' ? raw.evidenceIndex : undefined,
    })),
  );

  function domainOf(url: string): string {
    try {
      return new URL(url).hostname;
    } catch {
      return url;
    }
  }
</script>

<div class="quote-check" data-testid="ui-quote-check">
  {#if label}<div class="caption">{label}</div>{/if}
  <div class="rows">
    {#each normalizedItems as item, index (index)}
      {@const isVerified = item.status === 'verified'}
      {@const selected = selectedIndex === index}
      <div
        class="item"
        class:selected
        data-testid="ui-quote-item"
        data-selected={selected ? 'true' : undefined}
      >
        <div class="row-top">
          <span class="claim">{item.claim}</span>
          <button
            type="button"
            class="badge"
            class:verified={isVerified}
            class:needs-check={!isVerified}
            data-testid="ui-quote-badge"
            data-status={item.status}
            aria-pressed={selected}
            onclick={() => onSelectItem?.(item, index)}
          >
            <Icon name={isVerified ? 'check' : 'alert'} size={12} />
            <span>{isVerified ? i18n.t('quoteVerified') : i18n.t('quoteNeedsCheck')}</span>
          </button>
        </div>

        <div class="source-row">
          {#if item.source}<span class="source-name">{item.source}</span>{/if}
          {#if item.location}<span class="loc num">{item.location}</span>{/if}
          {#if item.url}
            <a href={item.url} target="_blank" rel="noopener noreferrer" class="url-ref">
              {domainOf(item.url)}
            </a>
          {/if}
        </div>

        {#if item.quote}
          <blockquote class="excerpt">“{item.quote}”</blockquote>
        {/if}
      </div>
    {/each}
  </div>
</div>

<style>
  .quote-check {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
    font-weight: 500;
  }
  .rows {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .item {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--ground);
    transition:
      border-color 140ms var(--ease-out),
      background-color 140ms var(--ease-out);
  }
  .item.selected {
    border-color: var(--accent);
    background: var(--violet-wash);
  }
  .row-top {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 10px;
    min-width: 0;
  }
  .claim {
    min-width: 0;
    flex: 1 1 auto;
    overflow-wrap: anywhere;
    color: var(--text);
    font-size: 13px;
    line-height: 1.45;
  }
  .badge {
    flex: none;
    white-space: nowrap;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 3px 9px;
    border: 1px solid var(--line);
    border-radius: 999px;
    font-size: 11.5px;
    font-weight: 500;
  }
  .badge.verified {
    border-color: color-mix(in srgb, var(--ok) 55%, var(--line));
    background: color-mix(in srgb, var(--ok) 12%, transparent);
    color: var(--ok);
  }
  .badge.needs-check {
    border-color: color-mix(in srgb, var(--attn) 55%, var(--line));
    background: var(--gold-wash);
    color: var(--attn);
  }
  .source-row {
    min-width: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 4px 8px;
    font-size: 12px;
    color: var(--mute);
  }
  .source-name {
    color: var(--text);
    font-weight: 500;
    overflow-wrap: anywhere;
  }
  .loc {
    color: var(--faint);
    font-family: var(--mono);
    font-size: 11px;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .url-ref {
    color: var(--accent);
    text-decoration: underline;
    text-underline-offset: 2px;
    overflow-wrap: anywhere;
  }
  .excerpt {
    margin: 0;
    padding-left: 9px;
    border-left: 1px solid var(--line-strong);
    color: var(--mute);
    overflow-wrap: anywhere;
    font-size: 12px;
    line-height: 1.45;
  }
  @media (prefers-reduced-motion: reduce) {
    .item {
      transition: none;
    }
  }
</style>
