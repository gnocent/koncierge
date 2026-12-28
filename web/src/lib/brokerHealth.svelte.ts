// The health of each broker as the cards of the overview and the page of a broker tell it: what the map holds (replicas,
// leaders, disk) and what `/brokers` adds, live only (the bytes per second taken in and sent out, exact from an agent,
// estimated without). It reads `/brokers` once a minute, works out the mean and the maximum of the brokers that are online,
// and marks the hot points: a figure of at least 1.5 times the mean (a relative one, off when the mean is under 1: a cluster
// at rest alerts nothing), or a share of 85 % or more (an absolute one: the disk, the CPU, the RAM). With agents it also
// reads the CPU of each broker and the memory of its machine (`grid`, one column over the last 15 minutes).
import { api, type BrokerVolume, type ClusterMap, type VolumeSource } from './api';
import type { UsualFigure } from './api/flow';
import type { Thresholds } from './limits';
import { HOT_SHARE, isHotDisk } from './hotShare.ts';
import { Poll } from './poll.svelte';
import { eachBroker } from './reading.svelte';

/** A relative figure is hot from this many times the mean of the cluster. */
export const HOT_RATIO = 1.5;
/** Under this mean a relative figure is never hot: nothing happens on a cluster at rest. */
export const HOT_FLOOR = 1;
export { HOT_SHARE };

export type HotKind = 'replicas' | 'leaders' | 'produced' | 'read' | 'disk' | 'cpu' | 'ram';

/** The CPU and the memory are warm from 70 %, hot from 85 %: the absolute scale of their half-dials. */
export const LOAD_THRESHOLDS: Thresholds = { warn: 0.7, bad: HOT_SHARE, inclusive: true };

/** The window of the CPU and of the memory of a card. */
const LOAD_WINDOW_MS = 15 * 60_000;
const GRID_KEYS = 200;

/** The CPU of each broker (by id) and the memory of each machine (by name), as a share from 0 to 1; null: the agent said nothing. */
export interface Load {
  cpu: Map<string, number | null>;
  /** What the whole machine is busy with (by name): the fallback of a broker whose own process is not read. */
  machineCpu: Map<string, number | null>;
  ram: Map<string, number | null>;
  /** The bytes per second taken in and sent out by each broker (by id), over the same window: estimated from the partitions it leads
   *  (`broker_rate`, for every cluster; no `out` where the consumers may read from a replica of their rack), and, at a date in the past
   *  only, measured by its agent (live, `/brokers` says it). null: nothing was written. */
  estIn: Map<string, number | null>;
  estOut: Map<string, number | null>;
  exactIn: Map<string, number | null>;
  exactOut: Map<string, number | null>;
}

export interface BrokerFigures {
  id: number;
  /** In the metadata and answering: the mean and the maximum are those of these brokers. */
  online: boolean;
  replicas: number;
  leaders: number;
  followers: number;
  /** Share of the disk used, 0 to 1; null when unknown. */
  disk: number | null;
  /** Bytes per second taken in: the agent's, else estimated from the partitions the broker leads; null when nothing was written. */
  produced: number | null;
  producedEstimated: boolean;
  /** Bytes per second sent out, the same way; null where no estimate is written (consumers that read from a replica of their rack). */
  read: number | null;
  readEstimated: boolean;
  /** The machine of the broker. */
  host: string;
  /** The CPU of the broker and the memory of its machine, 0 to 1; null when no agent gave them (none, silent, or not exported). */
  cpu: number | null;
  ram: number | null;
  /** Where the bytes come from; undefined when `/brokers` was not read (a date in the past, or not yet). */
  source: VolumeSource | undefined;
  /** When the agent that does not answer went silent (ms). */
  since?: number;
  /** The usual of the bytes taken in and sent out at this hour, from `/brokers` (a broker with an agent, live). */
  usualIn?: UsualFigure;
  usualOut?: UsualFigure;
  hot: HotKind[];
}

export interface HealthMeans {
  replicas: number;
  leaders: number;
  /** Null when no online broker has the figure. */
  produced: number | null;
  read: number | null;
}

export interface Health {
  /** The view is live: `/brokers` is read for it. False at a date in the past, where the bytes are not read. */
  live: boolean;
  /** The cluster reads agents: the cards have a CPU and a RAM, "—" where one is missing. */
  agents: boolean;
  figures: Map<number, BrokerFigures>;
  mean: HealthMeans;
  max: HealthMeans;
  online: number;
}

