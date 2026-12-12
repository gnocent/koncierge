<script lang="ts">
  // The tile of a family on the map of the families (v34 D1 a22): its topics as pads (one per topic, the level told by the colour and
  // by its title), the curve (produced dashed, read solid), the groups that read as silhouettes, the lag and the state in a word. The
  // parent gives the data and the series: nothing is asked here. The level is told by the edge and a word, never by the colour alone.
  import type { Family } from '../../lib/api/flow';
  import { producedWords } from '../../lib/flow';
  import { bytes, duration, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import SparkPair from '../SparkPair.svelte';
  import type { TileLevel, TileSeries } from './TopicTile.svelte';

  type Pad = { niveau: TileLevel; name?: string };
  let {
    family,
    href,
    series,
    topics,
    groups,
    width = 220,
    tip: bubble,
  }: {
    family: Family;
    href: string;
    series?: TileSeries;
    /** One per topic of the family, with its name for the bubble. */
    topics?: Pad[];
    /** One per reader group. */
    groups?: Pad[];
    /** The width of the curve, in px. */
    width?: number;
    /** The text of the bubble; the name when none is given. */
    tip?: string;
  } = $props();

  const PADS = 40;
  const SILS = 6;
  const niveau = $derived<TileLevel | 'none'>(family.state === 'bad' || family.offline > 0 ? 'bad' : family.state === 'warn' || family.trouble > 0 || family.under_replicated > 0 ? 'warn' : family.state ? 'ok' : 'none');
  const word = $derived(niveau === 'bad' ? t('donnees.map.faulty') : niveau === 'warn' ? t('donnees.family.warn') : niveau === 'none' ? t('donnees.family.none') : '');
  // What the tile of v33 told: the size, and the partitions offline or under-replicated.
  const counts = $derived([family.offline > 0 ? t('donnees.family.offline', { n: num(family.offline) }) : '', family.under_replicated > 0 ? t('donnees.family.under', { n: num(family.under_replicated) }) : ''].filter(Boolean).join(' · '));
  const behind = $derived(family.delay !== undefined && family.delay > 0 ? duration(family.delay * 1000) : family.lag > 0 ? num(family.lag) : '');
  const shownPads = $derived((topics ?? []).slice(0, PADS));
  const morePads = $derived(Math.max(0, (topics?.length ?? 0) - PADS));
  const shownGroups = $derived((groups ?? []).slice(0, SILS));
  const moreGroups = $derived(Math.max(0, (groups?.length ?? 0) - SILS));
</script>

<a class="famille {niveau}" {href} data-testid="family-tile" data-tile={family.name} data-niveau={niveau} use:tip={bubble ?? family.name}>
  <b class="nom">{family.name}</b>
  <span class="petit">{tn('donnees.map.topics', family.topics)} · {tn('donnees.tile.partitions', family.partitions)}</span>
  {#if family.bytes > 0}<span class="petit" data-testid="family-tile-size">{bytes(family.bytes)}</span>{/if}
  <span class="phrase">{producedWords(family.rate)}</span>
  {#if series}
    <span class="courbe" data-testid="family-tile-curve">
      <SparkPair read={series.read} intake={series.intake} from={series.from} step={series.step} w={width} h={28} testid="family-tile-spark" />
    </span>
  {/if}
  {#if shownPads.length}
    <span class="paves" data-testid="family-tile-pads" title={tn('donnees.map.topics', topics?.length ?? 0)}>
      {#each shownPads as p, i (i)}<i class="pave {p.niveau}" title={p.name}></i>{/each}
      {#if morePads}<span class="plus">+{morePads}</span>{/if}
    </span>
  {/if}
  {#if shownGroups.length}
    <span class="silhouettes" data-testid="family-tile-groups" title={tn('donnees.tile.groups', groups?.length ?? 0)}>
      {#each shownGroups as g, i (i)}
        <svg class="sil {g.niveau}" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><circle cx="6" cy="4" r="2.4" /><path d="M1.5 11a4.5 4.5 0 0 1 9 0z" /></svg>
      {/each}
      {#if moreGroups}<span class="plus">+{moreGroups}</span>{/if}
    </span>
  {/if}
  {#if behind}<span class="petit" data-testid="family-tile-lag">{t('donnees.map.lag', { n: behind })}</span>{/if}
  {#if counts}<span class="petit" data-testid="family-tile-counts">{counts}</span>{/if}
  {#if word}<span class="note {niveau}" data-testid="family-tile-note">{niveau === 'bad' ? '▲' : niveau === 'none' ? '○' : '●'} {word}</span>{/if}
</a>

<style>
  .famille {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    box-sizing: border-box;
    min-width: 0;
    padding: var(--s2) var(--s3);
    overflow: hidden;
    border: 2px solid var(--surface);
    border-left: 4px solid var(--ok);
    background: color-mix(in srgb, var(--ok) 13%, var(--surface));
    color: var(--text);
    text-decoration: none;
  }
  .famille:hover {
    background: color-mix(in srgb, var(--ok) 24%, var(--surface));
  }
  .famille:focus-visible {
    outline: 2px solid var(--accent);
  }
  .famille.warn {
    border-left-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 14%, var(--surface));
  }
  .famille.bad {
    border-left-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 13%, var(--surface));
  }
  .famille.none {
    border-left-color: var(--muted);
    background: color-mix(in srgb, var(--muted) 12%, var(--surface));
  }
  .note.none {
    color: var(--muted);
  }
  .phrase,
  .petit {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  /* The name is whole: on two lines when the tile is narrow, never cut. */
  .nom {
    overflow-wrap: anywhere;
  }
  .nom {
    font-size: var(--t2);
    font-weight: 600;
  }
  .phrase,
  .petit {
    font-size: var(--t1);
  }
  .petit {
    color: var(--muted);
  }
  .courbe {
    display: block;
    min-width: 0;
  }
  .paves,
  .silhouettes {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
  }
  .pave {
    display: block;
    width: 8px;
    height: 8px;
    border-radius: var(--r1);
    background: var(--ok);
  }
  .pave.warn {
    background: var(--warn);
  }
  .pave.bad {
    background: var(--bad);
  }
  .pave.mute {
    background: var(--muted);
  }
  .sil {
    fill: var(--ok);
  }
  .sil.warn {
    fill: var(--warn);
  }
  .sil.bad {
    fill: var(--bad);
  }
  .sil.mute {
    fill: var(--muted);
  }
  .plus {
    font-size: var(--t1);
    color: var(--muted);
  }
  .note {
    font-size: var(--t1);
  }
  .note.warn {
    color: var(--warn);
  }
  .note.bad {
    color: var(--bad);
  }
</style>
