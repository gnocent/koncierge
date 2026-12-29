// The axis Write over the window of the foot, as numbers: per broker the duration of a write above the line, step by step, and the bytes
// written under it; one scale for all. Pure geometry. A minute that is not measured is a hole, never 0.
import type { Grid } from '../../../lib/api.ts';
import type { WriteStep } from '../../../lib/api/writes.ts';

type Cells = (number | null)[];
/** The scales that a column can have, ms (those of the tiles of the axis, `writeDraw.ts`): the smallest that holds the longest total. */
const SCALES = [20, 60, 120, 250, 500, 1000, 2000, 5000, 10_000, 30_000, 60_000];
const scaleOf = (longest: number) => SCALES.find((v) => longest <= v) ?? Math.ceil(longest / 60_000) * 60_000;
const WRITE_STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];

/** The metrics of the grid that say where the time of a write goes; `produce_mean_ms` stands for the total when no step is measured. */
export const WRITE_METRICS = ['produce_queue_ms', 'produce_local_ms', 'produce_remote_ms', 'produce_response_queue_ms', 'produce_send_ms', 'produce_mean_ms'] as const;
const OF: Record<WriteStep, string[]> = { queue: ['produce_queue_ms'], leader: ['produce_local_ms'], copies: ['produce_remote_ms'], response: ['produce_response_queue_ms', 'produce_send_ms'] };

/** One minute (or a few, rebinned): each step in ms, null when not measured; `total` is their sum, or the mean time when no step is known. */
export interface WriteCol {
  steps: Record<WriteStep, number | null>;
  total: number;
  /** No step is known: only the total is, and it is drawn as one layer. */
  whole: boolean;
}

export interface WriteLines {
  cols: (WriteCol | null)[];
  bytes: Cells;
  /** Where the first measured column starts, 0 to 1 (1: none is measured). */
  first: number;
}

export interface WritePlan {
  of: (id: number) => WriteLines;
  /** ms that the room above the line stands for, the same for every broker. */
  scale: number;
  bytesMax: number;
  from: number;
  step: number;
  n: number;
}

const row = (g: Grid | null | undefined, key: string): Cells => g?.rows.find((r) => r.key === key)?.cells ?? [];

/** At most `n` columns, each the mean of its raw columns that are measured; a hole when none is. */
export function rebin(cells: Cells, n: number): Cells {
  if (cells.length <= n) return cells;
  return Array.from({ length: n }, (_, j) => {
    const part = cells.slice(Math.floor((j * cells.length) / n), Math.floor(((j + 1) * cells.length) / n)).filter((v): v is number => v !== null);
    return part.length ? part.reduce((a, b) => a + b, 0) / part.length : null;
  });
}

/** What a broker says over the window: the columns, the bytes. */
export function writeLines(id: number, metrics: Grid | null | undefined, rates: Grid | null | undefined, n: number): WriteLines {
  const m = Object.fromEntries(WRITE_METRICS.map((k) => [k, rebin(row(metrics, `${id}|${k}`), n)]));
  const bytes = rebin(row(rates, `${id}|bytes_in`), n);
  const len = Math.max(0, ...Object.values(m).map((c) => c.length), bytes.length);
  const cols = Array.from({ length: len }, (_, i): WriteCol | null => {
    const steps = {} as Record<WriteStep, number | null>;
    for (const s of WRITE_STEPS) {
      const v = OF[s].map((k) => m[k][i]).filter((x): x is number => typeof x === 'number');
      steps[s] = v.length ? v.reduce((a, b) => a + b, 0) : null;
    }
    const known = WRITE_STEPS.map((s) => steps[s]).filter((x): x is number => x !== null);
    if (known.length) return { steps, total: known.reduce((a, b) => a + b, 0), whole: false };
    const mean = m.produce_mean_ms[i];
    return typeof mean === 'number' ? { steps, total: mean, whole: true } : null;
  });
  const at = cols.findIndex((c) => c !== null);
  const seen = bytes.findIndex((v) => v !== null);
  const firstAt = [at, seen].filter((i) => i >= 0);
  return { cols, bytes, first: firstAt.length && len ? Math.min(...firstAt) / len : 1 };
}

/** The plan of the screen: the scale of the durations and of the bytes are those of the longest and the highest of all the brokers. */
export function writePlan(ids: readonly number[], metrics: Grid | null | undefined, rates: Grid | null | undefined, n: number): WritePlan {
  const grid = metrics ?? rates;
  const all = new Map(ids.map((id) => [id, writeLines(id, metrics, rates, n)]));
  const longest = Math.max(0, ...[...all.values()].flatMap((l) => l.cols.map((c) => c?.total ?? 0)));
  const bytesMax = Math.max(0, ...[...all.values()].flatMap((l) => l.bytes.map((v) => v ?? 0)));
  const len = Math.max(1, ...[...all.values()].map((l) => l.cols.length));
  return {
    of: (id) => all.get(id) ?? writeLines(id, metrics, rates, n),
    scale: scaleOf(longest), bytesMax,
    from: grid?.from ?? 0, step: grid ? (grid.cols * grid.step) / len : 0, n: len,
  };
}

