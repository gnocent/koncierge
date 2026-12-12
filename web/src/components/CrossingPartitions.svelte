<script lang="ts">
  // The partitions of the crossing of a group and a topic: where the group stands against the end of the log, the lag on one scale,
  // two micro-curves a row (the position committed, and the lag, over the period of the band) and the gestures on the partition. The
  // table sorts the problems first (a partition the group no longer commits on, then the greatest lag) and, beyond FOLD rows, keeps
  // the first few and sums up the others. The gestures of the designated partition are put forward; the others keep discreet ones.
  import type { LagGrid, Position, TrendWindow } from '../lib/api';
  import { duration, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { enc } from '../lib/router.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import Icon from './Icon.svelte';
  import Spark from './Spark.svelte';

  let {
    base,
    keep,
    group,
    topic,
    at,
    rows,
    clientOf,
    hostOf,
    scale,
    health,
    rates,
    trendWindow,
    designated,
    cols,
    period = '24h',
    onskip,
    onreset,
    locked = false,
  }: {
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    group: string;
    topic: string;
    at: number | undefined;
    rows: Position[];
    /** The name of the client of each member. */
    clientOf: Map<string, string>;
    /** The machine that holds each partition. */
    hostOf: Map<number, string>;
    /** The lag at which the bar is full. */
    scale: number;
    health: string;
    /** The lag grid of the period (with `rates`), where the micro-curves come from. */
    rates: LagGrid | null;
    /** What the trend of each partition rests on (live, with `from` and `to`): the column and the sort exist when it has a period. */
    trendWindow?: TrendWindow;
    /** The partition the verdict designates. */
    designated?: number;
    /** The columns of a micro-curve. */
    cols: number;
    /** The period of the band that the curves cover (1h, 6h, 24h, 7d, 15d): the headers say it. */
    period?: string;
    /** Absent where the gestures are not offered (a past date, a closed cluster). */
    onskip?: (partition: number) => void;
    onreset?: (partition: number) => void;
    /** The reader's table: the gestures are there, off with a lock, and the reason is said above (the role has no right of offsets). */
    locked?: boolean;
  } = $props();

  /** Beyond this many rows the table is folded onto its first KEEP rows. */
  const FOLD = 8;
  const KEEP = 4;

  type Sort = 'problems' | 'trend' | 'partition';
  let sort = $state<Sort>('problems');
  let open = $state(false);
  const stalled = (p: Position) => p.stalled_since !== undefined;
  const anyStalled = $derived(rows.some(stalled));
  const trended = $derived(!!trendWindow && !trendWindow.absent);
  // The sort by trend: the lag that rises the fastest first, then the stable, then the falling; a speed unknown comes last.
  const rank = (p: Position) => (p.trend === 'rising' ? 0 : p.trend === 'stable' ? 1 : p.trend === 'falling' ? 2 : 3);
  const sorted = $derived(
    [...rows].sort((a, b) => {
      if (sort === 'partition') return a.partition - b.partition;
      if (sort === 'trend') return rank(a) - rank(b) || (b.net_rate ?? 0) - (a.net_rate ?? 0) || (b.lag ?? -1) - (a.lag ?? -1) || a.partition - b.partition;
      return Number(stalled(b)) - Number(stalled(a)) || (stalled(a) && stalled(b) ? a.stalled_since! - b.stalled_since! : 0) || (b.lag ?? -1) - (a.lag ?? -1) || a.partition - b.partition;
    }),
  );
  const folded = $derived(sorted.length > FOLD);
  const shown = $derived(folded && !open ? sorted.slice(0, KEEP) : sorted);
  const rest = $derived(folded && !open ? sorted.slice(KEEP) : []);
  const restLags = $derived(rest.map((p) => p.lag ?? 0));
  const sorts = $derived<Choice<Sort>[]>([
    { value: 'problems', text: t('crossing.sort.problems') },
    { value: 'trend', text: t('crossing.sort.trend'), off: !trended, why: trended ? undefined : t(trendWindow?.absent === 'share' ? 'crossing.trend.off.share' : trendWindow?.absent === 'error' ? 'crossing.trend.off.error' : 'crossing.trend.off.past') },
    { value: 'partition', text: t('crossing.sort.partition') },
  ]);

  const rowOf = $derived(new Map((rates?.rows ?? []).map((r) => [r.partition, r])));
  // The scale of the lag curves is the same for every row, so that the partition that stands out jumps to the eye.
  const lagMax = $derived(Math.max(0, ...(rates?.rows ?? []).flatMap((r) => (r.cells ?? []).map((v) => v ?? 0))));
  /** The position over the period: what the group read, summed column after column (the grid has speeds, not positions). */
  function advance(read: (number | null)[] | undefined): (number | null)[] {
    if (!read || !rates) return Array(cols).fill(null);
    let sum = 0;
    return read.map((v) => (v === null ? null : (sum += v * rates.step)));
  }
  const sign = (n: number) => (n < 0 ? '−' : '+') + num(Math.round(Math.abs(n)));
  const trendText = (p: Position) =>
    p.trend === undefined ? '—' : p.trend === 'stable' ? t('crossing.trend.stable') : t(p.trend === 'rising' ? 'crossing.trend.rising' : 'crossing.trend.falling', { net: sign(p.net_rate ?? 0) });
  const since = (p: Position) => duration((at ?? Date.now()) - (p.stalled_since ?? 0));
</script>

<div class="head">
  <Blocks label={t('crossing.sort.label')} choices={sorts} value={sort} onchange={(v: Sort) => (sort = v)} name="crossing-sort" />
  <span class="muted small" data-testid="crossing-sorted" data-sort={sort}>{sort === 'partition' ? t('crossing.sorted.partition') : sort === 'trend' ? t('crossing.sorted.trend', { period: t(`band.win.${period}` as Key) }) : anyStalled ? t('crossing.sorted.problems') : t('crossing.sorted.lag')}</span>
</div>
<div class="scroll">
  <table class="data dense">
    <thead>
      <tr>
        <th class="num">{t('messages.partition')}</th>
        <th>{t('crossing.memberMachine')}</th>
        <th class="num">{t('crossing.commit')}</th>
        <th class="num">{t('crossing.end')}</th>
        {#if trended}<th data-testid="crossing-col-trend">{t('crossing.trendCol', { period: t(`band.win.${period}` as Key) })}</th>{/if}
        <th class="lagcol">{t('crossing.lagCol', { max: num(scale) })}</th>
        <th class="spk" data-testid="crossing-col-position">{t('crossing.positionCol', { period: t(`band.win.${period}` as Key) })}</th>
        <th class="spk" data-testid="crossing-col-lag">{t('crossing.lagCurveCol', { period: t(`band.win.${period}` as Key) })}</th>
        {#if at === undefined}<th>{t('crossing.around')}</th>{/if}
        <th>{t('crossing.placement')}</th>
        {#if onskip || onreset || locked}<th>{t('crossing.gestures')}</th>{/if}
      </tr>
    </thead>
    <tbody>
      {#each shown as p (p.partition)}
        {@const g = rowOf.get(p.partition)}
        {@const na = rates && !g ? t('crossing.sparkNa') : undefined}
        {@const put = designated === p.partition}
        <tr data-testid="crossing-partition" data-partition={p.partition} data-commit={p.commit ?? ''} data-end={p.end ?? ''} data-lag={p.lag ?? ''} data-stalled={stalled(p) ? '' : undefined}>
          <td class="num">{p.partition}</td>
          <td class="who">
            {p.member ? (clientOf.get(p.member) ?? p.member) : t('crossing.nobody')}
            {#if hostOf.get(p.partition)}<span class="muted mono small"> · {hostOf.get(p.partition)}</span>{/if}
          </td>
          <td class="num mono">
            {p.commit === undefined ? t('action.noOffset') : num(p.commit)}
            {#if stalled(p)}<span class="stuck" data-testid="crossing-stalled">{t('crossing.stalled', { d: since(p) })}</span>{/if}
          </td>
          <td class="num mono">{p.end === undefined ? '—' : num(p.end)}</td>
          {#if trended}<td data-testid="crossing-trend-cell" data-trend={p.trend ?? ''} class:rises={p.trend === 'rising'}>{trendText(p)}</td>{/if}
          <td class="lagcol">
            <span class="bar"><span class="track"><i class={health} style:--w={(p.lag ?? 0) / scale}></i></span><span class="v">{p.lag === undefined ? '—' : num(p.lag)}</span></span>
          </td>
          <td class="spk" data-testid="crossing-position-cell">
            {#if rates}<Spark cells={advance(g?.read)} from={rates.from} step={rates.step} {na} testid="crossing-spark-position" />{/if}
          </td>
          <td class="spk" data-testid="crossing-lag-cell">
            {#if rates}<Spark cells={g?.cells ?? Array(cols).fill(null)} from={rates.from} step={rates.step} max={lagMax} {na} testid="crossing-spark-lag" />{/if}
          </td>
          {#if at === undefined}
            <td>{#if p.commit !== undefined}<a href={keep(`${base}/messages`, { topic, partition: String(p.partition), around: String(p.commit), group })} data-testid={`crossing-around-${p.partition}`}><Icon name="list" size={13} /> {t('crossing.aroundRead')} ↗</a>{/if}</td>
          {/if}
          <td><a href={keep(`${base}/t/${enc(topic)}`, { tab: 'placement', partition: String(p.partition) })} data-testid={`crossing-placement-${p.partition}`}><Icon name="topic" size={13} /> {t('crossing.placementLink')} ↗</a></td>
          {#if locked}
            <td class="acts" data-testid="crossing-gestures">
              {#if p.commit !== undefined}
                <button type="button" class="act closed" disabled aria-label={t('crossing.skipRow', { p: String(p.partition) })} title={t('crossing.locked')} data-locked data-testid={`crossing-skip-${p.partition}`}><Icon name="lock" size={13} /></button>
                <button type="button" class="act closed" disabled aria-label={t('crossing.resetRow', { p: String(p.partition) })} title={t('crossing.locked')} data-locked data-testid={`crossing-reset-${p.partition}`}><Icon name="lock" size={13} /></button>
              {/if}
            </td>
          {:else if onskip || onreset}
            <td class="acts" data-testid="crossing-gestures">
              {#if p.commit !== undefined}
                {#if onskip}
                  <button type="button" class="act" class:put aria-label={t('crossing.skipRow', { p: String(p.partition) })} title={t('crossing.skipRow', { p: String(p.partition) })} onclick={() => onskip(p.partition)} data-testid={`crossing-skip-${p.partition}`}
                    ><Icon name="send" size={13} />{#if put} {t('crossing.skipWord')}{/if}</button>
                {/if}
                {#if onreset}
                  <button type="button" class="act" class:put aria-label={t('crossing.resetRow', { p: String(p.partition) })} title={t('crossing.resetRow', { p: String(p.partition) })} onclick={() => onreset(p.partition)} data-testid={`crossing-reset-${p.partition}`}
                    ><Icon name="move" size={13} />{#if put} {t('crossing.resetWord')}{/if}</button>
                {/if}
              {/if}
            </td>
          {/if}
        </tr>
      {/each}
    </tbody>
  </table>
</div>
{#if folded}
  <p class="muted small fold" data-testid="crossing-rows-rest">
    {#if rest.length}
      {tn('crossing.rest', rest.length, { min: num(Math.min(...restLags)), max: num(Math.max(...restLags)) })}
      <button type="button" class="link" onclick={() => (open = true)} data-testid="crossing-rows-more">{t('crossing.rowsMore', { n: num(rest.length) })}</button>
    {:else}
      <button type="button" class="link" onclick={() => (open = false)} data-testid="crossing-rows-less">{t('crossing.rowsLess')}</button>
    {/if}
  </p>
{/if}

<style>
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
  .rises {
    color: var(--warn);
  }
  .spk {
    white-space: nowrap;
    text-align: right;
  }
  /* The table fits its panel from 1280 px; below that (or with greater figures) it scrolls in its own box, not the panel. */
  .scroll {
    overflow-x: auto;
  }
  .dense :global(th),
  .dense :global(td) {
    padding: 0 var(--s1);
    font-size: var(--t1);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .dense :global(th) {
    white-space: normal;
    vertical-align: bottom;
  }
  .dense :global(th.num) {
    min-width: 3.4rem;
  }
  .who {
    max-width: 16rem;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .stuck {
    display: block;
    font-size: var(--t1);
    color: var(--bad-ink);
  }
  .lagcol {
    width: 30%;
  }
  .bar {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 4rem;
    gap: var(--s1);
    align-items: center;
  }
  .track {
    position: relative;
    height: 10px;
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--layer);
  }
  .track i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--role-follower);
    transition: transform 420ms var(--ease);
  }
  .track i.ok {
    background: var(--ok);
  }
  .track i.warn {
    background: var(--warn);
  }
  .track i.bad {
    background: var(--bad);
  }
  .v {
    text-align: right;
  }
  .acts {
    display: flex;
    gap: var(--s1);
  }
  .act.put {
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .fold {
    margin: var(--s1) 0 0;
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    text-decoration: underline;
  }
</style>
