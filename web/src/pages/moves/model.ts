// What the Reassignments screen draws of one job: its partitions, the brokers that give and receive, their queues and, in a crowd, their
// machines. Pure: no Svelte, no DOM, no clock. No threshold on a measure: the pace and the ends are read from the server. A figure that is
// not measured is null, never 0; an end that is only a bound says `atLeast`.
import type { MoveETA, MoveGiver, MoveItemState, MoveJob, MoveProgress, MoveReceiver, MoveRow, MoveSample } from '../../lib/api/actions';

/** The drawing changes form beyond these counts: machines for the givers, receivers folded by machine. */
export const CROWD_GIVERS = 24;
export const FOLD_PER_RACK = 6;
/** The giver of a copy that no replica leaves for: the factor was raised. */
export const NEW_COPY = -1;

export interface End { ms: number | null; atLeast: boolean }

/** A partition as one of its receivers gets it: its part of the bytes. */
export interface Part { topic: string; partition: number; from: number; bytes: number; /** null: not read. */ copied: number | null; state: MoveItemState; error?: string }
export type Queue = Record<'done' | 'moving' | 'failed' | 'pending', Part[]>;
/** `blind`: a partition on its way to it is not read, so neither what is copied nor what is left is a total. */
export interface Receiver extends MoveReceiver { left: number; blind: boolean; queue: Queue }
/** A ribbon: what goes from one broker to another, the failed and the cancelled left out. */
export interface Pair { from: number; to: number; partitions: number; total: number; /** null: not all of what is on its way is read or listed. */ copied: number | null; /** `partitions` counts the listed ones only. */ atLeast?: boolean }

export interface Model {
  receivers: Receiver[];
  givers: MoveGiver[];
  pairs: Pair[];
  racks: string[];
  counts: Record<MoveItemState, number>;
  partitions: number;
  /** Those the server gave a row for: fewer than `partitions` when its list is cut. */
  drawn: number;
  /** Some partition gets a copy that leaves no broker. */
  newCopies: boolean;
  /** Replicas that leave with none arriving in their place. */
  dropped: number;
  /** null: the sizes of the replicas are not read. */
  total: number | null;
  copied: number | null;
  left: number | null;
  share: number | null;
  /** Bytes per second in all; null while it is not measured. */
  rate: number | null;
  busy: Receiver[];
  /** The busy receiver that ends last, among those that have an end. */
  last: Receiver | null;
  end: End;
}

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const byPlace = (a: { rack: string; broker: number }, b: { rack: string; broker: number }) => a.rack.localeCompare(b.rack) || a.broker - b.broker;
export const busyOf = (r: MoveReceiver) => r.moving + r.pending > 0;

/** The rows of a job are cut at a limit: fewer copies are listed than the server counts on their way. */
export const listedShort = (r: Receiver) => r.queue.moving.length < r.moving;

export function rateOf(eta: MoveETA | undefined): number | null {
  return eta && (eta.state === 'running' || eta.state === 'partial') && eta.rate > 0 ? eta.rate : null;
}

/** The end of the job: the one the server gives, the same everywhere. */
export const jobEnd = (eta: MoveETA | undefined): End => ({ ms: eta?.end_ms ?? null, atLeast: !!eta?.end_ms && !!eta.at_least });

/** The end of several receivers: the latest of those known; a bound only when one with something left has none. */
export function endOf(list: MoveReceiver[]): End {
  const left = list.filter(busyOf);
  const known = left.flatMap((r) => (r.end_ms ? [r.end_ms] : []));
  return { ms: known.length ? Math.max(...known) : null, atLeast: known.length > 0 && known.length < left.length };
}

/** The speed of several receivers together; null as soon as one with something left has none measured. */
export function speedOf(list: MoveReceiver[]): number | null {
  const left = list.filter(busyOf);
  return left.length && left.every((r) => r.rate !== undefined) ? sum(left, (r) => r.rate!) : null;
}

const isOver = (job: Pick<MoveJob, 'state'>) => job.state === 'done' || job.state === 'cancelled';

/** What was to be copied in all: once a job is over, `total` has lost the cancelled and the failed. */
export function plannedOf(model: Model, job: Pick<MoveJob, 'state' | 'bytes'>): number | null {
  if (model.total === null || !isOver(job)) return model.total;
  return model.total + (job.bytes?.failed ?? 0) + (job.bytes?.cancelled ?? 0);
}

/** A receiver of a job that is over, some of whose partitions neither arrived nor failed. */
export const cancelledAt = (job: Pick<MoveJob, 'state'>, r: MoveReceiver) => isOver(job) && r.done + r.failed < r.partitions;

