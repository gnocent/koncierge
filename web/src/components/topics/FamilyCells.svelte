<script lang="ts" module>
  // The drawn cells of the table of the families (v34 D1 a23): no figure stands bare. A bar of the share against the biggest family of the
  // page for the size and the counts (topics, partitions, groups), an arrow for what is read, the mark of the
  // lag where the catch-up has a slope. The words stay: they are the text of the cell, what a screen reader reads, and the bubble.
  // Each snippet has the signature of a cell of `OrgList`: the row and the rows of the page.
  import { bytes, bytesFit, num } from '../../lib/format';
  import { rateWords } from '../../lib/flow';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Family } from '../../lib/api';

  type Count = 'topics' | 'partitions' | 'groups';

  /** The share of the biggest family of the page, 0 to 1. */
  export const share = (v: number | undefined, all: (number | undefined)[]): number => {
    const top = Math.max(0, ...all.map((x) => x ?? 0));
    return top > 0 ? Math.min((v ?? 0) / top, 1) : 0;
  };

  /** The slope of the lag in the words of the arrow, from the catch-up of the server; none when there is no lag or no slope. */
  export const lagSlope = (r: Family): 'up' | 'down' | 'flat' | undefined => {
    if (!r.lag || !r.catchup?.trend) return undefined;
    return r.catchup.trend === 'rising' ? 'up' : r.catchup.trend === 'falling' ? 'down' : 'flat';
  };

  const countWords = (k: Count, n: number) => (k === 'topics' ? tn('flow.topicCount', n) : k === 'groups' ? tn('flow.groupCount', n) : tn('unit.partitions', n));

  export { sizeCell, countCell, readCell, lagCell, shareBar };
</script>

<!-- The size: the figure and a bar against the biggest family of the page. -->
{#snippet sizeCell(r: Family, rows: Family[])}
  {#if !r.bytes}—{:else}
    {@const s = share(r.bytes, rows.map((x) => x.bytes))}
    <span class="cell" data-testid="family-cell-size" use:tip={t('donnees.cell.size.family', { size: bytes(r.bytes), pct: Math.round(s * 100) })}>
      <span class="barre" aria-hidden="true"><i style:width={`${Math.max(s * 100, 2)}%`}></i></span>
      <span>{bytesFit(rows.map((x) => x.bytes))(r.bytes)}</span>
    </span>
  {/if}
{/snippet}

<!-- A bar against the biggest value of the page, for a cell drawn by the page (what is produced). -->
{#snippet shareBar(v: number | undefined, all: (number | undefined)[])}
  {@const s = share(v, all)}
  <span class="barre" aria-hidden="true"><i style:width={`${v ? Math.max(s * 100, 2) : 0}%`}></i></span>
{/snippet}

<!-- A count (topics, partitions, groups): the figure and a bar against the biggest family of the page. -->
{#snippet countCell(r: Family, rows: Family[], k: Count)}
  {@const s = share(r[k], rows.map((x) => x[k]))}
  <span class="cell" data-testid={`family-cell-${k}`} use:tip={`${countWords(k, r[k])}, ${t('donnees.cell.share', { pct: Math.round(s * 100) })}`}>
    <span class="barre" aria-hidden="true"><i style:width={`${r[k] ? Math.max(s * 100, 2) : 0}%`}></i></span>
    <span>{num(r[k])}</span>
  </span>
{/snippet}

<!-- What is read: an arrow going down, then the words; none read, a dash. -->
{#snippet readCell(r: Family)}
  {#if !r.groups}—{:else}
    <span class="cell" data-testid="family-cell-read" use:tip={rateWords(r.read)}>
      <span class="fleche out" aria-hidden="true">▼</span><span>{rateWords(r.read)}</span>
    </span>
  {/if}
{/snippet}

<!-- The lag: the figure and the mark of where it goes (the arrow is also said in words). -->
{#snippet lagCell(r: Family)}
  {@const slope = lagSlope(r)}
  <span class="cell" data-testid="family-cell-lag" data-slope={slope} use:tip={slope ? `${num(r.lag)} · ${t(`donnees.cell.lag.${slope}`)}` : num(r.lag)}>
    {#if slope}<span class="fleche {slope}" aria-hidden="true">{slope === 'up' ? '▲' : slope === 'down' ? '▼' : '▬'}</span>{/if}
    <span>{num(r.lag)}</span>{#if slope}<span class="sr">{t(`donnees.cell.lag.${slope}`)}</span>{/if}
  </span>
{/snippet}

<style>
  .cell {
    display: inline-flex;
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
  .fleche {
    font-size: var(--t1);
  }
  .fleche.in,
  .fleche.out,
  .fleche.flat {
    color: var(--muted);
  }
  .fleche.up {
    color: var(--bad);
  }
  .fleche.down {
    color: var(--ok);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
</style>
