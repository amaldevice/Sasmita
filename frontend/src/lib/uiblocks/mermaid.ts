// Pure, deterministic Mermaid flowchart subset parser + layered layout.
//
// Supported: optional `graph`/`flowchart` headers (LR/RL/TD/TB/BT), node
// shapes rect `[...]`, rounded `(...)`, diamond `{...}`, circle `((...))`,
// chained edges, `|label|` and `-- label -->` edge labels, branching and
// cycles (back-edges / self-loops routed outside the node grid). Unknown
// directives (`subgraph`, `classDef`, `style`, `click`, comments) are
// ignored rather than leaking raw tokens as nodes. No HTML is interpreted:
// callers render the returned geometry as declarative SVG text/shapes.
//
// Guidance (#209) emits only the documented subset (LR/TD/TB, rect/rounded/
// diamond/circle, `-->`, `|label|`); this parser deliberately tolerates a
// graceful superset (RL/BT, stadium, `-- text -->`, `-- |label| -->`, extra
// edges) so slightly-off model output still renders instead of failing.

export type MermaidDirection = 'LR' | 'RL' | 'TD' | 'TB' | 'BT';
export type MermaidShape = 'rect' | 'rounded' | 'diamond' | 'circle';

export interface MermaidNode {
  id: string;
  label: string;
  shape: MermaidShape;
  /** Center coordinates in the diagram's coordinate space. */
  x: number;
  y: number;
  width: number;
  height: number;
  layer: number;
  /** Label wrapped to the (capped) node width; render one tspan per line. */
  labelLines: string[];
}

export interface MermaidEdge {
  from: string;
  to: string;
  label?: string;
  arrow: boolean;
  /** SVG path `d` for the routed (orthogonal) connector. */
  path: string;
  /** SVG polygon points for the arrowhead at the target end ('' when none). */
  arrowPoints: string;
  labelX: number;
  labelY: number;
}

export interface MermaidDiagram {
  direction: MermaidDirection;
  nodes: MermaidNode[];
  edges: MermaidEdge[];
  width: number;
  height: number;
}

interface ParsedNode {
  id: string;
  label: string;
  shape: MermaidShape;
  explicit: boolean;
}

interface ParsedEdge {
  from: string;
  to: string;
  label?: string;
  arrow: boolean;
}

const PAD = 12;
const PRIMARY_GAP = 64;
const CROSS_GAP = 24;
const BACK_OFFSET = 26;
const BACK_STEP = 18;

const HEADER = /^(?:graph|flowchart)\s+(LR|RL|TD|TB|BT)\b/i;
const IGNORED = /^(?:subgraph\b|end\b|classDef\b|class\b|style\b|linkStyle\b|click\b|direction\b)/i;

// Edge operators, tried in order at the current scan position. Named groups
// keep extraction honest: `pipe` after -->/==>/-.->/---/===/->, `inline` for
// `-- text -->`, `dotted` for `-. text .->`, and `pre`/`post` for the
// `-- |label| -->` / `-- |label| -->|label|` forms (pre-label wins).
const EDGE =
  /^(?:(?:-->|==>|->|---|===|-\.->)\s*(?:\|(?<pipe>[^|]*)\|)?|(?:--|==)\s+(?<inline>[^-=<>|]+?)\s+(?:-->|==>|---|===)|-\.\s+(?<dotted>[^-=<>|]+?)\s+-\.->|--\s*\|(?<pre>[^|]*)\|\s*-->\s*(?:\|(?<post>[^|]*)\|)?)/;

const MAX_NODES = 200;
const MAX_EDGES = 500;
const MAX_SOURCE_CHARS = 32768;

// Node reference: id plus optional shape. Circle must precede rounded/rect.
const NODE =
  /^([A-Za-z0-9_-]+)(?:\(\(([^)]*)\)\)|\[\(([^)]*)\)\]|\[([^\]]*)\]|\(([^)]*)\)|\{([^}]*)\})?/;

function cleanLabel(raw: string | undefined): string {
  if (!raw) return '';
  let label = raw.trim();
  if (
    (label.startsWith('"') && label.endsWith('"')) ||
    (label.startsWith("'") && label.endsWith("'"))
  ) {
    label = label.slice(1, -1).trim();
  }
  return label;
}

