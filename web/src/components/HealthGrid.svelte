<script lang="ts">
  // The grid of the health of Koncierge: the six sources in rows, the clusters in columns, each cell coloured by its state and
  // giving the age of the last reading that came. A cell is a button: it opens its detail. The cause is never in the colour alone:
  // the border (solid, dashed for a refusal or a source not configured, hatched for what was never joined) says it too.
  import type { HealthCell, HealthCluster, HealthSource } from '../lib/api';
  import { cellBubble, cellClass, cellFigure, cellSub, sourceName } from '../lib/healthText';
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import { SOURCES } from '../lib/healthSources';

  export interface Pick {
    cluster: string;
    source: HealthSource;
  }

  let { clusters, picked = null, onpick, compact = false }: { clusters: HealthCluster[]; picked?: Pick | null; onpick: (p: Pick) => void; compact?: boolean } = $props();

  const cellOf = (c: HealthCluster, s: HealthSource): HealthCell | undefined => c.cells.find((x) => x.source === s);
</script>

<div class="sg" class:compact style:--n={clusters.length} data-testid="health-grid" data-compact={compact}>
  <div class="corner">{t('kh.grid.sources')}</div>
  {#each clusters as cl (cl.id)}
    <div class="ch" class:never={cl.lost} data-testid={`health-col-${cl.id}`}>
      <div class="t">
        <b use:tip={cl.name}>{cl.name}</b>
        {#if cl.sim}<span class="badge">{t('kh.cluster.sim')}</span>{/if}
        {#if cl.lost}<span class="badge bad">{t('kh.cluster.lost')}</span>{/if}
      </div>
      <span class="i" use:tip={cl.id}>{cl.id}</span>
    </div>
  {/each}
  {#each SOURCES as s (s)}
    <div class="rh">{sourceName(s)}</div>
    {#each clusters as cl (cl.id)}
      {@const c = cellOf(cl, s)}
      {#if c}
        <button
          type="button"
          class="cell {cellClass(c)}"
          class:sel={picked?.cluster === cl.id && picked.source === s}
          data-testid={`health-cell-${cl.id}-${s}`}
          data-state={c.state}
          data-level={c.level}
          use:tip={cellBubble(cl, c)}
          onclick={() => onpick({ cluster: cl.id, source: s })}
        >
          <span class="ct"><b>{cellFigure(c)}</b></span>
          {#if cellSub(c)}<span class="cs">{cellSub(c)}</span>{/if}
        </button>
      {:else}
        <div class="cell nc"></div>
      {/if}
    {/each}
  {/each}
</div>

<style>
  .sg {
    display: grid;
    grid-template-columns: minmax(9rem, 13rem) repeat(var(--n), minmax(7rem, 1fr));
    gap: var(--s2);
    align-items: stretch;
    overflow-x: auto;
  }
  .corner {
    font-size: var(--t1);
    color: var(--muted);
    align-self: end;
    padding: 0 0 var(--s1);
  }
  .rh {
    display: flex;
    align-items: center;
    font-size: var(--t1);
    font-weight: 600;
    padding: var(--s1) var(--s1);
  }
  .ch {
    display: grid;
    gap: 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--layer);
    border: 1px solid var(--border);
    min-width: 0;
    align-content: start;
  }
  .ch.never {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .ch .t {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .ch .t b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    font-size: var(--t2);
  }
  .ch .i {
    font-family: var(--mono);
    font-size: var(--t1);
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cell {
    --c: var(--ok);
    --ci: var(--ok-ink);
    display: grid;
    gap: var(--s1);
    align-content: start;
    min-width: 0;
    padding: var(--s1) var(--s2) var(--s2);
    border-radius: var(--r1);
    border: 1px solid color-mix(in srgb, var(--c) 42%, var(--border));
    background: color-mix(in srgb, var(--c) 9%, var(--surface));
    color: var(--text);
    text-align: left;
    font-family: inherit;
    font-size: inherit;
    cursor: pointer;
  }
  .cell.warn {
    --c: var(--warn);
    --ci: var(--warn-ink);
  }
  .cell.bad {
    --c: var(--bad);
    --ci: var(--bad-ink);
  }
  .cell.deny {
    --c: var(--warn);
    --ci: var(--warn-ink);
    border-style: dashed;
  }
  .cell.nc {
    --c: var(--muted);
    --ci: var(--muted);
    border-style: dashed;
    background: transparent;
    color: var(--muted);
    cursor: default;
  }
  .cell.nc[data-state] {
    cursor: pointer;
  }
  .cell.never {
    --c: var(--bad);
    --ci: var(--bad-ink);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--bad) 13%, transparent) 0 6px, transparent 6px 12px);
  }
  .cell.sel {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .ct b {
    font-size: var(--t3);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .cell.nc .ct b {
    font-size: var(--t1);
    font-weight: 400;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .ct {
    min-width: 0;
  }
  .cs {
    overflow-wrap: anywhere;
    font-size: var(--t1);
    color: var(--ci);
    line-height: 1.25;
  }
  /* A grid of clusters that are well: the age alone, nothing under it. */
  .compact .cell {
    padding: var(--s1) var(--s2);
  }
  .compact .cell .cs,
  .compact .ch .badge {
    display: none;
  }
</style>
