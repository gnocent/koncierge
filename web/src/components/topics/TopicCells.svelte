<script lang="ts" module>
  // The drawn cells of the table of the topics (v34 D1 a17): no figure stands bare, each has its drawing beside it (a bar of the size
  // against the biggest topic of the page, the curve of what is produced, the gauge of the retention, the arrow of the lag, the pads of
  // the partitions). The words stay: they are the text of the cell, what a screen reader reads, and the bubble says them again.
  // Each snippet has the signature of a cell of `OrgList` (`cell: sizeCell`): the row and the rows of the page. The page may attach to
  // a row what it fetched for the visible lines (`series`, `pads`); without it the cell is the figure and its drawing where it has one.
  import { bytes, bytesFit, num } from '../../lib/format';
  import { rateWords } from '../../lib/flow';
  import { andBytes } from '../../lib/volume';
  import { t, tn } from '../../lib/i18n';
  import { bubbleFill, listFill } from '../../lib/retentionEffective';
  import { tip } from '../../lib/tip';
  import type { TopicRow } from '../../lib/api';
  import SparkPair from '../SparkPair.svelte';
  import type { Niveau } from '../../lib/frame.svelte';

  export type TileLevel = Niveau;
  /** The series of the curve of a tile: what is produced (dashed) and what is read (solid), cells of the `grid` route. */
  export interface TileSeries {
    from: number;
    step: number;
    intake: (number | null)[];
    read: (number | null)[];
  }

  /** A row of the table, with what the page fetched for it. */
  export type CellRow = TopicRow & {
    /** The curve of the line: what is produced and what is read (cells of the `grid` route). */
    series?: TileSeries;
    /** One level per partition; by default drawn from the counts of the row. */
    pads?: TileLevel[];
  };

  const PADS_MAX = 24;
  const last = (cells: (number | null)[] | undefined): number | null => {
    for (let i = (cells?.length ?? 0) - 1; i >= 0; i--) if (cells![i] !== null) return cells![i];
    return null;
  };

  /** The share of the biggest topic of the page, 0 to 1. */
  export const sizeShare = (r: CellRow, rows: CellRow[]): number => {
    const top = Math.max(0, ...rows.map((x) => x.bytes ?? 0));
    return top > 0 ? Math.min((r.bytes ?? 0) / top, 1) : 0;
  };

  /** The lag in the words of the arrow: it grows where the end of the curve has more produced than read, shrinks where it has less. Without a curve, none. */
  export const lagSlope = (r: CellRow): 'up' | 'down' | 'flat' | undefined => {
    const i = last(r.series?.intake);
    const o = last(r.series?.read);
    if (i === null || o === null || i === undefined || o === undefined || !(r.lag ?? 0)) return undefined;
    return i > o ? 'up' : i < o ? 'down' : 'flat';
  };

  /** The pads of the partitions: the ones given, or by the counts of the row (without leader first, then below the minimum, then under-replicated). */
  export const padLevels = (r: CellRow): TileLevel[] => {
    if (r.pads) return r.pads;
    const bad = Math.min(r.offline, r.partitions);
    const warn = Math.min(r.under_min_isr + r.under_replicated, r.partitions - bad);
    return [...Array<TileLevel>(bad).fill('bad'), ...Array<TileLevel>(warn).fill('warn'), ...Array<TileLevel>(Math.max(r.partitions - bad - warn, 0)).fill('ok')];
  };
  const fillTone = (v: number) => (v >= 0.8 ? 'bad' : v >= 0.5 ? 'warn' : 'ok');

  export { sizeCell, producedCell, lagCell, fillGauge, padsCell };
</script>

