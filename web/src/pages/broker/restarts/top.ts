// The answer and the figures at the head of the tab Restarts of a broker: the first case that applies. Pure: the words and the formats are
// given, no Svelte, no DOM, no clock. What is not known is said as such and never lets the answer say "ready".
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { BrokerRuns } from '../../../lib/api/home';
import type { RestartReady } from '../../../lib/api/operations';
import type { t, tn } from '../../../lib/i18n';
import type { Scope } from './address';
import { undecidedQuorum } from './checks.ts';
import { isHabit } from './past.ts';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  /** The sentence of a reason of the server, counted when the reason is one of partitions. */
  reason: (code: string, n: number | undefined) => string;
  num: (n: number) => string;
  short: (n: number) => string;
  duration: (ms: number) => string;
  since: (ms: number, now: number) => string;
  clock: (ms: number) => string;
  date: (ms: number) => string;
}
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

export interface Input {
  id: number;
  by: Scope;
  /** Absent: not read (yet, or the reading failed). */
  ready?: RestartReady;
  runs?: BrokerRuns;
  failed: boolean;
  lost: boolean;
  silentSince?: number;
  /** The hour of the reading that stands, when the server no longer answers: nothing is judged on it. */
  stale?: string;
  words: Words;
}

const item = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `broker-restarts-${id}`, valeur, libelle, ...more });
const unknown = (id: string, libelle: string, why: string): TopItem => item(id, '—', libelle, { indisponible: true, bulle: why });

/** The partitions that would refuse writes once the unit is stopped. */
const refused = (r: RestartReady): number => {
  const c = r.ready.counts;
  return (c.hopeless ?? 0) + (c.offline ?? 0) + (c.under_min ?? 0) + (c.acks_all_refused ?? 0);
};

const away = ({ lost, runs }: Input) => lost || runs?.now?.phase === 'away';

function verdictOf(i: Input): Verdict | null {
  const { id, by, ready: r, runs, words: w } = i;
  const { t, tn } = w;
  const said = (niveau: Verdict['niveau'], nom: string, texte = ''): Verdict => ({ niveau, nom, texte });
  const now = runs?.now;
  if (away(i)) {
    const since = now?.left_at ?? i.silentSince;
    const down = isHabit(runs?.usual) ? runs!.usual!.down_ms : undefined;
    const name = since === undefined ? t('brst.top.away', { id }) : t('brst.top.awaySince', { id, time: w.since(since, runs?.at ?? since) });
    return said('warn', name, since !== undefined && down !== undefined ? t('brst.top.expected', { time: w.clock(since + down) }) : '');
  }
  if (now?.phase === 'catching') return said('warn', t('brst.top.catching'), t('brst.top.inSync', { n: w.num(now.in_sync), total: w.num(now.partitions) }));
  if (!r) return i.failed ? said('mute', t('brst.top.unknown'), t('brst.top.notRead')) : null;
  const { verdict, reasons, counts } = r.ready;
  const why = (code = reasons?.[0]) => (code ? w.reason(code, counts[code as keyof typeof counts]) : '');
  if (verdict === 'no') return said('bad', t(`brst.top.no.${by}`, { id }), why());
  if (verdict === 'wait') {
    const stopped = r.stopped?.[0];
    if (stopped) {
      const texte = stopped.since === undefined ? t('brst.top.waitFor') : t('brst.top.stoppedSince', { time: w.since(stopped.since, r.at) });
      return said('bad', t('brst.top.stopped', { id: stopped.broker }), texte);
    }
    const late = r.late?.[0];
    if (late) {
      const n = { n: w.num(late.partitions) };
      const texte = late.since === undefined ? tn('brst.top.late', late.partitions, n) : tn('brst.top.lateSince', late.partitions, { ...n, time: w.since(late.since, r.at) });
      return said('bad', t('brst.top.wait', { id: late.broker }), texte);
    }
    return said('bad', t('brst.top.waitAll'), why());
  }
  // Voters that run nobody knows where may decide the quorum: that is not a yes.
  const undecided = undecidedQuorum(r);
  if (verdict === 'unknown' || (undecided && verdict !== 'yes_but')) return said('mute', t('brst.top.unknown'), undecided && verdict !== 'unknown' ? t(r.quorum ? 'brst.top.voters' : 'brst.top.quorumUnread') : why());
  if (verdict === 'yes_but') {
    // Controllers that run nobody knows where: said after what a single copy costs, never instead of it.
    const voters = r.quorum?.unknown?.length;
    const unplaced = !undecided ? '' : !r.quorum ? t('brst.top.quorumUnread') : voters === undefined ? t('brst.top.voters') : tn('brst.top.unplacedCount', voters, { n: w.num(voters) });
    const then = (texte: string) => (unplaced ? `${texte} ; ${unplaced}` : texte);
    const mercy = (counts as Record<string, number | undefined>).at_mercy ?? 0;
    if (mercy) return said('warn', t('brst.top.mercy'), then(tn('brst.top.mercyParts', mercy, { n: w.num(mercy) })));
    const n = counts.acks_all_refused ?? refused(r);
    if (unplaced && !n) return said('warn', t('brst.top.unplaced'), unplaced);
    return said('warn', t(r.last ? 'brst.top.butLast' : 'brst.top.but'), then(tn('brst.top.refused', n, { n: w.num(n) })));
  }
  if (r.last) return said('warn', t('brst.top.butLast'), t(by === 'broker' ? 'brst.top.lastSelf' : 'brst.top.lastAmong'));
  return said('ok', t(`brst.top.yes.${by}`, { id }), t('brst.top.yesWhy'));
}

