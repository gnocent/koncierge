// The geometry of the Description tab of a large consumer group, in px: a line by topic or family and a lane by rack on the left, one square
// by partition, the consumer group where the racks that serve cross the racks that read, the late partitions drawn over, the machines of
// each rack on the right. Pure: no Svelte, no DOM, no clock. The words come from the caller; a colour is the name of a paint.
import { lateLevel } from '../../../lib/groupFacts.ts';
import type { Chosen } from '../../../lib/groupChoice.ts';
import { common } from '../../../lib/groupCrowd.ts';
import { memberName } from '../../../lib/groupFilter.ts';
import type { GroupModel, Machine, Member, Row, Topic } from '../../../lib/groupModel.ts';

export type Show = 'late' | 'ok' | 'crosses' | 'idle' | null;

export interface CrowdWords {
  reads(m: Machine | Member): string;
  /** One word for « reads nothing ». */
  nothing: string;
  member(m: Member): string;
  /** « 3 of 60 late », or the count of its partitions. */
  count(m: Member): string;
  age(seconds: number): string;
  num(n: number): string;
  otherFamilies(n: number): string;
  otherTopics(n: number): string;
  otherMembers(n: number): string;
  noRack: string;
  rack(rack: string): string;
  topics: string;
  late: string;
  oldest: string;
}

export interface Box { x0: number; x1: number; y0: number; y1: number }
/** A label. `cls`: `b` bold, `m` muted, `bad` red. `w`: the width it may take. */
export interface Label { x: number; y: number; text: string; size: number; cls: string; end?: boolean; w: number; tip?: string }
export interface Rect extends Box { kind: 'lane' | 'edge' | 'rule' | 'band' | 'machine' | 'member' | 'idle'; rx: number; rack?: string | null; late?: boolean; warn?: boolean; on?: boolean; dim?: boolean }
/** `paint`: `fan`, `fan2`, `x<i>` of a rack, `a<0..3>` of an age. */
/** `edged`: thick enough for a pale edge that parts it from its neighbours. */
export interface Ribbon { d: string; paint: string; op: number; edged?: boolean }
export interface Cell { x: number; y: number; w: number; h: number; paint: string; label: string }
export interface Pict { name: 'host' | 'people' | 'crown' | 'rack'; x: number; y: number; size: number }
/** A block of squares, `per` a line, each standing for `of` partitions. */
export interface Grid { x: number; y: number; per: number; w: number; h: number; of: number; rows: Row[] }
export interface LeftRow extends Box { kind: 'topic' | 'family' | 'rest'; key: string; late: number }
export interface Stop extends Box { chosen: Chosen }

export interface CrowdPlan {
  w: number;
  h: number;
  x: { l0: number; l1: number; g0: number; g1: number; r0: number; r1: number };
  top: number;
  by: 'topic' | 'family';
  stem: string;
  rows: LeftRow[];
  labels: Label[];
  rects: Rect[];
  ribbons: Ribbon[];
  /** The squares, one path by paint: `r<i|n>` up to date on the rack i, `a<0..3>` late, with `-d` when set aside. */
  paths: Record<string, string>;
  chips: Cell[];
  pics: Pict[];
  grids: Grid[];
  /** The named objects, in the order of the keyboard; a later one is inside an earlier one. */
  stops: Stop[];
  core: { x0: number; x1: number; y0: number; y1: number; name: string[]; waist: [number, number]; cross: number | null; of: number };
  coordinator: Box | null;
  nobody: Box | null;
  /** The reader of a manual group: no machine to draw, its box says why. */
  reader: (Box & { chips: never[] }) | null;
  /** « n late » at the head of the consumer group; null when none. */
  lateAt: { x: number; y: number } | null;
  u: { w: number; h: number; text: boolean; of: number };
  how: 'told' | 'named' | 'packed' | 'pod' | 'rack' | null;
}

const TOP = 36;
const COORD = 66;
const HEAD = 24;
const LINE = 16.6;
const PODS = 14;
const NARROWEST = 900;
const SHORTEST = 420;

const sum = <T>(l: T[], f: (v: T) => number) => l.reduce((a, v) => a + f(v), 0);
const n1 = (v: number) => Math.round(v * 10) / 10;
const byName = new Intl.Collator(undefined, { numeric: true }).compare;
/** The width of a text, by its count of characters: enough to choose a form. */
export const wide = (s: string, size = 13, bold = false) => s.length * size * (bold ? 0.6 : 0.55);
/** A text cut in its middle so that it holds in `room`. */
export function cut(s: string, room: number, size = 13, bold = false): string {
  if (wide(s, size, bold) <= room) return s;
  const n = Math.floor(room / (size * (bold ? 0.6 : 0.55))) - 1;
  return n < 2 ? '' : `${s.slice(0, Math.ceil(n / 2))}…${s.slice(s.length - Math.floor(n / 2))}`;
}
/** `lateTone` of `lib/groupHolder`, for what is late: that module cannot be loaded without the words of the page. */
const lateTone = (of: { late: number | boolean; behind: number | null }) => (!of.late ? undefined : lateLevel((of.behind ?? 0) * 1000) === 'warn' ? 'warn' : 'bad');
export const ageStep = (s: number) => (s < 300 ? 0 : s < 900 ? 1 : s < 7200 ? 2 : 3);
const rackIndex = (racks: readonly string[], rack: string | null) => {
  const i = rack ? racks.indexOf(rack) : -1;
  return i >= 0 && i < 3 ? String(i) : 'n';
};
const crosses = (r: Row) => !!r.member && !!r.rack && !!r.hostRack && r.rack !== r.hostRack;
const lateFirst = (a: Row, b: Row) => (b.late ? (b.behind ?? 0) + 1 : 0) - (a.late ? (a.behind ?? 0) + 1 : 0) || a.topic.localeCompare(b.topic) || a.partition - b.partition;

