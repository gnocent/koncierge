// The model of the band of five tiles of the first view of a broker (the thread). Pure: types only from the api, no wording
// (the screen formats and says it), no clock, no network. A figure that is not known is null, never 0.
import type { Grid } from './api/flow';
import type { Cells } from './fil.ts';
import { diskOver, lastOf, type BrokerDisk, type BrokerFil, type BrokerResources } from './brokerFil.ts';

export type Tone = '' | 'ok' | 'warn' | 'bad';
/** Gap to the mean of the cluster from which the balance tile is warn, then bad (0.5 = 50 % above or below). */
export const BALANCE_WARN = 0.5;
export const BALANCE_BAD = 1;

export interface BrokerBandInput {
  id: number;
  fil: BrokerFil | null;
  resources: BrokerResources | null;
  disk: BrokerDisk | null;
  /** The broker of the moment (`MapBroker`); `stopped` = absent from the cluster (`lost`). */
  broker: { leaders: number; followers: number; replicas: number; out_of_isr: number; stopped: boolean; /** The disk of the moment, in bytes, as the detail of the broker sums it: read when the series has no point yet. */ disk_total?: number | null; disk_usable?: number | null };
  machine: string | null;
  /** Means of the moment of the cluster (`health.mean`); null when not known. */
  means: { leaders: number | null; written: number | null; read: number | null };
  /** Grids `broker_leaders` and `broker_out_of_isr` (key `<id>`). */
  leadersGrid: Grid | null;
  outOfIsrGrid: Grid | null;
  /** Brokers of the cluster. */
  brokers: number;
}

export interface LoadTile { key: 'load'; state: 'ok' | 'no_agent'; tone: Tone; cpu: number | null; ram: number | null; machine: string | null; leaders: number; replicas: number; spark: Cells | null }
export interface FlowTile { key: 'flow'; tone: Tone; written: number | null; read: number | null; measured: boolean; readState: 'ok' | 'unmeasured'; spark: Cells | null }
export interface LagTile { key: 'lag'; state: 'ok' | 'no_history'; tone: Tone; outOfIsr: number; replicas: number; stopped: boolean; windowMax: number | null; spark: Cells | null }
export interface SizeTile {
  key: 'size'; tone: Tone;
  usedNow: number | null; total: number | null; ratioNow: number | null;
  projection: BrokerDisk['projection']; projectionState: BrokerDisk['projectionState'] | 'no_disk';
  spark: Cells | null;
}
export type BalanceWhat = 'leaders' | 'written' | 'read';
export interface BalanceTile {
  key: 'balance'; state: 'ok' | 'alone' | 'no_mean'; tone: Tone;
  /** Signed gap to the mean ((value - mean) / mean); null = set aside (no value, mean absent or 0). */
  gaps: Record<BalanceWhat, number | null>;
  worst: { what: BalanceWhat; ratio: number } | null;
  spark: Cells | null;
}
export interface BrokerBand { load: LoadTile; flow: FlowTile; lag: LagTile; size: SizeTile; balance: BalanceTile }

const fin = (v: number | null | undefined): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null);
const rowCells = (g: Grid | null, key: string): Cells | null => {
  const r = g?.rows.find((x) => x.key === key);
  return r && r.cells.length ? r.cells : null;
};
const maxOf = (c: Cells | null): number | null => {
  const known = (c ?? []).filter((v): v is number => v !== null && Number.isFinite(v));
  return known.length ? Math.max(...known) : null;
};

function loadTile(i: BrokerBandInput): LoadTile {
  const base = { key: 'load' as const, leaders: i.broker.leaders, replicas: i.broker.replicas, machine: i.machine };
  const cpu = i.resources?.rows.find((r) => r.id === 'cpu');
  const ram = i.resources?.rows.find((r) => r.id === 'ram');
  if (i.resources?.state !== 'ok' || !cpu || !ram || (cpu.now === null && ram.now === null))
    return { ...base, state: 'no_agent', tone: '', cpu: null, ram: null, spark: rowCells(i.leadersGrid, `${i.id}`) };
  // Tone from the rows' own level (value / bad threshold): at or above 1 is bad, from the warn threshold of the row (`warnLevel`, the
  // one of the health pane) warn.
  const toneOf = (r: typeof cpu): Tone => { const v = lastOf(r.tone) ?? 0; return v >= 1 ? 'bad' : r.warnLevel !== null && v >= r.warnLevel ? 'warn' : 'ok'; };
  const tones = [toneOf(cpu), toneOf(ram)];
  return { ...base, state: 'ok', tone: tones.includes('bad') ? 'bad' : tones.includes('warn') ? 'warn' : 'ok', cpu: cpu.now, ram: ram.now, spark: cpu.cells };
}

