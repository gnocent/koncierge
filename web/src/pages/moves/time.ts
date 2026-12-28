// The copy of a job in time: one layer for each broker that receives (a machine beyond ten, a rack beyond forty with the machine that
// holds apart), stacked, what is estimated after the last reading, and the pauses. Pure: no Svelte, no DOM, no clock. The speeds and the
// ends are those the server says; what it does not say is not projected.
import type { MoveJob, MoveProgress, MoveReceiver } from '../../lib/api/actions';
import { cancelledAt, plannedOf, type Model } from './model.ts';

export const BY_MACHINE = 10;
export const BY_RACK = 40;

export type Unit = 'broker' | 'machine' | 'rack' | 'total';
/** Why nothing is drawn after the last reading; null when the estimate is drawn. */
export type Why = 'over' | 'cancelling' | 'paused' | 'stalled' | 'interrupted' | 'silent' | 'muted' | 'measuring' | 'partial';

export interface Layer {
  key: string;
  unit: Unit;
  /** The broker number, the machine or the rack; for a rack the machine set apart is left out. */
  name: string;
  /** The rack, but the slow machine, which is apart. */
  others: boolean;
  rack: string;
  brokers: number[];
  /** Bytes of this layer at each date of `Picture.past`, then of `Picture.next`. */
  past: number[];
  next: number[];
  copied: number;
  total: number;
  done: boolean;
  /** Some of its partitions failed, or were cancelled: it is not said done. */
  failed: boolean;
  cancelled: boolean;
  /** A partition arriving on it is not read: `copied` is a minimum. */
  atLeast: boolean;
  /** When it was done, or when it should be (both as served); null: not said. */
  end: number | null;
}

export interface Picture {
  from: number;
  /** The last reading. */
  now: number;
  to: number;
  past: number[];
  next: number[];
  layers: Layer[];
  unit: Unit;
  /** The bytes to copy: the height of the drawing. */
  total: number;
  copied: number;
  /** The end of the job as served, with its range. */
  end: number | null;
  range: { low: number; high: number } | null;
  /** When it would end were every broker at the throttle; only when that is before the estimate. */
  full: number | null;
  why: Why | null;
  /** What arrived is not all read: `copied` is a minimum. */
  atLeast: boolean;
  /** The receivers set aside by the collection, and the last reading of the sizes. */
  muted: number[];
  sizesAt: number | null;
  /** The job kept no line by broker: the only layer is the total. */
  noSeries: boolean;
}

const busy = (r: MoveReceiver) => r.moving + r.pending > 0;
const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);

function groups(receivers: MoveReceiver[], slow: string | undefined): { unit: Unit; list: { key: string; name: string; others: boolean; members: MoveReceiver[] }[] } {
  const unit: Unit = receivers.length > BY_RACK ? 'rack' : receivers.length > BY_MACHINE ? 'machine' : 'broker';
  const by = new Map<string, { key: string; name: string; others: boolean; members: MoveReceiver[] }>();
  const held = unit === 'rack' ? receivers.find((r) => r.host === slow)?.rack : undefined;
  for (const r of receivers) {
    const apart = unit === 'rack' && r.host === slow;
    const key = unit === 'broker' ? `broker:${r.broker}` : unit === 'machine' || apart ? `machine:${r.host}` : `rack:${r.rack}`;
    let g = by.get(key);
    if (!g) by.set(key, (g = { key, name: unit === 'broker' ? String(r.broker) : unit === 'machine' || apart ? r.host : r.rack, others: unit === 'rack' && !apart && r.rack === held, members: [] }));
    g.members.push(r);
  }
  return { unit, list: [...by.values()] };
}

