// What the frieze of lanes and its open lane are given on the Audit, out of the answer of `/audit/gestures`. Pure: the words are given,
// no Svelte, no DOM, no clock. The three thin lanes are not read here: they say so instead of showing nothing as calm.
import type { Cell, Focus, GestureRow, LanesData, Mark, Panel, Tone } from '../../components/lanes/types';
import type { Others } from '../../components/lanes/gestures';
import type { AuditGestureCell, AuditGestureDetail, AuditGestureRow, AuditGestures } from '../../lib/api/platform';
import type { t, tk, tn } from '../../lib/i18n';
import { gestureWords } from '../../lib/gestureWords.ts';
import type { By } from './address';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  tk: typeof tk;
  at: (ms: number) => string;
  /** The hour of a date in ms. */
  hour: (ms: number) => string;
  cluster: (id: string) => string;
  /** The account signed in: its row says so. */
  me?: string;
}

type Item = AuditGestureRow['items'][number];

const toneOf = (x: Item): Tone => (x.unsure ? 'warn' : x.failed || x.nature === 'denied' || x.nature === 'failed' ? 'refused' : x.off ? 'off' : x.nature === 'read' ? 'read' : 'person');

function mark(x: Item, row: string, words: Words): Mark {
  const { at } = words;
  const action = gestureWords(x.action, words.tk, x);
  const text = `${x.actor} ${action}`;
  return {
    id: `gesture:${x.id || x.change_id}`,
    at: x.ts,
    tone: toneOf(x),
    text,
    short: action,
    title: `${text}${x.target ? ` ${x.target}` : ''}, ${at(x.ts)}`,
    row,
  };
}

export function rowsOf(a: AuditGestures, by: By, words: Words): { rows: GestureRow[]; rest?: Others } {
  const cells = (list: AuditGestureCell[] | undefined): Cell[] => (list ?? []).map(([at, n, failed, denied, warn = 0]) => ({ at, step: a.step_ms, n, bad: failed + denied, ...(warn ? { warn } : {}) }));
  const name = (r: AuditGestureRow) => (r.kind === 'nobody' ? words.t('aub.nobody') : by === 'cluster' ? (r.key ? words.cluster(r.key) : words.t('aub.nocluster')) : by === 'actor' && r.key === words.me ? words.t('aub.you', { name: r.key }) : r.key);
  const rows = a.rows.map(
    (r): GestureRow => ({
      key: `${r.kind ?? ''}:${r.key}`,
      icon: by === 'cluster' ? 'cluster' : by === 'object' ? 'cylinder' : r.kind === 'nobody' ? 'shield' : r.kind === 'person' || !r.kind ? 'person' : 'gesture',
      name: name(r),
      total: r.total,
      bad: r.denied + r.failed,
      ...(r.unsure ? { unsure: r.unsure } : {}),
      items: r.items.map((x) => mark(x, r.key, words)),
      // Cells only where the marks do not list all that is counted.
      cells: r.total > r.items.length ? cells([...r.cells, ...(r.inner ?? [])]) : undefined,
      usual: r.usual?.map(([from, to]) => ({ from, to })),
    }),
  );
  return { rows: tied(rows, a), rest: a.rest && { n: a.rest.rows, total: a.rest.total, bad: a.rest.denied + a.rest.failed, ...(a.rest.unsure ? { unsure: a.rest.unsure } : {}), cells: cells([...a.rest.cells, ...(a.rest.inner ?? [])]) } };
}

const AROUND = 20 * 60_000;

/** The gesture the moment turns on: the right that was given, else the first thing done, else the way in. */
export function openedOf(a: AuditGestures): number | undefined {
  const m = a.moment;
  return m && (m.gives ?? m.then ?? m.entered)?.entry;
}

/** The marks of the moment that follow another one, and how surely. */
function tied(rows: GestureRow[], a: AuditGestures): GestureRow[] {
  const m = a.moment;
  if (!m) return rows;
  const step = (name: string) => {
    const entry = name === 'entered' ? m.entered?.entry : name === 'gives' ? m.gives?.entry : name === 'then' ? m.then?.entry : undefined;
    return entry === undefined ? undefined : `gesture:${entry}`;
  };
  const ties = new Map(m.links.map((l) => [step(l.to), { from: step(l.from), tie: l.link }] as const));
  return rows.map((r) => ({ ...r, items: r.items.map((x) => (ties.get(x.id)?.from ? { ...x, ...ties.get(x.id) } : x)) }));
}

/** The opened gesture, with what it changed: before and after, a line each. */
export function openedGesture(a: AuditGestures, detail: AuditGestureDetail, words: Words): { id: string; title: string; sub: string; tone: Tone; panel?: Panel } {
  const { t, tn, tk, cluster } = words;
  const item = a.rows.flatMap((r) => r.items).find((x) => x.id === detail.entry.id);
  const role = (v: string | null) => (v === null ? '–' : tk(`role.${v}`, {}, v));
  const c = detail.change;
  const rights = c?.of === 'rights';
  const panel: Panel | undefined = c?.columns?.length
    ? {
        kind: 'rows',
        rows: c.columns.map((x) => ({
          name: rights ? (x.name === 'role' ? t('aub.opened.role') : cluster(x.name)) : x.name,
          before: rights ? role(x.before) : (x.before ?? '–'),
          after: rights ? role(x.after) : (x.after ?? '–'),
          state: x.hit ? 'changed' : 'same',
        })),
        rest: c.rest ? tn('aub.others', c.rest) : undefined,
      }
    : undefined;
  return {
    id: `gesture:${detail.entry.id}`,
    title: gestureWords(detail.entry.action, words.tk, detail.entry),
    sub: `${words.hour(detail.entry.ts)}, ${t(`aub.result.${detail.result}`)}`,
    tone: item ? toneOf(item) : 'person',
    panel,
  };
}

/** The dates of the frame: the moment with a little on each side. */
export function frameOf(a: AuditGestures): { from: number; to: number } | undefined {
  const m = a.moment;
  if (!m) return undefined;
  const first = m.refused_from ?? m.entered?.at ?? m.from;
  const last = m.then?.at ?? m.gives?.at ?? m.entered?.at ?? m.to;
  // A step taken hours later would leave no frame: it is then drawn around the way in.
  const near = last - first <= 0.3 * (a.to - a.from) ? last : (m.gives?.at ?? m.entered?.at ?? first);
  return { from: first - AROUND, to: near + AROUND };
}

/** The frame, the opened gesture in it. */
export function focusOf(a: AuditGestures, opened: { id: string; title: string; sub: string; tone: Tone } | undefined): Focus | undefined {
  const m = a.moment;
  const frame = frameOf(a);
  if (!m || !frame || !opened) return undefined;
  return { kind: 'gesture', id: opened.id, ...frame, at: m.entered?.at ?? m.from, icon: 'gesture', title: opened.title, sub: opened.sub, tone: opened.tone };
}

export function lanesData(a: AuditGestures, past: boolean, words: Words, focus?: Focus, around?: Pick<LanesData['lanes'], 'alerts' | 'events' | 'operations'>, gaps: LanesData['gaps'] = []): LanesData {
  const unread = { total: null, why: words.t('aub.lane.later'), items: [] };
  return {
    from: a.from,
    to: a.to,
    now: a.to,
    past,
    gaps,
    focus,
    lanes: { alerts: around?.alerts ?? unread, events: around?.events ?? unread, operations: around?.operations ?? unread, gestures: { total: a.total, items: [] } },
  };
}
