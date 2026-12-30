// What the column of the Health of a broker says is to be done, and about what. Pure: no Svelte, no DOM, no clock. Times are in ms.
import type { BoardRow } from '../../../lib/api/groups.ts';
import type { BrokerLot } from '../../../lib/api/home.ts';
import { isLate } from '../../groups/plan.ts';
import type { Lu } from '../address.ts';
import type { Disk, Facts } from './facts.ts';

export type Detail =
  | { kind: 'lost' | 'mute' | 'none' | 'kafka' | 'replication' | 'leaders' | 'cpu' }
  | { kind: 'disk'; disk: Disk };

/** The mean of the brokers whose processor and memory are measured. */
export function clusterMean(lot: Pick<BrokerLot, 'brokers'> | null | undefined) {
  const of = (id: 'cpu' | 'ram') => {
    const all = lot?.brokers?.map((b) => b.cells[id]?.value).filter((v): v is number => v !== undefined) ?? [];
    return all.length ? all.reduce((a, v) => a + v, 0) / all.length : null;
  };
  return { cpu: of('cpu'), ram: of('ram') };
}

/** The consumer groups of the rows and those of them that are late. The summary of the board is not asked: it counts the whole cluster,
 *  whatever the filter. */
export const groupsOf = (rows: Pick<BoardRow, 'behind'>[], partial?: boolean) => ({ total: rows.length, late: rows.filter((r) => isLate(r as BoardRow)).length, ...(partial ? { partial: true } : {}) });

/** The share of a disk under which it takes partitions of a neighbour. */
const ROOM = 0.7;

const fullest = (f: Facts) => [...f.disks].sort((a, b) => (b.used ?? -1) - (a.used ?? -1))[0] as Disk | undefined;

export function detailOf(f: Facts, lu: Lu | null): Detail {
  const band = lu && 'band' in lu ? lu.band : null;
  if (f.lost && (!lu || band === 'leaders')) return { kind: 'lost' };
  if (lu && 'disk' in lu) {
    const disk = f.disks.find((d) => d.dir === lu.disk);
    if (disk) return { kind: 'disk', disk };
  }
  if (band === 'disk') {
    const disk = fullest(f);
    if (disk) return { kind: 'disk', disk };
  }
  if (band === 'kafka' || band === 'replication' || band === 'leaders' || band === 'cpu') return { kind: band };
  return { kind: f.mute ? 'mute' : f.none ? 'none' : 'kafka' };
}

export type Todo =
  | { key: 'mute' | 'none' | 'cpuHot' }
  | { key: 'behind'; at: number }
  | { key: 'caughtUp'; from: number; to: number }
  | { key: 'moveToDisk'; from: Disk; to: Disk };

/** Whether the processor or the memory, as measured now, is over its threshold; null when it cannot be said. */
export function loadHot(cpu: number | undefined, ram: number | undefined, warn: number): boolean | null {
  if ([cpu, ram].some((v) => v !== undefined && v >= warn)) return true;
  return cpu === undefined || ram === undefined ? null : false;
}

/** The other broker of the rack that writes the least among those whose disk is read and has room. */
export function roomFor(brokers: BrokerLot['brokers'], id: number): number | undefined {
  const rack = brokers?.find((b) => b.id === id)?.rack;
  return (brokers ?? [])
    .filter((b) => b.id !== id && b.rack === rack && b.state === 'ok' && b.cells.bytes_in && (b.cells.disk?.value ?? 1) < ROOM)
    .sort((a, b) => a.cells.bytes_in!.value - b.cells.bytes_in!.value)[0]?.id;
}

/** What the pane says of the object chosen, beside the common advice of the broker (lib/objectAdvice.ts); null when it has nothing of its own. */
export function todoOf(f: Facts, d: Detail, { hot }: { hot: boolean | null }): Todo | null {
  if (d.kind === 'lost' || f.stale) return null;
  if (d.kind === 'mute' || d.kind === 'none') return { key: d.kind };
  if (d.kind === 'disk') {
    const { disk } = d;
    if (disk.level === null || disk.level === 'ok') return null;
    const to = f.disks.filter((o) => o !== disk && o.level === 'ok' && !o.offline).sort((a, b) => a.used! - b.used!)[0];
    return to ? { key: 'moveToDisk', from: disk, to } : null;
  }
  if (d.kind === 'replication') {
    const { now, since, back } = f.isr;
    if (now > 0) return since === null ? null : { key: 'behind', at: since };
    return back && !f.empty ? { key: 'caughtUp', ...back } : null;
  }
  return d.kind === 'cpu' && hot && !f.mute ? { key: 'cpuHot' } : null;
}
