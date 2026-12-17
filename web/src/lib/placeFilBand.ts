// The model of the band of five tiles of the first view of a rack or of a machine (the thread). Pure: types only from the api, no
// wording (the screen says it), no clock, no network. A figure that is not known is null, never 0.
import type { MapBroker } from './api/home';
import type { Cells } from './fil.ts';
import { BALANCE_WARN, type Tone } from './brokerFilBand.ts';
import type { PlaceFil, Scope } from './placeFil.ts';
import type { PlaceDisk } from './placeDisk.ts';

export type { Tone };

/** Resources read from the agents: a machine = its own; a rack = the mean (`cpu`) and the highest (`cpuMax`) of its machines with an agent. */
export interface PlaceResources {
  state: 'ok' | 'no_agent';
  cpu: number | null; cpuMax: number | null; ram: number | null; netIn: number | null; netOut: number | null;
  cpuCells: Cells | null;
}
/** The file system of a machine with an agent (its figures win over the disk of its brokers). */
export interface PlaceFs { mount: string; usedRatio: number | null; cells: Cells; daysLeft: number | null; fullAt: number | null }

export interface PlaceBandInput {
  scope: Scope;
  fil: PlaceFil;
  members: MapBroker[];
  /** Replicas out of the ISR of the moment (sum of the map). */
  outOfIsrNow: number;
  /** CPU and RAM thresholds (share of the limit), passed by the caller. */
  limits: { warn: number; bad: number };
  /** null = not read yet. */
  resources: PlaceResources | null;
  /** Disk of the brokers (`placeDisk`), null = not read; `fs` wins when present. */
  disk: PlaceDisk | null;
  fs: PlaceFs | null;
  /** Alert threshold of the disk, as a share of the capacity (the one given to `placeDisk`; read here for `fs`). */
  threshold: number;
}

export interface LoadTile {
  key: 'load'; scope: Scope; state: 'ok' | 'no_agent'; tone: Tone;
  /** Rack: share of the written flow of the cluster, and share of its brokers. */
  share: number | null; brokersShare: number | null;
  cpu: number | null; cpuMax: number | null; ram: number | null;
  leaders: number; replicas: number; spark: Cells | null;
}
export interface FlowTile { key: 'flow'; tone: Tone; written: number | null; read: number | null; readState: 'ok' | 'unmeasured'; netIn: number | null; netOut: number | null; spark: Cells | null }
export interface LagTile { key: 'lag'; state: 'ok' | 'no_history'; tone: Tone; outOfIsr: number; windowMax: number | null; replicated: number | null; spark: Cells | null }

const known = (c: Cells): number[] => c.filter((v): v is number => v !== null && Number.isFinite(v));
const maxOf = (c: Cells): number | null => { const k = known(c); return k.length ? Math.max(...k) : null; };
const sum = (ms: MapBroker[], f: (b: MapBroker) => number) => ms.reduce((n, b) => n + f(b), 0);

export function loadTile(i: PlaceBandInput): LoadTile {
  const r = i.resources, agent = r?.state === 'ok';
  const base = { key: 'load' as const, scope: i.scope, leaders: sum(i.members, (b) => b.leaders), replicas: sum(i.members, (b) => b.replicas) };
  if (i.scope === 'rack') {
    const { now, brokers } = i.fil.share;
    // A rack that takes more of the flow than its share of brokers: warn (same threshold as the balance).
    const tone: Tone = now !== null && brokers > 0 && now / brokers - 1 > BALANCE_WARN ? 'warn' : 'ok';
    const own = i.fil.racks?.rows.find((x) => x.own);
    return { ...base, state: 'ok', tone, share: now, brokersShare: brokers, cpu: agent ? r.cpu : null, cpuMax: agent ? r.cpuMax : null, ram: null, spark: own?.share ?? null };
  }
  if (!r || !agent) return { ...base, state: 'no_agent', tone: '', share: null, brokersShare: null, cpu: null, cpuMax: null, ram: null, spark: null };
  const vals = [r.cpu, r.ram].filter((v): v is number => v !== null);
  const tone: Tone = vals.some((v) => v >= i.limits.bad) ? 'bad' : vals.some((v) => v >= i.limits.warn) ? 'warn' : 'ok';
  return { ...base, state: 'ok', tone, share: null, brokersShare: null, cpu: r.cpu, cpuMax: null, ram: r.ram, spark: r.cpuCells };
}

export function flowTile(i: PlaceBandInput): FlowTile {
  const net = i.scope === 'machine' && i.resources?.state === 'ok' ? i.resources : null;
  return { key: 'flow', tone: '', written: i.fil.writtenNow, read: i.fil.readNow, readState: i.fil.readState, netIn: net?.netIn ?? null, netOut: net?.netOut ?? null, spark: i.fil.written };
}

