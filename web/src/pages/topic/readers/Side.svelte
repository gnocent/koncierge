<script lang="ts">
  // Beside the band of a reader: how much of what is produced it reads, then its lag now and over the period, the height in messages and
  // the colour an age.
  import { reading, span as when, type Reading } from '../../../lib/readout';
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import { pct } from '../../../lib/format';
  import { windowHelp } from '../../../lib/flow';
  import type { Cells } from '../../../lib/fil';
  import { count, DASH, hour, kilo, per, span } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { Band, Frame } from './frame';

  let { band, f, produced, lags, ages, from, step, failed }: {
    band: Band;
    f: Frame;
    produced?: number;
    /** Unread and age of the oldest (s), a column each, from `from` by `step` (s); absent: not read. */
    lags?: Cells;
    ages?: Cells;
    from: number;
    step: number;
    failed: boolean;
  } = $props();

  const g = $derived(band.reader);
  const c = $derived(band.y + band.h / 2);
  // A reader with nothing unread says it in one line, and its curve keeps the whole column.
  const low = $derived(band.low && g.from.lag !== 0);
  const big = $derived(band.h >= 150);
  // In a crowd the unit would touch the next column; the figures at the head say it.
  const crowd = $derived(!!f.sheaf || f.lines.length > 0);
  const x = $derived(f.cols.read);
  const rate = $derived(g.from.rate_unknown || g.from.type === 'share' ? null : g.from.rate);
  const short = $derived(rate !== null && !!produced && rate < produced);
  const said = $derived.by(() => {
    if (g.kind === 'stopped') return t('tread.read.none');
    if (rate === null) return t('tread.read.unmeasured');
    return produced ? t('tread.read.part', { p: pct((100 * rate) / produced) }) : t('tread.read.rate', { n: per(rate) });
  });
  // Two bars from the same edge: what is produced, what it reads of it.
  const WIDE = 108;
  const bars = $derived.by(() => {
    if (rate === null || produced === undefined) return null;
    const m = Math.max(produced, rate, 0.001);
    return { made: Math.max(2, (WIDE * produced) / m), read: Math.max(2, (WIDE * rate) / m) };
  });
  const bh = $derived(low ? 7 : 9);
  const by = $derived(c - (low ? 28 : 32));

  const lx = $derived(f.cols.lag);
  const hy = $derived(big ? band.y + 26 : band.y + (low ? 14 : 20));
  const lost = $derived(g.lost);
  const base = $derived(low ? band.y + band.h - 4 : band.y + band.h - (big ? 22 : 18));
  const high = $derived(Math.max(8, Math.min(170, base - hy - (low ? 4 : (band.low ? 20 : 24) + (lost ? 36 : 18)))));
  const x0 = $derived(low ? lx + 74 : lx);
  const most = $derived(Math.max(...(ages ?? []).map((v) => v ?? -1), -1));
  const value = $derived(g.age === null ? DASH : !g.age && g.kind === 'ok' ? t('tread.lag.upToDate') : g.age ? `${g.atLeast ? '≥ ' : ''}${span(g.age)}` : DASH);
  const tone = $derived(g.tone === 'bad' ? 'b bad' : g.tone === 'warn' ? 'b warn' : 'b');
  const unread = $derived(g.from.lag === undefined ? DASH : count(g.from.lag));
  function said2(col: number): Reading {
    const [n, old] = [lags?.[col] ?? null, ages?.[col] ?? null];
    return {
      when: when((from + col * step) * 1000, step * 1000),
      lines: [
        { key: 'lag', colour: 'var(--bad)', name: t('tread.col.lag'), value: n === null ? null : count(n) },
        { colour: 'var(--bad)', name: t('tread.col.age'), value: old === null ? null : span(old) },
      ],
    };
  }
</script>

<g>
  <title>{windowHelp('flux')}</title>
  {#if bars}
    <rect class="s-made" {x} y={by} width={bars.made} height={bh} rx="3" fill="url(#gd-produced)" />
    <rect class="s-read" {x} y={by + bh + 4} width={bars.read} height={bh} rx="3" fill="url(#tr-read)" />
    {#if bars.read < bars.made - 2}<rect class="s-left" x={x + bars.read} y={by + bh + 4} width={bars.made - bars.read} height={bh} rx="2" fill="url(#tr-left)" />{/if}
  {/if}
  <text class={short && g.kind !== 'ok' ? 'b bad' : 'b'} {x} y={c + (low ? 9 : 14)} font-size="15">{said}</text>
  {#if rate !== null}<text class="m" {x} y={c + (low ? 26 : 32)}>{t(crowd ? 'tread.read.ofCrowd' : 'tread.read.of', { read: per(rate), made: produced === undefined ? DASH : per(produced) })}</text>{/if}
</g>

<text class={tone} x={lx} y={hy} font-size={big ? 24 : 18}>{value}</text>
{#if low}
  {#if lost}
    <text class="m" x={lx} y={hy + 19}>{t('tread.toRead', { n: kilo(g.from.lag) })}</text>
    <text class="b bad" x={lx} y={hy + 35}>{t('tread.lag.erased', { n: kilo(lost) })}</text>
  {:else}
    <text class="m" x={lx} y={hy + 19}>{kilo(g.from.lag)}</text>
    <text class="m" x={lx} y={hy + 35}>{t('tread.toRead', { n: '' }).trim()}</text>
  {/if}
{:else}
  <text class="m" x={lx} y={hy + 18}><title>{t('tread.unreadHelp')}</title>{g.from.lag === 0 ? t('tread.lag.noneUnread') : t('tread.toRead', { n: unread })}</text>
  {#if lost}<text class="b bad" x={lx} y={hy + 36}>{t('tread.lag.erased', { n: kilo(lost) })}</text>{/if}
{/if}
{#if lags && ages}
  {@const top = Math.max(1000, ...lags.map((v) => v ?? 0))}
  <path class="base" d={`M${x0} ${base}H${f.cols.h1}`} />
  {@const tall = low ? band.h - 28 : high}
  <g use:reading={{ n: lags.length, x0, x1: f.cols.h1, top: base - tall, bottom: base, read: said2 }}>
    <rect x={x0} y={base - tall} width={Math.max(0, f.cols.h1 - x0)} height={Math.max(0, tall)} fill="transparent" />
    <AgedArea curve="lag" cells={lags} {ages} {x0} x1={f.cols.h1} {base} k={tall / top} />
  </g>
  {#if !low && most >= 0}
    <text class="m" x={lx} y={base + 16} font-size="12">{most <= 60 ? t('tread.lag.maxAlone', { d: span(most) }) : t('tread.lag.max', { d: span(most), time: hour(from + (ages.indexOf(most) + 0.5) * step) })}</text>
  {/if}
{:else if failed}
  <text class="m" x={x0} y={base} font-size="12">{t('tread.lag.failed')}</text>
{/if}

<style>
  .s-made {
    stroke: var(--series-1);
    stroke-width: 0.8;
  }
  .s-read {
    stroke: var(--series-2);
    stroke-width: 0.8;
  }
  .s-left {
    stroke: var(--bad);
    stroke-width: 0.8;
  }
  .base {
    stroke: var(--border-strong);
  }
</style>