export interface StackShape { step: WriteStep | 'total'; amber: boolean; area: string; line: string }

const f = (v: number) => v.toFixed(1);

/** Runs of columns that are measured: [from, to) pairs. */
function runs<T>(cols: readonly (T | null)[]): [number, number][] {
  const out: [number, number][] = [];
  let a = -1;
  cols.forEach((c, i) => {
    if (c !== null && a < 0) a = i;
    if (c === null && a >= 0) (out.push([a, i]), (a = -1));
  });
  if (a >= 0) out.push([a, cols.length]);
  return out;
}

/** The column of the window where `since` (ms) falls; null outside. */
export function sinceColumn(since: number | undefined, plan: Pick<WritePlan, 'from' | 'step' | 'n'>): number | null {
  if (since === undefined || !plan.step) return null;
  const i = Math.floor((since / 1000 - plan.from) / plan.step);
  return i < 0 ? 0 : i >= plan.n ? null : i;
}

/**
 * The shapes of a line: the steps stacked above `base` (`k` pixels a ms), the one at fault in amber from `amberFrom` on, and the bytes under `base`
 * down to `base + below` at most. Steps not measured of a column stack nothing; a column with none is a hole.
 */
export function writeShapes(lines: WriteLines, { x0, x1, base, k, below, bytesMax, fault, amberFrom }: { x0: number; x1: number; base: number; k: number; below: number; bytesMax: number; fault?: WriteStep; amberFrom: number | null }) {
  const n = Math.max(1, lines.cols.length), w = (x1 - x0) / n;
  const cum = (i: number, upto: number) => WRITE_STEPS.slice(0, upto).reduce((a, s) => a + (lines.cols[i]?.steps[s] ?? 0), 0);
  const piece = (kind: WriteStep | 'total', a: number, z: number, amber: boolean, hi: (i: number) => number, lo: (i: number) => number): StackShape => {
    const top: string[] = [], bot: string[] = [];
    for (let i = a; i < z; i++) {
      const xa = x0 + i * w, xb = xa + w;
      top.push(`${f(xa)} ${f(hi(i))}`, `${f(xb)} ${f(hi(i))}`);
      bot.push(`${f(xa)} ${f(lo(i))}`, `${f(xb)} ${f(lo(i))}`);
    }
    return { step: kind, amber, line: `M${top.join('L')}`, area: `M${top.join('L')}L${bot.reverse().join('L')}Z` };
  };
  const stack: StackShape[] = [];
  const hole = (whole: boolean) => lines.cols.map((c) => (c && c.whole === whole ? c : null));
  for (const [a, z] of runs(hole(true))) stack.push(piece('total', a, z, false, (i) => base - lines.cols[i]!.total * k, () => base));
  for (const [a, z] of runs(hole(false))) {
    WRITE_STEPS.forEach((s, j) => {
      const hi = (i: number) => base - (cum(i, j) + (lines.cols[i]?.steps[s] ?? 0)) * k, lo = (i: number) => base - cum(i, j) * k;
      const cut = fault === s && amberFrom !== null ? Math.min(z, Math.max(a, amberFrom)) : z;
      if (cut > a) stack.push(piece(s, a, cut, false, hi, lo));
      if (cut < z) stack.push(piece(s, cut, z, true, hi, lo));
    });
  }
  let bytes: { area: string; line: string }[] = [];
  if (bytesMax > 0 && below > 0) {
    bytes = runs(lines.bytes).map(([a, z]) => {
      const pts: string[] = [];
      for (let i = a; i < z; i++) {
        const y = base + (lines.bytes[i]! / bytesMax) * below;
        pts.push(`${f(x0 + i * w)} ${f(y)}`, `${f(x0 + (i + 1) * w)} ${f(y)}`);
      }
      const xa = x0 + a * w, xb = x0 + z * w;
      return { line: `M${pts.join('L')}`, area: `M${f(xa)} ${f(base)}L${pts.join('L')}L${f(xb)} ${f(base)}Z` };
    });
  }
  return { stack, bytes };
}

/** What is under the pointer at column `i`: the total, the longest step with its duration, the bytes; null when the column is a hole of all three. */
export function writeColumn(lines: WriteLines, i: number) {
  const c = lines.cols[i] ?? null, bytes = lines.bytes[i] ?? null;
  if (!c && bytes === null) return null;
  const longest = c && !c.whole ? WRITE_STEPS.reduce<WriteStep | null>((a, s) => (c.steps[s] !== null && (a === null || c.steps[s]! > c.steps[a]!) ? s : a), null) : null;
  return { total: c?.total ?? null, step: longest, stepMs: longest && c ? c.steps[longest] : null, bytes };
}
