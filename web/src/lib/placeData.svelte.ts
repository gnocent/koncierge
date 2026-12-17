// The readings shared by the head and the thread of a rack or of a machine: one class built once by the page, so that changing
// pane reads nothing again. Read again when the health of the page changes (once a minute, live only); cancelled by AbortController.
import { untrack } from 'svelte';
import { api, type ClusterMap, type Grid, type SaturationItem } from './api';
import { fallbackToEstimate, lastOf } from './brokerFil';
import { eachBroker } from './eachBroker';
import { periodColumns } from './period';
import { placeFil, placeBrokers, members, type PlaceFil, type PlaceRef } from './placeFil';
import { placeDisk, type PlaceDisk } from './placeDisk';
import { machineResources, rackResources, resourceRows, placeFsOf, type PlaceResources, type PlaceFs, type PlaceResourceLanes } from './placeResources';
import { placeBand, type PlaceBand } from './placeFilBand';
import { LOAD_THRESHOLDS } from './brokerHealth.svelte';
import { hostKey } from './metrics';
import type { MapBroker } from './api/home';
import type { Win } from './fil';

export type ReadState = 'loading' | 'ok' | 'failed' | 'empty';
export interface PlaceSource {
  cluster: string;
  /** Null, or an object that does not exist in the map: nothing is read. */
  ref: PlaceRef | null;
  map: ClusterMap | null;
  win: string | null;
  at: number | undefined;
  agents: boolean;
  /** Only its identity matters: a new reading of the page (once a minute) reads again. */
  health: unknown;
  /** Alert threshold of the disks, as a share of the capacity (default 0.85, as the thread of a broker). */
  diskThreshold?: number;
}

const CHUNK = 200;
type Read = 'flux' | 'isr' | 'disk' | 'resources';
type Grids = { written: Grid | null; read: Grid | null; replicated: Grid | null; isr: Grid | null; disk: Grid | null; res: Grid | null; mounts: string[]; items: SaturationItem[]; agentless: boolean };
const NONE: Grids = { written: null, read: null, replicated: null, isr: null, disk: null, res: null, mounts: [], items: [], agentless: false };
const LOADING: Record<Read, ReadState> = { flux: 'loading', isr: 'loading', disk: 'loading', resources: 'loading' };

export class PlaceData {
  fil = $state.raw<PlaceFil | null>(null);
  disk = $state.raw<PlaceDisk | null>(null);
  /** Brokers whose flow was taken from the estimate while the cluster has agents. */
  estimated = $state.raw<number[]>([]);
  state = $state<Record<Read, ReadState>>({ ...LOADING });
  /** CPU, memory and network of the machine, or of the rack (mean and highest CPU); null while not read. */
  resources = $state.raw<PlaceResources | null>(null);
  /** The six lines of the lane of a machine (null for a rack, and while not read). */
  lanes = $state.raw<PlaceResourceLanes | null>(null);
  /** The fullest file system of a machine with an agent, and the others by their fill. */
  fs = $state.raw<PlaceFs | null>(null);
  fsOthers = $state.raw<{ mount: string; usedRatio: number | null }[]>([]);
  /** Current CPU and RAM of each machine of a rack (last non-null column of the `host_metric` grid already read); {} for a machine, without agent, or before the reading. */
  perMachine = $state.raw<Record<string, { cpu: number | null; ram: number | null }>>({});
  /** The band of five tiles; null while the thread is not read. */
  band = $state.raw<PlaceBand | null>(null);

  #src: () => PlaceSource;
  #attempt = $state({ flux: 0, isr: 0, disk: 0, resources: 0 });
  #grids = $state.raw<Grids>({ ...NONE });

