<script lang="ts">
  // A group that reads many partitions of a topic: the summary at the top (how many stand still, how many advance, how many have no position)
  // and one square for each partition, above the table, which stays folded on the few that matter. A partition that stands still (the group does
  // not move on it though it lags) is red and can be picked for the jump; the others are quiet. What a square says is a state of now: that the
  // lag of one grows is a trend, which this does not claim (the trend is the lag grid's).
  import type { Position, TrendWindow } from '../lib/api';
  import { duration, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { tip } from '../lib/tip';

  let {
    rows,
    at,
    trendWindow,
    onskip,
    onskipmany,
  }: {
    rows: Position[];
    /** The instant of the reading, for the age of a standstill. */
    at?: number;
    /** What the trend of the partitions rests on; with a period and no reason of absence, a partition that lags more and more has its own colour. */
    trendWindow?: TrendWindow;
    /** A partition picked for the jump of one. */
    onskip?: (partition: number) => void;
    /** The jump of all the partitions that stand still, in one gesture: the partitions. */
    onskipmany?: (partitions: number[]) => void;
  } = $props();

  type State = 'stuck' | 'rising' | 'moves' | 'none';
  const trended = $derived(!!trendWindow && !trendWindow.absent);
  // A partition that stands still stays « stuck »: it takes precedence over « rising », no partition is counted twice.
  const stateOf = (p: Position): State => (p.commit === undefined ? 'none' : p.stalled_since !== undefined ? 'stuck' : trended && p.trend === 'rising' ? 'rising' : 'moves');
  const sorted = $derived([...rows].sort((a, b) => a.partition - b.partition));
  const count = (s: State) => rows.filter((p) => stateOf(p) === s).length;
  const stuck = $derived(sorted.filter((p) => stateOf(p) === 'stuck'));
  const since = (p: Position) => duration((at ?? Date.now()) - (p.stalled_since ?? 0));
  const say = (p: Position) =>
    [`${t('messages.partition')} ${p.partition}`, p.stalled_since !== undefined ? t('crossing.tiles.stuckSince', { d: since(p) }) : '', p.lag !== undefined ? t('crossing.tiles.lag', { n: num(p.lag) }) : ''].filter(Boolean).join(' · ');
</script>

<section class="tiles" data-testid="crossing-tiles" data-partitions={rows.length}>
  <p class="sum" data-testid="crossing-tiles-summary">
    <strong data-state="stuck" data-testid="crossing-tiles-stuck" data-count={count('stuck')}>{tn('crossing.tiles.stuck', count('stuck'))}</strong>
    {#if trended}<strong data-state="rising" data-testid="crossing-tiles-rising" data-count={count('rising')}>· {tn('crossing.tiles.rising', count('rising'))}</strong>{/if}
    <span data-testid="crossing-tiles-moves" data-count={count('moves')}>· {tn('crossing.tiles.moves', count('moves'))}</span>
    {#if count('none')}<span data-testid="crossing-tiles-none" data-count={count('none')}>· {tn('crossing.tiles.none', count('none'))}</span>{/if}
  </p>
  {#if stuck.length && onskipmany}
    <p class="one">
      <button type="button" class="act" onclick={() => onskipmany(stuck.map((p) => p.partition))} data-testid="crossing-tiles-skip-many">{tn('crossing.tiles.skipMany', stuck.length)}</button>
      <span class="muted small">{t('crossing.tiles.skipMany.help')}</span>
    </p>
  {/if}
  <div class="grid" role="list" aria-label={t('crossing.tiles.label', { n: num(rows.length) })}>
    {#each sorted as p (p.partition)}
      {#if stateOf(p) === 'stuck' && onskip}
        <button type="button" class="tile stuck" use:tip={say(p)} aria-label={say(p)} onclick={() => onskip(p.partition)} data-testid="crossing-tile" data-partition={p.partition} data-state="stuck"></button>
      {:else}
        <i class="tile {stateOf(p)}" role="listitem" use:tip={say(p)} aria-label={say(p)} data-testid="crossing-tile" data-partition={p.partition} data-state={stateOf(p)}></i>
      {/if}
    {/each}
  </div>
  <p class="key muted small" aria-hidden="true">
    <span><i class="tile moves"></i> {t('crossing.tiles.key.moves')}</span>
    <span><i class="tile stuck"></i> {t('crossing.tiles.key.stuck')}</span>
    {#if trended}<span><i class="tile rising"></i> {t('crossing.tiles.key.rising')}</span>{/if}
    {#if count('none')}<span><i class="tile none"></i> {t('crossing.tiles.key.none')}</span>{/if}
  </p>
</section>

<style>
  .tiles {
    display: grid;
    gap: var(--s1);
    margin-bottom: var(--s2);
  }
  .sum,
  .one,
  .key {
    margin: 0;
  }
  .one {
    display: flex;
    gap: var(--s2);
    align-items: center;
    flex-wrap: wrap;
  }
  .small {
    font-size: var(--t1);
  }
  .grid {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .tile {
    display: inline-block;
    width: 11px;
    height: 11px;
    border-radius: var(--r1);
    padding: 0;
    border: none;
    vertical-align: middle;
  }
  .tile.moves {
    background: var(--ok);
    opacity: 0.7;
  }
  .tile.rising {
    background: var(--warn);
  }
  .tile.stuck {
    background: var(--bad);
  }
  .sum strong[data-state='rising'] {
    color: var(--warn);
  }
  button.tile {
    cursor: pointer;
  }
  .tile.none {
    background: var(--layer);
    outline: 1px solid var(--border-strong);
  }
  .key {
    display: flex;
    gap: var(--s4);
  }
</style>