<!-- The size: the figure and a bar against the biggest topic of the page. -->
{#snippet sizeCell(r: CellRow, rows: CellRow[])}
  {#if !r.bytes}—{:else}
    {@const share = sizeShare(r, rows)}
    {@const said = t('donnees.cell.size', { size: bytes(r.bytes), pct: Math.round(share * 100) })}
    <span class="cell" data-testid="topic-cell-size" use:tip={said}>
      <span class="barre" aria-hidden="true"><i style:width={`${Math.max(share * 100, 2)}%`}></i></span>
      <span>{bytesFit(rows.map((x) => x.bytes))(r.bytes)}</span>
    </span>
  {/if}
{/snippet}

<!-- What is produced: the words and, where the page has the series, the curve of produced against read. -->
{#snippet producedCell(r: CellRow)}
  {#if r.rate === undefined}—{:else}
    <span class="cell" data-testid="topic-cell-produced" use:tip={r.series ? '' : andBytes(rateWords(r.rate), r.rate, r.mean_size)}>
      {#if r.series}<SparkPair read={r.series.read} intake={r.series.intake} from={r.series.from} step={r.series.step} w={64} h={16} testid="topic-cell-spark" fmt={rateWords} msgBytes={r.mean_size} name={r.name} />{/if}
      <span>{rateWords(r.rate)}</span>
    </span>
  {/if}
{/snippet}

<!-- The lag: the figure, and the arrow of where it goes when the curve is there (said in words too); without the curve, a bar against the biggest lag of the page. -->
{#snippet lagCell(r: CellRow, rows: CellRow[] = [])}
  {@const slope = lagSlope(r)}
  {@const words = (r.lag_unreadable ? '≥ ' : '') + num(r.lag ?? 0)}
  {@const most = Math.max(0, ...rows.map((x) => x.lag ?? 0))}
  <span class="cell" data-testid="topic-cell-lag" data-slope={slope} use:tip={slope ? `${words} · ${t(`donnees.cell.lag.${slope}`)}` : words}>
    {#if slope}<span class="fleche {slope}" aria-hidden="true">{slope === 'up' ? '▲' : slope === 'down' ? '▼' : '▬'}</span>
    {:else if r.lag && most}<span class="barre" aria-hidden="true"><i class="warn" style:width={`${Math.max((r.lag / most) * 100, 2)}%`}></i></span>{/if}
    <span>{words}</span>{#if slope}<span class="sr">{t(`donnees.cell.lag.${slope}`)}</span>{/if}
  </span>
{/snippet}

<!-- The fill of the retention: a gauge and the percent. `org-fill` stays the handle of the cell. -->
{#snippet fillGauge(r: CellRow)}
  {#if r.retention_fill === undefined}—{:else}
    <span class="cell" data-testid="org-fill" use:tip={bubbleFill(r)}>
      <span class="barre" aria-hidden="true"><i class={fillTone(r.retention_fill)} style:width={`${Math.min(Math.max(r.retention_fill, 0), 1) * 100}%`}></i></span><span>{listFill(r)}</span>
    </span>
  {/if}
{/snippet}

<!-- The partitions: the figure and one pad each (the first ones only; the rest is counted). -->
{#snippet padsCell(r: CellRow)}
  {@const levels = padLevels(r)}
  <span class="cell" data-testid="topic-cell-pads" use:tip={tn('donnees.tile.partitions', r.partitions)}>
    <span>{num(r.partitions)}</span>
    <span class="paves" aria-hidden="true">
      {#each levels.slice(0, PADS_MAX) as p, i (i)}<i class="pave {p}"></i>{/each}
      {#if levels.length > PADS_MAX}<span class="plus">+{levels.length - PADS_MAX}</span>{/if}
    </span>
  </span>
{/snippet}

<style>
  .cell {
    display: flex;
    width: 100%;
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
    font-variant-numeric: tabular-nums;
  }
  .barre {
    display: inline-block;
    flex: none;
    width: 48px;
    height: var(--s2);
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--layer);
  }
  .barre i {
    display: block;
    height: 100%;
    background: color-mix(in srgb, var(--accent) 60%, transparent);
  }
  .barre i.warn {
    background: var(--warn);
  }
  .barre i.bad {
    background: var(--bad);
  }
  .fleche {
    font-size: var(--t1);
  }
  .fleche.up {
    color: var(--bad);
  }
  .fleche.down {
    color: var(--ok);
  }
  .fleche.flat {
    color: var(--muted);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .paves {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--s1);
    max-width: 112px;
  }
  .pave {
    display: block;
    width: var(--s2);
    height: var(--s2);
    border-radius: var(--r1);
    background: var(--ok);
  }
  .pave.warn {
    background: var(--warn);
  }
  .pave.bad {
    background: var(--bad);
  }
  .plus {
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
