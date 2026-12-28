// The history of a connector of Kafka Connect, as the screen draws it: the lanes of the frise, the marks of the gestures and of the
// changes above it, the lines of the journal, the sentence that sums it up. Pure: it reads the answer of the history route and
// nothing else. A date is Unix ms.
import type { ConnectHistory, ConnectHistoryItem, ConnectRecurrence, ConnectSegment } from './api';
import { dateTime, duration, shortDate, timeOfDay } from './format';
import { t, tk, type Key } from './i18n';
import type { Band } from './period';

/** The class of a stretch of a lane: a state, or what is not known of the period. */
export type SegClass = string;

export interface FriseSeg {
  from: number;
  to: number;
  cls: SegClass;
  /** The state it says, for the bubble; empty for a stretch that is not known. */
  state?: string;
  /** The connector's lane only: its own state, when `state` says that of a failed task. */
  own?: string;
  worker?: string;
  reason?: string;
}

export interface Lane {
  id: string;
  /** The task, none for the connector itself. */
  task?: number;
  /** The worker of the last stretch seen. */
  worker?: string;
  segs: FriseSeg[];
}

const NOT_KNOWN = new Set(['unknown', 'gap', 'notloaded']);
/** Whether a class is a state of Connect (drawn in its colour), and not a stretch that is not known or partial. */
export const isState = (cls: SegClass) => !NOT_KNOWN.has(cls) && !cls.startsWith('partial');

function clip(s: ConnectSegment, from: number, to: number): [number, number] | null {
  const a = Math.max(s.from, from);
  const b = Math.min(s.to, to);
  return b > a ? [a, b] : null;
}

/** The lanes of the frise over [from, to]: the connector, then each task that the stretches name, oldest first. */
export function lanesOf(h: Pick<ConnectHistory, 'segments'>, from: number, to: number): Lane[] {
  const connector: Lane = { id: 'connector', segs: [] };
  const tasks = new Map<number, Lane>();
  for (const s of h.segments) {
    for (const x of s.tasks ?? []) if (!tasks.has(x.id)) tasks.set(x.id, { id: `task:${x.id}`, task: x.id, segs: [] });
  }
  for (const s of h.segments) {
    const r = clip(s, from, to);
    if (!r || s.kind === 'absent') continue;
    const [a, b] = r;
    switch (s.kind) {
      case 'state':
        // The connector is failed when it or one of its tasks is: the line says how it stands, the lines of its tasks say which.
        const failed = s.state === 'FAILED' || !!s.tasks?.some((x) => x.state === 'FAILED');
        connector.segs.push({ from: a, to: b, cls: failed ? 'FAILED' : s.state || 'unknown', state: failed ? 'FAILED' : s.state, own: s.state, worker: s.worker });
        connector.worker = s.worker || connector.worker;
        for (const [id, lane] of tasks) {
          const x = s.tasks?.find((y) => y.id === id);
          if (!x) continue;
          lane.segs.push({ from: a, to: b, cls: x.state || 'unknown', state: x.state, worker: x.worker });
          lane.worker = x.worker || lane.worker;
        }
        break;
      case 'partial':
        // Before the whole history: the failures were written, the tasks and the rest were not.
        connector.segs.push({ from: a, to: b, cls: s.state === 'FAILED' ? 'partial-bad' : 'partial-ok', state: s.state });
        for (const lane of tasks.values()) lane.segs.push({ from: a, to: b, cls: 'unknown' });
        break;
      default: {
        const cls = s.kind === 'not_loaded' ? 'notloaded' : s.kind;
        connector.segs.push({ from: a, to: b, cls, reason: s.reason });
        for (const lane of tasks.values()) lane.segs.push({ from: a, to: b, cls, reason: s.reason });
      }
    }
  }
  return [connector, ...[...tasks.values()].sort((x, y) => (x.task ?? 0) - (y.task ?? 0))];
}

