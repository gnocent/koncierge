// What the three screens of the physical view read: the map, the lot of the brokers, racks and machines, and the
// problems at each reading (10 s); what each stop would cost when the topology changes; the curves once a minute.
// The last reading is kept when one fails: only another cluster or date drops it.
import { api as theApi, type ClusterMap, type CurveKind, type Grid, type Issues } from '../../../lib/api.ts';
import type { DiskItem, healthApi } from '../../../lib/api/health.ts';
import type { BrokerLot, Exposure, Exposures, LotBy } from '../../../lib/api/home.ts';
import { periodColumns } from '../../../lib/period.ts';
import { Poll } from '../../../lib/poll.svelte.ts';
import { WRITE_METRICS } from '../map/writeTime.ts';
import type { Writes, writesApi } from '../../../lib/api/writes.ts';
import type { BoardAxis } from './address.ts';

export type BoardApi = Pick<typeof theApi, 'map' | 'issues' | 'brokerLot' | 'exposureAll' | 'grid'> & Pick<typeof healthApi, 'disks'> & Partial<Pick<typeof writesApi, 'writes'>>;

/** The columns of the curves of the board, over the window of the foot. */
export interface BoardGrids {
  /** Bytes and messages in and out of each broker (`<id>|<metric>`), measured first, else estimated. */
  rates: Grid | null;
  /** Brokers whose bytes come from the estimate. */
  estimated: number[];
  /** `<id>|process_cpu`, `|produce_requests`, `|fetch_requests`, and the measured bytes. */
  metrics: Grid | null;
  /** Bytes held, and the part of the disk taken. */
  disk: Grid | null;
  diskRatio: Grid | null;
  leaders: Grid | null;
  /** `<id>|bytes_served`: what a broker sends to its followers, estimated. */
  served: Grid | null;
  replicas: Grid | null;
  /** `<machine>|memory_used_ratio|`. */
  memory: Grid | null;
}

// Loaded at the call: the tests give their own.
const disks: BoardApi['disks'] = async (c, s) => (await import('../../../lib/api/health.ts')).healthApi.disks(c, s);
const writes: NonNullable<BoardApi['writes']> = async (c, at, s) => (await import('../../../lib/api/writes.ts')).writesApi.writes(c, at, s);

const GRIDS_MS = 60_000;
const CHUNK = 200;

export interface GridRequest {
  name: 'est' | 'served' | 'metric' | 'disk' | 'diskRatio' | 'leaders' | 'replicas' | 'memory';
  kind: CurveKind;
  keys: string[];
}

export function gridRequests(ids: number[], machines: string[]): GridRequest[] {
  const of = (...names: string[]) => ids.flatMap((i) => names.map((n) => `${i}|${n}`));
  const plain = ids.map(String);
  return [
    { name: 'est', kind: 'broker_rate', keys: of('bytes_in', 'bytes_out', 'messages_in', 'messages_out') },
    { name: 'served', kind: 'broker_est', keys: of('bytes_served') },
    { name: 'metric', kind: 'broker_metric', keys: of('process_cpu', 'produce_requests', 'fetch_requests', ...WRITE_METRICS) },
    { name: 'disk', kind: 'broker_disk', keys: plain },
    { name: 'diskRatio', kind: 'broker_disk_ratio', keys: plain },
    { name: 'leaders', kind: 'broker_leaders', keys: plain },
    { name: 'replicas', kind: 'broker_replicas', keys: plain },
    { name: 'memory', kind: 'host_metric', keys: machines.flatMap((m) => [`${m}|memory_used_ratio|`, `${m}|cpu_busy|`]) },
  ];
}

const brokersOf = (map: ClusterMap) => map.racks.flatMap((r) => r.machines.flatMap((m) => m.brokers));

/** What, when it changes, changes what a stop would cost. */
export function topologyKey(map: ClusterMap): string {
  const c = map.counts;
  return [c.partitions, c.offline, c.under_min_isr, ...brokersOf(map).map((b) => `${b.id}:${b.lost ? 1 : 0}:${b.leaders}:${b.followers}:${b.out_of_isr}`)].join(',');
}

