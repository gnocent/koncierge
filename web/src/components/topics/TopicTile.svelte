<script lang="ts" module>
  import type { Niveau } from '../../lib/frame.svelte';
  import type { Tier } from '../../lib/topics/map';

  /** The state of a partition or a group in a pad or a silhouette: the same four levels as the pill of a screen. */
  export type TileLevel = Niveau;
  /** The series of the curve of a tile: what is produced (dashed) and what is read (solid), cells of the `grid` route. */
  export interface TileSeries {
    from: number;
    step: number;
    intake: (number | null)[];
    read: (number | null)[];
  }
  /** The room of the tile in its zone, in the unit of the placement (`tile` and `inner` come from `placeMap`). */
  export interface TileBox {
    x: number;
    y: number;
    w: number;
    h: number;
    innerW: number;
    innerH: number;
  }
</script>

<script lang="ts">
  // A tile of the map of the topics: what it shows depends on the room it has (`tier`, from `tierOf`): the name and a stroke; a curve
  // (produced and read) with the phrase of the layer; the pads of the partitions and the silhouettes of the groups that read; the
  // retention gauge; the size, the team and the note. The parent gives the data: nothing is asked here. A long name is cut and said in a
  // bubble. The level is told by the edge, a word in the note and the hatch of a silent source, never by the colour alone.
  import { tn, t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { atLeast } from '../../lib/topics/map';
  import SparkPair from '../SparkPair.svelte';

  type Pad = { niveau: TileLevel };
  let {
    name,
    tier,
    href,
    niveau = 'ok',
    phrase,
    series,
    pads,
    groups,
    retention,
    size,
    partitions,
    team,
    note,
    heat,
    box,
    said,
  }: {
    name: string;
    tier: Tier;
    href: string;
    niveau?: TileLevel;
    /** The line of the layer (« 120 msg/s », « retard 4 200 »), from the curve tier. */
    phrase?: string;
    series?: TileSeries;
    /** One per partition. */
    pads?: Pad[];
    /** One per reader group. */
    groups?: Pad[];
    /** How full the retention limit is (0 to 100) and what that says (« reste 2,3 j »). */
    retention?: { fill: number; text: string };
    /** The size, formatted. */
    size?: string;
    partitions?: number;
    team?: string;
    note?: { text: string; niveau: TileLevel };
    /** 0 to 1: the weight of the traffic, for the tint of the layer « débit ». */
    heat?: number;
    /** Placed in its zone; without it the tile fills its container. */
    box?: TileBox;
    /** What the bubble says; the name by default. */
    said?: string;
  } = $props();

  const wide = $derived(box ? box.w >= 230 : false);
  const padMax = $derived(wide ? 24 : 12);
  const shownPads = $derived((pads ?? []).slice(0, padMax));
  const morePads = $derived(Math.max(0, (pads?.length ?? 0) - padMax));
  const shownGroups = $derived((groups ?? []).slice(0, 5));
  const moreGroups = $derived(Math.max(0, (groups?.length ?? 0) - 5));
  const sparkW = $derived(Math.max(48, Math.round((box?.w ?? 160) - 20)));
  const tint = $derived(heat === undefined ? undefined : `color-mix(in srgb, var(--accent) ${8 + Math.round(30 * Math.min(Math.max(heat, 0), 1))}%, var(--surface))`);
  const meta = $derived([size, partitions === undefined ? undefined : tn('donnees.tile.partitions', partitions), team ?? t('donnees.tile.noTeam')].filter(Boolean).join(' · '));
  const pct = (v: number, of: number) => `${((v / (of || 1)) * 100).toFixed(2)}%`;
</script>

<a
  class="tuile {niveau}"
  class:placee={!!box}
  class:bas={tier === 'name'}
  {href}
  data-testid="org-topic-{name}"
  data-tile={name}
  data-tier={tier}
  data-niveau={niveau}
  style:left={box ? pct(box.x, box.innerW) : undefined}
  style:top={box ? pct(box.y, box.innerH) : undefined}
  style:width={box ? pct(box.w, box.innerW) : undefined}
  style:height={box ? pct(box.h, box.innerH) : undefined}
  style:background={tint}
  use:tip={said ?? name}>
  <b class="nom">{name}</b>
  {#if tier === 'name'}
    {#if series}<span class="trait" data-testid="topic-tile-stroke"></span>{/if}
  {:else}
    {#if phrase}<span class="phrase">{phrase}</span>{/if}
    {#if series}
      <span class="courbe" data-testid="topic-tile-curve">
        <SparkPair read={series.read} intake={series.intake} from={series.from} step={series.step} w={sparkW} h={28} testid="topic-tile-spark" />
      </span>
    {/if}
    {#if atLeast(tier, 'pads')}
      <span class="rang">
        {#if shownPads.length}
          <span class="paves" data-testid="topic-tile-pads" title={tn('donnees.tile.partitions', pads?.length ?? 0)}>
            {#each shownPads as p, i (i)}<i class="pave {p.niveau}"></i>{/each}
            {#if morePads}<span class="plus">+{morePads}</span>{/if}
          </span>
        {/if}
        {#if shownGroups.length}
          <span class="silhouettes" data-testid="topic-tile-groups" title={tn('donnees.tile.groups', groups?.length ?? 0)}>
            {#each shownGroups as g, i (i)}
              <svg class="sil {g.niveau}" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><circle cx="6" cy="4" r="2.4" /><path d="M1.5 11a4.5 4.5 0 0 1 9 0z" /></svg>
            {/each}
            {#if moreGroups}<span class="plus">+{moreGroups}</span>{/if}
          </span>
        {/if}
      </span>
    {/if}
    {#if atLeast(tier, 'retention') && retention}
      <span class="jauge-ligne" title={retention.text}>
        <span class="jauge" data-testid="topic-tile-retention"><i class={retention.fill >= 80 ? 'bad' : retention.fill >= 50 ? 'warn' : 'ok'} style:width={`${Math.min(Math.max(retention.fill, 0), 100)}%`}></i></span>
        <span class="petit">{retention.text}</span>
      </span>
    {/if}
    {#if atLeast(tier, 'meta')}
      <span class="petit meta">{meta}</span>
      {#if note}<span class="note {note.niveau}" data-testid="topic-tile-note">{note.niveau === 'bad' ? '▲' : note.niveau === 'warn' ? '●' : '○'} {note.text}</span>{/if}
    {/if}
  {/if}
</a>

<style>
  .tuile {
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
  .tuile.placee {
    position: absolute;
  }
  .tuile:hover {
    background: color-mix(in srgb, var(--ok) 24%, var(--surface));
  }
  .tuile:focus-visible {
    outline: 2px solid var(--accent);
  }
  .tuile.bas {
    padding: var(--s1) var(--s2);
    gap: 0;
  }
  .tuile.warn {
    border-left-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 14%, var(--surface));
  }
  .tuile.bad {
    border-left-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 13%, var(--surface));
  }
  .tuile.mute {
    border-left-color: var(--muted);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--muted) 22%, transparent) 0 5px, transparent 5px var(--hatch-size)), var(--surface);
  }
  .nom {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t2);
    font-weight: 600;
  }
  .phrase,
  .petit {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t1);
    color: var(--muted);
  }
  .phrase {
    color: var(--text);
  }
  .trait {
    display: block;
    height: 2px;
    background: var(--accent);
    opacity: 0.5;
  }
  .courbe {
    display: block;
    flex: none;
  }
  .rang {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .paves,
  .silhouettes {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .paves {
    max-width: 112px;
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
  .jauge-ligne {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .jauge {
    flex: 1;
    height: 8px;
    border-radius: var(--r1);
    background: var(--surface-2);
    overflow: hidden;
  }
  .jauge i {
    display: block;
    height: 100%;
    background: var(--ok);
  }
  .jauge i.warn {
    background: var(--warn);
  }
  .jauge i.bad {
    background: var(--bad);
  }
  .meta {
    margin-top: auto;
  }
  .note {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t1);
    font-weight: 600;
  }
  .note.warn {
    color: var(--warn-ink);
  }
  .note.bad {
    color: var(--bad-ink);
  }
</style>
