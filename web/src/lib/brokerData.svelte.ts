// The readings shared by the band and the thread of a broker: one class built once by the sheet, so that changing pane reads
// nothing again. Read again when the health of the page changes (live), or the window, the date, the map move; cancelled by AbortController.
import { untrack } from 'svelte';
import { api, type BrokerDetail, type ClusterMap, type Grid, type RunLine, type SaturationItem } from './api';
import type { Health } from './brokerHealth.svelte';
import { LOAD_THRESHOLDS } from './brokerHealth.svelte';
import { brokerBand, type BrokerBand } from './brokerFilBand';
import { brokerDisk, brokerFil, brokerResources, fallbackToEstimate, lastOf, type BrokerDisk, type BrokerRef, type BrokerResources } from './brokerFil';
import { latestLine, leftOf } from './brokerRuns';
import { eachBroker } from './eachBroker';
import { hostKey } from './metrics';
import { periodColumns } from './period';
import type { Win } from './fil';

export interface BrokerSource {
  cluster: string;
  id: number;
  /** Null until the sheet has read the broker: the band is not built. */
  broker: BrokerDetail | null;
  win: string | null;
  at: number | undefined;
  map: ClusterMap | null;
  health: Health | null;
  /** The alert threshold of the disks, as a share of the capacity. */
  diskThreshold: number;
}