export function pictureOf(job: Pick<MoveJob, 'state' | 'created' | 'rate' | 'bytes'>, progress: MoveProgress, silent: boolean): Picture | null {
  const { samples, series, eta } = progress;
  if (!progress.bytes_known || !samples.length) return null;
  const receivers = progress.receivers ?? [];
  const noSeries = !series || !series.at.length || !receivers.some((r) => series.brokers[r.broker]);
  const at = noSeries ? samples.map((s) => s.at) : series.at;
  const from = Math.min(job.created, at[0]);
  const past = [from, ...at];
  const now = past[past.length - 1];
  const over = job.state === 'done' || job.state === 'cancelled';
  const last = samples[samples.length - 1];
  const pending = receivers.filter(busy);
  const muted = eta?.state === 'partial' ? (eta.muted ?? []) : [];
  // In the order of the sentence at the head of the screen.
  const why: Why | null = over
    ? 'over'
    : silent
      ? 'silent'
      : job.state === 'paused'
        ? 'paused'
        : job.state === 'cancelling'
          ? 'cancelling'
          : eta?.state === 'paused' || eta?.state === 'interrupted' || eta?.state === 'stalled'
            ? eta.state
            : muted.length
              ? 'muted'
              : !eta?.end_ms
                ? eta?.state === 'partial' ? 'partial' : 'measuring'
                : !noSeries && pending.some((r) => !r.end_ms)
                  ? 'partial'
                  : null;
  // Once a job is over, `to_copy` has lost the cancelled and the failed.
  const planned = plannedOf({ total: progress.to_copy } as Model, job)!;
  const unread = !!progress.copied_at_least || receivers.some((r) => r.copied_at_least);
  const end = why ? null : eta!.end_ms!;
  const range = end !== null && eta!.end_low_ms && eta!.end_high_ms && eta!.end_low_ms !== eta!.end_high_ms ? { low: eta!.end_low_ms, high: eta!.end_high_ms } : null;
  const full0 = end !== null && job.rate > 0 && last.receivers > 0 ? now + (Math.max(0, progress.to_copy - last.copied) / (last.receivers * job.rate)) * 1000 : null;
  const full = full0 !== null && full0 < end! ? full0 : null;

  const made = noSeries
    ? { unit: 'total' as Unit, list: [{ key: 'total', name: '', others: false, members: [] as MoveReceiver[] }] }
    : groups(receivers, progress.slow_host?.host);
  const ends = end === null ? [] : [...new Set([...pending.flatMap((r) => (r.end_ms ? [r.end_ms] : [])), end])].filter((t) => t > now).sort((a, b) => a - b);
  const next = ends.length ? [now, ...ends] : [];
  const ofBroker = (id: number) => [0, ...(series!.brokers[id] ?? at.map(() => 0))];
  // From the last reading to its own end, at its own pace; flat afterwards.
  const ahead = (r: MoveReceiver, was: number) => next.map((t) => (!busy(r) || !r.end_ms || r.end_ms <= now ? was : was + Math.max(0, r.total_bytes - was) * Math.min(1, (t - now) / (r.end_ms - now))));

  const layers = made.list.map((g): Layer => {
    if (made.unit === 'total') {
      const copied = last.copied;
      const line = [0, ...samples.map((s) => s.copied)];
      return { key: g.key, unit: 'total', name: '', others: false, rack: '', brokers: [], past: line, next: next.map((t) => (end! <= now ? copied : copied + Math.max(0, progress.to_copy - copied) * Math.min(1, (t - now) / (end! - now)))), copied, total: planned, done: over, failed: false, cancelled: false, atLeast: unread, end };
    }
    const lines = g.members.map((r) => ofBroker(r.broker));
    const line = past.map((_, i) => sum(lines, (l) => l[i] ?? 0));
    const aheads = g.members.map((r, k) => ahead(r, lines[k][lines[k].length - 1]));
    const done = !g.members.some(busy);
    const copied = line[line.length - 1];
    const known = g.members.filter(busy).map((r) => r.end_ms);
    return {
      key: g.key,
      unit: g.key.startsWith('machine:') ? 'machine' : made.unit,
      name: g.name,
      others: g.others,
      rack: g.members[0].rack,
      brokers: g.members.map((r) => r.broker),
      past: line,
      next: next.map((_, i) => sum(aheads, (a) => a[i])),
      copied,
      total: sum(g.members, (r) => r.total_bytes),
      done,
      failed: g.members.some((r) => r.failed > 0),
      cancelled: g.members.some((r) => cancelledAt(job, r)),
      atLeast: g.members.some((r) => r.copied_at_least),
      end: done
        ? g.members.every((r) => r.ended_ms) ? Math.max(...g.members.map((r) => r.ended_ms!)) : null
        : why || known.some((e) => !e) ? null : Math.max(...(known as number[])),
    };
  });
  // The one that ends last is at the bottom, as drawn: the ones done early make the top.
  layers.sort((a, b) => Number(a.done) - Number(b.done) || (b.end ?? 0) - (a.end ?? 0) || (a.done && b.done ? (b.end ?? 0) - (a.end ?? 0) : 0));
  const right = Math.max(now, end ?? 0, range?.high ?? 0);
  return { from, now, to: right + (right - from || 1) * 0.06, past, next, layers, unit: made.unit, total: Math.max(1, planned), copied: progress.copied, end, range, full, why, atLeast: unread, muted, sizesAt: eta?.sizes_at ?? null, noSeries };
}

/** What each layer holds at `t`, read off the lines as drawn; null outside them. */
export function atTime(p: Picture, t: number): { values: number[]; estimated: boolean } | null {
  const estimated = t > p.now;
  const times = estimated ? p.next : p.past;
  if (!times.length || t < p.from || t > p.to) return null;
  const i = times.findIndex((at) => at >= t);
  const values = p.layers.map((l) => {
    const line = estimated ? l.next : l.past;
    if (i < 0) return line[line.length - 1];
    if (i === 0) return line[0];
    return line[i - 1] + ((line[i] - line[i - 1]) * (t - times[i - 1])) / (times[i] - times[i - 1] || 1);
  });
  return { values, estimated };
}

/** A figure of the bubble: estimated after the last reading; before it, a layer not all read is a minimum. */
export const marked = (figure: string, atLeast: boolean, estimated: boolean): string => `${estimated ? '≈ ' : atLeast ? '≥ ' : ''}${figure}`;

/** The heights of the labels at the right: by the middle of their layer, never one on the other, inside [top, bottom]. */
export function spread(wanted: number[], top: number, bottom: number, high: number): number[] {
  const order = wanted.map((_, i) => i).sort((a, b) => wanted[a] - wanted[b]);
  const step = Math.min(high, (bottom - top) / Math.max(1, wanted.length - 1));
  const out = [...wanted];
  let low = top - step;
  for (const i of order) low = out[i] = Math.max(wanted[i], low + step);
  let cap = bottom;
  for (const i of [...order].reverse()) (out[i] = Math.min(out[i], cap)), (cap = out[i] - step);
  return out;
}
