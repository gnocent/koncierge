<script lang="ts">
  // The thread of a topic (Résumé, `view=fil`): the Flux lane on the shared axis of time, with the produced rate and the reader followed.
  // Nothing is read here: the page gives the flow (with its series) and the usual of the hour; the reader comes from the address.
  import type { Snippet } from 'svelte';
  import Fil from '../../components/fil/Fil.svelte';
  import FilBand from './FilBand.svelte';
  import LaneFlux from '../../components/fil/LaneFlux.svelte';
  import LaneRows, { type Row } from '../../components/fil/LaneRows.svelte';
  import Lane from '../../components/fil/Lane.svelte';
  import LaneTapis from '../../components/fil/LaneTapis.svelte';
  import LaneReservoir from '../../components/fil/LaneReservoir.svelte';
  import type { CurvePoint, Flow, TopicDetail, TopicTimeline } from '../../lib/api';
  import type { RateWindow } from '../../lib/flow';
  import { topicBand } from '../../lib/topicFilBand';
  import type { FilReading } from '../../components/fil/context';
  import { resample, type Cells, type Win } from '../../lib/fil';
  import { bytes, bytesFit, duration, pct, rate, shortDate, shortTime } from '../../lib/format';
  import { levelOf } from '../../lib/level';
  import { shortCount } from '../../lib/shortCount';
  import { prefs } from '../../lib/prefs.svelte';
  import { delayScale, zeroScale } from '../../lib/heat';
  import { t, tn } from '../../lib/i18n';
  import { partitionsOf, topicFil, foldReaders, type Reader, type TopicFil } from '../../lib/topicFil';
  import { api } from '../../lib/api';
  import { href, router } from '../../lib/router.svelte';

  let {
    cluster, flow, name, reader, at, usualPts, timeline = null,
    tools, topic, oneCopyBytes, base, keep, producedOver, mute = false, trend, total = [],
    sizePts = [], sizeBusy = false, sizeError, onSizeRetry,
  }: {
    /** The tools of the page (critical mark, shortcuts), put on the row of the line of identity. */
    tools?: Snippet;
    cluster: string; flow: Flow | null; name: string; reader: string | null; at: number | undefined; usualPts: CurvePoint[]; timeline?: TopicTimeline | null;
    /** For the band above the thread: the topic, the bytes of one copy, the links, the window of the produced rate, the silent source, the direction and the produced rate added up by column. */
    topic: TopicDetail; oneCopyBytes: number | undefined; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string;
    producedOver: RateWindow; mute?: boolean; trend?: 'up' | 'down' | 'flat'; total?: (number | null)[];
    /** For the reservoir lane: the size series of the topic (every replica), its read in progress, its error and the retry. */
    sizePts?: CurvePoint[]; sizeBusy?: boolean; sizeError?: string; onSizeRetry?: () => void;
  } = $props();

  // At a past date the bytes produced are read from `topic_est` around it (the 12 columns of the hour before); without a series, none.
  let estBytes = $state.raw<(number | null)[] | null>(null);
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    estBytes = null;
    if (d === undefined) return;
    const ctrl = new AbortController();
    api.grid(c, 'topic_est', { keys: [n] }, d - 3600_000, d, 12, d, ctrl.signal).then(
      (g) => { if (!ctrl.signal.aborted) estBytes = g.rows.find((r) => r.key === n)?.cells ?? null; },
      () => {},
    );
    return () => ctrl.abort();
  });
  const tfFlow = $derived(flow ? topicFil(flow, name, reader) : null);
  // Reading: the flow came without series (just after the switch to this view) and does not say they are unavailable. No flow at
  // all is a read that failed: the page shows this pane only once the topic and its flow have been asked together.
  const reading = $derived(!!flow && flow.series_unavailable !== true && (flow.series_from === undefined || flow.series_step === undefined));
  const fluxOk = $derived(!!tfFlow && !tfFlow.seriesUnavailable && tfFlow.cols > 0 && tfFlow.step > 0);
  // The window of the timeline (read apart): the thread falls back on it when the flow gives no series.
  const tlWin = $derived.by<Win | null>(() => {
    const cols = Math.max(0, ...(timeline?.items ?? []).map((it) => it.produced.length));
    return timeline && timeline.step > 0 && cols > 0 ? { from: timeline.from / 1000, step: timeline.step, cols } : null;
  });
  // No flow series and no timeline: the message alone. No flow series but a timeline: the lanes of the partitions and of the reservoir stand, the flux lane says it is unavailable.
  const fluxDown = $derived(!reading && !fluxOk && tlWin !== null);
  const unavailable = $derived(!reading && !fluxOk && tlWin === null);
  const win = $derived<Win>(fluxOk && tfFlow ? { from: tfFlow.from, step: tfFlow.step, cols: tfFlow.cols } : (tlWin ?? { from: tfFlow?.from ?? 0, step: tfFlow?.step || 1, cols: tfFlow?.cols ?? 0 }));
  // The thread read: the flow's own, or (flow without series) the readers by name and their figures of the moment, with no cell.
  const tf = $derived.by<TopicFil | null>(() => {
    if (fluxOk || reading) return tfFlow;
    if (tfFlow) return { ...tfFlow, from: win.from, step: win.step, cols: win.cols };
    if (!tlWin) return null;
    const groups = topic.groups ?? [];
    const readers: Reader[] = groups.map((g) => ({ group: g, read: [], lag: [], rateNow: null, lagNow: null, lagSecondsNow: null }));
    return { from: tlWin.from, step: tlWin.step, cols: tlWin.cols, produced: [], readers, selected: reader && groups.includes(reader) ? reader : (groups[0] ?? null), seriesUnavailable: true };
  });
  const followed = $derived(tf?.readers.find((r) => r.group === tf.selected) ?? null);
  const none = $derived<Cells>([]);
  // The lane of the readers: one row per consumer group, tinted by its lag as a delay at its own read rate (the scale of the lens for the followed one).
  let unfolded = $state(false);
  const folded = $derived(tf ? foldReaders(tf, unfolded ? Infinity : undefined) : null);
  const readerHref = (g: string) => href(router.path, { ...Object.fromEntries(router.query), reader: g });
  // The usual rate by hour, put on the columns of the window: live only.
  const usual = $derived.by<Cells | null>(() => {
    if (at !== undefined || unavailable || reading || !usualPts.length) return null;
    const first = Math.min(...usualPts.map((p) => p.t));
    const hours: Cells = [];
    for (const p of usualPts) hours[Math.round((p.t - first) / 3600)] = p.v;
    return resample(Array.from(hours, (v) => v ?? null), first, 3600, win);
  });
  // The lag in messages is coloured as a delay at the rate the reader reads at (its mean over the window).
  const refRate = $derived.by(() => {
    const vals = (followed?.read ?? []).filter((v): v is number => v != null && v > 0);
    return vals.length ? vals.reduce((a, v) => a + v, 0) / vals.length : null;
  });
  const scale = $derived(refRate ? delayScale(refRate) : zeroScale());
  const lagWordsOf = (r: Reader) => {
    if (r.lagNow === 0 || r.lagSecondsNow === 0) return t('topic.fil.upToDate');
    if (r.lagSecondsNow !== null) return duration(r.lagSecondsNow * 1000);
    return r.lagNow === null ? '—' : tn('flow.lag', r.lagNow);
  };
  const toneOfStep = (cls: string): Row['tone'] => { const n = Number(cls.slice(1)); return n >= 39 ? 'bad' : n >= 20 ? 'warn' : ''; };
  // Each reader is tinted at its own read rate (its mean over the window, else its rate of the moment): a slow reader does not look healthy at the pace of the followed one.
  const scaleOf = (r: Reader) => {
    const vals = r.read.filter((v): v is number => v != null && v > 0);
    const rt = vals.length ? vals.reduce((a, v) => a + v, 0) / vals.length : (r.rateNow ?? 0);
    return rt > 0 ? delayScale(rt) : zeroScale();
  };
  const toneOf = (r: Reader): Row['tone'] => (r.lagNow ? toneOfStep(scaleOf(r).cls(r.lagNow)) : '');
  const readerRows = $derived<Row[]>(
    (folded?.rows ?? []).map((r) => ({
      id: r.group,
      label: r.group,
      cells: r.lag,
      href: readerHref(r.group),
      selected: r.group === tf?.selected,
      now: `${r.rateNow === null ? '—' : t('rate.read', { n: rate(r.rateNow) })} · ${lagWordsOf(r)}`,
      tone: toneOf(r),
      cls: scaleOf(r).cls,
    })),
  );
  const foldedBand = $derived.by(() => {
    const o = folded?.others;
    if (!o || o.count === 0) return null;
    if (o.upToDate || !o.worst) return { label: t('topic.fil.readersMoreUpToDate', { n: o.count }) };
    return { label: t('topic.fil.readersMoreWorst', { n: o.count, d: lagWordsOf(o.worst) }), tone: toneOf(o.worst) };
  });
  const readerAt = (col: number): FilReading[] => {
    const v = followed?.lag[col];
    return followed && v != null ? [{ label: followed.group, value: v === 0 ? t('topic.fil.upToDate') : tn('flow.lag', v), tone: v > 0 ? toneOfStep(scale.cls(v)) : '' }] : [];
  };
  const lagWords = $derived.by(() => {
    if (!followed) return '—';
    if (followed.lagNow === 0 || followed.lagSecondsNow === 0) return t('topic.fil.upToDate');
    if (followed.lagSecondsNow !== null) return duration(followed.lagSecondsNow * 1000);
    return followed.lagNow === null ? '—' : tn('flow.lag', followed.lagNow);
  });
  const producedNow = $derived.by(() => {
    const c = tf?.produced ?? [];
    for (let i = c.length - 1; i >= 0; i--) if (c[i] != null) return c[i] as number;
    return null;
  });
  // Short forms for the note of the maximum: «3,46 M msg», and the hour alone (with the day only when the window is longer than 24 h).
  const fmtLagShort = (n: number) => `${shortCount(n, prefs.lang)} msg`;
  const fmtWhenShort = (c: number) => {
    const ms = (win.from + c * win.step) * 1000;
    return win.cols * win.step > 86400 ? `${shortDate(ms)} ${shortTime(ms)}` : shortTime(ms);
  };
  // The partitions on the same columns: one line each, or bands of quantiles beyond 60 of them.
  const parts = $derived(timeline ? partitionsOf(timeline, win) : null);
  const tapis = $derived.by(() => {
    if (!parts || !parts.total) return null;
    const rows = parts.bands
      ? parts.bands.map((b) => ({ id: `b${b.lo}`, label: t('topic.fil.partBand', { lo: String(b.lo), hi: String(b.hi), n: String(b.count) }), cells: b.cells, now: b.now }))
      : parts.rows.map((r) => ({ id: `p${r.partition}`, label: `p${r.partition}`, cells: r.cells, now: r.now }));
    const note = parts.share === null ? '' : t('topic.fil.partShare', { ids: parts.heavy.map((p) => `p${p}`).join(', '), n: String(Math.round(parts.share * 100)) });
    return { rows, note };
  });
  // The reservoir: the size of a copy on the columns (the mean of the points of a column), its limit and the age of its oldest message.
  const sizeCells = $derived.by<Cells>(() => {
    const sum: number[] = [], n: number[] = [];
    for (const p of sizePts) {
      const c = Math.floor((p.t - win.from) / win.step);
      if (c >= 0 && c < win.cols) { sum[c] = (sum[c] ?? 0) + p.v; n[c] = (n[c] ?? 0) + 1; }
    }
    // `topic_bytes` adds up every replica; the lane shows one copy, as retention.bytes counts it.
    const copies = topic?.summary.replication || 1;
    return Array.from({ length: win.cols }, (_, c) => (n[c] ? sum[c] / n[c] / copies : null));
  });
  const ret = $derived(topic?.retention);
  // « No size limit » is said only when it is known: live, the retention is there with its partitions and sets no size.
  const noLimit = $derived(at === undefined && !!ret && ret.partitions.length > 0 && ret.set_bytes <= 0);
  // retention.bytes holds per partition: the limit of the topic is that of one partition times their number. Live only.
  const limitBytes = $derived(at === undefined && ret && ret.set_bytes > 0 && ret.partitions.length ? ret.set_bytes * ret.partitions.length : null);
  const retentionMs = $derived(ret && ret.set_ms > 0 ? ret.set_ms : null);
  // The oldest message of the topic is that of its oldest partition.
  const oldest = $derived.by(() => {
    const a = (ret?.partitions ?? []).flatMap((p) => (p.age_min_ms !== undefined && p.age_max_ms !== undefined ? [p] : []));
    return a.length ? { minMs: Math.max(...a.map((p) => p.age_min_ms as number)), maxMs: Math.max(...a.map((p) => p.age_max_ms as number)) } : null;
  });
  const sizeNow = $derived([...sizeCells].reverse().find((v) => v != null) ?? null);
  const ageLabel = $derived.by(() => {
    if (!oldest) return '';
    const age = oldest.maxMs - oldest.minMs < 3600_000 ? duration((oldest.minMs + oldest.maxMs) / 2) : `${duration(oldest.minMs)} – ${duration(oldest.maxMs)}`;
    return retentionMs ? t('topic.fil.resAgeOf', { age, ret: duration(retentionMs) }) : t('topic.fil.resAge', { age });
  });
  // The band reads the present: it stands even while the series are read or unavailable (no flow at all: no reader, nothing followed).
  const band = $derived(
    topicBand({
      summary: topic.summary, retention: topic.retention, oneCopyBytes, past: at !== undefined, estBytes, parts: parts ?? partitionsOf(null),
      fil: tf ?? { from: 0, step: 1, cols: 0, produced: [], readers: [], selected: null, seriesUnavailable: true },
    }),
  );
  const spark = $derived(timeline && total.filter((v) => v !== null).length > 1 ? { cells: total, from: timeline.from / 1000, step: timeline.step } : null);
  const labels = $derived({ produced: t('topic.fil.produced'), read: t('topic.fil.read'), usual: t('topic.fil.usual'), lag: t('topic.fil.lag'), lagMax: t('topic.fil.lagMax'), noData: t('topic.fil.noData'), title: t('topic.fil.title'), usualLive: t('topic.fil.usualLive'), zoneLocal: t('topic.fil.zoneLocal'), zoneUtc: t('topic.fil.zoneUtc'), noReader: t('topic.fil.noReaderDraw') });
