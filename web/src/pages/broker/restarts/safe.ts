// The geometry of « why it can stop »: the rack of what stops in the middle, the other copies of its partitions on both sides, its rack
// mates under it. Pure: no Svelte, no DOM. A broker whose copies are not told is `unknown`, never up to date.
import type { RestartReady } from '../../../lib/api/operations';

export interface Placed {
  id: number;
  rack: string;
  machine: string;
}
export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}
export type State = 'ok' | 'late' | 'stopped' | 'none' | 'unknown';

export interface Row extends Rect {
  /** The machine in a crowd, absent for a single broker (the screen names it by its id). */
  machine?: string;
  ids: number[];
  state: State;
  /** Absent when the copies are not told. */
  copies?: number;
  late?: number;
  /** Partitions it would lead more; absent when the server does not say it. */
  takes?: number;
  /** The brokers of the row that have a late copy, and those stopped. */
  behind: number[];
  off: number[];
  /** From what stops to the row; absent without a copy to show. */
  ribbon?: { from: [number, number]; to: [number, number]; w: number };
}
export interface Zone extends Rect {
  rack: string;
  /** 0: left of what stops, 1: right. */
  side: 0 | 1;
  copies?: number;
  rows: Row[];
}
export interface Mate extends Rect {
  id: number;
  off: boolean;
}
export interface Safe {
  crowd: boolean;
  zones: Zone[];
  home: Rect & { rack: string; body: Rect; mates: Mate[] };
  /** The column of the other checks. */
  checks: Rect;
}

/** More brokers than this: the far racks are drawn by machine. */
export const CROWD = 24;
const HEAD = 28;
const MATES_PER_LINE = 11;

export function safe(ready: RestartReady, placed: Placed[], box: { width: number; top: number; bottom: number }): Safe {
  const { width: W, top: y, bottom } = box;
  const h = bottom - y;
  const gone = new Set(ready.brokers);
  const home = placed.find((b) => gone.has(b.id))?.rack ?? '';
  const crowd = placed.length > CROWD;
  const rest = placed.filter((b) => !gone.has(b.id)).sort((a, b) => a.id - b.id);
  const stopped = new Set((ready.stopped ?? []).map((s) => s.broker));
  const told = ready.others && new Map(ready.others.map((o) => [o.broker, o]));

  const wide = W > 1400;
  // Where the box is tight, the middle and the checks give room to the rows: a name and what it would take hold side by side.
  const tight = W < 1100;
  const cw = wide ? 380 : tight ? 252 : 276;
  const room = W - 28 - cw - 22;
  const gapW = wide ? 110 : tight ? 34 : 62;
  const mw = wide ? 300 : tight ? 170 : 216;
  const sw = (room - mw - 2 * gapW) / 2;
  const xs = [14, 14 + sw + gapW + mw + gapW];
  const mx = 14 + sw + gapW;

  const mates = rest.filter((b) => b.rack === home);
  const bw = mw - 32;
  const bh = !mates.length ? h - 46 : crowd ? Math.min(h - 104, 150) : h - 112;
  const body: Rect = { x: mx + 16, y: y + 32, w: bw, h: bh };

  const far = [...new Set(rest.filter((b) => b.rack !== home).map((b) => b.rack))].sort();
  const groups = far.map((rack) => {
    const l = rest.filter((b) => b.rack === rack);
    return { rack, rows: crowd ? [...new Set(l.map((b) => b.machine))].sort().map((m) => ({ machine: m as string | undefined, l: l.filter((b) => b.machine === m) })) : l.map((b) => ({ machine: undefined, l: [b] })) };
  });
  const sumOf = (ids: number[], k: 'copies' | 'late') => ids.reduce((n, id) => n + (told?.get(id)?.[k] ?? 0), 0);
  const most = Math.max(1, ...groups.flatMap((g) => g.rows.map((r) => sumOf(r.l.map((b) => b.id), 'copies'))));

  const zones: Zone[] = [];
  for (const side of [0, 1] as const) {
    // The racks of a side share its height.
    const mine = groups.filter((_, q) => q % 2 === side);
    const zh = (h - 8 * (mine.length - 1)) / mine.length;
    mine.forEach((g, z) => {
      const zy = y + z * (zh + 8);
      const x = xs[side];
      const gap = crowd ? 2 : 6;
      const rh = (zh - HEAD - 8 - gap * (g.rows.length - 1)) / g.rows.length;
      const rows = g.rows.map((r, k): Row => {
        const ids = r.l.map((b) => b.id);
        const off = ids.filter((id) => stopped.has(id));
        const behind = ids.filter((id) => told?.get(id)?.late);
        const copies = told ? sumOf(ids, 'copies') : undefined;
        const late = told ? sumOf(ids, 'late') : undefined;
        const takes = ids.every((id) => !told?.get(id) || told.get(id)!.takes !== undefined) && told ? ids.reduce((n, id) => n + (told.get(id)?.takes ?? 0), 0) : undefined;
        const state: State = off.length ? 'stopped' : copies === undefined ? 'unknown' : late ? 'late' : copies ? 'ok' : 'none';
        const row: Row = { machine: r.machine, ids, state, copies, late, takes, behind, off, x: x + 12, y: zy + HEAD + k * (rh + gap), w: sw - 24, h: rh };
        if (copies) {
          // Every far rack leaves from the same edge of its side, the rows in order.
          const at = (z + (k + 0.5) / g.rows.length) / mine.length;
          row.ribbon = { from: [side ? body.x + bw : body.x, body.y + bh / 2 + (at - 0.5) * (bh - 44)], to: [side ? row.x : row.x + row.w, row.y + rh / 2], w: crowd ? 4 : 2 + (9 * copies) / most };
        }
        return row;
      });
      zones.push({ rack: g.rack, side, x, y: zy, w: sw, h: zh, copies: told ? rows.reduce((n, r) => n + (r.copies ?? 0), 0) : undefined, rows });
    });
  }

  const top = body.y + bh + 10;
  const under = mates.map((b, k): Mate => {
    const off = stopped.has(b.id);
    if (!crowd) {
      const w = (bw - 6 * (mates.length - 1)) / mates.length;
      return { id: b.id, off, x: body.x + k * (w + 6), y: top, w, h: bottom - top - 10 };
    }
    const lines = Math.ceil(mates.length / MATES_PER_LINE);
    const s = Math.max(4, Math.min(14, (bw + 5) / MATES_PER_LINE - 5, (bottom - top - 30) / lines - 4));
    const x0 = body.x + bw / 2 - (MATES_PER_LINE * (s + 5) - 5) / 2;
    return { id: b.id, off, x: x0 + (k % MATES_PER_LINE) * (s + 5), y: top + 18 + Math.floor(k / MATES_PER_LINE) * (s + 4), w: s, h: s };
  });

  return { crowd, zones, home: { rack: home, x: mx, y, w: mw, h, body, mates: under }, checks: { x: 14 + room + 22, y, w: cw, h } };
}
