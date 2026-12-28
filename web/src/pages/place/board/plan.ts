// How racks, machines and brokers share the room of the board: pure geometry, from the width, the height and the
// numbers of each. The racks go in a grid; in each, the machines and then their brokers take the columns that make
// the largest boxes, up to the size a box can use.

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}
export interface PlanRack {
  name: string;
  machines: { name: string; brokers: number[] }[];
}
export type TilePlace = Box & { id: number };
export type MachinePlace = Box & { name: string; /** Height of its head. */ head: number; tiles: TilePlace[] };
export type RackPlace = Box & { name: string; /** Height of the foot that says what a stop costs; 0 when there is no room. */ strip: number; machines: MachinePlace[] };

/** A tile told in full, with its figures; below, only its number and its drawing. */
export const isBig = (t: Box) => t.w >= 130 && t.h >= 150;

/** The size of a broker: under `low` it is only squeezed (a box that has not all its height keeps `short` of width), over `top` it is only stretched. */
export const BOX = { low: { w: 132, short: 160, h: 216 }, top: { w: 260, h: 250 } };
/** The gaps, from the tightest to the widest. */
export const GAPS = { brokers: [6, 20], inMachine: [6, 20], machines: [8, 24], inRack: [14, 24], racks: [12, 32], above: [0, 8], below: [4, 14] };
const SIDE = 14;
/** Height of the head of a rack, and of its foot. */
export const HEAD = 34;
export const STRIP = 30;

type Gaps = Record<keyof typeof GAPS, number>;
export const clamp = (v: number, a: number, b: number) => Math.max(a, Math.min(b, v));
const mix = (f: number, [a, b]: number[]) => a + f * (b - a);
export const gapsAt = (f: number) => Object.fromEntries(Object.entries(GAPS).map(([k, v]) => [k, mix(f, v)])) as Gaps;

/** How many times their size the three small drawings of a box are: they grow with its width, up to twice. */
export const zoom = (w: number) => clamp(((w - 22) / 3 - 8) / 35, 1, 2);
/** The height a box of that width can use: it grows with its small drawings, never for its curve. */
export const tallest = (w: number) => BOX.top.h + 24 * (zoom(w) - 1);

/**
 * The places between `top` and `bottom` of a drawing `width` wide; under 600, the racks go one below the other.
 * A box has a size that fits it, which it does not pass: the room to spare goes between the boxes, then around them.
 * `under` is kept at the foot of each box for what a page adds there.
 */