</script>

<FilBand {tools} {band} {topic} parts={parts ?? partitionsOf(null)} {base} {name} {keep} {at} {producedOver} {mute} {trend} {spark} cap={levelOf(topic.summary).niveau} />

<section class="thread" data-testid="topic-fil">
  {#if reading}
    <p class="muted unavailable" data-testid="fil-reading">{t('topic.fil.reading')}</p>
  {:else if unavailable}
    <p class="muted unavailable" data-testid="fil-unavailable">{t('topic.fil.unavailable')}</p>
  {:else if tf}
    <Fil {win} live={at === undefined} nowLabel={t('topic.fil.now')} label={t('topic.fil.label')}>
      <!-- What is produced stands above the axis of the lag, what is read below: the partitions (produced rate) come before the Flux lane. -->
      {#if tapis}
        <LaneTapis
          rows={tapis.rows}
          note={tapis.note}
          title={t('topic.fil.partTitle')}
          barsLabel={t('topic.fil.partBars')}
          tintLabel={t('topic.fil.partTint')}
          fmtRatio={(x) => `×${new Intl.NumberFormat(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { maximumFractionDigits: 1 }).format(x)}`}
          noData={t('topic.fil.noData')}
          fmt={(v) => `${rate(v)} msg/s`}
          order={-1}
          testid="fil-partitions"
          rowTestid="fil-partition-row"
        />
      {/if}
      {#if fluxDown}
        <Lane title={t('topic.fil.title')} testid="fil-flux" height={32}>
          <p class="muted unavailable" data-testid="fil-unavailable">{t('topic.fil.unavailable')}</p>
        </Lane>
      {:else}
      <LaneFlux
        produced={tf.produced}
        read={followed?.read ?? none}
        lag={followed?.lag ?? none}
        {usual}
        {scale}
        {refRate}
        live={at === undefined}
        noReader={!tf.readers.length}
        unit="msg/s"
        fmtRate={rate}
        fmtLag={(n) => (n === 0 ? t('topic.fil.upToDate') : tn('flow.lag', n))}
        {fmtLagShort}
        {fmtWhenShort}
        fmtSpan={(s) => duration(s * 1000)}
        {labels}
      >
        {#snippet present()}
          <div class="box produced" data-testid="fil-now-produced">
            <span class="cap">{t('topic.fil.produced')}</span>
            <b>{producedNow === null ? '—' : t('rate.produced', { n: rate(producedNow) })}</b>
          </div>
          {#if followed}
            <div class="box read" data-testid="fil-now-reader">
              <span class="cap">{t('topic.fil.reader')}</span>
              <span class="who" title={followed.group}>{followed.group}</span>
              <b>{followed.rateNow === null ? '—' : t('rate.read', { n: rate(followed.rateNow) })}</b>
              <span class="lagw">{t('topic.fil.lag')} · {lagWords}</span>
            </div>
          {/if}
        {/snippet}
      </LaneFlux>
      {/if}
      {#if readerRows.length}
        <div class="readers">
        <LaneRows
          title={t('topic.fil.readersTitle')}
          rows={readerRows}
          cls={(v) => scale.cls(v)}
          folded={foldedBand}
          onunfold={() => (unfolded = true)}
          at={readerAt}
          order={1}
          noData={t('topic.fil.noData')}
          testid="fil-readers"
        />
        </div>
      {/if}
      {#if sizeError || sizePts.length || !sizeBusy}
        <LaneReservoir
          cells={sizeCells}
          {limitBytes}
          title={t('topic.fil.resTitle')}
          {noLimit}
          subtitle={limitBytes === null ? [retentionMs ? t('topic.fil.resRetention', { ret: duration(retentionMs) }) : '', t('topic.fil.resTruncated')].filter(Boolean).join(' · ') : undefined}
          noData={t('topic.fil.noData')}
          error={sizeError ? t('topic.fil.resError') : undefined}
          onretry={onSizeRetry}
          retryLabel={t('topic.fil.resRetry')}
          limitLabel={limitBytes === null ? '' : t('topic.fil.resLimit', { limit: bytes(limitBytes) })}
          noLimitLabel={t('topic.fil.resNoLimit')}
          fillLabel={limitBytes !== null && sizeNow !== null ? t('topic.fil.resFill', { n: pct((sizeNow / limitBytes) * 100), limit: bytes(limitBytes) }) : ''}
          {ageLabel}
          sizeLabel={t('topic.fil.resSize')}
          fmt={bytes}
          fit={bytesFit}
          order={3}
          testid="fil-reservoir"
        />
      {/if}
    </Fil>
    {#if !tf.readers.length}
      <p class="muted noreader" data-testid="fil-no-reader">{t('topic.noReader')}</p>
    {/if}
  {/if}
</section>

<style>
  .thread {
    margin-top: var(--s3);
  }
  .readers {
    margin-top: var(--s3);
  }
  .unavailable,
  .noreader {
    margin: var(--s2) 0;
  }
  .box {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--c);
    border-radius: var(--r2);
    background: linear-gradient(90deg, color-mix(in srgb, var(--c) 10%, var(--panel)), var(--panel));
    font-size: var(--t1);
    min-width: 0;
  }
  .produced {
    --c: var(--series-1);
  }
  .read {
    --c: var(--series-2);
  }
  .cap,
  .lagw {
    color: var(--muted);
  }
  .who {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
