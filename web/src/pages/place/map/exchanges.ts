// The drawing of the exchanges: families of topics, the racks of the leaders, the consumer groups and the followers,
// with one scale for every ribbon. Pure: what is not measured has no ribbon, never one of 0.
import type { ExchangeOnly, Exchanges } from '../../../lib/api/home.ts';
import { narrowed, widened } from '../../../lib/zoomOn.ts';

/** A sum of rates as it is said: 0 with partitions out of it is not a measure, nothing was read of what was exchanged. */
export const measuredRate = (rate: number | undefined, unmeasured?: number): number | undefined => (rate === 0 && unmeasured ? undefined : rate);

/** The messages a second of each family and consumer group that were counted, by `family:<name>` or `group:<name>`. */
export function messagesOf(x: Pick<Exchanges, 'families' | 'groups'> | null): Map<string, number> {
  const out = new Map<string, number>();
  const add = (kind: string, l: { name: string; rate?: number; unmeasured?: number; others?: boolean }) => {
    const rate = measuredRate(l.rate, l.unmeasured);
    if (rate !== undefined && !l.others) out.set(`${kind}:${l.name}`, rate);
  };
  for (const f of x?.families ?? []) add('family', f);
  for (const g of x?.groups ?? []) add('group', g);
  return out;
}

export interface Line {
  id: string;
  name: string;
  others: boolean;
  /** Topics of a family, consumer groups of a line. */
  count: number;
  rate?: number;
  state?: 'late' | 'stopped' | 'ok';
  unmeasured: number;
}
/** A broker, or a machine in a crowd, inside its rack. */
export interface Row {
  id: string;
  label: string;
  rate?: number;
  unmeasured?: number;
}
export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}
export interface RackBox extends Box {
  name: string;
  rate?: number;
  unmeasured: number;
  /** Part of what is written, 0 to 1. */
  share?: number;
  rows: (Row & Box)[];
}
export interface CopyBox extends Box {
  rack: string;
  rate?: number;
  /** What comes from another rack. */
  crossing?: number;
  /** The replicas copied to this rack, and those out of the ISR (0 when all are in sync). */
  copies: number;
  late: number;
  /** Some link that reaches this rack has no measured rate: the rate is a floor. */
  partial: boolean;
}
export interface Ribbon {
  kind: 'produced' | 'read' | 'copy';
  from: string;
  to: string;
  /** Absent for a link of copies whose rate is not measured: it is drawn thin and dashed, never as 0. */
  rate?: number;
  /** A copy that leaves its rack. */
  crosses: boolean;
  /** Of a copy: the replicas the link carries and those out of the ISR. */
  copies: number;
  late: number;
  points: { x: number; y: number; w: number }[];
}
export interface Drawing {
  width: number;
  height: number;
  cols: { p: [number, number]; r: [number, number]; g: [number, number] };
  families: (Line & Box)[];
  racks: RackBox[];
  groups: (Line & Box)[];
  copies: CopyBox[];
  ribbons: Ribbon[];
  /** Where the heading of the copies is written. */
  copiesTop: number;
}

export const OTHERS = 'others';
const TOP = 40;
const FOOT = 30;
const HEAD = 40;
const ROW = 17;
const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));
const sum = <T>(l: readonly T[], f: (v: T) => number) => l.reduce((a, v) => a + f(v), 0);
const known = (l: (number | undefined)[]) => (l.every((v) => v === undefined) ? undefined : sum(l, (v) => v ?? 0));

/** At most `max` lines: the last ones are gathered with the line of the others. */
export function fold(lines: Line[], max: number): Line[] {
  if (lines.length <= max) return lines;
  const named = lines.filter((l) => !l.others);
  const rest = [...named.slice(max - 1), ...lines.filter((l) => l.others)];
  return [...named.slice(0, max - 1), { id: OTHERS, name: '', others: true, count: sum(rest, (l) => l.count), rate: known(rest.map((l) => l.rate)), unmeasured: sum(rest, (l) => l.unmeasured) }];
}

// Boxes as tall as their ribbons, at least `min`; what is left of the room is shared.
function stack<T extends { rate?: number }>(l: T[], x: number, w: number, y0: number, room: number, min: number, gap: number, k: number): (T & Box)[] {
  const need = (v: T) => Math.max(min, (v.rate ?? 0) * k + 6);
  const free = Math.max(0, room - gap * (l.length - 1) - sum(l, need)) / l.length;
  let y = y0;
  return l.map((v) => {
    const h = need(v) + free;
    const box = { ...v, x, y, w, h };
    y += h + gap;
    return box;
  });
}

