// The readings of the Health tab of a host, put together as `facts` takes them. A reading that fails keeps the last value.
import { api } from '../../../lib/api';
import type { Grid } from '../../../lib/api/flow.ts';
import { healthApi } from '../../../lib/api/health';
import { ApiError } from '../../../lib/api';
import type { BrokerDetail, BrokerLot, MetricsAnswer } from '../../../lib/api/home';
import { compareShift, type Compare } from '../../../lib/curveCompare';
import { readPeriod } from '../../../lib/groupRead';
import { readingFailed } from '../served';
import type { Input } from './facts';

const SERIES = ['fs_used_ratio', 'disk_written_bytes', 'disk_read_bytes', 'net_receive_bytes', 'net_transmit_bytes'];

export type Read = Omit<Input, 'at' | 'now'> & { lot: BrokerLot | null; past: { hostGrid: Grid | null; flows: Grid | null } | null; failed: boolean; partial: boolean; readAt: number };
export interface Asked {
  cluster: string;
  host: string;
  ids: number[];
  agent: boolean;
  at: number | undefined;
  win: string | null;
  cmp?: Compare;
}

export async function read({ cluster: c, host, ids, agent, at, win, cmp }: Asked, last: Read | null, signal: AbortSignal): Promise<Read> {
  const kept = <T>(r: PromiseSettledResult<T>, was: T): T => (r.status === 'fulfilled' ? r.value : was);
  const { from, to, cols } = readPeriod(win, at ?? Date.now());
  const grid = (kind: Parameters<typeof api.grid>[1], keys: string[]) => (keys.length ? api.grid(c, kind, { keys }, from, to, cols, at, signal) : Promise.resolve(null));
  const none = async (): Promise<MetricsAnswer | null> => {
    if (!agent) return null;
    try {
      return await api.hostMetrics(c, host, at, signal);
    } catch (e) {
      if (e instanceof ApiError && e.code === 'no_metrics') return null;
      throw e;
    }
  };
  // Without the brokers of the host there is nothing to draw: this failure is the screen's to say.
  let dropped = false;
  const brokers = await Promise.all(ids.map((id) => api.broker(c, id, at, signal))).catch((e: unknown): BrokerDetail[] => {
    if (!last) throw e;
    dropped = true;
    return last.brokers as BrokerDetail[];
  });
  const [metrics] = await Promise.allSettled([none()]);
  const m = kept(metrics, last?.metrics ?? null);
  // A failure is not "no agent": `no_metrics` is the only answer that says so.
  const unread = metrics.status === 'rejected' && (!last || !!last.unread);
  const hostKeys = m ? [`${host}|cpu_busy|`, `${host}|memory_used_ratio|`, ...m.items.filter((x) => SERIES.includes(x.metric) && x.item).map((x) => `${host}|${x.metric}|${x.item}`)] : [];
  // A silent agent may name no mount: the series of the disks are then those of the directories.
  const flowKeys = ids.flatMap((id) => [`${id}|bytes_in`, `${id}|bytes_out`]);
  const [hostGrid, rate, ratio, isr, disks, lot] = await Promise.allSettled([
    grid('host_metric', hostKeys.slice(0, 200)),
    grid('broker_rate', flowKeys),
    grid('broker_disk_ratio', ids.map(String)),
    grid('broker_out_of_isr', ids.map(String)),
    at === undefined ? healthApi.disks(c, signal).then((d) => d.items) : Promise.resolve(null),
    api.brokerLot(c, 'machine', at, signal),
  ] as const);
  // The period compared: the same keys, read a shift earlier.
  let past: Read['past'] = null;
  if (cmp) {
    const back = compareShift(cmp) * 1000;
    const before = (kind: 'host_metric' | 'broker_rate', keys: string[]) =>
      keys.length ? api.grid(c, kind, { keys }, from - back, to - back, cols, at, signal) : Promise.resolve(null);
    const [h, r2] = await Promise.allSettled([before('host_metric', hostKeys.slice(0, 200)), before('broker_rate', flowKeys)] as const);
    past = { hostGrid: kept(h, null), flows: kept(r2, null) };
  }
  // The server gives, column by column, the agent where it measured and the estimate otherwise.
  const flows = kept<Grid | null>(rate, null);
  // What is drawn is then, in part at least, the reading before.
  const failed = !!last && (dropped || [metrics, hostGrid, rate, ratio, isr, disks, lot].some(readingFailed));
  // Some of the first reading is missing: nothing may be said to be well on the rest.
  const partial = (!last || last.partial) && [hostGrid, rate, ratio, isr, disks, lot].some(readingFailed);
  return {
    failed,
    partial,
    readAt: failed ? last!.readAt : Date.now(),
    host,
    brokers,
    metrics: m,
    unread,
    hostGrid: kept(hostGrid, last?.hostGrid ?? null),
    flows: flows ?? (last?.flows ?? null),
    estimated: ids.filter((id) => flows?.rows.some((r) => r.key.startsWith(`${id}|`) && r.estimated?.length)),
    ratio: kept(ratio, last?.ratio ?? null),
    isr: kept(isr, last?.isr ?? null),
    disks: kept(disks, last?.disks ?? null),
    lot: kept(lot, last?.lot ?? null),
    past,
  };
}
