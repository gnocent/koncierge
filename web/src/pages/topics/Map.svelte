<script lang="ts">
  import type { Next } from '../../lib/again.svelte';
  // The map of the topics: a line that says what the surface is, then a tile for each topic, those of one family side by side in its
  // frame; beyond 60 topics one box for each family, all its topics inside.
  import type { FootCurve } from './footReading';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { Cells } from '../../lib/fil';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { count, part } from '../../lib/groupSay';
  import { bytes, written } from '../../lib/format';
  import { t, tk, tn, tnk } from '../../lib/i18n';
  import type { SaysAxis } from './says';
  import { keptWindow, mostOf, says, type SaidFact } from './says';
  import Crowd from './Crowd.svelte';
  import { topicMap } from './map';
  import Tile from './Tile.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';

  let {
    rows,
    axis,
    chosen,
    w,
    h,
    fieldW = 0,
    curves,
    usual,
    onpick,
    family,
    onfamily,
    nextOf,
  }: {
    rows: SaidFact[];
    axis: SaysAxis;
    chosen: string | undefined;
    w: number;
    h: number;
    /** The width of what the head of the card holds at the right of the first line. */
    fieldW?: number;
    /** Over 24 h, for each topic, what is produced, read or not yet read; absent beyond the number of topics that have one each. */
    curves?: Map<string, FootCurve>;
    usual?: Map<string, { now: number; value: number }>;
    onpick: (name: string) => void;
    /** The family chosen. */
    family: string | undefined;
    onfamily: (name: string) => void;
    /** Whether a second click on this family shows it alone. */
    /** What a second click does on the chosen topic or family: the magnifying glass. */
    nextOf: (kind: 'topic' | 'family', name: string) => Next | undefined;
  } = $props();

  // The field of the search sits at the right of the first line, where the card is wide enough.
  const aside = $derived(w >= 700 ? Math.max(250, fieldW + 30) : 0);
  const TOP = $derived(aside ? 44 : 30);
  // The bytes are not kept in the past: the surface is then the partitions, and the line says so.
  const sized = $derived(rows.some((r) => r.bytes !== undefined));
  const value = (r: SaidFact) => (sized ? (r.bytes ?? 0) : r.partitions);
  const total = $derived(rows.reduce((a, r) => a + value(r), 0));
  const map = $derived(topicMap(rows, value, { x: 9, y: TOP, w: w - 18, h: h - TOP - 4 }));
  const ctx = $derived({ most: mostOf(rows), words: { t: tk, tn: tnk } });
  const bytesOf = (r: SaidFact) => (r.bytes === undefined ? '–' : bytes(r.bytes));

  // The line above the map: what the surface is, and what was changed in its scale; what does not fit is left out, the last first.
  const scaleLine = $derived.by(() => {
    const x = written(map.times, map.times >= 10 ? 0 : 1);
    const head = `${t('tboard.surface.label')} ${t(sized ? 'tboard.surface.bytes' : 'tboard.surface.partitions')}.`;
    const notes = map.cut
      ? [` ${t('tboard.surface.cut', { x })}`, ...(map.small || map.crowded ? [` ; ${t('tboard.surface.andSmall')}`] : [])]
      : map.small || map.crowded
        ? [` ${t('tboard.surface.small')}`]
        : [];
    if (map.prefix) notes.push(`. ${t('tboard.surface.prefix', { p: map.prefix })}`);
    while (notes.length && textWidth(head + notes.join(''), '13px sans-serif') > w - 28 - aside) notes.pop();
    return head + notes.join('');
  });
</script>

<text class="m" x="14" y={aside ? 26 : 19}>{fitMiddle(scaleLine, w - 28 - aside, '13px sans-serif')}</text>

{#if map.crowded}
  <Crowd {map} {rows} {axis} {chosen} total={{ sum: total, of: value }} {curves} {usual} {onpick} {family} {onfamily} {nextOf} />
{:else}
  {#each map.families as f (f.name)}
    {@const x = f.x + 2.5}
    {@const y = f.y + 2.5}
    {@const fw = Math.max(1, f.w - 5)}
    {@const fh = Math.max(1, f.h - 5)}
    {@const said = fw > 250 ? tn('tboard.tile.topics', f.topics.length, { n: count(f.topics.length) }) : ''}
    <rect class="frame" class:chosen={f.name === family} {x} {y} width={fw} height={fh} rx="10" />
    <DrawPick label={f.name} pressed={f.name === family} zoom={nextOf('family', f.name) && { x, y, ...nextOf('family', f.name)! }} onpick={() => onfamily(f.name)} data-testid="org-family-{f.name}">
      <g class="family">
        <rect class="hit" {x} {y} width={fw} height={Math.min(fh, 30)} />
        <DrawPicto name="folder" x={x + 10} y={y + 9} />
        <text class="b" x={x + 32} y={y + 22}>{fitMiddle(f.name.slice(map.prefix && f.name.startsWith(map.prefix) ? map.prefix.length : 0), fw - 40 - (said ? textWidth(said, '13px sans-serif') + 8 : 0), '600 13px sans-serif')}</text>
      </g>
    </DrawPick>
    {#if said}<text class="m" x={x + fw - 10} y={y + 22} text-anchor="end">{said}</text>{/if}
  {/each}

  {#each map.tiles as tile (tile.topic.name)}
    {@const over = curves?.get(tile.topic.name)}
    <Tile {tile} said={says(tile.topic, axis, { ...ctx, usual: usual?.get(tile.topic.name) })} kept={axis === 'retention' ? keptWindow(tile.topic) : null} curve={over && { cells: over.cells, ages: axis === 'lag' ? over.behind : undefined, read: axis === 'read', from: over.from, step: over.step }} share={tile.cut || rows.length === 1 ? t('tboard.tile.share', { p: part(value(tile.topic), total) }) : ''} chosen={tile.topic.name === chosen} zoom={nextOf('topic', tile.topic.name)} onpick={() => onpick(tile.topic.name)} size={bytesOf(tile.topic)} />
  {/each}
{/if}

<style>
  .frame {
    fill: color-mix(in srgb, var(--muted) 9%, transparent);
    stroke: var(--border);
  }
  .frame.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  .family:hover text {
    text-decoration: underline;
  }
</style>
