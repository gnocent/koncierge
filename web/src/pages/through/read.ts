// What an Activity tab reads: what goes through the scope, and for a broker alone its requests, its disk, its stops and since when it is
// lost. What fails keeps the last value; the flow itself failing fails the reading.
import { api } from '../../lib/api';
import { healthApi, type DiskItem } from '../../lib/api/health';
import { throughApi, type Rates, type Through, type ThroughQuery } from '../../lib/api/through';
import { fullFirst } from '../../lib/diskFull';
import { settled } from '../../lib/groupRead';
import { addedIsr } from './isr';
import { placeDisks, type DiskSeries, type Input } from './bands';

export interface Asked {
  cluster: string;
  query: ThroughQuery & { from: number; to: number; cols: number };
  /** The broker whose page it is; absent for a machine or a rack. */
  broker?: { id: number; total: number | null; lost: boolean };
  /** The brokers of a machine or a rack. */
  place?: { id: number; total: number | null; lost: boolean }[];
}

export interface Read {
  answer: Through;
  /** The answer without family nor search, for the head: absent when the answer is that one. */
  whole?: Through;
  requests?: Input['requests'];
  disk?: DiskSeries;
  /** Of a machine or a rack: a disk per broker, and since when those that are lost have been. */
  disks?: DiskSeries[];
  /** Of a rack: its replicas out of the ISR, summed over its brokers. */
  isr?: Rates;
  gone?: Map<number, number | null>;
  /** Of a machine or a rack: how many times its neighbours each broker writes. */
  times?: Map<number, number>;
  runs?: Input['runs'];
  lostSince: number | null;
  readAt: number;
  /** Why the disks or the requests could not be read, when one of them could not: their band has the last value, or is not there. */
  failed?: string;
}

const why = (...parts: PromiseSettledResult<unknown>[]) => parts.flatMap((p) => (p.status === 'rejected' ? [String(p.reason?.message ?? p.reason)] : []))[0];

/** A machine or a rack: the disks of its brokers, and the loss of those that are lost. */
async function readPlace({ cluster: c, query, place }: Asked, answer: Through, last: Read | null, signal: AbortSignal): Promise<Read> {
  const { from, to, cols, at } = query;
  const keys = place!.map((b) => String(b.id));
  const [disk, lot, isr] = await Promise.allSettled([
    api.grid(c, 'broker_disk', { keys }, from, to, cols, at, signal),
    api.brokerLot(c, 'broker', at, signal),
    query.scope === 'rack' ? api.grid(c, 'broker_out_of_isr', { keys }, from, to, cols, at, signal) : Promise.resolve(null),
  ] as const);
  let disks = last?.disks;
  if (disk.status === 'fulfilled') {
    disks = placeDisks(place!, disk.value.rows, cols);
  }
  const gone = new Map<number, number | null>();
  for (const b of place!) if (b.lost) gone.set(b.id, (lot.status === 'fulfilled' ? lot.value.brokers?.find((o) => o.id === b.id)?.lost_since : undefined) ?? last?.gone?.get(b.id) ?? null);
  let times = last?.times;
  if (lot.status === 'fulfilled') {
    times = new Map();
    for (const b of lot.value.brokers ?? []) if (b.cells.bytes_in?.times !== undefined) times.set(b.id, b.cells.bytes_in.times);
  }
  const sums = isr.status === 'fulfilled' ? (isr.value ? addedIsr(isr.value.rows, cols) : undefined) : last?.isr;
  return { answer, disks, isr: sums, gone, times, lostSince: null, readAt: Date.now(), failed: why(disk, isr) };
}

const REQUESTS = ['produce_requests', 'fetch_requests', 'request_queue_size'];

export async function readThrough(asked: Asked, last: Read | null, signal: AbortSignal): Promise<Read> {
  const { cluster: c, query, broker, place } = asked;
  const filtered = !!(query.family || query.q);
  const [answer, whole] = await Promise.all([
    throughApi.through(c, query, signal),
    filtered ? throughApi.through(c, { ...query, family: undefined, q: undefined }, signal) : undefined,
  ]);
  if (place) return { ...(await readPlace(asked, answer, last, signal)), whole };
  if (!broker) return { answer, whole, lostSince: null, readAt: Date.now() };
  const { from, to, cols, at } = query;
  const id = String(broker.id);
  const grid = (kind: Parameters<typeof api.grid>[1], keys: string[]) => api.grid(c, kind, { keys }, from, to, cols, at, signal);
  const keys = REQUESTS.map((m) => `${id}|${m}`);
  const [own, est, disk, full, runs, lot] = await Promise.allSettled([
    grid('broker_metric', keys),
    grid('broker_est', keys),
    grid('broker_disk', [id]),
    // The date a disk is full is one of now.
    at === undefined ? healthApi.disks(c, signal).then((r) => r.items) : Promise.resolve<DiskItem[]>([]),
    api.brokerRuns(c, broker.id, at, signal),
    api.brokerLot(c, 'broker', at, signal),
  ] as const);

  let requests = last?.requests;
  if (own.status === 'fulfilled') {
    const none: Rates = Array(cols).fill(null);
    const of = (key: string) => own.value.rows.find((r) => r.key === key)?.cells ?? (est.status === 'fulfilled' ? est.value.rows.find((r) => r.key === key)?.cells : undefined) ?? none;
    requests = { written: of(keys[0]), read: of(keys[1]), queue: of(keys[2]) };
  }
  let kept = last?.disk;
  if (disk.status === 'fulfilled') {
    const cells = disk.value.rows.find((r) => r.key === id)?.cells;
    const known = cells?.filter((v): v is number => v !== null) ?? [];
    // One line by directory: the first that fills is the date of the broker.
    const dirs = settled(full, []).filter((d) => d.scope === 'broker' && d.name === id);
    const [first] = dirs.map((d) => ({ item: d.item, at: fullFirst(d) })).filter((d) => d.at !== undefined).sort((p, q) => p.at! - q.at!);
    const fullDir = dirs.length > 1 ? first?.item?.split('/').filter(Boolean).at(-1) : undefined;
    kept = known.length ? { id: broker.id, cells: cells!, now: known.at(-1)!, total: broker.total, fullAt: first?.at ?? null, fullDir } : undefined;
  }
  const mine = lot.status === 'fulfilled' ? lot.value.brokers?.find((b) => b.id === broker.id) : undefined;
  return {
    answer,
    whole,
    requests,
    disk: kept,
    runs: runs.status === 'fulfilled' ? runs.value.items : last?.runs,
    lostSince: lot.status === 'fulfilled' ? (mine?.lost_since ?? null) : (last?.lostSince ?? null),
    readAt: Date.now(),
    failed: why(own, est, disk),
  };
}
