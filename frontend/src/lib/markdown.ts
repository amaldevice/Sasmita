// A deliberately small Markdown parser for assistant answers and report
// sections. It returns a token tree instead of an HTML string, so Svelte renders
// every node as text or a real element: model output can never inject HTML.
//
// The inline `[n]` citation markers are tokens of their own, so the Source chip
// button survives Markdown parsing (ticket #136).

import { parseConceptFence, type ReadingConcept } from './concepts';

export type Inline =
  | { type: 'text'; value: string }
  | { type: 'strong'; children: Inline[] }
  | { type: 'em'; children: Inline[] }
  | { type: 'code'; value: string }
  | { type: 'link'; href: string; children: Inline[] }
  | { type: 'cite'; n: number }
  | { type: 'artifact'; id: string; ref: string; label: string }
  | { type: 'concept'; id: string; label: string };

export type Block =
  | { type: 'heading'; level: number; inline: Inline[] }
  | { type: 'paragraph'; inline: Inline[] }
  | { type: 'list'; ordered: boolean; start: number; items: Inline[][] }
  | { type: 'code'; lang: string; code: string }
  | { type: 'table'; header: Inline[][]; rows: Inline[][][] }
  | { type: 'quote'; blocks: Block[] }
  | { type: 'hr' };

const SAFE_PROTOCOL = /^(https?:|mailto:)/i;
const UNSAFE_PROTOCOL = /^(javascript|data|vbscript|file):/i;

/** Only links with a safe protocol (or a relative path) become anchors. */
export function safeHref(raw: string): string | null {
  const href = raw.trim();
  if (!href) return null;
  if (UNSAFE_PROTOCOL.test(href)) return null;
  if (/^[a-z][a-z0-9+.-]*:/i.test(href) && !SAFE_PROTOCOL.test(href)) return null;
  return href;
}

const WORD = /[0-9A-Za-z_]/;

/** Parse inline spans. Newlines are kept as text so paragraphs keep the
 *  model's line breaks without inventing extra tokens. */
