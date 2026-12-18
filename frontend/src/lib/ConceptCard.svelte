<script lang="ts">
  import Icon from './Icon.svelte';
  import { i18n } from './i18n.svelte';
  import type { ReadingConcept } from './concepts';

  interface Props {
    concept: ReadingConcept;
    onClose: () => void;
  }
  let { concept, onClose }: Props = $props();

  let selectedOption = $state<number | null>(null);

  $effect(() => {
    void concept.id;
    selectedOption = null;
  });

  const hasQuiz = $derived(
    Boolean(
      concept.question &&
      concept.options &&
      concept.options.length >= 2 &&
      typeof concept.answerIndex === 'number',
    ),
  );
  const isCorrect = $derived(
    selectedOption !== null &&
      typeof concept.answerIndex === 'number' &&
      selectedOption === concept.answerIndex,
  );
</script>

<div class="concept-card" data-testid="concept-card">
  <div class="header">
    <h3 class="term">{concept.term}</h3>
    <button
      type="button"
      class="close-btn"
      data-testid="concept-close"
      aria-label={`${i18n.t('close')} (Esc)`}
      title={`${i18n.t('close')} (Esc)`}
      onclick={onClose}
    >
      <Icon name="close" size={14} />
    </button>
  </div>

  <p class="summary">{concept.summary}</p>

  {#if hasQuiz}
    <div class="quiz">
      <div class="quiz-label">{i18n.t('conceptCheckTitle')}</div>
      <p class="question">{concept.question}</p>
      <div class="options" role="group" aria-label={i18n.t('conceptCheckTitle')}>
        {#each concept.options ?? [] as opt, idx (idx)}
          <button
            type="button"
            class="option"
            class:selected={selectedOption === idx}
            class:correct={selectedOption === idx && isCorrect}
            class:wrong={selectedOption === idx && !isCorrect}
            data-testid="concept-quiz-option"
            aria-pressed={selectedOption === idx}
            onclick={() => (selectedOption = idx)}
          >
            {opt}
          </button>
        {/each}
      </div>

      {#if selectedOption !== null}
        <p
          class="feedback"
          class:ok={isCorrect}
          class:miss={!isCorrect}
          data-testid="concept-quiz-feedback"
          data-correct={isCorrect ? 'true' : 'false'}
        >
          <strong>{isCorrect ? i18n.t('conceptCorrect') : i18n.t('conceptIncorrect')}</strong>
          {#if concept.explanation}
            {' '}
            {concept.explanation}
          {/if}
        </p>
      {/if}
    </div>
  {/if}
</div>

<style>
  .concept-card {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .header {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 10px;
  }
  .term {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
    color: var(--text);
    font-size: 14px;
    font-weight: 600;
    line-height: 1.35;
  }
  .close-btn {
    flex: none;
    width: 26px;
    height: 26px;
    display: grid;
    place-items: center;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--ground);
    color: var(--mute);
  }
  @media (hover: hover) and (pointer: fine) {
    .close-btn:hover {
      color: var(--text);
      border-color: var(--line-strong);
      background: var(--raise);
    }
  }
  .summary {
    margin: 0;
    overflow-wrap: anywhere;
    color: var(--mute);
    font-size: 13px;
    line-height: 1.5;
  }
  .quiz {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding-top: 10px;
    border-top: 1px solid var(--line);
  }
  .quiz-label {
    color: var(--accent);
    font-size: 12px;
    font-weight: 600;
  }
  .question {
    margin: 0;
    overflow-wrap: anywhere;
    color: var(--text);
    font-size: 13px;
    line-height: 1.45;
  }
  .options {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .option {
    padding: 7px 10px;
    border: 1px solid var(--line);
    border-radius: 7px;
    background: var(--ground);
    color: var(--text);
    font-size: 12.5px;
    text-align: left;
    overflow-wrap: anywhere;
    transition:
      border-color 140ms var(--ease-out),
      background-color 140ms var(--ease-out);
  }
  @media (hover: hover) and (pointer: fine) {
    .option:hover {
      border-color: var(--line-strong);
      background: var(--raise);
    }
  }
  .option.correct {
    border-color: color-mix(in srgb, var(--ok) 65%, var(--line));
    background: color-mix(in srgb, var(--ok) 12%, transparent);
  }
  .option.wrong {
    border-color: color-mix(in srgb, var(--attn) 65%, var(--line));
    background: var(--gold-wash);
  }
  .feedback {
    margin: 0;
    overflow-wrap: anywhere;
    font-size: 12px;
    line-height: 1.45;
  }
  .feedback.ok {
    color: var(--ok);
  }
  .feedback.miss {
    color: var(--attn);
  }
  @media (prefers-reduced-motion: reduce) {
    .option {
      transition: none;
    }
  }
</style>
