// The geometry of the drawing of the Description tab of a consumer group, in px: the topics, a lane by rack with its partitions, the
// consumer group where the ribbons cross, a lane by rack with its machines and members. Pure: no Svelte, no DOM. No word and no colour.
// The legend is that of the card: nothing of it is in here.
import { nothingProduced } from '../activity/facts.ts';
import { partitionKey, type Chosen } from '../../../lib/groupChoice.ts';
import { link } from '../../../lib/groupDraw.ts';
import type { GroupDetail, Coordinator } from '../../../lib/api/groups';
import type { GroupModel, Machine, Member, Row, Topic } from '../../../lib/groupModel.ts';
import type { MemberShare, PartitionRef } from '../../../lib/memberShare.ts';

export type { Chosen };

export interface Box { x0: number; x1: number; y0: number; y1: number }
export interface Point { x: number; y: number }
/** `held`; `waits`: in the target of a member and not yet held (KIP-848); `keeps`: to be given back and not yet given. */
export type How = 'held' | 'waits' | 'keeps';
/** A partition: `x` is its left edge, `y` its middle. */
export interface Chip { row: Row; how: How; x: number; y: number; w: number; h: number; on: boolean }
/** A partition of the left lane. `text`: where « broker 2 » starts, or its rate when it left the grid (`hot`); null in the grid. */
export interface Source extends Chip { hot: boolean; text: Point | null }
export interface Seat extends Box {
  member: Member;
  chips: Chip[];
  /** Its picture starts at `x`, its name 26 px further; `y` is the middle of the box. */
  name: Point;
  /** The box is high enough for a second line under the name. */
  two: boolean;
  crown: Point | null;
  on: boolean;
  /** It keeps a partition it should have given back. */
  keeps: boolean;
}
export interface Panel extends Box {
  machine: Machine;
  /** Those of its members declare the rack of the lane. */
  seats: Seat[];
  /** Its other members are in other lanes. */
  part: boolean;
  /** The other racks it is in, when it is not drawn next to itself: it is then said rather than tied. */
  also: string[];
  /** Sums of the members drawn here; null when one is not measured. */
  lag: number | null;
  read: number | null;
  late: boolean;
}
export interface Lane {
  /** null: not declared. */
  rack: string | null;
  y0: number;
  y1: number;
  sources: Source[];
  machines: Panel[];
}
/** A machine drawn in two lanes next to each other: a dashed line from one to the other; `label`: the middle left of its words, on the first one. */
export interface Tie { host: string; racks: number; x: number; y0: number; y1: number; label: Point | null }
export interface TopicBox {
  topic: Topic;
  /** The producers, over the topic. */
  head: Box;
  body: Box;
  /** A position of it is after the end of the log. */
  past: boolean;
}
/** The grey ribbon from a topic to one of its partitions, or to a block of them. */
export interface Feed { topic: string; d: string; w: number }
/** `past`: after the end of the log; `unread`: no one reads it; `waits`: its reader has not received it. */
export type Kind = 'past' | 'stays' | 'crosses' | 'waits' | 'unread';
export interface Ribbon {
  rows: Row[];
  /** The rack of the broker that serves it: its colour. */
  rack: string | null;
  member: string | null;
  kind: Kind;
  /** It carries what is chosen: it is edged from end to end with `sides`. */
  on: boolean;
  /** Msg/s; null when one of its partitions is not measured. */
  produced: number | null;
  /** Its thickness. */
  w: number;
  /** The closed shape. For `waits` it stops at the middle of the consumer group, `dash` goes on; for `unread` it stops there. */
  d: string;
  /** The two edges, followed from end to end. */
  sides: string;
  /** `waits`: the dashed line to the place that awaits it. */
  dash: string | null;
  /** `unread`: where the red stroke cuts it. */
  stop: Point | null;
  /** Its middle at the partition, at the entry and at the exit of the consumer group, and at the member (null without one). */
  from: number;
  in: number;
  out: number | null;
  to: number | null;
}
export interface Core extends Box {
  /** The name on two lines at most. */
  name: string[];
  /** Between which heights the ribbons cross it. */
  waist: [number, number];
  /** The partitions read that another rack serves, of those that are not past the end; null when a rack is not known. */
  cross: number | null;
  of: number;
}
export interface DescriptionPlan {
  /** The width drawn: that received, 900 at least. */
  w: number;
  /** The height the drawing needs: the one received, or more when the least rows do not hold in it. */
  minH: number;
  narrow: boolean;
  /** Beyond 16 partitions: blocks of chips, one ribbon by rack, topic and member. */
  tight: boolean;
  /** Nothing is produced: the thickness says nothing. */
  idle: boolean;
  /** The columns: topics, lanes of the partitions, consumer group, lanes of the machines. */
  x: { t0: number; t1: number; l0: number; l1: number; g0: number; g1: number; r0: number; r1: number };
  top: number;
  foot: number;
  /** px of a message a second. */
  scale: number;
  lanes: Lane[];
  ties: Tie[];
  core: Core;
  /** The box over the consumer group; the line under it goes down to `core.y0`. */
  coordinator: (Box & { broker: Coordinator }) | null;
  topics: TopicBox[];
  feeds: Feed[];
  /** In the order to draw them: the chosen ones last. */
  ribbons: Ribbon[];
  /** Without any member: the place of the machines, empty. */
  nobody: Box | null;
  /** A manual group: one box for the reader Kafka does not know, across the racks, since nobody can say where it runs. */
  reader: (Box & { chips: Chip[] }) | null;
}

