<script lang="ts">
  import Activity from './Activity.svelte';
  import Icon from './Icon.svelte';
  import NNFlow from './NNFlow.svelte';
  import { answer } from './data';

  // visual: 'inline' draws the diagram in the thread; 'card' points at the canvas panel.
  let { visual = 'inline', onopen }: { visual?: 'inline' | 'card'; onopen?: () => void } = $props();
  let copied = $state(false);
</script>

<article class="answer" data-testid="assistant-answer">
  <Activity />

  <div class="block" style:--d="0ms">
    {#if visual === 'inline'}
      <NNFlow />
    {:else}
      <button class="art-card" onclick={onopen}>
        <span class="art-ico"><Icon name="shapes" size={18} /></span>
        <span class="art-txt"><span class="art-t">{answer.title}</span><span class="art-s">Diagram interaktif, terbuka di kanvas</span></span>
        <Icon name="expand" size={16} />
      </button>
    {/if}
  </div>

  <h2 class="block" style:--d="120ms">{answer.title}</h2>
  <p class="lede block" style:--d="180ms">{answer.summary}</p>
  <p class="block" style:--d="260ms">{answer.intro}</p>
  <ol class="block" style:--d="340ms">
    {#each answer.steps as [term, text] (term)}
      <li><strong>{term}</strong>: {text}</li>
    {/each}
  </ol>
  <p class="block" style:--d="420ms">{answer.outro}</p>

  <div class="sources block" style:--d="500ms">
    {#each answer.sources as s (s.host)}
      <a class="src" href="#{s.host}" title={s.host}>
        <span class="fav">{s.host[0].toUpperCase()}</span>
        <span>{s.name}</span>
      </a>
    {/each}
  </div>

  <div class="actions block" style:--d="560ms">
    <button aria-label="Salin" title="Salin" onclick={() => { copied = true; setTimeout(() => (copied = false), 1400); }}>
      <Icon name={copied ? 'check' : 'copy'} size={16} />
    </button>
    <button aria-label="Ulangi jawaban" title="Ulangi jawaban"><Icon name="retry" size={16} /></button>
    <span class="usage num" title="Waktu, token masuk, token keluar, cache">
      {answer.usage.time}&ensp;↑{answer.usage.input}&ensp;↓{answer.usage.output}&ensp;{answer.usage.cache} cache
    </span>
  </div>
</article>

<style>
  .answer { display: flex; flex-direction: column; gap: 14px; }
  .block { animation: rise 460ms var(--d) var(--ease) both; }
  h2 {
    font: 400 30px/1.15 var(--serif);
    letter-spacing: -0.01em;
    margin: 14px 0 0;
  }
  .lede { font-size: 17px; color: var(--text); margin: 0; }
  p, ol { margin: 0; font-size: 16px; line-height: 1.7; color: color-mix(in oklab, var(--text) 88%, var(--mute)); max-width: 68ch; }
  ol { padding-left: 22px; display: grid; gap: 6px; }
  li::marker { color: var(--faint); font-variant-numeric: tabular-nums; }
  strong { color: var(--text); font-weight: 600; }

  .art-card {
    width: 100%; display: flex; align-items: center; gap: 14px; text-align: left;
    padding: 12px 16px 12px 12px; border-radius: var(--r-card);
    background: var(--surface); border: 1px solid var(--line);
    transition: border-color 160ms var(--ease), background-color 160ms var(--ease);
  }
  .art-card:hover { border-color: var(--line-strong); background: var(--raise); }
  .art-ico { width: 40px; height: 40px; border-radius: 10px; display: grid; place-items: center; background: var(--violet-wash); color: var(--violet-ink); }
  .art-txt { flex: 1; display: grid; }
  .art-t { font-weight: 600; }
  .art-s { font-size: 13px; color: var(--mute); }

  .sources { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 4px; }
  .src {
    display: inline-flex; align-items: center; gap: 8px;
    height: 30px; padding: 0 12px 0 5px; border-radius: 999px;
    background: var(--surface); border: 1px solid var(--line);
    color: var(--mute); font-size: 13px; text-decoration: none;
    transition: color 120ms var(--ease), border-color 120ms var(--ease);
  }
  .src:hover { color: var(--text); border-color: var(--line-strong); }
  .fav { width: 20px; height: 20px; border-radius: 50%; display: grid; place-items: center; background: var(--raise); font-size: 11px; font-weight: 600; color: var(--text); }

  .actions { display: flex; align-items: center; gap: 2px; margin-left: -6px; }
  .actions button {
    width: 32px; height: 32px; border-radius: 8px; display: grid; place-items: center; color: var(--faint);
    transition: background-color 120ms var(--ease), color 120ms var(--ease);
  }
  .actions button:hover { background: var(--raise); color: var(--text); }
  .usage { margin-left: 10px; font-size: 12px; color: var(--faint); opacity: 0; transition: opacity 160ms var(--ease); }
  .answer:hover .usage { opacity: 1; }
</style>
