// Squarified treemap (Bruls, Huizing, van Wijk): tiles as close to squares as
// the values allow, the biggest first. Pure, no dependency.

export interface Tile<T> {
  item: T;
  x: number;
  y: number;
  w: number;
  h: number;
}

/** The worst aspect ratio of a row of areas laid along a side. */
function worst(row: number[], side: number): number {
  const sum = row.reduce((a, b) => a + b, 0);
  const big = Math.max(...row);
  const small = Math.min(...row);
  return Math.max((side * side * big) / (sum * sum), (sum * sum) / (side * side * small));
}

export function squarify<T>(items: T[], value: (t: T) => number, width: number, height: number): Tile<T>[] {
  const total = items.reduce((n, it) => n + value(it), 0);
  if (total <= 0 || width <= 0 || height <= 0) return [];
  const scale = (width * height) / total;
  const rest = [...items].sort((a, b) => value(b) - value(a)).map((item) => ({ item, area: value(item) * scale }));
  const out: Tile<T>[] = [];
  let [x, y, w, h] = [0, 0, width, height];

  while (rest.length) {
    const side = Math.min(w, h);
    const row: typeof rest = [rest[0]];
    let i = 1;
    while (i < rest.length) {
      const areas = row.map((r) => r.area);
      if (worst([...areas, rest[i].area], side) > worst(areas, side)) break;
      row.push(rest[i++]);
    }
    rest.splice(0, row.length);
    const sum = row.reduce((n, r) => n + r.area, 0);
    const thick = sum / side;
    let along = 0;
    for (const r of row) {
      const size = r.area / thick;
      out.push(w >= h ? { item: r.item, x, y: y + along, w: thick, h: size } : { item: r.item, x: x + along, y, w: size, h: thick });
      along += size;
    }
    if (w >= h) {
      x += thick;
      w -= thick;
    } else {
      y += thick;
      h -= thick;
    }
  }
  return out;
}
