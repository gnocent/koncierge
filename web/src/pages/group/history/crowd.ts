// The band of the members past ten: a ribbon of 18 px each no longer fits. Who is late, left or holds everything keeps a ribbon of its own
// with its name; every other member is a thin line, all under one name, none dropped. When nobody stands out, a ribbon per machine, its members
// one under the other. Pure: no Svelte, no DOM, no clock. No sentence is written here.
import type { Machine, Member } from '../../../lib/groupModel.ts';

/** Up to here, `Who` draws a ribbon of 18 px a member. */
export const MANY = 10;
/** Past this many, who stands out is named by machine; and the machines named then. */
const SINGLES = 6;
/** Nobody stands out: a row per machine up to this many, else all are lines. */
const EVERY = 12;

/** A ribbon with a name: one member, or a machine and its members. */
export interface CrowdNamed { key: string; name: string; host: string; of: Member[] }
export interface CrowdLanes { named: CrowdNamed[]; thin: Member[] }

const worst = (m: Member) => (m.partitions ? m.behindCells.reduce<number>((a, v) => Math.max(a, v ?? 0), 0) : -1);
const HEX_ID = /-([0-9a-f]{32}|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$/;
/** As the story of the group names it: its instance, its client, else its id without the generated part. */
export const keyOfMember = (m: Member) => m.instance || m.client || m.id.replace(HEX_ID, '');

/** `machines`: in the order of the model. `moved`: the names of those who left or came in the period. */
export function crowdLanes(machines: Machine[], moved: ReadonlySet<string>): CrowdLanes {
  const members = machines.flatMap((m) => m.members);
  const odd = members.filter((m) => m.late || moved.has(keyOfMember(m)));
  const busy = members.filter((m) => m.partitions);
  const say = odd.length ? odd : busy.length < members.length ? busy : [];
  const machine = (m: Machine): CrowdNamed => ({ key: `host:${m.host}`, name: m.host, host: m.host, of: m.members });
  if (!say.length && machines.length <= EVERY) return { named: [...machines].sort((a, b) => a.host.localeCompare(b.host, undefined, { numeric: true })).map(machine), thin: [] };
  const theirs = machines.filter((m) => say.some((x) => x.host === m.host));
  const named = say.length <= SINGLES
    ? members.filter((m) => say.includes(m)).map((m) => ({ key: m.id, name: m.label, host: m.host, of: [m] }))
    : theirs.slice(0, theirs.length > SINGLES ? SINGLES - 1 : SINGLES).map(machine);
  const kept = new Set(named.flatMap((r) => r.of));
  // The ones that were late first, so that what stands out is not lost among the others; the sort keeps the order of the machines.
  return { named, thin: members.filter((m) => !kept.has(m)).sort((a, b) => worst(b) - worst(a)) };
}

export interface CrowdHeights { row: number; line: number; who: number }

/** At the screen of reference: a ribbon, a line, the whole band. */
export function crowdHeights(c: CrowdLanes, late: boolean): CrowdHeights {
  const n = c.named.length, thin = c.thin.length;
  const row = n === 1 ? 36 : n === 2 ? 46 : Math.max(16, Math.min(24, (late ? 118 : 208) / n));
  // Thinner than a pixel past a hundred: the block then reads as one surface, of the colours of its members.
  const line = thin ? Math.max(Math.min(5, 54 / thin), Math.min(1.1, 110 / thin)) : 0;
  return { row, line, who: n * row + (thin ? (n ? 7 : 0) + Math.max(18, thin * line) : 0) };
}

export interface CrowdRow extends CrowdNamed { y: number; h: number }
export interface CrowdLayout {
  rows: CrowdRow[];
  /** The ribbons of the machines and the lines of the others: a path a paint. */
  paths: { paint: string; d: string }[];
  /** The room above and below the members inside a row of a machine. */
  pad: number;
  thin: { y: number; h: number; line: number; of: Member[]; idle: number; hosts: number; late: number; ever: boolean } | null;
  /** Where a row of a machine holds who slowed. */
  marks: number[];
  /** Some member, named or not, holds nothing. */
  idle: boolean;
}

/** The paint of a member that holds nothing. */
const EMPTY = 'var(--border)';
const r = (n: number) => Math.round(n * 100) / 100;

/** `colours`: the runs of the age of a member along the time. `k`: the scale of the drawing. */
export function crowdLayout({ lanes, y0, heights, k, culprits, colours }: {
  lanes: CrowdLanes;
  y0: number;
  heights: CrowdHeights;
  k: number;
  culprits: ReadonlySet<string>;
  colours: (m: Member) => { x: number; w: number; paint: string }[];
}): CrowdLayout {
  const row = heights.row * k, line = heights.line * k, pad = 3 * k;
  const paths = new Map<string, string>();
  const strip = (m: Member, y: number, h: number) => {
    const runs = colours(m);
    const all = m.partitions || !runs.length ? runs : [{ x: runs[0].x, w: runs.at(-1)!.x + runs.at(-1)!.w - runs[0].x, paint: EMPTY }];
    for (const c of all) paths.set(c.paint, `${paths.get(c.paint) ?? ''}M${c.x} ${r(y)}h${r(c.w + 0.3)}v${r(h)}h${-r(c.w + 0.3)}Z`);
  };
  const rows = lanes.named.map((n, i) => ({ ...n, y: y0 + row * i, h: row }));
  for (const v of rows) {
    if (v.of.length < 2) continue;
    const each = (v.h - 2 * pad) / v.of.length;
    v.of.forEach((m, i) => strip(m, v.y + pad + i * each, Math.max(0.7, each * 0.8)));
  }
  const of = lanes.thin;
  const top = y0 + rows.length * row + (rows.length ? 7 * k : 0);
  of.forEach((m, i) => strip(m, top + i * line, Math.max(0.7, line * 0.72)));
  const thin = !of.length ? null : {
    y: top, h: of.length * line, line, of,
    idle: of.filter((m) => !m.partitions).length,
    hosts: new Set(of.map((m) => m.host)).size,
    late: of.filter((m) => m.late).length,
    ever: of.some((m) => worst(m) >= 60),
  };
  return {
    rows, pad, thin,
    paths: [...paths].map(([paint, d]) => ({ paint, d })),
    marks: rows.filter((v) => v.of.length > 1 && v.of.some((m) => culprits.has(m.id))).map((v) => v.y + v.h / 2),
    idle: [...rows.flatMap((v) => v.of), ...of].some((m) => !m.partitions),
  };
}

/** The member under a height: a line of the others, or a member of the row of a machine. */
export function crowdAt(l: CrowdLayout, y: number): Member | null {
  const t = l.thin;
  if (t && y >= t.y && y < t.y + t.h) return t.of[Math.min(t.of.length - 1, Math.floor((y - t.y) / t.line))];
  const v = l.rows.find((v) => y >= v.y && y < v.y + v.h);
  if (!v) return null;
  const each = (v.h - 2 * l.pad) / v.of.length;
  return v.of[Math.max(0, Math.min(v.of.length - 1, Math.floor((y - v.y - l.pad) / each)))];
}

/** What is said at the right of the rows from `from` to `to`, excluded, of one machine. `machine`: the row bears its name already. */
export interface CrowdSide { host: string; from: number; to: number; machine: boolean; members: number; partitions: number; late: boolean }

/** `same`: a row a machine and all hold the same, which is said once. */
export function crowdSides(named: CrowdNamed[]): { same: boolean; groups: CrowdSide[] } {
  const groups: CrowdSide[] = [];
  named.forEach((v, i) => {
    let g = groups.at(-1);
    if (g?.host !== v.host) groups.push((g = { host: v.host, from: i, to: i, machine: v.of.length > 1, members: 0, partitions: 0, late: false }));
    g.to = i + 1;
    g.members += v.of.length;
    g.partitions += v.of.reduce((a, m) => a + m.partitions, 0);
    g.late ||= v.of.some((m) => m.late > 0);
  });
  const same = groups.length > 2 && groups.every((g) => g.machine && g.members === groups[0].members && g.partitions === groups[0].partitions);
  return { same, groups };
}