export class BoardReading {
  map = $state.raw<ClusterMap | null>(null);
  issues = $state.raw<Issues | null>(null);
  /** Before the first reading: the problems that the cluster says without one. */
  early = $state.raw<Issues | null>(null);
  lot = $state.raw<Partial<Record<LotBy, BrokerLot>>>({});
  lotFailed = $state(false);
  /** When the rates of the lot were last all read (ms); null when none is kept. */
  lotAt = $state<number | null>(null);
  /** The date whose map is drawn (undefined: now); null before the first. */
  date = $state<number | null | undefined>(null);
  exposure = $state.raw<Exposures | null>(null);
  /** The effect of a stop of the place of the page, as its column last read it. */
  stopped: { key: string; exposure: Exposure | null } | null = null;
  /** The last reading of the map failed: what is drawn is old. */
  lost = $state(false);
  grids = $state.raw<BoardGrids | null>(null);
  /** The trend of the disks, on the axis of the disk and live only. */
  disks = $state.raw<DiskItem[] | null>(null);
  /** How long a write takes, read with the others when the cluster has agents (for the tag of the axis) or the axis is open. */
  writes = $state.raw<Writes | null>(null);
  /** The last reading of the durations failed: what is drawn of them is old, or there is nothing. */
  writesFailed = $state(false);
  /** When the durations kept were last read (ms); null when none is kept. */
  writesAt = $state<number | null>(null);

  readonly poll = new Poll();
  private api: BoardApi;
  private cluster = '';
  private subject = '';
  /** The date whose map is drawn. */
  private drawn = '';
  private window = '';
  private gridsAt = 0;
  /** The load that may still write: one that is replaced writes nothing, one given up after its delay is a failure. */
  private run = 0;

  constructor(api: BoardApi = { ...theApi, disks, writes }) {
    this.api = api;
  }

  /** Reads a cluster at a date; returns the way to stop. */
  watch(cluster: string, at: number | undefined, { win, axis, agents = false }: { win: string | null; axis: BoardAxis; agents?: boolean }): () => void {
    if (cluster !== this.cluster) {
      this.cluster = cluster;
      this.clear();
      this.window = '';
    }
    // The map stays drawn until that of the new date is read: a replay never goes through an empty page.
    // What a stop costs and the trend of the disks are never shown under another date.
    const subject = `${cluster}|${at ?? ''}`;
    if (subject !== this.subject) {
      this.subject = subject;
      this.exposure = this.disks = this.writes = this.writesAt = null;
      this.lotFailed = this.lost = this.writesFailed = false;
      this.gridsAt = 0;
    }
    const window = `${win ?? ''}|${axis === 'disk'}`;
    if (window !== this.window) {
      if (window.split('|')[0] !== this.window.split('|')[0]) this.grids = null;
      this.window = window;
      this.gridsAt = 0;
    }
    this.run++;
    this.poll.start((signal) => this.load(cluster, at, win, axis, agents, signal), at === undefined);
    return () => {
      this.run++;
      this.poll.stop();
    };
  }

  private clear() {
    this.map = this.issues = this.early = this.exposure = this.grids = this.disks = this.writes = null;
    this.lot = {};
    this.date = this.lotAt = this.writesAt = null;
    this.writesFailed = false;
  }

  private async load(cluster: string, at: number | undefined, win: string | null, axis: BoardAxis, agents: boolean, signal: AbortSignal) {
    const run = ++this.run;
    const bys: LotBy[] = ['broker', 'rack', 'machine'];
    // How long a write takes, at the date of the foot: read beside the others, which never wait for it. Its last reading stays when one fails.
    const timed = (agents || axis === 'write') && this.api.writes ? this.readWrites(cluster, at, signal, run) : undefined;
    const [mapR, issuesR, ...lotR] = await Promise.allSettled([
      this.api.map(cluster, at, signal),
      this.api.issues(cluster, at, signal),
      ...bys.map((by) => this.api.brokerLot(cluster, by, at, signal)),
    ]) as [PromiseSettledResult<ClusterMap>, PromiseSettledResult<Issues>, ...PromiseSettledResult<BrokerLot>[]];
    if (run !== this.run) return;
    // Nothing of another date outlives this answer, a failure included.
    const subject = `${cluster}|${at ?? ''}`;
    const other = this.drawn !== subject;
    this.drawn = subject;
    // Nor do the curves, even when those of this date fail.
    if (other) this.grids = null;
    if (issuesR.status === 'fulfilled') this.issues = issuesR.value;
    else if (other) this.issues = null;
    if (mapR.status === 'rejected') {
      if (other) {
        this.map = null;
        this.lot = {};
        this.date = this.lotAt = null;
      }
      // The old map may stay drawn; what could be stopped on it may not.
      this.lost = true;
      this.exposure = null;
      if (issuesR.status === 'fulfilled' && issuesR.value.reading === false) this.early = issuesR.value;
      throw mapR.reason;
    }
    this.early = null;
    this.lost = false;
    const map = (this.map = mapR.value);
    this.date = at;
    const lot = other ? {} : { ...this.lot };
    lotR.forEach((r, i) => r.status === 'fulfilled' && (lot[bys[i]] = r.value));
    this.lot = lot;
    this.lotFailed = lotR.some((r) => r.status === 'rejected');
    if (!this.lotFailed) this.lotAt = Date.now();
    else if (other) this.lotAt = null;

    // Asked at every reading (the server keeps it): a minimum or a voter may change while no count does.
    // The effect of a stop is an advice of now: not asked at a past date.
    const exposure = at === undefined && !signal.aborted ? await this.api.exposureAll(cluster, at, signal).catch(() => null) : null;
    if (run !== this.run) return;
    const unknown = exposure?.min_unknown;
    const each = (l: Exposures['racks'] | undefined) => (unknown ? (l ?? []).map((e) => ({ min_unknown: unknown, ...e })) : l!);
    this.exposure = exposure && { ...exposure, racks: each(exposure.racks), machines: each(exposure.machines), brokers: each(exposure.brokers) };
    if (Date.now() - this.gridsAt >= GRIDS_MS) await this.readGrids(cluster, at, win, axis, map, signal, run);
    if (issuesR.status === 'rejected') throw issuesR.reason;
    await timed;
  }

