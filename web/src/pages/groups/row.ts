// What the drawings of the list of consumer groups say of one row, the same whatever the axis.
import type { BoardRow } from '../../lib/api';
import type { Cells } from '../../lib/fil';
import { agePaint } from '../../lib/groupDraw';
import { lateLevel } from '../../lib/groupFacts';
import { kilo, per, span } from '../../lib/groupSay';
import { shortTime } from '../../lib/format';
import { t, tn } from '../../lib/i18n';
import type { Picto } from '../../lib/pictos';
import { verdictSaid } from '../../lib/verdict';
import { groupTone } from '../../lib/level';
import { calmCounts, calmKind, isLate, type Fold } from './plan';

export const big = (n: number) => (n >= 1e9 ? t('gboard.top.billion', { v: per(n / 1e9) }) : kilo(n));
export const icon = (r: BoardRow): Picto => (r.nature === 'connect' ? 'plug' : r.nature === 'streams' ? 'streams' : 'people');
export const aged = (r: BoardRow) => (lateLevel(r.behind?.age) === 'bad' ? 'bad' : 'warn');
export const age = (r: BoardRow) => span(r.behind!.age! / 1000);
export const verdict = (r: BoardRow) => verdictSaid(!r.verdict || r.verdict === 'healthy' ? 'slow' : r.verdict, r);
export const unreadCount = (r: BoardRow) => (r.lag === undefined ? t('gboard.row.lagUnknown') : tn('gboard.top.unread', r.lag, { v: big(r.lag) }));
/** The sense of a lag that poses a problem: rising, or draining. */
export const arrow = (r: BoardRow) => (r.class === 'act' ? (r.trend === 'rising' ? '↗' : '') : r.class === 'easing' ? '↘' : '');
export const arrowTip = (r: BoardRow) =>
  r.class === 'act' ? (r.trend === 'rising' ? t('gboard.row.arrow.act') : '') : r.class === 'easing' ? (r.drains_at ? t('gboard.row.arrow.easingAt', { h: shortTime(r.drains_at) }) : t('gboard.row.arrow.easing')) : '';
/** A calm row without an age says why, and never that it is up to date. */
export const calmState = (r: BoardRow) => {
  const k = calmKind(r);
  return k === 'refused' ? t('gboard.row.refused') : k === 'unknown' ? t('gboard.row.ageUnknown') : null;
};
/** The word and the colour of the state of one consumer group: « slow » is said of a late one only. */
export function stateOf(r: BoardRow): { word: string; tone: 'ok' | 'warn' | 'bad' | 'unk' } {
  const tone = groupTone({ level: r.level, verdict: r.verdict ? { name: r.verdict } : undefined });
  if (isLate(r)) return { word: verdict(r), tone };
  if (r.verdict && r.verdict !== 'healthy') return { word: verdictSaid(r.verdict, r), tone };
  const calm = calmState(r);
  return calm ? { word: calm, tone: 'unk' } : { word: t('gboard.row.upToDate'), tone };
}
/** What a folded line of consumer groups that are not late holds, one line a kind. */
export function foldStates(rows: BoardRow[]): { ok: boolean; text: string }[] {
  const n = calmCounts(rows);
  if (n.ok === rows.length) return [{ ok: true, text: t('gboard.row.upToDate') }];
  return [
    ...(n.ok ? [{ ok: true, text: t('gboard.fold.upToDate', { n: n.ok }) }] : []),
    ...(n.refused ? [{ ok: false, text: tn('gboard.fold.refused', n.refused) }] : []),
    ...(n.unknown ? [{ ok: false, text: tn('gboard.fold.unknown', n.unknown) }] : []),
  ];
}
export const paints = (r: BoardRow, ages: Map<string, Cells>): string[] => {
  const c = ages.get(r.name);
  return r.commits_refused || !c?.length ? ['url(#gd-missing)'] : c.map(agePaint);
};
export const foldPaints = (line: Fold['lines'][number]) => (line.ages.length ? line.ages.map(agePaint) : ['url(#gd-missing)']);
export const foldNames = (rows: BoardRow[]) => rows.slice(0, 12).map((r) => r.name).join(', ');
