// The geometry of the axis Broker: the families of topics, the racks and what each broker carries, the consumer groups. One unit for one
// pixel. Pure: no Svelte, no DOM. Rates are in messages per second.
import type { Flow, FlowBrokerLoad, FlowLink, FlowNode } from '../../lib/api/flow';
import { weightOf, type Weight } from '../../lib/weight.ts';
import type { Lu } from './address.ts';
import { NARROW, TOP } from './frame.ts';
import { bytesOf, idOf, REST_GROUPS, REST_TOPICS } from './model.ts';

/** Up to this many brokers, lying bars under each rack; beyond, standing ones. */
export const ROWS_UP_TO = 20;
const BOTTOM = 6;
const GAP = 12;
export const HEAD = 28;
const TOPIC = 34;
const GROUP = 36;
/** The least height of a broker lying, and of a rack of standing ones. */
const ROW = 18;
const RACK = 110;
const BASE = 2;

export interface BrokerColumns {
  t0: number;
  t1: number;
  r0: number;
  r1: number;
  g0: number;
  g1: number;
}

export function brokerColumns(w: number): BrokerColumns {
  const short = w < NARROW;
  return { t0: 14, t1: short ? 196 : 222, r0: short ? 284 : 330, r1: w - (short ? 300 : 362), g0: w - (short ? 200 : 246), g1: w - 14 };
}

export interface Bar {
  load: FlowBrokerLoad;
  total: number;
  state: 'up' | 'down' | 'empty';
  /** Lying: the middle of its row. Standing: the middle of its column. */
  at: number;
  /** Produced, read, copied: from where and how long, along the bar. */
  segments: { kind: 'out' | 'in' | 'far'; from: number; length: number }[];
}

/** The numbers written under standing bars, none touching another: the highest rank first, then from the left. */
export function numbered(bars: { id: number; at: number; rank: number }[], wide: (id: number) => number, gap = 4): Set<number> {
  const placed: { at: number; half: number }[] = [];
  const out = new Set<number>();
  for (const b of [...bars].sort((a, z) => z.rank - a.rank || a.at - z.at)) {
    const half = wide(b.id) / 2;
    if (placed.some((p) => Math.abs(p.at - b.at) < p.half + half + gap)) continue;
    placed.push({ at: b.at, half });
    out.add(b.id);
  }
  return out;
}

export interface RackBox {
  id: string;
  name: string;
  y: number;
  h: number;
  bars: Bar[];
  /** Where the line of the median is: x for lying bars, y for standing ones; null when nothing is measured. */
  median: number | null;
  /** Lying: the thickness of a bar. Standing: its width. */
  thick: number;
  /** Standing bars rest on this line. */
  base: number;
}

export interface SideLine {
  id: string;
  node?: FlowNode;
  name: string;
  /** `rest`: what is folded, of `count` topics or consumer groups. */
  rest: boolean;
  count: number;
  rate: number;
  c: number;
}

/** The rate of a ribbon in bytes/s, an estimate; `bytesFloor`: some of it is missing. */
type Bytes = { bytes?: number; bytesFloor?: boolean };

export interface Brokers {
  x: BrokerColumns;
  w: number;
  h: number;
  standing: boolean;
  racks: RackBox[];
  topics: SideLine[];
  groups: SideLine[];
  into: ({ from: string; rack: string; y0: number; y1: number; w: number; wr: number; rate: number } & Bytes)[];
  out: ({ rack: string; to: string; y0: number; y1: number; w: number; wr: number; rate: number } & Bytes)[];
  /** The broker that carries the most, the only one whose figure a standing bar writes. */
  most: number | null;
}

