// One line per broker, machine and rack of the board: its word of state and what stands out. Nothing is judged again:
// the word is the level of the map, what stands out is `out` of the lot; a measure that is not read has no cell.
import { DISK_WARN, diskTone } from '../../../lib/limits.ts';
import type { BrokerLot, ClusterMap, LotBroker, LotCell, LotGroup, LotMeasureId, MapBroker, ObjectLevel, LotMeasure } from '../../../lib/api/home.ts';

export type Word = 'ok' | 'watch' | 'treat' | 'unmeasured';
export type Tone = 'bad' | 'warn' | '';
export type Cells = Partial<Record<LotMeasureId, LotCell>>;

const RANK: Record<Tone, number> = { '': 0, warn: 1, bad: 2 };
/** The worst of the tones of the brokers present: the mean of a machine or a rack would hide a full disk among empty ones. */
const worst = (brokers: BrokerFact[]): Tone => brokers.filter((b) => !b.lost).reduce<Tone>((w, b) => (RANK[b.disk] > RANK[w] ? b.disk : w), '');

/** The measures whose gap to the neighbours is « to watch », without an alert. */
const WATCHED: LotMeasureId[] = ['bytes_in', 'bytes_out', 'disk', 'leaders'];

interface Line {
  word: Word;
  cause?: string;
  cells: Cells;
  /** The measures on which it stands above its neighbours, or its disk above its thresholds. */
  over: LotMeasureId[];
  disk: Tone;
}

export interface BrokerFact extends Line {
  id: number;
  rack: string;
  machine: string;
  /** What the map says of it: counts, roles, isolation, network differences. */
  map: MapBroker;
  lot?: LotBroker;
  lost: boolean;
  /** Present and holding no replica: not an absence. */
  empty: boolean;
  /** Set aside by the collection: its values are those of `map.values_at`. */
  stale: boolean;
}

export interface MachineFact extends Line {
  name: string;
  rack: string;
  lost: boolean;
  brokers: BrokerFact[];
  partial?: LotGroup['partial'];
}

export interface RackFact extends MachineFact {
  machines: MachineFact[];
}

export interface Facts {
  brokers: BrokerFact[];
  machines: MachineFact[];
  racks: RackFact[];
  /** The objective of filling of the disks (0 to 1) that the tones of `disk` were judged with. */
  objective: number;
  /** The measures with enough neighbours to compare (3 counted values at least). */
  compared: LotMeasureId[];
  /** By measure, why the lot says nothing of it on some broker. */
  why?: Partial<Record<LotMeasureId, NonNullable<LotMeasure['why']>>>;
}

function line(level: ObjectLevel | undefined, cells: Cells, objective: number): Line {
  const over = (Object.keys(cells) as LotMeasureId[]).filter((m) => cells[m]!.out === 'over');
  let word: Word = level?.state === 'bad' ? 'treat' : level?.state === 'warn' ? 'watch' : level?.state === 'mute' ? 'unmeasured' : 'ok';
  if (word === 'ok' && WATCHED.some((m) => cells[m]?.uneven)) word = 'watch';
  return { word, cause: level?.cause, cells, over, disk: cells.disk ? diskTone(cells.disk.value, objective) : '' };
}

export function facts(map: ClusterMap, lots: Partial<Record<'broker' | 'rack' | 'machine', BrokerLot>>, objective: number = DISK_WARN): Facts {
  const of = new Map((lots.broker?.brokers ?? []).map((b) => [b.id, b]));
  const group = (by: 'rack' | 'machine', name: string, rack: string) => lots[by]?.groups?.find((g) => g.name === name && g.rack === rack);
  const racks: RackFact[] = map.racks.map((r) => {
    const machines: MachineFact[] = r.machines.map((m) => {
      const brokers = m.brokers.map((b): BrokerFact => {
        const lot = of.get(b.id);
        return {
          ...line(b.level, lot?.cells ?? {}, objective),
          id: b.id, rack: r.name, machine: m.name, map: b, lot,
          lost: b.lost,
          empty: !b.lost && b.replicas === 0,
          stale: b.stale_since !== undefined,
        };
      });
      const g = group('machine', m.name, r.name);
      return { ...line(m.level, g?.cells ?? {}, objective), disk: worst(brokers), name: m.name, rack: r.name, lost: m.lost, brokers, partial: g?.partial };
    });
    const g = group('rack', r.name, r.name);
    const brokers = machines.flatMap((m) => m.brokers);
    return { ...line(r.level, g?.cells ?? {}, objective), disk: worst(brokers), name: r.name, rack: r.name, lost: r.lost, machines, brokers, partial: g?.partial };
  });
  const machines = racks.flatMap((r) => r.machines);
  return {
    brokers: machines.flatMap((m) => m.brokers),
    machines,
    racks,
    objective,
    compared: (lots.broker?.measures ?? []).filter((m) => m.median !== undefined).map((m) => m.id),
    why: Object.fromEntries((lots.broker?.measures ?? []).flatMap((m) => (m.why ? [[m.id, m.why]] : []))),
  };
}

/** The sum of a measure over the brokers that have it; null when none has: not measured is not zero. */
export function total(brokers: BrokerFact[], measure: LotMeasureId): number | null {
  const values = brokers.flatMap((b) => (b.cells[measure] ? [b.cells[measure]!.value] : []));
  return values.length ? values.reduce((a, v) => a + v, 0) : null;
}

/** The bytes taken and held by the disks of the brokers present, a disk shared by several directories once; null when no size is known. */
export function diskSpace(brokers: BrokerFact[]): { used: number; total: number; missing?: number } | null {
  // `missing`: brokers present with a disk that is not measured, so that both sums are floors.
  let used = 0, held = 0, missing = 0;
  for (const { map: b, lost } of brokers) {
    if (lost) continue;
    const shared = new Set<number>();
    const dirs = b.dirs?.filter((d) => d.total >= 0 && !d.offline && !(d.same_disk && shared.has(d.total) ? true : (d.same_disk && shared.add(d.total), false)));
    const disks = dirs?.length ? dirs.map((d) => [d.used, d.total]) : b.disk_total > 0 ? [[b.disk_total - b.disk_usable, b.disk_total]] : [];
    if (!disks.length || b.dirs?.some((d) => d.total < 0 || d.offline)) missing++;
    for (const [u, t] of disks) (used += u), (held += t);
  }
  return held ? { used, total: held, ...(missing ? { missing } : {}) } : null;
}

/** The broker that stands out, on the first of these measures where one does: of those, the one that takes the most. The verdict and the tab name the same. */
export function oddOf(brokers: BrokerFact[], measures: readonly LotMeasureId[]): { broker: BrokerFact; measure: LotMeasureId } | undefined {
  for (const measure of measures) {
    const broker = brokers.filter((b) => !b.lost && b.cells[measure]?.uneven).sort((a, b) => b.cells[measure]!.value - a.cells[measure]!.value)[0];
    if (broker) return { broker, measure };
  }
  return undefined;
}
