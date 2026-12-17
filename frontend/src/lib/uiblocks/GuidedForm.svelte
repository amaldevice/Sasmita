<script lang="ts">
  import { untrack } from 'svelte';
  import { i18n } from '../i18n.svelte';
  import { displayValue } from '../uiblocks';

  interface FormField {
    id: string;
    label: string;
    kind: 'select' | 'text' | 'number' | 'toggle';
    options: string[];
    min?: number;
    max?: number;
    step?: number;
    placeholder: string;
    defaultValue: string | number | boolean;
  }

  interface Props {
    blockId?: string;
    label?: string;
    source?: string;
    fields?: Record<string, unknown>[];
    disabled?: boolean;
    historical?: boolean;
    onTrigger?: (prompt: string) => Promise<void> | void;
  }
  let {
    blockId = '',
    label = '',
    source = '',
    fields = [],
    disabled = false,
    historical = false,
    onTrigger,
  }: Props = $props();

  function normalizeField(raw: Record<string, unknown>): FormField {
    const id = String(raw.id ?? '');
    const kind =
      raw.kind === 'select' || raw.kind === 'number' || raw.kind === 'toggle' ? raw.kind : 'text';
    const options = Array.isArray(raw.options) ? raw.options.map((v) => String(v)) : [];
    const fallback =
      kind === 'select'
        ? (options[0] ?? '')
        : kind === 'toggle'
          ? false
          : kind === 'number'
            ? ''
            : '';
    const def = raw.default;
    const defaultValue =
      kind === 'select'
        ? typeof def === 'string' && options.includes(def)
          ? def
          : (options[0] ?? '')
        : typeof def === 'boolean' || typeof def === 'number' || typeof def === 'string'
          ? def
          : fallback;
    return {
      id,
      label: displayValue(raw.label ?? id),
      kind,
      options,
      min: typeof raw.min === 'number' ? raw.min : undefined,
      max: typeof raw.max === 'number' ? raw.max : undefined,
      step: typeof raw.step === 'number' ? raw.step : undefined,
      placeholder: displayValue(raw.placeholder ?? ''),
      defaultValue,
    };
  }

  const parsedFields = $derived(fields.map(normalizeField).filter((f) => f.id !== ''));
  let formValues = $state<Record<string, string | number | boolean>>({});
  let busy = $state(false);
  let locked = false;
  let lastBlockId = untrack(() => blockId);

  $effect(() => {
    const currentFields = parsedFields;
    const sameBlock = blockId === lastBlockId;
    lastBlockId = blockId;
    const existing = sameBlock ? untrack(() => formValues) : {};
    const next: Record<string, string | number | boolean> = {};
    for (const field of currentFields) {
      next[field.id] = existing[field.id] ?? field.defaultValue;
    }
    formValues = next;
  });

  function formatPrompt(): string {
    const lines: string[] = [];
    for (const field of parsedFields) {
      const value = formValues[field.id];
      if (value === undefined || value === '') continue;
      if (field.kind === 'toggle') {
        lines.push(`- ${field.label}: ${value ? i18n.t('yesOption') : i18n.t('noOption')}`);
      } else {
        lines.push(`- ${field.label}: ${String(value)}`);
      }
    }
    const header = source.trim() || label.trim();
    if (lines.length === 0) return header;
    return header ? `${header}\n${lines.join('\n')}` : lines.join('\n');
  }

  async function handleSubmit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (disabled || historical || locked || busy || !onTrigger) return;
    const prompt = formatPrompt().trim();
    if (!prompt) return;
    locked = true;
    busy = true;
    try {
      await onTrigger(prompt);
    } finally {
      locked = false;
      busy = false;
    }
  }
</script>

<form
  class="guided-form"
  data-testid="ui-guided-form"
  data-historical={historical ? 'true' : undefined}
  onsubmit={handleSubmit}
>
  <div class="head">
    {#if label}<div class="caption">{label}</div>{/if}
    {#if historical}<span class="hint">{i18n.t('previousTurnActions')}</span>{/if}
  </div>

  <div class="grid">
    {#each parsedFields as field (field.id)}
      {#if field.kind === 'toggle'}
        <label class="field toggle-field">
          <input
            type="checkbox"
            data-testid={`ui-form-field-${field.id}`}
            checked={Boolean(formValues[field.id])}
            disabled={disabled || historical || busy}
            onchange={(event) => {
              formValues = { ...formValues, [field.id]: event.currentTarget.checked };
            }}
          />
          <span class="field-label">{field.label}</span>
        </label>
      {:else if field.kind === 'select'}
        <label class="field">
          <span class="field-label">{field.label}</span>
          <select
            data-testid={`ui-form-field-${field.id}`}
            value={String(formValues[field.id] ?? '')}
            disabled={disabled || historical || busy}
            onchange={(event) => {
              formValues = { ...formValues, [field.id]: event.currentTarget.value };
            }}
          >
            {#each field.options as opt, optIndex (optIndex)}
              <option value={opt}>{opt}</option>
            {/each}
          </select>
        </label>
      {:else}
        <label class="field">
          <span class="field-label">{field.label}</span>
          <input
            type={field.kind === 'number' ? 'number' : 'text'}
            data-testid={`ui-form-field-${field.id}`}
            value={String(formValues[field.id] ?? '')}
            placeholder={field.placeholder}
            min={field.min}
            max={field.max}
            step={field.step}
            disabled={disabled || historical || busy}
            oninput={(event) => {
              formValues = { ...formValues, [field.id]: event.currentTarget.value };
            }}
          />
        </label>
      {/if}
    {/each}
  </div>

  <div class="actions">
    <button
      type="submit"
      class="submit"
      data-testid="ui-guided-form-submit"
      disabled={disabled || historical || busy || !onTrigger}
    >
      {i18n.t('submitGuidedForm')}
    </button>
  </div>
</form>

<style>
  .guided-form {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 12px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--ground);
  }
  .head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 10px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
    font-weight: 500;
  }
  .hint {
    color: var(--faint);
    font-size: 11px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(180px, 100%), 1fr));
    gap: 10px 12px;
    align-items: end;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 5px;
    min-width: 0;
  }
  .toggle-field {
    flex-direction: row;
    align-items: center;
    gap: 8px;
    padding-bottom: 6px;
  }
  .field-label {
    color: var(--mute);
    font-size: 12px;
  }
  select,
  input[type='text'],
  input[type='number'] {
    width: 100%;
    min-width: 0;
    padding: 6px 9px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
    font-size: 13px;
  }
  input[type='checkbox'] {
    accent-color: var(--accent);
  }
  select:disabled,
  input:disabled {
    opacity: 0.6;
    cursor: default;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
  }
  .submit {
    padding: 7px 14px;
    border-radius: 7px;
    background: var(--ink-btn);
    color: var(--ink-btn-text);
    font-size: 12px;
    font-weight: 500;
    transition: opacity 140ms var(--ease-out);
  }
  .submit:disabled {
    opacity: 0.48;
    cursor: default;
  }
  @media (prefers-reduced-motion: reduce) {
    .submit {
      transition: none;
    }
  }
</style>