const mean = (xs: number[]) => (xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : null);
const top = (xs: number[]) => (xs.length ? Math.max(...xs) : null);

/** The figures of every broker of the map, with the mean and the maximum of those online, and the hot points. */
/** What the brokers of a map are: the key changes when a broker comes, goes, moves to another machine or is lost, not at each reading. */
export function layoutKey(map: ClusterMap | null): string {
  if (!map) return '';
  const out: string[] = [];
  eachBroker(map, (b, host) => out.push(`${b.id}@${host}${b.lost ? '!' : ''}`));
  return out.join(',');
}

/**
 * What a broker takes in and sends out: its agent's figure when it answers (live: `/brokers` says so; at a past date: the measure of
 * the window), else the estimate of the partitions it leads (≈). Nothing else: no estimate is made up where none was written.
 */
function bytesOf(id: number, v: BrokerVolume | undefined, load: Load | null) {
  const key = String(id);
  const exactIn = v?.source === 'agent' ? (v.bytes_in ?? null) : (load?.exactIn.get(key) ?? null);
  const exactOut = v?.source === 'agent' ? (v.bytes_out ?? null) : (load?.exactOut.get(key) ?? null);
  const estIn = load?.estIn.get(key) ?? null;
  const estOut = load?.estOut.get(key) ?? null;
  return {
    produced: exactIn ?? estIn,
    producedEstimated: exactIn === null && estIn !== null,
    read: exactOut ?? estOut,
    readEstimated: exactOut === null && estOut !== null,
  };
}

export function summarize(map: ClusterMap, volume: BrokerVolume[] | null, load: Load | null, agents: boolean, live: boolean, diskTarget: number = HOT_SHARE): Health {
  const volumes = new Map((volume ?? []).map((v) => [v.id, v]));
  const figures = new Map<number, BrokerFigures>();
  eachBroker(map, (b, host) => {
    const v = volumes.get(b.id);
    figures.set(b.id, {
      id: b.id,
      online: !b.lost,
      replicas: b.replicas,
      leaders: b.leaders,
      followers: b.followers,
      disk: b.disk_total > 0 ? 1 - b.disk_usable / b.disk_total : null,
      host,
      // The broker's own process, its machine's where its agent says none.
      cpu: load?.cpu.get(String(b.id)) ?? load?.machineCpu.get(host) ?? null,
      ram: load?.ram.get(host) ?? null,
      ...bytesOf(b.id, v, load),
      source: v?.source,
      since: v?.since,
      usualIn: v?.usual?.bytes_in,
      usualOut: v?.usual?.bytes_out,
      hot: [],
    });
  });
  const online = [...figures.values()].filter((f) => f.online);
  const of = (pick: (f: BrokerFigures) => number | null) => online.map(pick).filter((n): n is number => n !== null);
  const [replicas, leaders, produced, read] = [of((f) => f.replicas), of((f) => f.leaders), of((f) => f.produced), of((f) => f.read)];
  const means: HealthMeans = { replicas: mean(replicas) ?? 0, leaders: mean(leaders) ?? 0, produced: mean(produced), read: mean(read) };
  const max: HealthMeans = { replicas: top(replicas) ?? 0, leaders: top(leaders) ?? 0, produced: top(produced), read: top(read) };
  const relative = (n: number | null, m: number | null) => n !== null && m !== null && m >= HOT_FLOOR && n >= HOT_RATIO * m;
  for (const f of online) {
    if (relative(f.replicas, means.replicas)) f.hot.push('replicas');
    if (relative(f.leaders, means.leaders)) f.hot.push('leaders');
    if (relative(f.produced, means.produced)) f.hot.push('produced');
    if (relative(f.read, means.read)) f.hot.push('read');
    if (isHotDisk(f.disk, diskTarget)) f.hot.push('disk');
    if (f.cpu !== null && f.cpu >= HOT_SHARE) f.hot.push('cpu');
    if (f.ram !== null && f.ram >= HOT_SHARE) f.hot.push('ram');
  }
  return { live, agents, figures, mean: means, max, online: online.length };
}

