// The places of the shelf of a broker: its disks, and next to them (under, where the card is narrow) one bar per broker, by rack.
// Pure: no Svelte, no DOM.

const PAD = 12;
const SIDE_BY_SIDE = 680;
const UNDER = 112;

export interface Box { x: number; y: number; w: number; h: number }

/** `diskH`: the height `disksHeight` asks for, 0 without a disk. The width of the disks is that of their box. */
export function shelf(w: number, diskH: number, bars: boolean, many = false): { diskW: number; bars: Box | null; h: number } {
  const all = w - 2 * PAD;
  if (!diskH) return { diskW: 0, bars: bars ? { x: PAD, y: PAD, w: all, h: UNDER } : null, h: bars ? UNDER + 2 * PAD : 0 };
  if (!bars) return { diskW: Math.min(all, 420), bars: null, h: diskH };
  if (w < SIDE_BY_SIDE) return { diskW: Math.min(all, 420), bars: { x: PAD, y: diskH, w: all, h: UNDER }, h: diskH + UNDER + PAD };
  // Many disks stand on two columns: they take half of the card.
  const diskW = many ? Math.round(all / 2) : w >= 900 ? 372 : 300;
  return { diskW, bars: { x: PAD + diskW + PAD, y: PAD, w: all - diskW - PAD, h: diskH - 2 * PAD }, h: diskH };
}

export interface Bar { id: number; rack: string; v: number | null }

export interface Column extends Bar { x: number; w: number; mid: number; named: boolean }

/** The bars from `a` to `z`, by rack then by id. Where they crowd, only `own` keeps its number, and only its rack its name. */
export function columns(brokers: Bar[], a: number, z: number, own: number) {
  const racks = [...new Set(brokers.map((b) => b.rack))].sort((p, q) => p.localeCompare(q, 'en', { numeric: true }));
  const gap = brokers.length > 24 ? 6 : 16;
  const slot = Math.max(1, (z - a - gap * (racks.length - 1)) / (brokers.length || 1));
  const mine = brokers.find((b) => b.id === own)?.rack;
  const list: Column[] = [];
  const names: { rack: string; x: number; mine: boolean }[] = [];
  let x = a;
  for (const rack of racks) {
    const here = brokers.filter((b) => b.rack === rack).sort((p, q) => p.id - q.id);
    if (rack === mine || here.length * slot + gap >= rack.length * 7 + 6) names.push({ rack, x, mine: rack === mine });
    for (const b of here) {
      const width = Math.max(1, Math.min(46, slot - Math.min(8, slot * 0.24)));
      list.push({ ...b, x: x + (slot - width) / 2, w: width, mid: x + slot / 2, named: slot >= 21 || b.id === own });
      x += slot;
    }
    x += gap;
  }
  // A name that would run into the one before it gives way, never that of the broker's own rack.
  const kept = names.filter((n, i) => n.mine || !names.some((m, j) => m !== n && (m.mine || j < i) && Math.abs(m.x - n.x) < (m.x < n.x ? m.rack : n.rack).length * 7 + 6));
  return { list, names: kept };
}
