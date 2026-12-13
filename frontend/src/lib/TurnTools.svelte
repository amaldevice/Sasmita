<script lang="ts">
  import { i18n } from './i18n.svelte';
  import type { ToolPart } from './types';

  let { tools }: { tools: ToolPart[] } = $props();

  function inputText(tool: ToolPart): string {
    if (tool.input === undefined || tool.input === null) return '';
    return typeof tool.input === 'string' ? tool.input : JSON.stringify(tool.input);
  }
</script>

<ol class="turn-tools" data-testid="turn-tools">
  {#each tools as tool, index (tool.kind + '-' + (tool.callId ?? '') + '-' + index)}
    <li class="turn-tool" data-testid="tool-part" data-kind={tool.kind}>
      {#if tool.kind === 'tool_use'}
        <span class="chip">{tool.name || 'tool'}</span>
        <span class="kind">{i18n.t('phaseProposed')}</span>
        {#if inputText(tool)}<code class="input">{inputText(tool)}</code>{/if}
      {:else}
        <span class="chip result">{tool.name || tool.callId || 'tool'}</span>
        <span class="kind">{i18n.t('phaseExecuted')}</span>
        {#if tool.content}<code class="input">{tool.content}</code>{/if}
      {/if}
    </li>
  {/each}
</ol>

<style>
  .turn-tools {
    margin: 8px 0 0;
    padding: 0 0 0 4px;
    list-style: none;
    border-left: 1px solid var(--line);
  }
  .turn-tool {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 5px 0 5px 14px;
    font-size: 13px;
    color: var(--mute);
  }
  .chip {
    padding: 2px 7px;
    border-radius: 6px;
    background: var(--raise);
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
  }
  .chip.result {
    background: transparent;
    border: 1px dashed var(--line-strong);
    color: var(--mute);
  }
  .kind {
    color: var(--faint);
    font-size: 12.5px;
  }
  .input {
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }
</style>
