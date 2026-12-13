<script lang="ts">
  import { parseMermaid } from './mermaid';

  interface Props {
    label?: string;
    source?: string;
  }
  let { label = '', source = '' }: Props = $props();

  // Validated diagram text only: parsed into declarative SVG geometry.
  // No HTML is interpreted and no diagram library is loaded.
  const diagram = $derived(parseMermaid(source));
</script>

<div class="diagram" data-testid="ui-mermaid">
  {#if label}<div class="caption">{label}</div>{/if}
  {#if diagram.nodes.length > 0}
    <svg
      class="canvas"
      viewBox="0 0 {diagram.width} {diagram.height}"
      role="img"
      aria-label={label || diagram.nodes.map((n) => n.label).join(', ')}
    >
      {#each diagram.edges as edge, index (index)}
        <path class="edge" d={edge.path} />
        {#if edge.arrowPoints}
          <polygon class="arrowhead" points={edge.arrowPoints} />
        {/if}
        {#if edge.label}
          <text class="edge-label" x={edge.labelX} y={edge.labelY}>{edge.label}</text>
        {/if}
      {/each}
      {#each diagram.nodes as node (node.id)}
        <g data-testid="ui-mermaid-node">
          {#if node.shape === 'diamond'}
            <polygon
              class="node-shape diamond"
              points="{node.x},{node.y - node.height / 2} {node.x +
                node.width / 2},{node.y} {node.x},{node.y + node.height / 2} {node.x -
                node.width / 2},{node.y}"
            />
          {:else if node.shape === 'circle'}
            <ellipse
              class="node-shape"
              cx={node.x}
              cy={node.y}
              rx={node.width / 2}
              ry={node.height / 2}
            />
          {:else if node.shape === 'rounded'}
            <rect
              class="node-shape"
              x={node.x - node.width / 2}
              y={node.y - node.height / 2}
              width={node.width}
              height={node.height}
              rx={node.height / 2}
            />
          {:else}
            <rect
              class="node-shape"
              x={node.x - node.width / 2}
              y={node.y - node.height / 2}
              width={node.width}
              height={node.height}
              rx="6"
            />
          {/if}
          <text class="node-label" x={node.x} y={node.y}
            >{#each node.labelLines as line, i (i)}<tspan
                x={node.x}
                dy={i === 0 ? -((node.labelLines.length - 1) * 8) : 16}>{line}</tspan
              >{/each}</text
          >
        </g>
      {/each}
    </svg>
  {/if}
</div>

<style>
  .diagram {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
  }
  .canvas {
    display: block;
    width: 100%;
    height: auto;
    max-width: 100%;
    overflow: visible;
  }
  .edge {
    fill: none;
    stroke: var(--line-strong);
    stroke-width: 1.4;
  }
  .arrowhead {
    fill: var(--accent);
  }
  .edge-label {
    fill: var(--mute);
    stroke: var(--surface);
    stroke-width: 3;
    paint-order: stroke;
    font-size: 11px;
    text-anchor: middle;
    dominant-baseline: central;
  }
  .node-shape {
    fill: var(--surface);
    stroke: var(--line-strong);
    stroke-width: 1.4;
  }
  .node-shape.diamond {
    stroke: var(--gold);
  }
  .node-label {
    fill: var(--text);
    font-size: 12.5px;
    text-anchor: middle;
    dominant-baseline: central;
    pointer-events: none;
  }
</style>