/** A ribbon through points [x, middle, width]. */
function band(points: [number, number, number][]): string {
  const edge = (l: [number, number][]) => l.slice(1).map(([x, y], i) => {
    const [px, py] = l[i], m = n1((px + x) / 2);
    return `C${m} ${n1(py)} ${m} ${n1(y)} ${n1(x)} ${n1(y)}`;
  }).join('');
  const up = points.map(([x, c, w]): [number, number] => [x, c - w / 2]);
  const down = [...points].reverse().map(([x, c, w]): [number, number] => [x, c + w / 2]);
  return `M${n1(up[0][0])} ${n1(up[0][1])}${edge(up)}L${n1(down[0][0])} ${n1(down[0][1])}${edge(down)}Z`;
}

// ───────────── the lines at the left
interface Line { kind: LeftRow['kind']; key: string; name: string; topics: number; rows: Row[]; late: number; behind: number }

function lines(model: GroupModel, most: number, words: CrowdWords): { by: 'topic' | 'family'; rows: Line[] } {
  const line = (kind: Line['kind'], key: string, topics: Topic[]): Line => {
    const rows = topics.flatMap((t) => t.rows);
    return { kind, key, name: key, topics: topics.length, rows, late: rows.filter((r) => r.late).length || sum(topics, (t) => t.late), behind: Math.max(0, ...topics.map((t) => t.behind ?? 0)) };
  };
  const all = model.topics;
  if (all.length <= most) return { by: 'topic', rows: all.map((t) => line('topic', t.name, [t])) };
  const families = new Map<string, Topic[]>();
  for (const t of all) {
    const k = t.family ?? t.name;
    const l = families.get(k);
    if (l) l.push(t);
    else families.set(k, [t]);
  }
  if (families.size > 1) {
    const l = [...families].map(([k, t]) => line('family', k, t)).sort((a, b) => b.rows.length - a.rows.length || byName(a.key, b.key));
    const rest = l.length > most ? l.splice(most - 1) : [];
    const out = l.sort((a, b) => byName(a.key, b.key));
    if (rest.length) {
      const names = new Set(rest.map((r) => r.key));
      out.push({ ...line('rest', '', all.filter((t) => names.has(t.family ?? t.name))), name: words.otherFamilies(rest.length) });
    }
    return { by: 'family', rows: out };
  }
  // A single family too large to be named: the topics late first, the busiest next, then the others together.
  const l = [...all].sort((a, b) => (b.late ? (b.behind ?? 0) + 1 : 0) - (a.late ? (a.behind ?? 0) + 1 : 0) || (b.produced ?? 0) - (a.produced ?? 0));
  const head = l.slice(0, Math.max(1, Math.min(most - 1, Math.max(l.filter((t) => t.late).length, Math.round(0.72 * most)))));
  const out = head.map((t) => line('topic', t.name, [t]));
  out.push({ ...line('rest', '', l.slice(head.length)), name: words.otherTopics(l.length - head.length) });
  return { by: 'topic', rows: out };
}

// ───────────── the drawing
/** The columns of a drawing `w` wide: what is read, the consumer group, who reads. */
export function columnsOf(w: number): CrowdPlan['x'] {
  const narrow = w < 1131, spread = Math.max(0, w - 1131);
  const lw = (narrow ? 334 : 384) + 0.36 * spread, rw = (narrow ? 337 : 389) + 0.32 * spread, gap = (narrow ? 42 : 58) + 0.1 * spread;
  return { l0: 14, l1: 14 + lw, g0: 14 + lw + gap, g1: w - 14 - rw - gap, r0: w - 14 - rw, r1: w - 14 };
}

