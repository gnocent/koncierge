// The marks of a curve (v33, lot D4a): what the chronicle of an object says, as the marks drawn over its curves, and the piles when
// two of them are too close to be told apart. Pure: types only are imported. A mark says that something stands near a date, never
// that it caused what the curve shows.
import type { ChronicleAnswer, ChronicleItem } from './api/chronicle';
import type { Picto } from './pictos';

/** What a curve shows of the chronicle: nothing, the object itself, or the object and its neighbours (the address `marks`). */
export type MarksScope = 'none' | 'self' | 'near';

export const MARKS_SCOPES: MarksScope[] = ['none', 'self', 'near'];

/** The scope of an address; anything else is the default, `near`: the object and its neighbours at the opening (the choice validated for v33). */
export function parseMarksScope(v: string | null | undefined): MarksScope {
  return v === 'self' || v === 'none' ? v : 'near';
}

export type MarkKind = 'change' | 'gesture' | 'declared' | 'note' | 'alert' | 'operation' | 'job';

export interface Mark {
  /** Stable among the marks of one answer: its source and its identifier, or its place when it has none. */
  key: string;
  kind: MarkKind;
  /** Where it comes from: an event is dated by a reading (seen late); the others carry their own dates. */
  source: string;
  /** The type of the event, the action of the gesture, the alert, the nature of the annotation. */
  type: string;
  /** The newest bound, ms. */
  at: number;
  /** The oldest bound of a date seen late (ms), 0 for an instant. */
  from: number;
  /** On a neighbour of the object, not on the object itself. */
  near: boolean;
  count: number;
  /** Not ended at the end of the window: `at` is that end, not its own. */
  ongoing: boolean;
  actor: string;
  /** The gesture that made this change (the journal line), 0 when none. */
  gesture: number;
  /** An event: its identifier in its week's file, its old and new values, and the author it carries itself. */
  ref: number;
  details: Record<string, unknown> | undefined;
  author: string;
  object: ChronicleItem['object'];
}

/** One colour by kind, as a token of the theme with its fallback, so that the dark theme redefines it. */
export const MARK_COLOURS: Record<MarkKind, string> = {
  change: 'var(--mark-change, #f0a93b)',
  gesture: 'var(--mark-gesture, #4655d4)',
  declared: 'var(--mark-declared, #8b5cf6)',
  note: 'var(--mark-note, #0ea5c6)',
  alert: 'var(--mark-alert, #d43b3b)',
  operation: 'var(--mark-operation, #2e9468)',
  job: 'var(--mark-job, #2d4a9e)',
};

/** The pictogram at the foot of the mark. */
export const MARK_PICTOS: Record<MarkKind, Picto> = {
  change: 'configuration',
  gesture: 'gesture',
  declared: 'declared',
  note: 'annotation',
  alert: 'bell',
  operation: 'operations',
  job: 'reassign',
};

/** The kind of an element, or null for what a curve does not mark: a hole of the collection (the page says it elsewhere). */
/** A hole of the collection: the server sends it as an event whose relation is `gap` (the source is the event's). */
export const isGap = (it: Pick<ChronicleItem, 'source' | 'relation'>): boolean => it.source === 'gap' || it.relation === 'gap';

export function markKind(it: ChronicleItem): MarkKind | null {
  if (isGap(it)) return null;
  switch (it.source) {
    case 'event':
      return 'change';
    case 'gesture':
      return 'gesture';
    case 'annotation':
      return it.type === 'change' ? 'declared' : 'note';
    case 'episode':
      return 'alert';
    case 'operation':
      return 'operation';
    case 'job':
      return 'job';
    default:
      return null;
  }
}

/**
 * The marks of an answer for one scope, oldest first. A rebalancing is not a mark: a curve already shows it as a blue zone. On `self`,
 * only what stands on the object (or belongs to the cluster or the team the object is in: an annotation of those); `near` adds the neighbours.
 */
