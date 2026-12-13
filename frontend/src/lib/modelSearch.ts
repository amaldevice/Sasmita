import type { ModelInfo } from './connections';

/**
 * Local, zero-network ranking for the model picker: the model list is
 * already in memory, so searching never refetches and never calls a model.
 * Ids are tokenized on separators (`orvix/claude-opus-5.5` ->
 * [orvix, claude, opus, 5, 5]) and each query token scores its best token
 * match: exact > prefix > substring > small edit distance > subsequence.
 * Ties keep the provider's original order.
 */

function tokensOf(value: string): string[] {
  return value
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter(Boolean);
}

function isSubsequence(needle: string, haystack: string): boolean {
  let i = 0;
  for (const ch of haystack) {
    if (ch === needle[i]) i += 1;
    if (i === needle.length) return true;
  }
  return needle.length === 0;
}

function editDistance(a: string, b: string): number {
  let prev = Array.from({ length: b.length + 1 }, (_, j) => j);
  let curr = new Array<number>(b.length + 1).fill(0);
  for (let i = 1; i <= a.length; i += 1) {
    curr[0] = i;
    for (let j = 1; j <= b.length; j += 1) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      curr[j] = Math.min(prev[j] + 1, curr[j - 1] + 1, prev[j - 1] + cost);
    }
    [prev, curr] = [curr, prev];
  }
  return prev[b.length];
}

function tokenScore(queryToken: string, modelToken: string): number {
  if (queryToken === modelToken) return 100;
  if (modelToken.startsWith(queryToken) || queryToken.startsWith(modelToken)) return 70;
  if (modelToken.includes(queryToken) || queryToken.includes(modelToken)) return 50;
  const distance = editDistance(queryToken, modelToken);
  const allowed = queryToken.length <= 4 ? 1 : 2;
  if (distance <= allowed) return Math.max(10, 30 - distance * 8);
  if (isSubsequence(queryToken, modelToken)) return 12;
  return 0;
}

/** Filters `models` to plausible matches for `query`, best first. */
export function rankModels(models: ModelInfo[], query: string): ModelInfo[] {
  const q = query.trim().toLowerCase();
  if (!q) return models;

  const queryTokens = [...new Set(tokensOf(query))];
  return models
    .map((model, index) => {
      const id = model.id.toLowerCase();
      const tokens = tokensOf(model.id);
      let score = 0;
      if (id === q) score += 1000;
      else if (id.startsWith(q)) score += 400;
      else if (id.includes(q)) score += 200;
      for (const token of queryTokens) {
        let best = 0;
        for (const candidate of tokens) {
          best = Math.max(best, tokenScore(token, candidate));
          if (best === 100) break;
        }
        score += best;
      }
      return { model, index, score };
    })
    .filter((entry) => entry.score > 0)
    .sort((a, b) => b.score - a.score || a.index - b.index)
    .map((entry) => entry.model);
}
