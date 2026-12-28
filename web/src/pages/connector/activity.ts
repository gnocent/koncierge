// The drawing of the activity of one connector over the period of the foot: a lane by task, the gestures gathered, what waits and its age.
// Pure: the lanes, the marks and the curves are given (`lib/connectHistory.ts`), no Svelte, no DOM, no clock. Dates are Unix ms.
import type { CurvePoint } from '../../lib/api';
import type { Lane, Mark } from '../../lib/connectHistory';
import { ageTone } from '../../lib/connectSay.ts';

/** The columns of a day; another period has its own (`lib/period.ts`). */
export const CELLS = 96;

export type Look = 'ok' | 'bad' | 'off' | 'warn' | 'none';

export interface Stretch { from: number; to: number; look: Look; /** What the history holds there (`Seg.cls`). */ cls: string; /** Why nothing is known there. */ reason?: string }

export interface ActivityLane {
  id: string;
  /** Absent for the connector itself, drawn when it has no task. */
  task?: number;
  worker?: string;
  stretches: Stretch[];
  /** Its state at the end of the period; null when it is not read there. */
  state: string | null;
  /** Failed at the end of the period: since when, within the period. */
  failedSince?: number;
}

export interface Gesture { at: number; n: number; red: boolean; icon: Mark['icon']; say: string; line: string }

export interface Activity {
  lanes: ActivityLane[];
  gestures: Gesture[];
  /** The most waiting in each cell of the period, and the oldest age; null when not measured. */
  lag: (number | null)[];
  ages: (number | null)[];
  /** When the connector was deleted, if within the period: nothing is drawn after. */
  deleted?: number;
}

const LOOKS: Record<string, Look> = { RUNNING: 'ok', FAILED: 'bad', PAUSED: 'off', STOPPED: 'off', UNASSIGNED: 'warn', RESTARTING: 'warn' };
/** A stretch that ends this close to the end of the period still holds. */
export const HOLDS = 90_000;
const SAID = 5;

/** The colour of the unread count: that of the age of the oldest message, none when it is in time or not known. */
export function waitingTone(behind: number | undefined): '' | 'warn' | 'bad' {
  const tone = ageTone(behind);
  return tone === 'warn' || tone === 'bad' ? tone : '';
}

export function laneOf(lane: Lane, to: number): ActivityLane {
  const stretches: Stretch[] = lane.segs.map((s) => ({ from: s.from, to: s.to, cls: s.cls, reason: s.reason, look: LOOKS[s.state ?? ''] && !['unknown', 'gap', 'notloaded'].includes(s.cls) ? LOOKS[s.state!] : 'none' }));
  const last = lane.segs.at(-1);
  const state = last && last.to >= to - HOLDS && stretches.at(-1)!.look !== 'none' ? (last.state ?? null) : null;
  let failedSince: number | undefined;
  if (state === 'FAILED') {
    for (let i = lane.segs.length - 1; i >= 0 && lane.segs[i].state === 'FAILED'; i--) failedSince = lane.segs[i].from;
  }
  return { id: lane.id, task: lane.task, worker: lane.worker, stretches, state, failedSince };
}

/** The narrowest a stretch is drawn, in pixels: fifteen days hold a minute of failure in a twentieth of one. */
const SEEN = 3;
/** From the one that may be covered to the one that never is. */
const RANK: Look[] = ['ok', 'none', 'off', 'warn', 'bad'];

/** The bars of a lane, `x` the abscissa of a date: every stretch of the period is drawn, a short one over the long ones beside it. */
export function bars(stretches: Stretch[], from: number, to: number, x: (ms: number) => number): { s: Stretch; x: number; width: number }[] {
  return stretches
    .filter((s) => s.to > from && s.from < to)
    .map((s) => {
      const width = Math.max(SEEN, x(s.to) - x(s.from) - 0.5);
      return { s, width, x: Math.min(x(s.from), x(to) - width) };
    })
    .sort((a, b) => RANK.indexOf(a.s.look) - RANK.indexOf(b.s.look));
}

/** Marks closer than a 48th of the period are one, said together. */
export function gather(marks: Mark[], from: number, to: number): Gesture[] {
  const near = (to - from) / 48;
  const groups: Mark[][] = [];
  for (const m of [...marks].sort((a, b) => a.at - b.at)) {
    const g = groups.at(-1);
    if (g && m.at - g[0].at < near) g.push(m);
    else groups.push([m]);
  }
  return groups.map((g) => ({
    at: g[0].at, n: g.length, red: g.some((m) => m.red), icon: (g.find((m) => m.red) ?? g[0]).icon, line: g.at(-1)!.line,
    say: [...g.slice(0, SAID).map((m) => m.say), ...(g.length > SAID ? [`+${g.length - SAID}`] : [])].join('\n'),
  }));
}

/** The largest value of each of the `n` cells of [from, to]; points are in Unix seconds. */
export function cellsOf(points: CurvePoint[] | undefined, from: number, to: number, n = CELLS): (number | null)[] {
  const out: (number | null)[] = Array(n).fill(null);
  for (const p of points ?? []) {
    const i = Math.floor(((p.t * 1000 - from) / (to - from)) * n);
    if (i >= 0 && i < n && p.v !== null) out[i] = Math.max(out[i] ?? 0, p.v);
  }
  return out;
}

/** The connector has a lane beside its tasks only when it holds what none of them does: a failure written before the whole history, or a
 *  state of its own (a restart caught half-way) over a stretch where no task was in it. */
function tells(connector: Lane, tasks: Lane[]): boolean {
  return connector.segs.some((s) => s.cls.startsWith('partial-') || (s.cls !== 'RUNNING' && LOOKS[s.cls] !== undefined && !tasks.some((l) => l.segs.some((x) => x.cls === s.cls && x.from < s.to && x.to > s.from))));
}

export function activity({ lanes, marks, lag, behind, from, to, cols, deletedAt }: { lanes: Lane[]; marks: Mark[]; lag?: CurvePoint[]; behind?: CurvePoint[]; from: number; to: number; cols?: number; deletedAt?: number }): Activity {
  const tasks = lanes.filter((l) => l.task !== undefined);
  const deleted = deletedAt !== undefined && deletedAt >= from && deletedAt <= to ? deletedAt : undefined;
  return {
    lanes: (tasks.length ? [...lanes.filter((l) => l.task === undefined && tells(l, tasks)), ...tasks] : lanes).map((l) => laneOf(l, to)),
    gestures: gather(marks, from, to),
    lag: cellsOf(lag, from, to, cols),
    ages: cellsOf(behind, from, to, cols),
    deleted,
  };
}