export function marksOf(ans: Pick<ChronicleAnswer, 'items'> | null | undefined, scope: MarksScope): Mark[] {
  if (!ans || scope === 'none') return [];
  const out: Mark[] = [];
  ans.items.forEach((it, i) => {
    const kind = markKind(it);
    if (!kind) return;
    // The rebalancing of a group is the blue zone of the curve; a reassignment of replicas is marked.
    if (it.source === 'event' && it.type === 'group_rebalanced') return;
    const near = !!it.relation && it.relation !== 'self' && it.relation !== 'cluster';
    if (near && scope !== 'near') return;
    out.push({
      key: it.key ?? [it.source, it.week, it.ref ?? `#${i}`].filter((x) => x !== undefined && x !== '').join(':'),
      kind,
      source: it.source,
      type: it.type ?? '',
      at: it.ts,
      from: it.ts_lo && it.ts_lo < it.ts ? it.ts_lo : 0,
      near,
      count: it.count ?? 1,
      ongoing: it.ongoing === true,
      actor: it.actor ?? '',
      gesture: it.gesture_id ?? 0,
      ref: it.ref ?? 0,
      details: it.details,
      author: it.author ?? '',
      object: it.object,
    });
  });
  return out.sort((a, b) => a.at - b.at || (a.key < b.key ? -1 : 1));
}

/** What a person announced (a declared change, a note) has a span; the rest (an event seen between two readings, an alert, an operation) is placed at its date. */
export const hasSpan = (m: Pick<Mark, 'kind' | 'at' | 'from'>): boolean => (m.kind === 'declared' || m.kind === 'note') && m.from > 0 && m.from < m.at;

/** Where a mark is placed: at the start of its span, or of what goes on (`at` is then the date of the reading), else at its date. */
export const startOf = (m: Pick<Mark, 'kind' | 'at' | 'from' | 'ongoing'>): number => (hasSpan(m) || (m.ongoing && m.from > 0) ? m.from : m.at);

/** How the date of a mark is said: an instant, "between" two readings (an event), "since" (what goes on), or "from ... to". */
export function whenKind(m: Pick<Mark, 'source' | 'at' | 'from' | 'ongoing'>): 'instant' | 'between' | 'since' | 'span' {
  if (m.ongoing) return 'since';
  if (!(m.from > 0 && m.from < m.at)) return 'instant';
  return m.source === 'event' ? 'between' : 'span';
}

/** The bounds of a pile, whatever the order of its marks: the oldest and the newest date. */
export const boundsOf = (marks: Pick<Mark, 'at'>[]): { from: number; to: number } => ({ from: Math.min(...marks.map((m) => m.at)), to: Math.max(...marks.map((m) => m.at)) });

/** A gesture is an action of the audit trail: `action.<kind>`, or `action.failed.<kind>`, `action.started.<kind>`, `action.partial.<kind>`. */
export function gestureOf(type: string): { kind: string; outcome: '' | 'failed' | 'started' | 'partial' } {
  const rest = type.replace(/^action\./, '');
  const o = /^(failed|started|partial)\.(.+)$/.exec(rest);
  return o ? { kind: o[2], outcome: o[1] as 'failed' | 'started' | 'partial' } : { kind: rest, outcome: '' };
}

/** The marks that overlap a window [from, to]: a span announced before the window and ending in it, or around it, counts. */
export const marksIn = (marks: Mark[], from: number, to: number): Mark[] => marks.filter((m) => m.at >= from && startOf(m) <= to);

/** Two marks closer than this many pixels are told apart no better than one: they make a pile. */
export const PILE_PX = 28;

export interface Pile {
  /** Position of the first mark, px. */
  x: number;
  marks: Mark[];
}

/**
 * Puts the marks in piles: a mark joins the pile of the one before it when it lies less than PILE_PX from it (the last one of the pile,
 * so that a long run of close marks is one pile, not several that touch). `xOf` gives the pixel of a date.
 */
export function pilesOf(marks: Mark[], xOf: (ms: number) => number): Pile[] {
  const piles: Pile[] = [];
  let last = -Infinity;
  for (const m of [...marks].sort((a, b) => startOf(a) - startOf(b))) {
    const x = xOf(startOf(m));
    const top = piles[piles.length - 1];
    if (top && x - last < PILE_PX) top.marks.push(m);
    else piles.push({ x, marks: [m] });
    last = x;
  }
  return piles;
}

/** The old and the new value of a change, and the key it is about: absent when the event does not carry them. Values are as the collection wrote them. */
export function valuesOf(m: Pick<Mark, 'details'>): { key: string; old: string; now: string } | null {
  const d = m.details;
  if (!d || (d.old === undefined && d.new === undefined)) return null;
  const s = (v: unknown) => (v === undefined || v === null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v));
  return { key: s(d.key), old: s(d.old), now: s(d.new) };
}

/** The most lines that an open pile lists; the others stay in Activity. */
export const PILE_LINES = 5;