const TOP = 36;
const UNDER = 14;
const COORD = 66;
const LANE_GAP = 8;
const HEAD = 29;
const ROW_LEAST = 15;
const PER_L = 4;
const PER_R = 6;
/** Beyond this many partitions, they are chips in a grid. */
const TIGHT = 16;
/** A partition that receives this many times the median leaves the grid. */
const HOT = 3;
const TOPIC_GAP = 14;
const TOPIC_LEAST = 108;
const CORE_LEAST = 270;
const NARROWEST = 900;
const READER_HEAD = 74;
const READER_FOOT = 60;
const KIND_ORDER: Record<Kind, number> = { past: 0, stays: 1, crosses: 2, waits: 3, unread: 4 };

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const measured = (rows: Row[]) => (rows.some((r) => r.produced === null) ? null : sum(rows, (r) => r.produced!));
const total = (l: (number | null)[]) => (l.includes(null) ? null : (l as number[]).reduce((a, v) => a + v, 0));
const byPartition = (a: Row, b: Row) => a.topic.localeCompare(b.topic, undefined, { numeric: true }) || a.partition - b.partition;
const keyOf = (r: Row) => partitionKey(r.topic, r.partition);
const num = (v: number) => Math.round(v * 10) / 10;

/** A name on two lines at most, cut after a dot or a hyphen; what does not hold in two ends with « … ». */
function wrap(name: string, max: number): string[] {
  if (name.length <= max) return [name];
  const cut = [...name.matchAll(/[.\-_]/g)].map((m) => m.index + 1).filter((i) => i <= max && name.length - i <= max).at(-1) ?? max;
  const rest = name.slice(cut);
  return [name.slice(0, cut), rest.length > max ? `${rest.slice(0, max - 1)}…` : rest];
}

/** The columns: a column of names barely grows, the consumer group, where the ribbons cross, takes the rest. */
function columns(w: number, narrow: boolean): DescriptionPlan['x'] {
  const wide = Math.max(0, w - 1131);
  const t = (narrow ? 142 : 152) + 0.05 * wide;
  const gapT = (narrow ? 20 : 34) + 0.05 * wide;
  const l = (narrow ? 136 : 146) + 0.05 * wide;
  const gap = (narrow ? 34 : 64) + 0.17 * wide;
  const r = (narrow ? 352 : 389) + 0.06 * wide;
  const g = w - 28 - t - gapT - l - 2 * gap - r;
  const t0 = 14, l0 = t0 + t + gapT, g0 = l0 + l + gap, r0 = g0 + g + gap;
  return { t0, t1: t0 + t, l0, l1: l0 + l, g0, g1: g0 + g, r0, r1: w - 14 };
}

