// The topics and the copies their writes wait for, in pure functions: what each one is, their order, their room.
import type { ChecksFull, ChecksPopulation, PopulationTopic } from '../../lib/api/checks.ts';

/** `past`: good when read, and may no longer be; `out`: fewer than three replicas or moving, neither good nor bad. */
export type CopyState = 'weak' | 'unread' | 'ok' | 'past' | 'out';

export function stateOf(t: PopulationTopic, past: boolean): CopyState {
  if (t.copies === 'weak' || t.copies === 'unread') return t.copies;
  if (t.copies) return 'out';
  return past ? 'past' : 'ok';
}

const rank = (t: PopulationTopic) => (t.copies === 'weak' ? 0 : t.copies === 'unread' ? 1 : t.name.startsWith('_') ? 3 : 2);
export const chips = (topics: PopulationTopic[]): PopulationTopic[] => [...topics].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));

/** The topic drawn apart from the lot with its copies, and how many more are at risk. */
export function atRisk(r: ChecksFull): { topic: PopulationTopic; inherited?: boolean; partitions?: number; others: number } | undefined {
  const weak = r.population.topics.filter((t) => t.copies === 'weak');
  if (!weak.length) return undefined;
  const found = r.findings.find((f) => f.check === 'min_isr_one');
  const topic = weak.find((t) => t.name === found?.objects[0]) ?? weak[0];
  const inherited = r.findings.some((f) => f.check === 'min_isr_one' && f.scope === 'cluster' && f.objects.includes(topic.name));
  return { topic, ...(inherited ? { inherited } : {}), partitions: found?.object_partitions?.[topic.name], others: Math.max(r.population.copies.weak, weak.length) - 1 };
}

export const GAP = 7;
/** Widths one after the other in lines `room` wide; `x` from the left of the line. */
export function flow(widths: number[], room: number): { i: number; x: number; w: number }[][] {
  const lines: { i: number; x: number; w: number }[][] = [[]];
  let at = 0;
  widths.forEach((width, i) => {
    const w = Math.min(width, room);
    if (at > 0 && at + w > room) {
      lines.push([]);
      at = 0;
    }
    lines.at(-1)!.push({ i, x: at, w });
    at += w + GAP;
  });
  return lines;
}

/** The same lines, filled to the width: each shares what is left among its own, the last one keeps its sizes. */
export function justify(lines: ReturnType<typeof flow>, room: number): ReturnType<typeof flow> {
  return lines.map((line, k) => {
    const last = line.at(-1);
    if (!last || k === lines.length - 1) return line;
    const more = (room - last.x - last.w) / line.length;
    return line.map((v, j) => ({ i: v.i, x: v.x + j * more, w: v.w + more }));
  });
}


/** One square a topic, filled by columns. */
export function squares(n: number, room: number): { rows: number; step: number } {
  const rows = n > 600 ? 12 : 3;
  return { rows, step: Math.min(11, room / Math.ceil(Math.max(1, n) / rows)) };
}

/** The counts as bands of one line `room` wide, what is at risk first; a single topic still shows. */
export function bands(c: ChecksPopulation['copies'], room: number): { state: CopyState; n: number; x: number; w: number }[] {
  const all: [CopyState, number][] = [['weak', c.weak], ['unread', c.unread], ['ok', c.ok], ['out', c.few + c.moving]];
  const parts = all.filter(([, n]) => n > 0);
  const total = parts.reduce((a, [, n]) => a + n, 0);
  const least = 4;
  const spare = room - least * parts.length;
  let x = 0;
  return parts.map(([state, n]) => {
    const w = least + (spare * n) / total;
    const out = { state, n, x, w };
    x += w;
    return out;
  });
}
