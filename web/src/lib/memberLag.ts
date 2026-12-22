// Pure figures of the members of a group: the lag a member holds over time, and the shares of a member or a machine.
import type { LagGrid, Position } from './api/groups';
import type { AxisCtx } from './groupAxes';

export interface MemberSeries {
  from: number;
  step: number;
  cells: (number | null)[];
}

/**
 * For each member, the sum, column by column, of the lag of the partitions it holds now (`positions`). A column is null only when
 * every partition it holds is unknown there. Grids are aligned on the first one (its `from`, `step` and length); a grid with another
 * step is left out, one with another start is shifted by whole columns.
 */
export function memberLagSeries(grids: LagGrid[], positions: Position[]): Map<string, MemberSeries> {
  const out = new Map<string, MemberSeries>();
  const base = grids.find((g) => g.rows && g.step > 0);
  if (!base) return out;
  const holder = new Map<string, string>();
  for (const p of positions) {
    if (p.member) {
      holder.set(`${p.topic}|${p.partition}`, p.member);
      if (!out.has(p.member)) out.set(p.member, { from: base.from, step: base.step, cells: new Array<number | null>(base.hours).fill(null) });
    }
  }
  for (const g of grids) {
    if (!g.rows || g.step !== base.step) continue;
    const shift = Math.round((g.from - base.from) / base.step);
    for (const r of g.rows) {
      const s = out.get(holder.get(`${g.topic}|${r.partition}`) ?? '');
      if (!s) continue;
      r.cells.forEach((v, i) => {
        const j = i + shift;
        if (v === null || j < 0 || j >= s.cells.length) return;
        s.cells[j] = (s.cells[j] ?? 0) + v;
      });
    }
  }
  return out;
}

export interface Shares {
  /** Absent when no partition has the figure (unknown, which is not 0). */
  rate?: number;
  lag?: number;
}

const share = (part: number | undefined, total: number | undefined): number | undefined => (part === undefined || !total ? undefined : part / total);
const addKnown = (a: number | undefined, v: number | undefined): number | undefined => (v === undefined ? a : (a ?? 0) + v);

function sharesBy(positions: Position[], key: (p: Position) => string | undefined) {
  const sums = new Map<string, { partitions: number; rate?: number; lag?: number; members: Set<string> }>();
  let rate: number | undefined;
  let lag: number | undefined;
  let count = 0;
  for (const p of positions) {
    const k = key(p);
    if (k === undefined || !p.member) continue;
    const s = sums.get(k) ?? { partitions: 0, members: new Set<string>() };
    s.partitions++;
    s.rate = addKnown(s.rate, p.rate);
    s.lag = addKnown(s.lag, p.lag);
    s.members.add(p.member);
    sums.set(k, s);
    rate = addKnown(rate, p.rate);
    lag = addKnown(lag, p.lag);
    count++;
  }
  return { sums, rate, lag, count };
}

/** Per machine (`client_host`): its members, its share of the rate read and of the lag, and whether its members declare different racks. */
export function hostShares(positions: Position[], ctx: AxisCtx): Map<string, { members: string[]; rate?: number; lag?: number; racksDiffer: boolean }> {
  const { sums, rate, lag } = sharesBy(positions, (p) => (p.member ? (ctx.members[p.member]?.client_host ?? '') : undefined));
  const out = new Map<string, { members: string[]; rate?: number; lag?: number; racksDiffer: boolean }>();
  for (const [host, s] of sums) {
    const members = [...s.members];
    const racks = new Set(members.map((m) => ctx.members[m]?.rack).filter((r): r is string => !!r));
    out.set(host, { members, rate: share(s.rate, rate), lag: share(s.lag, lag), racksDiffer: racks.size > 1 });
  }
  return out;
}

/** Per member: its share of the partitions, of the rate read and of the lag, and the equal share (1 over all the members of the group, those holding nothing included: `memberCount`). */
export function memberShares(positions: Position[], memberCount = 0): Map<string, { partitions: number; rate?: number; lag?: number; equal: number }> {
  const { sums, rate, lag, count } = sharesBy(positions, (p) => p.member);
  const out = new Map<string, { partitions: number; rate?: number; lag?: number; equal: number }>();
  for (const [m, s] of sums) out.set(m, { partitions: s.partitions / count, rate: share(s.rate, rate), lag: share(s.lag, lag), equal: 1 / Math.max(memberCount, sums.size) });
  return out;
}
