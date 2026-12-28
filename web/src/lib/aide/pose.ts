// The geometry of the on-screen explanation: the zone lit (the union of the rectangles of its elements) and where the bubble stands
// next to it. Pure: no DOM, so that it is tested alone.

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}
export interface Taille {
  w: number;
  h: number;
}
export interface Pose {
  x: number;
  y: number;
  w: number;
}

/** The gap between the zone and the bubble, and the margin kept to the window. */
export const ECART = 14;
export const MARGE = 8;
/** Under this width of window the bubble takes the width, under or over the zone. */
export const ETROIT = 800;

/** The smallest rectangle that holds all of them; null when there is none (or only empty ones). */
export function reunion(rects: Rect[]): Rect | null {
  const r = rects.filter((q) => q.w > 0 && q.h > 0);
  if (!r.length) return null;
  const x = Math.min(...r.map((q) => q.x));
  const y = Math.min(...r.map((q) => q.y));
  const x2 = Math.max(...r.map((q) => q.x + q.w));
  const y2 = Math.max(...r.map((q) => q.y + q.h));
  return { x, y, w: x2 - x, h: y2 - y };
}

/** What two rectangles share; null when nothing. */
export function inter(a: Rect, b: Rect): Rect | null {
  const x = Math.max(a.x, b.x);
  const y = Math.max(a.y, b.y);
  const x2 = Math.min(a.x + a.w, b.x + b.w);
  const y2 = Math.min(a.y + a.h, b.y + b.h);
  return x2 > x && y2 > y ? { x, y, w: x2 - x, h: y2 - y } : null;
}

export const contient = (r: Rect, px: number, py: number): boolean => px >= r.x && px <= r.x + r.w && py >= r.y && py <= r.y + r.h;

const dans = (v: number, min: number, max: number) => Math.max(min, Math.min(v, max));

/**
 * Where the bubble stands: to the right of the zone, else to the left, below, above (a gap of 14 px); else in the bottom right corner
 * of the zone. Always whole in the window. Under 800 px: the width of the window less 16 px, under the zone, else over it.
 */
export function poseBulle(zone: Rect, bulle: Taille, fenetre: Taille): Pose {
  const etroit = fenetre.w < ETROIT;
  const w = etroit ? fenetre.w - 2 * MARGE : bulle.w;
  const h = bulle.h;
  const maxX = fenetre.w - w - MARGE;
  const maxY = fenetre.h - h - MARGE;
  const centre = (v: number, taille: number) => dans(v, MARGE, Math.max(MARGE, taille));
  const droite = { x: zone.x + zone.w + ECART, y: centre(zone.y, maxY) };
  const gauche = { x: zone.x - ECART - w, y: centre(zone.y, maxY) };
  const dessous = { x: etroit ? MARGE : centre(zone.x, maxX), y: zone.y + zone.h + ECART };
  const dessus = { x: etroit ? MARGE : centre(zone.x, maxX), y: zone.y - ECART - h };
  const tient = (p: { x: number; y: number }) => p.x >= MARGE && p.y >= MARGE && p.x <= maxX && p.y <= maxY;
  const ordre = etroit ? [dessous, dessus] : [droite, gauche, dessous, dessus];
  const bon = ordre.find(tient);
  if (bon) return { ...bon, w };
  // Nowhere around the zone: inside it, in its bottom right corner.
  return { x: centre(zone.x + zone.w - w - ECART, maxX), y: centre(zone.y + zone.h - h - ECART, maxY), w };
}