/** How the line of one or several receivers ends, from the counts of the server: the listed rows may be cut. */
export function takerEnd(job: Pick<MoveJob, 'state'>, list: MoveReceiver[]): 'busy' | 'short' | 'cancelled' | 'done' {
  if (!isOver(job) && list.some(busyOf)) return 'busy';
  // As the drawing and the time view: a lost broker, else what was cancelled; the failed ones are counted apart.
  if (list.some((r) => r.lost)) return 'short';
  if (list.some((r) => cancelledAt(job, r))) return 'cancelled';
  return list.some((r) => r.failed) ? 'short' : 'done';
}

/** What a machine receives in all. */
export const machineRate = (model: Pick<Model, 'receivers'>, host: string) => speedOf(model.receivers.filter((r) => r.host === host));

/** The counts of the job are exact, the rows are cut at a limit. A job of elections counts the done ones apart. */
export function modelOf(rows: MoveRow[], progress: MoveProgress | undefined, job?: MoveJob): Model {
  const counts: Record<MoveItemState, number> = { pending: 0, moving: 0, done: 0, failed: 0, cancelled: 0 };
  const queues = new Map<number, Queue>();
  const pairs = new Map<string, Pair>();
  let dropped = 0;
  let newCopies = false;
  let unread = false;
  const blind = new Set<string>();
  for (const row of rows) {
    counts[row.state]++;
    const arriving = row.after.filter((id) => !row.before.includes(id));
    const leaving = row.before.filter((id) => !row.after.includes(id));
    dropped += Math.max(0, leaving.length - arriving.length);
    if (row.state === 'cancelled') continue;
    arriving.forEach((to, i) => {
      const from = leaving[i] ?? NEW_COPY;
      const bytes = row.bytes / arriving.length;
      const read = row.state !== 'moving' || row.copied !== undefined;
      const copied = row.state === 'done' ? bytes : row.state !== 'moving' ? 0 : read ? Math.min(bytes, row.copied! / arriving.length) : null;
      unread ||= !read;
      let queue = queues.get(to);
      if (!queue) queues.set(to, (queue = { done: [], moving: [], failed: [], pending: [] }));
      queue[row.state as keyof Queue].push({ topic: row.t, partition: row.p, from, bytes, copied, state: row.state, error: row.error });
      if (row.state === 'failed') return;
      newCopies ||= from === NEW_COPY;
      const key = `${from}>${to}`;
      const pair = pairs.get(key) ?? { from, to, partitions: 0, total: 0, copied: 0 };
      pair.partitions++;
      pair.total += bytes;
      pair.copied! += copied ?? 0;
      if (!read) blind.add(key);
      pairs.set(key, pair);
    });
  }
  for (const q of queues.values()) q.moving.sort((a, b) => (b.copied ?? 0) / (b.bytes || 1) - (a.copied ?? 0) / (a.bytes || 1));

  const receivers: Receiver[] = [...(progress?.receivers ?? [])].sort(byPlace).map((r) => ({
    ...r,
    left: Math.max(0, r.total_bytes - r.copied_bytes),
    blind: !!r.copied_at_least || !!queues.get(r.broker)?.moving.some((p) => p.copied === null),
    queue: queues.get(r.broker) ?? { done: [], moving: [], failed: [], pending: [] },
  }));
  const givers = [...(progress?.givers ?? [])].sort(byPlace);
  const known = !!progress?.bytes_known;
  const total = known ? progress.to_copy : null;
  const copied = known && !unread && !progress.copied_at_least && !receivers.some((r) => r.blind) ? progress.copied : null;
  const busy = receivers.filter(busyOf);
  const exact = job?.counts;
  if (exact) Object.assign(counts, { pending: 0, moving: 0, done: 0, failed: 0, cancelled: 0 }, exact);
  if (exact && job.kind === 'placement.leaders') counts.done += job.elections?.done ?? 0;
  const partitions = exact ? Object.values(counts).reduce((a, v) => a + v, 0) : rows.length;
  // A cut list gives no total of a ribbon; neither does a ribbon whose partitions are not all read.
  const cut = rows.length < partitions;
  const unreadTo = new Set(receivers.filter((r) => r.copied_at_least).map((r) => r.broker));
  for (const [key, p] of pairs) {
    if (cut) p.atLeast = true;
    if (cut || blind.has(key) || unreadTo.has(p.to)) p.copied = null;
  }
  return {
    receivers,
    givers,
    pairs: [...pairs.values()],
    racks: [...new Set([...receivers, ...givers].map((b) => b.rack))].sort(),
    counts,
    partitions,
    drawn: rows.length,
    newCopies,
    dropped,
    total,
    copied,
    left: total === null || copied === null ? null : Math.max(0, total - copied),
    share: total && copied !== null ? copied / total : null,
    rate: rateOf(progress?.eta),
    busy,
    last: busy.filter((r) => r.end_ms).sort((a, b) => b.end_ms! - a.end_ms!)[0] ?? null,
    end: jobEnd(progress?.eta),
  };
}

