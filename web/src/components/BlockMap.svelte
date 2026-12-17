<script lang="ts" module>
  /** One block: the area is its value, the colour its state. */
  export interface Block {
    name: string;
    value: number;
    href: string;
    state?: string;
    /** The figure of the chosen measure, then what fits below it. */
    lead: string;
    note?: string;
    more?: string[];
    flag?: { text: string; soft?: boolean };
    tip: string;
    /** A group that drains (in trouble, its lag falls): its text is greyed, nothing is coloured as an alert. */
    soft?: boolean;
    /** A link in the corner, to what needs a look. */
    count?: { text: string; href: string; tip: string };
  }
</script>

<script lang="ts">
  // Things side by side as a treemap: the area says how much, the colour how
  // it goes, the name stays the first thing read.
  import { squarify } from '../lib/treemap';
  import { tip } from '../lib/tip';

  let { blocks, testid, prefix }: { blocks: Block[]; testid: string; prefix: string } = $props();

  let box = $state<HTMLDivElement>();
  let width = $state(0);
  $effect(() => {
    if (!box) return;
    const ro = new ResizeObserver(([e]) => (width = Math.floor(e.contentRect.width)));
    ro.observe(box);
    return () => ro.disconnect();
  });
  // Few blocks do not need a whole screen.
  const height = $derived(Math.round(Math.min(620, width * 0.46, 220 + blocks.length * 24)));
  // The area follows the value down to about this many square pixels: below,
  // beside a block a thousand times bigger, a block would be a sliver of a
  // pixel, neither seen nor clicked.
  const LEAST_AREA = 32 * 32;
  // A block that holds most of the whole would leave the others as slivers: its area stops at this many times that of all the others
  // together (60 % of the map), the figure it says staying the true one.
  const DOMINANT = 1.5;
  const areas = $derived.by(() => {
    const values = blocks.map((b) => b.value);
    const top = values.indexOf(Math.max(...values));
    const others = values.reduce((n, v, i) => (i === top ? n : n + v), 0);
    if (blocks.length > 1 && values[top] > DOMINANT * others) values[top] = DOMINANT * others;
    return new Map(blocks.map((b, i) => [b.name, values[i]]));
  });
  const least = $derived(([...areas.values()].reduce((n, v) => n + v, 0) * LEAST_AREA) / Math.max(1, width * height));
  const tiles = $derived(squarify(blocks, (b) => Math.max(areas.get(b.name) ?? b.value, least), width, height));
</script>

