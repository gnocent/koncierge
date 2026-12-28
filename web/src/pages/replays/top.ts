// The verdict and the figures of the replay shown. Pure: the words are given, no Svelte, no DOM, no clock. An end that is not
// known is not written.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { ReplayJob } from '../../lib/api/actions';
import { count, DASH, endedAt, kilo, when } from '../../lib/groupSay.ts';
import type { Words } from '../topics/top.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

/** The part done, 0 to 100, never 100 while something is left. A partition that lost offsets never reaches its count: what is left says it. */
export function share(j: Pick<ReplayJob, 'done_messages' | 'messages' | 'left_messages'> & Partial<Pick<ReplayJob, 'state' | 'lost'>>): number {
  // Ended, nothing is left, and the offsets lost were not copied.
  const gone = j.state === 'done' ? (j.lost ?? 0) : 0;
  const all = j.left_messages === undefined ? j.messages : j.done_messages + j.left_messages + gone;
  return all > 0 ? Math.min(100, Math.floor((100 * j.done_messages) / all)) : 100;
}

export type Stop = 'disk' | 'error' | 'limit' | 'paused';

/** Why a paused replay stopped, and what goes with it: the error of Kafka, or the bound. */
export function stopOf(j: Pick<ReplayJob, 'state' | 'reason'>): { why: Stop; said: string } | null {
  if (j.state !== 'paused') return null;
  const [head, ...rest] = (j.reason ?? '').split(':');
  // The disk of Koncierge refused to write how far it went: said for itself, it is not Kafka that failed.
  if (head === 'error' && /disk is full/i.test(j.reason!)) return { why: 'disk', said: rest.join(':') };
  if (head === 'error') return { why: 'error', said: rest.join(':') };
  if (head === 'limit') return { why: 'limit', said: rest.join(':') };
  return { why: 'paused', said: head };
}

export type Kept = 'over' | 'held' | 'unlimited' | 'unknown';

/** Whether the retention of the source still keeps what a paused replay has left; null for one that is not paused. */
export function keptOf(j: Pick<ReplayJob, 'state' | 'kept_until'>, now: number): Kept | null {
  if (j.state !== 'paused') return null;
  if (j.kept_until === undefined) return 'unknown';
  if (j.kept_until < 0) return 'unlimited';
  return j.kept_until <= now ? 'over' : 'held';
}

/** The replay paused by hand, not by an error or its bound: it waits, and holds the opening of another. */
export function byHand<J extends Pick<ReplayJob, 'state' | 'reason'>>(jobs: readonly J[]): J | undefined {
  return jobs.find((j) => stopOf(j)?.why === 'paused');
}

/** The level of the pill. A pause asked for is no fault, and is not sound either: grey. A past date is never green. */
export function level({ jobs, stopped, mute, past, over = false }: { jobs: readonly Pick<ReplayJob, 'state' | 'reason' | 'lost'>[]; stopped: Stop | undefined; mute: boolean; past: boolean; over?: boolean }): 'ok' | 'warn' | 'bad' | 'mute' {
  if (mute) return 'mute';
  if (jobs.some((j) => j.state === 'paused' && j.reason?.startsWith('error:'))) return 'bad';
  if (stopped === 'limit' || over || jobs.some((j) => j.lost > 0)) return 'warn';
  return past || jobs.some((j) => j.state === 'paused') ? 'mute' : 'ok';
}

export interface Input {
  /** The replay shown; null: there is none. */
  job: ReplayJob | null;
  /** When the last replay ended, for a screen with none going on. */
  lastEnded?: number;
  /** When the list was last read, the source being silent since. */
  stale?: number;
  /** The date of the reading (ms). */
  now: number;
  words: Words;
}

export function topline({ job: j, lastEnded, stale, now, words }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const at = (ms: number) => when(ms / 1000, now / 1000);
  const ended = (ms: number) => endedAt(ms / 1000, now / 1000);
  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `replays-figure-${id}`, libelle,
    valeur,
    ...more,
  });

  const verdict = (): Verdict => {
    if (stale !== undefined) return { niveau: 'warn', nom: t('rps.top.mute'), texte: t('rps.top.mute.since', { time: at(stale) }) };
    if (!j) return { niveau: 'mute', nom: t('rps.top.none'), texte: lastEnded === undefined ? '' : t('rps.top.none.last', { time: ended(lastEnded) }) };
    const p = share(j);
    const stop = stopOf(j);
    if (stop) {
      const over = keptOf(j, now) === 'over';
      const texte = t(over ? 'rps.top.pausedOver' : 'rps.top.pausedSince', { time: at(j.updated) });
      if (stop.why === 'disk') return { niveau: 'bad', nom: t('rps.top.disk', { p }), texte };
      if (stop.why === 'error') return { niveau: 'bad', nom: t('rps.top.error', { p }), texte };
      if (stop.why === 'limit') {
        const n = Number(stop.said);
        return { niveau: 'warn', nom: n < 1e4 ? tn('rps.top.limit', n) : t('rps.top.limit.other', { n: kilo(n) }), texte };
      }
      return { niveau: j.lost || over ? 'warn' : 'mute', nom: t('rps.top.paused', { p }), texte };
    }
    const by = { time: at(j.created), actor: j.actor };
    if (j.state === 'running') {
      const nom = j.ends_at === undefined ? t('rps.top.running', { p }) : t('rps.top.ends', { p, time: at(j.ends_at) });
      // A time of today is an hour, another day comes with its own article.
      return { niveau: j.lost ? 'warn' : 'mute', nom, texte: t(/^\d\d:/.test(by.time) ? 'rps.top.startedBy' : 'rps.top.startedOn', by) };
    }
    const texte = t('rps.top.ended', { time: ended(j.ended ?? j.updated), actor: j.actor });
    if (j.state === 'cancelled') return { niveau: 'mute', nom: t('rps.top.cancelled', { p }), texte };
    return { niveau: j.lost ? 'warn' : 'ok', nom: t(j.lost ? 'rps.top.doneLost' : 'rps.top.done'), texte };
  };

  if (!j) return { verdict: verdict(), items: [] };
  const partitions = tile('partitions', t('rps.fig.of', { done: count(j.partitions_done), total: count(j.partitions) }), t('rps.fig.partitions'));
  const lost = tile('lost', count(j.lost), tn('rps.fig.lost', j.lost), j.lost ? { niveau: 'bad' } : {});
  const cap = tile('cap', j.spec.rate ? t('rps.fig.perSecond', { v: count(j.spec.rate) }) : t('rps.fig.noCap'), t(j.spec.rate ? 'rps.fig.cap.its' : 'rps.fig.cap'));
  const left = j.left_messages ?? j.messages - j.done_messages;
  // Going on: what is left and, running, its cap; the part copied, the rate and the end are in the verdict and the drawing.
  const items = j.state === 'running' || j.state === 'paused'
    ? [
        tile('left', kilo(left), tn('rps.fig.left', left), { bulle: tn('rps.past.messages', left) }),
        ...(j.state === 'running' ? [cap] : []),
        partitions,
        ...(j.lost ? [lost] : []),
      ]
    : [tile('done', j.lost ? kilo(j.done_messages) : `${share(j)} %`, tn('rps.fig.done', j.done_messages)), partitions, lost, cap];
  return { verdict: verdict(), items };
}