/** The flow as some brokers see it: the topics and consumer groups they have no link with are gone, the others say what goes through them. */
export function onBroker(flow: Flow, brokers: string[]): Flow {
  // The answer in hand is still the one of before: it does not draw these brokers, and is left as it is until the next one.
  const drawn = new Set((flow.brokers ?? []).map((n) => n.id));
  const there = new Set((flow.broker_load ?? []).map((b) => String(b.id)));
  if (!brokers.some((b) => drawn.has(`b:${b}`)) || brokers.some((b) => there.has(b) && !drawn.has(`b:${b}`))) return flow;
  const own = new Set(brokers.map((b) => `b:${b}`));
  const part = (nodes: Flow['topics'], kind: 'leader' | 'read') =>
    (nodes ?? []).flatMap((n) => {
      const links = (flow.links ?? []).filter((l) => l.kind === kind && (kind === 'leader' ? l.source === n.id && own.has(l.target) : l.target === n.id && own.has(l.source)));
      return links.length ? [{ ...n, rate: sum(links, (l) => l.rate) }] : [];
    });
  return { ...flow, topics: part(flow.topics, 'leader'), groups: part(flow.groups, 'read') };
}

/** The least height in which every broker keeps a bar. */
export function brokersHeight(flow: Flow): number {
  const load = flow.broker_load ?? [];
  const racks = new Set(load.map((b) => b.rack)).size || 1;
  const bars = load.length > ROWS_UP_TO ? racks * RACK : racks * HEAD + load.length * ROW;
  return Math.max(320, TOP + BOTTOM + bars + GAP * (racks - 1));
}

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const totalOf = (b: FlowBrokerLoad) => b.rate + b.read + b.replication;

function bars(load: FlowBrokerLoad[], x: BrokerColumns, room: number, median: number | undefined, few: boolean): { standing: boolean; racks: RackBox[] } {
  const standing = load.length > ROWS_UP_TO;
  const names = [...new Set(load.map((b) => b.rack))].sort((a, b) => a.localeCompare(b));
  const groups = names.map((name) => load.filter((b) => b.rack === name).sort((a, b) => a.id - b.id));
  const most = Math.max(1, ...load.map(totalOf));
  const gaps = GAP * Math.max(0, names.length - 1);
  // A broker alone has the box of a rack of four, in the middle of the ribbons that reach it.
  // Some brokers shown alone keep rows of a readable height, their racks in the middle of the ribbons; they are not stretched.
  const fair = (room - gaps - HEAD * names.length) / (load.length || 1);
  const rowH = load.length === 1 ? 4 * ROW : few && !standing ? Math.min(fair, 2.5 * ROW) : fair;
  const rackH = load.length === 1 ? HEAD + 4 * ROW : (room - gaps) / (names.length || 1);
  const tall = load.length === 1 ? rackH : few && !standing ? gaps + HEAD * names.length + rowH * load.length : room;
  let y = TOP + Math.max(0, room - tall) / 2;
  const racks = groups.map((list, i): RackBox => {
    const h = standing ? rackH : HEAD + list.length * rowH;
    const step = (x.r1 - x.r0 - 32) / list.length;
    const bx = x.r0 + 100;
    const base = y + h - 24;
    const k = standing ? Math.max(0, h - 64) / most : Math.max(0, x.r1 - 70 - bx) / most;
    const box: RackBox = {
      id: `r:${names[i]}`,
      name: names[i],
      y,
      h,
      base,
      thick: standing ? Math.max(2, Math.min(26, step - 5)) : Math.max(4, Math.min(17, rowH - 8)),
      median: median === undefined ? null : standing ? base - median * k : bx + median * k,
      bars: list.map((b, j): Bar => {
        const state = b.down ? 'down' : b.replicas === 0 ? 'empty' : 'up';
        let from = standing ? base : bx;
        const parts = ([['out', b.rate], ['in', b.read], ['far', b.replication]] as const).map(([kind, v]) => {
          const length = v * k;
          if (standing) from -= length;
          const seg = { kind, from, length };
          if (!standing) from += length;
          return seg;
        });
        return { load: b, total: totalOf(b), state, at: standing ? x.r0 + 16 + j * step + step / 2 : y + HEAD + (j + 0.5) * rowH - 3, segments: state === 'up' ? parts : [] };
      }),
    };
    y += h + GAP;
    return box;
  });
  return { standing, racks };
}