function parseSource(source: string): {
  direction: MermaidDirection;
  nodes: Map<string, ParsedNode>;
  edges: ParsedEdge[];
} {
  let direction: MermaidDirection = 'TD';
  const nodes = new Map<string, ParsedNode>();
  const edges: ParsedEdge[] = [];

  const upsert = (id: string, label: string, shape: MermaidShape, explicit: boolean) => {
    const existing = nodes.get(id);
    if (!existing && nodes.size >= MAX_NODES) return;
    if (!existing) {
      nodes.set(id, { id, label: explicit && label ? label : id, shape, explicit });
      return;
    }
    if (explicit && label) existing.label = label;
    if (explicit) {
      existing.shape = shape;
      existing.explicit = true;
    }
  };

  const parseNodeAt = (text: string, pos: number): { id: string; end: number } | null => {
    const m = NODE.exec(text.slice(pos));
    if (!m) return null;
    const [, id, circle, stadium, rect, rounded, diamond] = m;
    let shape: MermaidShape = 'rect';
    let rawLabel: string | undefined;
    if (circle !== undefined) {
      shape = 'circle';
      rawLabel = circle;
    } else if (stadium !== undefined) {
      shape = 'rounded';
      rawLabel = stadium;
    } else if (rect !== undefined) {
      shape = 'rect';
      rawLabel = rect;
    } else if (rounded !== undefined) {
      shape = 'rounded';
      rawLabel = rounded;
    } else if (diamond !== undefined) {
      shape = 'diamond';
      rawLabel = diamond;
    }
    upsert(id, cleanLabel(rawLabel), shape, rawLabel !== undefined);
    return { id, end: pos + m[0].length };
  };

  for (const rawLine of source.replace(/%%[^\n]*/g, '').split(/[\n;]+/)) {
    let stmt = rawLine.trim();
    if (!stmt) continue;
    const header = HEADER.exec(stmt);
    if (header) {
      direction = header[1].toUpperCase() as MermaidDirection;
      stmt = stmt.slice(header[0].length).trim();
      if (!stmt) continue;
    }
    if (IGNORED.test(stmt)) continue;

    let pos = 0;
    const skipSpaces = () => {
      while (pos < stmt.length && /\s/.test(stmt[pos])) pos++;
    };
    skipSpaces();
    let current = parseNodeAt(stmt, pos);
    if (!current) continue;
    pos = current.end;
    for (;;) {
      skipSpaces();
      if (pos >= stmt.length) break;
      const rest = stmt.slice(pos);
      const em = EDGE.exec(rest);
      // The first alternative also matches a bare `--` prefix of `-->`; the
      // alternation order above puts full operators first, so a match here
      // is a genuine edge. Reject matches that consumed nothing useful.
      if (!em || em[0].trim() === '') break;
      const arrow = !/^(---|===)/.test(em[0]);
      const g = em.groups ?? {};
      const label =
        cleanLabel(g.pipe ?? g.pre ?? g.post ?? g.inline ?? g.dotted ?? '') || undefined;
      pos += em[0].length;
      skipSpaces();
      const next = parseNodeAt(stmt, pos);
      if (!next) break;
      edges.push({ from: current.id, to: next.id, label, arrow });
      current = next;
      pos = next.end;
    }
  }
  return { direction, nodes, edges };
}

/** Greedy word wrap (hard-splitting overlong words) to `maxChars` per line. */
function wrapLabel(label: string, maxChars: number): string[] {
  const cap = Math.max(4, maxChars);
  const lines: string[] = [];
  let current = '';
  const pushWord = (word: string) => {
    if (current && current.length + 1 + word.length <= cap) {
      current += ` ${word}`;
      return;
    }
    if (current) lines.push(current);
    current = word.length <= cap ? word : '';
    for (let i = 0; i < word.length; i += cap) {
      const chunk = word.slice(i, i + cap);
      if (i + cap < word.length) lines.push(chunk);
      else current = chunk;
    }
  };
  for (const word of label.split(/\s+/).filter(Boolean)) pushWord(word);
  if (current || lines.length === 0) lines.push(current);
  return lines;
}

