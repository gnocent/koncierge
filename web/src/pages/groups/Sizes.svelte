<script lang="ts">
  // The consumer groups seen by size: a tile each, its surface the partitions, with what it reads over the period; past what can be named, a
  // tile a family and a square for each of its groups, in the colour of its age. The geometry is that of `sizes`.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { Cells } from '../../lib/fil';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { agePaint, area } from '../../lib/groupDraw';
  import { lateLevel } from '../../lib/groupFacts';
  import { verdictSaid } from '../../lib/verdict';
  import { count, kilo, per, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { isLate } from './plan';
  import { aged, calmState } from './row';
  import { GAP, type Family, type Sizes, type Tile } from './sizes';
  import { reading as pointing, span as when } from '../../lib/readout';

  let {
    s,
    reads,
    from,
    period,
    chosen,
    onpick,
    zoomAt,
  }: {
    s: Sizes;
    /** By name, the messages read a second column by column; only when the groups are few. */
    reads: Map<string, Cells>;
    /** Seconds: the date of the first column of the curves, and their period. */
    from: number;
    period: number;
    /** `group:<name>`, `family:<name>` or null. */
    chosen: string | null;
    onpick: (lu: string) => void;
    /** The magnifying glass of the chosen box, when a second click leads on: its corner and the name it says. */
    zoomAt: (lu: string, x: number, y: number, name: string) => { x: number; y: number; name: string; open?: boolean } | undefined;
  } = $props();

  const uid = $props.id();
  /** What a tile reads at the column under the pointer; the click stays that of the tile. */
  const tileRead = (tile: Tile) => {
    const cells = reads.get(tile.row.name) ?? [];
    const step = (period * 1000) / Math.max(1, cells.length);
    return {
      n: cells.length,
      x0: tile.x,
      x1: tile.x + tile.w,
      read: (i: number) => ({ when: when(from * 1000 + i * step, step), lines: [{ key: 'read', colour: 'var(--series-2)', name: t('gboard.head.reading'), value: cells[i] === null || cells[i] === undefined ? null : t('gboard.row.readSpeed', { v: speed(cells[i]!) }) }] }),
    };
  };
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const font = (size: number, bold: boolean) => `${bold ? '600 ' : ''}${size}px ${family}`;
  const fit = (text: string, room: number, size = 13, bold = false) => fitMiddle(text, room, font(size, bold));
  /** The first that the room holds whole; nothing when none does. */
  const first = (texts: string[], room: number, bold = false) => texts.find((v) => textWidth(v, font(13, bold)) <= room) ?? '';

  const speed = (n: number) => (n < 100 ? per(n) : kilo(n));

  function said(tile: Tile): string[] {
    const r = tile.row;
    const rate = r.read === undefined ? null : t('gboard.row.readSpeed', { v: speed(r.read) });
    if (isLate(r)) {
      const d = span(r.behind!.age! / 1000);
      return [t('gboard.size.lateBy', { d }), d];
    }
    const state = r.level?.state === 'bad' && r.verdict && r.verdict !== 'healthy' ? verdictSaid(r.verdict, r) : (calmState(r) ?? t('gboard.row.upToDate'));
    return [...(rate ? [t('gboard.size.stateReads', { state, reads: rate }), rate] : []), state];
  }
  const partitions = (r: Tile['row']) => (r.partitions === undefined ? t('gboard.size.partitionsUnknown') : tn('gboard.by.partitions', r.partitions));
  const under = (tile: Tile) => {
    const r = tile.row;
    return tile.w > 210 && r.members !== undefined ? `${partitions(r)}, ${tn('gboard.row.members', r.members)}` : partitions(r);
  };
  /** The colour of a tile: that of its age when it is late, else red when its level is. */
  const worn = (r: Tile['row']) => (isLate(r) ? aged(r) : r.level?.state === 'bad' ? 'bad' : null);

  /** The area of what a tile reads, on its own scale, at its foot. */
  function curve(tile: Tile) {
    const cells = reads.get(tile.row.name);
    const most = Math.max(0, ...(cells ?? []).map((v) => v ?? 0));
    const high = Math.min(tile.h * 0.52, tile.h - 70);
    return !cells || !most || high < 10 ? [] : area(cells, { x0: tile.x, x1: tile.x + tile.w, base: tile.y + tile.h - 3, k: high / most });
  }

  const familyLines = (f: Family) => {
    const groups = tn('gboard.fold.all', f.rows.length);
    const d = span(f.worst / 1000);
    const unknown = f.rows.some((r) => calmState(r));
    return {
      under: first([`${groups}, ${tn('gboard.by.partitions', f.partitions)}`, groups, count(f.rows.length)], f.w - 26),
      state: f.late
        ? first([t('gboard.size.lateUpTo', { n: count(f.late), d }), t('gboard.size.late', { n: count(f.late) }), count(f.late)], f.w - 26, true)
        : first([t(unknown ? 'gboard.size.noneKnown' : 'gboard.size.allUpToDate')], f.w - 26, true),
    };
  };
  const inset = <T extends Family | Tile>(b: T): T => ({ ...b, x: b.x + GAP, y: b.y + GAP, w: Math.max(0, b.w - 2 * GAP), h: Math.max(0, b.h - 2 * GAP) });
  const paint = (r: Tile['row']) => (isLate(r) ? agePaint(r.behind!.age! / 1000) : agePaint(calmState(r) ? null : 0));

  // The chosen box that a second click shows alone; what the column tells by default is not chosen.
</script>

{#if s.kind === 'tiles'}
  {#each s.tiles.map(inset) as tile, i (tile.row.name)}
    {@const r = tile.row}
    {@const lu = `group:${r.name}`}
    {@const room = tile.w - 20}
    <DrawPick label={r.name} pressed={chosen === lu} zoom={zoomAt(lu, tile.x + tile.w - 2, tile.y + 2, r.name)} onpick={() => onpick(lu)} data-testid="groups-tile">
      <clipPath id={`${uid}-${i}`}><rect x={tile.x} y={tile.y} width={tile.w} height={tile.h} rx="8" /></clipPath>
      <rect class="tile" class:late={worn(r) === 'bad'} class:warn={worn(r) === 'warn'} x={tile.x} y={tile.y} width={tile.w} height={tile.h} rx="8"><title>{r.name}</title></rect>
      <g class="reading" clip-path={`url(#${uid}-${i})`} use:pointing={tileRead(tile)}>
        {#each curve(tile) as shape (shape.line)}
          <path class="bed" d={shape.fill} />
          <path class="crest" d={shape.line} data-curve="read" />
        {/each}
        {#if curve(tile).length}<rect class="read-zone" x={tile.x} y={tile.y + tile.h * 0.48} width={tile.w} height={tile.h * 0.52} />{/if}
      </g>
      <rect class="edge" class:late={worn(r) === 'bad'} class:warn={worn(r) === 'warn'} class:on={chosen === lu} x={tile.x} y={tile.y} width={tile.w} height={tile.h} rx="8" />
      {#if room >= 30 && tile.h >= 24}<text class="b" x={tile.x + 10} y={tile.y + 20}>{fit(r.name, room, 13, true)}</text>{/if}
      {#if room >= 30 && tile.h >= 44}<text class="m" x={tile.x + 10} y={tile.y + 37}>{fit(under(tile), room)}</text>{/if}
      {#if room >= 30 && tile.h >= 62}<text class="b {worn(r) ?? (calmState(r) ? 'm' : 'ok')}" x={tile.x + 10} y={tile.y + 54}>{first(said(tile), room, true)}</text>{/if}
    </DrawPick>
  {/each}
{:else}
  {#each s.families.map(inset) as f (f.name)}
    {@const lu = `family:${f.name}`}
    {@const lines = familyLines(f)}
    {@const bad = lateLevel(f.worst) === 'bad'}
    <DrawPick label={f.name} pressed={chosen === lu} zoom={zoomAt(lu, f.x + f.w - 2, f.y + 2, f.name)} onpick={() => onpick(lu)} data-testid="groups-family">
      <rect class="tile" class:late={bad} class:warn={!!f.late && !bad} x={f.x} y={f.y} width={f.w} height={f.h} rx="9" />
      <rect class="edge" class:late={bad} class:warn={!!f.late && !bad} class:on={chosen === lu} x={f.x} y={f.y} width={f.w} height={f.h} rx="9" />
      {#if f.w >= 60 && f.h >= 30}
        <DrawPicto name="folder" x={f.x + 11} y={f.y + 10} size={18} />
        <text class="b" x={f.x + 36} y={f.y + 24} font-size="15">{fit(f.name, f.w - 46, 15, true)}</text>
      {/if}
      {#if f.h >= 50}<text class="m" x={f.x + 12} y={f.y + 43}>{lines.under}</text>{/if}
      {#if f.h >= 68}<text class="b {f.late ? (bad ? 'bad' : 'warn') : 'ok'}" x={f.x + 12} y={f.y + 60}>{lines.state}</text>{/if}
      {#each f.squares as q (q.row.name)}
        {@const c = paint(q.row)}
        <rect x={q.x} y={q.y} width={q.size} height={q.size} rx={Math.min(2.5, q.size / 4)} fill={c} fill-opacity={c.startsWith('url') ? 1 : 0.5} stroke={c.startsWith('url') ? 'none' : c} stroke-width="1.2"><title>{q.row.name}</title></rect>
      {/each}
    </DrawPick>
  {/each}
{/if}

<style>
  .read-zone {
    fill: transparent;
  }
  .tile {
    fill: var(--surface);
  }
  .tile.late {
    fill: color-mix(in srgb, var(--bad) 6%, var(--surface));
  }
  .edge {
    fill: none;
    stroke: var(--border-strong);
  }
  .edge.late {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .tile.warn {
    fill: color-mix(in srgb, var(--warn) 6%, var(--surface));
  }
  .edge.warn {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .edge.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  /* The curve is under the pointer's tile, not a target of its own. */
  .reading {
    pointer-events: none;
  }
  .bed {
    fill: url(#gd-read-up);
  }
  .crest {
    fill: none;
    stroke: var(--series-2);
  }
  .edge {
    pointer-events: none;
  }
  text.ok {
    fill: var(--ok-ink);
  }
</style>