/** The first lines of a column that fit, the others and those the server folded in one. */
function sideLines(nodes: FlowNode[], room: number, chosen: string | null, restId: string): { lines: Omit<SideLine, 'c'>[]; at: Map<string, string> } {
  const line = (n: FlowNode) => ({ id: n.id, node: n, name: n.name, rest: false, count: n.count, rate: n.rate });
  const single = nodes.filter((n) => n.kind !== 'others').sort((a, b) => b.rate - a.rate || a.name.localeCompare(b.name));
  const served = nodes.filter((n) => n.kind === 'others');
  let kept = single;
  if (served.length || single.length > room) {
    kept = single.slice(0, Math.max(0, room - 1));
    const want = single.find((n) => n.id === chosen);
    if (want && kept.length && !kept.includes(want)) kept[kept.length - 1] = want;
  }
  const lines: Omit<SideLine, 'c'>[] = kept.map(line);
  const at = new Map(lines.map((l) => [l.id, l.id]));
  const rest = [...single.filter((n) => !at.has(n.id)), ...served];
  if (rest.length) {
    lines.push({ id: restId, name: '', rest: true, count: sum(rest, (n) => n.count), rate: sum(rest, (n) => n.rate) });
    for (const n of rest) at.set(n.id, restId);
  }
  return { lines, at };
}

type Flowing = { line: string; rack: string; rate: number; links: FlowLink[] };

/** Ribbons between one column and the racks: each end is a stack centred on its line or rack, in the order of the other end. */
function stack(links: Flowing[], lines: SideLine[], racks: RackBox[], th: (v: number) => number) {
  const lineC = new Map(lines.map((l) => [l.id, l.c]));
  const rackC = new Map(racks.map((r) => [r.id, r.y + r.h / 2]));
  const seats = (key: 'line' | 'rack', other: 'line' | 'rack', centre: Map<string, number>, otherC: Map<string, number>, wide = (l: Flowing) => th(l.rate)) => {
    const out = new Map<Flowing, number>();
    for (const [id, c] of centre) {
      const own = links.filter((l) => l[key] === id).sort((a, b) => otherC.get(a[other])! - otherC.get(b[other])!);
      let y = c - sum(own, wide) / 2;
      for (const l of own) {
        out.set(l, y);
        y += wide(l);
      }
    }
    return out;
  };
  const atLine = seats('line', 'rack', lineC, rackC);
  // Ribbons thicker together than their box narrow as they reach it.
  const narrow = new Map(racks.map((r) => [r.id, Math.min(1, (r.h - 8) / (sum(links.filter((l) => l.rack === r.id), (l) => th(l.rate)) || 1))]));
  const at = (l: Flowing) => th(l.rate) * narrow.get(l.rack)!;
  const atRack = seats('rack', 'line', rackC, lineC, at);
  return links.map((l) => ({ line: l.line, rack: l.rack, rate: l.rate, ...bytesOf(l.links), w: th(l.rate), wr: at(l), atLine: atLine.get(l)!, atRack: atRack.get(l)! }));
}