export class BrokerHealth {
  /** What `/brokers` said last; null before the first answer and at a date in the past. */
  volume = $state.raw<BrokerVolume[] | null>(null);
  load = $state.raw<Load | null>(null);
  agents = $state(false);
  live = $state(true);
  /** What the reading of `/brokers` is doing (live only): a figure absent because it is not there yet is not one that does not exist. */
  volumeState = $state<'idle' | 'reading' | 'failed' | 'ok'>('idle');
  readonly summary = $derived.by(() => {
    const map = this.getMap();
    return map ? summarize(map, this.volume, this.load, this.agents, this.live, this.getDiskTarget?.()) : null;
  });

  private poll = new Poll();
  private cluster = '';

  constructor(
    private getMap: () => ClusterMap | null,
    private getDiskTarget?: () => number | undefined,
  ) {}

  /**
   * Reads, every minute while the view is live and once at a date in the past: the bytes of `/brokers` (live only: the route has
   * no date), the bytes estimated from the partitions of each broker (`broker_est`) and, when the cluster has agents, the CPU of the
   * brokers and the memory of their machines. The two are read apart: one
   * that fails leaves the other. What was read stays while the next reading runs; it goes with the cluster, and the bytes with the date.
   */
  start(cluster: string, at: number | undefined, agents: boolean) {
    if (cluster !== this.cluster) {
      this.cluster = cluster;
      this.volume = null;
      this.load = null;
    }
    if (at !== undefined) this.volume = null;
    this.volumeState = at === undefined && this.volume === null ? 'reading' : at === undefined ? this.volumeState : 'idle';
    this.agents = agents;
    this.live = at === undefined;
    this.poll.start(
      async (signal) => {
        const jobs: Promise<void>[] = [];
        if (at === undefined)
          jobs.push(
            api
              .brokersVolume(cluster, signal)
              .then((r) => {
                if (signal.aborted) return;
                this.volume = r.volume ?? [];
                this.volumeState = 'ok';
              })
              .catch((e) => {
                if (!signal.aborted && this.volume === null) this.volumeState = 'failed';
                throw e;
              }),
          );
        jobs.push(
          this.readLoad(cluster, at, agents, signal).then((l) => {
            if (!signal.aborted) this.load = l;
          }),
        );
        await Promise.allSettled(jobs);
      },
      at === undefined,
      60_000,
    );
  }

  stop() {
    this.poll.stop();
  }

  private async readLoad(cluster: string, at: number | undefined, agents: boolean, signal: AbortSignal): Promise<Load> {
    const map = this.getMap();
    const out: Load = { cpu: new Map(), machineCpu: new Map(), ram: new Map(), estIn: new Map(), estOut: new Map(), exactIn: new Map(), exactOut: new Map() };
    if (!map) return out;
    const [brokers, hosts] = [new Set<string>(), new Set<string>()];
    eachBroker(map, (b, host) => {
      if (!b.lost) {
        brokers.add(String(b.id));
        hosts.add(host);
      }
    });
    const to = at ?? Date.now();
    const read = async (kind: 'broker_metric' | 'host_metric' | 'broker_rate', keys: string[], into: Map<string, number | null>, name: (key: string) => string, estimated?: Map<string, number | null>) => {
      for (let i = 0; i < keys.length; i += GRID_KEYS) {
        // A failure leaves the figures out: "—" on the card, never a made-up value.
        const g = await api.grid(cluster, kind, { keys: keys.slice(i, i + GRID_KEYS) }, to - LOAD_WINDOW_MS, to, 1, at, signal).catch(() => null);
        for (const row of g?.rows ?? []) {
          // broker_rate says, column by column, which are taken from the estimate: the one column is then the estimate's.
          const into1 = estimated && row.estimated?.includes(0) ? estimated : into;
          into1.set(name(row.key), row.cells[0] ?? null);
        }
      }
    };
    const ids = [...brokers];
    const byId = (k: string) => k.split('|')[0];
    // One reading of a rate of a broker, for every cluster: the agent where it measured, the estimate where it did not (broker_rate).
    await read('broker_rate', ids.map((id) => `${id}|bytes_in`), out.exactIn, byId, out.estIn);
    await read('broker_rate', ids.map((id) => `${id}|bytes_out`), out.exactOut, byId, out.estOut);
    if (agents) {
      await read('broker_metric', ids.map((id) => `${id}|process_cpu`), out.cpu, byId);
      await read('host_metric', [...hosts].map((h) => `${h}|memory_used_ratio|`), out.ram, byId);
      await read('host_metric', [...hosts].map((h) => `${h}|cpu_busy|`), out.machineCpu, byId);
    }
    return out;
  }
}