export class BrokerData {
  #d!: { frame: () => Win; brokers: () => BrokerRef[]; agents: () => boolean; machine: () => string; measured: () => boolean; model: () => ReturnType<typeof brokerFil> | null; band: () => BrokerBand | null; stoppedSince: () => number | null; resources: () => BrokerResources | null; disk: () => BrokerDisk | null };
  /** The window of the thread, on the grid of the period. */
  get frame() { return this.#d.frame(); }
  get brokers() { return this.#d.brokers(); }
  get agents() { return this.#d.agents(); }
  get machine() { return this.#d.machine(); }
  /** Measured only when an agent of this broker answers. */
  get measured() { return this.#d.measured(); }
  /** The flow of the thread: null while it is not read. */
  get model() { return this.#d.model(); }
  /** The band of five tiles; null while the thread is not read. */
  get band() { return this.#d.band(); }
  /** When the stop of a lost broker began (ms), null when unknown or the broker runs. */
  get stoppedSince() { return this.#d.stoppedSince(); }
  /** CPU, memory and requests of the machine and of the broker; null while not read. */
  get resources() { return this.#d.resources(); }
  get disk() { return this.#d.disk(); }
  /** The departures and returns of the broker; a failed reading gives none. */
  runs = $state.raw<RunLine[]>([]);
  /** The two reads of the sparks of the band (leaders of every broker, out-of-ISR of this one). */
  bandGrids = $state.raw<{ leaders: Grid | null; outOfIsr: Grid | null }>({ leaders: null, outOfIsr: null });
  failed = $state(false);
  resourcesFailed = $state(false);
  diskFailed = $state(false);
  /** The two grids of the flow (written and read), for the lane of the rack; null while not read. */
  grids = $state.raw<{ written: Grid | null; read: Grid | null; estimated: number[] } | null>(null);
  #resGrids = $state.raw<{ host: Grid | null; broker: Grid | null } | null>(null);
  #diskRead = $state.raw<{ grid: Grid | null; item: SaturationItem | null; loaded: boolean }>({ grid: null, item: null, loaded: false });
  #attempt = $state({ flux: 0, resources: 0, disk: 0 });

  /** `source` is an object of getters: each reading depends only on the fields it uses. */
  constructor(source: BrokerSource) {
    const src = () => source;
    const end = $derived.by(() => {
      void src().health;
      const { step } = periodColumns(src().win);
      return Math.floor((src().at ?? Date.now()) / 1000 / step) * step;
    });
    const frame = $derived.by<Win>(() => {
      const { cols, step } = periodColumns(src().win);
      return { from: end - cols * step, step, cols };
    });
    const brokers = $derived.by<BrokerRef[]>(() => {
      const out: BrokerRef[] = [];
      const map = src().map;
      if (map) eachBroker(map, (b, _m, rack) => out.push({ id: b.id, rack: rack || null }));
      return out.slice(0, 200);
    });
    const agents = $derived(src().health?.agents ?? false);
    // What the readings depend on, as plain values: the map and the health are new objects at every poll of the page, a reading
    // that followed them would start again every 10 s, on every pane.
    const idsKey = $derived(brokers.map((b) => b.id).join(','));
    const ready = $derived(!!src().health);
    const known = $derived(!!src().broker);
    const machine = $derived.by(() => {
      let m = '';
      const [map, id] = [src().map, src().id];
      if (map) eachBroker(map, (b, name) => { if (b.id === id) m = name; });
      return m;
    });
    const measured = $derived(agents && !this.grids?.estimated.includes(src().id));
    const model = $derived(this.grids ? brokerFil(this.grids.written, this.grids.read, src().id, brokers, measured) : null);
    const stoppedSince = $derived.by(() => { const l = src().broker?.lost ? latestLine(this.runs) : undefined; return l ? (leftOf(l) ?? null) : null; });
    const resources = $derived.by<BrokerResources | null>(() => {
      if (!src().health) return null;
      const [id, m] = [src().id, machine];
      if (!agents) return brokerResources({ host: null, broker: null, machine: m, id, agent: false, limits: LOAD_THRESHOLDS });
      return this.#resGrids ? brokerResources({ host: this.#resGrids.host, broker: this.#resGrids.broker, machine: m, id, agent: true, limits: LOAD_THRESHOLDS }) : null;
    });
    const disk = $derived.by<BrokerDisk | null>(() => {
      const [s, r] = [src(), this.#diskRead];
      return r.loaded ? brokerDisk({ disk: r.grid, id: s.id, total: s.broker?.disk_total, dirs: s.broker?.log_dirs, threshold: s.diskThreshold, item: r.item, live: s.at === undefined, now: s.at ?? Date.now() }) : null;
    });
    // A flow that could not be read leaves the band its other tiles (charge, lag, size, balance): only the tile of the flow is not drawn.
    const band = $derived.by<BrokerBand | null>(() => {
      const [s, b] = [src(), src().broker];
      if (!b || !(model || this.failed)) return null;
      return brokerBand({
        id: s.id, fil: model, resources, disk,
        broker: { leaders: b.leaders, followers: b.followers, replicas: b.replicas, out_of_isr: b.out_of_isr, stopped: b.lost, disk_total: b.disk_total, disk_usable: b.disk_usable },
        machine: machine || null,
        means: { leaders: s.health?.mean.leaders ?? null, written: model ? lastOf(model.mean.written) : null, read: model ? lastOf(model.mean.read) : null },
        leadersGrid: this.bandGrids.leaders, outOfIsrGrid: this.bandGrids.outOfIsr, brokers: brokers.length,
      });
    });
    this.#d = { frame: () => frame, brokers: () => brokers, agents: () => agents, machine: () => machine, measured: () => measured, model: () => model, band: () => band, stoppedSince: () => stoppedSince, resources: () => resources, disk: () => disk };

    // Two reads together on the window of the frame, for every broker of the cluster: the agent's bytes, else the estimate.
    // Another period or another date: the grids of the old window are dropped (not when the window moves of a column, live).
    $effect.pre(() => { void src().at; void src().win; this.grids = null; });
    $effect(() => {
      const [c, d, w, ag, ids, ok] = [src().cluster, src().at, frame, agents, idsKey, ready];
      void this.#attempt.flux;
      this.failed = false;
      if (!ids || !ok) { this.grids = null; return; }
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
        .then(([written, read]) => { if (!ctl.signal.aborted) this.grids = { written: written.grid, read: read.grid, estimated: [...written.estimated, ...read.estimated] }; })
        .catch(() => { if (!ctl.signal.aborted) { this.grids = null; this.failed = true; } });
      return () => ctl.abort();
    });
    // Two more reads for the band (the sparks of its load and lag tiles); one that fails or is empty gives null, the lanes are not touched.
    $effect(() => {
      const [c, d, w, b, ids, there] = [src().cluster, src().at, frame, src().id, idsKey, known];
      this.bandGrids = { leaders: null, outOfIsr: null };
      if (!ids || !there) return;
      const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
      const ctl = new AbortController();
      const read = (kind: 'broker_leaders' | 'broker_out_of_isr', keys: string[]) => api.grid(c, kind, { keys }, from, to, w.cols, d, ctl.signal).then((g) => (g.rows.length ? g : null)).catch(() => null);
      Promise.all([read('broker_leaders', ids.split(',')), read('broker_out_of_isr', [String(b)])])
        .then(([leaders, outOfIsr]) => { if (!ctl.signal.aborted) this.bandGrids = { leaders, outOfIsr }; });
      return () => ctl.abort();
    });
    // The departures and returns of the broker (the same reading as the Redémarrages pane); a failed reading marks nothing.
    $effect(() => {
      const [c, b, d, there] = [src().cluster, src().id, src().at, known];
      this.runs = [];
      if (!there) return;
      const ctl = new AbortController();
      api.brokerRuns(c, b, d, ctl.signal).then((r) => { if (!ctl.signal.aborted) this.runs = r.items ?? []; }).catch(() => {});
      return () => ctl.abort();
    });
    // The CPU, the memory and the requests of the machine and of the broker (agents only).
    $effect.pre(() => { void src().at; void src().id; void frame.cols; void frame.step; this.#resGrids = null; });
    $effect(() => {
      const [c, d, w, ag, m, b, ok] = [src().cluster, src().at, frame, agents, machine, src().id, ready];
      void this.#attempt.resources;
      this.resourcesFailed = false;
      if (!ag || !m || !ok) { this.#resGrids = null; return; }
      const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
      const ctl = new AbortController();
      const broker = api.grid(c, 'broker_metric', { keys: ['produce_requests', 'fetch_requests', 'request_queue_size'].map((k) => `${b}|${k}`) }, from, to, w.cols, d, ctl.signal);
      const host = api.hostMetrics(c, m, d, ctl.signal).then((a) => {
        const nics = [...new Set(a.items.filter((i) => (i.metric === 'net_receive_bytes' || i.metric === 'net_transmit_bytes') && i.item).map((i) => i.item as string))].slice(0, 16);
        const keys = [hostKey(m, 'cpu_busy'), hostKey(m, 'memory_used_ratio'), ...nics.flatMap((n) => [hostKey(m, 'net_receive_bytes', n), hostKey(m, 'net_transmit_bytes', n)])];
        return api.grid(c, 'host_metric', { keys }, from, to, w.cols, d, ctl.signal);
      });
      Promise.all([host, broker]).then(([h, br]) => { if (!ctl.signal.aborted) this.#resGrids = { host: h, broker: br }; })
        .catch(() => { if (!ctl.signal.aborted) { this.#resGrids = null; this.resourcesFailed = true; } });
      return () => ctl.abort();
    });
    // The disk of the broker; the projection is for the live view only, "no projection" and a failed read of it leave the line without it.
    $effect(() => {
      const [c, d, w, b, there] = [src().cluster, src().at, frame, src().id, known];
      void this.#attempt.disk;
      this.diskFailed = false;
      untrack(() => { this.#diskRead = { grid: null, item: null, loaded: false }; });
      if (!there) return;
      const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
      const ctl = new AbortController();
      const sat = d === undefined
        ? api.saturation(c, ctl.signal).then((s) => s.items.find((i) => i.scope === 'broker' && i.name === String(b)) ?? null).catch(() => null)
        : Promise.resolve(null);
      Promise.all([api.grid(c, 'broker_disk', { keys: [String(b)] }, from, to, w.cols, d, ctl.signal), sat])
        .then(([grid, item]) => { if (!ctl.signal.aborted) this.#diskRead = { grid, item, loaded: true }; })
        .catch(() => { if (!ctl.signal.aborted) { this.#diskRead = { grid: null, item: null, loaded: false }; this.diskFailed = true; } });
      return () => ctl.abort();
    });
  }

  /** Reads one of the readings again (the retry button of its lane). */
  retry(name: 'flux' | 'resources' | 'disk') { this.#attempt[name]++; }
}