export function brokersFrame(flow: Flow, lu: Lu | null, w: number, h: number): Brokers {
  const x = brokerColumns(w);
  const room = Math.max(0, h - TOP - BOTTOM);
  const chosen = lu ? idOf(lu) : null;
  const { standing, racks } = bars(flow.broker_load ?? [], x, room, flow.broker_median, !!flow.unreduced);
  const t = sideLines(flow.topics ?? [], Math.floor(room / TOPIC), chosen, REST_TOPICS);
  const g = sideLines(flow.groups ?? [], Math.floor(room / GROUP), chosen, REST_GROUPS);

  const rackIds = new Set(racks.map((r) => r.id));
  // Shown alone, a broker comes as itself and not as its rack.
  const own = new Map((flow.broker_load ?? []).map((b) => [`b:${b.id}`, b.rack]));
  const rackOf = new Map((flow.brokers ?? []).map((n) => [n.id, `r:${own.get(n.id) ?? n.name}`]));
  const gather = (kind: 'leader' | 'read') => {
    const out = new Map<string, Flowing>();
    for (const l of flow.links ?? []) {
      if (l.kind !== kind || !l.rate) continue;
      const line = kind === 'leader' ? t.at.get(l.source) : g.at.get(l.target);
      const rack = rackOf.get(kind === 'leader' ? l.target : l.source);
      if (!line || !rack || !rackIds.has(rack)) continue;
      const had = out.get(`${line}|${rack}`);
      if (had) {
        had.rate += l.rate;
        had.links.push(l);
      } else out.set(`${line}|${rack}`, { line, rack, rate: l.rate, links: [l] });
    }
    return [...out.values()];
  };
  const into = gather('leader');
  const read = gather('read');

  // The pixels of a message a second: the largest at which the lines of each column still fit, never past a thickness.
  const sides = [
    { lines: t.lines, links: into, low: TOPIC },
    { lines: g.lines, links: read, low: GROUP },
  ];
  const flowOf = (links: Flowing[], id: string) => links.filter((l) => l.line === id);
  const need = (s: (typeof sides)[number], id: string, k: number) => {
    const own = flowOf(s.links, id);
    return Math.max(s.low, own.length * BASE + sum(own, (l) => l.rate) * k + 6);
  };
  const biggest = Math.max(1, ...sides.flatMap((s) => s.lines.map((l) => sum(flowOf(s.links, l.id), (v) => v.rate))));
  let lo = 0;
  let hi = (150 * Math.min(1.5, h / 568)) / biggest;
  for (let i = 0; i < 40; i++) {
    const m = (lo + hi) / 2;
    if (sides.every((s) => sum(s.lines, (l) => need(s, l.id, m)) <= room)) lo = m;
    else hi = m;
  }
  const k = lo;
  const [topics, groups] = sides.map((s) => {
    const all = sum(s.lines, (l) => need(s, l.id, k));
    const free = Math.max(0, room - all) / (s.lines.length || 1);
    const squeeze = Math.min(1, room / (all || 1));
    let y = TOP;
    return s.lines.map((l): SideLine => {
      const height = need(s, l.id, k) * squeeze + free;
      const out = { ...l, c: y + height / 2 };
      y += height;
      return out;
    });
  });
  const th = (v: number) => BASE + v * k;
  const all = racks.flatMap((r) => r.bars).filter((b) => b.state === 'up');
  const top = all.reduce<Bar | null>((a, b) => (a && a.total >= b.total ? a : b), null);
  return {
    x,
    w,
    h,
    standing,
    racks,
    topics,
    groups,
    into: stack(into, topics, racks, th).map((s) => ({ from: s.line, rack: s.rack, rate: s.rate, bytes: s.bytes, bytesFloor: s.bytesFloor, w: s.w, wr: s.wr, y0: s.atLine, y1: s.atRack })),
    out: stack(read, groups, racks, th).map((s) => ({ rack: s.rack, to: s.line, rate: s.rate, bytes: s.bytes, bytesFloor: s.bytesFloor, w: s.w, wr: s.wr, y0: s.atRack, y1: s.atLine })),
    most: top?.load.id ?? null,
  };
}

/** The bytes a second of what brokers produce, have read and copy, those that do not answer left out. */
export const loadWeights = (load: FlowBrokerLoad[]): Record<'produced' | 'read' | 'copied', Weight> => {
  const there = load.filter((b) => !b.down);
  const of = (part: (b: FlowBrokerLoad) => Parameters<typeof weightOf>[0][number]) => weightOf(there.map((b) => ({ ...part(b), rate_partial: b.rate_partial })));
  return {
    produced: of((b) => ({ rate: b.rate, bytes_rate: b.bytes_rate, bytes_partial: b.bytes_partial })),
    read: of((b) => ({ rate: b.read, bytes_rate: b.read_bytes_rate, bytes_partial: b.read_bytes_partial })),
    copied: of((b) => ({ rate: b.replication, bytes_rate: b.replication_bytes_rate, bytes_partial: b.replication_bytes_partial })),
  };
};

/** What a rack produces, has read and copies, as the server gives it on the node of the rack (msg/s); null where it has no such node. A rate not measured makes them floors. */
export function rackTotals(flow: Pick<Flow, 'brokers'>, name: string): { produced: number; read: number; copied: number; partial: boolean } | null {
  const n = name ? flow.brokers?.find((x) => x.id === `r:${name}`) : undefined;
  return n ? { produced: n.rate, read: n.read ?? 0, copied: n.replication ?? 0, partial: !!n.rate_partial } : null;
}
