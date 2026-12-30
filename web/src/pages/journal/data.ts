// What the frieze of lanes is given on the Journal of a cluster: the three thin lanes of `/chronicle/lanes`, and the rows of the open
// one out of `/chronicle/gestures`. Pure: the words are given, no Svelte, no DOM, no clock.
import type { Others } from '../../components/lanes/gestures.ts';
import type { Cell, Effect, GestureRow, LanesData, Mark, Tone } from '../../components/lanes/types';
import type { GestureOpened, GesturesAnswer, Leaders } from '../../lib/api/chronicle';
import { gestureWords } from '../../lib/gestureWords.ts';
import type { Picto } from '../../lib/pictos';
import type { LaneWords } from '../events/data';

type Line = [number, number, number, number, number?]; // [at, total, failed, denied, unsure]
export interface Gesture { id: number; change_id?: string; ts: number; actor: string; action: string; target?: string; leaders?: Leaders; off?: boolean; nature: 'gesture' | 'read' | 'denied' | 'failed' | 'change'; failed?: boolean; unsure?: boolean }
export interface RowsRead extends GesturesAnswer {
  from: number;
  to: number;
  step_ms: number;
  rows: { key: string; kind?: 'person' | 'program' | 'outside' | 'nobody'; total: number; denied: number; failed: number; unsure?: number; cells: Line[]; items: Gesture[] }[];
  rest?: { rows: number; total: number; denied: number; failed: number; unsure?: number; cells: Line[] };
}

const OBJECT_ICON: Record<string, Picto> = { topics: 'messages', groups: 'people', brokers: 'broker', alerts: 'bell', access: 'person', connect: 'plug', schemas: 'schema', koncierge: 'gesture' };
const PERSON_ICON: Record<string, Picto> = { person: 'person', program: 'gesture', outside: 'fence', nobody: 'person' };

const toneOf = (x: Gesture): Tone =>
  x.nature === 'change' ? 'outside' : x.unsure ? 'warn' : x.failed || x.nature === 'denied' || x.nature === 'failed' ? 'refused' : x.nature === 'read' ? 'read' : x.off ? 'off' : 'person';

/** `data`: the lanes as the screen of the events makes them; `at`: how a date is said. */
export function journalData(data: LanesData, g: RowsRead, byObject: boolean, at: (ms: number) => string, words: LaneWords, me?: string): { data: LanesData; rows: GestureRow[]; rest?: Others } {
  const { tk } = words;
  const cells = (list: Line[]): Cell[] => list.map(([at, n, failed, denied, warn = 0]) => ({ at, step: g.step_ms, n, bad: failed + denied, ...(warn ? { warn } : {}) }));
  const mark = (x: Gesture): Mark => {
    const action = gestureWords(x.action, tk, x);
    const text = byObject || x.nature === 'change' ? `${x.actor ? `${x.actor} ` : ''}${action}` : action;
    return {
      id: `gesture:${x.id || x.change_id}`,
      at: x.ts,
      tone: toneOf(x),
      text,
      short: action,
      title: `${x.actor} ${action}${x.target ? ` ${x.target}` : ''}, ${at(x.ts)}`,
    };
  };
  const rows = g.rows.map((r): GestureRow => ({
    key: r.key,
    icon: (byObject ? OBJECT_ICON[r.key] : PERSON_ICON[r.kind ?? 'person']) ?? 'gesture',
    name: byObject ? tk(`jrb.row.${r.key}`, {}, r.key) : r.kind === 'outside' ? words.t('jrb.row.outside') : r.kind === 'nobody' ? words.t('jrb.row.nobody') : r.key === me ? words.t('aub.you', { name: r.key }) : r.key,
    total: r.total,
    bad: r.denied + r.failed,
    ...(r.unsure ? { unsure: r.unsure } : {}),
    items: r.items.map(mark),
    cells: cells(r.cells),
  }));
  const rest = g.rest && { n: g.rest.rows, total: g.rest.total, bad: g.rest.denied + g.rest.failed, ...(g.rest.unsure ? { unsure: g.rest.unsure } : {}), cells: cells(g.rest.cells) };
  // The journal opens no moment: what the server counted inside one goes back with the rest.
  const events = data.lanes.events;
  return {
    data: {
      ...data,
      focus: undefined,
      lanes: {
        ...data.lanes,
        events: { ...events, cells: [...(events.cells ?? []), ...(events.inner ?? [])], inner: undefined },
        gestures: { total: g.total, items: [] },
      },
    },
    rows,
    rest,
  };
}

