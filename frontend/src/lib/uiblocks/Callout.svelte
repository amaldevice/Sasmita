<script lang="ts">
  import Icon from '../Icon.svelte';

  interface Props {
    label?: string;
    source?: string;
    tone?: string;
  }
  let { label = '', source = '', tone = 'info' }: Props = $props();

  const normalizedTone = $derived(tone === 'warning' || tone === 'critical' ? tone : 'info');
</script>

<div class="callout" data-testid="ui-callout" data-tone={normalizedTone} role="note">
  <span class="badge" aria-hidden="true">
    <Icon name={normalizedTone === 'info' ? 'shield' : 'alert'} size={15} />
  </span>
  <div class="body">
    {#if label}<div class="title">{label}</div>{/if}
    <p class="copy">{source}</p>
  </div>
</div>

<style>
  .callout {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 11px 13px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--ground);
    font-size: 13px;
    line-height: 1.5;
  }
  .callout[data-tone='warning'] {
    border-color: color-mix(in srgb, var(--attn) 48%, var(--line));
    background: var(--gold-wash);
  }
  .callout[data-tone='critical'] {
    border-color: color-mix(in srgb, var(--danger) 55%, var(--line));
    background: color-mix(in srgb, var(--danger) 9%, transparent);
  }
  .callout[data-tone='info'] {
    border-color: color-mix(in srgb, var(--accent) 40%, var(--line));
    background: var(--violet-wash);
  }
  .badge {
    flex: none;
    display: grid;
    place-items: center;
    margin-top: 2px;
    color: var(--mute);
  }
  .callout[data-tone='warning'] .badge {
    color: var(--attn);
  }
  .callout[data-tone='critical'] .badge {
    color: var(--danger);
  }
  .callout[data-tone='info'] .badge {
    color: var(--accent);
  }
  .body {
    min-width: 0;
  }
  .title {
    margin-bottom: 2px;
    color: var(--text);
    font-weight: 600;
  }
  .copy {
    margin: 0;
    color: var(--text);
    overflow-wrap: anywhere;
  }
</style>
