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
    max-width: 760px;
    margin: 16px 0 20px;
    padding: 14px 0;
    border-top: 1px solid var(--line);
    border-bottom: 1px solid var(--line);
  }
  .openui-head {
    margin-bottom: 14px;
  }
  .openui-title {
    margin: 0 0 4px;
    font-size: 17px;
    font-weight: 600;
    color: var(--text);
  }
  .openui-summary {
    margin: 0;
    font-size: 13px;
    line-height: 1.5;
    color: var(--mute);
  }
  .openui-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
</style>
