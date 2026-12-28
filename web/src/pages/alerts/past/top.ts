// The verdict, the figures, the pill and « what to do » of the history of the alerts. Pure: the words are given, no Svelte, no DOM, no
// clock. Everything is judged at the date the server says: the end of the period.
import type { Verdict } from '../../../components/frame/Indicators.svelte';
import type { AlertsPast } from '../../../lib/api/alerts';
import type { Etat } from '../../../lib/frame.svelte';
import type { t } from '../../../lib/i18n';
import { objectSaid, timeSaid, type TopItem, type Words } from '../now/top.ts';

export interface PastAdvice { id: string; texte: string; strong?: string; link?: 'rules' | 'health' }

interface Input {
  summary: AlertsPast;
  gaps: { from: number; to: number; ongoing: boolean }[];
  /** More alerts matched than were read: the totals are floors. */
  truncated: boolean;
  /** The period in words (« 24 h »). */
  span: string;
  /** The date the period is judged at, ms. */
  now: number;
  words: Words;
  /** The chronicle did not answer: the gaps of collection are not known. */
  unread?: boolean;
  /** The period ends in the past: « open » is at that date, and there is nothing to do from here. */
  past?: boolean;
  /** No reading of the cluster ever succeeded: nothing was judged, whatever the chronicle holds. */
  never?: boolean;
}

type Key = Parameters<typeof t>[0];

const causeSaid = (c: NonNullable<AlertsPast['cause']>, { t, tn }: Words): string => {
  const { kind, name, n } = c.object;
  if (name && c.kind === 'broker_mute') return t('anow.down.broker_mute', { name });
  if (name && (kind === 'broker' || kind === 'machine' || kind === 'rack')) return t(`anow.down.${kind}`, { name });
  if (kind === 'broker' && n > 1) return tn('anow.down.brokers', n);
  return t(`alerts.kind.${c.kind}` as Key);
};

/** The topology, which every rule stands on, was never read since the server started. */
export const neverRead = (cells: { source: string; age_ms: number }[]): boolean => cells.some((c) => c.source === 'metadata' && c.age_ms < 0);

