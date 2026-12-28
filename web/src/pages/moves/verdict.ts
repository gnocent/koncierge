// The answer of the Reassignments screen: the pill, the sentence, the figures at its head and « what to do », the first case that
// applies. Pure: the words are given, no Svelte, no DOM, no clock of its own. A figure that is not known is a dash with its reason, never 0;
// an end that is not known is not written, one that is only a bound says « at the earliest ».
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { MoveJob, MoveProgress } from '../../lib/api/actions';
import type { BrokerLot } from '../../lib/api/home';
import type { Outside } from '../../lib/api/outside';
import { bytes, dateTime, duration, num, sinceClock } from '../../lib/format.ts';
import type { t, tn } from '../../lib/i18n';
import { commonTarget, pauseHolds, pauses, stalledSince } from '../../lib/moves.ts';
import { endOf, speedOf, type Model } from './model.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export type Case = 'unreadable' | 'silent' | 'paused' | 'cancelling' | 'interrupted' | 'stalled' | 'failed' | 'slow' | 'capped' | 'measuring' | 'running' | 'over' | 'leaders' | 'outside' | 'throttle' | 'rest';

export interface Answer {
  kind: Case;
  pill: { niveau: Verdict['niveau']; texte: string };
  verdict: Verdict;
  items: TopItem[];
  /** null: nothing is advised. */
  advice: string | null;
}

export interface Input {
  words: Words;
  /** The job or what moves could not be read; `since` is the last reading that succeeded (ms). */
  unreadable?: { since: number | null };
  /** The date of the view (ms): an hour of another day says its day. */
  now?: number;
  /** The last reading of a cluster that no longer answers (ms). */
  silentSince?: number | null;
  job: MoveJob;
  model: Model;
  progress?: MoveProgress;
  /** A drain that is done: what the broker still holds; null while it is not read. */
  drained?: { broker: number; left: number | null };
}

const DASH = '—';
const STALE_MS = 5 * 60_000;

const REASONS = ['operator', 'restart', 'broker_lost', 'health_unknown', 'cluster_changed', 'throttle_left', 'election_refused'] as const;

function tileOf(id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, why?: string): TopItem {
  return { id, testid: `moves-${id}`, libelle, valeur: valeur ?? DASH, ...more, ...(valeur === null ? { indisponible: true, bulle: why, niveau: undefined } : {}) };
}

function answerOf(kind: Case, niveau: Verdict['niveau'], pill: string, nom: string, texte: string, items: TopItem[], advice: string | null): Answer {
  return { kind, pill: { niveau, texte: pill }, verdict: { niveau, nom, texte }, items, advice };
}

