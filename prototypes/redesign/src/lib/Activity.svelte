<script lang="ts">
  import Icon from './Icon.svelte';
  import Spark from './Spark.svelte';
  import { answer } from './data';

  let { steps = answer.activity, seconds = answer.seconds }: { steps?: { tool: string | null; text: string }[]; seconds?: number } = $props();
  let open = $state(false);
</script>

<div class="activity">
  <button class="line" aria-expanded={open} onclick={() => (open = !open)}>
    <Spark size={13} />
    <span>Bekerja {seconds} dtk</span>
    <span class="chev" class:open><Icon name="right" size={14} /></span>
  </button>
  {#if open}
    <ol class="steps">
      {#each steps as step, i (i)}
        <li style:animation-delay="{i * 50}ms">
          <span class="dot"></span>
          <span>{step.text}</span>
          {#if step.tool}<code class="tool">{step.tool}</code>{/if}
        </li>
      {/each}
    </ol>
  {/if}
</div>

<style>
  .line {
    display: inline-flex; align-items: center; gap: 8px;
    height: 30px; padding: 0 10px 0 8px; margin-left: -8px;
    border-radius: 999px; color: var(--mute); font-size: 13.5px;
    transition: background-color 120ms var(--ease), color 120ms var(--ease);
  }
  .line:hover { background: var(--raise); color: var(--text); }
  .chev { display: grid; transition: transform 200ms var(--ease); }
  .chev.open { transform: rotate(90deg); }
  .steps { list-style: none; margin: 6px 0 2px; padding: 0 0 0 4px; border-left: 1px solid var(--line); }
  .steps li {
    display: flex; align-items: center; gap: 10px;
    padding: 5px 0 5px 14px; margin-left: -4.5px;
    font-size: 13.5px; color: var(--mute);
    animation: rise 240ms var(--ease) both;
  }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--ok); flex: none; margin-left: -14px; margin-right: 6px; box-shadow: 0 0 0 3px var(--ground); }
  .tool { font: 12px var(--mono); padding: 2px 7px; border-radius: 6px; background: var(--raise); color: var(--text); }
</style>
