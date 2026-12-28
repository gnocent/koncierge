<script lang="ts" module>
  import type { Weight } from '../lib/weight';

  /** A node of a small flow: its column, its name, its rate, its state, its screen. */
  export interface MiniNode {
    id: string;
    col: number;
    label: string;
    /** A second line, short. */
    facts?: string;
    /** Said under it in its card: its bytes per second. */
    also?: string;
    rate: number;
    state?: string;
    href?: string;
  }

  export interface MiniLink {
    source: string;
    target: string;
    rate: number;
    /** A rate says its gesture: produced into the topic, or read from it. */
    gesture: 'produced' | 'read';
    /** What is said of it instead, when it is not measured or is a floor. */
    words?: string;
    /** Its bytes per second, estimates. */
    bytes?: Weight;
    state?: string;
  }

</script>

<script lang="ts">
  // A small flow in columns of one's choosing, beside a list: the ribbons are
  // the rates, the colour says only what is wrong, as on the flow of the
  // cluster; a node opens its screen. What has no rate keeps a thickness.
  import { BUBBLE, onEscape } from '../lib/keys';
  import { sankey, sankeyLinkHorizontal } from 'd3-sankey';
  import { producedWords, readWords } from '../lib/flow';
  import { weighed } from '../lib/volume';
  import FlowNodeTip, { type TipRow } from './FlowNodeTip.svelte';

  let {
    titles,
    nodes,
    links,
    testid = 'miniflow',
    note,
  }: {
    titles: string[];
    nodes: MiniNode[];
    links: MiniLink[];
    testid?: string;
    /** Said under the flow: what its widths stand for, what is folded. */
    note?: string;
  } = $props();

  /** A node lower than this draws only its name: the facts stand in its card (v34 A7). */
  const FACTS_MIN = 30;
  const NODE_W = 10;
  /** The least gap between two nodes; it grows with the lines the names need (see `placed`). */
  const PAD_MIN = 20;
  /** A letter of a name, in px, taken high so that a name never needs more lines than reserved. */
  const LETTER = 7;
  /** The height of a line of a label (font of the small text, line-height 1.2). */
  const LINE = 15;
  let width = $state(0);

  interface SNode {
    id: string;
    node: MiniNode;
  }
  interface SLink {
    source: string;
    target: string;
    value: number;
    link: MiniLink;
  }
  // The band of the titles takes the height they really have (a title goes to the next line when its column is narrow), measured, not estimated.
  let titlesBox = $state<HTMLElement>();
  let titlesH = $state(0);
  $effect(() => {
    void placed;
    void width;
    if (titlesBox) titlesH = Math.ceil(Math.max(0, ...Array.from(titlesBox.children, (c) => (c as HTMLElement).offsetHeight))) + 3;
  });
  /** The lines a name takes in the room of its label (3 at most). */
  const linesOf = (label: string, room: number) => Math.min(3, Math.max(1, Math.ceil((label.length * LETTER) / Math.max(40, room - 8))));
  const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

  const placed = $derived.by(() => {
    if (width < 200 || !links.length) return null;
    const used = new Set(links.flatMap((l) => [l.source, l.target]));
    const shown = nodes.filter((n) => used.has(n.id));
    const columns = titles.length;
    const rows = Math.max(...Array.from({ length: columns }, (_, c) => shown.filter((n) => n.col === c).length));
    // The first column takes the width of its labels and of its title (7 px a letter), within 110 and 210 px; the last keeps the same room.
    const first = Math.max(titles[0]?.length ?? 0, ...nodes.filter((n) => n.col === 0).map((n) => n.label.length)) * 7 + 40;
    const margin = Math.round(clamp(first, 110, 210));
    const inner = Math.max(160, width - 2 * margin);
    const step = (inner - NODE_W) / Math.max(columns - 1, 1);
    // The label has its own width, that of the text column beside its bar (not that of the bar): the room of a column, the first and the last having the margin.
    const roomOf = (col: number) => Math.min(200, Math.max(60, col === 0 || col === columns - 1 ? margin - 22 : step - 32));
    // The gap between two nodes holds the lines their names really take, so two labels never cover each other.
    const lines = Math.max(1, ...shown.map((n) => linesOf(n.label, roomOf(n.col))));
    const PAD = Math.max(PAD_MIN, lines * LINE + 4);
    const height = clamp(rows * (PAD + 14), 110, 900);
    const total = Math.max(...Array.from({ length: columns }, (_, c) => links.filter((l) => nodes.find((n) => n.id === l.source)?.col === c).reduce((s, l) => s + l.rate, 0)), 0);
    const floor = total > 0 ? total * 0.04 : 1;
    const graph = sankey<SNode, SLink>()
      .nodeId((d) => d.id)
      .nodeAlign((d) => d.node.col)
      .nodeWidth(NODE_W)
      .nodePadding(PAD)
      .extent([
        [0, 4],
        [inner, height - 4],
      ])
      .iterations(8)({
      nodes: shown.map((node) => ({ id: node.id, node })),
      links: links.map((link) => ({ source: link.source, target: link.target, value: Math.max(link.rate, floor), link })),
    });
    const path = sankeyLinkHorizontal<SNode, SLink>();
    return {
      height,
      margin,
      roomOf,
      inner,
      step,
      columns,
      nodes: graph.nodes.map((n) => ({ node: n.node, x: n.x0 ?? 0, y: n.y0 ?? 0, h: Math.max(2, (n.y1 ?? 0) - (n.y0 ?? 0)) })),
      links: graph.links.map((l, i) => ({ link: l.link, key: `${l.link.source}>${l.link.target}#${i}`, d: path(l) ?? '', width: Math.max(2, l.width ?? 2) })),
    };
  });

  // The card of the node hovered or focused (v34 A7): its whole name and its facts, with no click. Escape closes it until another node is reached.
  let hover = $state<string | null>(null);
  let closed = $state<string | null>(null);
  $effect(() => {
    void hover;
    closed = null;
  });
  const card = $derived.by(() => {
    if (!placed || !hover || closed === hover) return null;
    const n = placed.nodes.find((p) => p.node.id === hover);
    if (!n) return null;
    const x = placed.margin + n.x + NODE_W + 6;
    const onLeft = x + 240 > width;
    const rows: TipRow[] = [n.node.facts, n.node.also].filter((v): v is string => !!v).map((value) => ({ value }));
    return { id: n.node.id, name: n.node.label, rows, x: onLeft ? placed.margin + n.x - 6 : x, y: Math.max(0, n.y - 8), side: onLeft ? ('left' as const) : ('right' as const) };
  });

  $effect(() =>
    onEscape(BUBBLE, () => {
      if (!card) return false;
      closed = hover;
      return true;
    }),
  );
