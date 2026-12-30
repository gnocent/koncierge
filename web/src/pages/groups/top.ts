// The answer, the figures, the advice and the choice by default of the list of consumer groups. Pure: the words are given, no Svelte,
// no DOM, no clock. A figure that is not known is a dash with its reason, never 0. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { BoardAxis, BoardRow, BoardSummary } from '../../lib/api/groups';
import { count, DASH, hour, kilo, part, per, span } from '../../lib/groupSay.ts';
import { lateLevel } from '../../lib/groupFacts.ts';
import type { t, tn } from '../../lib/i18n';
import { isLate } from './plan.ts';

/** « Vus par »: the groups themselves, an axis of the server, or their size. */
export type By = 'group' | BoardAxis | 'size';
export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  summary: BoardSummary;
  /** Those the filters keep, the late first, the oldest first. */
  rows: BoardRow[];
  /** ms; undefined: live. At a past date there is no advice. */
  at: number | undefined;
  /** ms; at a past date, when the reading that the figures stand on was taken. */
  readAt?: number;
  narrow: boolean;
  /** Not even the short words hold: what is said beside the figures goes to their bubbles. */
  bare?: boolean;
  /** What is read of what is produced, in bytes, in words; absent when no size is known. */
  volume?: string;
  /** Some groups were not read: the total is a floor. */
  partial?: boolean;
  words: Words;
}

const lost = (r: BoardRow) => !!r.retention_left?.lost || !!r.lost;
/** A group that assigns its partitions itself has no member and reads; of members not known nothing is said. */
const hasReader = (r: BoardRow) => r.members !== 0 || r.coordination === 'manual';

/** The one to look at first: the oldest late one that something can still be done for. */
const first = (rows: BoardRow[]) => {
  const late = rows.filter(isLate);
  return late.find((r) => hasReader(r) && !lost(r)) ?? late[0];
};

/** `lu` when the address names none; on the axes of the addresses, what is said of them takes the column instead. */
export function defaultChoice(by: By, rows: BoardRow[]): string | null {
  const g = first(rows) ?? rows[0];
  return by === 'host' || by === 'subnet' || !g ? null : `group:${g.name}`;
}

