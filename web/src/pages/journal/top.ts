// The verdict, the figures and the advice at the head of the Journal: the first case that applies. Pure: the words are given, no Svelte,
// no DOM, no clock. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { GesturesAnswer, LanesAnswer } from '../../lib/api/chronicle';
import { about, count, list, stretch, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
/** `link`: where the advice leads, to the health of Koncierge or to the gestures of who reads. */
export interface Top { verdict: Verdict; items: TopItem[]; advice: { texte: string; link?: 'health' | 'mine'; names?: string[] } }

interface Input {
  /** Null: who reads is not an operator of the cluster, nothing was asked. */
  data: (GesturesAnswer & { from: number; to: number }) | null;
  gaps: LanesAnswer['gaps'];
  narrow: boolean;
  /** The screen shows a past date: nothing is advised. */
  past?: boolean;
  /** Date of the reading on screen when the last one failed. */
  stale?: number;
  words: Words;
}

/** Null: no gesture at all, the screen says so in the place of the drawing. `data`: the whole period by account, whatever the filters. */
export function topline({ past, stale, ...input }: Input): Top | null {
  const top = firstCase(input);
  if (!top || (!past && stale === undefined)) return top;
  const { verdict, items } = top;
  const old = stale === undefined ? verdict : { ...verdict, niveau: verdict.niveau === 'note' ? ('mute' as const) : verdict.niveau, texte: input.words.t('jrb.top.stale', { time: when(stale / 1000, (input.data?.to ?? stale) / 1000) }) };
  return { verdict: old, items, advice: { texte: '' } };
}

function firstCase({ data, gaps, narrow, words }: Omit<Input, 'past' | 'stale'>): Top | null {
  const { t, tn } = words;
  if (!data) return { verdict: { niveau: 'mute', nom: t('jrb.top.denied.reader'), texte: t('jrb.top.denied.why') }, items: [], advice: { texte: t('jrb.todo.denied'), link: 'mine' } };
  // Cut, or changes of the cluster not read: what is counted is a floor, and nothing can be said fine.
  const floor = !!data.partial || !!data.missing?.length;
  if (!data.total && !floor) return null;
  const least = (x: string) => (floor ? t('jrb.top.since.atLeast', { n: x }) : x);

  const { denied = 0, failed = 0, unsure = 0, gesture = 0, read = 0, change = 0 } = data.natures;
  const bad = denied + failed + unsure;
  const items = data.rows.flatMap((r) => r.items);
  const period = about((data.to - data.from) / 1000);
  const accounts = tn('jrb.top.accounts', data.people);
  const gestures = least(tn('jrb.top.gestures', gesture));
  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `journal-figure-${id}`, valeur, libelle, ...more });

  const blind = gaps.find((g) => g.ongoing);
  if (blind) {
    // `since` is the true start of a hole that began before the period.
    const start = blind.since ?? blind.from;
    const time = when(start / 1000, data.to / 1000);
    const since = items.filter((i) => i.nature === 'gesture' && i.ts >= blind.from).length;
    // A row that does not list all it counts leaves the number a floor.
    const cut = floor || start < data.from || !!data.rest || data.rows.some((r) => r.total > r.items.length);
    return {
      verdict: { niveau: 'bad', nom: t('jrb.top.blind', { time }), texte: t('jrb.top.blind.why') },
      items: [
        tile('since', cut ? t('jrb.top.since.atLeast', { n: count(since) }) : tn('jrb.top.since', since), t('jrb.top.since.why')),
        tile('gestures', gestures, t('jrb.top.period', { span: period, accounts })),
        ...(bad ? [tile('review', least(t('jrb.top.toReview', { n: count(bad) })), t('jrb.top.toReview.why'), { niveau: denied + failed ? 'bad' : 'warn' })] : []),
      ],
      advice: { texte: t('jrb.todo.blind', { time }), link: 'health' },
    };
  }

  // Who was refused, the most often first. The rows count all of them, their list of gestures is cut.
  const refused = data.rows.filter((r) => r.denied && r.kind !== 'outside' && r.kind !== 'nobody').map((r) => [r.key, r.denied!] as const).sort((a, b) => b[1] - a[1]);
  const who = data.rest?.denied ? t('jrb.top.since.atLeast', { n: tn('jrb.top.accounts', refused.length) }) : refused.length > 2 ? tn('jrb.top.accounts', refused.length) : refused.length ? list(refused.map(([a]) => a)) : t('jrb.row.nobody');

  const figures: TopItem[] = [];
  if (denied) figures.push(tile('denied', least(tn('jrb.top.refused', denied)), who, { niveau: 'bad' }));
  if (failed) figures.push(tile('failed', least(t('jrb.top.failed', { n: count(failed) })), t('jrb.top.failed.why'), { niveau: 'bad' }));
  if (unsure) figures.push(tile('unsure', least(t('jrb.top.unsure', { n: count(unsure) })), t('jrb.top.unsure.why'), { niveau: 'warn' }));
  if (change) figures.push(tile('outside', least(tn('jrb.top.outside', change)), t('jrb.top.outside.why')));
  // Reads and nothing done: they head the screen, rather than a count of gestures at zero.
  const readOnly = !gesture && !bad && !change && !!read;
  if (read && !readOnly) figures.push(tile('reads', least(tn('jrb.top.reads', read)), t(narrow ? 'jrb.top.reads.why.short' : 'jrb.top.reads.why')));

  const errors = items.filter((i) => i.nature === 'failed' && !i.unsure);
  const unanswered = items.find((i) => i.unsure);
  const advice: string[] = [];
  const names: string[] = [];
  const cite = (name: string) => (name && names.push(name), name);
  if (refused.length) advice.push(tn('jrb.todo.refused', refused[0][1], { actor: cite(refused[0][0]) }));
  // To check before anything is done again: the advice comes before that of the failures.
  if (unsure) advice.push(unsure === 1 && !unanswered?.target ? t('jrb.todo.unsure.unnamed') : tn('jrb.todo.unsure', unsure, { target: cite(unanswered?.target ?? '') }));
  // A failed gesture that no row lists has no target to name.
  if (failed) advice.push(failed === 1 && !errors[0]?.target ? t('jrb.todo.failed.unnamed') : tn('jrb.todo.failed', failed, { target: cite(errors[0]?.target ?? '') }));

  const nom = floor && !data.total ? t('jrb.top.unread')
    : readOnly ? least(tn('jrb.top.readOnly', read))
    : bad ? t('jrb.top.review', { gestures, n: least(count(bad)) })
    : t(floor ? 'jrb.top.cut' : 'jrb.top.fine', { gestures });
  // A hole that closed: the effects of what was done inside it were not seen, so nothing is green.
  const hole = gaps.at(-1);
  const inHole = hole && { s: stretch(hole.from / 1000, hole.to / 1000, data.to / 1000) };
  const by = t('jrb.top.by', { span: period, accounts });
  return {
    verdict: { niveau: bad ? 'warn' : floor || hole ? 'mute' : 'note', nom, texte: inHole ? `${by}, ${t('jrb.top.hole', inHole)}` : by },
    items: figures,
    advice: { texte: advice.join(' ') || (floor ? t('jrb.todo.cut') : inHole ? t('jrb.todo.hole', inHole) : t('jrb.todo.fine')), ...(names.length ? { names } : {}) },
  };
}
