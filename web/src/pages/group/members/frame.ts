// The geometry of the drawing of the Members tab of a consumer group, in px: brokers by rack at the left, a panel by machine with a row and a
// bar by member, the ribbons between them, the line of the fair share. Pure: no Svelte, no DOM, no sentence.
import { partitionKey, type Chosen } from '../../../lib/groupChoice.ts';
import type { Broker, GroupModel, Machine, Member, Row } from '../../../lib/groupModel.ts';
import type { Base, Move, Work } from './work.ts';

export type { Chosen };

export type How = 'held' | 'gives' | 'waits';
export type Say = 'full' | 'name' | 'number' | 'none';
export type Tone = 'plain' | 'hot' | 'late' | 'waited';
/** `done`: the part read of what is produced, null when not measured. `tx`, `ty`: the start of the words (their middle for a number). */
export interface Stuck { at: number; least: boolean }
export interface Part { row: Row; how: How; x: number; x1: number; done: number | null; hot: boolean; on: boolean; say: Say; tx: number; ty: number; plate: boolean }
export interface Line { member: Member; c: number; y0: number; y1: number; x1: number; parts: Part[]; over: boolean; tired: boolean; gives: boolean }
/** `racks`: those its members declare. */
export interface Panel { machine: Machine; y0: number; y1: number; late: boolean; racks: string[]; lines: Line[] }
export interface BrokerBox { broker: Broker; y0: number; y1: number; c: number; heavy: boolean }
/** `n` brokers; beyond 14 in all, `brokers` is empty: the rack is one box. `rack`: null when not declared. */
export interface RackBox { rack: string | null; y0: number; y1: number; n: number; brokers: BrokerBox[] }
/** `y0` at the broker, `y1` at the member, the top of each end; `broker` null: from the box of `rack`. */
export interface Ribbon { broker: number | null; rack: string | null; member: string; rows: Row[]; y0: number; y1: number; w: number; tone: Tone }
export interface Arrow { move: Move; x0: number; y0: number; x1: number; y1: number }
export interface MembersFrame {
  x: { b0: number; b1: number; m0: number; s0: number; s1: number; v0: number; h0: number; h1: number };
  top: number;
  foot: number;
  /** The height the drawing needs: more than the one received when the least rows do not hold in it. */
  h: number;
  rowH: number;
  barH: number;
  /** px of a message a second, or of a partition. */
  px: number;
  fairX: number | null;
  /** One line of words by member. */
  tight: boolean;
  racks: RackBox[];
  machines: Panel[];
  /** The partitions without reader, outside a convergence. */
  orphans: { y0: number; y1: number; rows: Row[] } | null;
  ribbons: Ribbon[];
  arrows: Arrow[];
}

/** The width of words, for a drawing that has no canvas. */
export type Wide = (text: string, size: number, bold: boolean) => number;
const approximate: Wide = (text, size, bold) => text.length * (size >= 15 ? 9 : bold ? 6.9 : 7.5);

const TOP = 40;
const UNDER = 14;
const GAP = 12;
const ROW_LEAST = 34;
const RACK_HEAD = 24;
const RACK_PAD = 6;
const RACK_GAP = 10;
const BROKER_LEAST = 25;
const BOX_LEAST = 40;
const BROKERS_MOST = 14;
const DONE = 0.97;
/** A bar wide enough to say its broker, at the widest bars of reference (416 px). */
const NAMED = 150;
const DRAWN: Record<Tone, number> = { waited: 0, plain: 0, hot: 1, late: 2 };

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const keyOf = (r: Row) => partitionKey(r.topic, r.partition);

