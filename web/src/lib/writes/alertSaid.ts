// The alerts of the writes (slow_writes, writes_throttled) in words: the line of the list, the lines of the column on the right. Pure: the
// words are given. A figure that is not known is left unsaid, never 0.
import type { FollowedAlert } from '../api/alerts';
import type { WriteStep, Writes } from '../api/writes';
import { duration, type WriteWords } from './said';

/** What makes the writes wait, from the live problem or from the route of the writes. */
export interface WriteFacts {
  /** The broker the cause is about; absent when none is named. */
  broker?: number;
  step?: WriteStep;
  waiting: number[];
  /** ms: the mean of the cluster, and its habit. */
  mean?: number;
  usual?: number;
  /** ms: since when the writes are slow, as the route says it. */
  since?: number;
}

export const WRITE_ALERTS = ['slow_writes', 'writes_throttled'] as const;
export const isWriteAlert = (a: Pick<FollowedAlert, 'kind' | 'subject'>): boolean => a.kind === 'rule_crossed' && WRITE_ALERTS.some((s) => s === a.subject);

type Info = { broker?: number; step?: WriteStep; waiting?: number[] | null; mean_ms?: number; usual_ms?: number };
/** The broker an alert of one object is about: its name when it is a number. */
export const brokerOf = (name: string | undefined, total = 1): number | undefined => (total === 1 && name !== undefined && /^\d+$/.test(name) ? Number(name) : undefined);
/** The cause of the cluster, said of the broker `own` only: the cause of another broker is not the story of this one. */
export const factsOf = (i: Info | null | undefined, own?: number): WriteFacts | undefined =>
  i?.step && !(own !== undefined && i.broker !== undefined && i.broker !== own) ? { broker: i.broker, step: i.step, waiting: i.waiting ?? [], mean: i.mean_ms, usual: i.usual_ms } : undefined;
/** The facts of the alert of broker `id` from the route: the cause when it is about this broker, else the step of this broker alone when it is slow. */
export const factsOfRoute = (r: Writes | null | undefined, id?: number): WriteFacts | undefined => {
  if (id === undefined || r?.cause?.broker === id) {
    const f = factsOf(r?.cause ? { ...r.cause, mean_ms: r.mean_ms, usual_ms: r.usual_ms } : undefined);
    const own = r?.brokers?.find((b) => b.id === r.cause?.broker)?.since;
    return f && { ...f, ...((own ?? r?.since) !== undefined ? { since: own ?? r?.since } : {}) };
  }
  const b = r?.brokers?.find((x) => x.id === id);
  if (!r || b?.state !== 'slow' || !b.step) return undefined;
  const since = b.since ?? r.since;
  return { broker: id, step: b.step, waiting: [], mean: r.mean_ms, usual: r.usual_ms, ...(since !== undefined ? { since } : {}) };
};

/** The worst time of the alert, in ms. */
const worst = (a: Pick<FollowedAlert, 'measures'>): number | undefined => a.measures?.[0]?.value;

/** The line of the list: « fait attendre 8 brokers, 48 ms par écriture »; null when the alert says no time (the usual line stays). */
export function writeAlertLine(a: Pick<FollowedAlert, 'subject' | 'total' | 'measures'>, facts: WriteFacts | undefined, { t, tn }: WriteWords): string | null {
  const ms = duration(worst(a));
  if (!ms) return null;
  if (a.subject === 'writes_throttled') return t('wr.alert.throttled', { ms });
  if (a.total > 1) return tn('wr.alert.many', a.total, { n: a.total, ms });
  const n = facts?.waiting.filter((x) => x !== facts.broker).length ?? 0;
  switch (facts?.step) {
    case 'copies':
      return n > 0 ? tn('wr.alert.copies', n, { n, ms }) : t('wr.alert.copiesOwn', { ms });
    case 'queue':
    case 'leader':
    case 'response':
      return t(`wr.alert.${facts.step}`, { ms });
  }
  return t('wr.alert.plain', { ms });
}

export interface WriteAlertRows {
  /** After the name of the alert, before its gravity. */
  head: { label: string; value: string; tone?: 'warn'; testid: string; whole?: boolean }[];
  /** After its hour. */
  tail: { label: string; value: string; testid: string; whole?: boolean }[];
}

/** The lines of the column on the right: the step, a write, its habit, and who waits. */
export function writeAlertRows(a: Pick<FollowedAlert, 'subject' | 'total' | 'measures'>, facts: WriteFacts | undefined, { t }: WriteWords): WriteAlertRows {
  const head: WriteAlertRows['head'] = [];
  const tail: WriteAlertRows['tail'] = [];
  const ms = duration(worst(a));
  if (a.subject === 'slow_writes' && facts?.step) head.push({ label: t('wr.alert.row.step'), value: t(`wr.alert.step.${facts.step}`), testid: 'alert-write-step' });
  if (ms) head.push({ label: t('wr.alert.row.write'), value: ms, tone: 'warn', testid: 'alert-write-ms' });
  const usual = duration(facts?.usual);
  if (a.subject === 'slow_writes' && usual) head.push({ label: t('wr.alert.row.usual'), value: usual, testid: 'alert-write-usual' });
  if (a.subject === 'slow_writes' && facts?.step === 'copies' && facts.waiting.length) tail.push({ label: t('wr.alert.row.waiting'), value: [...facts.waiting].sort((x, y) => x - y).join(', '), testid: 'alert-write-waiting', whole: true });
  return { head, tail };
}

/** The title of a live problem of the writes (the cards of the home, the problems of the assistant): the same phrase as the alert; null for any other problem. */
export function writeIssueLine(i: { kind: string; subject?: string; total: number; items?: { name?: string; reading?: number }[]; writes?: Info }, words: WriteWords): string | null {
  const reading = i.items?.[0]?.reading;
  if (!isWriteAlert(i) || typeof reading !== 'number') return null;
  return writeAlertLine({ subject: i.subject, total: i.total, measures: [{ name: '', what: 'metric', value: reading, unit: 'ms' }] }, factsOf(i.writes, brokerOf(i.items?.[0]?.name, i.total)), words);
}
