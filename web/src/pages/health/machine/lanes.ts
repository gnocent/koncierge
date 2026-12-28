// What the bands of the Health of a host draw on one scale of time: layers by broker, mirrors, and the moments that cross them.
// Pure: no Svelte, no DOM, no clock. Times are in ms.
import type { Cells, Facts, Flow } from './facts.ts';
import { bytesFit } from '../../../lib/format.ts';

export const hotKey = (what: 'cpu' | 'mem') => (what === 'mem' ? 'mhealth.band.hotMem' : 'mhealth.band.hot');

/** The values of a band in one unit, said above them: each row keeps the room for the name of its broker. */
export function inUnit(values: (number | null | undefined)[]): { unit: string; say: (v: number) => string } {
  const fit = bytesFit(values);
  const cut = (words: string) => words.slice(0, words.lastIndexOf(' '));
  const top = fit(Math.max(0, ...values.map((v) => v ?? 0)));
  return { unit: top.slice(top.lastIndexOf(' ') + 1), say: (v) => cut(fit(v)) };
}

/** Above the axis and below it, on one scale: the y of zero and the pixels of each side. */
export function mirror(y: number, h: number, up: Cells[], down: Cells[]) {
  const most = (rows: Cells[]) => Math.max(0, ...rows.flatMap((r) => r.map((v) => v ?? 0)));
  const [a, b] = [most(up), most(down)];
  const k = a + b > 0 ? h / (a + b) : 0;
  return { base: k ? y + a * k : y + h / 2, up: a, down: b, upH: a * k, downH: b * k };
}

/** One layer per broker, each the sum of itself and of those before it; a broker not measured in a column leaves it empty. */
export function layers(brokers: Flow[], way: 'in' | 'out', cols: number): Cells[] {
  return brokers.map((_, j) =>
    Array.from({ length: cols }, (_, i) => {
      const parts = brokers.slice(0, j + 1).map((b) => b[way][i]).filter((v): v is number => v !== null && v !== undefined);
      return parts.length ? parts.reduce((s, v) => s + v, 0) : null;
    }),
  );
}

/** What of the network of a column is what Kafka writes or gives back. */
export const within = (all: Cells, kafka: Cells): Cells => all.map((v, i) => (v === null || kafka[i] === null || kafka[i] === undefined ? null : Math.min(v, kafka[i]!)));

/** When the disks went over their limit during the period (by the end of the column under it), and those that were over before it. */
export function passes(f: Pick<Facts, 'disks'>, limit: number, from: number, step: number) {
  const inside: { disk: Facts['disks'][number]; at: number }[] = [];
  const before: Facts['disks'] = [];
  for (const disk of f.disks) {
    if (disk.level === null || disk.level === 'ok') continue;
    let i = disk.cells.length - 1;
    while (i >= 0 && !(disk.cells[i] !== null && disk.cells[i]! < limit)) i--;
    if (i >= 0 && i < disk.cells.length - 1) inside.push({ disk, at: from + (i + 1) * step });
    else if (i < 0 && disk.cells.length) before.push(disk);
  }
  return { inside: inside.sort((a, b) => a.at - b.at), before };
}
