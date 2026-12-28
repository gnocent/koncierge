// The layout of the frieze of lanes: the height of each lane, the alerts gathered into the lines its thin lane has room for, and the side
// of a bar its words go to. Pure. The words that depend on the room are said by the component, from what a line counts.
import type { LaneKey, LanesData, Mark, Tone } from './types.ts';

export const ORDER: LaneKey[] = ['alerts', 'events', 'operations', 'gestures'];
/** Over the lanes, where the frame says its hours; without a frame, `TOP_BARE`: no empty band. */
export const TOP = 30;
export const TOP_BARE = 10;
export const GAP = 8;
/** Under the lanes: the hours. */
export const UNDER = 38;
/** One line of the thin lane of alerts. */
export const LINE = 18;
/** The room of the box of a cause that stands on the thin lane of alerts, over its lines. */
export const BOX = 48;

export interface LanePlace {
  y: number;
  h: number;
}

/** The open lane takes what the three thin ones leave. */
export function heights(data: LanesData, open: LaneKey, H: number, top = TOP, short = false): Record<LaneKey, LanePlace> {
  const alerts = data.lanes.alerts.items;
  const tied = alerts.filter((m) => m.tie);
  const operation = data.focus?.kind === 'operation';
  const thin: Record<LaneKey, number> = {
    alerts: operation ? (alerts.length ? 48 : 40) : alerts.length ? Math.min(H > 700 ? 156 : 100, 12 + LINE * gather(alerts, Infinity).length) : 40,
    events: 60,
    operations: 46,
    gestures: 40,
  };
  if (open === 'gestures') {
    thin.events = 54;
    thin.alerts = data.focus?.kind === 'gesture' && tied.length ? 30 + LINE * new Set(tied.map((m) => m.text)).size : 40;
  }
  // A low window: the thin lanes give their room to the open one.
  if (short && H < 480) {
    thin.alerts = open === 'gestures' ? thin.alerts : Math.min(thin.alerts, 48);
    thin.events = Math.min(thin.events, 44);
    thin.operations = 34;
    thin.gestures = 30;
  }
  if (data.focus?.row === 'alerts') thin.alerts += BOX;
  const small = ORDER.filter((k) => k !== open).reduce((s, k) => s + thin[k], 0);
  const tall = Math.max(0, H - top - UNDER - GAP * 3 - small);
  let y = top;
  return Object.fromEntries(
    ORDER.map((k) => {
      const h = k === open ? tall : thin[k];
      const place = { y, h };
      y += h + GAP;
      return [k, place];
    }),
  ) as Record<LaneKey, LanePlace>;
}

export interface Line {
  marks: Mark[];
  from: number;
  /** Absent while one of them still rings. */
  to?: number;
  open: boolean;
  tone: Tone;
  /** How many it stands for, and how many of them still ring. */
  n: number;
  ringing: number;
  /** `one`: a mark alone; `group`: those of one `group.key`; `rest`: what is added up, `others` when nothing ties it to the cause. */
  kind: 'one' | 'group' | 'rest';
  others: boolean;
}

const count = (m: Mark) => m.count ?? 1;
const weight = (l: Line) => (l.tone === 'bad' ? 4 : 0) + (l.open ? 2 : 0);
const GRAVITY: Tone[] = ['bad', 'warn'];

function line(marks: Mark[], kind: Line['kind'], others = false): Line {
  const open = marks.some((m) => m.open);
  return {
    marks,
    from: Math.min(...marks.map((m) => m.at)),
    to: open ? undefined : Math.max(...marks.map((m) => m.to ?? m.at)),
    open,
    tone: GRAVITY.find((t) => marks.some((m) => m.tone === t)) ?? marks[0].tone,
    n: marks.reduce((s, m) => s + count(m), 0),
    ringing: marks.reduce((s, m) => s + (m.open ? count(m) : 0), 0),
    kind,
    others,
  };
}

/** What a line added up counts. `alone`: nothing else is drawn apart, so what it holds is « alerts », not « others ». */
export function counted(l: Line, alone: boolean) {
  const what = alone ? ('lanes.alerts' as const) : ('lanes.others' as const);
  const state = !l.ringing ? ('closed' as const) : l.ringing === l.n ? ('allOpen' as const) : ('open' as const);
  return { key: `${what}.${state}` as const, n: state === 'open' ? l.ringing : l.n, total: l.n };
}

/** The height of the whole drawing whose open lane is `need` high. */
export function fitted(data: LanesData, open: LaneKey, top: number, need: number, short = false): number {
  // Twice: the thin lane of alerts is lower on a low drawing.
  let H = 2000;
  for (let i = 0; i < 2; i++) H += need - heights(data, open, H, top, short)[open].h;
  return H;
}

