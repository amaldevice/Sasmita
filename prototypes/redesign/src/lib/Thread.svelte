<script lang="ts">
  import Answer from './Answer.svelte';
  import Approval from './Approval.svelte';
  import Spark from './Spark.svelte';
  import Thinking from './Thinking.svelte';
  import { proto } from './proto.svelte';
  import { convos, followUp } from './data';

  let {
    visual = 'inline',
    onopen,
    oncanvas,
  }: { visual?: 'inline' | 'card'; onopen?: () => void; oncanvas?: () => void } = $props();
  const s = $derived(proto.screen === 'settings' ? proto.behind : proto.screen);
</script>

<div class="thread" data-testid="thread">
  <div class="user"><p>{convos[proto.convo].question}</p></div>
  {#if s === 'thinking'}
    <Thinking />
  {:else}
    <Answer {visual} {onopen} {oncanvas} />
  {/if}
  {#if s === 'approval'}
    <div class="user"><p>{followUp}</p></div>
    <div class="paused"><Spark size={13} /><span>Berhenti sejenak, menunggu izin</span></div>
    <Approval />
  {/if}
</div>

<style>
  .thread { display: flex; flex-direction: column; gap: 22px; }
  .user { display: flex; justify-content: flex-end; animation: rise 260ms var(--ease) both; }
  .user p {
    margin: 0; max-width: 78%;
    padding: 10px 16px; border-radius: 18px;
    background: var(--raise); font-size: 15.5px;
  }
  .paused { display: flex; align-items: center; gap: 8px; color: var(--gold-ink); font-size: 13.5px; margin-bottom: -10px; }
</style>