/** Whether the connector was running, with all its tasks, over the whole of [from, to] (the frise holds nothing else there): only then can it be said that it ran with nothing to tell. */
export function ranThroughout(h: Pick<ConnectHistory, 'segments'>, from: number, to: number): boolean {
  let covered = 0;
  for (const s of h.segments) {
    const r = clip(s, from, to);
    if (!r) continue;
    if (s.kind !== 'state' || s.state !== 'RUNNING' || s.tasks?.some((x) => x.state !== 'RUNNING')) return false;
    covered += r[1] - r[0];
  }
  return covered >= to - from;
}

/** The share of the window that a date is at, in percent, kept between 0 and 100. */
export const place = (at: number, from: number, to: number) => Math.min(100, Math.max(0, ((at - from) / (to - from)) * 100));

/** The stretches where the connector or a task is in a state, as the bands of a curve (Unix seconds): the failed ones, and the paused ones. */
export function bandsOf(lane: Lane, now: number, say: (state: string) => string): Band[] {
  const out: Band[] = [];
  for (const s of lane.segs) {
    if (s.cls !== 'FAILED' && s.cls !== 'PAUSED') continue;
    const open = s.to >= now - 1000;
    out.push({ from: Math.round(s.from / 1000), to: open ? undefined : Math.round(s.to / 1000), open, title: say(s.cls) });
  }
  return out;
}

// --- the lines of the journal ---------------------------------------------------------------------------------------------------

/** The filters of the journal. */
export type JournalKind = 'all' | 'fail' | 'gest' | 'chg';

/** A pictogram of a mark or of a line: what kind of thing it is. */
export type MarkIcon = 'claim' | 'caution' | 'severe' | 'gear' | 'reassign';

export interface KeyChange {
  key: string;
  before?: string;
  after?: string;
  masked?: boolean;
}

export interface JournalLine {
  key: string;
  at: number;
  /** The uncertainty of the date, when it is one: the reading before and this one. */
  between?: [number, number];
  cat: Exclude<JournalKind, 'all'>;
  icon: MarkIcon;
  /** What happened, in a sentence. */
  title: string;
  /** More of it, in a line. */
  sub?: string;
  /** Who did it, in words, and the entry of the audit trail when there is one to link to. */
  author?: string;
  audit?: number;
  /** How a restart ended. */
  result?: { kind: string; text: string };
  /** The gesture that Connect refused. */
  refused?: boolean;
  /** The trace of a failure, whole (4 KiB at most), and its start per task when the whole is not there. */
  trace?: string;
  traceCut?: boolean;
  /** The whole trace was cut at 4 KiB: its size before. */
  traceSize?: number;
  /** The keys of a change of configuration. */
  changes?: KeyChange[];
  added?: string[];
  removed?: string[];
  more?: number;
  type: string;
  /** The task and the worker the event names, when it does. */
  task?: number;
  worker?: string;
  /** Who made it: koncierge, koncierge_unsure, outside, none_seen or unknown; none for what nobody made (a failure, a gap). */
  by?: string;
}

const str = (v: unknown) => (typeof v === 'string' ? v : '');
const num = (v: unknown) => (typeof v === 'number' ? v : undefined);

/** A state in words; one that is not known is told as it comes. */
export const stateWord = (s: string) => tk(`connect.state.${s}`, {}, s);

const ACTIONS: Record<string, Key> = {
  'connector.restart': 'connect.j.act.restart',
  'task.restart': 'connect.j.act.task',
  'connector.pause': 'connect.j.act.pause',
  'connector.resume': 'connect.j.act.resume',
  'connector.stop': 'connect.j.act.stop',
  'connector.offsets': 'connect.j.act.offsets',
  'connector.config': 'connect.j.act.config',
  'connector.create': 'connect.j.act.create',
  'connector.delete': 'connect.j.act.delete',
};

function actionWord(action: string, task?: number): string {
  const k = ACTIONS[action];
  return k ? t(k, { id: String(task ?? '') }) : action;
}

