<script lang="ts">
  import { menuOuvert } from '../lib/menu';
  // The topics a group reads, or its members, as a treemap (page of a group, tabs « Topics lus » and « Membres »): the area of a tile is what the group reads of it
  // (msg/s), its colour the lag in time (scale A of the heatmaps: green at 0, yellow at 1 min, orange at 5 min, red from 15 min), the
  // lag over the rate it is converted at (lib/lagtime.ts: the usual read rate of the group shared among its topics in proportion to what
  // it reads of each, the mean read rate of the period when there is no usual). A topic with a lag and no rate has no delay: a grey tile, with its reason.
  // Past MAX_TILES the others are gathered in one tile. A click opens a small card with the two shortcuts, to the topic and to the crossing.
  import type { GroupUsual } from '../lib/api';
  import { duration, num } from '../lib/format';
  import { delayScale } from '../lib/heat';
  import { t, tn } from '../lib/i18n';
  import { lagSeconds, readRef } from '../lib/lagtime';
  import { DELAY_STEPS } from '../lib/period';
  import { tip } from '../lib/tip';
  import { squarify } from '../lib/treemap';
  import Icon from './Icon.svelte';
  import '../lib/heat-palette.css';

  let {
    items: given,
    usual,
    links,
    title,
    help,
    member = false,
    fill = 1,
    current,
  }: {
    /** What the group reads of each: its lag in messages and its read rate now (msg/s, 0 when none is known: the area of the tile); `period` is its mean read rate over the period of the band, which a lag is converted at when there is no usual; `note` is a line under the figures. */
    items: { key: string; name: string; lag: number; rate: number; note?: string; period?: number; share?: number; slope?: string }[];
    /** The usual of the group, served live only. */
    usual?: GroupUsual;
    /** The shortcuts of the card that a click on a tile opens; without them a tile is not a button. */
    links?: (key: string) => { href: string; text: string; icon: string; testid: string }[];
    title: string;
    help: string;
    /** The tiles are members, not topics: the words differ. */
    member?: boolean;
    /** 0 to 1: the share of its usual height the map takes (a map of one topic needs no more than 100 px); 1 by default. */
    fill?: number;
    /** The key of the tile ringed: the topic open under the group. */
    current?: string;
  } = $props();

  /** Topics drawn at most, as tiles of their own: the rest is gathered in one tile. */
  const MAX_TILES = 60;
  // A tile keeps this many square pixels at least, whatever it is worth: a topic read a thousand times less than the biggest stays a tile.
  const LEAST_AREA = 28 * 28;

  interface Item {
    key: string;
    /** Absent for the tile of the topics gathered. */
    name?: string;
    note?: string;
    /** The slope of its lag, said in the bubble: « ↗ +28 % depuis 2 h 10 · lit 72 % de ce qui est produit ». */
    slope?: string;
    lag: number;
    rate: number;
    /** The lag in seconds, null when it has no rate to be told in time. */
    secs: number | null;
    cls: string | null;
    /** The rate the lag was divided by, and where it comes from. */
    ref: { rate: number; source: 'usual' | 'mean' } | null;
    /** Topics gathered in this tile. */
    n?: number;
  }

  const total = $derived(given.reduce((n, x) => n + x.rate, 0));
  const items = $derived<Item[]>(
    given.map((x) => {
      // The share of what the group reads: given by the page, over every topic whatever its filter; else over the items.
      const share = x.share ?? (total > 0 ? x.rate / total : undefined);
      const ref = readRef({ usual: share === undefined ? undefined : usual, share, period: x.period });
      // A lag of 0 is a delay of 0 at any rate.
      const secs = x.lag === 0 ? 0 : lagSeconds(x.lag, ref?.rate);
      const cls = secs === null ? null : x.lag === 0 ? 'a0' : delayScale(ref!.rate).cls(x.lag);
      return { key: x.key, name: x.name, note: x.note, slope: x.slope, lag: x.lag, rate: x.rate, secs, cls, ref };
    }),
  );
  // The late first, the most late first; then the biggest.
  const ranked = $derived(
    [...items].sort((a, b) => {
      const [la, lb] = [(a.secs ?? 0) >= DELAY_STEPS[1], (b.secs ?? 0) >= DELAY_STEPS[1]];
      return la !== lb ? (la ? -1 : 1) : la ? (b.secs ?? 0) - (a.secs ?? 0) : b.rate - a.rate || b.lag - a.lag || a.key.localeCompare(b.key);
    }),
  );
  const drawn = $derived.by<Item[]>(() => {
    if (ranked.length <= MAX_TILES) return ranked;
    const rest = ranked.slice(MAX_TILES);
    const others: Item = { key: '#others', lag: rest.reduce((n, x) => n + x.lag, 0), rate: rest.reduce((n, x) => n + x.rate, 0), secs: null, cls: null, ref: null, n: rest.length };
    return [...ranked.slice(0, MAX_TILES), others];
  });

  let box = $state<HTMLDivElement>();
  let width = $state(0);
  $effect(() => {
    if (!box) return;
    const ro = new ResizeObserver(([e]) => (width = Math.floor(e.contentRect.width)));
    ro.observe(box);
    return () => ro.disconnect();
  });
  const height = $derived(Math.max(Math.min(100, Math.round(Math.min(520, Math.max(200, width * 0.36)))), Math.round(Math.min(520, Math.max(200, width * 0.36)) * fill)));
  // The areas follow the rates; when nothing is read they are all alike.
  const sum = $derived(drawn.reduce((n, x) => n + x.rate, 0));
  const least = $derived((sum * LEAST_AREA) / Math.max(1, width * height));
  const tiles = $derived(squarify(drawn, (x) => (sum > 0 ? Math.max(x.rate, least) : 1), width, height));

  let open = $state<string | null>(null);
  const card = $derived(tiles.find((x) => x.item.key === open));
  const cardLinks = $derived(card && !card.item.n && links ? links(card.item.key) : []);

  const rateText = (r: number) => `${num(Math.round(r * 10) / 10)} msg/s`;
  const delayText = (x: Item) => (x.secs === null ? '—' : x.secs < 1 ? t('group.tree.under1s') : duration(x.secs * 1000));
  function said(x: Item): string {
    if (x.n) return [tn('group.tree.others', x.n), t('group.tree.lag', { lag: num(x.lag) }), t('group.tree.rate', { r: rateText(x.rate) })].join('\n');
    const lines = [x.name!, ...(x.note ? [x.note] : []), x.secs === null ? t('group.tree.lag', { lag: num(x.lag) }) : t('group.tree.lagTime', { lag: num(x.lag), d: delayText(x) }), t('group.tree.rate', { r: rateText(x.rate) })];
    if (x.slope) lines.push(t('lagtrend.tree.slope', { s: x.slope }));
    if (x.lag > 0) lines.push(x.ref ? t(x.ref.source === 'usual' ? 'group.tree.refUsual' : 'group.tree.refMean', { r: rateText(x.ref.rate) }) : t(member ? 'group.tree.noRate.member' : 'group.tree.noRate'));
    return lines.join('\n');
  }

  const legend = delayScale(1);
  const bar = legend.gradient.replace('to top', 'to right');
