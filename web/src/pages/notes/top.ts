// The verdict, the figures, the pill, the advice and what is opened by default on the Notes screen. Pure: the words are given. It reads
// `summary`, the objects and the notes of the board; a level that is not judged is never said « all is well ».
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { BoardNote, NoteObject, NotesBoard } from '../../lib/api/flow';
import { count } from '../../lib/groupSay.ts';
import type { Lu } from './address.ts';
import { goneByName } from './grid.ts';

export interface Words {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
}

const levelOf = (o: NoteObject) => o.level ?? 'calm';
const toldOf = (o: NoteObject) => o.told ?? 'none';

/** The first object with nothing written: an alert, else a critical one. */
export const hole = (objects: NoteObject[]): NoteObject | undefined =>
  objects.find((o) => levelOf(o) === 'alert' && toldOf(o) === 'none') ?? objects.find((o) => levelOf(o) === 'critical' && toldOf(o) === 'none');

export function topline({ board, narrow, filtered, mute, words }: { board: NotesBoard; narrow: boolean; /** The search narrows the objects. */ filtered: boolean; /** The cluster no longer answers: what was read is old. */ mute?: boolean; words: Words }): {
  verdict: Verdict;
  items: Indicateur[];
  etat: { niveau: 'ok' | 'warn' | 'bad' | 'mute'; texte: string };
} {
  const { t, tn } = words;
  const s = board.summary;
  const a = s.alerts_untold;
  const c = s.critical_untold;
  const known = !!board.levels_known;
  const tile = (id: string, valeur: string, libelle: string, more: Partial<Indicateur> = {}): Indicateur => ({ id, testid: `notes-ind-${id}`, valeur, libelle, ...more });

  const marked = board.objects.filter((o) => levelOf(o) !== 'calm').length;
  let verdict: Verdict = a
    ? { niveau: 'bad', nom: t('fi.top.untold', { n: count(a) }), texte: tn('fi.top.ofAlerts', s.alerts, { n: count(s.alerts) }) }
    : c
      ? { niveau: 'warn', nom: tn('fi.top.critical', c, { n: count(c) }), texte: known ? t('fi.top.noAlertUntold') : t('fi.top.unjudgedWhy') }
      : !known
        ? { niveau: 'mute', nom: t('fi.top.unjudged'), texte: t('fi.top.unjudgedWhy') }
        : !s.notes
          ? { niveau: 'mute', nom: t('fi.etat.empty'), texte: marked ? tn('fi.top.marked', marked, { n: count(marked) }) : t('fi.top.markedNone') }
          : { niveau: 'ok', nom: t('fi.top.written'), texte: filtered ? t('fi.top.markedAll') : marked ? tn('fi.top.marked', marked, { n: count(marked) }) : t('fi.top.markedNone') };

  let etat: { niveau: 'ok' | 'warn' | 'bad' | 'mute'; texte: string } = !s.notes
    ? { niveau: 'mute', texte: t('fi.etat.empty') }
    : a
      ? { niveau: 'bad', texte: t('fi.etat.alerts', { n: count(a) }) }
      : c
        ? { niveau: 'warn', texte: tn('fi.etat.critical', c, { n: count(c) }) }
        : known
          ? { niveau: 'ok', texte: t('fi.etat.written') }
          : { niveau: 'mute', texte: t('fi.etat.unknown') };

  // Nothing is well while the cluster is silent or the deletions are not read: what was read as wrong stays said.
  if (mute || board.gone_unknown) {
    if (verdict.niveau === 'ok') verdict = { niveau: 'mute', nom: t(mute ? 'fi.top.silent' : 'fi.top.goneNotRead'), texte: t(mute ? 'fi.top.silentWhy' : 'fi.top.goneUnknown') };
    if (etat.niveau === 'ok') etat = { niveau: 'mute', texte: t('fi.etat.unknown') };
  }

  const kept = board.gone_unknown ? t('fi.top.goneUnknown') : board.gone_days ? tn('fi.top.kept', board.gone_days, { n: count(board.gone_days) }) : undefined;
  const items = [
    ...(a && c ? [tile('critical', tn('fi.top.criticals', c, { n: count(c) }), t('fi.top.criticalsToo'), { niveau: 'warn' })] : []),
    ...(s.stale
      ? [tile('stale', `${board.gone_unknown ? '≥ ' : ''}${tn('fi.top.stale', s.stale, { n: count(s.stale) })}`, t(narrow ? 'fi.top.staleShort' : 'fi.top.staleWhy'), { niveau: 'warn', ...(kept ? { bulle: kept } : {}) })]
      : board.gone_unknown
        ? [tile('stale', t('fi.top.notRead'), t('fi.top.deletions'), { niveau: 'mute', bulle: kept })]
        : []),
    tile('notes', tn('fi.top.notes', s.notes, { n: count(s.notes) }), tn('fi.top.speaks', s.notes, { objects: tn('fi.top.objects', s.told, { n: count(s.told) }), total: count(s.objects) })),
    ...(s.general ? [tile('general', tn('fi.top.general', s.general, { n: count(s.general) }), t('fi.top.noObject'))] : []),
    tile('modified', tn('fi.top.changed', s.changed_14d, { n: count(s.changed_14d) }), t('fi.top.in14'), s.notes ? { bulle: t('fi.top.freshness', { n: count(s.changed_14d), total: count(s.notes), pct: Math.round((100 * s.changed_14d) / s.notes) }) } : {}),
  ].slice(0, 5);
  return { verdict, items, etat };
}

