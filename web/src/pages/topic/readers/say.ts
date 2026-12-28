// The words of a reader, the same in the drawing and in the table. Pure: the words are given.
import { count, DASH, date, fine, hour, kilo, per, span, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { pct } from '../../../lib/format.ts';
import { membersOf, type Reader, type Row } from './facts.ts';

export interface Words { t: typeof t; tn: typeof tn }

/** Its state in a word, and since when; `now`: the date of the view, s. */
export function stateSay(g: Reader, now: number, { t }: Words): string {
  if (g.word === 'stopped') return g.since === null ? t('tread.word.stoppedAlone') : t('tread.word.stopped', { date: date(g.since) });
  if (g.word === 'slow') return g.since === null ? t('tread.word.slowAlone') : t('tread.word.slow', { time: when(g.since, now) });
  return t(`tread.word.${g.word}`);
}

export function membersSay(g: Reader, { t, tn }: Words): string {
  if (g.from.coordination === 'manual') return t('tread.members.manual');
  const { hosts } = g.from, members = membersOf(g.from);
  if (members === null) return t('tread.members.unread');
  if (!members) return t('tread.members.none');
  const said = tn('tread.members', members);
  return hosts ? t('tread.members.on', { members: said, machines: tn('tread.machines', hosts) }) : said;
}

/** An age under the drawing: « 6 h », not « 6 h 00 ». */
export const tickSay = (s: number): string => (s < 86_400 && s % 3600 === 0 ? `${s / 3600} h` : span(s));

/** The messages kept: « 18 M », not « 17,98 M ». */
export const keptSay = (n: number | undefined): string => (n !== undefined && n >= 1e6 ? kilo(n) : fine(n));

/** How far apart its partitions are: « – » when not known. */
export function apartSay(g: Reader, { t }: Words): string {
  const ms = g.from.gap_ms;
  if (ms === undefined) return DASH;
  return ms < 1000 ? t('tread.apart.same') : t('tread.apart.within', { d: span(ms / 1000) });
}

/** Where its lag goes. `now`: the date of the view, s. */
export function trendSay(g: Reader, now: number, { t }: Words): { text: string; bad?: boolean } {
  const c = g.from.catchup;
  if (g.kind === 'stopped') return { text: t('tread.trend.stopped'), bad: true };
  if (g.kind === 'unmeasured') return { text: DASH };
  // Its members are there and read nothing.
  if (c?.state === 'stopped') return { text: t('tread.trend.stopped'), bad: true };
  if (c?.state === 'never') {
    if (c.net_rate === undefined) return { text: t('tread.trend.rising'), bad: true };
    const rate = per(c.net_rate);
    return { text: c.since ? t('tread.trend.never', { rate, time: when(c.since / 1000, now) }) : t('tread.trend.neverAlone', { rate }), bad: true };
  }
  if (c?.state === 'eta') return { text: t('tread.trend.catching') };
  if (c?.state === 'keeping_pace' || c?.state === 'up_to_date') return { text: t('tread.trend.stable') };
  return { text: DASH };
}

/** How long before it loses messages. `endless`: nothing erases by age. */
export function leftSay(g: Reader, endless: boolean, { t }: Words, bySize = false): string {
  // A share group has no position that the retention could pass.
  if (g.from.type === 'share') return DASH;
  const k = g.from.retention_left;
  if (k?.lost) return t('tread.left.late');
  if (endless) return t('tread.left.never');
  if (k?.ms !== undefined) return k.open || bySize ? t('tread.left.most', { d: span(k.ms / 1000) }) : span(k.ms / 1000);
  return k?.reason ? t('tread.left.unknown') : DASH;
}

/** The bubble of a partition. */
export function rowSay(r: Row, share: boolean, { t }: Words): string {
  const p = r.id ?? '';
  const n = count(r.lag);
  const d = r.age === null ? '' : r.open ? t('tread.table.moreThan', { d: span(r.age) }) : span(r.age);
  const said = r.pastEnd ? t('tread.row.pastEnd', { p }) : r.age === null ? ((r.lag ?? 0) > 0 ? t('tread.row.undated', { p, n }) : t('tread.row.none', { p })) : r.age < 1 ? t('tread.row.ok', { p }) : t('tread.row.late', { p, d, n });
  return [r.id === null ? said.replace(/^p\s*: ?/, '') : said, r.lost ? t('tread.row.lost', { n: count(r.lost) }) : '', share ? t('tread.row.estimated') : '', r.lag ? t('tread.unreadHelp') : ''].filter(Boolean).join('\n');
}

/** What the age of a row is: that of the oldest unread message, and when it was written. `at`: the date of the view, s. */
export function ageSay(g: Reader, at: number, { t }: Words): string | undefined {
  if (!g.age) return undefined;
  return `${t('tread.table.oldest')}\n${t(g.atLeast ? 'tread.table.writtenBefore' : 'tread.table.written', { time: when(at - g.age, at) })}`;
}

/** Where a reader behind or stopped stands, said above what is produced. `at`: the date of the view, s; its age is known. */
export function flagSay(g: Reader, at: number, { t }: Words): string {
  if (g.kind === 'stopped') {
    const last = g.from.last_advance;
    return last ? t('tread.flag.stopped', { date: date(last / 1000), time: hour(last / 1000) }) : t('tread.flag.stoppedAlone');
  }
  return t(g.atLeast ? 'tread.flag.before' : 'tread.flag.at', { time: when(at - g.age!, at) });
}

/** What a reader of a crowd reads; `share`: of what is produced, 1 all of it. It catches up only when an estimate says so. */
export function crowdReadSay(g: Reader, share: number, { t }: Words): string {
  return g.from.catchup?.state === 'eta' ? t('tread.crowd.catches') : t('tread.read.part', { p: pct(100 * Math.min(1, share)) });
}

/** « All of it » is said of readers whose rate is known. */
export const allRead = (readers: Reader[]): boolean => readers.every((g) => !g.from.rate_unknown && g.from.type !== 'share');