export function membersFrame({ model, work, base, chosen, w, h, wide = approximate }: { model: GroupModel; work: Work; base: Base; chosen: Chosen | null; w: number; h: number; wide?: Wide }): MembersFrame {
  const m0 = 240 + Math.round((w - 1131) / 5);
  const x = { b0: 14, b1: 158, m0, s0: m0 + 168, s1: w - 307, v0: w - 296, h0: w - 165, h1: w - 14 };
  const worth = (r: Row) => (base === 'messages' ? (r.produced ?? 0) : 1);
  const picked = chosen ? (chosen.kind === 'partition' ? chosen.key : null) : work.shown ? keyOf(work.shown) : null;
  const isOn = (r: Row) => keyOf(r) === picked || (chosen?.kind === 'topic' && chosen.key === r.topic);

  const order = model.machines.flatMap((m) => m.members);
  const bars = new Map(order.map((m) => {
    const gives = work.gives.get(m.id) ?? [], waits = work.waits.get(m.id) ?? [];
    return [m.id, { held: m.rows.filter((r) => !gives.includes(r) && !waits.includes(r)), gives, waits }];
  }));
  const orphans = order.length && !work.moves.length ? work.orphans : [];

  // ── the brokers, by rack
  const collapsed = model.brokers.length > BROKERS_MOST;
  const groups = [...model.racks, null].map((rack) => ({ rack, of: model.brokers.filter((b) => b.rack === rack) })).filter((g) => g.of.length);

  // ── what each broker, or rack, serves to each member
  const sources = groups.flatMap((g) => (collapsed ? [{ broker: null as number | null, rack: g.rack, ids: g.of.map((b) => b.id) }] : g.of.map((b) => ({ broker: b.id as number | null, rack: g.rack, ids: [b.id] }))));
  const links = sources.flatMap((from) =>
    order.flatMap((m) => {
      const { held, waits } = bars.get(m.id)!;
      const of = [...held, ...waits].filter((r) => r.leader !== null && from.ids.includes(r.leader));
      // Those that stand out have their own ribbon; the others of the same pair are one.
      const alone = of.filter((r) => r.late || work.hot.includes(r) || waits.includes(r) || keyOf(r) === picked);
      const rest = of.filter((r) => !alone.includes(r));
      return [...alone.map((r) => [r]), rest].filter((rows) => rows.length).map((rows) => ({
        broker: from.broker, rack: from.rack, member: m.id, rows,
        tone: (waits.includes(rows[0]) ? 'waited' : rows[0].late ? 'late' : work.hot.includes(rows[0]) ? 'hot' : 'plain') as Tone,
      }));
    }),
  );
  const linksOf = (rack: string | null, broker: number | null) => links.filter((l) => l.broker === broker && (broker !== null || l.rack === rack)).length;

  // ── the heights: the machines fill them, and the drawing grows when the least rows or boxes do not hold
  const brokerLeast = (rack: string | null, id: number) => Math.max(BROKER_LEAST, linksOf(rack, id) + 7);
  const leastOf = (g: (typeof groups)[number]) => RACK_HEAD + RACK_PAD + (collapsed ? Math.max(BOX_LEAST, linksOf(g.rack, null) + 7) : sum(g.of, (b) => brokerLeast(g.rack, b.id)));
  const brokersLeast = sum(groups, leastOf) + RACK_GAP * Math.max(0, groups.length - 1);
  const rows = order.length + (orphans.length ? 1 : 0);
  const gaps = GAP * Math.max(0, model.machines.length - 1 + (orphans.length ? 1 : 0));
  const foot = Math.max(h - UNDER, TOP + rows * ROW_LEAST + gaps, TOP + brokersLeast);
  const rowH = rows ? (foot - TOP - gaps) / rows : ROW_LEAST;
  const tight = rowH < 48;
  const barH = tight ? rowH - 10 : Math.min(Math.round((foot - TOP) / 9.3), rowH - 22);

  // ── the scale
  const fair = work.fair[base];
  const widest = Math.max(fair ?? 0, ...order.map((m) => { const b = bars.get(m.id)!; return sum([...b.held, ...b.gives, ...b.waits], worth); }));
  const px = widest > 0 ? (x.s1 - x.s0) / widest : 0;
  const fairX = order.length && fair !== null ? x.s0 + fair * px : null;
  const named = NAMED * Math.min(1, (x.s1 - x.s0) / 416);

  function partsOf(m: Member, c: number): Part[] {
    const b = bars.get(m.id)!;
    const all = [...b.held.map((row) => ({ row, how: 'held' as How })), ...b.gives.map((row) => ({ row, how: 'gives' as How })), ...b.waits.map((row) => ({ row, how: 'waits' as How }))];
    const space = all.length > 4 ? 1.5 : 3;
    // Bars too thin for a number each: the numbers alternate, one up, one down.
    const thin = all.some((p) => worth(p.row) * px - 1.5 <= 14);
    let at = x.s0;
    return all.map(({ row, how }, i) => {
      const full = worth(row) * px;
      const left = at, x1 = left + full - Math.min(space, full / 2), width = x1 - left;
      at += full;
      let done: number | null = 0;
      if (how === 'held') {
        done = row.produced === null || row.read === null ? null : row.produced ? Math.min(1, row.read / row.produced) : 1;
        if (done !== null && done > DONE) done = 1;
      }
      const hot = work.hot.includes(row);
      const part: Part = { row, how, x: left, x1, done, hot, on: how !== 'waits' && isOn(row), say: 'none', tx: left, ty: c, plate: false };
      if (how !== 'held') Object.assign(part, { say: 'full', tx: left + 14, ty: c + 5, plate: true });
      else if (width > named) {
        const rate = hot && row.produced !== null ? 10 + wide(`${Math.round(row.produced * 10) / 10} msg/s`, 13, true) : 0;
        const long = wide(`p${row.partition}`, 15, true) + 22 + wide(String(row.leader ?? ''), 13, false) + rate;
        // The name keeps clear of the line of the fair share: before it, or just after.
        const hit = fairX !== null && left + 8 + long > fairX - 2 && left + 8 < fairX;
        Object.assign(part, { say: 'full', tx: !hit ? left + 8 : fairX + 8 + long < x1 ? fairX + 8 : Math.max(left + 4, fairX - 4 - long), ty: c + 6 });
      } else if (width > (named * 70) / NAMED) Object.assign(part, { say: 'name', tx: left + 9, ty: c + 6 });
      else if (width >= 8 && (thin || width > 14)) {
        const mid = left + width / 2;
        const hit = fairX !== null && Math.abs(mid - fairX) < 13;
        const aside = hit && width > 34 ? (fairX - 14 > left + 9 ? fairX - 14 : Math.min(fairX + 14, x1 - 9)) : mid;
        Object.assign(part, { say: 'number', tx: aside, ty: c + 4.5 + (thin ? (i % 2 ? 11 : -11) : 0), plate: hit && aside === mid });
      }
      return part;
    });
  }

  // ── the panels
  let y = TOP;
  const machines: Panel[] = model.machines.map((machine) => {
    const y0 = y;
    const lines = machine.members.map((member): Line => {
      const c = y + rowH / 2;
      const parts = partsOf(member, c);
      const x1 = parts.length ? parts[parts.length - 1].x1 : x.s0;
      const over = fairX !== null && work.over.includes(member) && x1 - fairX > 90 && sum(bars.get(member.id)!.held, worth) > 1.25 * fair!;
      const line = { member, c, y0: y, y1: y + rowH, x1, parts, over, tired: work.restless?.member === member, gives: !!work.gives.get(member.id)?.length };
      y += rowH;
      return line;
    });
    const panel = { machine, y0, y1: y, late: machine.late > 0, racks: [...new Set(machine.members.map((m) => m.rack).filter((r): r is string => !!r))].sort(), lines };
    y += GAP;
    return panel;
  });
  const orphaned = orphans.length ? { y0: y, y1: y + rowH, rows: orphans } : null;

  // ── the boxes of the racks and of their brokers: a least height each, the rest by what each one serves
  const weigh = (l: Row[]) => sum(l, worth);
  const total = sum(model.brokers, (b) => weigh(b.rows));
  const spare = foot - TOP - brokersLeast;
  const boxes = collapsed ? groups.length : model.brokers.length;
  const extra = (l: Row[]) => (total > 0 ? (spare * weigh(l)) / total : spare / boxes);
  const key = (rack: string | null, broker: number | null) => (broker === null ? `r:${rack}` : `b:${broker}`);
  const ends = new Map<string, { c: number; height: number; weight: number }>();
  let by = TOP;
  const racks: RackBox[] = groups.map((g) => {
    const y0 = by;
    by += RACK_HEAD;
    let brokers: BrokerBox[] = [];
    if (collapsed) {
      const served = g.of.flatMap((b) => b.rows);
      const height = leastOf(g) - RACK_HEAD - RACK_PAD + extra(served);
      ends.set(key(g.rack, null), { c: by + height / 2, height, weight: weigh(served) });
      by += height;
    } else {
      brokers = g.of.map((broker) => {
        const height = brokerLeast(g.rack, broker.id) + extra(broker.rows);
        const box = { broker, y0: by, y1: by + height, c: by + height / 2, heavy: work.heavy?.id === broker.id };
        ends.set(key(g.rack, broker.id), { c: box.c, height, weight: weigh(broker.rows) });
        by += height;
        return box;
      });
    }
    by += RACK_PAD;
    const rack = { rack: g.rack, y0, y1: by, n: g.of.length, brokers };
    by += RACK_GAP;
    return rack;
  });

  // ── the ribbons: their thickness, then their two ends stacked without covering one another
  const scales = [...ends.values()].filter((e) => e.weight > 0).map((e) => (e.height - 7) / e.weight);
  const k = widest > 0 ? Math.max(0, Math.min((barH - 6) / widest, ...scales)) : 0;
  const thick = links.map((l) => ({ ...l, w: Math.max(1, weigh(l.rows) * k), y0: 0, y1: 0 }));
  const stack = (side: 'y0' | 'y1', of: (l: (typeof thick)[number]) => string, centre: (id: string) => number) => {
    const next = new Map<string, number>();
    for (const l of thick) {
      const id = of(l);
      const at = next.get(id) ?? centre(id) - sum(thick.filter((o) => of(o) === id), (o) => o.w) / 2;
      l[side] = at;
      next.set(id, at + l.w);
    }
  };
  const placed = machines.flatMap((m) => m.lines);
  const centres = new Map(placed.map((l) => [l.member.id, l.c]));
  stack('y0', (l) => key(l.rack, l.broker), (id) => ends.get(id)!.c);
  stack('y1', (l) => l.member, (id) => centres.get(id)!);
  const ribbons: Ribbon[] = thick.sort((a, b) => DRAWN[a.tone] - DRAWN[b.tone]);

  // ── the move that is held up: from the partition to give back to the place that awaits it
  const partOf = (member: Member, row: Row, how: How) => {
    const line = placed.find((l) => l.member === member);
    const part = line?.parts.find((p) => p.row === row && p.how === how);
    return line && part ? { ...part, y0: line.c - barH / 2, y1: line.c + barH / 2 } : null;
  };
  const arrows: Arrow[] = work.moves.flatMap((move) => {
    const a = move.from && partOf(move.from, move.row, 'gives'), b = partOf(move.to, move.row, 'waits');
    if (!a || !b) return [];
    const down = b.y0 > a.y0;
    return [{ move, x0: Math.min(a.x + 46, (a.x + a.x1) / 2), y0: down ? a.y1 : a.y0, x1: Math.min((b.x + b.x1) / 2 + 20, b.x1), y1: down ? b.y0 : b.y1 }];
  });

  return { x, top: TOP, foot, h: foot + UNDER, rowH, barH, px, fairX, tight, racks, machines, orphans: orphaned, ribbons, arrows };
}