export function lagTile(i: PlaceBandInput): LagTile {
  const windowMax = maxOf(i.fil.outOfIsr);
  // From one replica out of the ISR, now or in the window: warn.
  const tone: Tone = i.outOfIsrNow > 0 || (windowMax !== null && windowMax > 0) ? 'warn' : '';
  return { key: 'lag', state: windowMax === null ? 'no_history' : 'ok', tone, outOfIsr: i.outOfIsrNow, windowMax, replicated: i.fil.replicatedNow, spark: windowMax === null ? null : i.fil.outOfIsr };
}

export interface SizeTile {
  key: 'size'; source: 'fs' | 'disk' | 'none'; tone: Tone;
  usedNow: number | null; total: number | null; ratioNow: number | null;
  daysLeft: number | null; fullAt: number | null; over: boolean; spark: Cells | null;
  /** What the figures name: the mount of the fullest file system (`fs`), or the id of the fullest broker (`disk`). */
  mount: string | null; fullest: number | null;
}
export interface BalanceTile {
  key: 'balance'; state: 'ok' | 'alone' | 'no_mean'; tone: Tone;
  /** The broker (not lost) furthest from an even split of the object's flow: `gap = share * n - 1`. */
  worst: { id: number; share: number; gap: number; expected: number } | null;
  /** The object against its peers (`fil.standing`). */
  place: PlaceFil['standing'];
  spark: Cells | null;
}
export interface PlaceBand { load: LoadTile; flow: FlowTile; lag: LagTile; size: SizeTile; balance: BalanceTile }

export function sizeTile(i: PlaceBandInput): SizeTile {
  const { fs, disk } = i;
  const soon = (d: number | null) => d !== null && d < 7;
  if (fs) {
    const over = fs.usedRatio !== null && fs.usedRatio >= i.threshold;
    return { key: 'size', source: 'fs', tone: over ? 'bad' : soon(fs.daysLeft) ? 'warn' : '', usedNow: null, total: null, ratioNow: fs.usedRatio, daysLeft: fs.daysLeft, fullAt: fs.fullAt, over, spark: fs.cells.length ? fs.cells : null, mount: fs.mount, fullest: null };
  }
  if (!disk) return { key: 'size', source: 'none', tone: '', usedNow: null, total: null, ratioNow: null, daysLeft: null, fullAt: null, over: false, spark: null, mount: null, fullest: null };
  const daysLeft = disk.fullest?.daysLeft ?? null;
  return { key: 'size', source: 'disk', tone: disk.over ? 'bad' : soon(daysLeft) ? 'warn' : '', usedNow: disk.usedNow, total: disk.total, ratioNow: disk.ratioNow, daysLeft, fullAt: disk.fullest?.fullAt ?? null, over: disk.over, spark: disk.cells.length ? disk.cells : null, mount: null, fullest: disk.fullest?.id ?? null };
}

export function balanceTile(i: PlaceBandInput): BalanceTile {
  const f = i.fil, n = i.members.filter((b) => !b.lost).length;
  const place = f.standing;
  const none = { key: 'balance' as const, worst: null, place, spark: null };
  if (n <= 1) return { ...none, state: 'alone', tone: '' };
  if (!f.writtenNow) return { ...none, state: 'no_mean', tone: '' };
  // Every broker of the object counts, shown as a line of the thread or not; lost brokers and unmeasured ones are set aside.
  const lost = new Set(i.members.filter((b) => b.lost).map((b) => b.id));
  let worst: BalanceTile['worst'] = null, cells: Cells | null = null;
  for (const l of f.each) {
    if (l.now === null || lost.has(l.id)) continue;
    const share = l.now / f.writtenNow, gap = share * n - 1;
    if (!worst || Math.abs(gap) > Math.abs(worst.gap)) { worst = { id: l.id, share, gap, expected: 1 / n }; cells = l.cells; }
  }
  const spark = cells ? cells.map((v, c) => (v !== null && f.written[c] ? v / (f.written[c] as number) : null)) : null;
  // Never bad: an uneven split is not an outage (the server's hot-spot problem is a warn).
  const uneven = (worst && Math.abs(worst.gap) > BALANCE_WARN) || (place && Math.abs(place.gap) > BALANCE_WARN);
  return { key: 'balance', state: 'ok', tone: uneven ? 'warn' : 'ok', worst, place, spark };
}

export const placeBand = (i: PlaceBandInput): PlaceBand => ({ load: loadTile(i), flow: flowTile(i), lag: lagTile(i), size: sizeTile(i), balance: balanceTile(i) });