export function topline({ summary: s, gaps, truncated, span, now, words, past, unread, never }: Input): { verdict: Verdict; items: TopItem[]; etat: Etat; conseils: PastAdvice[] } {
  const { t, tn } = words;
  // The longest first: it is the one said.
  const holes = [...gaps].sort((a, b) => b.to - b.from - (a.to - a.from));
  const blind = gaps.find((g) => g.ongoing);
  const hole = holes[0] && t('apast.hole', { from: timeSaid(holes[0].from, now), to: timeSaid(holes[0].to, now) });
  const others = holes.length > 1 ? tn('apast.holes.more', holes.length - 1) : '';
  const unheard = never && !past ? t('anow.unjudged.never') : '';
  // Never read: the hole since the start says no more than that.
  const unsaid = unheard || hole || (unread ? t('apast.unread', { span }) : '');
  // With nothing found, a hole or an unread chronicle comes first: no rule is said to have stayed under its threshold.
  if (!s.total && (gaps.length || unread || unheard)) {
    const nom = unheard || (blind ? t('apast.blind', { time: timeSaid(blind.from, now) }) : unsaid);
    const texte = unheard ? '' : blind ? t('apast.blind.text') : others || t('apast.unsure');
    const cut = !!unheard || !!blind;
    // Only a hole still going on calls for a check of the access.
    const advice: PastAdvice = past ? { id: 'past', texte: t('apast.todo.past') } : cut ? { id: 'blind', texte: t('apast.todo.blind'), link: 'health' } : { id: 'unsure', texte: t('apast.unsure') };
    return { verdict: { niveau: cut ? 'bad' : 'note', nom, texte }, items: [], etat: { niveau: cut ? 'bad' : 'mute', texte: nom }, conseils: [advice] };
  }
  if (!s.total) {
    return {
      verdict: { niveau: 'ok', nom: t('apast.empty', { span }), texte: '' },
      items: [],
      etat: { niveau: 'ok', texte: t('apast.pill.none') },
      conseils: [{ id: 'nothing', texte: t('apast.empty.todo') }],
    };
  }
  const floor = (what: string) => (truncated ? t('apast.atLeast', { what }) : what);
  // No green over a period with a hole, or whose holes are not known.
  const level = s.open_severe ? 'bad' : s.open ? 'warn' : gaps.length || unread || unheard ? 'note' : 'ok';

  const verdict = ((): Verdict => {
    if (blind && !unheard) return { niveau: 'bad', nom: t('apast.blind', { time: timeSaid(blind.from, now) }), texte: t('apast.blind.text') };
    const c = s.cause;
    if (c) {
      const n = c.followers + 1;
      const nom = s.total > n ? tn('apast.part', s.total, { part: n }) : tn('apast.all', n);
      const vars = { what: causeSaid(c, words), from: timeSaid(c.at, now) };
      const stopped = c.end === undefined ? t('apast.stopped.since', vars) : t('apast.stopped', { ...vars, to: timeSaid(c.end, now) });
      return { niveau: level, nom: floor(nom), texte: [stopped, unsaid].filter(Boolean).join(' · ') };
    }
    const texte = s.open_severe ? t(past ? 'apast.severeOpenAt' : 'apast.severeOpen', { n: s.open_severe }) : s.open ? tn(past ? 'apast.openAt.text' : 'apast.open.text', s.open) : t(past ? 'apast.noneOpenAt' : 'apast.noneOpen');
    return { niveau: level, nom: floor(tn('apast.total', s.total, { span })), texte: [texte, unsaid].filter(Boolean).join(' · ') };
  })();

  const tile = (id: string, valeur: string, libelle: string, niveau?: 'bad'): TopItem => ({ id, testid: `alerts-top-${id}`, valeur, libelle, ...(niveau ? { niveau } : {}) });
  const items: TopItem[] = [];
  if (s.open) items.push(tile('open', tn(past ? 'apast.tile.openAt' : 'apast.tile.open', s.open), s.open_severe ? t('apast.tile.open.of', { n: s.open_severe }) : t('apast.tile.open.none'), s.open_severe ? 'bad' : undefined));
  if (s.alone) items.push(tile('alone', floor(tn('apast.tile.alone', s.alone)), t('apast.tile.alone.label')));
  const again = s.recurring;
  const name = again && objectSaid({ kind: again.kind, object: again.object, total: again.object.n }, words);
  if (again) items.push(tile('again', t('apast.tile.again', { n: again.n }), name!));
  if (s.silenced) items.push(tile('silenced', t('apast.tile.silenced', { n: s.silenced }), t('apast.tile.silenced.label')));
  if (s.closed_unseen) items.push(tile('unseen', tn('apast.tile.unseen', s.closed_unseen), t('apast.tile.unseen.label')));

  const conseils: PastAdvice[] = [];
  if (past) conseils.push({ id: 'past', texte: t('apast.todo.past') });
  else if (blind || unheard) conseils.push({ id: 'blind', texte: t('apast.todo.blind'), link: 'health' });
  else if (again && again.alone) conseils.push({ id: 'again', texte: t('apast.todo.again', { name: name!, n: again.n }), strong: name!, link: 'rules' });
  else if (s.open) conseils.push({ id: 'open', texte: tn('apast.todo.open', s.open) });
  else if (unsaid) conseils.push({ id: 'unsure', texte: t('apast.unsure.some') });
  else conseils.push({ id: 'nothing', texte: t('apast.todo.nothing') });

  const etat: Etat = { niveau: level === 'note' ? 'mute' : level, texte: s.open ? tn(past ? 'apast.tile.openAt' : 'apast.tile.open', s.open) : tn('apast.total', s.total, { span }) };
  return { verdict, items, etat, conseils };
}