/** What the chosen gesture was followed by: the marks of the frieze, tied to its own, and the same said in words. A refusal or a failure has
 *  no effect to look for. `label`: the words of a type of event. */
export function effectsOf(d: GestureOpened, label: (type: string) => string, words: LaneWords): { marks: Effect[]; said: string } | undefined {
  if (d.result === 'denied' || d.result === 'failed') return undefined;
  const { t } = words;
  const from = `gesture:${d.entry.id}`;
  const types = new Map<string, { at: number; n: number; warn: boolean }>();
  for (const e of d.effects ?? []) {
    const x = types.get(e.type) ?? { at: e.ts, n: 0, warn: false };
    types.set(e.type, { at: Math.min(x.at, e.ts), n: x.n + 1, warn: x.warn || e.severity !== 'info' });
  }
  const marks: Effect[] = [
    ...[...types].map(([type, x]): Effect => ({ id: `effect:${type}`, at: x.at, text: x.n > 1 ? `${label(type)} ×${x.n}` : label(type), tone: x.warn ? 'warn' : 'good', from })),
    ...(d.closed ?? []).map((c): Effect => ({ id: `closed:${c.id}`, at: c.to, text: t('jrb.effect.closed', { alert: c.alert }), tone: 'good', from })),
  ];
  const seen = marks.map((m) => m.text);
  const missing = d.effects_why === 'not_followed' ? t('jrb.effect.unfollowed') : d.effects_why === 'cut' ? t('jrb.effect.cut') : d.effects === undefined ? t('jrb.effect.pending') : undefined;
  if (missing) {
    if (d.effects_why !== 'not_followed') marks.push({ id: 'effect:unseen', at: d.entry.ts, text: missing, tone: 'unknown', from });
    seen.push(missing);
  }
  if (d.partial || (d.effects_total ?? 0) > (d.effects?.length ?? 0)) seen.push(t('jrb.effect.more'));
  return { marks, said: seen.join(', ') || t('jrb.effect.none') };
}

/** The rows cut to what failed: the server has no such filter, its rows count it apart. */
export function onlyFailed(g: RowsRead): RowsRead {
  const cells = (list: Line[]): Line[] => list.flatMap(([at, , failed, , unsure = 0]) => (failed + unsure ? [[at, failed + unsure, failed, 0, ...(unsure ? [unsure] : [])] as Line] : []));
  const rows = g.rows.filter((r) => r.failed || r.unsure).map((r) => ({ ...r, total: r.failed + (r.unsure ?? 0), denied: 0, items: r.items.filter((x) => x.failed || x.nature === 'failed'), cells: cells(r.cells) }));
  const rest = g.rest?.failed || g.rest?.unsure ? { ...g.rest, total: g.rest.failed + (g.rest.unsure ?? 0), denied: 0, cells: cells(g.rest.cells) } : undefined;
  return { ...g, total: rows.reduce((n, r) => n + r.total, rest?.total ?? 0), rows, rest };
}

export interface Column { from: number; to: number; n: number; bad: number; unsure?: number; daily: boolean }

/** How many gestures over time, all rows together: a column a day beyond two days, else an hour. `utc`: the days are those of UTC. */
export function history(g: RowsRead, utc = false): Column[] {
  const daily = g.to - g.from > 2 * 86_400_000;
  const by = new Map<number, Column>();
  for (const [at, n, failed, denied, unsure] of [...g.rows, ...(g.rest ? [g.rest] : [])].flatMap((r) => r.cells)) {
    const start = new Date(at);
    if (utc) start.setUTCHours(daily ? 0 : start.getUTCHours(), 0, 0, 0);
    else start.setHours(daily ? 0 : start.getHours(), 0, 0, 0);
    const end = new Date(start);
    if (!daily) end.setTime(end.getTime() + 3_600_000);
    else if (utc) end.setUTCDate(end.getUTCDate() + 1);
    else end.setDate(end.getDate() + 1);
    const c = by.get(start.getTime()) ?? { from: Math.max(g.from, start.getTime()), to: Math.min(g.to, end.getTime()), n: 0, bad: 0, daily };
    c.n += n;
    c.bad += failed + denied;
    if (unsure) c.unsure = (c.unsure ?? 0) + unsure;
    by.set(start.getTime(), c);
  }
  return [...by.values()].sort((p, q) => p.from - q.from);
}