</script>


<div class="miniflow" bind:clientWidth={width} data-testid={testid}>
  {#if placed}
    <div class="titles" bind:this={titlesBox} style:height={titlesH ? `${titlesH}px` : '1.3rem'}>
      {#each titles as title, c (c)}
        <span
          class="title"
          class:end={c === placed.columns - 1}
          style:left={c === 0 ? '0' : `${placed.margin + c * placed.step - (c === placed.columns - 1 ? 0 : placed.step / 2)}px`}
          style:width={c === 0 || c === placed.columns - 1 ? `${placed.margin}px` : `${placed.step}px`}>{title}</span
        >
      {/each}
    </div>
    <div class="chart" style:height={`${placed.height}px`}>
      <svg style:left={`${placed.margin}px`} width={placed.inner} height={placed.height} aria-hidden="true">
        {#each placed.links as l (l.key)}
          <path class="link {l.link.state || 'none'}" d={l.d} style:stroke-width={`${l.width}px`} data-testid={`${testid}-link`} data-source={l.link.source} data-target={l.link.target}
            ><title>{weighed(l.link.words ?? (l.link.gesture === 'produced' ? producedWords(l.link.rate) : readWords(l.link.rate)), l.link.bytes)}</title></path
          >
        {/each}
      </svg>
      {#each placed.nodes as n (n.node.id)}
        {@const first = n.node.col === 0}
        {@const last = n.node.col === placed.columns - 1}
        {@const withFacts = !!n.node.facts && n.h >= FACTS_MIN}
        <a
          class="node {n.node.state || 'none'}"
          class:first
          class:last
          href={n.node.href}
          style:left={`${placed.margin + n.x}px`}
          style:top={`${n.y}px`}
          style:width={`${NODE_W}px`}
          style:height={`${n.h}px`}
          onpointerenter={() => (hover = n.node.id)}
          onpointerleave={() => (hover = null)}
          onfocus={() => (hover = n.node.id)}
          onblur={() => (hover = null)}
          data-testid={`${testid}-node-${n.node.id}`}
          data-col={n.node.col}
          data-state={n.node.state || 'none'}
        >
          <i class="bar" style:width={`${NODE_W}px`}></i>
          <span class="label" style:max-width={`${placed.roomOf(n.node.col)}px`}>
            <span class="name">{n.node.label}</span>
            {#if withFacts}<span class="facts">{n.node.facts}</span>{/if}
          </span>
        </a>
      {/each}
      {#if card}
        <FlowNodeTip id={card.id} name={card.name} rows={card.rows} x={card.x} y={card.y} side={card.side} />
      {/if}
    </div>
    {#if note}<p class="note">{note}</p>{/if}
  {/if}
</div>

<style>
  .miniflow {
    position: relative;
    width: 100%;
  }
  .titles {
    position: relative;
    font-size: var(--t1);
    line-height: 1.1;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .title {
    position: absolute;
    top: 0;
    text-align: center;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    line-clamp: 3;
    -webkit-line-clamp: 3;
    overflow: hidden;
    overflow-wrap: anywhere;
  }
  .title:first-child {
    text-align: right;
    padding-right: var(--s2);
  }
  .title.end {
    text-align: left;
    padding-left: var(--s2);
  }
  /* Room above and below: the names of the first and last nodes stand beside their middle. */
  .chart {
    position: relative;
    margin: var(--s2) 0 var(--s4);
  }
  svg {
    position: absolute;
    top: 0;
    overflow: visible;
  }
  .link {
    fill: none;
    stroke: var(--role-follower);
    stroke-opacity: 0.32;
  }
  .link.warn {
    stroke: var(--warn);
    stroke-opacity: 0.5;
  }
  .link.bad {
    stroke: var(--bad);
    stroke-opacity: 0.46;
  }
  .link:hover {
    stroke-opacity: 0.6;
  }
  .node {
    position: absolute;
    display: block;
    color: var(--text);
    text-decoration: none;
  }
  .node:hover {
    text-decoration: none;
  }
  .bar {
    position: absolute;
    inset: 0 auto 0 0;
    background: var(--role-follower);
    border-radius: var(--r1);
  }
  .node.warn .bar {
    background: var(--warn);
  }
  .node.bad .bar {
    background: var(--bad);
  }
  .node:hover .bar {
    background: var(--accent);
  }
  /* Names beside their bar: on the left of the first column, on the right of the others. */
  .label {
    position: absolute;
    top: 50%;
    left: 16px;
    transform: translateY(-50%);
    display: flex;
    flex-direction: column;
    width: max-content;
    max-width: 200px;
    font-size: var(--t1);
    line-height: 1.2;
    padding: 0 var(--s1);
    overflow: hidden;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--panel, var(--surface)) 82%, transparent);
  }
  .first .label {
    left: auto;
    right: 16px;
    text-align: right;
    align-items: flex-end;
  }
  /* The name goes to the next line, 3 at most, cut only as a last resort; the card gives it whole. */
  .name {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    line-clamp: 3;
    -webkit-line-clamp: 3;
    overflow: hidden;
    overflow-wrap: anywhere;
    font-weight: 500;
  }
  .node:hover .name {
    color: var(--accent);
  }
  .facts {
    color: var(--muted);
    font-size: var(--t1);
  }
  .note {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