export function topline({ summary: s, rows, at, readAt, narrow, bare, volume, partial, words }: Input): { verdict: Verdict; items: TopItem[]; advice: string | null; strong: string[] } {
  const { t, tn } = words;
  const total = partial ? t('gboard.atLeast', { n: count(s.total) }) : count(s.total);
  const big = (n: number) => (n >= 1e9 ? t('gboard.top.billion', { v: per(n / 1e9) }) : kilo(n));
  const speed = (n: number) => (n < 100 ? per(n) : kilo(n));
  // The end that says nothing is left out; where room lacks, what follows the first word too.
  const short = (name: string) => (narrow ? name.split('-')[0] : name.replace(/-consumer$/, ''));
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `groups-top-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, niveau: undefined } : {}),
  });

  // Said beside the figures already there: a part that is not known is left out.
  const also = (...parts: (string | false)[]) => parts.filter(Boolean).join(' · ');
  // While some are not measured, or nothing says how many are, nothing is all right.
  const unmeasured = s.undated === undefined ? t('gboard.top.undatedAll') : s.undated ? tn('gboard.top.undated', s.undated) : '';
  const held = !!(s.trouble || s.stopped);

  // A cluster without any group has nothing that is all right.
  const verdict: Verdict = !s.total
    ? { niveau: 'mute', nom: t(partial ? 'bdesc.detail.groupsUnread' : 'gboard.empty'), texte: '' }
    : s.late
    ? {
        niveau: s.level === 'bad' || s.level === 'mute' ? s.level : 'warn',
        nom: tn('gboard.top.late', s.late, { total }),
        // At a past date the losses are not kept: none counted is not none.
        texte: also(!!s.late_easing && tn('gboard.top.easing', s.late_easing), s.retention ? tn('gboard.top.retention', s.retention) : t(at === undefined ? 'gboard.top.kept' : 'gboard.top.lossUnknown'), unmeasured),
      }
    : held || unmeasured
      ? {
          niveau: held ? 'warn' : 'mute',
          nom: t(unmeasured ? 'gboard.top.noneSeen' : 'gboard.top.noneLate'),
          texte: also(!s.trouble && !!s.stopped && tn('gboard.top.stopped', s.stopped), unmeasured),
        }
      : { niveau: 'ok', nom: t('gboard.top.noneLate'), texte: partial ? tn('gboard.top.followAtLeast', s.total) : tn('gboard.top.follow', s.total) };

  // A board at a past date shows one reading, not the minute asked: the figures say when it was taken.
  const stamp = readAt === undefined ? '' : t('gboard.top.readAt', { time: hour(readAt / 1000) });
  const oldest = !!s.oldest && also(t('gboard.top.oldest', { d: `${s.oldest.open ? '≥ ' : ''}${span(s.oldest.age / 1000)}` }));
  const running = also(s.active !== undefined && tn('gboard.top.active', s.active), !!s.stopped && tn('gboard.top.stopped', s.stopped));
  const trouble = !!s.trouble && tn('gboard.top.trouble', s.trouble);
  /** A figure's word, then what else is said of it: after it, or in its bubble. */
  const beside = (libelle: string, more: string): [string, Partial<TopItem>] => (bare ? [libelle, more ? { bulle: more } : {}] : [also(libelle, more), {}]);
  const read = s.read !== undefined && s.produced ? part(s.read, s.produced) : null;
  const empty = s.no_member;
  // A total of 0 says nothing of those whose lag is not known.
  const lag = s.lag === 0 && s.undated !== 0 ? undefined : s.lag;
  const waiting = beside(lag === undefined ? t('gboard.top.unmeasured') : s.most ? t('gboard.top.mostFor', { v: big(s.most.lag), name: short(s.most.name) }) : t('gboard.top.nothingWaits'), oldest || '');
  const idle = beside(empty.count ? (empty.name ?? '') : t('gboard.top.allRead'), running);
  const worst = (lateLevel(s.oldest?.age) ?? s.level) === 'bad' ? ('bad' as const) : ('warn' as const);
  const items = [
    tile('lag', lag === undefined ? null : tn('gboard.top.unread', lag, { v: big(lag) }), waiting[0], { ...waiting[1], ...(stamp ? { bulle: [waiting[1].bulle, stamp].filter(Boolean).join(' ') } : {}), ...(s.late && lag !== undefined ? { niveau: worst } : {}) }),
    tile('read', read === null ? null : t('gboard.top.reads', { p: read }),
      read === null ? t('gboard.top.speed') : t('gboard.top.readOf', { read: speed(s.read!), produced: speed(s.produced!) }), stamp || volume ? { bulle: [volume, stamp].filter(Boolean).join(' · ') } : {}),
    tile('nomember', empty.count ? t('gboard.top.noMember', { n: count(empty.count) }) : t('gboard.top.noneEmpty'), idle[0], { ...idle[1], ...(empty.waiting ? { niveau: 'bad' as const } : {}) }),
    // The rebalances are known live only.
    at !== undefined
      ? tile('restless', null, t('gboard.top.restlessPast'))
      : tile('restless', s.restless ? tn('gboard.top.restless', s.restless) : t('gboard.top.steady'),
          s.restless ? (s.restless_late ? t('gboard.top.restlessLate', { n: s.restless_late }) : t('gboard.top.restlessWhy')) : t('gboard.top.steadyWhy'), s.restless ? { niveau: 'warn' } : {}),
  ];

  if (trouble && bare) verdict.bulle = trouble;
  else if (trouble) verdict.texte = also(verdict.texte, trouble);

  const strong: string[] = [];
  return { verdict, items, advice: at === undefined ? advice() : null, strong };

  function advice(): string | null {
    if (!s.late) {
      if (s.trouble || s.stopped) return t('gboard.advice.trouble');
      if (s.undated === undefined) return t('gboard.advice.undatedAll');
      return s.undated ? tn('gboard.advice.undated', s.undated) : t('gboard.advice.nothing');
    }
    const r = first(rows);
    // The filters keep none of the late ones: nothing is said of those that are not shown.
    if (!r) return null;
    const { name } = r;
    strong.push(name);
    if (!hasReader(r) && !r.coordinator_unreachable) return t(lost(r) ? 'gboard.advice.erased' : 'gboard.advice.unread', { name });
    const h = r.late_hosts?.[0];
    // A host that reads about as much as arrives for it is catching up: it is not the cause to name.
    if (h?.read !== undefined && h.produced && h.read < 0.95 * h.produced) {
      strong.push(h.host);
      return t('gboard.advice.host', { name, host: h.host, p: part(h.read, h.produced) });
    }
    return t('gboard.advice.late', { name, d: span(r.behind!.age! / 1000) });
  }
}
