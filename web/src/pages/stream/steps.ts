// The geometry of the many steps of a Streams application, in px: read like lines of text, four a line, their barrels side by side, the
// repartition topics between neighbours. Pure: no Svelte, no DOM, no clock. A size or a lag that is not known is null.
import type { StreamApp } from '../../lib/api/ecosystem';
import { pipeOf, waiting, type Pipe } from './topology.ts';
import { STEPS_MAX } from './life.ts';

export interface Held { name: string; changelog: string; x: number; w: number; bytes: number | null; copies: number | null; part: number | null }
export interface Box { index: number; x: number; y: number; w: number; h: number; barrels: Held[]; more: number; stores: number; bytes: number | null; lag: number | null; behind_ms: number | null; bad: boolean; single: boolean; late: boolean }
export interface Wrap { pipe: Pipe; d: string; head: string; x: number; y: number }
export interface Steps { width: number; height: number; x0: number; sources: { topic: string; y: number; w: number; ribbon: number }[]; moreSources: number; boxes: Box[]; rest: { x: number; y: number; w: number; h: number; n: number; upToDate: boolean } | null; pipes: Pipe[]; wraps: Wrap[] }

/** Past `STEPS_MAX`, the worst ones shown. */
const WORST = 8;
const COLS = 4;
const TOP = 44;
const GY = 28;
const SOURCES = 7;

export function steps(app: StreamApp, o: { width: number; height: number; q: string; /** « étape », to read « étape 7 » in the filter. */ word: string }): Steps {
  const narrow = o.width < 1131;
  const width = Math.max(900, o.width);
  const a1 = 14 + (narrow ? 150 : 176);
  const gx = narrow ? 58 : 66;
  const x0 = a1 + 44;
  const w = (width - 22 - x0 - gx * (COLS - 1)) / COLS;

  const kept = (changelog: string) => app.kept_state?.stores.find((k) => k.changelog === changelog);
  const heaviest = Math.max(1, ...(app.kept_state?.stores ?? []).map((s) => s.bytes ?? 0));
  const all = app.subtopologies.map((s) => {
    const stores = app.stores
      .filter((k) => k.subtopology === s.index)
      .map((k) => ({ name: k.name, changelog: k.changelog, bytes: kept(k.changelog)?.bytes ?? null, copies: kept(k.changelog)?.copies ?? null }))
      .sort((a, b) => (a.copies ?? Infinity) - (b.copies ?? Infinity) || (b.bytes ?? 0) - (a.bytes ?? 0));
    const wait = waiting(app, s.index);
    const single = stores.some((k) => k.copies === 1);
    const late = (wait.behind_ms ?? 0) >= 300_000;
    return { index: s.index, stores, single, late, ...wait };
  });

  const q = o.q.trim().toLowerCase();
  const number = q.startsWith(o.word.toLowerCase()) ? q.slice(o.word.length).trim() : q;
  const found = !q ? all : all.filter((s) => (/^\d+$/.test(number) && s.index === Number(number)) || s.stores.some((k) => k.name.toLowerCase().includes(q)));
  // Late first, then a state on one copy, then what waits the longest and the most.
  const rank = (s: (typeof all)[number]) => (s.late ? 3 : s.single ? 2 : (s.behind_ms ?? 0) >= 60_000 ? 1 : 0);
  const shown = found.length > STEPS_MAX
    ? [...found].sort((a, b) => rank(b) - rank(a) || (b.behind_ms ?? 0) - (a.behind_ms ?? 0) || (b.lag ?? 0) - (a.lag ?? 0)).slice(0, WORST).sort((a, b) => a.index - b.index)
    : found;
  const others = found.filter((s) => !shown.includes(s));

  const cells = shown.length + (others.length ? 1 : 0);
  const lines = Math.max(1, Math.ceil(cells / COLS));
  const h = Math.max(132, Math.min(220, (o.height - TOP - 36 - GY * (lines - 1)) / lines));
  const at = (i: number) => ({ x: x0 + (i % COLS) * (w + gx), y: TOP + Math.floor(i / COLS) * (h + GY), w, h });

  const boxes: Box[] = shown.map((s, i) => {
    const bw = Math.min(17 + Math.max(0, width - 1131) / 34, (w - 26) / Math.max(1, s.stores.length) - 5);
    const fit = bw >= 6 ? s.stores.length : Math.floor((w - 26) / 11);
    const each = Math.max(6, bw);
    const box = at(i);
    return {
      index: s.index, ...box, stores: s.stores.length, lag: s.lag, behind_ms: s.behind_ms, single: s.single, late: s.late, bad: s.late || s.single,
      bytes: s.stores.length && s.stores.every((k) => k.bytes !== null) ? s.stores.reduce((n, k) => n + k.bytes!, 0) : null,
      barrels: s.stores.slice(0, fit).map((k, j) => ({ ...k, x: box.x + 13 + j * (each + 5), w: each, part: k.bytes === null ? null : k.bytes / heaviest })),
      more: s.stores.length - fit,
    };
  });
  const rest = others.length ? { ...at(shown.length), n: others.length, upToDate: app.behind_judged !== false && others.every((s) => s.lag !== null && (s.lag === 0 || s.behind_ms !== null) && rank(s) === 0) } : null;

  const pipes: Pipe[] = [];
  const wraps: Wrap[] = [];
  boxes.forEach((b, i) => {
    const next = boxes[i + 1];
    const r = next && app.repartitions.find((x) => x.from === b.index && x.to === next.index);
    if (!next || !r) return;
    const c = b.y + b.h / 2;
    if (i % COLS < COLS - 1) pipes.push(pipeOf(app, r, b.x + b.w, next.x, c));
    else {
      const y = b.y + b.h + GY / 2;
      const bx = x0 + 26;
      wraps.push({
        pipe: pipeOf(app, r, bx, b.x + b.w / 2, y), x: x0 + w + gx / 2, y,
        d: `M${b.x + b.w / 2} ${b.y + b.h}V${y}H${bx}V${b.y + b.h + GY - 7}`, head: `M${bx - 5} ${b.y + b.h + GY - 9}l5 7l5 -7z`,
      });
    }
  });

  const read = app.sources.slice(0, SOURCES);
  const height = TOP + lines * h + GY * (lines - 1) + 36;
  const c0 = TOP + h / 2;
  return {
    width, height, x0, boxes, rest, pipes, wraps,
    sources: read.map((s, i) => ({ topic: s.topic, y: TOP + i * 42, w: a1 - 14, ribbon: c0 - 24 + i * 7 })),
    moreSources: app.sources.length - read.length,
  };
}
