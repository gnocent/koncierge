<script lang="ts">
  // The families, the topics or the groups over the period of the band (v28, view « Temporel » of their lists): a row each, the columns of the period
  // (`periodColumns`), one measure (size, produced, read, lag) read by `org-heat`. The rhythm (size, produced, read) is on the scale B of
  // each row, around its median; the lag on the scale A in time, the same thresholds for every row, which turns the messages into a
  // delay at the mean read rate of the row over the period (`rate_ref`). The growth (bytes gained or lost by column, signed) is on one symmetric
  // scale for every row, the rows classed by the growth of the period, the folded row between the growths and the falls. The 48 rows of the greatest mean, then one that folds the others.
  import { untrack } from 'svelte';
  import { api, type OrgHeat, type OrgHeatRow, type OrgMeasure } from '../lib/api';
  import { rateWords } from '../lib/flow';
  import { bytes, bytesFit, duration, num } from '../lib/format';
  import { growthScale, maxAbs, signed } from '../lib/growthScale';
  import { cruiseScale, delayScale, hourWhen, lastValue, median, spanWords } from '../lib/heat';
  import { lagSeconds } from '../lib/lagtime';
  import { t, tn, type Key } from '../lib/i18n';
  import { periodColumns } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import { bytesPerSecond } from '../lib/volume';
  import Heat, { type HeatRow, type Said } from './Heat.svelte';

  let {
    cluster,
    of,
    by,
    unit,
    at,
    win,
    filters,
    href,
  }: {
    cluster: string;
    of: 'families' | 'topics' | 'groups';
    by: OrgMeasure;
    /** Bytes a second for what is produced and read; not at a past date. */
    unit: 'msg' | 'bytes';
    at: number | undefined;
    win: string | null;
    /** The filters of the list that the route takes: name, family, team, tag. */
    filters: { q?: string; family?: string; team?: string; tag?: string };
    /** Where a row leads: a family opens its topics in the same view, a topic its page. */
    href: (name: string) => string;
  } = $props();

  const EVERY_MS = 60_000;
  // The key of the row that folds the others: a star is not in the name of a topic, nor of a family.
  const FOLD = '*fold*';
  const bytesRate = $derived(unit === 'bytes' && (by === 'produced' || by === 'read'));
  const growth = $derived(by === 'growth');

  const poll = new Poll();
  let grid = $state.raw<OrgHeat | null>(null);
  const asked = $derived(JSON.stringify([cluster, of, by, bytesRate, at ?? null, win, filters]));
  $effect(() => {
    const [c, o, b, bytesToo, d, w, f] = JSON.parse(asked) as [string, 'families' | 'topics' | 'groups', OrgMeasure, boolean, number | null, string | null, typeof filters];
    untrack(() => {
      const { cols, step } = periodColumns(w);
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.orgHeat(c, { of: o, by: b, unit: bytesToo ? 'bytes' : undefined, cols, from: to - cols * step * 1000, to, ...f }, d ?? undefined, signal);
          if (!signal.aborted) grid = r;
        },
        d === null,
        EVERY_MS,
      );
    });
    return () => poll.stop();
  });
  // Over 7 and 15 days the server makes the answer once, which takes some seconds, then keeps it: the first time says so.
  const period = $derived(periodColumns(win));
  const longWindow = $derived(period.step >= 7200 && at === undefined);
  const days = $derived(Math.round((period.cols * period.step) / 86400));
  // The answer is of the question asked: between two the last one stays in place of a flash.
  const current = $derived(grid && grid.of === of && grid.by === by && !!grid.estimated === bytesRate ? grid : null);

  const text = (n: number) => (by === 'size' || growth ? (of === 'groups' ? tn('unit.partitions', Math.round(n)) : bytes(n)) : by === 'lag' ? tn('unit.messages', Math.round(n)) : bytesRate ? `≈ ${bytesPerSecond(n)}` : rateWords(n));
  // The figures at the right of the rows are compared with each other: bytes in one unit, the one of the largest (the bubbles keep the exact figure).
  const lasts = $derived([...(current?.rows ?? []), ...(current?.rest ? [current.rest] : [])].map((r) => lastValue(r.cells)));
  const fit = $derived(by === 'size' && of !== 'groups' ? bytesFit(lasts) : bytesRate ? bytesFit(lasts, '/s') : null);
  const valueText = (n: number) => (!fit ? text(n) : bytesRate ? `${fit(n).startsWith('<') ? '' : '≈ '}${fit(n)}` : fit(n));
  /** The exact figure of a value written in the common unit, written as `bytes` does it for a figure alone: its bubble. */
  const valueTip = (n: number | undefined) => (!fit || n === undefined ? undefined : bytesRate ? `≈ ${bytesPerSecond(n)}` : bytes(n));
  /** A lag as a delay, at the rate of its row; the word when the row reads nothing. */
  const delayOf = (lag: number, rate: number | null | undefined) => {
    const s = lagSeconds(lag, rate);
    return s === null ? null : s < 1 ? `< 1 s` : duration(s * 1000);
  };
  const rowScale = (cells: (number | null)[]) => {
    const med = median(cells);
    return cruiseScale(med, t('otime.median', { v: text(med) }));
  };

  const rowOf = (r: OrgHeatRow): HeatRow => {
    const last = lastValue(r.cells);
    const lag = by === 'lag';
    const rate = lag ? (r.rate_ref ?? null) : null;
    const noRate = lag && !(rate && rate > 0);
    if (growth) return growthRow(r.name, r.cells, r.mean, r.share, { aria: t('otime.row', { name: r.name }), sub: of === 'families' && r.topics ? tn('flow.topicCount', r.topics) : undefined, href: href(r.name) });
    const sub = of === 'families' && r.topics ? tn('flow.topicCount', r.topics) : undefined;
    return {
      key: r.name,
      label: r.name,
      sub,
      title: r.name,
      aria: t('otime.row', { name: r.name }),
      cells: noRate ? null : r.cells,
      na: noRate ? t('otime.noRate') : undefined,
      // Without a rate there is no time to tell, the messages stay and `na` says why.
      value: last === undefined ? undefined : lag && !noRate ? `${text(last)} · ≈ ${delayOf(last, rate) ?? '—'}` : valueText(last),
      valueTip: valueTip(last),
      scale: noRate ? undefined : lag ? delayScale(rate as number) : rowScale(r.cells),
      href: href(r.name),
      state: r.state,
      usual: r.usual ? { figure: r.usual.rate, unit: 'rate' } : undefined,
    };
  };
  /** A row of the growth: its figure is the growth of the period (signed), then its part of the growth of the rows that grew. */
  const growthRow = (key: string, cells: (number | null)[], total: number, share: number | undefined, more: Partial<HeatRow>): HeatRow => ({
    key,
    label: key,
    title: key,
    aria: key,
    cells,
    value: `${signed(total, bytes)}${share && total > 0 ? ` · ${share < 0.005 ? '<1' : num(Math.round(share * 100))} %` : ''}`,
    valueTip: undefined,
    scale: growthScale(top, bytes),
    ...more,
  });
  const foldOf = (g: OrgHeat): HeatRow => {
    const rest = g.rest!;
    if (growth) {
      const what = tn((of === 'families' ? 'otime.growth.others.families' : 'otime.growth.others.topics'), rest.count);
      const total = rest.cells.reduce<number>((n, v) => n + (v ?? 0), 0);
      return { ...growthRow(FOLD, rest.cells, total, rest.share, { label: what, title: what, aria: what, fold: true }) };
    }
    const last = lastValue(rest.cells);
    const lag = by === 'lag';
    const noRate = lag && !(rest.rate_ref && rest.rate_ref > 0);
    const what = tn((of === 'topics' ? 'otime.others.topics' : of === 'groups' ? 'otime.others.groups' : 'otime.others.families'), rest.count);
    return {
      key: FOLD,
      label: what,
      title: what,
      aria: what,
      cells: noRate ? null : rest.cells,
      na: noRate ? t('otime.noRate') : undefined,
      value: last === undefined ? undefined : lag && !noRate ? `${text(last)} · ≈ ${delayOf(last, rest.rate_ref) ?? '—'}` : valueText(last),
      valueTip: valueTip(last),
      scale: noRate ? undefined : lag ? delayScale(rest.rate_ref as number) : rowScale(rest.cells),
      fold: true,
    };
  };
  // The one scale of the growth: its last step is the greatest figure of a drawn row.
  const top = $derived(maxAbs((current?.rows ?? []).map((r) => r.cells)));
  const rows = $derived.by(() => {
    if (!current) return [];
    const list = current.rows.map(rowOf);
    if (current.rest) list.splice(growth ? Math.min(current.rest.after ?? list.length, list.length) : list.length, 0, foldOf(current));
    return list;
  });
  // What the bubble compares a cell with: the median of the row, or the rate that turns its lag into a delay.
  const refs = $derived(
    new Map<string, { median: number; rate: number | null }>([
      ...(current?.rows ?? []).map((r) => [r.name, { median: median(r.cells), rate: r.rate_ref ?? null }] as const),
      ...(current?.rest ? [[FOLD, { median: median(current.rest.cells), rate: current.rest.rate_ref ?? null }] as const] : []),
    ]),
  );

  function describe(row: HeatRow, i: number, v: number): Said {
    const ref = refs.get(row.key);
    const when = hourWhen(current?.from ?? 0, current?.step ?? 3600, i);
    if (by === 'lag') {
      const d = delayOf(v, ref?.rate);
      return { title: row.title, when, value: d ? t('otime.lagValue', { n: tn('unit.messages', Math.round(v)), d }) : tn('unit.messages', Math.round(v)) };
    }
    if (growth) return { title: row.title, when, value: `${t('org.by.growth')} : ${signed(v, bytes)}` };
    const med = ref?.median ?? 0;
    const gap = med > 0 ? `${v >= med ? '+' : '−'}${num(Math.round((Math.abs(v - med) / med) * 100))} %` : '';
    return { title: row.title, when, value: `${text(v)}${gap ? ` · ${t('otime.gap', { gap })}` : ''}` };
  }

  // The legend of the rhythm is read on a row: its middle says that the median is that of the row; the lag has the thresholds of every row.
  const scale = $derived(growth ? growthScale(top, bytes) : by === 'lag' ? delayScale(1) : cruiseScale(0, t('otime.medianRow')));
  const what = (m: OrgMeasure) => t((of === 'groups' ? `otime.whatg.${m}` : `otime.what.${m}`) as Key);