// The largest scale at which a stack still holds in its room.
function scaleOf(l: { rate?: number }[], room: number, min: number, gap: number): number {
  const most = Math.max(0, ...l.map((v) => v.rate ?? 0));
  if (!most) return Infinity;
  let a = 0;
  let b = room / most;
  for (let i = 0; i < 40; i++) {
    const m = (a + b) / 2;
    if (sum(l, (v) => Math.max(min, (v.rate ?? 0) * m + 6)) + gap * (l.length - 1) > room) b = m;
    else a = m;
  }
  return a;
}

export function layout(data: Exchanges, rows: Map<string, Row[]>, width: number, height: number): Drawing {
  const W = Math.max(720, width);
  const pw = clamp(W * 0.18, 150, 300);
  const rw = clamp(W * 0.29, 230, 480);
  const gw = clamp(W * 0.25, 190, 420);
  const p: [number, number] = [14, 14 + pw];
  const g: [number, number] = [W - 14 - gw, W - 14];
  const r0 = p[1] + (g[0] - p[1] - rw) / 2;
  const r: [number, number] = [r0, r0 + rw];

  const names = data.racks.map((x) => x.name);
  const copyH = names.length > 4 ? 24 : 40;
  const copyGap = names.length > 4 ? 4 : 8;
  const copiesH = names.length * copyH + Math.max(0, names.length - 1) * copyGap;
  // The rows of a rack, on as many columns as hold 140 px each.
  const maxCols = Math.max(1, Math.floor((rw - 24) / 140));
  const needs = names.map((n) => HEAD + Math.ceil((rows.get(n)?.length ?? 0) / maxCols) * ROW);
  const racksNeed = sum(needs, (v) => v) + 12 * Math.max(0, names.length - 1);
  const H = Math.max(height, TOP + FOOT + Math.max(racksNeed, copiesH + 34 + 3 * 28));
  const room = H - TOP - FOOT;
  const gRoom = room - copiesH - 34;

  const families = fold(
    data.families.map((f) => ({ id: f.others ? OTHERS : `n:${f.name}`, name: f.name, others: !!f.others, count: f.topics, rate: measuredRate(f.rate, f.unmeasured), unmeasured: f.unmeasured ?? 0 })),
    Math.max(3, Math.floor((room + 7) / 33)),
  );
  const groups = fold(
    data.groups.map((x) => ({ id: x.others ? OTHERS : `n:${x.name}`, name: x.name, others: !!x.others, count: x.groups, rate: measuredRate(x.rate, x.unmeasured), state: x.state, unmeasured: x.unmeasured ?? 0 })),
    Math.max(3, Math.floor((gRoom + 5) / 28)),
  );

  // Flows of the lines that were gathered are added up.
  const flows = (l: { id: string; rack: string; rate: number }[], lines: Line[]) => {
    const shown = new Set(lines.map((x) => x.id));
    const out = new Map<string, { id: string; rack: string; rate: number }>();
    for (const f of l) {
      const id = shown.has(f.id) ? f.id : OTHERS;
      const key = JSON.stringify([id, f.rack]);
      const got = out.get(key);
      if (got) got.rate += f.rate;
      else out.set(key, { id, rack: f.rack, rate: f.rate });
    }
    return [...out.values()].filter((f) => f.rate > 0);
  };
  const written = flows(data.to_rack.map((f) => ({ id: f.others ? OTHERS : `n:${f.family}`, rack: f.rack, rate: f.rate })), families);
  const read = flows(data.from_rack.map((f) => ({ id: f.others ? OTHERS : `n:${f.group}`, rack: f.rack, rate: f.rate })), groups);
  // The replicas and the late ones are counted on every link; the rates only on those that are measured.
  const copied = data.copies.filter((c) => (c.rate ?? 0) > 0).map((c) => ({ ...c, rate: c.rate! }));
  // A rate measured at 0 is measured; a late link that carries nothing is still drawn, dashed, like one that is not measured.
  const blind = data.copies.filter((c) => (c.rate === undefined || c.rate === 0) && (c.out_of_sync ?? 0) > 0);

  const copiesTop = H - FOOT - copiesH;
  const copies: CopyBox[] = names.map((rack, i) => {
    const all = data.copies.filter((c) => c.to === rack);
    const mine = data.copies.filter((c) => c.to === rack && c.rate !== undefined).map((c) => ({ ...c, rate: c.rate! }));
    const measured = mine.length > 0 || (all.length === 0 && data.total.in !== undefined);
    return { rack, x: g[0], y: copiesTop + i * (copyH + copyGap), w: gw, h: copyH, rate: measured ? sum(mine, (c) => c.rate) : undefined, crossing: measured ? sum(mine.filter((c) => c.from !== rack), (c) => c.rate) : undefined, partial: measured && all.some((c) => c.rate === undefined), copies: sum(all, (c) => c.copies ?? 0), late: sum(all, (c) => c.out_of_sync ?? 0) };
  });

  const inOf = new Map(names.map((n) => [n, sum(written.filter((f) => f.rack === n), (f) => f.rate)]));
  const outOf = new Map(names.map((n) => [n, sum(read.filter((f) => f.rack === n), (f) => f.rate) + sum(copied.filter((c) => c.from === n), (c) => c.rate)]));
  const extra = Math.max(0, room - racksNeed) / Math.max(1, names.length);
  let y = TOP;
  const racks: RackBox[] = data.racks.map((rack, i) => {
    const h = needs[i] + extra;
    const l = rows.get(rack.name) ?? [];
    const per = Math.max(1, Math.floor((h - HEAD) / ROW));
    const cols = Math.max(1, Math.ceil(l.length / per));
    const deep = Math.max(1, Math.ceil(l.length / cols));
    const cw = (rw - 24) / cols;
    const rh = Math.min(40, (h - HEAD) / deep);
    const y1 = y + 32 + (h - HEAD - deep * rh) / 2;
    const box = {
      name: rack.name,
      x: r[0],
      y,
      w: rw,
      h,
      rate: measuredRate(rack.rate, rack.unmeasured),
      unmeasured: rack.unmeasured ?? 0,
      share: rack.rate !== undefined && data.total.in && !rack.unmeasured && !data.total.in_unmeasured ? rack.rate / data.total.in : undefined,
      rows: l.map((row, k) => ({ ...row, x: r[0] + 16 + Math.floor(k / deep) * cw, y: y1 + (k % deep) * rh, w: cw, h: rh })),
    };
    y += h + 12;
    return box;
  });

  const k0 = Math.min(
    scaleOf(families, room, 26, 7),
    scaleOf(groups, gRoom, 23, 5),
    ...racks.map((x) => (x.h - 16) / Math.max(inOf.get(x.name)!, outOf.get(x.name)!)),
    ...copies.map((c) => (c.h - 4) / (c.rate ?? 0)),
  );
  const k = Number.isFinite(k0) ? k0 : 0;
  const P = stack(families, p[0], pw, TOP, room, 26, 7, k);
  const G = stack(groups, g[0], gw, TOP, gRoom, 23, 5, k);

  // One end of a ribbon: the ribbons of a box are centred on it, one under the other.
  const used = new Map<string, number>();
  const at = (key: string, box: Box, total: number, rate: number) => {
    const before = used.get(key) ?? 0;
    used.set(key, before + rate);
    return box.y + box.h / 2 + (before + rate / 2 - total / 2) * k;
  };
  const point = (x: number, y: number, rate: number) => ({ x, y, w: Math.max(0.8, rate * k) });
  const rackAt = new Map(racks.map((x, i) => [x.name, { box: x, i }]));
  const ribbons: Ribbon[] = [];

  const familyAt = new Map(P.map((x, i) => [x.id, { box: x, i }]));
  const sent = new Map(P.map((x) => [x.id, sum(written.filter((f) => f.id === x.id), (f) => f.rate)]));
  for (const f of written.filter((f) => familyAt.has(f.id) && rackAt.has(f.rack)).sort((a, b) => rackAt.get(a.rack)!.i - rackAt.get(b.rack)!.i || familyAt.get(a.id)!.i - familyAt.get(b.id)!.i)) {
    const from = at(`p${f.id}`, familyAt.get(f.id)!.box, sent.get(f.id)!, f.rate);
    const to = at(`in${f.rack}`, rackAt.get(f.rack)!.box, inOf.get(f.rack)!, f.rate);
    ribbons.push({ kind: 'produced', from: f.id, to: f.rack, rate: f.rate, crosses: false, copies: 0, late: 0, points: [point(p[1], from, f.rate), point(r[0], to, f.rate)] });
  }

  const groupAt = new Map(G.map((x) => [x.id, x]));
  const copyAt = new Map(copies.map((c) => [c.rack, c]));
  const leaving = [
    ...read.flatMap((f) => (groupAt.has(f.id) ? [{ kind: 'read' as const, rack: f.rack, to: f.id, key: `g${f.id}`, box: groupAt.get(f.id)! as Box, rate: f.rate, copies: 0, late: 0 }] : [])),
    ...[...copied, ...blind.map((c) => ({ ...c, rate: 0 }))].flatMap((c) => (copyAt.has(c.to) ? [{ kind: 'copy' as const, rack: c.from, to: c.to, key: `c${c.to}`, box: copyAt.get(c.to)! as Box, rate: c.rate, copies: c.copies ?? 0, late: c.out_of_sync ?? 0 }] : [])),
  ].filter((l) => rackAt.has(l.rack));
  leaving.sort((a, b) => a.box.y - b.box.y || rackAt.get(a.rack)!.i - rackAt.get(b.rack)!.i);
  const arriving = new Map<string, number>();
  for (const l of leaving) arriving.set(l.key, (arriving.get(l.key) ?? 0) + l.rate);
  for (const l of leaving) {
    const from = at(`out${l.rack}`, rackAt.get(l.rack)!.box, outOf.get(l.rack)!, l.rate);
    const to = at(l.key, l.box, arriving.get(l.key)!, l.rate);
    ribbons.push({ kind: l.kind, from: l.rack, to: l.to, rate: l.kind === 'copy' && !l.rate ? undefined : l.rate, crosses: l.kind === 'copy' && l.rack !== l.to, copies: l.copies, late: l.late, points: [point(r[1], from, l.rate), point(g[0], to, l.rate)] });
  }

  return { width: W, height: H, cols: { p, r, g }, families: P, racks, groups: G, copies, ribbons, copiesTop };
}

