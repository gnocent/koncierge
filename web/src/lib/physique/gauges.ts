// v34 P3a c7: the four gauges of the Santé pane of a broker, as a pure function (no clock, no format, no store, no read of its own).
// What it is given is what the page already holds; it says a level, a value, a fill (0 to 100) and the key of the label.
// The text is said by the page (`phys.gauge.*`, written at c8); a figure arrives raw, the page formats it.
import { level, type Thresholds } from '../limits';

export type GaugeId = 'disk' | 'rate' | 'sat' | 'repl';
/** `mute`: nothing is known, the reason says why; the gauge is drawn greyed with a « ? ». */
export type GaugeLevel = 'ok' | 'warn' | 'bad' | 'mute';
export type GaugeUnit = 'share' | 'bytes' | 'count';
export type MuteReason = 'noagent' | 'past' | 'unread' | 'silent' | 'nodisk';

export interface Gauge {
  id: GaugeId;
  level: GaugeLevel;
  /** The figure the gauge shows (a share from 0 to 1, bytes per second, or a count); null when mute. */
  value: number | null;
  unit: GaugeUnit;
  /** How full the dial is, 0 to 100. */
  fill: number;
  /** Key of the label under the gauge (`phys.gauge.<id>.label`). */
  label: string;
  /** Why the gauge knows nothing, when it is mute. */
  reason?: MuteReason;
}

/** What the page holds for a broker; `null` is a figure that is not known. */
export interface GaugeFacts {
  /** Share of the fullest disk, 0 to 1 (`used` of the broker view). */
  used: number | null;
  diskLimits: Thresholds;
  /** Bytes per second taken in and sent out by the broker, and the mean of the brokers online. */
  produced: number | null;
  read: number | null;
  meanProduced: number | null;
  meanRead: number | null;
  /** The hot points the health already worked out for this broker. */
  hot: string[];
  /** Share of CPU of the broker and of the memory of its machine. */
  cpu: number | null;
  ram: number | null;
  loadLimits: Thresholds;
  /** The cluster reads agents; the figures are read live; the agent of this broker is silent. */
  agents: boolean;
  live: boolean;
  silent: boolean;
  /** Bytes were read at all (`/brokers`). */
  bytesRead: boolean;
  /** Replicas of this broker out of the ISR. */
  outOfIsr: number;
}

const clamp = (n: number) => Math.max(0, Math.min(100, n));
const mute = (id: GaugeId, unit: GaugeUnit, reason: MuteReason): Gauge => ({ id, level: 'mute', value: null, unit, fill: 0, label: `phys.gauge.${id}.label`, reason });

/** Disk: the fullest log directory against the objective and the severe threshold of the cluster. */
function disk(f: GaugeFacts): Gauge {
  if (f.used === null) return mute('disk', 'share', 'nodisk');
  return { id: 'disk', level: level(f.used, f.diskLimits), value: f.used, unit: 'share', fill: clamp(f.used * 100), label: 'phys.gauge.disk.label' };
}

/** Rate: what the broker reads, against the mean of the brokers (the dial is half full at the mean); warm when the health marks it hot. */
function rate(f: GaugeFacts): Gauge {
  if (!f.live) return mute('rate', 'bytes', 'past');
  if (!f.bytesRead) return mute('rate', 'bytes', 'unread');
  if (f.read === null && f.produced === null) return mute('rate', 'bytes', f.silent ? 'silent' : 'unread');
  const value = f.read ?? f.produced!;
  const mean = f.read !== null ? f.meanRead : f.meanProduced;
  const fill = mean !== null && mean > 0 ? clamp((value / mean) * 50) : value > 0 ? 50 : 0;
  const hot = f.hot.includes('read') || f.hot.includes('produced');
  return { id: 'rate', level: hot ? 'warn' : 'ok', value, unit: 'bytes', fill, label: 'phys.gauge.rate.label' };
}

/** Saturations: the worse of the CPU of the broker and the memory of its machine; unknown, with its reason, without an agent. */
function sat(f: GaugeFacts): Gauge {
  if (!f.agents) return mute('sat', 'share', 'noagent');
  if (!f.live) return mute('sat', 'share', 'past');
  const known = [f.cpu, f.ram].filter((n): n is number => n !== null);
  if (!known.length) return mute('sat', 'share', f.silent ? 'silent' : 'unread');
  const value = Math.max(...known);
  return { id: 'sat', level: level(value, f.loadLimits), value, unit: 'share', fill: clamp(value * 100), label: 'phys.gauge.sat.label' };
}

/** Replication: replicas of the broker out of the ISR; any is a warning, the dial is full from 10. */
function repl(f: GaugeFacts): Gauge {
  const n = f.outOfIsr;
  return { id: 'repl', level: n > 0 ? 'warn' : 'ok', value: n, unit: 'count', fill: clamp(n * 10), label: 'phys.gauge.repl.label' };
}

/** The four gauges of the pane, in the order of the mock-up. */
export function brokerGauges(f: GaugeFacts): Gauge[] {
  return [disk(f), rate(f), sat(f), repl(f)];
}