/** Whether a change is a gesture of Koncierge, or may be (a write whose answer was lost). */
const gestureBy = (it: Pick<ConnectHistoryItem, 'by'>) => it.by === 'koncierge' || it.by === 'koncierge_unsure';

/** Who made a change, in words (never a name for what Koncierge did not do). */
export function authorOf(it: Pick<ConnectHistoryItem, 'by' | 'actor' | 'type' | 'details'>): string | undefined {
  switch (it.by) {
    case 'koncierge':
      return it.actor ? t('connect.by.koncierge', { who: it.actor }) : t('connect.by.konciergeBare');
    case 'koncierge_unsure':
      return t('connect.by.konciergeUnsure');
    case 'outside':
      return t('connect.by.outside');
    case 'unknown':
      return t('connect.by.unknown');
    case 'none_seen':
      return t(it.details?.worker_moved ? 'connect.by.noneSeen.moved' : 'connect.by.noneSeen.same');
    default:
      return undefined;
  }
}

function resultOf(r: ConnectHistoryItem['result']): JournalLine['result'] {
  if (!r) return undefined;
  switch (r.kind) {
    case 'held':
      return { kind: 'held', text: t('connect.result.held') };
    case 'relapse':
      return { kind: 'relapse', text: t('connect.result.relapse', { n: String(Math.max(1, Math.round((r.after_ms ?? 0) / 60_000))) }) };
    case 'observing':
      return { kind: 'observing', text: t('connect.result.observing') };
    case 'gesture_lost':
      return { kind: 'gesture_lost', text: t('connect.result.lost') };
    default:
      return { kind: 'gesture_failed', text: t('connect.result.failed') };
  }
}

/** The moves of a change of state, in words. */
function movesText(d: Record<string, unknown> | undefined): string {
  const moved = (d?.moved as { task?: number; from: string; to: string; worker_from?: string; worker_to?: string }[] | undefined) ?? [];
  return moved
    .map((m) => {
      const who = m.task === undefined ? t('connect.j.connector') : t('connect.j.task', { id: String(m.task) });
      const state = m.from && m.to && m.from !== m.to ? `${stateWord(m.from)} → ${stateWord(m.to)}` : m.to ? stateWord(m.to) : '';
      const worker = m.worker_from !== undefined || m.worker_to !== undefined ? t('connect.j.worker', { from: m.worker_from || '–', to: m.worker_to || '–' }) : '';
      return `${who} : ${[state, worker].filter(Boolean).join(', ')}`;
    })
    .join(' ; ');
}