export function parseInline(src: string): Inline[] {
  const out: Inline[] = [];
  let text = '';
  let i = 0;
  const flush = () => {
    if (text) out.push({ type: 'text', value: text });
    text = '';
  };

  while (i < src.length) {
    const ch = src[i];

    if (ch === '`') {
      const end = src.indexOf('`', i + 1);
      if (end > i + 1) {
        flush();
        out.push({ type: 'code', value: src.slice(i + 1, end) });
        i = end + 1;
        continue;
      }
    }

    if (ch === '[') {
      const rest = src.slice(i);
      const cite = /^\[(\d+)\]/.exec(rest);
      if (cite) {
        flush();
        out.push({ type: 'cite', n: Number(cite[1]) });
        i += cite[0].length;
        continue;
      }
      const link = /^\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/.exec(rest);
      if (link) {
        flush();
        const art = /^artifact:\/\/([A-Za-z0-9_-]{1,128})(?:[?#\/].*)?$/i.exec(link[2].trim());
        if (art) {
          out.push({ type: 'artifact', id: art[1], ref: `artifact://${art[1]}`, label: link[1] });
          i += link[0].length;
          continue;
        }
        const concept = /^concept:\/\/([A-Za-z0-9_-]{1,64})$/i.exec(link[2].trim());
        if (concept) {
          out.push({ type: 'concept', id: concept[1], label: link[1] });
          i += link[0].length;
          continue;
        }
        const href = safeHref(link[2]);
        if (href) out.push({ type: 'link', href, children: parseInline(link[1]) });
        else out.push({ type: 'text', value: link[0] });
        i += link[0].length;
        continue;
      }
    }

    if (src.startsWith('artifact://', i)) {
      const m = /^artifact:\/\/([A-Za-z0-9_-]{1,128})(?:#v\d+|\/)?/.exec(src.slice(i));
      if (m) {
        flush();
        out.push({ type: 'artifact', id: m[1], ref: `artifact://${m[1]}`, label: m[0] });
        i += m[0].length;
        continue;
      }
    }

    if (src.startsWith('**', i) || src.startsWith('__', i)) {
      const marker = src.slice(i, i + 2);
      const end = src.indexOf(marker, i + 2);
      if (end > i + 2 && !/\s/.test(src[i + 2])) {
        flush();
        out.push({ type: 'strong', children: parseInline(src.slice(i + 2, end)) });
        i = end + 2;
        continue;
      }
    }

    if (ch === '*' || ch === '_') {
      const boundaryOk = ch === '*' || i === 0 || !WORD.test(src[i - 1]);
      const end = src.indexOf(ch, i + 1);
      if (boundaryOk && end > i + 1 && !/\s/.test(src[i + 1])) {
        flush();
        out.push({ type: 'em', children: parseInline(src.slice(i + 1, end)) });
        i = end + 1;
        continue;
      }
    }

    text += ch;
    i++;
  }

  flush();
  return out;
}

function splitRow(line: string): string[] {
  let row = line.trim();
  if (row.startsWith('|')) row = row.slice(1);
  if (row.endsWith('|')) row = row.slice(0, -1);
  return row.split('|').map((cell) => cell.trim());
}

function isTableDelimiter(line: string): boolean {
  if (!line.includes('|')) return false;
  const cells = splitRow(line);
  return cells.length > 0 && cells.every((cell) => /^:?-+:?$/.test(cell));
}

const FENCE = /^\s*(```|~~~)(.*)$/;
const HEADING = /^(#{1,6})\s+(.*)$/;
const RULE = /^\s{0,3}([-*_])(\s*\1){2,}\s*$/;
const QUOTE = /^\s*>\s?/;
const LIST_ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;

function startsBlock(line: string, next: string | undefined): boolean {
  if (FENCE.test(line)) return true;
  if (HEADING.test(line)) return true;
  if (RULE.test(line)) return true;
  if (QUOTE.test(line)) return true;
  if (LIST_ITEM.test(line)) return true;
  if (line.includes('|') && next !== undefined && isTableDelimiter(next)) return true;
  return false;
}

/** Parse block structure. Unclosed fences are treated as code to the end, so a
 *  half-streamed answer still renders sensibly. */
export function parseMarkdown(src: string): Block[] {
  const lines = src.replace(/\r\n?/g, '\n').split('\n');
  const blocks: Block[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];
    if (line.trim() === '') {
      i++;
      continue;
    }

    const fence = FENCE.exec(line);
    if (fence) {
      const marker = fence[1];
      const lang = fence[2].trim().split(/\s+/)[0] ?? '';
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith(marker)) {
        body.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push({ type: 'code', lang, code: body.join('\n') });
      continue;
    }

    const heading = HEADING.exec(line);
    if (heading) {
      blocks.push({
        type: 'heading',
        level: heading[1].length,
        inline: parseInline(heading[2].trim()),
      });
      i++;
      continue;
    }

    if (RULE.test(line)) {
      blocks.push({ type: 'hr' });
      i++;
      continue;
    }

    if (line.includes('|') && i + 1 < lines.length && isTableDelimiter(lines[i + 1])) {
      const header = splitRow(line).map(parseInline);
      i += 2;
      const rows: Inline[][][] = [];
      while (i < lines.length && lines[i].includes('|') && lines[i].trim() !== '') {
        rows.push(splitRow(lines[i]).map(parseInline));
        i++;
      }
      blocks.push({ type: 'table', header, rows });
      continue;
    }

    if (QUOTE.test(line)) {
      const body: string[] = [];
      while (i < lines.length && QUOTE.test(lines[i])) {
        body.push(lines[i].replace(QUOTE, ''));
        i++;
      }
      blocks.push({ type: 'quote', blocks: parseMarkdown(body.join('\n')) });
      continue;
    }

    const list = LIST_ITEM.exec(line);
    if (list) {
      const ordered = /\d/.test(list[2]);
      const start = ordered ? Number.parseInt(list[2], 10) : 1;
      const items: Inline[][] = [];
      while (i < lines.length) {
        const item = LIST_ITEM.exec(lines[i]);
        if (!item || /\d/.test(item[2]) !== ordered) break;
        items.push(parseInline(item[3].trim()));
        i++;
      }
      blocks.push({ type: 'list', ordered, start, items });
      continue;
    }

    const paragraph: string[] = [];
    while (i < lines.length && lines[i].trim() !== '' && !startsBlock(lines[i], lines[i + 1])) {
      paragraph.push(lines[i]);
      i++;
    }
    if (paragraph.length === 0) {
      paragraph.push(lines[i]);
      i++;
    }
    blocks.push({ type: 'paragraph', inline: parseInline(paragraph.join('\n')) });
  }

  return blocks;
}

/** Parse markdown while extracting optional fenced `concepts` definitions without flashing raw JSON. */
export function parseMarkdownWithConcepts(src: string): {
  blocks: Block[];
  concepts: Map<string, ReadingConcept>;
} {
  const rawBlocks = parseMarkdown(src);
  const concepts = new Map<string, ReadingConcept>();
  const blocks: Block[] = [];
  for (const block of rawBlocks) {
    if (block.type === 'code' && (block.lang === 'concepts' || block.lang === 'concept')) {
      for (const item of parseConceptFence(block.code)) {
        concepts.set(item.id, item);
      }
      continue;
    }
    blocks.push(block);
  }
  return { blocks, concepts };
}