  /** Writes its own outcome, unless the load is replaced or cancelled by then; never fails. */
  private async readWrites(cluster: string, at: number | undefined, signal: AbortSignal, run: number) {
    const w = await this.api.writes!(cluster, at, signal).catch(() => undefined);
    if (run !== this.run || signal.aborted) return;
    this.writesFailed = !w;
    if (w) {
      this.writes = w;
      this.writesAt = Date.now();
    }
  }

  private async readGrids(cluster: string, at: number | undefined, win: string | null, axis: BoardAxis, map: ClusterMap, signal: AbortSignal, run: number) {
    const started = Date.now();
    const { cols, step } = periodColumns(win);
    const to = Math.floor((at ?? started) / 1000 / step) * step + step;
    const from = to - cols * step;
    const ids = brokersOf(map).map((b) => b.id);
    const machines = [...new Set(map.racks.flatMap((r) => r.machines.map((m) => m.name)))];
    const read = async ({ kind, keys }: GridRequest): Promise<Grid | null> => {
      const parts: string[][] = [];
      for (let i = 0; i < keys.length; i += CHUNK) parts.push(keys.slice(i, i + CHUNK));
      if (!parts.length) return null;
      const grids = await Promise.all(parts.map((k) => this.api.grid(cluster, kind, { keys: k }, from * 1000, to * 1000, cols, at, signal)));
      return { ...grids[0], rows: grids.flatMap((g) => g.rows ?? []) };
    };
    const requests = gridRequests(ids, machines);
    const [answers, disks] = await Promise.all([
      Promise.all(requests.map((r) => read(r).catch(() => undefined))),
      axis === 'disk' && at === undefined ? this.api.disks(cluster, signal).then((s) => s.items).catch(() => null) : null,
    ]);
    if (run !== this.run) return;
    const got = Object.fromEntries(requests.map((r, i) => [r.name, answers[i]])) as Record<GridRequest['name'], Grid | null | undefined>;
    const was = this.grids;
    // A grid that failed keeps its last columns.
    const keep = (name: GridRequest['name'], old: Grid | null | undefined) => (got[name] === undefined ? (old ?? null) : got[name]!);
    const metrics = keep('metric', was?.metrics);
    // Without the new estimate, the merged rates of before stand for it: they hold its lines.
    const est = keep('est', was?.rates);
    const rows = est?.rows ?? [];
    this.grids = {
      rates: est,
      estimated: [...new Set(rows.filter((r) => r.estimated?.length && /\|bytes_(in|out)$/.test(r.key)).map((r) => Number(r.key.slice(0, r.key.indexOf('|')))))],
      metrics,
      disk: keep('disk', was?.disk),
      diskRatio: keep('diskRatio', was?.diskRatio),
      leaders: keep('leaders', was?.leaders),
      served: keep('served', was?.served),
      replicas: keep('replicas', was?.replicas),
      memory: keep('memory', was?.memory),
    };
    if (disks) this.disks = disks;
    this.gridsAt = signal.aborted ? 0 : started;
  }
}
