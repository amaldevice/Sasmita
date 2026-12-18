export type OpenUISegment =
  | { kind: 'markdown'; text: string }
  | { kind: 'openui'; code: string; raw: string };

const OPEN_FENCE_RE = /^```(?:openui-lang|openui)\s*\r?\n([\s\S]*?)^```[ \t]*(?:\r?\n|$)/gm;
const STANDALONE_ROOT_RE = /(^|\r?\n)root\s*=\s*UIBlock\s*\(/;

/**
 * Splits a streamed or completed assistant message into plain Markdown and
 * explicit OpenUI Lang segments without loading `@openuidev/svelte-lang` unless
 * an OpenUI block is present.
 */
export function splitOpenUISegments(text: string, streaming = false): OpenUISegment[] {
  if (!text) return [];

  const hasFence = text.includes('```openui');
  if (!hasFence) {
    if (STANDALONE_ROOT_RE.test(text)) {
      return [{ kind: 'openui', code: text, raw: text }];
    }
    return [{ kind: 'markdown', text }];
  }

  const segments: OpenUISegment[] = [];
  let cursor = 0;
  OPEN_FENCE_RE.lastIndex = 0;

  let match: RegExpExecArray | null;
  while ((match = OPEN_FENCE_RE.exec(text)) !== null) {
    if (match.index > cursor) {
      const before = text.slice(cursor, match.index);
      if (before.trim()) segments.push({ kind: 'markdown', text: before });
    }
    segments.push({
      kind: 'openui',
      code: match[1] ?? '',
      raw: match[0],
    });
    cursor = match.index + match[0].length;
  }

  const tail = text.slice(cursor);
  if (tail) {
    // While streaming, match an unclosed ```openui-lang fence so @openuidev/svelte-lang
    // renders progressively before the closing backticks arrive. If still unclosed once
    // completed, fall back cleanly to Markdown.
    const startIdx = streaming ? tail.search(/^```(?:openui-lang|openui)\s*\r?\n/m) : -1;
    if (startIdx >= 0) {
      const before = tail.slice(0, startIdx);
      const fence = tail.slice(startIdx);
      const codeMatch = /^```(?:openui-lang|openui)\s*\r?\n([\s\S]*)$/.exec(fence);
      if (before.trim()) segments.push({ kind: 'markdown', text: before });
      segments.push({
        kind: 'openui',
        code: codeMatch ? codeMatch[1] : '',
        raw: fence,
      });
    } else {
      segments.push({ kind: 'markdown', text: tail });
    }
  }

  return segments.length > 0 ? segments : [{ kind: 'markdown', text }];
}

export function hasOpenUISegments(segments: OpenUISegment[]): boolean {
  return segments.some((s) => s.kind === 'openui');
}
