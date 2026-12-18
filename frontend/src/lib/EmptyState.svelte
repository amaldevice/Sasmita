<script lang="ts">
  import Icon from './Icon.svelte';
  import Mark from './Mark.svelte';
  import PromptTemplates from './PromptTemplates.svelte';
  import { i18n } from './i18n.svelte';
  import type { Mode } from './modes';
  import { onboardingCopy, type ExamplePrompt } from './onboarding';

  let {
    prompts,
    modes = [],
    activeModeId = 'chat',
    onsuggest,
    onTemplateSelect,
  }: {
    prompts: ExamplePrompt[];
    modes?: Mode[];
    activeModeId?: string;
    onsuggest: (text: string) => void;
    onTemplateSelect?: (text: string, modeId: string) => void;
  } = $props();

  const copy = $derived(onboardingCopy[i18n.locale]);
  const icons: Record<string, string> = {
    flow: 'flow',
    chart: 'chart',
    comparison: 'compare',
    timeline: 'timeline',
  };
</script>

<div class="empty" data-testid="empty-state">
  <div class="greet">
    <Mark size={34} />
    <h2 data-testid="empty-title">{copy.emptyTitle}</h2>
  </div>
  <p data-testid="empty-body">{copy.emptyBody}</p>

  <div class="cards" data-testid="suggestions">
    {#each prompts as prompt, i (prompt.id)}
      <button
        type="button"
        class="card"
        data-testid="suggestion-card"
        style:animation-delay="{140 + i * 50}ms"
        onclick={() => onsuggest(i18n.locale === 'id' ? prompt.prompt : prompt.promptEn)}
      >
        <span class="card-icon"
          ><Icon name={icons[prompt.visualHint] ?? 'compose'} size={17} /></span
        >
        <span class="card-text">
          <span class="card-title">{i18n.locale === 'id' ? prompt.titleId : prompt.titleEn}</span>
          <span class="card-detail">{i18n.locale === 'id' ? prompt.detailId : prompt.detailEn}</span
          >
        </span>
      </button>
    {/each}
  </div>

  <PromptTemplates {modes} {activeModeId} onselect={onTemplateSelect} />
</div>

<style>
  .empty {
    max-width: 720px;
    margin: clamp(24px, 14vh, 140px) auto 0;
  }
  .greet {
    display: flex;
    align-items: center;
    gap: 16px;
    animation: rise 260ms var(--ease-out) both;
  }
  h2 {
    margin: 0;
    font: 400 44px/1.1 var(--serif);
    letter-spacing: -0.015em;
  }
  p {
    margin: 12px 0 0;
    color: var(--mute);
    font-size: 16.5px;
    animation: rise 260ms 60ms var(--ease-out) both;
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
    margin-top: 28px;
  }
  .card {
    display: flex;
    align-items: center;
    gap: 14px;
    min-height: 72px;
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: color-mix(in oklab, var(--surface) 70%, transparent);
    text-align: left;
    animation: rise 280ms var(--ease-out) backwards;
    transition:
      border-color 140ms var(--ease-out),
      background-color 140ms var(--ease-out),
      transform 150ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .card:hover:not(:disabled) {
      border-color: var(--line-strong);
      background: var(--surface);
    }
  }
  .card-icon {
    width: 34px;
    height: 34px;
    flex: none;
    display: grid;
    place-items: center;
    border-radius: 10px;
    background: var(--violet-wash);
    color: var(--accent);
  }
  .card-text {
    display: grid;
    gap: 2px;
    min-width: 0;
  }
  .card-title {
    font-weight: 500;
    overflow-wrap: anywhere;
  }
  .card-detail {
    color: var(--faint);
    font-size: 13.5px;
    overflow-wrap: anywhere;
  }
</style>
