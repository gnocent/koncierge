<script lang="ts">
  // The thread of a broker (Activité, first view): the frame (the marks of the chronicle come from the page by context) and the Flux lane,
  // on the shared axis of time: what the broker writes above the axis, what it reads mirrored below, the mean of the brokers as a thin line.
  import Fil from '../../components/fil/Fil.svelte';
  import LaneFlux from '../../components/fil/LaneFlux.svelte';
  import LaneRows, { type Row } from '../../components/fil/LaneRows.svelte';
  import Lane from '../../components/fil/Lane.svelte';
  import FilResources from './FilResources.svelte';
  import FilDisk from './FilDisk.svelte';
  import FluxTopics from './FluxTopics.svelte';
  import { api, type BrokerDetail, type BrokerWrite, type ClusterMap, type Grid, type RunLine } from '../../lib/api';
  import type { Health } from '../../lib/brokerHealth.svelte';
  import { brokerFil, fallbackToEstimate, lastOf, type BrokerDisk, type BrokerRef, type BrokerResources } from '../../lib/brokerFil';
  import { brokerBand, type BrokerBand } from '../../lib/brokerFilBand';
  import { eachBroker } from '../../lib/eachBroker';
    import { cruiseScale, zeroScale } from '../../lib/heat';
  import { keep } from '../../lib/links';
  import { enc } from '../../lib/router.svelte';
  import { niceScaleBytes, resample, type Win } from '../../lib/fil';
  import { periodColumns } from '../../lib/period';
  import { t, tn } from '../../lib/i18n';
  import { bytesFit, dateTime, duration, rate } from '../../lib/format';
  import { latestLine, leftOf } from '../../lib/brokerRuns';
  import type { Pin } from '../../lib/filPins';

  let { cluster, broker, win, at, map = null, health = null, diskThreshold = 0.85, readMessages = undefined, onband, onstop }: {
    cluster: string; broker: BrokerDetail;
    /** The window asked (`win=`), or null for the default one. */
    win: string | null; at: number | undefined;
    /** What the page has already read: the brokers with their rack, and whether the cluster has agents. Nothing is read again. */
    map?: ClusterMap | null; health?: Health | null;
    /** The alert threshold of the disks, as a share of the capacity. */
    diskThreshold?: number;
    /** The messages read per second of this broker (the curve of the flow the page already read), drawn in place of the bytes read when those are not measured. */
    readMessages?: { cells: (number | null)[]; from: number; step: number };
    /** Told the model of the band of five tiles each time it changes (null while the thread is not read). */
    onband?: (b: BrokerBand | null, grid: { from: number; step: number }) => void;
  /** Told when the stop of a lost broker began (ms), null when unknown or the broker runs. */
    onstop?: (since: number | null) => void;
  } = $props();

  // Height of the Flux lane, and the room kept at the top (the written rate and the replication received) and at the bottom (the read rate) of its right column for the values of the moment.
  const FLUX_HEIGHT = 170, NOW_TOP = 40, NOW_BOTTOM = 22;
  const base = $derived(`/c/${enc(cluster)}`);
  // The window ends at the date asked, or now, on the grid of the period.
  // Live, the end follows the clock of the page: it is taken again at each reading of the page (`health` changes), and the frame moves only when it moves of a column.
  const end = $derived.by(() => {
    void health;
    const { step } = periodColumns(win);
    return Math.floor((at ?? Date.now()) / 1000 / step) * step;
  });
  const frame = $derived.by<Win>(() => {
    const { cols, step } = periodColumns(win);
    return { from: end - cols * step, step, cols };
  });
  const brokers = $derived.by<BrokerRef[]>(() => {
    const out: BrokerRef[] = [];
    if (map) eachBroker(map, (b, _m, rack) => out.push({ id: b.id, rack: rack || null }));
    return out.slice(0, 200);
  });
  const agents = $derived(health?.agents ?? false);
  const machine = $derived.by(() => {
    let m = '';
    if (map) eachBroker(map, (b, name) => { if (b.id === broker.id) m = name; });
    return m;
  });

  // Two reads together on the window of the frame, for every broker of the cluster: the agent's bytes, else the estimate.
  let grids = $state.raw<{ written: Grid | null; read: Grid | null; estimated: number[] } | null>(null);
  let failed = $state(false);
  let attempt = $state(0);
  // Another period or another date: the grids of the old window are dropped (not when the window moves of a column, live).
  $effect.pre(() => { void at; void win; grids = null; });
  $effect(() => {
    const [c, d, w, ag, ids] = [cluster, at, frame, agents, brokers.map((b) => b.id).join(',')];
    void attempt;
    failed = false;
    if (!ids || !health) { grids = null; return; }
    const keys = (suffix: string) => ids.split(',').map((i) => `${i}|${suffix}`);
    const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
    const ctl = new AbortController();
    // With agents, the estimate is read too: a broker without an agent (or a mute one) has no line measured.
    const one = (suffix: string) => ag
      ? Promise.all([
        api.grid(c, 'broker_metric', { keys: keys(suffix) }, from, to, w.cols, d, ctl.signal),
        api.grid(c, 'broker_est', { keys: keys(suffix) }, from, to, w.cols, d, ctl.signal).catch(() => null),
      ]).then(([m, e]) => fallbackToEstimate(m, e, suffix))
      : api.grid(c, 'broker_est', { keys: keys(suffix) }, from, to, w.cols, d, ctl.signal).then((g) => ({ grid: g, estimated: [] as number[] }));
    Promise.all([one('bytes_in'), one('bytes_out')])
      .then(([written, read]) => { if (!ctl.signal.aborted) grids = { written: written.grid, read: read.grid, estimated: [...written.estimated, ...read.estimated] }; })
      .catch(() => { if (!ctl.signal.aborted) { grids = null; failed = true; } });
    return () => ctl.abort();
  });
  // The replication received (the estimate, whatever the source of the bytes written and read): a read of its own; absent, empty or failed gives no layer.
  let replGrid = $state.raw<Grid | null>(null);
  $effect(() => {
    const [c, d, w, b] = [cluster, at, frame, broker.id];
    replGrid = null;
    const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
    const ctl = new AbortController();
    api.grid(c, 'broker_est', { keys: [`${b}|bytes_replicated`] }, from, to, w.cols, d, ctl.signal)
      .then((g) => { if (!ctl.signal.aborted) replGrid = g?.rows?.length ? g : null; }).catch(() => {});
    return () => ctl.abort();
  });
  const replicated = $derived.by<(number | null)[] | null>(() => {
    const cells = replGrid?.rows.find((r) => r.key === `${broker.id}|bytes_replicated`)?.cells;
    if (!cells || !model || !cells.some((v) => v != null && v > 0)) return null;
    return Array.from({ length: model.cols }, (_, c) => cells[c] ?? null);
  });
  // The topics the broker leads, with the bytes per second they are written at (one read, with the others); an error, nothing kept at that date or an empty one gives no branch.
  let write = $state.raw<BrokerWrite | null>(null);
  $effect(() => {
    const [c, b, d] = [cluster, broker.id, at];
    write = null;
    const ctl = new AbortController();
    api.brokerInside(c, b, { measure: 'bytes', at: d }, ctl.signal)
      .then((r) => { if (!ctl.signal.aborted) write = r.traffic ? null : r; }).catch(() => {});
    return () => ctl.abort();
  });
  // Two more reads for the band (the sparks of its load and lag tiles); one that fails or is empty gives null, the lanes are not touched.
  let bandGrids = $state.raw<{ leaders: Grid | null; outOfIsr: Grid | null }>({ leaders: null, outOfIsr: null });
  $effect(() => {
    const [c, d, w, b, ids] = [cluster, at, frame, broker.id, brokers.map((x) => x.id).join(',')];
    bandGrids = { leaders: null, outOfIsr: null };
    if (!ids) return;
    const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
    const ctl = new AbortController();
    const read = (kind: 'broker_leaders' | 'broker_out_of_isr', keys: string[]) => api.grid(c, kind, { keys }, from, to, w.cols, d, ctl.signal).then((g) => (g.rows.length ? g : null)).catch(() => null);
    Promise.all([read('broker_leaders', ids.split(',')), read('broker_out_of_isr', [String(b)])])
      .then(([leaders, outOfIsr]) => { if (!ctl.signal.aborted) bandGrids = { leaders, outOfIsr }; });
    return () => ctl.abort();
  });
  // The departures and returns of the broker (the same reading as the Redémarrages pane) as named marks; a failed reading marks nothing.
  let runs = $state.raw<RunLine[]>([]);
  $effect(() => {
    const [c, b, d] = [cluster, broker.id, at];
    runs = [];
    const ctl = new AbortController();
    api.brokerRuns(c, b, d, ctl.signal).then((r) => { if (!ctl.signal.aborted) runs = r.items ?? []; }).catch(() => {});
    return () => ctl.abort();
  });
  // A lost broker stopped at the latest departure of its runs; unknown when none is read.
  const stoppedSince = $derived.by(() => { const l = broker.lost ? latestLine(runs) : undefined; return l ? (leftOf(l) ?? null) : null; });
  $effect(() => { onstop?.(stoppedSince); });
  const stopped = $derived.by(() => {
    if (!broker.lost) return undefined;
    const known = stoppedSince != null && stoppedSince / 1000 >= frame.from;
    const col = known ? Math.min(frame.cols - 1, Math.max(0, (stoppedSince / 1000 - frame.from) / frame.step)) : 0;
    const label = known ? t('phys.broker.fil.stoppedSince', { d: duration((at ?? Date.now()) - stoppedSince) }) : t('phys.broker.fil.stopped');
    const n = broker.out_of_isr;
    return { col, text: n > 0 ? `${label} · ${tn('phys.broker.fil.stoppedIsr', n)}` : label };
  });
  const pins = $derived.by<Pin[]>(() => {
    const out: Pin[] = [];
    for (const l of runs) {
      const left = leftOf(l);
      const how = t(`runs.how.${l.how ?? 'unknown'}` as 'runs.how.clean');
      if (left !== undefined) out.push({ at: left, label: t('phys.broker.fil.pin.left'), title: `${t('phys.broker.fil.pin.left')} · ${how} · ${dateTime(left)}` });
      if (l.back_at !== undefined) out.push({ at: l.back_at, label: t('phys.broker.fil.pin.back'), title: `${t('phys.broker.fil.pin.back')} · ${dateTime(l.back_at)}` });
    }
    return out;
  });
  let resources = $state.raw<BrokerResources | null>(null);
  let disk = $state.raw<BrokerDisk | null>(null);
  // Measured only when an agent of this broker answers: in a cluster with agents, a broker of a mute machine falls back to the estimate, and says so.
  const measured = $derived(agents && !grids?.estimated.includes(broker.id));
  const model = $derived(grids ? brokerFil(grids.written, grids.read, broker.id, brokers, measured) : null);
  // A flow that could not be read leaves the band its other tiles (charge, lag, size, balance): only the tile of the flow is not drawn.
  const band = $derived<BrokerBand | null>(model || failed ? brokerBand({
    id: broker.id, fil: model, resources, disk,
    broker: { leaders: broker.leaders, followers: broker.followers, replicas: broker.replicas, out_of_isr: broker.out_of_isr, stopped: broker.lost, disk_total: broker.disk_total, disk_usable: broker.disk_usable },
    machine: machine || null,
    means: { leaders: health?.mean.leaders ?? null, written: model ? lastOf(model.mean.written) : null, read: model ? lastOf(model.mean.read) : null },
    leadersGrid: bandGrids.leaders, outOfIsrGrid: bandGrids.outOfIsr, brokers: brokers.length,
  }) : null);
  $effect(() => { onband?.(band, { from: frame.from, step: frame.step }); });
  const empty = $derived(!!model && !model.written.some((v) => v !== null) && !model.read.some((v) => v !== null));
  // The unit is that of the top of the scale: the replication received is stacked on the written rate, so their sum counts.
  const fmt = $derived(bytesFit(model ? [...model.written, ...model.read, ...model.mean.written, ...model.mean.read, ...(replicated ? model.written.map((v, c) => (v ?? 0) + (replicated[c] ?? 0)) : [])] : [], '/s'));
  // The rack lane: every broker of the rack on the common scale of the rack, the broker itself marked; the folded ones unfold on a click.
  let unfold = $state(false);
  const rack = $derived.by(() => {
    if (!grids) return null;
    return (unfold ? brokerFil(grids.written, grids.read, broker.id, brokers, measured, { max: 200 }) : model!).rack;
  });
  const fmtRack = $derived(bytesFit(rack ? rack.rows.flatMap((r) => r.cells) : [], '/s'));
  const rackScale = $derived(cruiseScale((rack?.max ?? 0) / 2, ''));
  const rackName = (id: number) => t('phys.broker.fil.rack.row', { id });
  const rackRows = $derived<Row[]>((rack?.rows ?? []).map((r) => ({
    id: String(r.id), label: rackName(r.id), cells: r.cells, selected: r.own, now: r.now === null ? '—' : fmtRack(r.now),
    href: keep(`${base}/b/${enc(String(r.id))}`, { at: at === undefined ? undefined : String(at), win: win ?? undefined }),
  })));
  const rackAt = (col: number) => {
    const rows = rack?.rows ?? [];
    const own = rows.find((r) => r.own), top = rows.reduce<typeof own>((b, r) => ((r.cells[col] ?? -1) > (b?.cells[col] ?? -1) ? r : b), undefined);
    const out = [];
    if (own?.cells[col] != null) out.push({ label: t('phys.broker.fil.rack.own'), value: fmtRack(own.cells[col]) });
    if (top && !top.own && top.cells[col] != null) out.push({ label: t('phys.broker.fil.rack.top', { id: top.id }), value: fmtRack(top.cells[col]) });
    return out;
  };
  const outOfIsrCells = $derived(bandGrids.outOfIsr?.rows.find((r) => r.key === String(broker.id))?.cells ?? null);
  // No bytes read (no agent): the lower ribbon falls back to the messages read per second, on its own scale, said in the legend.
  const readFallback = $derived.by<(number | null)[] | null>(() => {
    if (!model || model.readState !== 'unmeasured' || !readMessages?.cells.some((v) => v != null)) return null;
    const win = frame, own = readMessages;
    const cells = own.from === win.from && own.step === win.step ? own.cells : resample(own.cells, own.from, own.step, win);
    return Array.from({ length: model.cols }, (_, c) => cells[c] ?? null);
  });
  const how = $derived(t(measured ? 'phys.broker.fil.flux.measured' : 'phys.broker.fil.flux.estimated'));
  const labels = $derived({
    produced: t('phys.broker.fil.flux.written', { how }), read: readFallback ? t('phys.broker.fil.flux.readMessages') : t('phys.broker.fil.flux.read', { how }), lag: '',
    title: t(readFallback ? 'phys.broker.fil.flux.titleMessages' : 'phys.broker.fil.flux.title'),
    usual: t('topic.fil.usual'), lagMax: t('topic.fil.lagMax'), noData: t('topic.fil.noData'), usualLive: t('topic.fil.usualLive'),
    zoneLocal: t('topic.fil.zoneLocal'), zoneUtc: t('topic.fil.zoneUtc'), noReader: t('topic.fil.noReaderDraw'),
  });