<div class="map" bind:this={box} style:height={`${height}px`} data-testid={testid}>
  {#each tiles as tile (tile.item.name)}
    {@const b = tile.item}
    <div class="cell" style:width={`${Math.max(0, tile.w - 3)}px`} style:height={`${Math.max(0, tile.h - 3)}px`} style:transform={`translate(${tile.x}px, ${tile.y}px)`}>
      <a class="tile {b.state ?? 'none'}" class:soft={b.soft} href={b.href} data-testid={`${prefix}${b.name}`} data-state={b.state ?? 'none'} use:tip={b.tip}>
        <!-- A narrow tile breaks the name at its dots: the name stays readable. -->
        <span class="name">{#each b.name.split('.') as part, i (i)}{i ? '.' : ''}<wbr />{part}{/each}</span>
        <span class="facts">{b.lead}</span>
        {#if b.note}<span class="delay">{b.note}</span>{/if}
        {#each b.more ?? [] as line (line)}<span class="facts more">{line}</span>{/each}
        {#if b.flag}<span class="flag" class:soft={b.flag.soft}>{b.flag.text}</span>{/if}
      </a>
      {#if b.count}
        <a class="count {b.state ?? 'none'}" href={b.count.href} data-testid={`org-trouble-${b.name}`} use:tip={b.count.tip}>{b.count.text}</a>
      {/if}
    </div>
  {/each}
</div>

<style>
  .map {
    position: relative;
    width: 100%;
  }
  .cell {
    container: cell / size;
    position: absolute;
    top: 0;
    left: 0;
    transition:
      transform 420ms var(--ease),
      width 420ms var(--ease),
      height 420ms var(--ease);
  }
  .count {
    position: absolute;
    right: 0.3rem;
    bottom: 0.15rem;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    max-width: calc(100% - 0.6rem);
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--t1);
    font-weight: 600;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    color: var(--warn-ink);
  }
  .count.bad {
    color: var(--bad-ink);
  }
  .count:hover {
    background: var(--layer);
  }
  .tile {
    position: absolute;
    inset: 0;
    container: tile / size;
    display: flex;
    flex-direction: column;
    gap: 0;
    overflow: hidden;
    /* A thin block, the last ones of a skewed measure, would be pushed wider
       than its cell, and out of the frame, by a fixed padding: it gives way. */
    padding: var(--s1) var(--s1) var(--s1) var(--s2);
    border-radius: var(--r1);
    color: var(--text);
    border: 1px solid var(--tile-border);
    background: var(--well);
    transition: background-color 320ms var(--ease);
  }
  .tile:hover {
    text-decoration: none;
    border-color: var(--text);
  }
  /* The state is an edge, solid, and a light tint: the name stays the first thing read. */
  .tile::before {
    content: '';
    position: absolute;
    inset: 0 auto 0 0;
    width: 4px;
    background: var(--role-follower);
  }
  .tile.ok {
    background: color-mix(in srgb, var(--ok) 9%, var(--tile));
  }
  .tile.warn {
    background: color-mix(in srgb, var(--warn) 13%, var(--tile));
  }
  .tile.bad {
    background: color-mix(in srgb, var(--bad) 11%, var(--tile));
  }
  /* The colour « Tendance »: the lag falls (pale blue), a speed not measured (hatched, never an alert colour). */
  .tile.falling {
    background: color-mix(in srgb, var(--accent) 12%, var(--tile));
  }
  .tile.falling::before {
    background: var(--accent);
  }
  .tile.unmeasured {
    background: repeating-linear-gradient(135deg, var(--tile) 0 6px, color-mix(in srgb, var(--muted) 14%, var(--tile)) 6px 8px);
  }
  /* The share of leaders (what a broker carries): the colour of the role, lighter when shared, never an alert colour. */
  .tile.some {
    background: color-mix(in srgb, var(--role-leader) 7%, var(--tile));
  }
  .tile.all {
    background: color-mix(in srgb, var(--role-leader) 20%, var(--tile));
  }
  .tile.some::before,
  .tile.all::before {
    background: var(--role-leader);
  }
  .tile.soft .name,
  .tile.soft .facts,
  .tile.soft .delay {
    color: var(--muted);
  }
  .tile.ok::before {
    background: var(--ok);
  }
  .tile.warn::before {
    background: var(--warn);
  }
  .tile.bad::before {
    background: var(--bad);
  }
  .delay {
    font-size: var(--t1);
    font-weight: 500;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .ok .delay {
    color: var(--ok-ink);
  }
  .warn .delay {
    color: var(--warn-ink);
  }
  .bad .delay {
    color: var(--bad-ink);
  }
  .name {
    flex: none;
    font-weight: 600;
    font-size: var(--t1);
    line-height: 1.2;
    overflow-wrap: anywhere;
  }
  .facts {
    font-size: var(--t1);
    overflow-wrap: anywhere;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .flag {
    font-size: var(--t1);
    font-weight: 600;
    color: var(--bad-ink);
  }
  .flag.soft {
    color: var(--warn-ink);
  }
  @container cell (max-width: 4px) or (max-height: 4px) {
    .tile {
      border-width: 0;
    }
  }
  @container cell (max-width: 3.5rem) or (max-height: 1.5rem) {
    .count {
      display: none;
    }
  }
  /* A tile too narrow for a word keeps its colour and its bubble: a name broken letter by letter, down its side, reads as nothing. */
  @container tile (max-width: 2.6rem) {
    .name,
    .facts,
    .delay,
    .flag {
      display: none;
    }
  }
  @container tile (max-height: 92px) {
    .more {
      display: none;
    }
  }
  @container tile (max-height: 62px) {
    .delay {
      display: none;
    }
  }
  @container tile (max-height: 40px) {
    .facts {
      display: none;
    }
  }
</style>
