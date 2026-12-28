// The geometry of the Members tab of a large consumer group, in px: a band per rack, its machines side by side in it, a line and a bar per
// member, all on one scale against the same fair share; the brokers by rack at the left and a ribbon per broker and rack. The bars of one
// paint are one path, and one hit test finds the object under a point. Pure: no Svelte, no DOM, no sentence.
import { common } from '../../../lib/groupCrowd.ts';
import { link } from '../../../lib/groupDraw.ts';
import type { Broker, GroupModel, Machine, Member, Row } from '../../../lib/groupModel.ts';
import type { Base } from './work.ts';

/** `key`: the host, or the id of the member. */
export interface Pick { kind: 'host' | 'member'; key: string; x: number; y: number; w: number; h: number }
export interface Line { member: Member; host: string; x: number; w: number; cy: number; size: number; late: boolean; /** In the panel of the machine at fault. */ bad: boolean; /** The paints of its bar that are gradients: one path per bar, so that each has the whole of it. */ read: string; unread: string }
export interface Panel { machine: Machine; x: number; y: number; w: number; h: number; /** Its own head; a machine of one member has none. */ head: boolean; bad: boolean; on: boolean }
export interface Band { rack: string | null; y0: number; y1: number; machines: number; members: number; /** 0 to 1, of the load. */ load: number | null }
export interface BrokerBox { broker: Broker | null; y0: number; y1: number; c: number; partitions: number }
export interface RackBox { rack: string | null; y0: number; y1: number; n: number; boxes: BrokerBox[] }
export interface Crowd {
  h: number;
  r0: number;
  r1: number;
  single: boolean;
  /** The beginning that the machines of one member share, written once. */
  stem: string;
  /** The beginning that long member names share, written once, and the name of each member without it. */
  memberStem: string;
  names: Map<string, string>;
  bands: Band[];
  panels: Panel[];
  lines: Line[];
  nameW: number;
  hostW: number;
  left: number;
  /** The end of a bar from the start of its column, and its width. */
  bx: number;
  bw: number;
  px: number;
  /** The fair share: what it is worth, and its x in the first column. */
  fair: number;
  fairX: number;
  fairLines: { x: number; y0: number; y1: number }[];
  bars: { track: string; trackBad: string; paper: string; cover: string; tick: string; edge: string; edgeLate: string };
  racks: RackBox[];
  ribbons: { plain: string; late: string };
  /** The members without partition, when they are too many to be listed: one box for them all. */
  waiting: { y0: number; y1: number; members: number; machines: number } | null;
  picks: Pick[];
}

/** The width of words, for a drawing that has no canvas. */
export type Wide = (text: string, size: number, bold: boolean) => number;
const approximate: Wide = (text, size, bold) => text.length * size * (bold ? 0.57 : 0.54);

const TOP = 40;
const UNDER = 14;
const PAD = 8;
const HEAD = 24;
const BAND_GAP = 8;
const PANEL_HEAD = 23;
const ROW_LEAST = 15;
const SINGLE_LEAST = 19.5;
/** Past this, when they do not hold, the members without partition are one box. */
const WAITING_OVER = 8;
const WAITING_H = 52;
const BROKERS_MOST = 14;

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const r1f = (n: number) => Math.round(n * 10) / 10;
/** A rounded rectangle as a subpath. */
export function box(x: number, y: number, w: number, h: number, r = 3): string {
  const k = Math.max(0, Math.min(r, w / 2, h / 2));
  return `M${r1f(x + k)} ${r1f(y)}h${r1f(w - 2 * k)}q${r1f(k)} 0 ${r1f(k)} ${r1f(k)}v${r1f(h - 2 * k)}q0 ${r1f(k)} ${r1f(-k)} ${r1f(k)}h${r1f(2 * k - w)}q${r1f(-k)} 0 ${r1f(-k)} ${r1f(-k)}v${r1f(2 * k - h)}q0 ${r1f(-k)} ${r1f(k)} ${r1f(-k)}z`;
}