</script>

<div class="thread" data-testid="broker-fil" data-cluster={cluster} data-broker={broker.id}>
  <Fil win={frame} live={at === undefined} nowLabel={t('phys.broker.fil.now')} {pins} label={t('phys.broker.fil.label')}>
    {#if failed}
      <p class="muted" data-testid="broker-fil-flux-error">{t('phys.broker.fil.flux.error')} <button type="button" onclick={() => attempt++}>{t('phys.broker.fil.flux.retry')}</button></p>
    {:else if !model}
      <p class="muted" data-testid="broker-fil-flux-loading">{t('phys.broker.fil.flux.loading')}</p>
    {:else if empty}
      <p class="muted" data-testid="broker-fil-flux-empty">{t('phys.broker.fil.flux.empty')}</p>
    {:else}
      <LaneFlux
        testid="broker-fil-flux"
        producedId="written"
        produced={model.written}
        read={readFallback ?? model.read}
        readOwn={readFallback ? { fmt: rate, unit: 'msg/s' } : undefined}
        lag={[]}
        noLag
        reference={{ above: model.mean.written, below: model.readState === 'ok' ? model.mean.read : undefined, label: t('phys.broker.fil.flux.mean', { n: model.mean.valued }), id: 'mean' }}
        readUnmeasured={model.readState === 'unmeasured' && !readFallback ? t('phys.broker.fil.flux.unmeasured') : undefined}
        axisRow={outOfIsrCells?.some((v) => v != null) ? { cells: outOfIsrCells, label: t('phys.broker.fil.flux.outOfIsr'), tone: outOfIsrCells.some((v) => v != null && v > 0) ? 'warn' : undefined, fmt: (v) => String(Math.round(v)) } : undefined}
        ticksOf={niceScaleBytes}
        extra={replicated ? { values: replicated, label: t('phys.broker.fil.flux.replicated') } : undefined}
        scale={zeroScale()}
        unit=""
        fmtRate={fmt}
        fmtLag={() => ''}
        fmtLagShort={() => ''}
        fmtWhenShort={() => ''}
        fmtSpan={() => ''}
        {labels}
        height={FLUX_HEIGHT}
        {stopped}
      >
        {#snippet present()}
          <div class="flux-right" style:height="{FLUX_HEIGHT}px">
          <div class="now" data-testid="broker-fil-flux-now">
            <div>
              <div class="w">{fmt(model.writtenNow)}</div>
              {#if replicated}<div class="x" data-testid="broker-fil-flux-replicated-now">+ {fmt(lastOf(replicated))}</div>{/if}
            </div>
            {#if model.readState === 'ok'}<span class="r">{fmt(model.readNow)}</span>{:else if readFallback}<span class="r">{rate(lastOf(readFallback))} msg/s</span>{/if}
          </div>
          <FluxTopics {cluster} broker={broker.id} topics={write?.topics.map((x) => ({ topic: x.topic, rate: x.rate }))} total={write?.total ?? 0} others={write?.others?.count ?? 0} height={FLUX_HEIGHT} top={NOW_TOP} bottom={NOW_BOTTOM} />
          </div>
        {/snippet}
      </LaneFlux>
    {/if}
    <FilResources {cluster} id={broker.id} {machine} {agents} ready={!!health} {frame} {at} onmodel={(m) => (resources = m)} />
    {#if rack && !empty}
      {#if rack.alone}
        <Lane title={t('phys.broker.fil.rack.title', { name: rack.name ?? '' })} testid="broker-fil-rack" height={24}>
          <p class="muted alone" data-testid="broker-fil-rack-alone">{t('phys.broker.fil.rack.alone')}</p>
        </Lane>
      {:else}
        <LaneRows
          title={rack.scope === 'rack' ? t('phys.broker.fil.rack.title', { name: rack.name ?? '' }) : t('phys.broker.fil.rack.cluster')}
          rows={rackRows} cls={rackScale.cls} noData={t('topic.fil.noData')} order={2} testid="broker-fil-rack"
          rowTestid="broker-fil-rack-row" rowsTestid="broker-fil-rack-rows" moreTestid="broker-fil-rack-more"
          folded={rack.rest > 0 ? { label: t('phys.broker.fil.rack.more', { n: rack.rest }) } : null} onunfold={() => (unfold = true)} at={rackAt}
        />
      {/if}
    {/if}
    <FilDisk {cluster} id={broker.id} total={broker.disk_total} dirs={broker.log_dirs} threshold={diskThreshold} {frame} {at} onmodel={(m) => (disk = m)} />
  </Fil>
</div>

<style>
  .flux-right { position: relative; }
  .flux-right .now { position: absolute; inset: 0; height: auto; pointer-events: none; }
  .now { display: flex; flex-direction: column; justify-content: space-between; height: 100%; padding: 0 var(--s2); font-variant-numeric: tabular-nums; font-size: var(--t1); }
  .x { color: var(--series-1); opacity: 0.8; }
  .w { color: var(--series-1); }
  /* Room above the title of every lane that follows another one, as between the lanes of the thread of a consumer group. */
  .thread :global(.lane ~ .head) { margin-top: var(--s2); }
  .alone { margin: 0; line-height: 24px; }
  .r { color: var(--series-2); }
</style>
