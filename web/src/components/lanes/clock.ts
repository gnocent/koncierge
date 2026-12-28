// The clock of the frieze of lanes: three speeds when a moment is opened in a frame, one otherwise, and the hours written under it. Pure:
// no Svelte, no DOM. Dates in ms, abscissae in pixels. The rule that says whether there is a frame lives here and nowhere else.
import type { Span } from './types.ts';

const MIN = 60_000;
export const HOUR = 60 * MIN;
export const DAY = 24 * HOUR;

/** Under this period there is no frame. */
const SHORTEST = 3 * HOUR + 45 * MIN;
/** The least left after the frame, when it does not go up to now. */
const AFTER = 98;

/** The width of the frame for a drawing that wide: the screens of 1280, 1440 and 1920 pixels. */
/** Whether a period can have a frame: a screen does not ask for a moment to be opened in a shorter one. */
export const framable = (from: number, to: number, now: number): boolean => Math.min(to, now) - from >= SHORTEST;

export const lensFor = (w: number): number => (w < 1060 ? 484 : w > 1400 ? 800 : 530);

export interface Clock {
  from: number;
  to: number;
  x0: number;
  x1: number;
  /** The edges of the frame; both at `x1` without one. */
  a: number;
  b: number;
  lens: boolean;
  /** What the frame shows. */
  focus?: Span;
  x(ms: number): number;
  at(x: number): number;
  inside(ms: number): boolean;
}

export function clock(o: { from: number; to: number; now: number; focus?: Span; x0: number; x1: number; full: number }): Clock {
  const { from, x0, x1 } = o;
  const to = Math.max(from + 1, Math.min(o.to, o.now));
  const all = x1 - x0;
  const span = to - from;
  const f = o.focus && { from: Math.max(o.focus.from, from), to: Math.min(o.focus.to, to) };
  const within = (ms: number) => Math.min(to, Math.max(from, ms));
  if (!f || !framable(from, to, o.now) || f.to <= f.from || f.to - f.from > 0.4 * span) {
    const k = all / span;
    return { from, to, x0, x1, a: x1, b: x1, lens: false, x: (ms) => x0 + (within(ms) - from) * k, at: (x) => within(from + (x - x0) / k), inside: () => false };
  }
  // Seven days keep more room than one: the moment opened gives some of its own.
  const wide = Math.round(o.full * (span > 2 * DAY ? 0.88 : 1));
  const before = f.from - from;
  const after = to - f.to;
  const last = o.focus!.to >= to ? 0 : before <= 0 ? all - wide : Math.max(AFTER, ((all - wide) * after) / (before + after));
  const a = before <= 0 ? x0 : x1 - last - wide;
  const b = a + wide;
  const k = before > 0 ? (a - x0) / before : 0;
  const kl = wide / (f.to - f.from);
  const ka = after > 0 ? (x1 - b) / after : 0;
  const x = (ms: number) => {
    const t = within(ms);
    return t <= f.from ? x0 + (t - from) * k : t <= f.to ? a + (t - f.from) * kl : b + (t - f.to) * ka;
  };
  const at = (px: number) => within(px <= a ? (k ? from + (px - x0) / k : f.from) : px <= b ? f.from + (px - a) / kl : ka ? f.to + (px - b) / ka : to);
  return { from, to, x0, x1, a, b, lens: true, focus: f, x, at, inside: (ms) => ms >= f.from && ms <= f.to };
}

export interface Tick {
  at: number;
  x: number;
  /** Inside the frame: written in bold. */
  fine: boolean;
  /** A day, not an hour. */
  day: boolean;
}

/** The hours under the drawing, clear of its edges, of the frame and of the word « now » at its end. `offset`: the minutes of the local time. */
export function ticks(c: Clock, offset: (ms: number) => number = () => 0): Tick[] {
  const out: Tick[] = [];
  const span = c.to - c.from;
  const days = span > 2 * DAY;
  const each = (step: number, from: number, to: number, put: (at: number, x: number, i: number) => void) => {
    // Each mark takes the offset of its own date: the clock may change inside the window.
    const at = (ms: number) => offset(ms) * MIN;
    const first = at(from);
    for (let wall = Math.ceil((from + first) / step) * step, i = 0; ; wall += step) {
      const t = wall - at(wall - first);
      if (t >= to) break;
      if (t >= from && t + at(t) === wall) put(t, c.x(t), i++);
    }
  };
  // The pixels of one ms outside the frame, taken before it.
  const k = c.lens ? (c.focus!.from > c.from ? (c.a - c.x0) / (c.focus!.from - c.from) : (c.x1 - c.b) / (c.to - c.focus!.to || 1)) : (c.x1 - c.x0) / span;
  const step = days ? DAY : ([15 * MIN, 30 * MIN, HOUR, 2 * HOUR, 4 * HOUR, 6 * HOUR].find((s) => s * k > 52) ?? 8 * HOUR);
  each(step, c.from, c.to, (at, x, i) => {
    if (x - c.x0 < 18 || c.x1 - x < 92 || (c.lens && x > c.a - 26 && x < c.b + 26) || (days && k * step < 49 && i % 2)) return;
    out.push({ at, x, fine: false, day: days });
  });
  if (c.lens) {
    const f = c.focus!;
    const fine = [15 * MIN, 30 * MIN, HOUR].find((s) => (s * (c.b - c.a)) / (f.to - f.from) > 48) ?? 2 * HOUR;
    each(fine, f.from, f.to, (at, x) => {
      if (x - c.a > 18 && c.b - x > 18 && c.x1 - x > 92) out.push({ at, x, fine: true, day: false });
    });
  }
  return out;
}