export interface GiverMachine { host: string; rack: string; brokers: number[]; parts: Part[]; total: number; copied: number }
export interface TakerMachine extends GiverMachine { rate: number | null; end: End; fresh: boolean; lost: boolean }
export interface Crowd {
  givers: GiverMachine[];
  /** Null: few enough in every rack to draw each broker. */
  takers: TakerMachine[] | null;
}

/** What a receiver gets, in the order it is copied, as the pieces of its line. */
export interface Chip { kind: keyof Queue; parts: Part[]; weight: number; /** The width under which it says nothing. */ min: number }
const CHIP_MIN = { done: 20, moving: 33, failed: 33, pending: 24 };
export const CHIP_GAP = 3;
export const chipWidth = (c: Chip, k: number) => Math.max(c.min, c.weight * k - CHIP_GAP);

/** One piece for what arrived and one for what is to come; one for each partition on its way or failed, unless they cannot all be that
 * narrow. Without the sizes the partitions give the widths. */
export function chipsOf(q: Queue, known: boolean, width: number): Chip[] {
  const chip = (kind: keyof Queue, parts: Part[]): Chip => ({ kind, parts, weight: known ? sum(parts, (p) => p.bytes) : parts.length, min: CHIP_MIN[kind] });
  const lay = (folded: boolean) =>
    (['done', 'moving', 'failed', 'pending'] as const).flatMap((kind) => {
      if (!q[kind].length) return [];
      return !folded && (kind === 'moving' || kind === 'failed') ? q[kind].map((p) => chip(kind, [p])) : [chip(kind, q[kind])];
    });
  const apart = lay(false);
  return sum(apart, (c) => c.min + CHIP_GAP) <= width ? apart : lay(true);
}

/** Pixels for one unit of weight, the same for every receiver: the longest line fills the width. */
export function queueScale(lines: Chip[][], width: number): number {
  const scales = lines.filter((l) => l.some((c) => c.weight > 0)).map((l) => {
    let [lo, hi] = [0, (width + l.length * CHIP_GAP) / sum(l, (c) => c.weight)];
    for (let n = 0; n < 30; n++) {
      const k = (lo + hi) / 2;
      if (sum(l, (c) => chipWidth(c, k) + CHIP_GAP) > width) hi = k;
      else lo = k;
    }
    return lo;
  });
  return scales.length ? Math.min(...scales) : 0;
}

const partsOf = (q: Queue) => [...q.done, ...q.moving, ...q.failed, ...q.pending];

function machines<B extends { host: string; rack: string; broker: number }>(list: B[], parts: (b: B) => Part[]): { members: B[]; machine: GiverMachine }[] {
  const by = new Map<string, B[]>();
  for (const b of list) by.set(b.host, [...(by.get(b.host) ?? []), b]);
  return [...by].map(([host, members]) => {
    const all = members.flatMap(parts);
    const live = all.filter((p) => p.state !== 'failed');
    return { members, machine: { host, rack: members[0].rack, brokers: members.map((b) => b.broker), parts: all, total: sum(live, (p) => p.bytes), copied: sum(live, (p) => p.copied ?? 0) } };
  });
}

/** Null while the givers are few enough to be drawn one by one. */
export function crowdOf(model: Model): Crowd | null {
  if (model.givers.length <= CROWD_GIVERS) return null;
  const all = model.receivers.flatMap((r) => partsOf(r.queue));
  const given = new Map<number, Part[]>();
  for (const p of all) given.set(p.from, [...(given.get(p.from) ?? []), p]);
  const fold = model.racks.some((rack) => model.receivers.filter((r) => r.rack === rack).length > FOLD_PER_RACK);
  return {
    givers: machines(model.givers, (g) => given.get(g.broker) ?? []).map((m) => m.machine),
    takers: fold ? machines(model.receivers, (r) => partsOf(r.queue)).map(({ members, machine }) => ({ ...machine, rate: speedOf(members), end: endOf(members), fresh: members.every((r) => r.fresh), lost: members.some((r) => r.lost) })) : null,
  };
}

