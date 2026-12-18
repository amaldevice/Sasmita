<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    props,
    renderNode,
  }: {
    props: { title: string; summary?: string; children?: unknown };
    renderNode: Snippet<[unknown]>;
  } = $props();
</script>

<section class="openui-block" data-testid="ui-block" aria-label={props.title}>
  <header class="openui-head">
    {#if props.title}<h3 class="openui-title">{props.title}</h3>{/if}
    {#if props.summary}<p class="openui-summary">{props.summary}</p>{/if}
  </header>
  <div class="openui-body">
    {@render renderNode(props.children)}
  </div>
</section>

<style>
  .openui-block {
    margin: 12px 0;
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: var(--radius-card);
    background: var(--surface);
  }
  .openui-head {
    margin-bottom: 10px;
  }
  .openui-title {
    margin: 0;
    font-size: 14px;
    font-weight: 600;
    color: var(--text);
  }
  .openui-summary {
    margin: 3px 0 0;
    font-size: 12.5px;
    color: var(--mute);
  }
  .openui-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
</style>
