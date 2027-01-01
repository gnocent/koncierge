<script lang="ts">
  // Under the path of a write, on one scale of time, with the frieze of the other screens: the duration of a write step by step (the step in cause
  // in amber from the moment it exceeds), the threads that are busy, the batches written. The pointer dates what it reads; a click lays the instant.
  import Frieze from '../../../components/group/draw/Frieze.svelte';
  import type { FriezeBand, FriezeBox, FriezeHole } from '../../../components/group/draw/frieze.types';
  import { bytes, num, pct, written } from '../../../lib/format';
  import { TINTS } from '../../../lib/groupDraw';
  import { when } from '../../../lib/groupSay';
  import type { ReadLine } from '../../../lib/readout';
  import { t, tn } from '../../../lib/i18n';
  import type { WriteBroker, WriteStep, Writes } from '../../../lib/api/writes';
  import { duration } from '../../../lib/writes/said';
  import { writeColumn, writeShapes } from '../../place/map/writeTime';
  import type { Grid } from '../../../lib/api/flow';
  import { bandsOf } from './writeBands';

  let { broker, writes, grid, from, to, n, now, live = false, mute, h, at = $bindable(null) }: {
    broker: WriteBroker;
    writes: Writes;
    /** The series of the broker over the period; null: not read. */
    grid: Grid | null;
    from: number;
    to: number;
    n: number;
    now: number;
    /** The period ends now, not at a date. */
    live?: boolean;
    mute: { since: number | null } | null;
    h: number;
    at?: number | null;
  } = $props();

  const step = $derived((to - from) / n);
  const model = $derived(bandsOf(grid, broker, { from, step, n }, live));
  const limit = $derived(typeof writes.limit_ms === 'number' && writes.limit_ms > 0 ? writes.limit_ms : 20);
  const col = $derived(at ?? n - 1);
  const slow = $derived(broker.state === 'slow');
  const STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];
  const said = (v: number | null | undefined) => (v === null || v === undefined ? '–' : pct(v * 100));
  const rate = (v: number | null | undefined) => (v === null || v === undefined ? '–' : written(v, v < 10 ? 1 : 0));
  const column = $derived(writeColumn(model.lines, col));
  const sinceAt = $derived(typeof broker.since === 'number' && slow ? broker.since : null);

  const bands = $derived.by((): FriezeBand[] => {
    const rest = at === null;
    const oneLot = broker.messages_per_lot;
    return [
      {
        id: 'write', icon: 'stopwatch', name: t('wr.bands.write'), sub: t('wr.bands.write.sub'), part: 1.25,
        rows: [
          { name: t(rest ? 'wr.bands.now' : 'wr.bands.at'), values: [duration(rest ? broker.mean_ms : column?.total) ?? '–'], level: slow && rest ? 'warn' : undefined },
          { name: t('wr.bands.usual'), values: [duration(broker.usual_ms) ?? '–'] },
          { name: t('wr.bands.p99'), values: [duration(broker.p99_ms) ?? '–'] },
        ],
        read: () => [
          ...STEPS.flatMap((s): ReadLine[] => (model.lines.cols[col]?.steps[s] == null ? [] : [{ key: s, colour: TINTS.produced, name: t(`wr.step.${s}`), value: duration(model.lines.cols[col]!.steps[s]) ?? '–' }])),
          ...(column?.total == null ? [] : [{ key: 'total', colour: TINTS.produced, name: t('wr.bands.total'), value: duration(column.total) ?? '–' }]),
        ],
      },
      {
        id: 'threads', icon: 'gauge', name: t('wr.bands.threads'), sub: t('wr.bands.threads.sub'), part: 1,
        rows: [
          { name: t('wr.bands.requests'), values: [said(model.requests[col])] },
          { name: t('wr.bands.network'), values: [said(model.network[col])] },
          { name: t('wr.bands.queued'), values: [rest && typeof broker.queue_size === 'number' ? written(broker.queue_size, 0) : '–'] },
        ],
        read: () => [
          { key: 'requests', colour: TINTS.cpu, name: t('wr.bands.requests'), value: model.requests[col] == null ? null : said(model.requests[col]) },
          { key: 'network', colour: TINTS.plain, name: t('wr.bands.network'), value: model.network[col] == null ? null : said(model.network[col]) },
        ],
      },
      {
        id: 'lots', icon: 'messages', name: t('wr.bands.lots'), sub: t('wr.bands.lots.sub'), part: 1,
        rows: [
          { name: t('wr.bands.perSecond'), values: [rest && typeof broker.lots === 'number' ? rate(broker.lots) : rate(model.lots[col])] },
          { name: t('wr.bands.oneLot'), values: [typeof oneLot === 'number' ? tn('wr.path.messages', oneLot, { n: written(oneLot, 1, oneLot % 1 ? 1 : 0) }) : '–'] },
          { name: '', values: [typeof broker.bytes_per_lot === 'number' ? bytes(broker.bytes_per_lot) : ''] },
        ],
        read: () => [{ key: 'lots', colour: TINTS.produced, name: t('wr.bands.perSecond'), value: model.lots[col] == null ? null : rate(model.lots[col]) }],
      },
    ];
  });

  const holes = $derived.by((): FriezeHole[] => {
    const out: FriezeHole[] = [];
    const none = (id: string, words: string) => out.push({ from, to, bands: [id], words });
    if (!model.steps) none('write', t('wr.bands.noSteps'));
    if (!model.threads) none('threads', t('wr.bands.noThreads'));
    if (!model.lots.some((v) => v !== null)) none('lots', t('wr.bands.noLots'));
    if (mute?.since) out.push({ from: mute.since, to, bands: ['write', 'threads', 'lots'] });
    return out;
  });