function usualOf({ id, by, runs, words: w }: Input): TopItem {
  const { t } = w;
  const label = t('brst.top.usual');
  if (!runs) return unknown('usual', label, t('brst.top.runsNotRead'));
  const u = runs.usual;
  if (u?.down_ms !== undefined) {
    const over = !isHabit(u) ? t(u.of === 'others' ? 'brst.top.lastOthers' : u.runs === 1 ? 'brst.top.last' : 'brst.top.lastTwo')
      : u.of === 'others' ? t('brst.top.usualOthers') : by === 'broker' ? label : t('brst.top.usualOf', { id });
    return item('usual', w.duration(u.down_ms), over);
  }
  // Without the log of the metadata, no departure known is not « never ».
  if (runs.state !== 'live') return unknown('usual', label, t('brst.past.notFollowed'));
  if (!runs.items.length && runs.from !== undefined) return item('usual', t('brst.top.never'), t('brst.top.neverSince', { date: w.date(runs.from) }));
  return unknown('usual', label, t('brst.top.noClean'));
}

/** Null when nothing can be said yet. */
export function topline(i: Input): { verdict: Verdict; items: TopItem[] } | null {
  const { ready: r, runs, words: w } = i;
  const { t, tn } = w;
  const verdict: Verdict | null = i.stale === undefined ? verdictOf(i) : { niveau: 'mute', nom: t('brst.top.stale', { time: i.stale }), texte: t('brst.top.staleWhy') };
  if (!verdict) return null;
  const items: TopItem[] = [];
  const now = runs?.now;
  if (now?.phase === 'catching') items.push(item('copies', `${w.num(now.in_sync)}/${w.num(now.partitions)}`, t('brst.top.copies')));
  if (r) {
    const n = refused(r);
    if (n) items.push(item('refused', tn('brst.top.partitions', n, { n: w.num(n) }), t('brst.top.wouldRefuse'), { niveau: 'bad' }));
    // A broker that is away leads nothing: there is no leader to elect.
    if (!away(i) && !now && r.ready.counts.leaders !== undefined) {
      const stuck = r.ready.counts.leaders_stuck ?? 0;
      items.push(item('leaders', w.num(r.ready.counts.leaders - stuck), stuck ? t('brst.top.leadersStuck', { n: w.num(stuck) }) : t('brst.top.leaders')));
    }
    items.push(r.groups === undefined ? unknown('groups', t('brst.top.groups'), t('brst.top.noOffsets')) : item('groups', w.num(r.groups), t('brst.top.groups')));
    items.push(r.unread === undefined ? unknown('unread', t('brst.top.unread'), t('brst.top.noLag')) : item('unread', w.short(r.unread), t('brst.top.unread')));
  }
  items.push(usualOf(i));
  return { verdict, items: i.stale === undefined ? items : items.map((x) => ({ ...x, niveau: undefined })) };
}
