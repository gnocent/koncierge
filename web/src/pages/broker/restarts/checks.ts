// The four checks beside the drawing of « why it can stop »: what each looked at, and its colour. Pure: the words are given, no Svelte, no
// DOM. What the server does not say is « pas su » and never a tick; one copy left is never a tick either.
import type { RestartReady } from '../../../lib/api/operations';
import type { t, tn } from '../../../lib/i18n';
import type { Placed } from './safe';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  num: (n: number) => string;
  clock: (ms: number) => string;
  /** The sentence of a reason of the server, its count first when it is one of partitions. */
  reason: (code: string, n: number | undefined) => string;
}
export type Level = 'ok' | 'warn' | 'bad' | 'mute';
export type Copy = 'gone' | 'ok' | 'late';
export interface Voter {
  id: number;
  rack?: string;
  state: 'kept' | 'off' | 'unknown';
}
export interface Check {
  id: 'margin' | 'quorum' | 'controller' | 'stopped';
  level: Level;
  title: string;
  text: string;
  /** The reasons of the server this card says. */
  facts: { code: string; text: string }[];
  copies?: Copy[];
  voters?: Voter[];
  /** The brokers that do not stop, those already stopped marked. */
  others?: { id: number; off: boolean }[];
}
export interface Checks {
  cards: Check[];
  /** What no card says: the other reasons, and the coordinators that will move. */
  notes: { id: string; fact?: string; text: string }[];
}

/** Controllers nobody places, or a quorum not read that may hide some: not a plain yes. */
export const undecidedQuorum = (r: RestartReady): boolean => r.ready.quorum === 'unknown' || (!!r.quorum && r.quorum.kept === undefined);

const MARGIN_CODES = ['hopeless', 'offline', 'under_min', 'at_mercy', 'acks_all_refused'];
const QUORUM_CODES = ['quorum_lost', 'quorum_unread'];
const STOPPED_CODES = ['other_unit_stopped'];
/** As many squares as a card can hold. */
const SQUARES = 24;

export function checks(ready: RestartReady, placed: Placed[], w: Words): Checks {
  const { t, tn, num } = w;
  const counts = ready.ready.counts as Record<string, number | undefined>;
  const reasons = ready.ready.reasons ?? [];
  const facts = (codes: string[]) => reasons.filter((c) => codes.includes(c)).map((code) => ({ code, text: w.reason(code, counts[code]) }));

  const m = ready.margin;
  const refusing = (counts.hopeless ?? 0) + (counts.offline ?? 0) + (counts.under_min ?? 0);
  const mercy = counts.at_mercy ?? 0;
  const margin: Check = {
    id: 'margin',
    level: refusing || (m && m.left < m.min) ? 'bad' : mercy || counts.acks_all_refused || (m && m.left <= 1) ? 'warn' : m ? 'ok' : 'mute',
    title: t('brst.check.margin'),
    text: mercy ? tn('brst.check.mercy', mercy, { n: num(mercy) }) : m ? t('brst.check.left', { left: m.left, min: m.min }) : t('brst.check.unknown'),
    facts: facts(MARGIN_CODES),
    // The copy that stops, those that remain, and those missing already.
    copies: m && m.factor <= 7 ? Array.from({ length: m.factor }, (_, k): Copy => (k === 0 ? 'gone' : k <= m.left ? 'ok' : 'late')) : undefined,
  };

  const q = ready.quorum;
  const apart = !q && ready.ready.quorum === 'not_applicable';
  const quorum: Check = {
    id: 'quorum',
    level: q?.kept === undefined ? 'mute' : q.kept ? 'ok' : 'bad',
    title: t('brst.check.quorum'),
    text: apart ? t('brst.check.quorumApart') : !q ? t('brst.check.quorumUnread') : q.kept === undefined ? t('brst.check.quorumUnknown') : tn('brst.check.quorumLeft', q.left.length, { n: q.left.length, total: q.voters.length, need: q.need }),
    facts: facts(QUORUM_CODES),
    voters: q?.voters.map((id) => ({ id, rack: placed.find((b) => b.id === id)?.rack, state: q.left.includes(id) ? 'kept' : q.unknown?.includes(id) ? 'unknown' : 'off' })),
  };

  const lead = q?.leader;
  const controller: Check = {
    id: 'controller',
    level: ready.last === undefined ? 'mute' : ready.last ? 'warn' : 'ok',
    title: t('brst.check.controller'),
    text:
      ready.last === undefined ? t('brst.check.unknown')
      : ready.last ? t('brst.check.moves')
      : lead === undefined ? t('brst.check.stays')
      : t('brst.check.staysOn', { id: lead }),
    facts: [],
  };

  const s = ready.stopped;
  const gone = new Set(ready.brokers);
  const down = new Set((s ?? []).map((b) => b.broker));
  const rest = placed.filter((b) => !gone.has(b.id)).sort((a, b) => a.id - b.id);
  const since = (at: number | undefined) => (at === undefined ? t('brst.safe.off') : t('brst.safe.offSince', { time: w.clock(at) }));
  const stopped: Check = {
    id: 'stopped',
    level: !s ? 'mute' : s.length ? 'bad' : 'ok',
    title: !s ? t('brst.check.others') : !s.length ? t('brst.check.noStopped') : s.length === 1 ? t('brst.check.stopped', { id: s[0]!.broker }) : tn('brst.check.stoppedMany', s.length, { n: num(s.length) }),
    text:
      !s ? t('brst.check.unknown')
      : s.length === 1 ? since(s[0]!.since)
      : s.length ? s.map((b) => `${t('brst.scope.broker', { id: b.broker })} ${since(b.since)}`).join(', ')
      : rest.length ? tn('brst.check.running', rest.length, { n: num(rest.length) })
      : '',
    facts: facts(STOPPED_CODES),
    others: s && rest.length && rest.length <= SQUARES ? rest.map((b) => ({ id: b.id, off: down.has(b.id) })) : undefined,
  };

  const said = new Set([...MARGIN_CODES, ...QUORUM_CODES, ...STOPPED_CODES, 'quorum_unplaced']);
  const notes: Checks['notes'] = reasons.filter((c) => !said.has(c)).map((code) => ({ id: code, fact: code, text: w.reason(code, counts[code]) }));
  const { group_coordinators: g, txn_coordinators: x } = counts;
  if (g || x) notes.push({ id: 'coordinators', text: t('brst.safe.coordinators', { groups: g === undefined ? '–' : num(g), txn: x === undefined ? '–' : num(x) }) });
  return { cards: [margin, quorum, controller, stopped], notes };
}
