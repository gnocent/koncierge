// The columns of a lane of events, 5 px wide, the grave on top: one path for each colour, since some hundred columns would make far too
// many elements. Pure.
import type { Cell, TallCtx } from './types';

export const KINDS = ['normal', 'expected', 'off', 'warn', 'bad'] as const;

/** `base`: the foot of the columns; `height`: what the tallest may take. */
export function columns(ctx: TallCtx, cells: Cell[], base: number, height: number): Record<(typeof KINDS)[number], string> {
  const k = Math.min(6, height / Math.max(1, ...cells.map((c) => c.n)));
  const paths = Object.fromEntries(KINDS.map((kind) => [kind, ''])) as Record<(typeof KINDS)[number], string>;
  for (const c of cells) {
    const before = ctx.lens && !ctx.inside(c.at) && c.at < ctx.focus!.from;
    const x = Math.min(ctx.x(c.at) + 0.5, (before ? ctx.a : ctx.x1) - 5);
    const counts = { expected: c.expected ?? 0, off: c.off ?? 0, warn: c.warn ?? 0, bad: c.bad ?? 0 };
    const all = { ...counts, normal: c.n - counts.expected - counts.off - counts.warn - counts.bad };
    let y = base;
    for (const kind of KINDS) {
      if (all[kind] <= 0) continue;
      const h = Math.max(2.5, all[kind] * k);
      y -= h;
      paths[kind] += `M${x} ${y}h4v${h}h-4z`;
    }
  }
  return paths;
}