/** The lines of the journal from the answer of the route, newest first; the stretches without answer are lines of their own. */
export function journalOf(h: Pick<ConnectHistory, 'items' | 'gaps'>, from: number, to: number): JournalLine[] {
  const lines: JournalLine[] = [];
  h.items.forEach((it, i) => {
    if (it.at < from || it.at > to) return;
    const d = it.details;
    const moves = (d?.moved as { task?: number; worker_to?: string }[] | undefined) ?? [];
    const failedTasks = ((d?.tasks as { id: number }[] | undefined) ?? []).map((x) => x.id);
    const task = it.task ?? (failedTasks.length === 1 ? failedTasks[0] : moves.length === 1 ? moves[0].task : undefined);
    const worker = str(d?.worker_id) || str(d?.worker) || moves.map((m) => m.worker_to).filter(Boolean).pop() || undefined;
    const base: Pick<JournalLine, 'key' | 'at' | 'type' | 'author' | 'audit' | 'by' | 'task' | 'worker'> = { key: `${it.kind}:${it.type}:${it.at}:${i}`, at: it.at, type: it.type, author: authorOf(it), audit: it.audit_id, by: it.by, task, worker };
    const between: [number, number] | undefined = it.read_lo && it.read_hi && it.read_hi - it.read_lo > 1000 ? [it.read_lo, it.read_hi] : undefined;
    const result = resultOf(it.result);
    if (it.kind === 'gesture') {
      lines.push({ ...base, cat: 'gest', icon: it.failed ? 'severe' : 'claim', title: it.failed ? t('connect.j.gestureFailed', { what: actionWord(it.action ?? it.type, it.task) }) : actionWord(it.action ?? it.type, it.task), result, refused: it.failed });
      return;
    }
    const gesture = it.action ? actionWord(it.action, it.task) : undefined;
    switch (it.type) {
      case 'connector.failed': {
        const tasks = ((d?.tasks as { id: number }[] | undefined) ?? []).map((x) => x.id);
        const n = num(d?.failed_tasks) ?? 0;
        const title = tasks.length ? t('connect.j.failed.tasks', { ids: tasks.join(', ') }) : n > 0 ? t('connect.j.failed.some') : t('connect.j.failed.connector');
        const sub: string[] = [];
        const relapse = num(d?.relapse_after_ms);
        if (relapse !== undefined) sub.push(t('connect.j.failed.relapse', { n: String(Math.max(1, Math.round(relapse / 60_000))) }));
        if (d?.same_trace === true) sub.push(t('connect.j.failed.same'));
        if (d?.same_trace === false) sub.push(t('connect.j.failed.other'));
        const full = str(d?.trace_full);
        lines.push({ ...base, between, cat: 'fail', icon: 'severe', title, sub: sub.join(' · ') || undefined, trace: full || str(d?.trace) || undefined, traceCut: !full && !!d?.trace, traceSize: full ? num(d?.trace_size) : undefined });
        return;
      }
      case 'connector.recovered': {
        const moved = d?.worker_moved === true;
        const failedFor = num(d?.failed_for_ms);
        const sub = [failedFor ? t('connect.j.recovered.after', { d: duration(failedFor) }) : '', moved ? t('connect.j.recovered.moved') : ''].filter(Boolean).join(' · ');
        lines.push({ ...base, between, cat: 'gest', icon: it.by === 'koncierge' ? 'claim' : 'caution', title: gesture ? `${gesture} : ${t('connect.j.recovered')}` : t('connect.j.recovered'), sub: sub || undefined, result });
        return;
      }
      case 'connector.config_changed': {
        const changes = (d?.changed as KeyChange[] | undefined) ?? [];
        const added = (d?.added as string[] | undefined) ?? [];
        const removed = (d?.removed as string[] | undefined) ?? [];
        const keys = [...changes.map((c) => c.key), ...added, ...removed];
        lines.push({
          ...base, between, cat: gestureBy(it) ? 'gest' : 'chg', icon: 'gear',
          title: t('connect.j.config', { keys: keys.slice(0, 3).join(', ') + (keys.length > 3 ? ` +${keys.length - 3}` : '') }),
          changes, added, removed, more: num(d?.more),
        });
        return;
      }
      case 'connector.created':
        lines.push({ ...base, between, cat: gestureBy(it) ? 'gest' : 'chg', icon: it.by === 'koncierge' ? 'claim' : 'caution', title: t('connect.j.created'), sub: str(d?.type) ? t(`connect.type.${str(d?.type)}` as Key) : undefined });
        return;
      case 'connector.deleted':
        lines.push({ ...base, between, cat: gestureBy(it) ? 'gest' : 'chg', icon: it.by === 'koncierge' ? 'claim' : 'caution', title: t('connect.j.deleted') });
        return;
      default: {
        // connector.state_changed
        const text = movesText(d);
        const workerOnly = ((d?.moved as { from: string; to: string }[] | undefined) ?? []).every((m) => m.from === m.to);
        lines.push({
          ...base, between, cat: gestureBy(it) ? 'gest' : 'chg', icon: workerOnly ? 'reassign' : it.by === 'koncierge' ? 'claim' : 'caution',
          title: gesture ?? (workerOnly ? t('connect.j.reassigned') : t('connect.j.stateChanged')), sub: text || undefined, result,
        });
      }
    }
  });
  for (const g of h.gaps) {
    if (g.to < from || g.from > to) continue;
    lines.push({ key: `gap:${g.from}`, at: g.to, between: [g.from, g.to], cat: 'chg', icon: 'caution', title: g.reason === 'not_read' ? t('connect.j.gapNotRead', { d: duration(g.duration_ms) }) : t('connect.j.gap', { d: duration(g.duration_ms) }), sub: t(g.reason === 'not_read' ? 'connect.j.gapNotReadWhy' : (`connect.gapWhy.${g.reason}` as Key), {}), type: 'connect.gap' });
  }
  return lines.sort((a, b) => b.at - a.at);
}

