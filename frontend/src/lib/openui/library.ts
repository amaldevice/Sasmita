import type { Library } from '@openuidev/svelte-lang';
import { buildSasmitaOpenUILibrary } from './spec.mjs';
import UIBlockNode from './nodes/UIBlockNode.svelte';
import KpiNode from './nodes/KpiNode.svelte';
import ChartNode from './nodes/ChartNode.svelte';
import TableNode from './nodes/TableNode.svelte';
import CalloutNode from './nodes/CalloutNode.svelte';
import TimelineNode from './nodes/TimelineNode.svelte';
import EvidenceStripNode from './nodes/EvidenceStripNode.svelte';
import MermaidNode from './nodes/MermaidNode.svelte';
import MathNode from './nodes/MathNode.svelte';
import MapNode from './nodes/MapNode.svelte';
import QuoteCheckNode from './nodes/QuoteCheckNode.svelte';

export const sasmitaOpenUILibrary: Library = buildSasmitaOpenUILibrary({
  UIBlock: UIBlockNode,
  KPI: KpiNode,
  Chart: ChartNode,
  Table: TableNode,
  Callout: CalloutNode,
  Timeline: TimelineNode,
  EvidenceStrip: EvidenceStripNode,
  Mermaid: MermaidNode,
  Math: MathNode,
  Map: MapNode,
  QuoteCheck: QuoteCheckNode,
});
