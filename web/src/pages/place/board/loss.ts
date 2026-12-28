// « If it stops »: what the stop of a broker, a machine or a rack would add to what is lost already. An exposure that is
// not read says so with a dash, never 0; a quorum that is not read says nothing.
import type { DomainExposure, Scope } from '../../../lib/api/home.ts';

export interface LossLine {
  id: 'read' | 'write' | 'leaders' | 'quorum' | 'unread' | 'stale' | 'exposed';
  tone: 'ok' | 'bad' | 'warn' | '';
  text: string;
}

export type CanStop = 'yes' | 'no' | 'unknown';

/** Lost only when even the voters whose place is not known would not make it. Undefined: not read. */
export function quorumOf(q: DomainExposure['quorum']): 'kept' | 'lost' | 'unknown' | undefined {
  if (!q) return undefined;
  return q.kept >= q.need ? 'kept' : q.kept + (q.unknown ?? 0) >= q.need ? 'unknown' : 'lost';
}

/** The brokers present, among `ids` when given, that are not read: nothing they hold is known to stop safely. */
export const staleIn = (brokers: readonly { id: number; lost: boolean; stale: boolean }[], ids?: readonly number[]) =>
  brokers.filter((b) => !b.lost && b.stale && (!ids || ids.includes(b.id))).length;

/** The same for what a stop would touch: the brokers of its effect, those of the place while none is read. */
export const unreadIn = (brokers: Parameters<typeof staleIn>[0], e: { brokers?: readonly number[] } | undefined, place: readonly number[]) => staleIn(brokers, e?.brokers ?? place);

/** The one answer to « can it stop? », read by the verdict, the advice, the check of the map, the table and the pages. */
export function canStop(e: DomainExposure | undefined, unread = 0): CanStop {
  if (!e) return 'unknown';
  const quorum = quorumOf(e.quorum);
  if (e.offline_added || e.under_min_isr_added || quorum === 'lost') return 'no';
  return unread || quorum === 'unknown' || e.quorum_unread || e.min_unknown || e.topics_unread ? 'unknown' : 'yes';
}

export interface LossInput {
  scope: Scope;
  e: DomainExposure | undefined;
  /** Topics the cluster counts as at the mercy of one domain of this scope. */
  exposed: number;
  /** `exposed` counts the topics of this very place, not those of any domain of the cluster. */
  here?: boolean;
  /** The count of `exposed` as written when the list was cut. */
  exposedText?: string;
  /** Brokers of the place not read (staleIn). */
  unread?: number;
  words: { t: (key: string, vars?: Record<string, string | number>) => string; tn: (key: string, n: number, vars?: Record<string, string | number>) => string };
}

export function lossLines({ scope, e, exposed, exposedText, here, unread = 0, words: { t, tn } }: LossInput): LossLine[] {
  const added = (id: 'read' | 'write', n: number | undefined, safe: string, lost: string): LossLine =>
    n === undefined ? { id, tone: '', text: t(`pb.loss.${id}`) } : n ? { id, tone: 'bad', text: tn(lost, n) } : { id, tone: 'ok', text: t(safe) };
  // Nothing more is lost is not « everything is there » when some is gone already.
  const kept = (l: LossLine): LossLine => (l.tone === 'ok' && e?.offline_before ? { ...l, tone: 'warn', text: tn('pb.loss.noMore', e.offline_before) } : l);
  // Topics or brokers not read: « everything stays readable » and « nothing more » are not known.
  const read = (l: LossLine): LossLine => {
    if (!(e?.topics_unread || unread) || (l.tone !== 'ok' && l.tone !== 'warn')) return l;
    return l.id === 'read' && e?.offline_before ? { ...l, tone: 'warn', text: tn('pb.loss.already', e.offline_before) } : { ...l, tone: '', text: t(`pb.loss.${l.id}`) };
  };
  const lines: LossLine[] = [
    read(kept(added('read', e?.offline_added, 'pb.loss.readable', 'pb.loss.offline'))),
    !e?.under_min_isr_added && e?.min_unknown ? { id: 'write', tone: '', text: tn('pb.loss.writeUnknown', e.min_unknown) } : read(kept(added('write', e?.under_min_isr_added, 'pb.loss.writable', 'pb.loss.readOnly'))),
    { id: 'leaders', tone: '', text: e ? tn('pb.loss.leaders', e.leaders_moved) : t('pb.loss.elect') },
  ];
  // « nothing more; n already offline » once: twice, neither line says what it speaks of.
  if (lines[0]!.text === lines[1]!.text) lines.splice(1, 1);
  if (e?.topics_unread) lines.push({ id: 'unread', tone: '', text: tn('pb.loss.topicsUnread', e.topics_unread) });
  if (unread) lines.push({ id: 'stale', tone: '', text: tn('pb.brokersUnread', unread) });
  const q = e?.quorum;
  if (e?.quorum_unread) lines.push({ id: 'quorum', tone: '', text: t('pb.loss.quorumUnread') });
  if (q && quorumOf(q) === 'unknown') lines.push({ id: 'quorum', tone: '', text: tn('pb.loss.quorumUnknown', q.unknown!) });
  else if (q && q.kept < q.voters) lines.push({ id: 'quorum', tone: q.kept < q.need ? 'bad' : 'ok', text: tn('pb.loss.quorum', q.kept, { n: q.kept, voters: q.voters }) });
  if (exposed) lines.push({ id: 'exposed', tone: 'warn', text: tn(here ? `pb.loss.hit.${scope}` : `issue.exposed_${scope}`, exposed, exposedText === undefined ? {} : { n: exposedText }) });
  return lines;
}