/** How many lines each filter holds. */
export function counts(lines: JournalLine[]): Record<JournalKind, number> {
  return { all: lines.length, fail: lines.filter((l) => l.cat === 'fail').length, gest: lines.filter((l) => l.cat === 'gest').length, chg: lines.filter((l) => l.cat === 'chg').length };
}

// --- the marks above the frise ---------------------------------------------------------------------------------------------------

export interface Mark {
  at: number;
  icon: MarkIcon;
  /** What the bubble says: the date and the line. */
  say: string;
  red: boolean;
  line: string;
}

/** The marks of the frise: a gesture of Koncierge, a change that no gesture of Koncierge explains, a relapse or a refused gesture, a change of the configuration. */
export function marksOf(lines: JournalLine[]): Mark[] {
  return lines
    .filter((l) => l.cat !== 'fail')
    .map((l) => ({
      at: l.at,
      icon: l.icon,
      red: l.icon === 'severe' || l.result?.kind === 'relapse',
      line: l.key,
      say: [dateTime(l.at, true), l.title, l.author, l.result?.text].filter(Boolean).join(' · '),
    }));
}

// --- the sentence that sums it up -------------------------------------------------------------------------------------------------

/** The last failure of the window, and how it ended. */
export function lastFailure(h: Pick<ConnectHistory, 'items'>, state: string): { at: number; what: string; issue: string } | undefined {
  const items = [...h.items].sort((a, b) => a.at - b.at);
  const i = items.map((x) => x.type).lastIndexOf('connector.failed');
  if (i < 0) return undefined;
  const f = items[i];
  const tasks = ((f.details?.tasks as { id: number }[] | undefined) ?? []).map((x) => x.id);
  const what = tasks.length ? t('connect.j.failed.tasksLower', { ids: tasks.join(', ') }) : t('connect.j.failed.connectorLower');
  const back = items.slice(i + 1).find((x) => x.type === 'connector.recovered');
  let issue: string;
  if (!back) issue = state === 'FAILED' || tasks.length ? t('connect.sum.still') : '';
  else if (back.by === 'koncierge') {
    const r = resultOf(back.result);
    issue = [t('connect.sum.restartedBy', { who: back.actor || '' }), r?.text].filter(Boolean).join(', ');
  } else issue = authorOf(back) ?? '';
  return { at: f.at, what, issue };
}

/** Since when the history is whole, in words: the first reading, or the plain fact that nothing is known before it. */
export function sinceText(h: Pick<ConnectHistory, 'complete_from' | 'journal_from' | 'observed_since'>): string {
  if (h.complete_from > 0) return t('connect.sum.complete', { date: shortDate(h.complete_from) });
  return t('connect.sum.reading');
}

// --- the map of recurrences (figure E1, 5) -----------------------------------------------------------------------------------

/** How dark a cell is: none, one failure, two or three, four or more. */
export const cellLevel = (n: number): 0 | 1 | 2 | 3 => (n <= 0 ? 0 : n === 1 ? 1 : n <= 3 ? 2 : 3);

export const dayWord = (d: number) => t(`connect.rec.day.${d}` as Key);

const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
const HOUR = 3_600_000;

export interface RecurrenceCalendarDay {
  /** The day in the zone of the server, YYYY-MM-DD. */
  key: string;
  /** Its first instant, to open the journal at this day. */
  at: number;
  n: number;
  gap: boolean;
  /** Before the journal begins: not seen, which is neither "no failure" nor a gap of readings. */
  off: boolean;
}