export function plan(racks: PlanRack[], { width, top, bottom, under = 0 }: { width: number; top: number; bottom: number; under?: number }): RackPlace[] {
  const n = racks.length;
  if (!n) return [];
  const cols = width < 600 ? 1 : n <= 4 ? n : n <= 9 ? 3 : 4;
  const rows = Math.ceil(n / cols);
  const roomW = width - 2 * SIDE;
  const roomH = bottom - top;
  const low = BOX.low.h + under;
  const high = BOX.top.h + under;
  const strip = (roomH - (rows - 1) * GAPS.racks[0]) / rows > 250 ? STRIP : 0;
  const below = (g: Gaps) => (strip ? g.below : 10);
  // The room of one broker, for an arrangement and a set of gaps.
  type Way = { mc: number; mr: number; tc: number; tr: number; head: number };
  const wide = (a: Way, g: Gaps) => (((roomW - (cols - 1) * g.racks) / cols - 2 * g.inRack - (a.mc - 1) * g.machines) / a.mc - 2 * g.inMachine - (a.tc - 1) * g.brokers) / a.tc;
  const deep = (a: Way, g: Gaps) => (((roomH - (rows - 1) * g.racks) / rows - HEAD - g.above - below(g) - strip - (a.mr - 1) * g.machines) / a.mr - a.head - g.above - g.inMachine - (a.tr - 1) * g.brokers) / a.tr;
  // The columns that make the largest boxes. When they would be taller than a box can use, they are chosen again for a box of its own shape: between two choices as good, the one whose box is wider by a fifth, else the one with the fewer rows.
  type Pick = Way & { s: number; w: number; h: number };
  const tight = gapsAt(0);
  const pick = (machines: number[], taller: boolean): Pick => {
    const m = machines.length;
    const per = Math.max(1, ...machines);
    let out: Pick | null = null;
    for (let mc = 1; mc <= m; mc++)
      for (let tc = 1; tc <= per; tc++) {
        const mr = Math.ceil(m / mc);
        const tr = Math.ceil(per / tc);
        const mh = ((roomH - (rows - 1) * GAPS.racks[0]) / rows - HEAD - below(tight) - strip - (mr - 1) * GAPS.machines[0]) / mr;
        const a = { mc, mr, tc, tr, head: mh > 130 ? 28 : 21 };
        const w = wide(a, tight);
        const h = deep(a, tight);
        const s = (taller ? Math.min(w / 0.7, high, h) : Math.min(w / 0.5, h)) * Math.sqrt(per / (tc * tr)) * (m / (mc * mr)) ** 2;
        const better = () => {
          const x = Math.min(w, BOX.top.w);
          const y = Math.min(out!.w, BOX.top.w);
          return x > y * 1.2 || (y <= x * 1.2 && mr * tr < out!.mr * out!.tr);
        };
        if (w > 0 && h > 0 && (!out || s > out.s + 0.5 || (taller && s > out.s - 0.5 && better()))) out = { ...a, s, w, h };
      }
    // No room at all: everything in a row.
    out ??= { mc: m, mr: 1, tc: per, tr: 1, head: 21, s: 0, w: 1, h: 1 };
    return !taller && out.h > high ? pick(machines, true) : out;
  };
  const picks = racks.map((r) => pick(r.machines.map((m) => m.brokers.length), false));
  // The width to spare goes half to the box and half to the gaps, until each has all it can use; the height goes to the box first. One set of gaps for the whole drawing.
  const loose = gapsAt(1);
  const across = Math.min(...picks.map((a) => {
    const then = wide(a, loose);
    const least = Math.min(a.w, mix(clamp((a.h - low) / (high - low), 0, 1), [BOX.low.short, BOX.low.w]));
    return clamp((a.w - Math.min(BOX.top.w, (a.w + least) / 2)) / (a.w - then), 0, 1);
  }));
  const down = Math.min(across, ...picks.map((a) => clamp((a.h - low) / Math.max(1, a.h - deep(a, loose)), 0, 1)));
  const g = gapsAt(across);
  const v = gapsAt(down);
  let size = picks.map((a) => {
    const w = Math.max(1, Math.min(BOX.top.w, wide(a, g)));
    return { w, h: Math.max(1, Math.min(tallest(w) + under, deep(a, v))) };
  });
  if (across > 0) {
    const same = { w: Math.min(...size.map((s) => s.w)), h: Math.min(...size.map((s) => s.h)) };
    size = size.map(() => same);
  }
  // What is left goes around: the same on both sides, a third above and two thirds below.
  const need = picks.map((a, i) => {
    const { w, h } = size[i];
    const mw = a.tc * w + (a.tc - 1) * g.brokers + 2 * g.inMachine;
    const mh = a.head + v.above + a.tr * h + (a.tr - 1) * v.brokers + v.inMachine;
    return { mw, mh, w: a.mc * mw + (a.mc - 1) * g.machines, h: a.mr * mh + (a.mr - 1) * v.machines };
  });
  const rw = Math.max(...need.map((b) => b.w)) + 2 * g.inRack;
  const rh = Math.max(...need.map((b) => b.h)) + HEAD + v.above + below(v) + strip;
  const left = SIDE + (roomW - cols * rw - (cols - 1) * g.racks) / 2;
  const first = top + Math.max(0, roomH - rows * rh - (rows - 1) * v.racks) / 3;
  return racks.map((rack, i) => {
    const a = picks[i];
    const { w, h } = size[i];
    const b = need[i];
    const x = left + (i % cols) * (rw + g.racks);
    const y = first + Math.floor(i / cols) * (rh + v.racks);
    const mx = x + (rw - b.w) / 2;
    const my = y + HEAD + v.above + (rh - HEAD - v.above - below(v) - strip - b.h) / 3;
    const machines = rack.machines.map((m, j) => {
      const x1 = mx + (j % a.mc) * (b.mw + g.machines);
      const y1 = my + Math.floor(j / a.mc) * (b.mh + v.machines);
      const tiles = m.brokers.map((id, t) => ({ id, x: x1 + g.inMachine + (t % a.tc) * (w + g.brokers), y: y1 + a.head + v.above + Math.floor(t / a.tc) * (h + v.brokers), w, h }));
      return { name: m.name, x: x1, y: y1, w: b.mw, h: b.mh, head: a.head, tiles };
    });
    return { name: rack.name, x, y, w: rw, h: rh, strip, machines };
  });
}

/** The racks that answer a filter: a rack by its name, else its machines by theirs, else the broker of that number (« 9 », or « broker 9 » as it is written on its line). */
export function filterRacks(racks: PlanRack[], q: string): PlanRack[] {
  const s = q.trim().toLowerCase();
  if (!s) return racks;
  const number = s.replace(/^broker\s+/, '');
  return racks.flatMap((r) => {
    if (r.name.toLowerCase().includes(s)) return [r];
    const machines = r.machines.flatMap((m) => {
      if (m.name.toLowerCase().includes(s)) return [m];
      const brokers = m.brokers.filter((id) => String(id) === number);
      return brokers.length ? [{ name: m.name, brokers }] : [];
    });
    return machines.length ? [{ name: r.name, machines }] : [];
  });
}
