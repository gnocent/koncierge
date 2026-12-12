// The events as a frieze (v34, EV-1): one line for each object, a mark for each group of the journal at its instant (shape: what kind
// of event, colour: how serious, ×N: how many it sums up), and the gaps of the log of the metadata, which are not events but stretches
// where nothing was seen. Pure, the bounds given (nothing reads the clock); it imports nothing at run time (lib/events pulls the
// language, which needs the Svelte compiler): the spec reads it with no browser.
import type { EventGroup } from './api';

/** What the event is about: an alert, a configuration, a leadership, an operation of the machines. */
export type EventGenre = 'alert' | 'config' | 'leader' | 'operation';

export const EVENT_GENRES: EventGenre[] = ['alert', 'config', 'leader', 'operation'];

const LEADER = ['leader_changed', 'quorum_leader_changed'];
const OPERATION = ['reassignment_started', 'reassignment_finished', 'replicas_changed', 'broker_joined', 'broker_left', 'broker_restarted', 'broker_release_changed', 'offsets_rewound', 'offsets_removed'];
const CONFIG = [
  'topic_created',
  'topic_deleted',
  'topic_config_changed',
  'partitions_added',
  'broker_config_changed',
  'broker_log_dirs_changed',
  'quorum_voters_changed',
  'group_created',
  'group_deleted',
  'acl_added',
  'acl_removed',
  'connector.created',
  'connector.deleted',
  'connector.config_changed',
  'schema.registered',
  'schema.deleted',
  'schema.level_changed',
  'schema.mode_changed',
];

/** The genre of a kind of event; what is neither of the others (a replica out, a group that moves, a failed capture) is an alert. */
export function genreOf(type: string): EventGenre {
  if (LEADER.includes(type)) return 'leader';
  if (OPERATION.includes(type)) return 'operation';
  if (CONFIG.includes(type)) return 'config';
  return 'alert';
}

/** A stretch of the log of the metadata where nothing was seen: a hole, not a calm. */
export const isGap = (g: { type: string; count: number }) => g.type === 'metadata_log_gap' && g.count === 1;

/** The key of a group, as the page tells its lines apart: an exact group and a group of a capture can fall on one date and type. */
export const groupKey = (g: { ts_lo: number; ts_hi: number; type: string }) => `${g.ts_hi}:${g.type}${g.ts_lo !== 0 && g.ts_lo === g.ts_hi ? ':exact' : ''}`;

export interface FriezeMark {
  /** The key of the group, as `groupKey` writes it. */
  id: string;
  /** Where it falls on the period, in %. */
  pct: number;
  /** The instant of the group. */
  at: number;
  type: string;
  genre: EventGenre;
  severity: EventGroup['severity'];
  /** How many events the group sums up: above one, the mark carries ×N. */
  count: number;
}

export interface FriezeLine {
  /** The object of the line. */
  subject: string;
  marks: FriezeMark[];
}

export interface FriezeGap {
  left: number;
  width: number;
  from: number;
  to: number;
}

export interface FriezeTick {
  pct: number;
  at: number;
}

export interface EventsFrieze {
  from: number;
  to: number;
  ticks: FriezeTick[];
  /** The lines, in the order the objects first appear in the groups (newest first). */
  lines: FriezeLine[];
  gaps: FriezeGap[];
  /** How many groups are drawn as marks (the gaps are not). */
  marks: number;
}

const clamp = (v: number) => Math.max(0, Math.min(100, v));

/** The frieze of the groups read over [from, to], the groups newest first as the API gives them. */
export function eventsFriezeOf(groups: EventGroup[], from: number, to: number): EventsFrieze {
  const span = Math.max(1, to - from);
  const pct = (at: number) => clamp(((at - from) / span) * 100);
  const byObject = new Map<string, FriezeLine>();
  const gaps: FriezeGap[] = [];
  let marks = 0;
  for (const g of groups) {
    if (isGap(g)) {
      const [left, right] = [pct(g.ts_lo), pct(g.ts_hi)];
      gaps.push({ left, width: Math.max(0.4, right - left), from: g.ts_lo, to: g.ts_hi });
      continue;
    }
    let line = byObject.get(g.subject);
    if (!line) byObject.set(g.subject, (line = { subject: g.subject, marks: [] }));
    line.marks.push({ id: groupKey(g), pct: pct(g.ts_hi), at: g.ts_hi, type: g.type, genre: genreOf(g.type), severity: g.severity, count: g.count });
    marks++;
  }
  const ticks = [0, 25, 50, 75, 100].map((p) => ({ pct: p, at: Math.round(from + (span * p) / 100) }));
  return { from, to, ticks, lines: [...byObject.values()], gaps, marks };
}

/** A landmark of the period, a dashed line across the lines: where the trouble began, where the machines were moved. */
export interface FriezeRef {
  kind: 'incident' | 'reassign';
  pct: number;
  at: number;
}

/** The two landmarks of the groups read over [from, to]: the first group that is severe, the first reassignment that started (the oldest of each, the groups newest first). */
export function landmarksOf(groups: EventGroup[], from: number, to: number): FriezeRef[] {
  const span = Math.max(1, to - from);
  const oldest = (keep: (g: EventGroup) => boolean) => groups.filter((g) => !isGap(g) && keep(g)).reduce<EventGroup | undefined>((o, g) => (!o || g.ts_hi < o.ts_hi ? g : o), undefined);
  const out: FriezeRef[] = [];
  const [first, moved] = [oldest((g) => g.severity === 'severe'), oldest((g) => g.type === 'reassignment_started')];
  for (const [kind, g] of [['incident', first], ['reassign', moved]] as const) if (g) out.push({ kind, at: g.ts_hi, pct: clamp(((g.ts_hi - from) / span) * 100) });
  return out.sort((a, b) => a.at - b.at);
}