function nodeSize(
  label: string,
  shape: MermaidShape,
): { width: number; height: number; labelLines: string[] } {
  const textW = Math.max(24, label.length * 7);
  const pad = shape === 'diamond' ? 56 : shape === 'circle' ? 36 : 28;
  const cap = shape === 'diamond' ? 220 : shape === 'circle' ? 180 : 200;
  const min = shape === 'diamond' ? 120 : shape === 'circle' ? 72 : 84;
  const width = Math.min(cap, Math.max(min, textW + pad));
  const baseHeight = shape === 'diamond' || shape === 'circle' ? 58 : 38;
  const labelLines = wrapLabel(label || ' ', Math.floor((width - pad) / 7));
  const height = Math.max(baseHeight, labelLines.length * 16 + 22);
  return { width, height, labelLines };
}

/** Longest-path layering; edges into an ancestor on the DFS stack are back-edges. */
function assignLayers(nodes: ParsedNode[], edges: ParsedEdge[]): Map<string, number> {
  const layer = new Map<string, number>(nodes.map((n) => [n.id, 0]));
  const outgoing = new Map<string, string[]>();
  edges.forEach((e) => {
    if (e.from === e.to) return;
    const list = outgoing.get(e.from) ?? [];
    list.push(e.to);
    outgoing.set(e.from, list);
  });
  const seen = new Set<string>();
  // Iterative DFS with a deepest-visit memo: a plain recursive walk re-visits
  // shared nodes on every diamond path (exponential) and overflows the stack
  // on long chains. A node already visited at >= depth is never re-walked.
  const visitedDepth = new Map<string, number>();
  const visit = (root: string, rootDepth: number) => {
    if ((visitedDepth.get(root) ?? -1) >= rootDepth) return;
    const onStack = new Set<string>();
    const stack: { id: string; depth: number; child: number }[] = [
      { id: root, depth: rootDepth, child: 0 },
    ];
    while (stack.length > 0) {
      const frame = stack[stack.length - 1];
      if (frame.child === 0) {
        layer.set(frame.id, Math.max(layer.get(frame.id) ?? 0, frame.depth));
        visitedDepth.set(frame.id, Math.max(visitedDepth.get(frame.id) ?? -1, frame.depth));
        seen.add(frame.id);
        onStack.add(frame.id);
      }
      const targets = outgoing.get(frame.id) ?? [];
      if (frame.child >= targets.length) {
        onStack.delete(frame.id);
        stack.pop();
        continue;
      }
      const to = targets[frame.child++];
      if (onStack.has(to)) continue;
      if ((visitedDepth.get(to) ?? -1) >= frame.depth + 1) continue;
      stack.push({ id: to, depth: frame.depth + 1, child: 0 });
    }
  };
  const hasIncoming = new Set(edges.filter((e) => e.from !== e.to).map((e) => e.to));
  for (const n of nodes) if (!hasIncoming.has(n.id)) visit(n.id, 0);
  for (const n of nodes) if (!seen.has(n.id)) visit(n.id, layer.get(n.id) ?? 0);
  return layer;
}

function arrowHead(tipX: number, tipY: number, dirX: number, dirY: number): string {
  const len = Math.hypot(dirX, dirY) || 1;
  const ux = dirX / len;
  const uy = dirY / len;
  const px = -uy;
  const py = ux;
  const baseX = tipX - ux * 11;
  const baseY = tipY - uy * 11;
  const r = (v: number) => Math.round(v * 10) / 10;
  return `${r(tipX)},${r(tipY)} ${r(baseX + px * 5.5)},${r(baseY + py * 5.5)} ${r(baseX - px * 5.5)},${r(baseY - py * 5.5)}`;
}

const r1 = (v: number) => Math.round(v * 10) / 10;

