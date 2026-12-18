import { createLibrary, defineComponent } from '@openuidev/lang-core';
import { z } from 'zod';

export const OPENUI_INLINE_PREAMBLE =
  'When a structured visual (KPI, Chart, Table, Diagram, Timeline, Map, QuoteCheck) clarifies the answer, wrap an openui-lang block in ```openui-lang fences alongside concise Markdown prose. Otherwise respond in plain Markdown.';

const kpiProps = z.object({
  label: z.string(),
  value: z.string(),
});

const chartProps = z.object({
  label: z.string(),
  variant: z.enum(['bar', 'line']).optional(),
  points: z.array(
    z.object({
      label: z.string(),
      value: z.number(),
      series: z.string().optional(),
    }),
  ),
});

const tableProps = z.object({
  label: z.string(),
  columns: z.array(z.string()),
  rows: z.array(z.array(z.union([z.string(), z.number()]))),
});

const calloutProps = z.object({
  source: z.string(),
  label: z.string().optional(),
  tone: z.enum(['info', 'warning', 'critical']).optional(),
});

const timelineProps = z.object({
  label: z.string().optional(),
  steps: z.array(
    z.object({
      label: z.string(),
      detail: z.string().optional(),
      status: z.enum(['done', 'current', 'pending']).optional(),
    }),
  ),
});

const evidenceStripProps = z.object({
  label: z.string().optional(),
  items: z.array(
    z.object({
      source: z.string(),
      location: z.string().optional(),
      excerpt: z.string().optional(),
    }),
  ),
});

const mermaidProps = z.object({
  source: z.string(),
  label: z.string().optional(),
});

const mathProps = z.object({
  source: z.string(),
  label: z.string().optional(),
});

const mapProps = z.object({
  label: z.string().optional(),
  markers: z.array(
    z.object({
      label: z.string(),
      lat: z.number(),
      lng: z.number(),
      detail: z.string().optional(),
    }),
  ),
});

const quoteCheckProps = z.object({
  label: z.string().optional(),
  items: z.array(
    z.object({
      claim: z.string(),
      status: z.enum(['verified', 'needs_check']),
      source: z.string(),
      location: z.string().optional(),
      url: z.string().optional(),
      quote: z.string().optional(),
    }),
  ),
});

/**
 * Shared Zod schemas & metadata used BOTH by the build-time OpenUI prompt generator
 * (@openuidev/lang-core) and the lazy frontend @openuidev/svelte-lang library.
 */
export const tier1Schemas = {
  kpiProps,
  chartProps,
  tableProps,
  calloutProps,
  timelineProps,
  evidenceStripProps,
  mermaidProps,
  mathProps,
  mapProps,
  quoteCheckProps,
};

/**
 * Builds an OpenUI library either schema-only (for Node build-time prompt generation)
 * or bound to real Svelte 5 component renderers (lazy frontend chunk).
 */
export function buildSasmitaOpenUILibrary(renderers = {}) {
  const KPI = defineComponent({
    name: 'KPI',
    description: 'Single labeled metric row with value and unit.',
    props: kpiProps,
    component: renderers.KPI ?? null,
  });
  const Chart = defineComponent({
    name: 'Chart',
    description: 'Compact bar or line chart.',
    props: chartProps,
    component: renderers.Chart ?? null,
  });
  const Table = defineComponent({
    name: 'Table',
    description: 'Compact data table with column headers and row arrays.',
    props: tableProps,
    component: renderers.Table ?? null,
  });
  const Callout = defineComponent({
    name: 'Callout',
    description: 'Inline note highlighting data gaps, assumptions, or warnings.',
    props: calloutProps,
    component: renderers.Callout ?? null,
  });
  const Timeline = defineComponent({
    name: 'Timeline',
    description: 'Ordered sequence of steps or milestones.',
    props: timelineProps,
    component: renderers.Timeline ?? null,
  });
  const EvidenceStrip = defineComponent({
    name: 'EvidenceStrip',
    description: 'Citation cards tying claims to specific source pages or sheets.',
    props: evidenceStripProps,
    component: renderers.EvidenceStrip ?? null,
  });
  const Mermaid = defineComponent({
    name: 'Mermaid',
    description: 'Mermaid flowchart diagram (graph LR/TD).',
    props: mermaidProps,
    component: renderers.Mermaid ?? null,
  });
  const MathBlock = defineComponent({
    name: 'Math',
    description: 'Mathematical formula or equation display.',
    props: mathProps,
    component: renderers.Math ?? null,
  });
  const MapWidget = defineComponent({
    name: 'Map',
    description: 'Interactive non-WebGL map markers with latitude and longitude.',
    props: mapProps,
    component: renderers.Map ?? null,
  });
  const QuoteCheck = defineComponent({
    name: 'QuoteCheck',
    description: 'Quote verification rows with verified or needs_check status.',
    props: quoteCheckProps,
    component: renderers.QuoteCheck ?? null,
  });

  const UIBlock = defineComponent({
    name: 'UIBlock',
    description: 'Tier 1 visual card wrapping one or more Sasmita widgets.',
    props: z.object({
      title: z.string(),
      summary: z.string().optional(),
      children: z.array(
        z.union([
          KPI.ref,
          Chart.ref,
          Table.ref,
          Callout.ref,
          Timeline.ref,
          EvidenceStrip.ref,
          Mermaid.ref,
          MathBlock.ref,
          MapWidget.ref,
          QuoteCheck.ref,
        ]),
      ),
    }),
    component: renderers.UIBlock ?? null,
  });

  return createLibrary({
    id: 'sasmita-tier1',
    root: 'UIBlock',
    components: [
      UIBlock,
      KPI,
      Chart,
      Table,
      Callout,
      Timeline,
      EvidenceStrip,
      Mermaid,
      MathBlock,
      MapWidget,
      QuoteCheck,
    ],
  });
}

export function generateSasmitaOpenUIPrompt() {
  const lib = buildSasmitaOpenUILibrary();
  return lib.prompt({
    inlineMode: true,
    toolCalls: false,
    bindings: false,
    builtinFunctions: false,
    preamble: OPENUI_INLINE_PREAMBLE,
    examples: [
      [
        'Here is the Q4 regional summary:',
        '',
        '```openui-lang',
        'root = UIBlock("Margin Wilayah Q4", "Ringkasan margin tiap area", [k1, c1])',
        'k1 = KPI("Jawa & Bali", "24.6%")',
        'c1 = Chart("Margin per wilayah (%)", "bar", [{"label": "Jawa", "value": 24.6}, {"label": "Sumatera", "value": 14.8}])',
        '```',
      ].join('\n'),
    ],
    additionalRules: [
      'Only emit openui-lang when structured data, diagrams, timelines, maps, or citations improve comprehension; otherwise answer in concise plain Markdown.',
      'Only include URLs observed in provided search results or citations inside QuoteCheck.',
    ],
  });
}