  constructor(src: () => PlaceSource) {
    this.#src = src;
    const brokers = $derived(src().map && src().ref ? placeBrokers(src().map!) : []);
    const mine = $derived(src().ref ? members(brokers, src().ref!) : []);
    // `src()` reads all that the page gives, the map of each poll included (every 10 s): a reading depends on the values it needs, each
    // through a derived that says nothing when its value is the same, never on `src()` itself.
    const cluster = $derived(src().cluster), at = $derived(src().at), win = $derived(src().win), agents = $derived(src().agents);
    const refScope = $derived(src().ref?.scope ?? null), refName = $derived(src().ref?.name ?? null), health = $derived(src().health);
    // Live, the window follows the clock: its end is looked at again at each reading of the page (the health is a new object at each poll of
    // the map), but it is a number, the same until the next column: the readings start again once per column, not once per poll.
    const end = $derived.by(() => {
      if (at === undefined) void health;
      const { step } = periodColumns(win);
      return Math.floor((at ?? Date.now()) / 1000 / step) * step;
    });
    const frame = $derived.by<Win>(() => { const { cols, step } = periodColumns(win); return { from: end - cols * step, step, cols }; });
    // The same brokers in a new map are the same keys: the lists are compared by their text.
    const idsKey = $derived(JSON.stringify(mine.length ? brokers.map((b) => b.id) : []));
    const ownKey = $derived(JSON.stringify(mine.map((b) => b.id)));
    const machinesKey = $derived(JSON.stringify([...new Set(mine.map((b) => b.machine))]));
    const ids = $derived<number[]>(JSON.parse(idsKey)), own = $derived<number[]>(JSON.parse(ownKey)), machines = $derived<string[]>(JSON.parse(machinesKey));
    // A new period, date or object drops the old grids (not a window moving of a column, live, nor a new map of the same object).
    $effect.pre(() => { void at; void win; void cluster; void refScope; void refName; this.#grids = { ...NONE }; this.state = { ...LOADING }; });

    const run = (name: Read, body: (ctl: AbortController, w: Win) => Promise<void>) => { let had = false; $effect(() => {
      const [w, hasRef] = [frame, ids.length > 0];
      // Another object reads again even when its brokers are the same (a rack of one machine, and that machine): its grids were dropped.
      void this.#attempt[name]; void refScope; void refName;
      if (!hasRef) { had = false; this.state[name] = 'empty'; return; }
      // A reading again, live, keeps the lane drawn; a failed one, and the first one once the map is there, say loading.
      if (!had || untrack(() => this.state[name]) === 'failed') this.state[name] = 'loading';
      had = true;
      const ctl = new AbortController();
      body(ctl, w).catch(() => { if (!ctl.signal.aborted) this.state[name] = 'failed'; });
      return () => ctl.abort();
    }); };
    const read = (kind: 'broker_est' | 'broker_metric' | 'broker_out_of_isr' | 'broker_disk' | 'host_metric', keys: string[], w: Win, ctl: AbortController) => {
      const [from, to] = [w.from * 1000, (w.from + w.cols * w.step) * 1000];
      const parts: string[][] = [];
      for (let i = 0; i < keys.length; i += CHUNK) parts.push(keys.slice(i, i + CHUNK));
      return Promise.all(parts.map((k) => api.grid(cluster, kind, { keys: k }, from, to, w.cols, at, ctl.signal)))
        .then((gs): Grid => ({ ...gs[0], rows: gs.flatMap((g) => g.rows ?? []) }));
    };
    // Written and read for every broker of the cluster (the mean of the peers is drawn on both sides of the axis), the replication for its own.
    const fluxKeys = () => [...ids.flatMap((i) => [`${i}|bytes_in`, `${i}|bytes_out`]), ...own.map((i) => `${i}|bytes_replicated`)];

    run('flux', async (ctl, w) => {
      const est = read('broker_est', fluxKeys(), w, ctl);
      if (!agents) {
        const g = await est;
        if (ctl.signal.aborted) return;
        this.estimated = [];
        this.#grids = { ...this.#grids, written: g, read: g, replicated: g };
        return;
      }
      // With agents, the measured bytes first; a broker without a line measured falls back to the estimate (as the thread of a broker).
      const metric = read('broker_metric', fluxKeys().filter((k) => !k.endsWith('bytes_replicated')), w, ctl);
      const [m, e] = await Promise.all([metric, est.catch(() => null)]);
      const a = fallbackToEstimate(m, e, 'bytes_in'), b = fallbackToEstimate(a.grid, e, 'bytes_out');
      if (ctl.signal.aborted) return;
      this.estimated = [...a.estimated, ...b.estimated];
      this.#grids = { ...this.#grids, written: b.grid, read: b.grid, replicated: e };
    });
    run('isr', async (ctl, w) => {
      const g = await read('broker_out_of_isr', own.map(String), w, ctl);
      if (!ctl.signal.aborted) this.#grids = { ...this.#grids, isr: g };
    });
    run('disk', async (ctl, w) => {
      const live = at === undefined;
      // The projection is for the live view only; a failed read of it leaves the line without.
      const sat = live ? api.saturation(cluster, ctl.signal).then((s) => s.items).catch(() => [] as SaturationItem[]) : Promise.resolve([] as SaturationItem[]);
      const [g, items] = await Promise.all([read('broker_disk', own.map(String), w, ctl), sat]);
      if (!ctl.signal.aborted) this.#grids = { ...this.#grids, disk: g, items };
    });
    run('resources', async (ctl, w) => {
      if (!agents) { this.state.resources = 'empty'; return; }
      if (refScope === 'rack') {
        const g = await read('host_metric', machines.flatMap((m) => [hostKey(m, 'cpu_busy'), hostKey(m, 'memory_used_ratio')]), w, ctl);
        if (!ctl.signal.aborted) this.#grids = { ...this.#grids, res: g, mounts: [] };
        return;
      }
      // A machine: what its agent reports (interfaces, disks, mount points) tells which lines to read.
      const m = refName!;
      const items = (await api.hostMetrics(cluster, m, at, ctl.signal)).items;
      // A machine that reports nothing in a cluster that has agents: it has no agent, there is no grid to read.
      if (!items.length) { if (!ctl.signal.aborted) this.#grids = { ...this.#grids, res: null, mounts: [], agentless: true }; return; }
      const of = (...metrics: string[]) => [...new Set(items.filter((i) => metrics.includes(i.metric) && i.item).map((i) => i.item as string))].slice(0, 16);
      const mounts = of('fs_used_ratio');
      const keys = [hostKey(m, 'cpu_busy'), hostKey(m, 'memory_used_ratio'),
        ...of('net_receive_bytes', 'net_transmit_bytes').flatMap((n) => [hostKey(m, 'net_receive_bytes', n), hostKey(m, 'net_transmit_bytes', n)]),
        ...of('disk_written_bytes', 'disk_read_bytes').flatMap((d) => [hostKey(m, 'disk_written_bytes', d), hostKey(m, 'disk_read_bytes', d)]),
        ...mounts.map((x) => hostKey(m, 'fs_used_ratio', x))];
      const g = await read('host_metric', keys, w, ctl);
      if (!ctl.signal.aborted) this.#grids = { ...this.#grids, res: g, mounts };
    });

    // The models, and the state of each reading: failed stays failed until a retry; empty when nothing has a value.
    $effect.pre(() => {
      const g = this.#grids, s = src();
      if (!s.ref || !s.map || !mine.length) { this.fil = null; this.disk = null; this.resources = null; this.lanes = null; this.fs = null; this.fsOthers = []; this.perMachine = {}; this.band = null; return; }
      const fil = g.written || g.isr ? placeFil({ ref: s.ref, brokers, written: g.written, read: g.read, replicated: g.replicated, outOfIsr: g.isr, leaders: leadersOf(s.map) }) : null;
      this.fil = fil;
      const m: MapBroker[] = [];
      eachBroker(s.map, (b, machine, rack) => { if ((s.ref!.scope === 'rack' ? rack : machine) === s.ref!.name) m.push(b); });
      // Locals, not the fields just written: reading a field this effect writes would make it depend on itself (a loop).
      const disk = g.disk ? placeDisk({ disk: g.disk, members: m, threshold: s.diskThreshold ?? 0.85, items: g.items, live: s.at === undefined }) : null;
      const [rack, name] = [s.ref.scope === 'rack', s.ref.name];
      // Without agent the answer is known at once; with agents, null until the grid is read.
      const noAgent = !s.agents || g.agentless;
      const resources = noAgent ? (rack ? rackResources(null, machines) : machineResources(null, name)) : g.res ? (rack ? rackResources(g.res, machines) : machineResources(g.res, name)) : null;
      const projections: Record<string, { daysLeft: number | null; fullAt: number | null }> = {};
      for (const i of g.items) if (i.scope === 'host' && i.name === name && i.item) projections[i.item] = { daysLeft: i.days_left ?? null, fullAt: i.full_at ?? null };
      const fsl = !rack && g.res ? placeFsOf({ grid: g.res, machine: name, mounts: g.mounts, projections }) : null;
      this.disk = disk;
      this.resources = resources;
      this.lanes = rack ? null : noAgent ? resourceRows(null, name, LOAD_THRESHOLDS) : g.res ? resourceRows(g.res, name, LOAD_THRESHOLDS) : null;
      this.fs = fsl?.fs ?? null;
      const per: Record<string, { cpu: number | null; ram: number | null }> = {};
      if (rack && g.res) {
        const now = (m: string, metric: string) => { const r = g.res!.rows?.find((x) => x.key === hostKey(m, metric)); return r ? lastOf(r.cells) : null; };
        for (const m of machines) per[m] = { cpu: now(m, 'cpu_busy'), ram: now(m, 'memory_used_ratio') };
      }
      this.perMachine = per;
      this.fsOthers = fsl?.others ?? [];
      this.band = fil ? placeBand({ scope: s.ref.scope, fil, members: m, outOfIsrNow: m.reduce((n, b) => n + b.out_of_isr, 0), limits: LOAD_THRESHOLDS, resources, disk, fs: fsl?.fs ?? null, threshold: s.diskThreshold ?? 0.85 }) : null;
      untrack(() => {
        if (this.state.resources !== 'failed' && (g.res || noAgent)) this.state.resources = resources?.state === 'ok' ? 'ok' : 'empty';
        if (this.state.flux !== 'failed' && g.written) this.state.flux = fil && (fil.written.some((v) => v !== null) || fil.read.some((v) => v !== null)) ? 'ok' : 'empty';
        if (this.state.isr !== 'failed' && g.isr) this.state.isr = 'ok';
        if (this.state.disk !== 'failed' && g.disk) this.state.disk = disk && disk.state !== 'empty' ? 'ok' : 'empty';
      });
    });
  }

  /** The cluster has agents: the flow is measured, but for the brokers of `estimated`. */
  get agents() { return this.#src().agents; }
  /** Reads one of the readings again (the retry button of its lane). */
  retry(name: Read) { this.#attempt[name]++; }
  /** Any reading failed. */
  get failed() { return Object.values(this.state).some((x) => x === 'failed'); }
}

const leadersOf = (map: ClusterMap): Record<number, number> => {
  const out: Record<number, number> = {};
  eachBroker(map, (b) => { out[b.id] = b.leaders; });
  return out;
};
