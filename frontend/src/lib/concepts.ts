export interface ReadingConcept {
  id: string;
  term: string;
  summary: string;
  question?: string;
  options?: string[];
  answerIndex?: number;
  explanation?: string;
}

const MAX_CONCEPTS = 24;

function normalizeConcept(raw: unknown): ReadingConcept | null {
  if (!raw || typeof raw !== 'object') return null;
  const item = raw as Record<string, unknown>;
  const id = typeof item.id === 'string' ? item.id.trim() : '';
  const term = typeof item.term === 'string' ? item.term.trim() : '';
  const summary = typeof item.summary === 'string' ? item.summary.trim() : '';
  if (!id || !term || !summary) return null;

  const out: ReadingConcept = { id, term, summary };
  if (typeof item.question === 'string' && item.question.trim()) {
    out.question = item.question.trim();
  }
  if (Array.isArray(item.options)) {
    const options = item.options
      .filter((opt): opt is string => typeof opt === 'string' && opt.trim().length > 0)
      .slice(0, 6);
    if (options.length >= 2) out.options = options;
  }
  if (
    typeof item.answerIndex === 'number' &&
    Number.isInteger(item.answerIndex) &&
    item.answerIndex >= 0 &&
    out.options &&
    item.answerIndex < out.options.length
  ) {
    out.answerIndex = item.answerIndex;
  }
  if (typeof item.explanation === 'string' && item.explanation.trim()) {
    out.explanation = item.explanation.trim();
  }
  return out;
}

/** Extract bounded concept definitions from a `concepts` fenced JSON block, failing closed to []. */
export function parseConceptFence(raw: string): ReadingConcept[] {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return [];
  }
  const list = Array.isArray(parsed)
    ? parsed
    : parsed &&
        typeof parsed === 'object' &&
        Array.isArray((parsed as { concepts?: unknown }).concepts)
      ? (parsed as { concepts: unknown[] }).concepts
      : [];
  const out: ReadingConcept[] = [];
  for (const item of list.slice(0, MAX_CONCEPTS)) {
    const normalized = normalizeConcept(item);
    if (normalized) out.push(normalized);
  }
  return out;
}