export function parseMermaid(source: string): MermaidDiagram {
  const {
    direction,
    nodes: nodeMap,
    edges: rawEdges,
  } = parseSource((source ?? '').slice(0, MAX_SOURCE_CHARS));
  const parsed = [...nodeMap.values()].slice(0, MAX_NODES);
  const kept = new Set(parsed.map((n) => n.id));
  const parsedEdges = rawEdges
    .filter((e) => kept.has(e.from) && kept.has(e.to))
    .slice(0, MAX_EDGES);
  const layers = assignLayers(parsed, parsedEdges);
  const horizontal = direction === 'LR' || direction === 'RL';
  const reversed = direction === 'RL' || direction === 'BT';

  const sizes = new Map(parsed.map((n) => [n.id, nodeSize(n.label, n.shape)]));
  const byLayer = new Map<number, ParsedNode[]>();
  for (const n of parsed) {
    const l = layers.get(n.id) ?? 0;
    byLayer.set(l, [...(byLayer.get(l) ?? []), n]);
  }
  const layerIds = [...byLayer.keys()].sort((a, b) => a - b);

  // Primary-axis extents per layer and the overall cross-axis size.
  let crossTotal = 0;
  const layerCross: number[] = [];
  const layerPrimary: number[] = [];
  for (const id of layerIds) {
    const members = byLayer.get(id) ?? [];
    const cross =
      members.reduce((sum, n) => {
        const s = sizes.get(n.id)!;
        return sum + (horizontal ? s.height : s.width);
      }, 0) +
      CROSS_GAP * Math.max(0, members.length - 1);
    const primary = Math.max(
      ...members.map((n) => {
        const s = sizes.get(n.id)!;
        return horizontal ? s.width : s.height;
      }),
      0,
    );
    layerCross.push(cross);
    layerPrimary.push(primary);
    crossTotal = Math.max(crossTotal, cross);
  }

  const nodes: MermaidNode[] = [];
  let primaryCursor = PAD;
  const layerPrimaryStart = new Map<number, number>();
  for (let i = 0; i < layerIds.length; i++) {
    layerPrimaryStart.set(layerIds[i], primaryCursor);
    primaryCursor += layerPrimary[i] + (i < layerIds.length - 1 ? PRIMARY_GAP : 0);
  }
  const primaryTotal = layerIds.length ? primaryCursor + PAD : PAD * 2;

  layerIds.forEach((layerId, li) => {
    const members = byLayer.get(layerId) ?? [];
    let crossCursor = PAD + (crossTotal - layerCross[li]) / 2;
    for (const n of members) {
      const s = sizes.get(n.id)!;
      const crossSize = horizontal ? s.height : s.width;
      const primarySize = horizontal ? s.width : s.height;
      const crossCenter = crossCursor + crossSize / 2;
      const primCenter = layerPrimaryStart.get(layerId)! + primarySize / 2;
      nodes.push({
        id: n.id,
        label: n.label,
        shape: n.shape,
        x: horizontal ? primCenter : crossCenter,
        y: horizontal ? crossCenter : primCenter,
        width: s.width,
        height: s.height,
        layer: layerId,
        labelLines: s.labelLines,
      });
      crossCursor += crossSize + CROSS_GAP;
    }
  });

  // Keep discovery order for nodes (Map insertion order), not layer order.
  const ordered = parsed.map((p) => nodes.find((n) => n.id === p.id)!).filter(Boolean);
  const byId = new Map(ordered.map((n) => [n.id, n]));

  // A generous margin on the back-edge side so routed cycles stay in-bounds.
  const backCount = parsedEdges.filter((e) => {
    const a = byId.get(e.from);
    const b = byId.get(e.to);
    return !a || !b || e.from === e.to || (b.layer ?? 0) <= (a.layer ?? 0);
  }).length;
  const extra = backCount > 0 ? BACK_OFFSET + BACK_STEP * backCount + 12 : 0;

  let width = horizontal ? primaryTotal : crossTotal + PAD * 2 + extra;
  let height = horizontal ? crossTotal + PAD * 2 + extra : primaryTotal;

  if (reversed) {
    for (const n of ordered) {
      if (horizontal) n.x = width - n.x;
      else n.y = height - n.y;
    }
  }

  let backIndex = 0;
  const edges: MermaidEdge[] = parsedEdges.map((e) => {
    const a = byId.get(e.from)!;
    const b = byId.get(e.to)!;
    const isBack =
      e.from === e.to ||
      (direction === 'RL' || direction === 'BT'
        ? (b.layer ?? 0) >= (a.layer ?? 0)
        : (b.layer ?? 0) <= (a.layer ?? 0));
    let path = '';
    let arrowPoints = '';
    let labelX = (a.x + b.x) / 2;
    let labelY = (a.y + b.y) / 2;

    if (e.from === e.to) {
      const off = BACK_OFFSET + BACK_STEP * backIndex++;
      if (horizontal) {
        const sx = a.x + a.width / 2,
          sy = a.y;
        const tx = b.x - b.width / 2,
          ty = b.y;
        const laneY = Math.max(a.y + a.height / 2, b.y + b.height / 2) + off;
        path = `M ${r1(sx)} ${r1(sy)} H ${r1(sx + off / 2)} V ${r1(laneY)} H ${r1(tx - off / 2)} V ${r1(ty)}`;
        if (e.arrow) arrowPoints = arrowHead(tx, ty, -1, 0);
        labelX = (sx + tx) / 2;
        labelY = laneY;
      } else {
        const sx = a.x,
          sy = a.y + a.height / 2;
        const tx = b.x,
          ty = b.y - b.height / 2;
        const laneX = Math.max(a.x + a.width / 2, b.x + b.width / 2) + off;
        path = `M ${r1(sx)} ${r1(sy)} H ${r1(laneX)} V ${r1(ty - off / 2)} H ${r1(tx)}`;
        if (e.arrow) arrowPoints = arrowHead(tx, ty, 0, 1);
        labelX = laneX;
        labelY = (sy + ty) / 2;
      }
      return {
        from: e.from,
        to: e.to,
        label: e.label,
        arrow: e.arrow,
        path,
        arrowPoints,
        labelX: r1(labelX),
        labelY: r1(labelY),
      };
    }

    if (!isBack) {
      const dirPrimary = reversed ? -1 : 1;
      if (horizontal) {
        const sx = a.x + (dirPrimary * a.width) / 2,
          sy = a.y;
        const tx = b.x - (dirPrimary * b.width) / 2,
          ty = b.y;
        const midX = (sx + tx) / 2;
        path = `M ${r1(sx)} ${r1(sy)} H ${r1(midX)} V ${r1(ty)} H ${r1(tx)}`;
        if (e.arrow) arrowPoints = arrowHead(tx, ty, dirPrimary, 0);
        labelX = midX;
        labelY = sy;
        // When the horizontal stub is degenerate, the vertical segment is the label anchor.
        if (Math.abs(ty - sy) > 1 && Math.abs(tx - sx) < 2) {
          labelX = sx;
          labelY = (sy + ty) / 2;
        }
      } else {
        const sx = a.x,
          sy = a.y + (dirPrimary * a.height) / 2;
        const tx = b.x,
          ty = b.y - (dirPrimary * b.height) / 2;
        const midY = (sy + ty) / 2;
        path = `M ${r1(sx)} ${r1(sy)} V ${r1(midY)} H ${r1(tx)} V ${r1(ty)}`;
        if (e.arrow) arrowPoints = arrowHead(tx, ty, 0, dirPrimary);
        labelX = sx;
        labelY = midY;
      }
    } else {
      const off = BACK_OFFSET + BACK_STEP * backIndex++;
      if (horizontal) {
        const sx = a.x,
          sy = a.y + a.height / 2;
        const tx = b.x,
          ty = b.y + b.height / 2;
        const laneY = Math.max(a.y + a.height / 2, b.y + b.height / 2) + off;
        path = `M ${r1(sx)} ${r1(sy)} V ${r1(laneY)} H ${r1(tx)} V ${r1(ty)}`;
        if (e.arrow) arrowPoints = arrowHead(tx, ty, 0, -1);
        labelX = tx;
        labelY = laneY;
      } else {
        const sx = a.x + a.width / 2,
          sy = a.y;
        const tx = b.x + b.width / 2,
          ty = b.y;
        const laneX = Math.max(a.x + a.width / 2, b.x + b.width / 2) + off;
        path = `M ${r1(sx)} ${r1(sy)} H ${r1(laneX)} V ${r1(ty)} H ${r1(tx)}`;
        if (e.arrow) arrowPoints = arrowHead(tx, ty, -1, 0);
        labelX = laneX;
        labelY = (sy + ty) / 2;
      }
    }
    return {
      from: e.from,
      to: e.to,
      label: e.label,
      arrow: e.arrow,
      path,
      arrowPoints,
      labelX: r1(labelX),
      labelY: r1(labelY),
    };
  });

  if (ordered.length === 0) return { direction, nodes: [], edges: [], width: 0, height: 0 };
  width = Math.max(width, PAD * 2);
  height = Math.max(height, PAD * 2);
  return { direction, nodes: ordered, edges, width: r1(width), height: r1(height) };
}