/** None at a past date: there is nothing to do about it. `opened` is the note read, `mute` a cluster that no longer answers. */
export function advice({ board, writes, past, mute, opened, words, names = [] }: { board: NotesBoard; writes: boolean; past: boolean; mute: boolean; opened?: BoardNote; words: Words; names?: string[] }): string | null {
  const { t } = words;
  if (past) return null;
  if (mute) return t('fi.advice.wait');
  const cite = (name: string) => (names.push(name), name);
  if (opened?.stale) return opened.stale.kind === 'gone' ? t('fi.advice.gone', { name: cite(opened.stale.name) }) : t('fi.advice.moved');
  const h = hole(board.objects);
  if (!board.summary.notes) {
    const alert = h && levelOf(h) === 'alert' ? h : undefined;
    if (alert) return t(writes ? 'fi.advice.first' : 'fi.advice.askAlert', { name: cite(alert.name) });
    if (!h) return board.levels_known && !board.gone_unknown ? t('fi.advice.firstCalm') : null;
  }
  if (!h) return board.levels_known && !board.gone_unknown ? t('fi.advice.nothing') : null;
  const alerting = levelOf(h) === 'alert';
  const key = writes ? (alerting ? 'writeAlert' : 'writeCritical') : alerting ? 'askAlert' : 'askCritical';
  return t(`fi.advice.${key}`, { name: cite(h.name) });
}

/** The note to open for an object: the latest saved of those still true, else the first. */
function noteFor(ids: number[] | undefined, notes: BoardNote[]): number | null {
  const own = notes.filter((n) => ids?.includes(n.id));
  const good = own.filter((n) => !n.stale).sort((a, b) => b.updated - a.updated);
  return (good[0] ?? own[0])?.id ?? null;
}

/**
 * The object and the note opened. Those of the address; with a note alone, the first object it speaks of (none for a general one);
 * without either, the first object that counts and has a note up to date, else the first with nothing written, else any documented one.
 */
export function choose(lu: Lu | null, note: number | null, board: NotesBoard): { lu: Lu | null; note: number | null } {
  const all = [...board.objects.map((o) => ({ lu: { kind: o.kind, name: o.name } as Lu, o, notes: o.notes })), ...goneByName(board.gone ?? []).map((g) => ({ lu: { kind: 'gone', name: g.name } as Lu, o: undefined, notes: g.notes }))];
  const found = lu && all.find((x) => x.lu.kind === lu.kind && x.lu.name === lu.name);
  if (found) return { lu: found.lu, note: note !== null && board.notes.some((n) => n.id === note) ? note : noteFor(found.notes, board.notes) };
  if (note !== null && board.notes.some((n) => n.id === note)) return { lu: all.find((x) => x.notes?.includes(note))?.lu ?? null, note };
  const written = all.filter((x) => x.o && toldOf(x.o) === 'ok');
  const counts = written.find((x) => levelOf(x.o!) === 'alert') ?? written.find((x) => levelOf(x.o!) === 'critical');
  const empty = hole(board.objects);
  const pick = counts ?? (empty ? all.find((x) => x.o === empty) : written[0]) ?? all[0];
  return pick ? { lu: pick.lu, note: noteFor(pick.notes, board.notes) } : { lu: null, note: null };
}