function lagTile(i: BrokerBandInput): LagTile {
  const spark = rowCells(i.outOfIsrGrid, `${i.id}`);
  const windowMax = maxOf(spark);
  const now = i.broker.out_of_isr;
  // The tone of the figure it holds (`broker-out-of-isr`, warn from one replica out of the ISR), now or in the window.
  const tone: Tone = now > 0 || (windowMax !== null && windowMax > 0) ? 'warn' : '';
  return { key: 'lag', state: windowMax === null ? 'no_history' : 'ok', tone, outOfIsr: now, replicas: i.broker.replicas, stopped: i.broker.stopped, windowMax, spark };
}

function sizeTile(d: BrokerDisk | null, now: { total: number | null; usable: number | null }): SizeTile {
  // The series has no point yet (a cluster just read): the level of the moment is the one of the detail of the broker, without a curve.
  if (d && d.usedNow === null && now.total !== null && now.total > 0 && now.usable !== null && now.usable >= 0) {
    const used = Math.max(0, now.total - now.usable);
    d = { ...d, usedNow: used, total: d.total ?? now.total, ratioNow: used / (d.total ?? now.total) };
  }
  if (!d) {
    // No model of the disk at all (its series is being read, or could not be): the level of the moment of the detail, alone.
    if (now.total !== null && now.total > 0 && now.usable !== null && now.usable >= 0) {
      const used = Math.max(0, now.total - now.usable);
      return { key: 'size', tone: '', usedNow: used, total: now.total, ratioNow: used / now.total, projection: null, projectionState: 'no_disk', spark: null };
    }
    return { key: 'size', tone: '', usedNow: null, total: null, ratioNow: null, projection: null, projectionState: 'no_disk', spark: null };
  }
  const over = diskOver(d);
  const soon = d.projection?.daysLeft != null && d.projection.daysLeft < 7;
  return { key: 'size', tone: over ? 'bad' : soon ? 'warn' : '', usedNow: d.usedNow, total: d.total, ratioNow: d.ratioNow, projection: d.projection, projectionState: d.projectionState, spark: d.cells.length ? d.cells : null };
}

const gap = (v: number | null, mean: number | null): number | null => (v !== null && mean !== null && mean > 0 ? (v - mean) / mean : null);

function balanceTile(i: BrokerBandInput): BalanceTile {
  const fil = i.fil;
  const spark = fil ? fil.written.map((v, c) => { const m = fil.mean.written[c]; return v !== null && m != null && m > 0 ? v / m : null; }) : null;
  const gaps: BalanceTile['gaps'] = {
    leaders: gap(i.broker.leaders, i.means.leaders),
    written: gap(fil?.writtenNow ?? null, i.means.written),
    read: fil?.readState === 'unmeasured' ? null : gap(fil?.readNow ?? null, i.means.read),
  };
  if (i.brokers <= 1) return { key: 'balance', state: 'alone', tone: '', gaps: { leaders: null, written: null, read: null }, worst: null, spark };
  let worst: BalanceTile['worst'] = null;
  for (const what of ['leaders', 'written', 'read'] as const) {
    const r = gaps[what];
    if (r !== null && (worst === null || Math.abs(r) > Math.abs(worst.ratio))) worst = { what, ratio: r };
  }
  const a = worst ? Math.abs(worst.ratio) : 0;
  return { key: 'balance', state: worst ? 'ok' : 'no_mean', tone: !worst ? '' : a > BALANCE_BAD ? 'bad' : a > BALANCE_WARN ? 'warn' : 'ok', gaps, worst, spark };
}

export function brokerBand(i: BrokerBandInput): BrokerBand {
  const f = i.fil;
  // A stopped broker has no flow of the moment: a dash, never a zero (as its thread says since 0.41).
  const now = (v: number | null | undefined) => (i.broker.stopped ? null : fin(v));
  return {
    load: loadTile(i),
    flow: { key: 'flow', tone: '', written: now(f?.writtenNow), read: now(f?.readNow), measured: f?.measured ?? false, readState: f?.readState ?? 'unmeasured', spark: f ? f.written : null },
    lag: lagTile(i),
    size: sizeTile(i.disk, { total: fin(i.broker.disk_total), usable: fin(i.broker.disk_usable) }),
    balance: balanceTile(i),
  };
}