export function answer(input: Input): Answer {
  const { words: { t, tn }, job, model, progress } = input;
  const eta = progress?.eta;
  const clock = (ms: number) => sinceClock(ms, input.now ?? job.created);
  const speed = (v: number) => `${bytes(v)}/s`;
  if (input.unreadable) {
    const since = input.unreadable.since;
    return answerOf('unreadable', 'mute', t('movesp.pill.unreadable'), t('movesp.unreadable'), since ? t('movesp.since', { time: clock(since) }) : '', [], null);
  }

  // What is missing is named: the progress itself, the sizes, or else the bytes a copy under way has done.
  const noSizes = t(!progress ? 'movesp.why.noProgress' : progress.bytes_known ? 'movesp.why.copied' : 'movesp.why.noSizes');
  // A broker that does not answer leaves a partial measure: it is named, never taken for a speed of zero.
  const muted = eta?.state === 'partial' ? (eta.muted ?? []) : [];
  const mutedSaid = muted.length ? tn('movesp.partial', muted.length, { ids: muted.join(', ') }) : '';
  const share = model.share === null ? null : Math.round(100 * model.share);
  const copiedWords = share === null ? '' : t('movesp.copiedShare', { pct: share });
  const parts = tileOf('parts', t('movesp.of', { n: model.counts.done, total: model.partitions }), tn('movesp.arrived', model.partitions));
  const left = tileOf('left', model.left === null ? null : bytes(model.left), t('movesp.leftToCopy'), {}, noSizes);
  const failed = model.counts.failed;
  const bad = failed ? [tileOf('failed', String(failed), tn('movesp.failedCount', failed), { niveau: 'bad' })] : [];
  const lastHour = eta?.hour_low && eta.hour_high && speed(eta.hour_low) !== speed(eta.hour_high)
    ? t('movesp.hour', { low: speed(eta.hour_low), high: speed(eta.hour_high) }) : undefined;
  const noRate = progress && !progress.bytes_known ? noSizes
    : eta?.state === 'measuring' ? tn('movesp.why.readings', Math.min(progress!.samples.length, 3))
    : mutedSaid || t('movesp.why.rate');
  const rate = tileOf('rate', model.rate === null ? null : speed(model.rate), tn('movesp.receiving', model.busy.length), { bulle: lastHour }, noRate);
  /** The end of the job as a sentence; null without one. */
  const endSaid = model.end.ms === null ? null : t(model.end.atLeast ? 'movesp.endAtLeast' : 'movesp.end', { time: clock(model.end.ms) });
  const range = !model.end.atLeast && eta?.end_low_ms && eta.end_high_ms && clock(eta.end_low_ms) !== clock(eta.end_high_ms)
    ? t('movesp.range', { from: clock(eta.end_low_ms), to: clock(eta.end_high_ms) }) : null;
  const rough = eta?.state === 'bytes_unknown' ? t('movesp.why.rough') : undefined;
  const end = tileOf('end', model.end.ms === null ? null : clock(model.end.ms), range ?? t(model.end.atLeast ? 'movesp.atLeast' : 'movesp.estimatedEnd'), { bulle: rough }, mutedSaid || t('movesp.why.end'));
  const launched = t('movesp.launched', { time: clock(job.created) });
  const under = [copiedWords, launched].filter(Boolean).join(', ');
  const waiting = model.busy.filter((r) => r.state === 'waiting').length;

  // A job that is over says what it did, whether the cluster still answers or not.
  if (job.state === 'done' || job.state === 'cancelled') {
    const ended = job.ended ?? job.updated;
    const name = job.state === 'cancelled' ? t('movesp.cancelled', { time: clock(ended) }) : t('movesp.over', { time: clock(ended), d: duration(ended - job.created) });
    const level = failed ? 'bad' : job.state === 'done' ? 'ok' : 'note';
    const by = t('movesp.launchedBy', { date: dateTime(job.created), who: job.actor });
    // Leaders copy nothing, and the server refuses to retry them.
    if (job.kind === 'placement.leaders') {
      return answerOf('over', level, t('movesp.pill.none'), name, by,
        [tileOf('parts', parts.valeur, tn('movesp.leadersChanged', model.partitions)), ...bad],
        failed ? t('movesp.advice.leadersFailed') : t('movesp.advice.nothing'));
    }
    const done = model.copied ?? job.bytes.done ?? null;
    const mean = done !== null && ended > job.created ? done / ((ended - job.created) / 1000) : null;
    const d = input.drained;
    const emptied = !!d && !failed && d.left === 0;
    const advice = failed ? t('movesp.advice.failedOver') : d?.left ? tn('movesp.advice.left', d.left, { id: d.broker }) : t('movesp.advice.nothing');
    return answerOf('over', level, t('movesp.pill.none'), name, emptied ? t('movesp.emptied', { id: d.broker }) : by,
      [parts, tileOf('copied', done === null ? null : bytes(done), t('movesp.copied'), {}, noSizes), tileOf('rate', mean === null ? null : speed(mean), t('movesp.meanRate'), {}, t('movesp.why.rate')), ...bad],
      advice);
  }

  if (input.silentSince) {
    const since = clock(input.silentSince);
    return answerOf('silent', 'warn', t('movesp.pill.silent'), t('movesp.silent', { time: since }), share === null ? t('movesp.silentNoShare') : t('movesp.silentWhy', { pct: share }),
      [parts, left, tileOf('end', null, t('movesp.estimatedEnd'), {}, t('movesp.silent', { time: since })), ...bad],
      tn('movesp.advice.silent', model.counts.moving));
  }

  if (job.state === 'paused') {
    const [kind, detail = ''] = (job.reason ?? 'operator').split(/:(.*)/s);
    // A reason this screen does not know is said as the server wrote it.
    const known = REASONS.find((r) => r === kind);
    const reason = kind === 'under_min_isr' ? tn('move.reason.under_min_isr', Number(detail)) : known ? t(`move.reason.${known}`, { detail }) : (job.reason ?? '');
    const pause = progress?.pause;
    // Nothing holds it any more, and has not for ten minutes: the job waits for a click.
    const free = !!pause?.healthy_since;
    const settling = !!pause && !pause.now && (kind === 'broker_lost' || kind === 'under_min_isr' || kind === 'health_unknown');
    // What holds the job now comes before the reason of the pause: restarting a broker that is back would take copies away.
    const holds = pauseHolds(pause);
    const cause = holds || kind;
    const advice = free ? t('movesp.advice.resume')
      : settling ? t('movesp.advice.healthSettling')
      : cause === 'broker_lost' ? (kind === 'broker_lost' ? t('movesp.advice.brokerLost', { id: detail }) : t('movesp.advice.lostAgain'))
      : cause === 'under_min_isr' ? t('movesp.advice.underMin')
      : cause === 'health_unknown' ? t('movesp.advice.healthUnknown')
      : cause === 'cluster_changed' ? t('movesp.advice.clusterChanged')
      : t('movesp.advice.resume');
    const niveau = kind === 'operator' || kind === 'restart' ? 'warn' : 'bad';
    // `updated` moves with every setting: the pause is dated by the readings, or not at all.
    const samples = progress?.samples ?? [];
    const began = samples.at(-1)?.running === false ? pauses(samples).at(-1)!.from : undefined;
    const why = [t('movesp.why.paused'), ...(began ? [t('movesp.pausedSince', { time: clock(began) })] : [])].join(', ');
    return answerOf('paused', niveau, t('movesp.pill.paused'), t('movesp.paused', { reason }), copiedWords,
      [parts, left, tileOf('end', null, t('movesp.suspended'), {}, why), ...bad], advice);
  }

  // What moves goes back to its place: the end the server still counts is not one of this job.
  if (job.state === 'cancelling') {
    return answerOf('cancelling', failed ? 'bad' : 'warn', t('movesp.pill.cancelling'), t('movesp.cancelling'), t('movesp.cancellingWhy'),
      [parts, left, tileOf('end', null, t('movesp.estimatedEnd'), {}, t('movesp.cancelling')), ...bad], t('movesp.advice.wait'));
  }

  // Leaders change orders only: nothing is copied, so there is no speed and no end.
  if (job.kind === 'placement.leaders') {
    return answerOf('leaders', failed ? 'bad' : 'note', t('movesp.pill.running'),
      tn('movesp.leaders', model.partitions, { done: model.counts.done, total: model.partitions }), t('movesp.leadersWhy', { time: clock(job.created) }),
      bad, t('movesp.advice.wait'));
  }

  if (eta?.state === 'interrupted') {
    return answerOf('interrupted', 'warn', t('movesp.pill.interrupted'), t('movesp.interrupted'), eta.sizes_at ? t('movesp.since', { time: clock(eta.sizes_at) }) : copiedWords,
      [parts, left, tileOf('end', null, t('movesp.estimatedEnd'), {}, t('movesp.interrupted')), ...bad], t('movesp.advice.rights'));
  }

  if (eta?.state === 'stalled') {
    const since = stalledSince(progress!.samples);
    const common = commonTarget(model.receivers.flatMap((r) => r.queue.moving.map((p) => ({ state: p.state, before: [], after: [r.broker], topic: p.topic, partition: p.partition, bytes: p.bytes }))));
    return answerOf('stalled', 'bad', t('movesp.pill.stalled'), since ? t('movesp.stalledSince', { time: clock(since) }) : t('movesp.stalled'), copiedWords,
      // Nothing advances: the speed is a measured zero, not an unknown one.
      [parts, left, tileOf('rate', speed(0), tn('movesp.receiving', model.busy.length)), tileOf('end', null, t('movesp.estimatedEnd'), {}, t('movesp.stalled')), ...bad],
      common === undefined ? t('movesp.advice.rights') : t('movesp.advice.common', { id: common }));
  }

  const items = [parts, left, rate, end, ...bad];

  // A slow machine is what holds the end, failures or not: it is the one named, and the failures keep their tile and their block.
  const slow = progress?.slow_host;
  if (slow) {
    const others = model.busy.filter((r) => !slow.brokers.includes(r.broker)).flatMap((r) => (r.end_ms ? [r.end_ms] : []));
    const rest = others.length ? t('movesp.restEnds', { time: clock(Math.max(...others)) }) : '';
    return answerOf(failed ? 'failed' : 'slow', 'warn', t('movesp.pill.slow', { host: slow.host }), endSaid ? t('movesp.heldBy', { end: endSaid, host: slow.host }) : t('movesp.held', { host: slow.host }),
      [copiedWords, rest].filter(Boolean).join(', '), items, tn('movesp.advice.slow', slow.brokers.length, { host: slow.host, rate: speed(slow.rate) }));
  }

  if (failed) {
    return answerOf('failed', 'bad', tn('movesp.pill.failed', failed), tn('movesp.failed', failed), [endSaid, under].filter(Boolean).join(', '), items, t('movesp.advice.failed'));
  }

  const faster = progress?.faster;
  if (faster || model.last?.pace === 'capped') {
    // With no notch to raise, the column still says that there is nothing to do but wait.
    let advice = t('movesp.advice.wait');
    if (faster && model.end.ms !== null) {
      advice = t('movesp.advice.faster', { rate: speed(faster.rate), id: faster.broker, soon: clock(faster.end_ms), now: clock(model.end.ms) });
    }
    // A bound and its cause are said in fewer words: the sentence holds on one line at 1280.
    const name = model.end.ms === null ? t('movesp.cappedNoEnd') : model.end.atLeast ? t('movesp.cappedAtLeast', { time: clock(model.end.ms) }) : t('movesp.capped', { end: endSaid! });
    return answerOf('capped', 'warn', t('movesp.pill.running'), name, under, items, advice);
  }

  if (eta?.state === 'measuring') {
    return answerOf('measuring', 'note', t('movesp.pill.running'), t('movesp.measuring'), under, items, t('movesp.advice.wait'));
  }

  const why = model.end.atLeast && waiting ? tn('movesp.waiting', waiting) : '';
  return answerOf('running', 'note', t('movesp.pill.running'), endSaid ?? t('movesp.running'), [under, why, mutedSaid].filter(Boolean).join(', '), items, t('movesp.advice.wait'));
}