/** The squares of one line, in the order of its states: what a square stands for is rounded up, so a state never disappears. */
export const SQUARE_STATES = ['done', 'moving', 'failed', 'pending'] as const;
export function squareRuns(parts: Part[], per: number): { state: (typeof SQUARE_STATES)[number]; from: number; n: number }[] {
  let from = 0;
  return SQUARE_STATES.flatMap((state) => {
    const n = Math.ceil(parts.filter((p) => p.state === state).length / per);
    if (!n) return [];
    from += n;
    return [{ state, from: from - n, n }];
  });
}

/** How many partitions a square stands for, so that the longest line holds in `cells`. */
export function squarePer(lines: Part[][], cells: number): number {
  const most = Math.max(0, ...lines.map((l) => l.length));
  let per = Math.max(1, Math.ceil(most / Math.max(1, cells)));
  while (per < most && lines.some((l) => squareRuns(l, per).reduce((n, r) => n + r.n, 0) > cells)) per++;
  return per;
}

const HOUR = 3_600_000;

/** The speed over the last hour of readings, or since the first one; null when what is copied is not a total. */
export function hourRate(p: MoveProgress): { rate: number; span: number } | null {
  const last = p.samples[p.samples.length - 1];
  if (!last || !p.bytes_known || p.copied_at_least) return null;
  // The captures go on while the sizes are not read: the last readings are not of now.
  if (p.eta?.state === 'interrupted' || p.eta?.state === 'partial') return null;
  const ref = [...p.samples].reverse().find((s) => s.at <= last.at - HOUR) ?? p.samples[0];
  const span = last.at - ref.at;
  if (span <= 0 || last.muted || ref.muted) return null;
  return { rate: Math.max(0, last.copied - ref.copied) / (span / 1000), span };
}

/** The bytes copied since the launch, in `n` slices of the same length (`from` and `step` in seconds, the shape of a micro-curve). */
export function curveCells(samples: MoveSample[], created: number, n = 48): { cells: (number | null)[]; from: number; step: number } | null {
  if (samples.length < 2) return null;
  const from = Math.min(created, samples[0].at);
  const step = (samples[samples.length - 1].at - from) / n;
  if (step <= 0) return null;
  const cells = Array.from({ length: n }, (_, i) => [...samples].reverse().find((s) => s.at <= from + (i + 1) * step + 1)?.copied ?? null);
  return { cells, from: from / 1000, step: step / 1000 };
}

/** How long the job will have lasted at this speed, against what the launch estimated; null without both. */
export function goingFor(job: Pick<MoveJob, 'created' | 'estimate_low_s' | 'estimate_high_s'>, end: number | undefined): { ms: number; late: boolean } | null {
  if (!end || !job.estimate_low_s) return null;
  const ms = end - job.created;
  return { ms, late: ms > (job.estimate_high_s || job.estimate_low_s) * 1000 };
}

/** One broker of a job. null: not read, or not a side of it. `receive`, `send` and the places are absent for a job that asks nothing more. */
export interface BrokerRow { broker: number; rack: string; partitions: number | null; done: number | null; total: number | null; copied: number | null; atLeast: boolean; receive?: number | null; send?: number | null; sendAtLeast?: true; receiving?: number; giving?: number }

export function brokerRows(p: MoveProgress): BrokerRow[] {
  const receivers = new Map((p.receivers ?? []).map((r) => [r.broker, r]));
  const givers = new Map((p.givers ?? []).map((g) => [g.broker, g]));
  const loads = p.brokers ? new Map(p.brokers.map((l) => [l.broker, l])) : undefined;
  const ids = [...new Set([...receivers.keys(), ...givers.keys(), ...(loads?.keys() ?? [])])].sort((a, b) => a - b);
  return ids.map((broker) => {
    const r = receivers.get(broker);
    const l = loads?.get(broker);
    return {
      broker,
      rack: r?.rack ?? givers.get(broker)?.rack ?? '',
      partitions: r?.partitions ?? null,
      done: r?.done ?? null,
      total: r && p.bytes_known ? r.total_bytes : null,
      copied: r && p.bytes_known ? r.copied_bytes : null,
      atLeast: !!r?.copied_at_least,
      // Absent from a list that is said: the broker has nothing left.
      ...(loads ? { receive: p.bytes_known && !r?.copied_at_least ? (l?.receive_bytes ?? 0) : null, send: p.bytes_known ? (p.send_unknown_bytes ? l?.send_bytes || null : (l?.send_bytes ?? 0)) : null, ...(p.send_unknown_bytes ? { sendAtLeast: true as const } : {}), receiving: l?.receiving ?? 0, giving: l?.giving ?? 0 } : {}),
    };
  });
}