</script>

<section class="otime" data-testid="org-time" data-of={of} data-by={by} data-rows={current?.rows.length ?? ''} data-others={current?.rest?.count ?? 0}>
  <p class="note muted small" data-testid="org-time-note">
    {what(by)}{#if current} · {t('otime.tile', { step: duration(current.step * 1000), span: spanWords(current.cols * current.step) })}{/if}
    {#if bytesRate} · {t('otime.estimated')}{/if}
    {#if current?.computed_at && longWindow && Date.now() - current.computed_at >= 60_000} · <span data-testid="org-time-age">{t('otime.age', { d: duration(Date.now() - current.computed_at) })}</span>{/if}
  </p>
  {#if poll.status === 'failed' && !current}
    <p class="muted none" data-testid="org-time-error">{t('common.error', { msg: poll.message })}</p>
  {:else if !current && longWindow}
    <p class="muted loading none" data-testid="org-time-computing">{tn('otime.computing', days)}</p>
  {:else if !current}
    <p class="muted loading none">{t('common.loading')}</p>
  {:else if !current.rows.length}
    <p class="muted none" data-testid="org-time-none">{t('otime.none')}</p>
  {:else}
    <Heat
      blocks={[{ key: 'all', rows }]}
      {scale}
      from={current.from}
      step={current.step}
      hours={current.cols}
      label={t('otime.label', { what: what(by) })}
      legend={growth ? t('otime.legend.growth') : by === 'lag' ? t('otime.legend.lag') : t('otime.legend.rhythm')}
      {describe}
      noHistoryText={(n) => t('otime.noHistory', { d: duration(n * current!.step * 1000) })}
      testid="heat-org"
      labelRem={12}
      valueRem={by === 'lag' ? 11 : growth ? 9.5 : 7}
      rowPx={11} />
    <p class="muted small said" data-testid="org-time-said">
      {t(growth ? (current.total > current.rows.length ? 'otime.said.growth' : 'otime.said.growthAll') : 'otime.said', { shown: num(current.rows.length), total: num(current.total) })}
      {#if current.rest}{t(growth ? 'otime.foldSaid.growth' : 'otime.foldSaid', { n: num(current.rest.count) })}{/if}
    </p>
  {/if}
</section>

<style>
  .note,
  .said {
    margin: var(--s1) 0 var(--s2);
  }
  .said {
    margin: var(--s2) 0 0;
  }
  .none {
    margin: var(--s1) 0;
  }
</style>