</script>

{#snippet band(id: string, { y, h: bh, F }: FriezeBox)}
  {#if id === 'write'}
    {@const top = y + 10}
    {@const base = y + bh - 6}
    {@const k = (base - top) / model.scale}
    {@const shapes = writeShapes(model.lines, { x0: F.a, x1: F.b, base, k, below: 0, bytesMax: 0, fault: slow ? broker.step : undefined, amberFrom: model.since })}
    {@render F.level(top, `${written(model.scale, 0)}\u00a0ms`)}
    {@render F.base(base)}
    {#each shapes.stack as s, i (i)}
      <path d={s.area} fill={s.amber ? 'url(#wp-warn)' : s.step === 'total' ? 'url(#wp-leader)' : `url(#wp-${s.step})`} />
      <path d={s.line} fill="none" stroke={s.amber ? 'var(--warn)' : 'var(--series-1)'} stroke-width={s.amber ? 1.6 : 0.8} />
    {/each}
    {#if limit <= model.scale}
      <path class="limit warn" d="M{F.a} {base - limit * k}H{F.b}" />
      <text class="ink halo" x={F.a + 6} y={base - limit * k - 5} font-size="12">{t('wr.bands.alert', { ms: duration(limit) ?? '' })}</text>
    {/if}
    {#if sinceAt !== null && sinceAt >= from && sinceAt <= to}
      <text class="ink halo b" x={F.x(sinceAt) - 8} y={top + 14} text-anchor="end" font-size="13" data-testid="write-bands-since">{t('wr.top.since', { time: when(sinceAt / 1000, now / 1000) })}</text>
    {/if}
  {:else if id === 'threads'}
    {@const top = y + 10}
    {@const base = y + bh - 6}
    {@render F.level(top, '100\u00a0%')}
    {@render F.base(base)}
    <path class="limit" style="stroke: var(--warn)" d="M{F.a} {base - 0.8 * (base - top)}H{F.b}" />
    <path class="limit" style="stroke: var(--bad)" d="M{F.a} {base - 0.9 * (base - top)}H{F.b}" />
    <text class="ink halo" x={F.a + 6} y={base - 0.8 * (base - top) + 14} font-size="12">{t('wr.bands.alerts', { warn: 80, bad: 90 })}</text>
    {@render F.curve(model.requests, base, base - top, 1, { paint: 'cpu', key: 'requests' })}
    {@render F.curve(model.network, base, base - top, 1, { paint: 'plain', key: 'network' })}
  {:else}
    {@const top = y + 10}
    {@const base = y + bh - 6}
    {#if model.lotsMax > 0}
      {@render F.level(top, `${num(Math.round(model.lotsMax / 10) * 10)}/s`)}
      {@render F.curve(model.lots, base, base - top, model.lotsMax, { paint: 'produced', key: 'lots' })}
    {/if}
    {@render F.base(base)}
  {/if}
{/snippet}

<div data-testid="broker-write-bands">
  <Frieze label={t('wr.bands.label')} {from} end={to} {now} {n} bind:at {bands} {band} {h} {holes} />
</div>

<style>
  .limit {
    fill: none;
    stroke-width: 1.3;
  }
  .warn {
    stroke: var(--warn);
  }
  .ink {
    fill: var(--warn-ink);
  }
  .b {
    font-weight: 600;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4px;
    stroke-linejoin: round;
  }
</style>