/** The lines of the thin lane: what is not tied to the cause is added up first; then what followed, what repeats on one line, the gravest
 *  first; what does not fit in `room` lines is added up in the last one. Where nothing is tied, every mark is what followed. */
export function gather(marks: Mark[], room: number): Line[] {
  const some = marks.some((m) => m.tie);
  const old = some ? marks.filter((m) => !m.tie) : [];
  const groups = new Map<string, Mark[]>();
  for (const m of some ? marks.filter((m) => m.tie) : marks) {
    const key = m.group ? `${m.group.key}|${m.tone}|${!!m.open}` : m.id;
    groups.set(key, [...(groups.get(key) ?? []), m]);
  }
  const all = [...groups.values()].map((l) => line(l, l.length > 1 ? 'group' : 'one')).sort((p, q) => weight(q) - weight(p) || p.from - q.from);
  const out = old.length ? [line(old, old.length > 1 ? 'rest' : 'one', true)] : [];
  const fit = Math.max(1, room - out.length);
  if (all.length <= fit) return [...out, ...all];
  const kept = all.slice(0, fit - 1);
  return [...out, ...kept, line(all.slice(fit - 1).flatMap((l) => l.marks), 'rest')];
}

/** Labels that would touch are said as one, over all they stand for; `say` writes the label of a group. */
export function apart<T, L extends { tx: number; tw: number }>(items: T[], say: (group: T[]) => L, clear = 4): { group: T[]; label: L }[] {
  const out = items.map((i) => ({ group: [i], label: say([i]) }));
  for (;;) {
    out.sort((p, q) => p.label.tx - q.label.tx);
    const k = out.findIndex((o, i) => i > 0 && o.label.tx < out[i - 1].label.tx + out[i - 1].label.tw + clear);
    if (k < 0) return out;
    const group = [...out[k - 1].group, ...out[k].group];
    out.splice(k - 1, 2, { group, label: say(group) });
  }
}

/** Where an arrow, Home or End takes the keyboard from the mark `i`: along its line, or to the line above or below, the nearest in time.
 *  Marks a few pixels apart in height are one line. Undefined for any other key. */
export function step(at: { x: number; y: number }[], i: number, key: string): number | undefined {
  if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(key)) return;
  const lines: number[][] = [];
  let last = -Infinity;
  for (const k of at.map((_, k) => k).sort((p, q) => at[p].y - at[q].y)) {
    if (at[k].y - last > 9) lines.push([]);
    lines[lines.length - 1].push(k);
    last = at[k].y;
  }
  const n = lines.findIndex((l) => l.includes(i));
  const mine = [...lines[n]].sort((p, q) => at[p].x - at[q].x);
  const j = mine.indexOf(i);
  if (key === 'ArrowLeft') return mine[Math.max(0, j - 1)];
  if (key === 'ArrowRight') return mine[Math.min(mine.length - 1, j + 1)];
  if (key === 'Home') return mine[0];
  if (key === 'End') return mine[mine.length - 1];
  const other = lines[Math.max(0, Math.min(lines.length - 1, n + (key === 'ArrowDown' ? 1 : -1)))];
  return other.reduce((best, k) => (Math.abs(at[k].x - at[i].x) < Math.abs(at[best].x - at[i].x) ? k : best));
}

export interface Words {
  x: number;
  anchor: 'start' | 'end';
  /** The pixels the words have there. */
  room: number;
}

/** Where the words of a bar from `x` to `to` go: in it when it is wide enough, else before it or after it; inside the frame when the bar
 *  only runs through it from too near its edge. `need`: the width of the words; `own`: a bar that followed the cause is written before it
 *  only when there is no room at all after it (it opened just now). */
export function place(o: { x: number; to: number; need: number; x0: number; x1: number; lens?: { a: number; b: number }; own?: boolean }): Words {
  const { x, to, need, x0, x1, lens } = o;
  const wide = to - x;
  const before = wide < need && x1 - to < (o.own ? 60 : need) && x - x0 > need;
  if (before) {
    // Neither do they cross its left edge from the inside: they are cut there, unless the bar or what follows it has more room.
    const room = x - (lens && x > lens.a ? Math.max(x0, lens.a + 5) : x0) - 7;
    if (room >= Math.min(need, Math.max(wide - 12, x1 - to - 6))) return { x: x - 7, anchor: 'end', room };
  }
  if (wide <= need && wide <= 110) return { x: to + 6, anchor: 'start', room: x1 - to - 6 };
  if (lens && x < lens.a && to > lens.a + 110 && lens.a - x - 12 < need) return { x: lens.a + 8, anchor: 'start', room: Math.min(lens.b, to) - lens.a - 8 };
  // The words do not cross an edge of the frame.
  const end = !lens || x >= lens.b ? to : Math.min(x < lens.a ? lens.a : lens.b, to);
  return { x: x + 7, anchor: 'start', room: end - x - 12 };
}
