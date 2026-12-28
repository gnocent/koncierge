// What the follow-up of a job of moves says of its speed and its end: pure functions of the figures the server gives
// (the progress of the job, its readings, its estimate), so that the band, the curve and the home line say the same.
import { aroundClock, timeOfDay } from './format';
import { t, tn } from './i18n';
import type { MoveBrokerLoad, MoveItem, MoveJob, MovePause, MoveSample, MoveScope, PausedPartition } from './api';

/** An estimate is always said as one: this is the word of the pastille. */
export const ESTIMATE_WORD = 'move.band.estimate';

/** The hour a job should end at, « vers 04:33 », from the estimate that carries it; undefined when none is said. */
export const endClock = (eta: { end_ms?: number } | undefined): string | undefined => (eta?.end_ms ? aroundClock(eta.end_ms) : undefined);

/** The range of the end, « 04:16 », « 04:59 »; undefined without one, or when it is a point. */
export function endRange(eta: { end_low_ms?: number; end_high_ms?: number } | undefined): { from: string; to: string } | undefined {
  if (!eta?.end_low_ms || !eta.end_high_ms) return undefined;
  const [from, to] = [timeOfDay(eta.end_low_ms), timeOfDay(eta.end_high_ms)];
  return from === to ? undefined : { from, to };
}

/** The end that the preview estimated, from the start of the job: its two bounds in ms, the second 0 when only a floor was said. */
export function launchEnd(job: Pick<MoveJob, 'created' | 'estimate_low_s' | 'estimate_high_s'>): { low: number; high: number } | undefined {
  if (!job.estimate_low_s) return undefined;
  return { low: job.created + job.estimate_low_s * 1000, high: job.estimate_high_s ? job.created + job.estimate_high_s * 1000 : 0 };
}

/** The speed between the last two readings, whatever the state of the job: what Kafka goes on copying during a pause. */
export function liveRate(samples: MoveSample[]): { total: number; perReceiver: number } | undefined {
  if (samples.length < 2) return undefined;
  const [a, b] = [samples[samples.length - 2], samples[samples.length - 1]];
  if (b.at <= a.at) return undefined;
  const total = Math.max(0, b.copied - a.copied) / ((b.at - a.at) / 1000);
  return { total, perReceiver: a.receivers > 0 ? total / a.receivers : total };
}

/** Since when nothing was copied: the date of the first reading of the run of readings that show the same bytes, at the end. */
export function stalledSince(samples: MoveSample[]): number | undefined {
  if (samples.length < 2) return undefined;
  let i = samples.length - 1;
  while (i > 0 && samples[i - 1].copied === samples[i].copied) i--;
  return i === samples.length - 1 ? undefined : samples[i].at;
}

/** The stretches during which a job was paused, between the readings that show it (a pause at the end is open: `to` is the last reading). */
export function pauses(samples: MoveSample[]): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  let from: number | undefined;
  for (let i = 0; i < samples.length; i++) {
    if (!samples[i].running && from === undefined) from = samples[Math.max(0, i - 1)].at;
    if (samples[i].running && from !== undefined) {
      out.push({ from, to: samples[i].at });
      from = undefined;
    }
  }
  if (from !== undefined) out.push({ from, to: samples[samples.length - 1].at });
  return out;
}

/** The share of a partition in progress already copied, in percent, bounded to 0 to 100. */
export const itemPercent = (it: Pick<MoveItem, 'bytes' | 'copied'>): number | undefined =>
  it.copied === undefined || !it.bytes ? undefined : Math.max(0, Math.min(100, Math.round((it.copied / it.bytes) * 100)));

/** The broker that every partition in progress goes to, when there is only one: what the blocked partitions have in common. */
export function commonTarget(items: MoveItem[]): number | undefined {
  let common: Set<number> | undefined;
  for (const it of items) {
    if (it.state !== 'moving') continue;
    const arriving = new Set(it.after.filter((id) => !it.before.includes(id)));
    common = common ? new Set([...common].filter((id) => arriving.has(id))) : arriving;
  }
  return common && common.size === 1 ? [...common][0] : undefined;
}

/** The part of the cluster that a rebalance covered, in words, from the request its job kept. */
export function jobScope(job: Pick<MoveJob, 'request'>): string {
  const within = job.request?.within;
  if (within?.family) return t('placement.scope.kind.family', { name: within.family });
  if (within?.team) return t('placement.scope.kind.team', { name: within.team });
  if (within?.topics?.length) return tn('placement.scope.kind.topics', within.topics.length);
  return t('move.followUp.all');
}

/** The foot of the page of a rebalance: the part it covers, how many topics that is today, what it leaves out, the brokers set aside. */
export function footScope(job: Pick<MoveJob, 'request'>, scope?: MoveScope): string {
  const within = job.request?.within;
  const parts = [jobScope(job)];
  if (scope?.gone) parts.push(t('move.foot.gone'));
  else if (scope && (within?.family || within?.team)) parts.push(tn('placement.scope.kind.topics', scope.topics));
  if (within && !within.internal) parts.push(t('move.foot.internal'));
  if (job.request?.avoid?.length) parts.push(t('move.foot.avoid', { ids: job.request.avoid.join(', ') }));
  return t('placement.scope.line', { scope: parts.join(', ') });
}

/** A long name cut in the middle, both ends kept (the whole of it goes in the bubble): payments.settlement…reconciliation-v2. */
export function middle(text: string, most = 56): string {
  if (text.length <= most) return text;
  const keep = most - 1;
  const head = Math.ceil(keep * 0.55);
  return `${text.slice(0, head)}…${text.slice(text.length - (keep - head))}`;
}

/** How many moves a broker takes at once, in each direction: 5 when the answer does not say (a job of before). */
export const perBrokerOf = (job: Pick<MoveJob, 'per_broker'>): number => job.per_broker ?? 5;

/** The longest bar of each side of the zone « Par broker »: the bars of the brokers are drawn against them. */
export function loadScale(loads: MoveBrokerLoad[]): { send: number; receive: number } {
  return { send: Math.max(0, ...loads.map((l) => l.send_bytes)), receive: Math.max(0, ...loads.map((l) => l.receive_bytes)) };
}

/** The width of a bar, in percent of the longest, 0 when there is none; a bar that exists is at least 2 so that it shows. */
export const barPercent = (value: number, longest: number): number => (value <= 0 || longest <= 0 ? 0 : Math.max(2, Math.round((value / longest) * 100)));

/** A broker that has all its places in one direction takes no new copy that way until one of its own ends. */
export const slotsFull = (used: number, per: number): boolean => used >= per;

/** How many partitions of the pause are not listed (the list keeps 50): they are counted, and the problem of the overview lists them all. */
export const pauseRest = (p: Pick<MovePause, 'total' | 'partitions'>): number => Math.max(0, (p.total ?? 0) - (p.partitions?.length ?? 0));

/** What the last capture says of a partition of a pause: back above its minimum, still under it, or gone. */
export const pausedState = (p: Pick<PausedPartition, 'known' | 'under'>): 'back' | 'still' | 'gone' => (!p.known ? 'gone' : p.under ? 'still' : 'back');

/** What holds a pause at the last observation (under_min_isr, broker_lost, health_unknown), empty when nothing does: the column
 * and the advice at the head are worded from it, not from the reason of the pause, which is the moment it began. */
export const pauseHolds = (p: Pick<MovePause, 'now'> | undefined): string => p?.now ?? '';

/** The in-sync replicas of a partition, as said: `7 9`, the ones out of the list struck by the caller. */
export const isrOf = (p: Pick<PausedPartition, 'isr'>): string => (p.isr ?? []).join(' ');
