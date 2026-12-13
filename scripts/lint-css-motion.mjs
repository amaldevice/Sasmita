// CSS motion contract, from DESIGN.md §Motion (numbers live there, not here):
// easing tokens defined once as cubic-bezier; no box-shadow, filter: blur, or
// custom-property animation inside @keyframes; transition/animation durations
// <= 400ms (entrances/transitions; infinite ambient loops and the one-shot
// sheen/twinkle/shimmer decorations are exempt). Exit 1 per violation.
import { readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';

const roots = ['frontend/src'];
const files = [];
(function walk(d) {
  for (const e of readdirSync(d, { withFileTypes: true })) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) walk(p);
    else if (/\.(css|svelte)$/.test(e.name)) files.push(p);
  }
})(roots[0]);
void roots;

const violations = [];
const keyframeBlocks = []; // {name, text, file, bodyStartLine}
for (const f of files) {
  const text = readFileSync(f, 'utf8');
  const lines = text.split('\n');
  // --- duration budget: transition/animation durations <= 400ms unless infinite ambient
  lines.forEach((line, i) => {
    const decl = line.match(/(transition|animation)\s*:\s*([^;]+);/);
    if (!decl) return;
    const [, prop, val] = decl;
    // Duration = first time token per comma segment. Infinite ambient loops and
    // one-shot ambient decorations (sheen/twinkle/shimmer) are out of the ticket
    // budget scope; the reference fix retains them.
    for (const seg of val.split(',')) {
      if (/\binfinite\b/.test(seg)) continue;
      if (/\b(sheen|twinkle|shimmer)\b/.test(seg)) continue;
      const m = seg.match(/(?<![\d.])(\d+(?:\.\d+)?)(ms|s)\b/);
      if (!m) continue;
      const ms = m[2] === 's' ? parseFloat(m[1]) * 1000 : parseFloat(m[1]);
      if (ms > 400)
        violations.push(
          `${f}:${i + 1} ${prop} duration ${ms}ms > 400ms: ${line.trim().slice(0, 100)}`,
        );
    }
    if (prop === 'transition' && /:\s*all\b/.test(val.replace(/transition\s*:/, ''))) {
      violations.push(`${f}:${i + 1} transition: all: ${line.trim().slice(0, 100)}`);
    }
    if (/transition\s*:\s*all\b/.test(line))
      violations.push(`${f}:${i + 1} transition: all: ${line.trim().slice(0, 100)}`);
  });
  for (const m of text.matchAll(/@keyframes\s+([\w-]+)\s*\{/g)) {
    // brace-match the block
    let depth = 0;
    let end = -1;
    for (let j = m.index + m[0].length - 1; j < text.length; j++) {
      if (text[j] === '{') depth++;
      else if (text[j] === '}') {
        depth--;
        if (depth === 0) {
          end = j;
          break;
        }
      }
    }
    if (end < 0) continue;
    const body = text.slice(m.index, end + 1);
    const lineNo = text.slice(0, m.index).split('\n').length;
    keyframeBlocks.push({ name: m[1], body, file: f, lineNo });
    if (/box-shadow\s*:/.test(body))
      violations.push(`${f}:${lineNo} @keyframes ${m[1]} animates box-shadow (paint-triggering)`);
    if (/filter\s*:\s*[^;]*blur\(/.test(body))
      violations.push(`${f}:${lineNo} @keyframes ${m[1]} animates filter: blur()`);
    if (/{\s*--[\w-]+\s*:/.test(body) || /;\s*--[\w-]+\s*:/.test(body))
      violations.push(
        `${f}:${lineNo} @keyframes ${m[1]} animates a custom property (per-frame repaint)`,
      );
  }
  // tokens defined exactly once with cubic-bezier
  for (const tok of ['--ease-out', '--ease-in-out', '--ease-drawer']) {
    const defs = [...text.matchAll(new RegExp(tok.replace(/-/g, '\\-') + '\\s*:', 'g'))];
    for (const d of defs) {
      const after = text.slice(d.index, d.index + 120);
      if (!/cubic-bezier\(/.test(after.split(';')[0]))
        violations.push(
          `${f}:${text.slice(0, d.index).split('\n').length} ${tok} is not a cubic-bezier`,
        );
    }
  }
}
// duplicate token definitions across all files combined
const allText = files.map((f) => readFileSync(f, 'utf8')).join('\n');
for (const tok of ['--ease-out', '--ease-in-out', '--ease-drawer']) {
  const n = [...allText.matchAll(new RegExp(tok.replace(/-/g, '\\-') + '\\s*:', 'g'))].length;
  if (n !== 1)
    violations.push(`token ${tok} defined ${n} times across frontend/src, want exactly 1`);
}

if (violations.length) {
  console.log(`FAIL ${violations.length} violation(s):`);
  for (const v of violations) console.log(' - ' + v);
  process.exit(1);
}
console.log(`PASS css contract (${files.length} files, ${keyframeBlocks.length} keyframes)`);