export interface RecurrenceView {
  /** day (1 to 7) and hour to the failures counted. */
  cell: Map<string, RecurrenceCell>;
  /** The cells (day-hour) where a period without reading fell: a failure may have been missed there. */
  hatched: Set<string>;
  /** The days of the 13 weeks, oldest first, grouped by week (seven at most, Monday first). */
  weeks: RecurrenceCalendarDay[][];
}
type RecurrenceCell = ConnectRecurrence['cells'][number];

export const cellKey = (day: number, hour: number) => `${day}-${hour}`;

/** The cells and the days of the map, in the zone of the server: what is hatched is a period with no reading, never "no failure". */
export function recurrenceView(r: ConnectRecurrence): RecurrenceView {
  const cell = new Map(r.cells.map((c) => [cellKey(c.day, c.hour), c]));
  const format = (timeZone?: string) => new Intl.DateTimeFormat('en-US', { timeZone, weekday: 'short', hour: '2-digit', hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit' });
  // A zone the browser does not know (the server may say "Local" when it has no TZ): the zone of the browser, never an error.
  const f = (() => {
    try {
      return format(r.zone);
    } catch {
      return format();
    }
  })();
  const parts = (ms: number) => {
    const o: Record<string, string> = {};
    for (const p of f.formatToParts(ms)) o[p.type] = p.value;
    return { day: WEEKDAYS.indexOf(o.weekday) + 1, hour: Number(o.hour), key: `${o.year}-${o.month}-${o.day}` };
  };
  const hatched = new Set<string>();
  const days = new Map<string, RecurrenceCalendarDay & { dow: number }>();
  const inGap = (a: number, b: number) => r.gaps.some((g) => g.from < b && g.to > a);
  for (let h = Math.floor(r.from / HOUR) * HOUR; h < r.to; h += HOUR) {
    const p = parts(h);
    const gap = inGap(h, h + HOUR);
    if (gap) hatched.add(cellKey(p.day, p.hour));
    const d = days.get(p.key) ?? { key: p.key, at: Math.max(h, r.from), n: 0, gap: false, off: false, dow: p.day };
    d.gap ||= gap;
    days.set(p.key, d);
  }
  // Counted by the dates the server rendered (every failure), not by the 20 newest instants of a cell.
  for (const x of r.dates ?? []) {
    const d = days.get(x.date);
    if (d) d.n = x.n;
  }
  const from = r.journal_from_date;
  for (const d of days.values()) d.off = from ? d.key < from : true;
  const weeks: RecurrenceCalendarDay[][] = [];
  for (const d of days.values()) {
    if (!weeks.length || d.dow === 1) weeks.push([]);
    weeks[weeks.length - 1].push(d);
  }
  return { cell, hatched, weeks };
}

/** The sentence of the map: the cell seen in the most different weeks, or why there is none. */
export function recurrenceSentence(r: ConnectRecurrence): string {
  if (!r.cells.length) return t('connect.rec.none', { weeks: r.weeks });
  const s = r.strongest;
  const c = s && r.cells.find((x) => x.day === s.day && x.hour === s.hour);
  if (!s || !c) return t('connect.rec.noHabit');
  return t('connect.rec.sum', { day: dayWord(s.day), from: s.hour, to: (s.hour + 1) % 24, n: c.n, weeks: c.weeks, total: r.weeks });
}

/** The day to open the journal at, for a failure: the window of 24 h around it, at the present when that is not yet over. */
export function journalAt(ms: number, now: number): number | null {
  const to = ms + 12 * HOUR;
  return to >= now ? null : to;
}

/** The bubble of the hour of an event that Koncierge did not see happen: the two readings that frame it. A gesture of Koncierge has its exact hour, and a gap is not an event. */
export function seenBetween(l: Pick<JournalLine, 'between' | 'by' | 'type'>): string | undefined {
  if (!l.between || l.by === 'koncierge' || l.type === 'connect.gap') return undefined;
  return t('connect.j.between', { from: timeOfDay(l.between[0], true), to: timeOfDay(l.between[1], true) });
}
