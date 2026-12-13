import type { SkillSummary } from './types';

/**
 * Shared custom-skill vocabulary for the "/" popover, chips and drawer
 * (Varian A, ticket #180). Pure helpers stay here so the interaction is
 * identical in App, Composer and tests.
 */

export interface BuiltinCommand {
  id: 'compact' | 'export' | 'new';
  command: '/compact' | '/export' | '/new';
  kind: 'builtin';
}

export const BUILTIN_COMMANDS: BuiltinCommand[] = [
  { id: 'compact', command: '/compact', kind: 'builtin' },
  { id: 'export', command: '/export', kind: 'builtin' },
  { id: 'new', command: '/new', kind: 'builtin' },
];

export type SlashItem =
  | { kind: 'skill'; id: string; command: string; skill: SkillSummary }
  | { kind: 'builtin'; id: BuiltinCommand['id']; command: BuiltinCommand['command'] };

/** Trailing "/query" token at the caret end. Null when the popover stays shut. */
export function slashQueryAtEnd(value: string): string | null {
  const match = value.match(/(^|\s)\/([a-z0-9-]*)$/i);
  if (!match) return null;
  return match[2].toLowerCase();
}

/** Remove the trailing "/query" token after a pick, keeping earlier text. */
export function stripSlashToken(value: string): string {
  return value.replace(/(^|\s)\/[a-z0-9-]*$/i, '$1').trimStart();
}

/** Skills first (name match beats description match), then built-ins. */
export function filterSlashItems(skills: SkillSummary[], query: string): SlashItem[] {
  const q = query.toLowerCase();
  const nameHits = skills
    .filter((s) => s.name.toLowerCase().includes(q))
    .map((s): SlashItem => ({ kind: 'skill', id: s.name, command: `/${s.name}`, skill: s }));
  const descHits = skills
    .filter((s) => !s.name.toLowerCase().includes(q) && s.description.toLowerCase().includes(q))
    .map((s): SlashItem => ({ kind: 'skill', id: s.name, command: `/${s.name}`, skill: s }));
  const builtins = BUILTIN_COMMANDS.filter(
    (b) => b.id.includes(q) || b.command.toLowerCase().includes(q),
  ).map((b): SlashItem => ({ kind: 'builtin', id: b.id, command: b.command }));
  return [...nameHits, ...descHits, ...builtins];
}

/** Toggle one skill in the active set; removal keeps the rest in order. */
export function toggleSelected(selected: string[], name: string): string[] {
  if (selected.includes(name)) return selected.filter((s) => s !== name);
  return [...selected, name];
}

export interface ParsedSkill {
  name: string;
  description: string;
  allowedTools: string[];
  tags: string[];
  version: string;
  disableModelInvocation: boolean;
  body: string;
}

/**
 * Live frontmatter validation for the paste drawer. Mirrors the Go parser's
 * strict-shape rules (kebab-case name, non-empty description, --- delimiters)
 * without duplicating its sanitizing: the backend re-validates on save.
 */
export function parseSkillMd(
  raw: string,
): { ok: true; skill: ParsedSkill } | { ok: false; error: string } {
  const text = raw.replace(/^\uFEFF/, '').replace(/\r\n/g, '\n');
  if (!text.startsWith('---\n') && text !== '---' && !text.startsWith('---\n')) {
    return { ok: false, error: 'frontmatter-start' };
  }
  const end = text.indexOf('\n---', 3);
  if (end === -1) {
    return { ok: false, error: 'frontmatter-end' };
  }
  const fm = text.slice(4, end);
  const body = text
    .slice(end + 4)
    .replace(/^\n/, '')
    .trim();
  const skill: ParsedSkill = {
    name: '',
    description: '',
    allowedTools: [],
    tags: [],
    version: '',
    disableModelInvocation: false,
    body,
  };
  let listKey: 'allowed-tools' | 'tags' | null = null;
  for (const line of fm.split('\n')) {
    const listMatch = line.match(/^\s*-\s+(.+)$/);
    if (listMatch && (listKey === 'allowed-tools' || listKey === 'tags')) {
      const item = listMatch[1].trim().replace(/^["']|["']$/g, '');
      if (listKey === 'allowed-tools') skill.allowedTools.push(item);
      else skill.tags.push(item);
      continue;
    }
    listKey = null;
    const kv = line.match(/^([a-zA-Z0-9_-]+):\s*(.*)$/);
    if (!kv) continue;
    const key = kv[1];
    const val = kv[2].trim().replace(/^["']|["']$/g, '');
    if (key === 'name') skill.name = val;
    else if (key === 'description') skill.description = val;
    else if (key === 'version') skill.version = val;
    else if (key === 'disable-model-invocation') skill.disableModelInvocation = val === 'true';
    else if (key === 'allowed-tools') {
      if (val) skill.allowedTools = val.split(/\s+/).filter(Boolean);
      else listKey = 'allowed-tools';
    } else if (key === 'tags') {
      if (val.startsWith('[') && val.endsWith(']')) {
        skill.tags = val
          .slice(1, -1)
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean);
      } else if (!val) {
        listKey = 'tags';
      }
    }
  }
  if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(skill.name) || skill.name.length > 64) {
    return { ok: false, error: 'skill-name' };
  }
  if (!skill.description || [...skill.description].length > 1024) {
    return { ok: false, error: 'skill-description' };
  }
  return { ok: true, skill };
}