export function crowd({ model, w: width, h: height, chosen, show, coordinator, words, said = 0 }: { model: GroupModel; w: number; h: number; chosen: Chosen | null; show: Show; coordinator: boolean; words: CrowdWords; /** The lines under what the group reads: a leader not known, and where to ask for it. */ said?: number }): CrowdPlan {
  const w = Math.max(width, NARROWEST);
  const h = Math.max(height, SHORTEST);
  const narrow = w < 1131;
  const spread = Math.max(0, w - 1131);
  const x = columnsOf(w);
  const foot = h - 4;
  const room = foot - TOP - HEAD - 4;
  const rows = model.rows;
  const none = !model.members.length;
  const racks: (string | null)[] = [...model.racks, ...(rows.some((r) => !r.rack) ? [null] : [])];

  const labels: Label[] = [], rects: Rect[] = [], ribbons: Ribbon[] = [], chips: Cell[] = [], pics: Pict[] = [], grids: Grid[] = [], stops: Stop[] = [];
  const paths: Record<string, string[]> = {};
  const label = (lx: number, y: number, text: string, cls: string, lwidth: number, more: Partial<Label> = {}) => {
    const size = more.size ?? 13;
    const said = cut(text, lwidth, size, cls.includes('b'));
    if (said) labels.push({ x: n1(lx), y: n1(y), text: said, size, cls, w: n1(Math.min(lwidth, wide(said, size, cls.includes('b')))), ...(said === text ? {} : { tip: text }), ...more });
  };
  const rect = (kind: Rect['kind'], x0: number, y0: number, rwidth: number, rheight: number, rx: number, more: Partial<Rect> = {}) =>
    rects.push({ kind, x0: n1(x0), y0: n1(y0), x1: n1(x0 + Math.max(0, rwidth)), y1: n1(y0 + Math.max(0, rheight)), rx, ...more });

  // ── left
  const { by, rows: list } = lines(model, Math.max(2, Math.floor(room / LINE)), words);
  const lone = list.length === 1;
  const named = list.filter((r) => r.kind !== 'rest').map((r) => r.name);
  const stem = lone ? '' : common(named);
  const say = (r: Line) => (lone ? '' : r.kind === 'rest' ? r.name : r.name.slice(stem.length));
  const anyLate = list.some((r) => r.late);
  const topicsW = by === 'family' ? 14 + wide(words.num(Math.max(...list.map((r) => r.topics)))) : 0;
  const nameW = lone ? 0 : Math.min((narrow ? 160 : 190) + 0.12 * spread, Math.max(48, ...list.map((r) => wide(say(r), 13, true) + topicsW)) + 8);
  const lateW = anyLate ? 58 : 6;
  const laneGap = racks.length > 4 ? 2 : 4;
  const colW = Math.max(8, (x.l1 - x.l0 - nameW - lateW - laneGap * (racks.length - 1)) / Math.max(1, racks.length));
  const colX = racks.map((_, i) => x.l0 + nameW + i * (colW + laneGap));
  const cells = list.map((r) => racks.map((k) => r.rows.filter((q) => (q.rack ?? null) === k).sort(lateFirst)));

  type Unit = { w: number; h: number; text: boolean; of: number };
  const squares = (n: number, u: Unit) => Math.ceil(n / u.of);
  const leftOf = (u: Unit) => {
    const per = Math.max(1, Math.floor((colW - 6) / u.w));
    return cells.map((c) => Math.max(LINE, Math.max(0, ...c.map((l) => Math.ceil(squares(l.length, u) / per))) * u.h + 4));
  };

  // ── right: a place by rack, its machines, their members
  const bandKeys = [...new Set([...model.racks, ...model.members.map((m) => m.rack)])];
  const bands = bandKeys.map((k) => ({ k, of: model.machines.filter((m) => m.rack === k).sort((a, b) => byName(a.host, b.host)) })).filter((b) => b.of.length);
  const rw = x.r1 - x.r0 - 18;
  const pods = model.machines.length > PODS;
  const HOST = Math.min(rw * 0.45, Math.max(0, ...model.machines.map((m) => 42 + Math.max(wide(m.host, 13, true), wide(words.reads(m))))) + 0.04 * spread);
  const NAME = Math.min(rw * 0.5, (narrow ? 132 : 150) + 0.06 * spread);
  const hosts = common(model.machines.map((m) => m.host));
  const podC = rw >= 480 ? 5 : 4;
  const podW = (rw - 5 * (podC - 1)) / podC;
  const gaps = 8 * Math.max(0, bands.length - 1);

  const packed = (m: Machine, u: Unit) => {
    // A machine that reads nothing is one line.
    if (!m.partitions && m.members.length * 17 <= rw - HOST - 90) return { k: 1, w: m.members.map(() => 13), over: 0, h: 24 };
    const fit = (space: number, over: number) => {
      for (let k = 1; k < 140; k++) {
        const widths = m.members.map((q) => (q.rows.length ? Math.ceil(squares(q.rows.length, u) / k) * u.w + 5 : 13));
        const need = sum(widths, (v) => v) + 4 * (widths.length - 1);
        if (need <= space) {
          const more = Math.max(0, Math.min(46, Math.floor((space - need) / widths.length)));
          return { k, w: widths.map((v, i) => (m.members[i].rows.length ? v + more : v)), over, h: over ? over + k * u.h + 9 : Math.max(34, k * u.h + 9) };
        }
        if (need === 17 * widths.length - 4) break;
      }
      return null;
    };
    const beside = fit(rw - HOST - 8, 0), under = fit(rw - 14, 24);
    return !beside || (under && under.h < beside.h) ? under : beside;
  };
  const tall = (q: Member, per: number, u: Unit) => Math.max(1, Math.ceil(squares(q.rows.length, u) / per)) * u.h;
  const namedOf = (m: Machine, u: Unit) => {
    const per = Math.max(1, Math.floor((rw - 24 - NAME) / u.w)), l = m.members.map((q) => Math.max(30, tall(q, per, u) + 8));
    return { per, l, h: 30 + sum(l, (v) => v + 4) + 3 };
  };
  const told = (m: Machine, u: Unit) => {
    const per = Math.max(1, Math.floor((rw - 30) / u.w)), l = m.members.map((q) => tall(q, per, u) + 46);
    return { per, l, h: 32 + sum(l, (v) => v + 4) + 3 };
  };
  const podOf = (m: Machine, u: Unit) => {
    const per = Math.max(1, Math.floor((podW - 42) / u.w));
    return { per, h: Math.max(20, Math.ceil(squares(m.rows.length, u) / per) * u.h + 6) };
  };
  const rackOf = (of: Machine[], u: Unit) => {
    const per = Math.max(1, Math.floor((rw - 8) / u.w));
    return { per, h: HEAD + Math.ceil(squares(sum(of, (m) => m.rows.length), u) / per) * u.h + 8 };
  };
  type How = NonNullable<CrowdPlan['how']>;
  const rightOf = (u: Unit, how: How): { h: number; lines: number[]; l: ({ h: number; per?: number; k?: number; w?: number[]; over?: number; l?: number[] } | null)[] }[] =>
    bands.map((b) => {
      if (how === 'rack') return { h: rackOf(b.of, u).h, lines: [], l: [] };
      if (how === 'pod') {
        const l = b.of.map((m) => podOf(m, u)), lineH: number[] = [];
        for (let i = 0; i < l.length; i += podC) lineH.push(Math.max(...l.slice(i, i + podC).map((v) => v.h)));
        // A few partitions stay on one line beside their machine.
        const wraps = b.of.some((m, i) => squares(m.rows.length, u) <= 4 && squares(m.rows.length, u) > l[i].per);
        return { h: wraps ? Infinity : HEAD + sum(lineH, (v) => v + 5) + 3, lines: lineH, l };
      }
      const l = b.of.map((m) => (how === 'told' ? told(m, u) : how === 'named' ? namedOf(m, u) : packed(m, u)));
      return { h: l.includes(null) ? Infinity : HEAD + sum(l, (v) => v!.h + 5) + 3, lines: [], l };
    });

  // The largest square with which both sides hold: a number, then a square, smaller and smaller, then several partitions a square.
  const pill = Math.ceil(Math.max(32, 11 + 7.4 * Math.max(0, ...rows.map((r) => `p${r.partition}`.length))));
  const texts: Unit[] = by === 'topic' && rows.length <= 80 && colW >= pill + 7 ? [{ w: pill + 1, h: 21, text: true, of: 1 }, { w: pill, h: 17, text: true, of: 1 }] : [];
  const small = (s: number, of = 1): Unit => ({ w: s, h: s, text: false, of });
  const sizes: Unit[] = [...texts, ...Array.from({ length: 53 }, (_, i) => small(16 - i / 4)), ...[2, 3, 4, 6, 8, 12, 16, 24, 32, 48, 64, 96, 128, 192, 256, 512, 1024, 2048, 5000].map((of) => small(4, of))];
  let u = sizes[sizes.length - 1], how: How | null = null, lh = leftOf(u);
  // The machines one by one while some size allows it; else a box by rack.
  search: for (const whole of [false, true])
    for (const size of sizes) {
      const left = leftOf(size);
      if (sum(left, (v) => v) > room && size !== sizes[sizes.length - 1]) continue;
      const forms: How[] = whole ? ['rack'] : pods ? ['pod'] : size.w >= 7 ? ['told', 'named', 'packed'] : ['packed'];
      const found = none ? null : forms.find((f) => sum(rightOf(size, f), (b) => b.h) + gaps <= foot - TOP);
      if (none || found) {
        [u, how, lh] = [size, found ?? null, left];
        break search;
      }
    }
  if (!none && !how) how = 'rack';
  const rh = how ? rightOf(u, how) : [];
  let ul = u;
  if (lone) {
    ul = [...(texts.length ? [24, 21, 18].map((s): Unit => ({ w: pill, h: s, text: true, of: 1 })) : []), ...[24, 22, 20, 18].map((s) => small(s)), u].find((v) => v === u || (v.w > u.w && sum(leftOf(v), (q) => q) <= room))!;
    lh = leftOf(ul);
  }
  const side = (v: Unit) => (v.text ? 0 : Math.max(2, v.w - (v.w >= 9 ? 2 : 1)));

  const kept = (r: Row) => (show === 'late' ? r.late : show === 'ok' ? !r.late && !r.undated : show === 'crosses' ? crosses(r) : show !== 'idle');
  const grid = (l: Row[], gx: number, gy: number, per: number, v: Unit) => {
    if (!l.length) return;
    grids.push({ x: gx, y: gy, per, w: v.w, h: v.h, of: v.of, rows: l });
    for (let i = 0, at = 0; i < l.length; i += v.of, at++) {
      // The late ones come first: the first of a square is its worst.
      const r = l[i];
      const cx = n1(gx + (at % per) * v.w), cy = n1(gy + Math.floor(at / per) * v.h);
      const key = `${r.late ? `a${ageStep(r.behind ?? 0)}` : r.undated ? 'un' : `r${rackIndex(model.racks, r.rack)}`}${l.slice(i, i + v.of).some(kept) ? '' : '-d'}`;
      if (v.text) chips.push({ x: cx, y: cy, w: v.w - 3, h: v.h - 2, paint: key, label: `p${r.partition}` });
      else {
        const s = side(v);
        (paths[key] ??= []).push(s >= 7 ? `M${n1(cx + 2)} ${cy}h${s - 4}q2 0 2 2v${s - 4}q0 2 -2 2h-${s - 4}q-2 0 -2 -2v-${s - 4}q0 -2 2 -2z` : `M${cx} ${cy}h${s}v${s}h-${s}z`);
      }
    }
  };

  // ── left: the lanes, the names, the squares
  racks.forEach((k, i) => {
    rect('lane', colX[i], TOP, colW, foot - TOP, 8, { rack: k });
    rect('edge', colX[i], TOP, colW, 4, 2, { rack: k });
    const short = k ? k.slice(common(model.racks).length) : '?';
    const name = !k ? words.noRack : wide(k, 13, true) <= colW - 8 ? k : short;
    const icon = colW > 84;
    if (icon) pics.push({ name: 'rack', x: colX[i] + 6, y: TOP + 8, size: 14 });
    label(colX[i] + (icon ? 25 : 4), TOP + 19, name, 'b', colW - (icon ? 29 : 6), { tip: k ?? words.noRack });
  });
  if (stem && nameW > 40) label(x.l0, TOP + 19, stem, 'm', nameW - topicsW - 4);
  if (by === 'family' && nameW - topicsW > 40) label(x.l0 + nameW - 9, TOP + 19, words.topics, 'm', Math.max(topicsW, wide(words.topics, 12) + 4), { end: true, size: 12 });
  if (anyLate) label(x.l1, TOP + 19, by === 'family' ? words.late : words.oldest, 'm', lateW - 8, { end: true, size: 12 });
  const spare = Math.max(0, Math.min(9, (room - sum(lh, (v) => v)) / Math.max(1, list.length)));
  const per = Math.max(1, Math.floor((colW - 6) / ul.w));
  let y = TOP + HEAD + Math.max(0, (room - sum(lh, (v) => v) - spare * list.length) / 2);
  const left: LeftRow[] = list.map((r, i) => {
    const lineH = lh[i] + spare, c = y + lineH / 2, y0 = y;
    y += lineH;
    if (i) rect('rule', x.l0, y0, x.l1 - x.l0, 0, 0);
    if (!lone) label(x.l0, c + 4.5, say(r), r.kind === 'rest' ? 'm' : 'b', nameW - topicsW - 2, r.kind === 'rest' ? {} : { tip: r.name });
    if (by === 'family') label(x.l0 + nameW - 9, c + 4.5, words.num(r.topics), 'm', topicsW - 10, { end: true });
    cells[i].forEach((l, j) => {
      const high = Math.ceil(squares(l.length, ul) / per) * ul.h - (ul.text ? 2 : ul.w - side(ul));
      const off = lone ? Math.max(0, (colW - 8 - per * ul.w + (ul.text ? 3 : ul.w - side(ul))) / 2) : 0;
      grid(l, colX[j] + 4 + off, c - high / 2, per, ul);
    });
    if (r.late) label(x.l1, c + 4.5, by === 'family' ? words.num(r.late) : words.age(r.behind), `b ${lateTone(r) ?? 'bad'}`, lateW - 4, { end: true });
    if (lone && r.late && r.late < 9) r.rows.filter((q) => q.late).forEach((q, n) => c + 24 + 17 * n < foot && label(x.l1, c + 24 + 17 * n, `p${q.partition}`, lateTone(q) ?? 'bad', lateW - 4, { end: true }));
    const out = { kind: r.kind, key: r.key, late: r.late, x0: x.l0, x1: x.l1, y0, y1: y };
    if (r.kind !== 'rest') stops.push({ x0: x.l0, x1: x.l1, y0, y1: y, chosen: { kind: r.kind, key: r.key } });
    return out;
  });

  // ── right
  const on = (kind: Chosen['kind'], key: string) => chosen?.kind === kind && chosen.key === key;
  const places = new Map<string, Box>();
  const spareR = none ? 0 : Math.max(0, (foot - TOP - gaps - sum(rh, (b) => b.h)) / Math.max(1, bands.length));
  const lateBoxes: { box: Box; rows: Row[] }[] = [];
  let by0 = TOP;
  const idleDim = (partitions: number) => show === 'idle' && partitions > 0;
  const memberBox = (q: Member, bx: number, y0: number, bw: number, bh: number) => {
    rect(q.partitions ? 'member' : 'idle', bx, y0, bw, bh, 5, { on: on('member', q.id), dim: idleDim(q.partitions) });
    stops.push({ x0: bx, x1: bx + bw, y0, y1: y0 + bh, chosen: { kind: 'member', key: q.id } });
    places.set(q.id, { x0: bx, x1: bx + bw, y0, y1: y0 + bh });
  };
  const crown = (bx: number, y0: number) => pics.push({ name: 'crown', x: bx - 10.5, y: y0 - 6.5, size: 15 });
  const hostStop = (m: Machine, box: Box) => {
    places.set(m.host, box);
    stops.push({ ...box, chosen: { kind: 'host', key: m.host } });
  };
  bands.forEach((b, i) => {
    const bandH = Math.min(rh[i].h + spareR, foot - by0);
    const gapM = how === 'told' ? 0 : Math.min(10, spareR / (b.of.length + 1));
    const bx = x.r0 + 7;
    rect('band', x.r0, by0, x.r1 - x.r0, bandH, 10, { rack: b.k });
    rect('edge', x.r1 - 4, by0, 4, bandH, 2, { rack: b.k });
    pics.push({ name: 'rack', x: x.r0 + 9, y: by0 + 5, size: 14 });
    label(x.r0 + 28, by0 + 17, b.k ? words.rack(b.k) : words.noRack, 'b', rw - 24);
    if (how === 'rack') {
      const all = b.of.flatMap((m) => m.rows).sort(lateFirst);
      const bad = b.of.some((m) => m.late);
      grid(all, bx, by0 + HEAD, rackOf(b.of, u).per, u);
      const box = { x0: x.r0, x1: x.r1, y0: by0, y1: by0 + bandH };
      for (const m of b.of) places.set(m.host, box);
      if (bad) lateBoxes.push({ box, rows: all.filter((r) => r.late) });
      stops.push({ ...box, chosen: { kind: 'host', key: (b.of.find((m) => m.late) ?? b.of[0]).host } });
    } else if (how === 'pod') {
      let my = by0 + HEAD + Math.max(0, (spareR - gapM) / 2);
      rh[i].lines.forEach((mh, l) => {
        b.of.slice(l * podC, l * podC + podC).forEach((m, j) => {
          const px = bx + j * (podW + 5), pp = podOf(m, u).per;
          rect('machine', px, my, podW, mh, 6, { late: !!m.late, warn: lateTone(m) === 'warn', on: on('host', m.host), dim: idleDim(m.partitions) });
          hostStop(m, { x0: px, x1: px + podW, y0: my, y1: my + mh });
          label(px + 6, my + mh / 2 + 4.5, hosts ? `.${m.host.slice(hosts.length)}` : m.host.slice(-4), m.late ? `b ${lateTone(m)}` : '', 32, { tip: m.host });
          const high = Math.ceil(squares(m.rows.length, u) / pp) * u.h - (u.w - side(u));
          grid([...m.rows].sort(lateFirst), px + 40, my + (mh - high) / 2, pp, u);
          if (m.members.some((q) => q.leads)) crown(px + podW - 3, my + 1);
          if (m.late) lateBoxes.push({ box: places.get(m.host)!, rows: m.rows.filter((r) => r.late) });
        });
        my += mh + 5;
      });
    } else if (how) {
      let my = by0 + HEAD + gapM / 2;
      b.of.forEach((m, j) => {
        const it = rh[i].l[j]!;
        const members = sum(b.of, (q) => q.members.length);
        const mh = it.h + (how === 'told' ? Math.min(26, spareR / members) * m.members.length : 0);
        rect('machine', bx, my, rw, mh, 9, { late: !!m.late, warn: lateTone(m) === 'warn', on: on('host', m.host), dim: show === 'idle' && m.members.every((q) => q.partitions) });
        hostStop(m, { x0: bx, x1: bx + rw, y0: my, y1: my + mh });
        const cls = m.late ? `b ${lateTone(m)}` : 'm';
        const reading = how === 'packed' && it.h === 24 && !m.partitions && wide(words.reads(m)) > rw - HOST - m.members.length * 17 - 18 ? words.nothing : words.reads(m);
        if (how === 'packed' && it.h === 24) {
          const c0 = my + mh / 2;
          pics.push({ name: 'host', x: bx + 8, y: c0 - 9, size: 18 });
          label(bx + 32, c0 + 4.5, m.host, 'b', HOST - 34);
          label(bx + rw - 10, c0 + 4.5, reading, cls, rw - HOST - m.members.length * 17 - 18, { end: true });
          m.members.forEach((q, n) => memberBox(q, bx + HOST + n * 17, c0 - 8, 13, 16));
          if (m.members.some((q) => q.leads)) crown(bx + HOST + 10, c0 - 8);
        } else if (how === 'packed') {
          const c0 = it.over ? my + it.over + (mh - it.over) / 2 - 2 : my + mh / 2;
          const one = it.over ? my + 16.5 : null;
          pics.push({ name: 'host', x: bx + 8, y: (one ? one - 4.5 : c0) - 9, size: 18 });
          label(bx + 32, one ?? c0 - 2, m.host, 'b', (one ? rw / 2 : HOST) - 34);
          label(one ? bx + rw - 10 : bx + 32, one ?? c0 + 13, reading, cls, (one ? rw / 2 : HOST) - 34, one ? { end: true } : {});
          let mx = it.over ? bx + 7 : bx + HOST;
          m.members.forEach((q, n) => {
            const bw = it.w![n], boxH = Math.max(it.k! * u.h + 4, 16), y1 = c0 - boxH / 2;
            memberBox(q, mx, y1, bw, boxH);
            grid([...q.rows].sort(lateFirst), mx + 3, y1 + 2.5, Math.max(1, Math.ceil(squares(q.rows.length, u) / it.k!)), u);
            if (q.leads) crown(mx + bw - 3, y1 + 1);
            mx += bw + 4;
          });
          if (m.late) lateBoxes.push({ box: places.get(m.host)!, rows: m.rows.filter((r) => r.late) });
        } else {
          pics.push({ name: 'host', x: bx + 9, y: my + 6, size: 18 });
          label(bx + 34, my + 20, m.host, 'b', rw / 2 - 34, { size: 15 });
          label(bx + rw - 12, my + 20, reading, cls, rw / 2 - 16, { end: true });
          let qy = my + 30;
          m.members.forEach((q, n) => {
            const more = how === 'told' ? Math.min(26, spareR / members) : 0, qh = it.l![n] + more;
            memberBox(q, bx + 6, qy, rw - 12, qh);
            const full = memberName(q.client, q.id);
            const own = [...q.rows].sort(lateFirst);
            if (how === 'told') {
              const l0 = qy + 18 + more / 5, l1 = l0 + 17, name = wide(full, 13, true) <= rw - 180 ? full : q.client;
              pics.push({ name: 'people', x: bx + 13, y: l0 - 13, size: 18 });
              label(bx + 37, l0, name, 'b', rw - 190, { tip: q.id });
              if (q.leads) pics.push({ name: 'crown', x: bx + 41 + Math.min(wide(name, 13, true), rw - 190), y: l0 - 14, size: 16 });
              const cw = wide(words.count(q));
              label(bx + 37, l1, words.member(q), q.late ? (lateTone(q) ?? 'bad') : 'm', rw - 55 - cw * 0.95);
              if (q.late) label(bx + rw - 16, l0, words.reads(q), `b ${lateTone(q)}`, 130, { end: true });
              label(bx + rw - 16, l1, words.count(q), q.late ? (lateTone(q) ?? 'bad') : 'm', cw, { end: true });
              grid(own, bx + 14, l1 + 7 + more / 4, it.per!, u);
            } else {
              const high = tall(q, it.per!, u) - (u.text ? 2 : u.w - side(u)), nx = bx + rw - NAME, c0 = qy + qh / 2;
              grid(own, bx + 12, qy + (qh - high) / 2, it.per!, u);
              pics.push({ name: 'people', x: nx, y: c0 - 8, size: 16 });
              label(nx + 22, c0 - 2, wide(full, 13, true) <= NAME - 44 ? full : q.client, 'b', NAME - 44, { tip: q.id });
              label(nx + 22, c0 + 12, words.member(q), q.late ? (lateTone(q) ?? 'bad') : 'm', NAME - 30, { size: 12 });
              if (q.leads) pics.push({ name: 'crown', x: bx + rw - 26, y: c0 - 15, size: 16 });
            }
            if (q.late) lateBoxes.push({ box: places.get(q.id)!, rows: q.rows.filter((r) => r.late) });
            qy += qh + 4;
          });
        }
        my += mh + 5 + gapM;
      });
    }
    by0 += bandH + 8;
  });
  const nobody = none ? { x0: x.r0, x1: x.r1, y0: TOP, y1: foot } : null;
  const reader = model.manual && !none ? { x0: x.r0, x1: x.r1, y0: TOP, y1: foot, chips: [] } : null;

  // ── the consumer group and its coordinator
  const gy0 = coordinator ? TOP + COORD + 12 : TOP, gm = (x.g0 + x.g1) / 2, room0 = x.g1 - x.g0 - 57;
  const chars = Math.max(6, Math.floor(room0 / 9));
  const at0 = [...model.name.matchAll(/[.\-_]/g)].map((m) => m.index + 1).filter((i) => i <= chars && model.name.length - i <= chars).at(-1) ?? chars;
  const name = wide(model.name, 15, true) <= room0 ? [model.name] : [model.name.slice(0, at0), cut(model.name.slice(at0), room0, 15, true)];
  const cross = rows.some((r) => !r.rack || !r.hostRack) ? null : rows.filter(crosses).length;
  const w0 = gy0 + 58 + (name.length - 1) * 18 + said * 17, w1 = Math.max(w0 + 40, foot - 62);
  const late = rows.filter((r) => r.late), calm = rows.filter((r) => !r.late);
  let lateAt: CrowdPlan['lateAt'] = null;

  // ── what flows
  const faded = (set: Show[]) => (set.includes(show) ? 0.25 : 1);
  if (none) {
    let at = w0;
    for (const r of left) {
      const n = list[left.indexOf(r)].rows.length;
      if (!n) continue;
      const rwid = (n / rows.length) * (w1 - w0), c = (r.y0 + r.y1) / 2;
      ribbons.push({ d: band([[x.l1 + 5, c, Math.max(2, r.y1 - r.y0 - 5)], [x.g0, at + rwid / 2, rwid], [gm, at + rwid / 2, rwid]]), paint: r.late ? 'a2' : 'fan', op: 0.6 });
      at += rwid;
    }
  } else if (rows.length) {
    const LATE = late.length ? 20 : 0, gapL = late.length && calm.length ? 16 : 0;
    const k = Math.max(0, w1 - w0 - LATE - gapL - 6 * Math.max(0, racks.length - 1)) / rows.length, red = late.length * k;
    const calm0 = w0 + LATE + red + gapL;
    const lineCalm = left.map((_, i) => list[i].rows.filter((r) => !r.late).length);
    const fans: string[] = [];
    const span = calm.length * k + 6 * Math.max(0, racks.length - 1), kc = calm.length ? span / calm.length : 0;
    let at = calm0;
    left.forEach((r, i) => {
      const n = lineCalm[i];
      if (!n) return;
      const rwid = n * kc;
      fans.push(band([[x.l1 + (late.length ? 5 : 2), (r.y0 + r.y1) / 2, Math.max(2, Math.min(r.y1 - r.y0 - 4, rwid * 1.6))], [x.g0, at + rwid / 2, rwid + 0.3]]));
      at += rwid;
    });
    ribbons.push({ d: fans.join(''), paint: 'fan', op: faded(['late']) });
    // From the rack that serves to the rack that reads.
    const readers = bands.map((b) => b.k);
    const count = new Map<string, number>();
    const pair = (a: string | null, b: string | null) => `${a}\u0000${b}`;
    for (const r of calm) count.set(pair(r.rack, r.hostRack), (count.get(pair(r.rack, r.hostRack)) ?? 0) + 1);
    const of = (f: (r: Row) => boolean) => calm.filter(f).length;
    const spanR = span - 6 * Math.max(0, readers.length - 1);
    let a0 = calm0, b0 = calm0;
    const from = racks.map((q) => {
      const n = of((r) => r.rack === q), out = { q, y: a0, h: n * k, at: a0 };
      a0 += n * k + 6;
      return out;
    });
    const into = readers.map((q) => {
      const n = of((r) => r.hostRack === q), ih = calm.length ? Math.max(0, (n / calm.length) * spanR) : 0, out = { q, y: b0, h: ih, at: b0, k: n ? ih / n : 0 };
      b0 += ih + 6;
      return out;
    });
    const same: Ribbon[] = [], moved: Ribbon[] = [];
    for (const a of from)
      for (const b of into) {
        const n = count.get(pair(a.q, b.q));
        if (!n) continue;
        const wa = n * k, wb = n * b.k, stays = a.q === b.q;
        (stays ? same : moved).push({ d: band([[x.g0 + 7, a.at + wa / 2, wa], [x.g1 - 7, b.at + wb / 2, wb]]), paint: `x${rackIndex(model.racks, a.q)}`, op: (stays ? 0.38 : 0.85) * faded(stays ? ['late', 'crosses'] : ['late']) });
        a.at += wa;
        b.at += wb;
      }
    ribbons.push(...same, ...moved);
    for (const a of from) if (a.h) ribbons.push({ d: `M${x.g0 + 1} ${n1(a.y)}h7v${n1(a.h)}h-7z`, paint: `x${rackIndex(model.racks, a.q)}`, op: 1 });
    for (const b of into) if (b.h) ribbons.push({ d: `M${x.g1 - 8} ${n1(b.y)}h7v${n1(b.h)}h-7z`, paint: `x${rackIndex(model.racks, b.q)}`, op: 1 });
    // Out of it, to each machine or rack.
    const outs: string[] = [];
    if (how === 'pod' || how === 'rack') {
      bands.forEach((b, i) => {
        const q = into[i], box = rects.filter((r) => r.kind === 'band')[i];
        if (q.h) outs.push(band([[x.g1, q.y + q.h / 2, q.h], [x.r0 + 1, (box.y0 + box.y1) / 2, Math.max(2, box.y1 - box.y0 - 16)]]));
      });
    } else {
      bands.forEach((b, i) => {
        let oy = into[i].y;
        for (const m of b.of) {
          const n = m.rows.filter((r) => !r.late).length, ow = n * into[i].k, p = places.get(m.host);
          if (!n || !p) continue;
          outs.push(band([[x.g1, oy + ow / 2, ow + 0.3], [p.x0, (p.y0 + p.y1) / 2, Math.max(1.5, Math.min(p.y1 - p.y0 - 8, ow * 1.6))]]));
          oy += ow;
        }
      });
    }
    ribbons.push({ d: outs.join(''), paint: 'fan2', op: faded(['late']) });
    // The late ones: in from each line, together, then out to what holds them. One path by age.
    if (late.length) {
      lateAt = { x: x.g0 + 12, y: w0 + 13 };
      let a = w0 + LATE, b = w0 + LATE;
      const ins = left.map((r, i) => {
        const rl = list[i].rows.filter((q) => q.late), thick = Math.min(rl.length * k, r.y1 - r.y0 - 3);
        const out = { rows: rl, a, e: (r.y0 + r.y1) / 2 - thick / 2, k: rl.length ? thick / rl.length : 0 };
        a += rl.length * k;
        return out;
      });
      const ends = lateBoxes.sort((p, q) => p.box.y0 - q.box.y0 || p.box.x0 - q.box.x0).map((e) => {
        const thick = Math.max(1, Math.min(e.rows.length * k, e.box.y1 - e.box.y0 - 8));
        const out = { ...e, set: new Set(e.rows), a: b, e: (e.box.y0 + e.box.y1) / 2 - thick / 2, k: thick / e.rows.length };
        b += e.rows.length * k;
        return out;
      });
      const threads: Record<'thin' | 'thick', string[][]> = { thin: [[], [], [], []], thick: [[], [], [], []] };
      for (const r of ins)
        for (const e of ends) {
          const l = r.rows.filter((q) => e.set.has(q)), n = l.length;
          if (!n) continue;
          threads[n * k > 3 ? 'thick' : 'thin'][ageStep(Math.max(...l.map((q) => q.behind ?? 0)))].push(band([[x.l1 + 5, r.e + (n * r.k) / 2, Math.max(1.2, n * r.k)], [x.g0, r.a + (n * k) / 2, Math.max(1, n * k)], [x.g1, e.a + (n * k) / 2, Math.max(1, n * k)], [e.box.x0, e.e + (n * e.k) / 2, Math.max(1, n * e.k)]]));
          r.e += n * r.k;
          r.a += n * k;
          e.a += n * k;
          e.e += n * e.k;
        }
      for (const [way, list] of Object.entries(threads)) list.forEach((d, i) => d.length && ribbons.push({ d: d.join(''), paint: `a${i}`, op: faded(['ok']), edged: way === 'thick' }));
    }
  }

  return {
    w, h, x, top: TOP, by, stem, rows: left, labels, rects, ribbons, chips, pics, grids, stops,
    paths: Object.fromEntries(Object.entries(paths).map(([k, d]) => [k, d.join('')])),
    core: { x0: x.g0, x1: x.g1, y0: gy0, y1: foot, name, waist: [w0, w1], cross, of: rows.length },
    coordinator: coordinator ? { x0: x.g0, x1: x.g1, y0: TOP, y1: TOP + COORD } : null,
    nobody,
    reader,
    lateAt,
    u: { w: u.w, h: u.h, text: u.text, of: u.of },
    how,
  };
}

export type Under = Chosen & { row?: Row };

/** What is under a point: the partition of a square, else the innermost named object. */
export function under(p: CrowdPlan, px: number, py: number): Under | null {
  for (const g of p.grids) {
    const col = Math.floor((px - g.x) / g.w), line = Math.floor((py - g.y) / g.h);
    if (col < 0 || line < 0 || col >= g.per) continue;
    const row = g.rows[(line * g.per + col) * g.of];
    // A square of several partitions names none of them.
    if (row && g.of === 1) return { kind: 'partition', key: `${row.topic}/${row.partition}`, row };
  }
  for (let i = p.stops.length - 1; i >= 0; i--) {
    const s = p.stops[i];
    if (px >= s.x0 && px <= s.x1 && py >= s.y0 && py <= s.y1) return s.chosen;
  }
  return null;
}