/** What a bar counts for a member. */
export const worthOf = (m: Member, base: Base) => (base === 'messages' ? (m.produced ?? 0) : m.partitions);
/** What a bar shows of the whole that was read, or is up to date. */
export function readShare(m: Member, base: Base): number {
  if (!m.late) return 1;
  if (base === 'messages') return m.produced ? Math.min(1, (m.read ?? 0) / m.produced) : 1;
  return m.partitions ? Math.max(0, 1 - m.late / m.partitions) : 1;
}

/** The members without partition are listed as the others, and become one box only when the drawing cannot hold them. */
export function crowdGeometry(o: Ask): Crowd {
  const all = layout(o, false);
  return all.h > o.h && o.model.members.filter((m) => !m.partitions).length > WAITING_OVER ? layout(o, true) : all;
}

interface Ask {
  /** What is drawn: the whole, or the part that the filter keeps. */
  model: GroupModel;
  /** The whole consumer group: the fair share is its own. */
  whole: GroupModel;
  base: Base;
  w: number;
  h: number;
  /** The machine detailed at the right. */
  on?: string | null;
  /** The words of the value of a member. */
  text: (m: Member, most: number) => string;
  wide?: Wide;
}

function layout(o: Ask, fold: boolean): Crowd {
  const { model, whole, base, w, h, on = null, text, wide = approximate } = o;
  const worth = (m: Member) => worthOf(m, base);
  const total = sum(model.members, worth);
  const fair = (base === 'messages' ? (whole.total.produced ?? sum(whole.members, worth)) : sum(whole.members, worth)) / Math.max(1, whole.members.length);
  const most = Math.max(fair, ...model.members.map(worth), 0);
  const extra = Math.max(0, w - 1131);
  const r0 = (w < 1100 ? 218 : 252) + Math.round(0.16 * extra);
  const r1 = w - 14;

  // ── who is listed, and the bands of the racks: the machine at fault first, the others by name
  const idle = model.members.filter((m) => !m.partitions);
  const hidden = fold;
  const listed = (m: Machine) => (hidden ? m.members.filter((q) => q.partitions) : m.members);
  const machines = model.machines.filter((m) => listed(m).length);
  const byName = new Intl.Collator(undefined, { numeric: true }).compare;
  const rank = (m: Machine) => (m.late ? (m.lag ?? 0) : -1);
  const groups = [...model.racks, null]
    .map((rack) => ({ rack, of: machines.filter((m) => m.rack === rack).sort((a, b) => rank(b) - rank(a) || byName(a.host, b.host)) }))
    .filter((g) => g.of.length);
  const single = !hidden && machines.length > 1 && machines.every((m) => listed(m).length === 1);
  const stem = single ? common(machines.map((m) => m.host)) : '';
  const left = model.members.some((m) => m.leads) ? 17 : single ? 6 : 10;
  const side = single ? 6 : 10;
  // Long names lose their common beginning, but not its last word: « scorer-18 » rather than « 18 ».
  const labels = machines.flatMap((m) => listed(m).map((q) => q.label));
  const shared = labels.some((l) => wide(l, 13, true) > 80) ? common(labels) : '';
  const memberStem = shared.slice(0, Math.max(...['.', '-', '_'].map((c) => shared.slice(0, -1).lastIndexOf(c))) + 1);
  const names = new Map(machines.flatMap((m) => listed(m).map((q) => [q.id, q.label.slice(memberStem.length)] as const)));
  const nameW = Math.min(150, Math.max(0, ...[...names.values()].map((l) => wide(l, 13, true))) + 8);
  const hostW = single ? Math.max(0, ...machines.map((m) => wide(m.host.slice(stem.length), 13, false))) + 12 : 0;
  const valueMost = Math.max(0, ...machines.flatMap((m) => listed(m).map((q) => wide(text(q, most), 13, !!q.late)))) + 8;

  const inner = r1 - r0 - 2 * PAD;
  const gap = single ? 18 : 8;
  const least = Math.max(single ? 220 : 168, left + nameW + hostW + valueMost + 20 + side);
  const fits = Math.max(1, Math.floor((inner + gap) / (least + gap)));
  const waiting = hidden ? WAITING_H + BAND_GAP : 0;
  const room = h - UNDER - TOP - waiting - BAND_GAP * Math.max(0, groups.length - 1) - groups.length * (HEAD + PAD);
  const widest = Math.max(1, ...groups.map((g) => g.of.length));
  const linesOf = (cols: number) => sum(groups, (g) => Math.ceil(g.of.length / cols));
  let cols = Math.min(fits, widest);
  if (single) cols = Array.from({ length: fits }, (_, i) => i + 1).find((c) => room / linesOf(c) >= SINGLE_LEAST) ?? fits;
  // A machine alone in its band has the width of it: its members stand in columns.
  const subOf = (g: (typeof groups)[number]) => (!single && g.of.length === 1 ? Math.min(fits, Math.max(1, Math.ceil(listed(g.of[0]).length / 12))) : 1);
  const rowsOf = (g: (typeof groups)[number]) => Math.max(1, ...g.of.map((m) => Math.ceil(listed(m).length / subOf(g))));
  // The lines of the bands share the height, each by the members it holds; under the least height the drawing grows.
  const bandLines = groups.map((g) => ({ n: Math.ceil(g.of.length / cols), rows: single ? 1 : rowsOf(g) }));
  const units = sum(bandLines, (b) => b.n * b.rows);
  const chrome = sum(bandLines, (b) => (single ? 0 : b.n * (PANEL_HEAD + 5 + 4)));
  const share = (room - chrome) / Math.max(1, units);
  // With a handful of readers left, their lines keep the size of a line.
  const rh = groups.length ? Math.max(single ? SINGLE_LEAST : ROW_LEAST, hidden ? Math.min(34, share) : share) : ROW_LEAST;

  const bx = left + nameW + hostW;
  const colOf = (b: (typeof bandLines)[number], i: number) => Math.floor(single ? i / b.n : i % cols);
  const columns = Math.max(cols, ...groups.map(subOf));
  const values = Array.from({ length: columns }, (_, c) => (columns > cols ? valueMost : 8 + Math.max(0, ...groups.flatMap((g, k) => g.of.filter((_, i) => colOf(bandLines[k], i) === c).flatMap((m) => listed(m).map((q) => wide(text(q, most), 13, !!q.late)))))));
  const bw = Math.max(20, (inner - gap * (columns - 1) - sum(values, (v) => v)) / columns - bx - side);
  const colW = values.map((v) => bx + bw + v + side);
  const colX = colW.map((_, c) => r0 + PAD + sum(colW.slice(0, c), (v) => v + gap));
  const px = most > 0 ? bw / most : 0;
  const fairX = bx + fair * px;

  const bars = { track: '', trackBad: '', paper: '', cover: '', tick: '', edge: '', edgeLate: '' };
  const bands: Band[] = [];
  const panels: Panel[] = [];
  const lines: Line[] = [];
  const fairLines: Crowd['fairLines'] = [];
  const memberPicks: Pick[] = [];
  const hostPicks: Pick[] = [];
  const someOk = machines.some((m) => !m.late);

  const put = (m: Member, host: string, x: number, wCol: number, cy: number, bad: boolean, rowH: number) => {
    const bh = Math.min(16, Math.max(3, rowH * 0.62));
    const by = cy - bh / 2;
    const value = worth(m);
    const len = value ? Math.max(2, value * px) : 0;
    const full = readShare(m, base);
    const late = !!m.late;
    bars[bad ? 'trackBad' : 'track'] += box(x + bx, by, bw, bh);
    let read = '';
    let unread = '';
    if (len) {
      bars.paper += box(x + bx, by, len, bh);
      if (late) {
        unread = box(x + bx, by, len, bh);
        if (full > 0) bars.cover += box(x + bx, by, len * full, bh, 1);
        if (full < 1) bars.tick += box(x + bx + len * full - 1.5, by, 1.5, bh, 0);
      }
      if (!late || full > 0) read = box(x + bx, by, len * full, bh, late ? 1 : 3);
      bars[late ? 'edgeLate' : 'edge'] += box(x + bx, by, len, bh);
    }
    lines.push({ member: m, host, x, w: wCol, cy, size: bh, late, bad, read, unread });
    memberPicks.push({ kind: 'member', key: m.id, x, y: cy - rowH / 2, w: wCol, h: rowH });
  };

  let y = TOP;
  groups.forEach((g, k) => {
    const b = bandLines[k];
    const lh = single ? rh : PANEL_HEAD + 5 + b.rows * rh + 4;
    const y0 = y;
    // The head of a rack counts all its machines and members, those folded away too.
    const inRack = model.machines.filter((m) => m.rack === g.rack);
    const all = inRack.flatMap((m) => m.members);
    bands.push({ rack: g.rack, y0, y1: y0 + HEAD + PAD + b.n * lh, machines: inRack.length, members: all.length, load: total ? sum(all, worth) / total : null });
    g.of.forEach((m, i) => {
      const c = colOf(b, i);
      const l = Math.floor(single ? i % b.n : i / cols);
      const alone = subOf(g) > 1;
      const x = colX[c];
      const wCol = alone ? inner : colW[c];
      const top = y0 + HEAD + l * lh;
      const bad = !!m.late && someOk;
      const height = single ? lh : lh - 4;
      panels.push({ machine: m, x, y: top, w: wCol, h: height, head: !single, bad, on: m.host === on });
      hostPicks.push({ kind: 'host', key: m.host, x, y: top, w: wCol, h: height });
      const of = listed(m);
      if (single) {
        put(of[0], m.host, x, wCol, top + lh / 2, bad, lh);
        return;
      }
      const sub = subOf(g);
      const per = Math.ceil(of.length / sub);
      of.forEach((q, j) => {
        const sc = Math.floor(j / per);
        put(q, m.host, alone ? colX[sc] : x, alone ? colW[sc] : wCol, top + PANEL_HEAD + ((j % per) + 0.5) * rh, bad, rh);
      });
      for (let sc = 0; sc < Math.min(sub, Math.ceil(of.length / per)); sc++) fairLines.push({ x: (alone ? colX[sc] : x) + fairX, y0: top + PANEL_HEAD, y1: top + height - 2 });
    });
    if (single) for (let c = 0; c * b.n < g.of.length; c++) fairLines.push({ x: colX[c] + fairX, y0: y0 + HEAD, y1: y0 + HEAD + Math.min(b.n, g.of.length - c * b.n) * lh });
    y = bands[k].y1 + BAND_GAP;
  });
  const waits = hidden
    ? { y0: y, y1: y + WAITING_H, members: idle.length, machines: model.machines.filter((m) => !m.partitions).length }
    : null;
  if (waits) y = waits.y1 + BAND_GAP;
  const height = Math.max(h, y - BAND_GAP + UNDER);
  const foot = height - UNDER;

  // ── the brokers by rack, and what each one serves to each rack of members
  const rowWorth = (m: Member) => {
    const each = m.partitions ? worth(m) / m.partitions : 0;
    return (r: Row) => (base === 'messages' ? (r.produced ?? each) : 1);
  };
  const served = groups.map((g) => g.of.flatMap((m) => m.members.flatMap((q) => q.rows.filter((r) => r.leader !== null).map((r) => ({ leader: r.leader!, late: r.late, v: rowWorth(q)(r), host: m.host })))));
  const byBroker = new Map<number, number>();
  for (const list of served) for (const s of list) byBroker.set(s.leader, (byBroker.get(s.leader) ?? 0) + s.v);
  const collapsed = model.brokers.length > BROKERS_MOST;
  const rackGroups = [...model.racks, null].map((rack) => ({ rack, of: model.brokers.filter((q) => q.rack === rack) })).filter((g) => g.of.length);
  const sources = rackGroups.map((g) => ({ ...g, boxes: collapsed ? [{ broker: null as Broker | null, ids: g.of.map((q) => q.id), partitions: sum(g.of, (q) => q.partitions) }] : g.of.map((q) => ({ broker: q as Broker | null, ids: [q.id], partitions: q.partitions })) }));
  const nBoxes = sum(sources, (g) => g.boxes.length);
  const gapR = 10;
  const leastBox = 25;
  const spare = Math.max(0, foot - TOP - rackGroups.length * (HEAD + 6) - gapR * Math.max(0, rackGroups.length - 1) - leastBox * nBoxes);
  const weigh = (ids: number[]) => sum(ids, (id) => byBroker.get(id) ?? 0);
  const allWeight = sum([...byBroker.values()], (v) => v);
  const heightOf = (ids: number[]) => leastBox + (allWeight ? (spare * weigh(ids)) / allWeight : spare / Math.max(1, nBoxes));
  const room4 = bands.map((b, k) => {
    const v = sum(served[k], (s) => s.v);
    return v ? (b.y1 - b.y0 - HEAD - PAD) / v : Infinity;
  });
  const boxesK = sources.flatMap((g) => g.boxes).map((q) => (weigh(q.ids) ? (heightOf(q.ids) - 7) / weigh(q.ids) : Infinity));
  const k0 = Math.min(...room4, ...boxesK);
  const k = Number.isFinite(k0) ? Math.max(0, k0) : 0;
  const starts = new Map<number, number>();
  const boxOf = new Map<number, number>();
  let by = TOP;
  const racks: RackBox[] = sources.map((g) => {
    const y0 = by;
    by += HEAD;
    const boxes = g.boxes.map((q) => {
      const hb = heightOf(q.ids);
      const c = by + hb / 2;
      for (const id of q.ids) boxOf.set(id, q.ids[0]);
      starts.set(q.ids[0], c - (weigh(q.ids) * k) / 2);
      const out = { broker: q.broker, y0: by, y1: by + hb, c, partitions: q.partitions };
      by += hb;
      return out;
    });
    by += 6;
    const out = { rack: g.rack, y0, y1: by, n: g.of.length, boxes };
    by += gapR;
    return out;
  });

  const flows: { source: number; l: number; y0: number; y1: number; x1: number; late: boolean }[] = [];
  bands.forEach((band, i) => {
    const list = served[i];
    const lateHosts = groups[i].of.filter((m) => m.late);
    const guilty = lateHosts.length === 1 ? panels.find((p) => p.machine === lateHosts[0]) : undefined;
    const all = sum(list, (s) => s.v) * k;
    const late = sum(list.filter((s) => s.late), (s) => s.v) * k;
    const top = (band.y0 + HEAD + band.y1 - PAD - all) / 2;
    // The late ones head the pile of their rack.
    let red = top;
    let blue = top + late;
    for (const kind of [true, false])
      for (const q of new Set(model.brokers.map((b) => boxOf.get(b.id)!))) {
        const l = sum(list.filter((s) => boxOf.get(s.leader) === q && s.late === kind), (s) => s.v) * k;
        if (!l) continue;
        flows.push({ source: q, l, y0: 0, y1: kind ? red : blue, x1: kind && guilty ? guilty.x + 1 : r0 + 1, late: kind });
        if (kind) red += l;
        else blue += l;
      }
  });
  // Each broker sends to the racks from the first to the last: its ribbons do not cross as they leave it.
  for (const f of [...flows].sort((a, b) => a.y1 - b.y1)) {
    f.y0 = starts.get(f.source) ?? TOP;
    starts.set(f.source, f.y0 + f.l);
  }
  const ribbons = { plain: '', late: '' };
  for (const f of flows) {
    const t = Math.max(1, f.l - 0.6);
    ribbons[f.late ? 'late' : 'plain'] += link(154, f.y0 + 0.3, f.x1, f.y1 + 0.3, t, t);
  }

  return { h: height, r0, r1, single, stem, memberStem, names, bands, panels, lines, nameW, hostW, left, bx, bw, px, fair, fairX: colX.length ? colX[0] + fairX : r0 + fairX, fairLines, bars, racks, ribbons, waiting: waits, picks: [...hostPicks, ...memberPicks] };
}

/** The object under a point: a member line before the panel that holds it. */
export function hit(c: Crowd, x: number, y: number): Pick | null {
  const inside = (p: Pick) => x >= p.x && x <= p.x + p.w && y >= p.y && y <= p.y + p.h;
  return c.picks.find((p) => p.kind === 'member' && inside(p)) ?? c.picks.find((p) => p.kind === 'host' && inside(p)) ?? null;
}