</script>

{#snippet inner(x: Item)}
  <span class="name">{#each x.name!.split('.') as part, i (i)}{i ? '.' : ''}<wbr />{part}{/each}</span>
  <span class="delay">{delayText(x)}</span>
  <span class="facts">{t('rate.read', { n: num(Math.round(x.rate * 10) / 10) })}</span>
  {#if x.note}<span class="facts note">{x.note}</span>{/if}
{/snippet}

<svelte:window onkeydown={(e) => e.key === 'Escape' && !menuOuvert() && (open = null)} />

<section class="panel zone tree" aria-label={title} data-testid="group-treemap" data-kind={member ? 'member' : 'topic'} data-tiles={tiles.length}>
  <header>
    <h2 data-testid="group-treemap-title">{title}</h2>
    <span class="muted small">{help}</span>
  </header>
  <div class="map" bind:this={box} style:height={`${height}px`} data-testid="group-tree-map">
    {#each tiles as tile (tile.item.key)}
      {@const x = tile.item}
      <div class="cell" style:width={`${Math.max(0, tile.w - 3)}px`} style:height={`${Math.max(0, tile.h - 3)}px`} style:transform={`translate(${tile.x}px, ${tile.y}px)`}>
        {#if x.n}
          <div class="tile others" use:tip={said(x)} data-testid="group-tree-others" data-n={x.n}>
            <span class="name">{tn('group.tree.others', x.n)}</span>
            <span class="facts">{t('rate.read', { n: num(Math.round(x.rate * 10) / 10) })}</span>
          </div>
        {:else}
          {#if links}
            <button
              class="tile"
              class:grey={x.cls === null}
              class:current={x.key === current}
              style:--c={x.cls ? `var(--hm-${x.cls})` : 'var(--muted)'}
              aria-pressed={open === x.key}
              onclick={() => (open = open === x.key ? null : x.key)}
              use:tip={said(x)}
              data-testid={`group-tree-tile-${x.key}`}
              data-key={x.key}
              data-secs={x.secs ?? undefined}
              data-ref-rate={x.ref?.rate}
              data-source={x.ref?.source}
              data-level={x.cls ?? 'none'}>
              {@render inner(x)}
            </button>
          {:else}
            <div class="tile" class:grey={x.cls === null} class:current={x.key === current} style:--c={x.cls ? `var(--hm-${x.cls})` : 'var(--muted)'} use:tip={said(x)} data-testid={`group-tree-tile-${x.key}`} data-key={x.key} data-secs={x.secs ?? undefined} data-ref-rate={x.ref?.rate} data-source={x.ref?.source} data-level={x.cls ?? 'none'}>
              {@render inner(x)}
            </div>
          {/if}
        {/if}
      </div>
    {/each}
    {#if card && cardLinks.length}
      <div
        class="card"
        role="dialog"
        aria-label={card.item.name}
        style:left={`${Math.min(card.x, Math.max(0, width - 200))}px`}
        style:top={`${Math.min(card.y + card.h, Math.max(0, height - 60))}px`}
        data-testid="group-tree-card">
        <b>{card.item.name}</b>
        {#each cardLinks as l (l.testid)}
          <a href={l.href} data-testid={l.testid}><Icon name={l.icon} size={13} /> {l.text}</a>
        {/each}
      </div>
    {/if}
  </div>
  <div class="legend" data-testid="group-tree-legend">
    <span class="bar" style:background={bar}></span>
    {#each legend.ticks as k (k.at)}<span class="tick" style:left={`${k.at * 100}%`}>{k.text}</span>{/each}
  </div>
</section>

<style>
  .tree header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .map {
    position: relative;
    width: 100%;
    margin-top: var(--s1);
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
  .tile {
    position: absolute;
    inset: 0;
    container: tile / size;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0;
    overflow: hidden;
    padding: var(--s1) var(--s2) var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--tile-border);
    color: var(--text);
    text-align: left;
    font-family: inherit;
    font-size: inherit;
    font-weight: inherit;
    line-height: inherit;
    cursor: pointer;
    /* The colour is an edge, solid, and a tint: the name stays the first thing read. */
    background: color-mix(in srgb, var(--c) 34%, var(--tile));
    transition: background-color 320ms var(--ease);
  }
  .tile::before {
    content: '';
    position: absolute;
    inset: 0 auto 0 0;
    width: 4px;
    background: var(--c);
  }
  .tile.grey {
    background: var(--well);
  }
  .tile:hover,
  .tile[aria-pressed='true'] {
    border-color: var(--text);
  }
  .tile.current {
    border-color: var(--text);
    box-shadow: 0 0 0 2px var(--text);
  }
  .tile.others {
    cursor: default;
    background: var(--well);
  }
  .tile.others::before {
    display: none;
  }
  .name {
    font-weight: 600;
    font-size: var(--t1);
    line-height: 1.2;
    overflow-wrap: anywhere;
  }
  .delay,
  .facts {
    font-size: var(--t1);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .delay {
    font-weight: 500;
    color: var(--text);
  }
  .tile:is(div) {
    cursor: default;
  }
  @container tile (max-height: 70px) {
    .note {
      display: none;
    }
  }
  @container tile (max-height: 52px) {
    .facts {
      display: none;
    }
  }
  @container tile (max-height: 36px) {
    .delay {
      display: none;
    }
  }
  @container cell (max-width: 4px) or (max-height: 4px) {
    .tile {
      border-width: 0;
    }
  }
  .card {
    position: absolute;
    z-index: 3;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 11rem;
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    background: var(--layer);
    box-shadow: var(--shadow, 0 4px 14px rgb(0 0 0 / 0.18));
    font-size: var(--t1);
  }
  .card a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .legend {
    position: relative;
    height: 2rem;
    margin: var(--s2) 0 0;
    max-width: 24rem;
  }
  .bar {
    display: block;
    height: 0.55rem;
    border-radius: var(--r1);
  }
  .tick {
    position: absolute;
    top: 0.7rem;
    transform: translateX(-50%);
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .tick:first-of-type {
    transform: none;
  }
</style>