/** A band `w` thick along the points, flat at each of them; `edges`: its two sides alone. */
function shapes(points: [number, number][], w: number): { d: string; edges: string } {
  const along = (l: [number, number][], off: number) =>
    l.slice(1).map(([x, y], i) => {
      const [px, py] = l[i], m = num((px + x) / 2);
      return `C${m} ${num(py + off)} ${m} ${num(y + off)} ${num(x)} ${num(y + off)}`;
    }).join('');
  const back = [...points].reverse();
  const at = ([x, y]: [number, number], off: number) => `M${num(x)} ${num(y + off)}`;
  return {
    d: `${at(points[0], -w / 2)}${along(points, -w / 2)}L${num(back[0][0])} ${num(back[0][1] + w / 2)}${along(back, w / 2)}Z`,
    edges: [-w / 2, w / 2].map((off) => `${at(points[0], off)}${along(points, off)}`).join(''),
  };
}

interface Held { row: Row; how: How }

export function plan({ model, share, group, w: width, h, chosen }: { model: GroupModel; share: MemberShare; group: GroupDetail; w: number; h: number; chosen: Chosen | null }): DescriptionPlan {
  const w = Math.max(width, NARROWEST);
  const narrow = w < 1131;
  const x = columns(w, narrow);
  const rows = model.rows;
  const none = !model.members.length;
  const unnamed = model.manual && !none ? model.members[0].id : null;
  const tight = rows.length > TIGHT;
  const idle = nothingProduced(rows);
  const tall = Math.min(1.5, Math.max(1, (h + 32) / 612));
  const chipW = narrow ? 27 : 30;
  const pitchW = narrow ? 29 : 33;
  const nameAt = narrow ? (tight ? 192 : 178) : 214;

  // ── who holds, awaits and keeps what
  const rowOf = new Map(rows.map((r) => [keyOf(r), r]));
  const rowsOf = (l: PartitionRef[]) => l.map((p) => rowOf.get(partitionKey(p.topic, p.partition))).filter((r): r is Row => !!r);
  const shares = new Map(share.members.map((m) => [m.id, m]));
  const holds = new Map(model.members.map((m): [string, Held[]] => {
    const s = shares.get(m.id);
    const keeps = rowsOf(s?.toGiveUp ?? []);
    return [m.id, [
      ...m.rows.filter((r) => !keeps.includes(r)).sort(byPartition).map((row) => ({ row, how: 'held' as How })),
      ...rowsOf(s?.waits ?? []).map((row) => ({ row, how: 'waits' as How })),
      ...keeps.map((row) => ({ row, how: 'keeps' as How })),
    ]];
  }));
  const awaits = new Map<Row, string>();
  for (const [id, l] of holds) for (const p of l) if (p.how === 'waits' && p.row.member === null) awaits.set(p.row, id);

  // The one reader of a manual group holds everything: marking it all would mark nothing.
  const concerned = new Set<Row>(
    !chosen || (unnamed !== null && chosen.kind === 'member') ? []
      : chosen.kind === 'partition' ? rows.filter((r) => keyOf(r) === chosen.key)
      : chosen.kind === 'topic' ? rows.filter((r) => r.topic === chosen.key)
      : model.members.filter((m) => (chosen.kind === 'member' ? m.id : m.host) === chosen.key).flatMap((m) => holds.get(m.id)!.map((p) => p.row)),
  );

  // ── the blocks: in a grid, the partitions of a topic are one block on the left, those that receive far more than the others each their own
  const rates = rows.map((r) => r.produced).filter((v): v is number => v !== null).sort((a, b) => a - b);
  const usual = rates[rates.length >> 1] ?? 0;
  const hot = new Set(tight && usual ? rows.filter((r) => (r.produced ?? 0) > HOT * usual) : []);
  const blocks = (l: Row[]): Row[][] =>
    model.topics.flatMap((t) => {
      const of = l.filter((r) => r.topic === t.name).sort(byPartition);
      return [...of.filter((r) => hot.has(r)).map((r) => [r]), of.filter((r) => !hot.has(r))];
    }).filter((b) => b.length);
  const linesOfBlock = (b: Row[]) => (hot.has(b[0]) ? 1.2 : Math.ceil(b.length / PER_L));
  const byTopic = (l: Held[]) => model.topics.map((t) => l.filter((p) => p.row.topic === t.name).sort((a, b) => a.row.partition - b.row.partition)).filter((b) => b.length);
  const linesOf = (m: Member) => (tight ? Math.max(1, sum(byTopic(holds.get(m.id)!), (b) => Math.ceil(b.length / PER_R))) : Math.max(1, holds.get(m.id)!.length));

  // ── the lanes: one by rack, on both sides
  const unknown = rows.some((r) => !r.rack) || (unnamed === null && model.members.some((m) => !m.rack));
  const draft = [...model.racks, ...(unknown ? [null] : [])]
    .map((rack) => ({
      rack,
      rows: rows.filter((r) => r.rack === rack).sort(byPartition),
      units: model.machines.map((machine) => ({ machine, members: machine.members.filter((m) => m.rack === rack) })).filter((u) => u.members.length),
    }))
    .filter((l) => l.rows.length || l.units.length);
  type Draft = (typeof draft)[number];

  // ── the heights: a lane takes the greater of its two halves, the room left is shared between the lanes
  const needMachine = (u: Draft['units'][number], r: number) => HEAD + sum(u.members, (m) => linesOf(m) * r + 7) + 4 * (u.members.length - 1) + 7;
  const needRight = (l: Draft, r: number) => sum(l.units, (u) => needMachine(u, r)) + 8 * Math.max(0, l.units.length - 1) + 14;
  const needLeft = (l: Draft, r: number) => {
    const b = tight ? blocks(l.rows) : [];
    return 30 + (tight ? sum(b, linesOfBlock) : l.rows.length) * Math.min(r, 25 * tall) + (tight ? 8 * Math.max(0, b.length - 1) : 0) + 4;
  };
  const needLane = (l: Draft, r: number) => Math.max(needLeft(l, r), none ? 0 : needRight(l, r));
  const topics = model.topics.length;
  const readerLeast = unnamed === null ? 0 : READER_HEAD + READER_FOOT + (tight ? Math.ceil(rows.length / PER_R) + topics : rows.length) * ROW_LEAST;
  const least = Math.max(h - UNDER, TOP + topics * TOPIC_LEAST + TOPIC_GAP * Math.max(0, topics - 1), TOP + CORE_LEAST, TOP + readerLeast);
  const room = least - TOP - LANE_GAP * Math.max(0, draft.length - 1);
  let r = 32 * tall;
  while (r > ROW_LEAST && sum(draft, (l) => needLane(l, r)) > room) r -= 0.25;
  r = Math.max(r, ROW_LEAST);
  const spare = draft.length ? Math.max(0, room - sum(draft, (l) => needLane(l, r))) / draft.length : 0;
  const rl = Math.min(r, 25 * tall);
  const chipH = Math.min(20 * tall, r - 3);
  const foot = Math.max(least, TOP + sum(draft, (l) => needLane(l, r) + spare) + LANE_GAP * Math.max(0, draft.length - 1));

  const chip = (p: Held, cx: number, y: number, cw: number): Chip => ({ ...p, x: cx, y, w: cw, h: chipH, on: concerned.has(p.row) });

  // ── the left half of each lane, then the right one
  interface Block { rows: Row[]; c: number; h: number; rack: string | null }
  const rowAt = new Map<Row, number>();
  const leftBlocks: Block[] = [];
  const rowSeat = new Map<Row, { y: number; rack: string | null; member: string }>();
  const seatBlocks = new Map<string, { c: number; h: number; rack: string | null; member: string }>();
  const blockKey = (topic: string, member: string) => `${topic}|${member}`;

  const order = draft.flatMap((l) => l.units.map((u) => u.machine.host));
  const apart = (host: string) => order.lastIndexOf(host) - order.indexOf(host) >= order.filter((o) => o === host).length;

  let y = TOP;
  const lanes: Lane[] = draft.map((l) => {
    const y0 = y;
    const height = needLane(l, r) + spare;
    y += height + LANE_GAP;

    const sources: Source[] = [];
    if (!tight) {
      const pitch = l.rows.length ? Math.min(34 * tall, (height - 34) / l.rows.length) : 0;
      l.rows.forEach((row, i) => {
        const cy = y0 + 30 + (height - 34 - pitch * l.rows.length) / 2 + (i + 0.5) * pitch;
        rowAt.set(row, cy);
        sources.push({ ...chip({ row, how: 'held' }, x.l0 + 14, cy, 38), hot: false, text: { x: x.l0 + 59, y: cy } });
      });
    } else {
      let by = y0 + 30 + Math.max(0, (height - needLeft(l, r)) / 2);
      for (const b of blocks(l.rows)) {
        const bh = linesOfBlock(b) * rl;
        if (hot.has(b[0])) sources.push({ ...chip({ row: b[0], how: 'held' }, x.l0 + 10, by + bh / 2, chipW), hot: true, text: { x: x.l0 + 14 + pitchW, y: by + bh / 2 } });
        else b.forEach((row, i) => sources.push({ ...chip({ row, how: 'held' }, x.l0 + 10 + (i % PER_L) * pitchW, by + (Math.floor(i / PER_L) + 0.5) * rl, chipW), hot: false, text: null }));
        leftBlocks.push({ rows: b, c: by + bh / 2, h: bh, rack: l.rack });
        by += bh + 8;
      }
    }

    let my = y0 + 7 + (height - needRight(l, r)) / 2 + 7;
    const machines: Panel[] = (none ? [] : l.units).map((u) => {
      const host = u.machine.host;
      const x0 = x.r0 + 7, x1 = x.r1 - 11;
      const mh = needMachine(u, r);
      let qy = my + HEAD;
      const seats: Seat[] = u.members.map((member) => {
        const qh = linesOf(member) * r + 7;
        const cx = x0 + 14;
        const held = holds.get(member.id)!;
        let chips: Chip[] = [];
        if (!tight) {
          chips = held.map((p, i) => {
            const cy = qy + 3.5 + (i + 0.5) * r;
            if (p.how !== 'keeps') rowSeat.set(p.row, { y: cy, rack: l.rack, member: member.id });
            return chip(p, cx, cy, 38);
          });
        } else {
          let ly = qy + 3.5;
          for (const b of byTopic(held)) {
            const bh = Math.ceil(b.length / PER_R) * r;
            chips.push(...b.map((p, i) => chip(p, cx + (i % PER_R) * pitchW, ly + (Math.floor(i / PER_R) + 0.5) * r, chipW)));
            seatBlocks.set(blockKey(b[0].row.topic, member.id), { c: ly + bh / 2, h: bh, rack: l.rack, member: member.id });
            ly += bh;
          }
        }
        const c = qy + qh / 2;
        const seat: Seat = {
          member, chips, x0: x0 + 6, x1: x1 - 6, y0: qy, y1: qy + qh,
          name: { x: x0 + nameAt, y: c },
          two: qh > 38,
          crown: member.leads ? { x: x1 - (narrow ? 31 : 34), y: c - (tight ? 16 : 10) } : null,
          on: chosen?.kind === 'member' && chosen.key === member.id,
          keeps: held.some((p) => p.how === 'keeps'),
        };
        qy += qh + 4;
        return seat;
      });
      const others = draft.filter((o) => o !== l && o.units.some((q) => q.machine.host === host)).map((o) => o.rack).filter((k): k is string => k !== null);
      const panel: Panel = {
        machine: u.machine, seats, x0, x1, y0: my, y1: my + mh,
        part: u.members.length < u.machine.members.length,
        also: apart(host) ? others : [],
        lag: total(u.members.map((m) => m.lag)),
        read: total(u.members.map((m) => m.read)),
        late: u.members.some((m) => m.late > 0),
      };
      my += mh + 8;
      return panel;
    });
    return { rack: l.rack, y0, y1: y0 + height, sources, machines };
  });

  // ── a machine whose members declare several racks is drawn in each: tied together when its drawings follow one another
  const ties: Tie[] = [...new Set(order)].flatMap((host) => {
    const of = lanes.flatMap((l) => l.machines.filter((m) => m.machine.host === host));
    if (of.length < 2 || apart(host)) return [];
    return of.slice(1).map((b, i) => {
      const a = of[i];
      return { host, racks: of.length, x: a.x0 + 19, y0: a.y1, y1: b.y0, label: i || b.y0 - a.y1 < 26 ? null : { x: a.x0 + 6, y: (a.y1 + b.y0) / 2 } };
    });
  });

  // ── the reader of a manual group: all the partitions in one box, a block by topic in a grid
  let reader: DescriptionPlan['reader'] = null;
  if (unnamed !== null) {
    const h0 = TOP + READER_HEAD, space = foot - h0 - READER_FOOT, cx = x.r0 + 21;
    const chips: Chip[] = [];
    if (!tight) {
      const all = [...rows].sort(byPartition);
      const pitch = Math.min(40 * tall, space / Math.max(1, all.length));
      all.forEach((row, i) => {
        const cy = h0 + (space - pitch * all.length) / 2 + (i + 0.5) * pitch;
        rowSeat.set(row, { y: cy, rack: null, member: unnamed });
        chips.push(chip({ row, how: 'held' }, cx, cy, 38));
      });
    } else {
      const of = model.topics.map((t) => rows.filter((q) => q.topic === t.name).sort(byPartition)).filter((b) => b.length);
      const tallOf = (b: Row[]) => Math.ceil(b.length / PER_R) * r;
      let by = h0 + Math.max(0, (space - sum(of, tallOf) - 8 * Math.max(0, of.length - 1)) / 2);
      for (const b of of) {
        chips.push(...b.map((row, i) => chip({ row, how: 'held' }, cx + (i % PER_R) * pitchW, by + (Math.floor(i / PER_R) + 0.5) * r, chipW)));
        seatBlocks.set(blockKey(b[0].topic, unnamed), { c: by + tallOf(b) / 2, h: tallOf(b), rack: null, member: unnamed });
        by += tallOf(b) + 8;
      }
    }
    reader = { x0: x.r0, x1: x.r1, y0: TOP, y1: foot, chips };
  }

  // ── the consumer group, its coordinator over it
  const name = wrap(model.name, Math.max(narrow ? 20 : 24, Math.floor((x.g1 - x.g0 - 61) / 8.6)));
  const gy0 = TOP + COORD + 14;
  const waist: [number, number] = [gy0 + 50 + (name.length - 1) * 18 + 8, foot - 66];
  const live = rows.filter((q) => !q.past && q.member !== null);
  const core: Core = {
    x0: x.g0, x1: x.g1, y0: gy0, y1: foot, name, waist,
    cross: live.some((q) => q.rack === null || q.hostRack === null) ? null : live.filter((q) => q.rack !== q.hostRack).length,
    of: none ? rows.length : rows.filter((q) => !q.past).length,
  };
  const broker = group.roles?.coordinator;
  const coordinator = broker ? { x0: x.g0, x1: x.g1, y0: TOP, y1: TOP + COORD, broker } : null;

  // ── the ribbons: what there is to draw, their thickness, their two ends stacked, their shapes
  interface Flow { rows: Row[]; rack: string | null; member: string | null; waits: boolean; from: number; to: number | null; toRack: string | null; source: Block | null; dest: { c: number; h: number } | null }
  const flows: Flow[] = [];
  if (!tight) {
    for (const lane of draft)
      for (const row of lane.rows) {
        const seat = rowSeat.get(row);
        flows.push({ rows: [row], rack: lane.rack, member: seat?.member ?? null, waits: !!seat && row.member === null, from: rowAt.get(row)!, to: seat?.y ?? null, toRack: seat?.rack ?? null, source: null, dest: null });
      }
  } else {
    for (const b of leftBlocks) {
      const per = new Map<string, Row[]>();
      for (const row of b.rows) {
        const id = row.member ?? awaits.get(row) ?? '';
        const k = `${id}|${row.member === null && id ? 1 : 0}`;
        per.set(k, [...(per.get(k) ?? []), row]);
      }
      for (const of of per.values()) {
        const id = of[0].member ?? awaits.get(of[0]) ?? null;
        const dest = id ? (seatBlocks.get(blockKey(of[0].topic, id)) ?? null) : null;
        flows.push({ rows: of, rack: b.rack, member: dest ? id : null, waits: !!dest && of[0].member === null, from: b.c, to: dest?.c ?? null, toRack: dest?.rack ?? null, source: b, dest });
      }
    }
  }

  const made = (l: Row[]) => sum(l, (q) => q.produced ?? 0);
  const span = waist[1] - waist[0];
  const all = made(rows);
  const bodyH = (foot - TOP - TOPIC_GAP * Math.max(0, topics - 1)) / Math.max(1, topics) - (topics > 1 ? 44 : COORD) - 14;
  const limits = [all ? (span * 0.62) / all : 0];
  if (tight) {
    for (const b of leftBlocks) if (made(b.rows)) limits.push((b.h + (hot.has(b.rows[0]) ? 4 : 0)) / made(b.rows));
    for (const m of model.members) for (const b of byTopic(holds.get(m.id)!)) {
      const of = made(b.map((p) => p.row)), at = seatBlocks.get(blockKey(b[0].row.topic, m.id));
      if (of && at) limits.push((at.h + 4) / of);
    }
  } else {
    const most = Math.max(0, ...rows.map((q) => q.produced ?? 0));
    if (most) limits.push((rl * 0.62) / most);
  }
  for (const t of model.topics) if (made(t.rows)) limits.push(Math.max(0, bodyH - 8) / made(t.rows));
  let scale = Math.min(...limits);
  const thickOf = (f: Flow) => (f.rows[0].past ? 2.5 : idle ? 6 : Math.max(2, made(f.rows) * scale));
  // The least thicknesses weigh too: the ribbons always hold in the waist.
  while (scale > 0.001 && sum(flows, thickOf) > span) scale *= 0.9;

  const ws = new Map(flows.map((f) => [f, thickOf(f)]));
  const fromAt = new Map(flows.map((f) => [f, f.from]));
  const toAt = new Map(flows.map((f) => [f, f.to]));
  if (tight) {
    // The ribbons of a block leave it, and reach a member, one against the other.
    const stack = (of: (f: Flow) => { c: number } | null, sort: (a: Flow, b: Flow) => number, into: Map<Flow, number | null>) => {
      for (const block of new Set(flows.map(of).filter((b) => !!b))) {
        const l = flows.filter((f) => of(f) === block).sort(sort);
        let at = block!.c - sum(l, (f) => ws.get(f)!) / 2;
        for (const f of l) {
          into.set(f, at + ws.get(f)! / 2);
          at += ws.get(f)!;
        }
      }
    };
    stack((f) => f.source, (a, b) => (a.to ?? 0) - (b.to ?? 0), fromAt);
    stack((f) => f.dest, (a, b) => a.from - b.from, toAt);
  }
  const place = (l: Flow[]) => {
    const thick = sum(l, (f) => ws.get(f)!);
    const gap = Math.max(0, Math.min((tight ? 7 : 42) * tall, (span - thick) / Math.max(1, l.length - 1)));
    let at = (waist[0] + waist[1]) / 2 - (thick + gap * (l.length - 1)) / 2;
    return new Map(l.map((f) => {
      const c = at + ws.get(f)! / 2;
      at += ws.get(f)! + gap;
      return [f, c];
    }));
  };
  const entry = place([...flows].sort((a, b) => fromAt.get(a)! - fromAt.get(b)!));
  const exit = place(flows.filter((f) => f.to !== null).sort((a, b) => toAt.get(a)! - toAt.get(b)!));

  const gm = (x.g0 + x.g1) / 2;
  const x0 = tight ? x.l1 - 2 : x.l1 - 13;
  const seatX = x.r0 + 21;
  const ribbons: Ribbon[] = flows.map((f) => {
    const width = ws.get(f)!, from = fromAt.get(f)!, inAt = entry.get(f)!, to = toAt.get(f) ?? null, out = exit.get(f) ?? null;
    const kind: Kind = to === null ? 'unread' : f.rows[0].past ? 'past' : f.waits ? 'waits' : f.rack !== null && f.toRack !== null && f.rack !== f.toRack ? 'crosses' : 'stays';
    const start: [number, number][] = [[x0, from], [x.g0, inAt]];
    let shape: { d: string; edges: string }, dash: string | null = null, stop: Point | null = null;
    if (to === null) {
      shape = shapes([...start, [gm, inAt]], width);
      stop = { x: gm + 1, y: inAt };
    } else if (kind === 'waits') {
      const mid = (inAt + out!) / 2;
      shape = shapes([...start, [gm, mid]], width);
      const bend = (a: [number, number], b: [number, number]) => `C${num((a[0] + b[0]) / 2)} ${num(a[1])} ${num((a[0] + b[0]) / 2)} ${num(b[1])} ${num(b[0])} ${num(b[1])}`;
      dash = `M${num(gm)} ${num(mid)}${bend([gm, mid], [x.g1, out!])}${bend([x.g1, out!], [seatX, to])}`;
    } else shape = shapes([...start, [x.g1, out!], [seatX, to]], width);
    return {
      rows: f.rows, rack: f.rack, member: f.member, kind, on: f.rows.some((q) => concerned.has(q) && !q.past),
      produced: measured(f.rows), w: width, d: shape.d, sides: shape.edges, dash, stop, from, in: inAt, out, to,
    };
  }).sort((a, b) => Number(a.on) - Number(b.on) || KIND_ORDER[a.kind] - KIND_ORDER[b.kind]);

  // ── the topics, and their grey ribbons to the partitions: a topic is in no rack
  const th = (foot - TOP - TOPIC_GAP * Math.max(0, topics - 1)) / Math.max(1, topics);
  const ph = topics > 1 ? 44 : COORD;
  const feeds: Feed[] = [];
  const boxes: TopicBox[] = model.topics.map((topic, i) => {
    const p0 = TOP + i * (th + TOPIC_GAP);
    const body = { x0: x.t0, x1: x.t1, y0: p0 + ph + 14, y1: p0 + th };
    const grey = (tight
      ? leftBlocks.filter((b) => b.rows[0].topic === topic.name).map((b) => ({ c: b.c, w: Math.max(3, scale * made(b.rows)) }))
      : rows.filter((q) => q.topic === topic.name).map((q) => ({ c: rowAt.get(q)!, w: idle ? 6 : Math.max(2, (q.produced ?? 0) * scale) }))
    ).sort((a, b) => a.c - b.c);
    if (grey.length) {
      const bh = body.y1 - body.y0;
      const thick = sum(grey, (g) => g.w);
      const gap = Math.min(10, Math.max(0, (bh - 8 - thick) / Math.max(1, grey.length - 1)));
      let at = (body.y0 + body.y1) / 2 - (thick + gap * (grey.length - 1)) / 2;
      // Straight across when the topic is alone and as tall as its partitions, else squeezed into it, else one against the other.
      const lo = grey[0].c, hi = grey.at(-1)!.c, a = body.y0 + 14 + grey[0].w / 2, b = body.y1 - 14 - grey.at(-1)!.w / 2;
      for (const g of grey) {
        const s = topics > 1 || hi === lo ? at + g.w / 2 : lo >= a && hi <= b ? g.c : a + ((g.c - lo) / (hi - lo)) * (Math.min(b, hi) - a);
        at += g.w + gap;
        feeds.push({ topic: topic.name, w: g.w, d: link(x.t1, s - g.w / 2, x.l0 + (tight ? 4 : 14), g.c - g.w / 2, g.w, g.w) });
      }
    }
    return { topic, head: { x0: x.t0, x1: x.t1, y0: p0, y1: p0 + ph }, body, past: topic.rows.some((q) => q.past > 0) };
  });

  return {
    w, minH: foot + UNDER, narrow, tight, idle, x, top: TOP, foot, scale, lanes, ties, core, coordinator, topics: boxes, feeds, ribbons,
    nobody: none ? { x0: x.r0, x1: x.r1, y0: TOP, y1: foot } : null,
    reader,
  };
}
