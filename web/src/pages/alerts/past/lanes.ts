// The episodes of a period as the frieze of lanes is given them: one mark each, and one row for each object. Pure: the words are given.
import type { Mark } from '../../../components/lanes/types';
import type { AlertEpisode } from '../../../lib/api/alerts';
import type { Picto } from '../../../lib/pictos';
import { measureSaid } from '../../../lib/alertMeasure.ts';
import type { t } from '../../../lib/i18n';
import { objectOfAlert } from '../../../lib/alertKinds.ts';
import { atTime, objectSaid, type Words } from '../now/top.ts';

type Key = Parameters<typeof t>[0];

const ICONS: Record<string, Picto> = { topic: 'cylinder', group: 'people', broker: 'broker', connector: 'plug', machine: 'host', rack: 'rack', cluster: 'cluster' };

const tone = (e: AlertEpisode) => (e.severity === 'severe' ? 'bad' : e.severity === 'warn' ? 'warn' : 'info');

/** A rule of the cluster is called by its own name, the others by what they watch. */
export const kindName = (e: AlertEpisode, { t }: Words): string => (e.kind === 'rule_crossed' ? e.alert.slice(e.alert.indexOf(':') + 1) : t(`alerts.kind.${e.kind}` as Key));

export const objectName = (e: AlertEpisode, words: Words): string =>
  objectSaid({ kind: e.kind, object: e.object, subject: e.subject, items: e.items, total: e.total, measures: e.measures }, words);

/** `causes`: the episodes of the cause of the moment, which what follows hangs from; `now`: the date the period is judged at. */
export function pastMarks(episodes: AlertEpisode[], causes: number[], now: number, words: Words): Mark[] {
  const { t } = words;
  const cause = new Set(causes);
  return episodes.map((e) => {
    const kind = kindName(e, words);
    const about = objectOfAlert(e);
    const on = about && about.kind !== 'cluster' ? objectName(e, words) : '';
    const text = on ? `${kind} · ${on}` : kind;
    const measure = measureSaid({ kind: e.kind, total: e.total, measures: e.measures }, on, now, words);
    const open = !e.closed;
    const title = [
      text,
      ...(measure.measured ? [measure.text] : []),
      ...(e.at_worst ? [t('apast.worst')] : []),
      `${atTime(e.opened, now)}${open ? '' : ` – ${atTime(e.closed, now)}`}`,
      ...(e.closed_by === 'rule_cut' ? [t('al.out.cut')] : e.closed_by === 'end_unknown' ? [t('al.out.unknownEnd')] : e.resolved_alone ? [t('apast.alone')] : []),
    ].join(', ');
    return {
      id: `alert:${e.id}`,
      at: e.opened,
      to: e.closed || undefined,
      open,
      tone: tone(e),
      look: e.resolved_alone ? 'alone' : undefined,
      text,
      short: kind,
      icon: ICONS[about?.kind ?? 'cluster'] ?? 'bell',
      title,
      group: { key: e.kind === 'rule_crossed' ? e.alert : e.kind, many: (n: number) => `${n} × ${kind}` },
      tie: cause.has(e.id) ? 'established' : e.follows && cause.has(e.follows.episode) ? e.follows.how : undefined,
      taken: e.taken?.at,
      silences: e.silences?.map((s) => ({ from: s.from, to: s.until, by: s.by ?? '', why: s.reason ?? '' })),
    };
  });
}

export interface ObjectRow {
  /** The kind and the name: a topic and a consumer group may share one. */
  key: string;
  name: string;
  /** How many episodes of the period are about it. */
  count: number;
  marks: Mark[];
}

export interface Rows {
  rows: ObjectRow[];
  /** The objects left over when the room is short: how many, their episodes, and the most that rang at once. */
  rest?: { objects: number; marks: Mark[]; most: number; text: string };
}

/** One row for each object, what the cause brought first, then the gravest, the open and the most repeated; `room` rows at most, the last
 *  one adding up what is left. */
export function objectRows(episodes: AlertEpisode[], marks: Mark[], room: number, now: number, words: Words): Rows {
  const by = new Map<string, ObjectRow>();
  episodes.forEach((e, i) => {
    const name = objectName(e, words);
    const key = `${objectOfAlert(e)?.kind ?? ''}:${name}`;
    const row = by.get(key) ?? { key, name, count: 0, marks: [] };
    row.count++;
    row.marks.push(marks[i]);
    by.set(key, row);
  });
  const weight = ({ marks: m }: ObjectRow) =>
    (m.some((x) => x.tie) ? 1e6 : 0) + (m.some((x) => x.open && x.tone === 'bad') ? 2e5 : 0) + (m.some((x) => x.tone === 'bad') ? 2e4 : 0) + (m.some((x) => x.open) ? 1e4 : 0) + m.length;
  const all = [...by.values()].sort((p, q) => weight(q) - weight(p) || p.name.localeCompare(q.name));
  if (all.length <= Math.max(1, room)) return { rows: all };
  const rows = all.slice(0, Math.max(0, room - 1));
  const left = all.slice(rows.length).flatMap((r) => r.marks);
  // An end counts before a beginning of the same date: two that only touch did not ring at once.
  const edges = left.flatMap((m): [number, number][] => [[m.at, 1], [m.to ?? now, -1]]).sort((p, q) => p[0] - q[0] || p[1] - q[1]);
  let n = 0;
  let most = 0;
  for (const [, step] of edges) most = Math.max(most, (n += step));
  const objects = all.length - rows.length;
  return { rows, rest: { objects, marks: left, most, text: words.tn('apast.rest', objects, { most }) } };
}


/** What is written on the bar of an episode, on the row of its object: what was measured, else what is wrong. */
export function barWords(episodes: AlertEpisode[], now: number, words: Words): Map<string, string> {
  return new Map(
    episodes.map((e) => {
      const measure = measureSaid({ kind: e.kind, total: e.total, measures: e.measures }, objectName(e, words), now, words);
      return [`alert:${e.id}`, measure.measured ? measure.text : kindName(e, words)];
    }),
  );
}

/** One line of the tall lane, and the row that adds up what is left. */
export const ROW_LINE = 17;
export const REST_ROW = 34;

export interface TallRow extends ObjectRow {
  /** Marks side by side on a line as long as they do not overlap. */
  lines: Mark[][];
  need: number;
}

/** The rows that hold in `avail` pixels of height; `x` places a date, `end` is where a bar that goes on stops. */
export function tallRows(episodes: AlertEpisode[], marks: Mark[], avail: number, x: (ms: number) => number, end: number, now: number, words: Words): { rows: TallRow[]; rest?: Rows['rest'] } {
  const right = (m: Mark) => (m.open ? end : Math.max(x(m.to!), x(m.at) + 5));
  const pack = (row: ObjectRow): TallRow => {
    const lines: Mark[][] = [];
    for (const m of [...row.marks].sort((p, q) => p.at - q.at)) {
      const free = lines.find((l) => right(l[l.length - 1]) + 2 < x(m.at));
      if (free) free.push(m);
      else lines.push([m]);
    }
    return { ...row, lines, need: Math.max(22, lines.length * ROW_LINE + 5) };
  };
  for (let room = marks.length; ; room--) {
    const cut = objectRows(episodes, marks, room, now, words);
    const rows = cut.rows.map(pack);
    if (room <= 1 || rows.reduce((s, r) => s + r.need, cut.rest ? REST_ROW : 0) <= avail) return { rows, rest: cut.rest };
  }
}