export interface IdleInput {
  words: Words;
  /** What moves outside the jobs; null when it could not be read. */
  outside: Outside | null;
  /** The last job that ended. */
  last?: MoveJob;
  /** The date of the view (ms); without it the age of the reading is not judged. */
  now?: number;
  /** The brokers against each other; null or absent while not read: nothing is advised then. */
  lot?: BrokerLot | null;
  /** When the screen last succeeded in reading, when it no longer does (ms). */
  since?: number | null;
}

/** The answer when no job is under way: a move started elsewhere, a throttle left, or rest. */
export function idle({ words: { t, tn }, outside, last, lot, since, now }: IdleInput): Answer {
  const clock = (ms: number) => sinceClock(ms, now ?? ms);
  // Without a reading of the reassignments, nothing says that nothing moves.
  if (!outside || outside.moves_unread) return answerOf('unreadable', 'mute', t('movesp.pill.unreadable'), t('movesp.unreadable'), since ? t('movesp.since', { time: clock(since) }) : '', [], null);
  // An old reading says neither what moves now nor what to do.
  if (now !== undefined && now - outside.moves_at > STALE_MS) return answerOf('silent', 'warn', t('movesp.pill.silent'), t('movesp.silent', { time: clock(outside.moves_at) }), '', [], null);

  if (outside.move_partitions > 0) {
    const receivers = outside.receivers ?? [];
    const from = outside.since_ms;
    // Without the date it started, what is already arrived is not known: no share. A cut list of arrivals gives no total either.
    const arrived = from ? (outside.arrived ?? 0) : null;
    const landed = from && (outside.arrivals?.length ?? 0) === arrived
      ? (outside.arrivals ?? []).reduce((n, a) => n + a.size * a.to.filter((id) => !a.from.includes(id)).length, 0) : null;
    // A receiver that is not read leaves no total of what is copied, nor of what is left.
    const unread = receivers.some((r) => r.copied_at_least);
    const copying = receivers.reduce((n, r) => n + r.copied_bytes, 0);
    const toCopy = receivers.reduce((n, r) => n + r.total_bytes, 0);
    const share = !unread && landed !== null && receivers.length && toCopy + landed > 0 ? Math.round((100 * (copying + landed)) / (toCopy + landed)) : null;
    const rate = speedOf(receivers);
    const end = endOf(receivers);
    const texte = from
      ? share === null ? t('movesp.seenSince', { time: clock(from) }) : t('movesp.outsideShare', { pct: share, time: clock(from) })
      : '';
    const items = [
      arrived === null
        ? tileOf('parts', String(outside.move_partitions), tn('movesp.moving', outside.move_partitions))
        : tileOf('parts', t('movesp.of', { n: arrived, total: arrived + outside.move_partitions }), tn('movesp.arrived', arrived + outside.move_partitions)),
      tileOf('left', receivers.length && !unread ? bytes(Math.max(0, toCopy - copying)) : null, t('movesp.leftToCopy'), {}, t(receivers.length ? 'movesp.why.copied' : 'movesp.why.noProgress')),
      tileOf('rate', rate === null ? null : `${bytes(rate)}/s`, tn('movesp.receiving', receivers.length), {}, t('movesp.why.rate')),
      tileOf('end', end.ms === null || end.atLeast ? null : clock(end.ms), t('movesp.estimatedEnd'), {}, t('movesp.why.end')),
    ];
    return answerOf('outside', 'warn', t('movesp.pill.outside'), t('movesp.outside'), texte, items, t('movesp.advice.outside'));
  }

  if (outside.throttle_topics > 0 || outside.brokers.length > 0) {
    const rate = Math.max(0, ...outside.brokers.flatMap((b) => [b.leader ?? 0, b.follower ?? 0]));
    const brokers = outside.brokers_total ?? outside.brokers.length;
    const where = [brokers ? tn('movesp.onBrokers', brokers) : '', outside.throttle_topics ? tn('movesp.onTopics', outside.throttle_topics) : ''].filter(Boolean).join(t('movesp.and'));
    return answerOf('throttle', 'warn', t('movesp.pill.throttle'), t('movesp.throttleLeft'), [rate ? `${bytes(rate)}/s` : '', where].filter(Boolean).join(' '), [], t('movesp.advice.unthrottle'));
  }

  // Which broker is empty or apart is the server's to say; the screen compares nothing itself.
  let advice: string | null = null;
  if (lot?.brokers) {
    // A broker emptied on purpose is not advised as a receiver.
    const drained = new Set(lot.brokers.filter((b) => b.drained_at).map((b) => b.id));
    const empty = lot.brokers.find((b) => b.state === 'empty' && !b.drained_at);
    // The one that stands out the most first, as the physical view and the gaps name it.
    const odd = empty ? undefined : [...lot.odd].sort((a, b) => Number(b === lot.worst?.id) - Number(a === lot.worst?.id)).find((id) => !drained.has(id as number));
    // The broker that holds the most is said with the empty one, when its count is read.
    const busiest = empty && [...lot.brokers].sort((a, b) => (b.cells?.replicas?.value ?? 0) - (a.cells?.replicas?.value ?? 0))[0];
    const n = busiest ? busiest.cells?.replicas?.value : undefined;
    advice = empty ? (n ? t('movesp.advice.emptyBusiest', { id: empty.id, busiest: busiest!.id, n: num(n) }) : t('movesp.advice.empty', { id: empty.id })) : odd !== undefined ? t('movesp.advice.odd', { id: odd }) : t('movesp.advice.even');
  }
  const ended = last?.ended;
  return answerOf('rest', 'note', t('movesp.pill.none'), t('movesp.rest'), ended ? t('movesp.lastJob', { date: dateTime(ended) }) : '', [], advice);
}
