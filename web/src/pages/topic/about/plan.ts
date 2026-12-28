// The geometry of the drawing of the Description tab of a topic, in px: a zone by rack, in it a line per broker with its partitions, or,
// past CROWD brokers, its machines with a gauge per broker. Pure: no word and no colour.

/** Past these counts: bare numbers, then squares; past CROWD brokers, a box per rack. */
export const CHIPS = 12, BARE = 24, CROWD = 14;
const HEAD = 27, GAP = 8, NAME = 70, TOP = 36;
/** The end of a line, kept for its rate. */
const RATE = 100;

export type Density = 'chips' | 'bare' | 'squares';
export interface Box { x: number; y: number; w: number; h: number }
export interface Held { id: number; leader: number; replicas: number[] }
export interface Rack { name: string | null; brokers: { id: number; host: string }[] }
/** A partition on the line of a broker; `named`: a chip that keeps its number among squares. */
export interface Chip extends Box { part: number; leads: boolean; named: boolean }
export interface Row extends Box { broker: number; empty: boolean; chips: Chip[] }
export interface Machine extends Box { host: string; gauges: (Box & { broker: number })[] }
export interface Zone extends Box { rack: string | null; rows: Row[]; machines: Machine[] }
export interface Plan { density: Density; crowd: boolean; zones: Zone[] }

export function plan({ box, racks, parts, named = new Set<number>() }: {
  /** The card of the topic. */
  box: { x: number; w: number; h: number };
  racks: Rack[];
  parts: Held[];
  /** The hot and the moved partitions. */
  named?: Set<number>;
}): Plan {
  const density: Density = parts.length > BARE ? 'squares' : parts.length > CHIPS ? 'bare' : 'chips';
  const lines = racks.reduce((a, r) => a + r.brokers.length, 0);
  const crowd = lines > CROWD;
  const zx = box.x + 11, zw = box.w - 22, ty = TOP + 62, foot = box.h - 10;
  const rx = zx + 11, rw = zw - 18;
  const held = new Map(racks.flatMap((r) => r.brokers.map((b) => [b.id, { leads: [] as number[], copies: [] as number[] }])));
  for (const p of [...parts].sort((a, b) => a.id - b.id)) for (const b of p.replicas) held.get(b)?.[b === p.leader ? 'leads' : 'copies'].push(p.id);

  if (crowd) {
    const zh = (foot - 11 - ty - GAP * (racks.length - 1)) / racks.length;
    const zones = racks.map((r, i): Zone => {
      const y = ty + i * (zh + GAP);
      const hosts = [...new Set(r.brokers.map((b) => b.host))];
      const cols = Math.min(4, hosts.length), rows = Math.ceil(hosts.length / cols), g = 6;
      const mw = (zw - 22 - g * (cols - 1)) / cols, mh = (zh - HEAD - 8 - g * (rows - 1)) / rows;
      const machines = hosts.map((host, j): Machine => {
        const x = zx + 13 + (j % cols) * (mw + g), my = y + HEAD + Math.floor(j / cols) * (mh + g);
        const of = r.brokers.filter((b) => b.host === host);
        const bw = (mw - 14 - 3 * (of.length - 1)) / of.length;
        return { host, x, y: my, w: mw, h: mh, gauges: of.map((b, k) => ({ broker: b.id, x: x + 7 + k * (bw + 3), y: my + 22, w: bw, h: mh - 29 })) };
      });
      return { rack: r.name, x: zx, y, w: zw, h: zh, rows: [], machines };
    });
    return { density, crowd, zones };
  }

  const rh = Math.min(45, (foot - 10 - ty - GAP * (racks.length - 1) - (HEAD + 5) * racks.length) / lines);
  const all = [...held.values()];
  const room = rw - NAME - 8 - RATE - 9;
  const ch = Math.min(19, rh - 8);
  // Chips: a leader is wider than a copy; both shrink together when the fullest line does not fit.
  const mostL = Math.max(1, ...all.map((b) => b.leads.length)), mostC = Math.max(1, ...all.map((b) => b.copies.length));
  const wl = density === 'chips' ? 51 : 50, wc = density === 'chips' ? 36 : 25;
  const fit = Math.min(1, room / (mostL * wl + mostC * wc));
  // Bare numbers that would no longer hold in their chip give way to squares.
  const squares = density === 'squares' || (density === 'bare' && fit < 0.76);
  const lineOf = (broker: number, y: number): Row => {
    const b = held.get(broker)!;
    const row: Row = { broker, empty: !b.leads.length && !b.copies.length, x: rx, y, w: rw, h: rh - 4, chips: [] };
    const mid = y + (rh - 4) / 2, x0 = rx + 8 + NAME;
    const chip = (part: number, leads: boolean, x: number, w: number, isNamed = false): Chip => ({ part, leads, named: isNamed, x, y: mid - ch / 2, w, h: ch });
    if (!squares) {
      const lp = wl * fit, cp = wc * fit, cx = x0 + mostL * lp + 9;
      row.chips = [...b.leads.map((p, j) => chip(p, true, x0 + j * lp, lp - 3)), ...b.copies.map((p, j) => chip(p, false, cx + j * cp, cp - Math.min(3, cp / 4)))];
      return row;
    }
    // Squares: the named ones first, then as many lines of small squares as it takes; 70 px stay for the rate of the line.
    const big = b.leads.filter((p) => named.has(p)).slice(0, 3);
    row.chips = big.map((p, j) => chip(p, true, x0 + j * 50, 47, true));
    const rest = [...b.leads.filter((p) => !big.includes(p)).map((p) => [p, true] as const), ...b.copies.map((p) => [p, false] as const)];
    const sx = x0 + big.length * 50, width = rx + rw - RATE - sx, high = rh - 8;
    let s = 12, cols = 1;
    for (; s > 1; s -= 0.5) {
      const gap = Math.min(2.5, s / 3);
      cols = Math.max(1, Math.floor((width + gap) / (s + gap)));
      if (Math.ceil(rest.length / cols) * (s + gap) - gap <= high) break;
    }
    const gap = Math.min(2.5, s / 3), count = Math.ceil(rest.length / cols);
    const y0 = mid - (count * (s + gap) - gap) / 2;
    row.chips.push(...rest.map(([p, leads], j): Chip => ({ part: p, leads, named: false, x: sx + (j % cols) * (s + gap), y: y0 + Math.floor(j / cols) * (s + gap), w: s, h: s })));
    return row;
  };
  let y = ty;
  const zones = racks.map((r): Zone => {
    const h = HEAD + r.brokers.length * rh + 5;
    const zone: Zone = { rack: r.name, x: zx, y, w: zw, h, machines: [], rows: r.brokers.map((b, i) => lineOf(b.id, y + HEAD + i * rh + 2)) };
    y += h + GAP;
    return zone;
  });
  return { density, crowd, zones };
}