/** The three things of the exchanges that a second click shows alone. */
export const ONLY = ['family', 'topic', 'group'] as const;
export type OnlyKind = (typeof ONLY)[number];

/** What the address narrows the exchanges to; at most one of the three. */
export function onlyOf(q: URLSearchParams): ExchangeOnly {
  const kind = ONLY.find((k) => q.get(k));
  return kind ? { [kind]: q.get(kind)! } : {};
}

/** The choice `lu` of a family, a topic or a consumer group as `[kind, name]`; null for any other thing. */
export function pickedOf(lu: string | null): [OnlyKind, string] | null {
  const cut = lu ? lu.indexOf(':') : -1;
  const kind = ONLY.find((k) => k === lu?.slice(0, cut));
  return kind && lu && lu.length > cut + 1 ? [kind, lu.slice(cut + 1)] : null;
}

/** The query narrowed to what `lu` chooses, the other narrowings gone; null for a thing that cannot be, or already is. */
export function exchangeZoom(q: URLSearchParams, lu: string): string | null {
  const p = pickedOf(lu);
  return p ? narrowed(q, lu, { [p[0]]: p[1] }, ONLY.filter((k) => k !== p[0])) : null;
}
/** The query without its narrowing and the choice; null when it holds none. */
export const exchangeUndo = (q: URLSearchParams): string | null => widened(q, [...ONLY]);

/**
 * Whether a ribbon touches what is chosen, null when the choice is not in the drawing (nothing is then pale). A rack touches what
 * it receives, what is read there and the copies that start or end there; a broker or a machine, those of its rack.
 */
export function touches(r: Pick<Ribbon, 'kind' | 'from' | 'to'>, lu: string | null, rackOf: (kind: string, name: string) => string | undefined, lines: { families: string[]; groups: string[] }): boolean | null {
  const cut = lu ? lu.indexOf(':') : -1;
  if (!lu || cut < 0) return null;
  const [kind, name] = [lu.slice(0, cut), lu.slice(cut + 1)];
  if (kind === 'family' || kind === 'topic') return lines.families.includes(`n:${name}`) ? r.kind === 'produced' && r.from === `n:${name}` : null;
  if (kind === 'group') return lines.groups.includes(`n:${name}`) ? r.kind === 'read' && r.to === `n:${name}` : null;
  const rack = kind === 'rack' ? name : rackOf(kind, name);
  if (rack === undefined) return null;
  return r.kind === 'produced' ? r.to === rack : r.kind === 'read' ? r.from === rack : r.from === rack || r.to === rack;
}
