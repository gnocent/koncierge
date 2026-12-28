// The drawing of the Lag tab for a large consumer group: what is late at the finest level that holds (partition, topic or family, as the
// server reads them), the members or machines that read it, the values of the axis, and all that is up to date in one carpet. Pure: no
// Svelte, no DOM, no clock; the words and the measure of a text are given. Paints are those of `DrawDefs`. Heights in px.
import type { LagGridAll } from '../../../lib/api/groups.ts';
import type { Chosen } from '../../../lib/groupChoice.ts';
import { common, crowdLines, type CrowdLine } from '../../../lib/groupCrowd.ts';
import { AGE_STEPS, agePaint, area, link, timeAxis } from '../../../lib/groupDraw.ts';
import { axisValue, explains, type AxisCode, type AxisKey, type Side } from '../../../lib/groupLagChain.ts';
import { shareOfLag, type GroupModel, type Row } from '../../../lib/groupModel.ts';
import type { Picto } from '../../../lib/pictos.ts';

export interface CrowdWords {
  t: (key: any, values?: Record<string, string | number>) => string;
  tn: (key: any, n: number, values?: Record<string, string | number>) => string;
  span: (s: number) => string;
  per: (v: number | null) => string;
  count: (v: number | null) => string;
  kilo: (v: number | null) => string;
  part: (v: number | null, of: number | null) => string;
  hour: (s: number) => string;
}

export interface CrowdInput {
  model: GroupModel;
  served: LagGridAll;
  axis: AxisCode;
  w: number;
  h: number;
  chosen: Chosen | null;
  past: false | number;
  offsetMin: number | ((t: number) => number);
  /** When the lag of the group began, seconds. */
  began: number | null;
  words: CrowdWords;
  measure: (text: string, size: number, bold: boolean) => number;
  /** The page of a broker. */
  broker?: (id: number) => string;
}

export interface CPath { d: string; fill?: string; cls?: string; opacity?: number }
export interface CBox { x: number; y: number; w: number; h: number; rx: number; cls: 'box' | 'bad' | 'on' | 'nobody' | 'dash' | 'lit' }
export interface CText { x: number; y: number; s: string; size: number; cls: '' | 'm' | 'b' | 'b bad' | 'bad' | 'b ok'; anchor: 'start' | 'middle' | 'end' }
export interface CPic { name: Picto; x: number; y: number; size: number }
export interface CFault { x: number; y: number; w: number; h: number; icon: Picto; label: string; racks: string; share: string; load: string; read: number | null; produced: number | null; red: boolean; on: boolean }
/** What can be pointed at, in the order of the keyboard. */
export interface Hit { x0: number; y0: number; x1: number; y1: number; label: string; tip: string; choice: Chosen | null; href: string | null }

/** The period of a row: the plot it is drawn on, and its columns. `k`: the height of a message, absent on a strip. */
export interface Series { x0: number; x1: number; y0: number; y1: number; name: string; cells: (number | null)[]; ages: (number | null)[]; open?: boolean; base: number; k: number | null; /** Of the carpet: up to date, its columns say ages only. */ calm?: boolean }

export interface CrowdFrame {
  series: Series[];
  kind: LagGridAll['lines']['by'];
  /** The keys of the rows written, "" for those folded together. */
  rows: string[];
  side: Side;
  guilty: boolean;
  fault: boolean;
  under: CPath[];
  boxes: CBox[];
  paths: CPath[];
  faults: CFault[];
  pics: CPic[];
  texts: CText[];
  hits: Hit[];
  minH: number;
}

const TOP = 38;
const MIN_H = 480;
const ROW_MIN = 14.2;
const SEAT_MIN = 15;
const r1 = (n: number) => Math.round(n * 10) / 10;
const byName = new Intl.Collator(undefined, { numeric: true }).compare;
const add = (l: (number | null)[]) => l.reduce<number | null>((a, v) => (v === null ? a : (a ?? 0) + v), null);
const total = (l: Row[], of: (r: Row) => number | null) => add(l.map(of));
const rect = (x: number, y: number, w: number, h: number) => `M${r1(x)} ${r1(y)}h${r1(w)}v${r1(h)}h${r1(-w)}Z`;

/** Paints gathered: one path for each. */
function painter() {
  const by = new Map<string, string[]>();
  return {
    put(paint: string, d: string) {
      const l = by.get(paint);
      if (l) l.push(d);
      else by.set(paint, [d]);
    },
    paths: (opacity?: number): CPath[] => [...by].map(([fill, d]) => ({ fill, d: d.join(''), opacity })),
  };
}
/** The strip of ages of a day, one rectangle for each run of a paint. */
function strip(out: ReturnType<typeof painter>, ages: (number | null)[], x0: number, x1: number, y: number, h: number) {
  const n = ages.length;
  for (let i = 0, j = 0; i < n; i = j) {
    const paint = agePaint(ages[i]);
    while (j < n && agePaint(ages[j]) === paint) j++;
    out.put(paint, rect(x0 + (i * (x1 - x0)) / n, y, ((j - i) * (x1 - x0)) / n, h));
  }
}

interface Line { key: string; name: string; partitions: number; late: number; lag: number | null; produced: number | null; behind: number | null; open: boolean; cells: (number | null)[]; ages: (number | null)[]; rows: Row[]; rest: boolean; one: CrowdLine | null }

const lineOf = (l: CrowdLine): Line => ({ key: l.key, name: l.count > 1 ? `${l.name} … ${l.last}` : l.name, partitions: l.partitions, late: l.late, lag: l.lag, produced: l.produced, behind: l.behind, open: l.open, cells: l.cells, ages: l.behindCells, rows: l.rows, rest: l.count > 1, one: l.count > 1 ? null : l });

function folded(l: Line[], name: string): Line {
  const cols = Math.max(0, ...l.map((x) => x.cells.length));
  const columns = (of: (x: Line) => (number | null)[], f: (v: (number | null)[]) => number | null) => Array.from({ length: cols }, (_, i) => f(l.map((x) => of(x)[i] ?? null)));
  const max = (v: (number | null)[]) => v.reduce<number | null>((a, x) => (x === null ? a : a === null ? x : Math.max(a, x)), null);
  return { key: '', name, partitions: l.reduce((a, x) => a + x.partitions, 0), late: l.reduce((a, x) => a + x.late, 0), lag: add(l.map((x) => x.lag)), produced: add(l.map((x) => x.produced)), behind: max(l.map((x) => x.behind)), open: l.some((x) => x.open), cells: columns((x) => x.cells, add), ages: columns((x) => x.ages, max), rows: l.flatMap((x) => x.rows), rest: true, one: null };
}

interface Value { key: AxisKey; rows: Row[]; late: number; partitions: number; lag: number | null; read: number | null; produced: number | null; ages: (number | null)[] | null; racks: string[] }

function values(model: GroupModel, axis: AxisCode): Value[] {
  const by = new Map<AxisKey, Row[]>();
  for (const r of model.rows) {
    const k = axisValue(axis, r);
    const l = by.get(k);
    if (l) l.push(r);
    else by.set(k, [r]);
  }
  // The sums of a machine, a member and a topic are the server's at a past date, and they alone have their columns.
  const own = new Map<AxisKey, GroupModel['total']>(axis === 'host' ? model.machines.map((m) => [m.host, m]) : axis === 'member' ? model.members.map((m) => [m.id, m]) : axis === 'topic' ? model.topics.map((t) => [t.name, t]) : []);
  const broker = axis === 'broker' || axis === 'broker_rack';
  return [...by].map(([key, rows]): Value => {
    const s = own.get(key);
    return {
      key,
      rows,
      late: s ? s.late : rows.filter((r) => r.late).length,
      partitions: s ? s.partitions : rows.length,
      lag: s ? s.lag : total(rows, (r) => r.lag),
      read: s ? s.read : total(rows, (r) => r.read),
      produced: s ? s.produced : total(rows, (r) => r.produced),
      ages: s && s.behindCells.some((v) => v !== null) ? s.behindCells : null,
      racks: [...new Set(rows.map((r) => (broker ? r.rack : r.hostRack)).filter((v): v is string => v !== null))].sort(byName),
    };
  });
}

export function lagCrowd(input: CrowdInput): CrowdFrame {
  const { model, served, axis, w: W, chosen, words: say, measure } = input;
  const H = Math.max(MIN_H, input.h);
  const { t, tn } = say;
  const under: CPath[] = [], boxes: CBox[] = [], faults: CFault[] = [], pics: CPic[] = [], texts: CText[] = [], hits: Hit[] = [];
  const marks: CPath[] = [];
  const areas = painter(), strips = painter(), threads = painter();
  const lit: CBox[] = [];

  /** A text cut to the room it has; nothing without room. */
  function write(x: number, y: number, s: string, room: number, cls: CText['cls'] = '', size = 13, anchor: CText['anchor'] = 'start') {
    const bold = cls.startsWith('b');
    let out = s;
    if (measure(out, size, bold) > room) {
      let n = out.length - 1;
      while (n > 0 && measure(`${s.slice(0, n)}…`, size, bold) > room) n--;
      if (n < 1) return;
      out = `${s.slice(0, n)}…`;
    }
    texts.push({ x: r1(x), y: r1(y), s: out, size, cls, anchor });
  }
  const box = (x: number, y: number, w: number, h: number, cls: CBox['cls'], rx = 8) => boxes.push({ x: r1(x), y: r1(y), w: r1(Math.max(0, w)), h: r1(Math.max(0, h)), rx, cls });
  const pic = (name: Picto, x: number, y: number, size: number) => pics.push({ name, x: r1(x), y: r1(y), size });
  const hit = (x0: number, y0: number, x1: number, y1: number, label: string, said: string[], choice: Chosen | null, href: string | null = null) =>
    hits.push({ x0: r1(x0), y0: r1(y0), x1: r1(x1), y1: r1(y1), label, tip: said.filter(Boolean).join('\n'), choice, href });
  const on = (c: Chosen | null) => !!c && chosen?.kind === c.kind && chosen.key === c.key;

  const read = crowdLines(model, served);
  const client = axis !== 'broker' && axis !== 'broker_rack';
  const none = !model.members.length;
  const nLate = read.rows.reduce((a, l) => a + l.late, 0);
  const calm = Math.max(0, read.rows.reduce((a, l) => a + l.partitions, 0) - nLate);
  const guilty = explains(model, axis);
  const all = values(model, axis).sort((a, b) => (b.lag ?? -1) - (a.lag ?? -1) || (b.produced ?? 0) - (a.produced ?? 0));
  const hot = all.filter((v) => v.late > 0);
  const rest = all.filter((v) => !v.late).sort((a, b) => byName(String(a.key), String(b.key)));
  const lag = model.total.lag, produced = model.total.produced;
  const labels = new Map(model.members.map((m) => [m.id, m.label]));
  // The common beginning of the names goes, but its last word: « sink-4 », not « 4 ».
  const members = common(model.members.map((m) => m.label)).replace(/[^.\-_]+[.\-_]$/, '');
  const nameOf = (v: Value): string => {
    const k = v.key;
    if (axis === 'member') return k === null ? t('glag.nobody') : (labels.get(k as string)?.slice(members.length) ?? String(k));
    if (axis === 'broker') return k === null ? t('glag.noLeader') : t('glag.broker', { id: k });
    if (axis === 'broker_rack') return k === null ? t('glag.noRack') : t('glag.rack', { rack: k });
    if (axis === 'client_rack') return k === null ? t('glag.noRack') : String(k);
    return k === null || k === '' ? '–' : String(k);
  };
  const icon: Picto = !client ? 'broker' : axis === 'member' ? 'people' : axis === 'topic' ? 'messages' : 'host';
  const stem = axis === 'host' ? common(all.map((v) => String(v.key))) : '';
  const short = (v: Value) => (stem ? `.${String(v.key).slice(stem.length)}` : nameOf(v));
  const rackOf = (v: Value) => (v.racks.length > 1 ? tn('glag.nRacks', v.racks.length) : v.racks.length ? t('glag.rack', { rack: v.racks[0] }) : t('glag.noRack'));
  const choiceOf = (v: Value): Chosen | null => (v.key === null || v.key === '' ? null : axis === 'host' || axis === 'member' || axis === 'topic' ? { kind: axis, key: String(v.key) } : null);
  const age = (l: { behind: number | null; open: boolean }) => (l.behind === null ? '–' : l.open ? t('glag.top.over', { d: say.span(l.behind) }) : say.span(l.behind));

  // ── the rows: what is late (else everything), the most to read first
  const narrow = W < 1100;
  const wide = Math.max(0, W - 1131);
  const tall = Math.min(1.5, H / 568);
  const room = H - 8 - 14 - TOP;
  const said = read.rows.filter((l) => !nLate || l.late).map(lineOf).sort((a, b) => Number(a.rest) - Number(b.rest) || (b.lag ?? -1) - (a.lag ?? -1) || (b.produced ?? 0) - (a.produced ?? 0));
  const M = !none && client && axis !== 'member' ? 137 : 0;
  const GAP = (narrow ? 40 : 62) + 0.07 * wide;
  const HW = (narrow ? 224 : 243) + 0.02 * wide;
  const chipW = Math.max(0, ...rest.map((v) => measure(short(v), 13, true)));
  const rates = Math.max(0, ...rest.map((v) => measure(t('glag.crowd.reads', { v: say.per(v.read) }), 12, false)));
  const across = (w: number) => Math.max(1, Math.floor(((M ? M + GAP : 0) + HW + 5) / (w + 5)));
  const bare = !client ? false : Math.ceil(rest.length / across(chipW + rates + 44)) * 24 > 0.36 * room;
  const perLine = across(bare ? chipW + 14 : chipW + rates + 44);
  const wish = !calm || !nLate ? 0 : Math.max(54, Math.min((client ? Math.ceil(rest.length / perLine) : 0) * 24 + 6, 0.36 * room));
  const most = Math.max(1, Math.floor((room - (wish ? wish + 14 : 0)) / (nLate ? ROW_MIN : 17)));
  const cut = said.length > most ? said.splice(most - 1) : [];
  if (cut.length) said.push(folded(cut, tn('glag.crowd.others', cut.length)));
  const part = read.by === 'partition';
  const big = part && model.topics.length === 1 && said.length <= 5 && nLate > 0 && !none;
  const rh = said.length ? Math.max(0, Math.min((big ? 86 : 38) * tall, (room - (wish ? wish + 14 : 0)) / said.length)) : 0;
  const rowsH = rh * said.length;
  const calm0 = TOP + rowsH + 14;
  const calmH = wish ? Math.max(0, Math.min(Math.max(wish, 90 * tall), TOP + room - calm0)) : 0;

  // ── the columns, from the texts; the hours take the rest
  const nameW = part && model.topics.length === 1 ? 0 : Math.min((narrow ? 150 : 190) + 0.1 * wide, Math.max(56, ...said.map((l) => measure(l.name, 13, true))) + 10);
  const countSaid = (l: Line) => (nLate ? t('glag.axis.of', { late: say.count(l.late), n: say.count(l.partitions) }) : say.count(l.partitions));
  const countW = part ? 0 : Math.max(nLate ? 58 : 66, ...said.map((l) => measure(countSaid(l), 13, true))) + 10;
  const ageW = nLate ? Math.max(56, ...said.map((l) => measure(age(l), 13, true) + 12)) : 56;
  const spec: [string, number | null][] = big
    ? [['l', 128], ['', narrow ? 26 : 34], ['p', 56], ['g', (narrow ? 92 : 96) + 0.02 * wide], ['a', null], ['', GAP], ...(M ? ([['m', M], ['', GAP]] as [string, number][]) : []), ['h', HW]]
    : [
        ...(none ? ([['l', 128], ['', 26]] as [string, number][]) : []),
        ['n', nameW], ['p', part ? Math.max(34, ...said.map((l) => measure(`p${l.key}`, 13, true))) + 8 : 0], ['c', countW], ['b', part ? (narrow ? 60 : 70) : 0], ['g', ageW], ['', 14], ['a', null], ['', GAP],
        ...(M ? ([['m', M], ['', GAP]] as [string, number][]) : client || none ? [] : ([['', (narrow ? 128 : 134) + GAP]] as [string, number][])),
        ['h', HW],
      ];
  const X: Record<string, number> = {};
  const flex = Math.max(40, W - 28 - spec.reduce((a, [, w]) => a + (w ?? 0), 0));
  let cursor = 14;
  for (const [id, w] of spec) {
    X[`${id}0`] = cursor;
    cursor += w ?? flex;
    X[`${id}1`] = cursor;
  }

  // ── each row: its name, how much of it is late, since when, and its period. Height is a number of messages on one scale, colour an age.
  const max = Math.max(1, ...said.flatMap((l) => l.cells.map((v) => v ?? 0)));
  const k = Math.min(rh * 0.95, 44 * tall) / max;
  const lines: string[] = [], rules: string[] = [], series: Series[] = [];
  const places = said.map((l, i) => {
    const y = TOP + i * rh;
    const base = big ? y + rh - 14 : y + rh - Math.max(3, rh * 0.2);
    const c = y + rh / 2;
    const ty = big ? c : base;
    const only = l.rows.length === 1 ? l.rows[0] : l.rows.find((r) => String(r.partition) === l.key);
    const choice: Chosen | null = !l.one || !l.key ? null : part ? (l.rows[0] ? { kind: 'partition', key: `${l.rows[0].topic}/${l.rows[0].partition}` } : null) : read.by === 'topic' ? { kind: 'topic', key: l.key } : { kind: 'family', key: l.key };
    const label = part ? `p${l.key}` : l.rest ? l.name : `${read.stem}${l.name}`;
    const tip = [label, t('glag.axis.of', { late: say.count(l.late), n: say.count(l.partitions) }), l.lag === null ? t('glag.detail.unread') : `${say.count(l.lag)} ${tn('glag.top.messages', l.lag)}`, l.late ? age(l) : t('glag.state.ok')];
    if (on(choice)) lit.push({ x: 8, y: r1(y), w: r1(X.a1 - 4), h: r1(rh), rx: 5, cls: 'lit' });
    if (big && only) {
      const th = Math.max(2, Math.min(18, rh * 0.22));
      under.push({ d: link(X.l1, c - th / 2, X.p0 - 8, c - th / 2, th, th), fill: 'url(#gd-late)', opacity: 0.8 });
      box(X.l0, c - 24, X.l1 - X.l0, 48, 'box', 9);
      pic('broker', X.l0 + 10, c - 12, 24);
      write(X.l0 + 43, c - 4, only.leader === null ? t('glag.noLeader') : t('glag.broker', { id: only.leader }), X.l1 - X.l0 - 48, 'b', 14);
      write(X.l0 + 43, c + 14, only.rack === null ? t('glag.noRack') : t('glag.rack', { rack: only.rack }), X.l1 - X.l0 - 48, 'm');
      write(X.p0, c + 6, `p${l.key}`, X.p1 - X.p0, 'b', 17);
      write(X.g0, c - 1, age(l), X.g1 - X.g0 - 4, 'b bad', 17);
      write(X.g0, c + 18, `${say.kilo(l.lag)} ${tn('glag.top.unread', l.lag ?? 2)}`, X.g1 - X.g0 - 4, 'm');
    } else {
      write(X.n0, ty + 0.5, l.name, part && l.rest ? X.g0 - X.n0 - 6 : X.n1 - X.n0 - 6, l.rest ? 'm' : 'b');
      if (part && !l.rest) {
        write(X.p0, ty + 0.5, `p${l.key}`, X.p1 - X.p0 - 4, 'b');
        if (only) write(X.b0, ty + 0.5, only.leader === null ? '–' : t('glag.broker', { id: only.leader }), X.b1 - X.b0 - 4, 'm');
      }
      if (!part) write(X.c1 - 6, ty + 0.5, countSaid(l), X.c1 - X.c0 - 8, nLate ? 'b bad' : 'm', 13, 'end');
      write(X.g1, ty + 0.5, nLate ? age(l) : t('glag.state.ok'), X.g1 - X.g0 - 2, nLate ? 'b bad' : 'b ok', 13, 'end');
    }
    if (nLate) {
      for (const s of area(l.cells, { x0: X.a0, x1: X.a1, base, k })) {
        areas.put('url(#gd-unread)', s.fill);
        lines.push(s.line);
      }
      strip(strips, l.ages, X.a0, X.a1, base - 1.5, 3);
      rules.push(`M${r1(X.a0)} ${r1(base + 1.5)}H${r1(X.a1)}`);
    } else {
      const h = Math.min(12 * tall, rh * 0.68);
      strip(strips, l.ages, X.a0, X.a1, c - h / 2, h);
    }
    hit(8, y, X.a1, y + rh, label, tip, choice);
    series.push({ x0: r1(X.a0), x1: r1(X.a1), y0: r1(y), y1: r1(y + rh), name: label, cells: l.cells, ages: l.ages, open: l.open, base: r1(base), k: nLate ? k : null });
    const of = nLate ? l.rows.filter((r) => r.late) : l.rows;
    return { c, of };
  });

  // ── who reads them and the values of the axis
  const produce = (l: Row[]) => total(l, (r) => r.produced) ?? 0;
  let thick = Math.min(((big ? 0.3 : 0.62) * rh) / Math.max(1e-9, ...places.map((p) => produce(p.of))), ((nLate ? 0.34 : 0.62) * rowsH) / Math.max(1e-9, produce(places.flatMap((p) => p.of))));
  if (!Number.isFinite(thick)) thick = 0;
  const thin = (v: number) => Math.max(0.9, v);
  type Seat = { v: Value | null; of: number; y: number; h: number; c: number; has: (r: Row) => boolean; rows: Row[] };
  const idle = none ? 0 : model.members.filter((m) => !m.partitions).length;
  const floor = TOP + room - (idle ? 44 : 0);
  const late1 = TOP + rowsH;
  const bottom = nLate && client && wish ? late1 - 1 : floor;
  let shown: (Value | null)[] = nLate ? hot : all;
  const seatsMost = Math.max(1, Math.floor((bottom - TOP - 1 + 3) / (SEAT_MIN + 3)));
  const hidden = shown.length > seatsMost ? shown.length - (seatsMost - 1) : 0;
  if (hidden) shown = [...shown.slice(0, seatsMost - 1), null];
  const stack = (n: number, y0: number, y1: number, hMax: number, gap: number) => {
    const g = n > 1 ? Math.min(gap, (y1 - y0) / (4 * (n - 1))) : 0;
    const h = Math.max(0, Math.min(hMax, (y1 - y0 - g * (n - 1)) / Math.max(1, n)));
    const step = n > 1 ? Math.min((y1 - y0 - h) / (n - 1), h + 26) : 0;
    const from = (y0 + y1 - (h + step * (n - 1))) / 2;
    return Array.from({ length: n }, (_, i) => ({ y: from + i * step, h, c: from + i * step + h / 2 }));
  };
  const places2 = shown.length === 1 && rowsH > 80 ? [{ y: TOP + 2, h: rowsH - 4, c: TOP + rowsH / 2 }] : stack(shown.length, TOP + 1, bottom, 74 * tall, shown.length > 8 ? 5 : 9);
  const everyRow = places.flatMap((p) => p.of);
  const seats: Seat[] = shown.map((v, i) => {
    const keys = v ? new Set([v.key]) : new Set(hot.slice(seatsMost - 1).map((x) => x.key));
    const has = (r: Row) => keys.has(axisValue(axis, r));
    const rows = everyRow.filter(has);
    thick = Math.min(thick, (0.86 * places2[i].h) / Math.max(1e-9, produce(rows)));
    return { v, of: i, ...places2[i], has, rows };
  });

  /** Threads from the rows to boxes standing one over the other; each keeps its place in the box, in the order of the rows. */
  function weave(to: { c: number; has: (r: Row) => boolean; rows: Row[] }[], x: number) {
    if (none && !to.length) return;
    const at = to.map((b) => b.c - (produce(b.rows) * thick) / 2);
    for (const p of places) {
      let y = p.c - (produce(p.of) * thick) / 2;
      to.forEach((b, i) => {
        const of = p.of.filter(b.has);
        if (!of.length) return;
        const v = produce(of) * thick;
        threads.put(of.some((r) => r.late) ? 'url(#gd-late)' : 'url(#gd-ok)', link(X.a1 + 4, y, x, at[i], thin(v), thin(v)));
        y += v;
        at[i] += v;
      });
    }
  }

  if (M && seats.length) {
    const reading = new Set(everyRow.map((r) => r.member));
    const litM = model.members.filter((m) => reading.has(m.id));
    const alone = litM.length > 0 && litM.length * 24 <= rowsH;
    const seatOf = (id: string) => seats.findIndex((s) => s.rows.some((r) => r.member === id));
    const mids = alone
      ? [...litM].sort((a, b) => seatOf(a.id) - seatOf(b.id)).map((m) => ({ name: m.label.slice(members.length), ids: new Set([m.id]), id: m.id as string | null, read: m.read, produced: m.produced, late: m.late > 0 }))
      : seats.map((s) => {
          const l = litM.filter((m) => s.rows.some((r) => r.member === m.id));
          return { name: tn('glag.crowd.members', l.length), ids: new Set(l.map((m) => m.id)), id: null, read: null, produced: null, late: false };
        });
    const mplaces = alone ? stack(mids.length, TOP + 1, Math.max(TOP + 1, late1 - 1), 58 * tall, 6) : seats.map((s) => ({ y: s.c - Math.min(34, s.h) / 2, h: Math.min(34, s.h), c: s.c }));
    const mboxes = mids.map((m, i) => {
      const has = (r: Row) => r.member !== null && m.ids.has(r.member);
      return { m, ...mplaces[i], has, rows: everyRow.filter(has) };
    });
    for (const b of mboxes) thick = Math.min(thick, (0.8 * b.h) / Math.max(1e-9, produce(b.rows)));
    weave(mboxes, X.m0);
    const at = seats.map((s) => s.c - (produce(s.rows) * thick) / 2);
    for (const b of mboxes) {
      const i = seats.findIndex((s) => b.rows.some(s.has));
      if (i < 0) continue;
      const v = produce(b.rows) * thick;
      threads.put(b.rows.some((r) => r.late) ? 'url(#gd-late)' : 'url(#gd-ok)', link(X.m1, b.c - thin(v) / 2, X.h0, at[i], thin(v), thin(v)));
      at[i] += v;
      const red = b.m.late && guilty;
      const two = b.h >= 40;
      const choice: Chosen | null = b.m.id === null ? null : { kind: 'member', key: b.m.id };
      box(X.m0, b.y, X.m1 - X.m0, b.h, on(choice) ? 'on' : red ? 'bad' : 'box');
      if (b.h >= 13) {
        pic('people', X.m0 + 9, b.c - (two ? 11 : Math.min(7.5, b.h / 2)), two ? 22 : Math.min(15, b.h));
        const tx = X.m0 + (two ? 38 : 30);
        write(tx, b.c + (two ? -3 : 4.5), b.m.name, X.m1 - tx - 4, 'b', two ? 14 : 13);
        const speed = b.m.late ? t('glag.crowd.readsOf', { read: say.per(b.m.read), produced: say.per(b.m.produced) }) : t('glag.crowd.reads', { v: say.per(b.m.read) });
        if (two && b.m.id !== null) write(tx, b.c + 14, speed, X.m1 - tx - 4, b.m.late ? 'bad' : 'm', 12);
      }
      if (choice) hit(X.m0, b.y, X.m1, b.y + b.h, b.m.name, [b.m.name, t('glag.value.reads', { read: say.per(b.m.read), produced: say.per(b.m.produced) })], choice);
    }
  } else if (seats.length) weave(seats, X.h0);

  const hw = X.h1 - X.h0;
  let fault = false;
  for (const s of seats) {
    const v = s.v;
    if (!v) {
      box(X.h0, s.y, hw, s.h, 'dash');
      write(X.h0 + 10, s.c + 4.5, tn('glag.crowd.others', hidden), hw - 20, 'm');
      continue;
    }
    const red = v.late > 0 && guilty;
    const share = say.part(shareOfLag(v, model.total), 1), load = say.part(v.produced, produced);
    const choice = choiceOf(v);
    const name = nameOf(v);
    const racks = v.racks.length > 1 ? t('glag.racks', { list: v.racks.join(', ') }) : rackOf(v);
    const href = axis === 'broker' && typeof v.key === 'number' && v.key >= 0 && input.broker ? input.broker(v.key) : null;
    hit(X.h0, s.y, X.h1, s.y + s.h, name, [name, racks, v.late ? t('glag.value.late', { p: share }) : '', t('glag.value.load', { p: load })], choice, href);
    if (v.late && s.h > 118) {
      fault = true;
      faults.push({ x: r1(X.h0), y: r1(s.y), w: r1(hw), h: r1(s.h), icon, label: name, racks, share, load, read: v.read, produced: v.produced, red, on: on(choice) });
      continue;
    }
    box(X.h0, s.y, hw, s.h, on(choice) ? 'on' : red ? 'bad' : 'box');
    const two = s.h >= 40;
    const lx = X.h0 + (two ? 40 : 30);
    const right = v.late ? t('glag.value.late', { p: share }) : t('glag.value.load', { p: load });
    const rw = Math.min(hw * 0.55, measure(right, 13, true) + 6);
    if (s.h >= 13) {
      pic(icon, X.h0 + 9, s.c - (two ? 11 : Math.min(6.5, s.h / 2)), two ? 22 : Math.min(13, s.h));
      write(lx, s.c + (two ? -3 : 4.5), name, X.h1 - 14 - rw - lx, 'b', two ? 14 : 13);
      write(X.h1 - 10, s.c + (two ? -3 : 4.5), right, rw, v.late ? (red ? 'b bad' : 'b') : 'm', 13, 'end');
      if (two) {
        const low = v.late ? t('glag.value.load', { p: load }) : '';
        const low2 = low ? Math.min(hw * 0.5, measure(low, 12, false) + 4) : 0;
        write(lx, s.c + 14, racks, X.h1 - 16 - low2 - lx, 'm', 12);
        if (low) write(X.h1 - 10, s.c + 14, low, low2, 'm', 12, 'end');
      }
    }
  }
  if (idle) {
    const y = TOP + room - 34;
    box(X.h0, y, hw, 34, 'dash');
    pic('people', X.h0 + 10, y + 9.5, 15);
    write(X.h0 + 32, y + 21.5, tn('glag.crowd.idle', idle), hw - 40);
  }

  // ── what is up to date: one carpet, the values by name
  if (calmH) {
    const by = rest.length ? rest : hot.filter((v) => v.partitions > v.late);
    const h = Math.max(0, calmH - 2);
    const step = h / Math.max(1, by.length);
    const c = calm0 + calmH / 2;
    // A value without its columns: up to date where the whole group was, or everywhere when nothing reads it (nothing was
    // produced for these partitions); hatched elsewhere, where they are not measured apart.
    const whole = model.total.behindCells.map((v) => (none || (v !== null && v < AGE_STEPS[0]) ? 0 : null));
    if (by.some((v) => v.late || !v.ages) && whole.includes(null)) hit(X.a0, calm0, X.a1, calm0 + h, tn('glag.crowd.calm', calm, { count: say.count(calm) }), [t('glag.crowd.unmeasured')], null);
    by.forEach((v, i) => {
      const y = calm0 + i * step, sh = Math.max(Math.min(1.2, step), step - (step > 4 ? 1.6 : 0.4));
      const ages = !v.late && v.ages ? v.ages : whole;
      strip(strips, ages, X.a0, X.a1, y, sh);
      series.push({ x0: r1(X.a0), x1: r1(X.a1), y0: r1(y), y1: r1(y + step), name: tn('glag.crowd.calm', calm, { count: say.count(calm) }), cells: ages, ages, base: 0, k: null, calm: true });
    });
    const x = big || none ? X.l0 : X.n0;
    const nameRoom = Math.max(40, X.a0 - x - 8);
    write(x, c - (rest.length ? 3 : -4.5), tn('glag.crowd.calm', calm, { count: say.count(calm) }), nameRoom, 'b ok');
    if (rest.length) write(x, c + 14, tn(`glag.crowd.other.${axis}`, rest.length, { count: say.count(rest.length) }), nameRoom, 'm');
    if (client && rest.length) {
      const gx = M ? X.m0 : X.h0;
      const gw = X.h1 - gx;
      const fit = Math.max(1, Math.floor((calmH + 4) / 22)) * perLine;
      const list = rest.length > fit ? rest.slice(0, fit - 1) : rest;
      const rowsN = Math.ceil(Math.min(rest.length, fit) / perLine);
      const ch = Math.min(26, (calmH - 4 * (rowsN - 1)) / rowsN);
      const cw = (gw - 5 * (perLine - 1)) / perLine;
      const gy = c - (rowsN * ch + 4 * (rowsN - 1)) / 2;
      under.push({ d: link(X.a1 + 4, calm0, gx - 5, gy, h, rowsN * ch + 4 * (rowsN - 1)), fill: 'url(#gd-ok)', opacity: 0.4 });
      const cell = (i: number) => [gx + (i % perLine) * (cw + 5), gy + Math.floor(i / perLine) * (ch + 4)];
      list.forEach((v, i) => {
        const [cx, cy] = cell(i);
        const choice = choiceOf(v);
        box(cx, cy, cw, ch, on(choice) ? 'on' : 'box', 6);
        if (bare) write(cx + cw / 2, cy + ch / 2 + 4.5, short(v), cw - 6, '', 13, 'middle');
        else {
          const speed = t('glag.crowd.reads', { v: say.per(v.read) });
          const sw = Math.min(cw * 0.5, measure(speed, 12, false) + 4);
          pic(icon, cx + 7, cy + ch / 2 - 6.5, 13);
          write(cx + 25, cy + ch / 2 + 4.5, short(v), cw - 36 - sw, 'b');
          write(cx + cw - 7, cy + ch / 2 + 4.5, speed, sw, 'm', 12, 'end');
        }
        hit(cx, cy, cx + cw, cy + ch, nameOf(v), [nameOf(v), rackOf(v), t('glag.crowd.reads', { v: say.per(v.read) })], choice);
      });
      if (rest.length > fit) {
        const [cx, cy] = cell(fit - 1);
        write(cx + 4, cy + ch / 2 + 4.5, tn('glag.crowd.others', rest.length - list.length), cw - 6, 'b');
      }
    } else if (!client) {
      seats.forEach((s, i) => under.push({ d: link(X.a1 + 4, calm0 + (i * h) / seats.length, X.h0, s.c - s.h * 0.31, h / seats.length, Math.max(2, s.h * 0.62)), fill: 'url(#gd-ok)', opacity: 0.3 }));
    }
  }

  if (none && said.length) {
    const y0 = TOP + 2, y1 = TOP + Math.max(rowsH, 140) - 2, c = (y0 + y1) / 2, m = (X.l0 + X.l1) / 2;
    marks.push({ d: places.map((p) => `M${r1(X.l1)} ${r1(p.c)}H${r1(X.n0 - 6)}`).join(''), cls: 'stub' });
    box(X.l0, y0, X.l1 - X.l0, y1 - y0, 'nobody', 10);
    const last = model.rows.reduce<number | null>((a, r) => (r.lastAdvance === null ? a : Math.max(a ?? 0, r.lastAdvance)), null);
    pic('people', m - 17, c - 52, 34);
    write(m, c + 6, t('glag.empty.title'), 120, 'b bad', 14, 'middle');
    write(m, c + 26, t('glag.empty.last'), 120, 'm', 13, 'middle');
    write(m, c + 45, last === null ? '–' : t('glag.detail.ago', { d: say.span(Math.max(0, model.now - last)) }), 120, 'b', 13, 'middle');
  }

  // ── the heads, when it began, and the hours
  const lastY = calmH ? calm0 + calmH : TOP + rowsH;
  const hy = lastY + 13;
  const axisX = timeAxis({ from: model.win.from, now: model.now, past: input.past, x0: X.a0, x1: X.a1, offsetMin: input.offsetMin });
  const hoursN = Math.round((model.win.cols * model.win.step) / 3600);
  const over = hoursN > 48 ? t('glag.over.days', { n: Math.round(hoursN / 24) }) : t('glag.over.hours', { n: hoursN });
  let lagHead = t(narrow ? 'glag.head.lagShort' : 'glag.head.lag', { over });
  if (measure(lagHead, 13, false) > X.a1 - X.a0) lagHead = t('glag.head.lagShort', { over: '' }).trim();
  let taken = X.a0 + Math.min(X.a1 - X.a0, measure(lagHead, 13, false));
  const headRight = M ? X.m0 : X.h0;
  if (big) {
    write(X.l0, 24, t('glag.head.serves'), X.p0 - X.l0 - 6, 'm');
    write(X.p0, 24, t('glag.head.partition'), X.a0 - X.p0 - 4, 'm');
  } else {
    const what = t(`glag.crowd.${read.by}`);
    const headEnd = part ? X.p0 : X.c0 + 4;
    write(X.n0, 24, read.stem ? `${what} ${read.stem}` : what, (model.topics.length === 1 && part ? X.b0 : headEnd) - X.n0 - 4, 'm');
    if (!part) write(X.c1 - 6, 24, nLate ? t('glag.crowd.late') : t('glag.head.partitions'), X.c1 - headEnd + 2, 'm', 12, 'end');
  }
  write(X.a0, 24, lagHead, X.a1 - X.a0, 'm');
  if (M) write(X.m0, 24, t('glag.head.readers'), M, 'm');
  write(X.h0, 24, client ? t(`group.axes.${axis}`) : t('glag.head.axisServes', { axis: t(`group.axes.${axis}`) }), hw, 'b');
  if (input.began !== null && nLate && input.began > model.win.from) {
    const x = axisX.x(input.began);
    marks.push({ d: `M${x} 28V${r1(lastY)}`, cls: 'mark' }, { d: `M${x} ${r1(lastY)}V${r1(hy - 7)}`, cls: 'mark faint' });
    const s = t('glag.mark.began', { time: say.hour(input.began) });
    const sw = measure(s, 13, true);
    if (x - 7 - sw > taken + 8) write(x - 7, 24, s, sw + 1, 'b', 13, 'end');
    else if (x + 7 > taken + 8 && x + 7 + sw < headRight - 6) write(x + 7, 24, s, sw + 1, 'b');
  }
  const nowSaid = axisX.past ?? t('glag.detail.now');
  const nowW = measure(nowSaid, 12, true);
  write(X.a1, hy + 4, nowSaid, X.a1 - X.a0, 'b', 12, 'end');
  let free = X.a0;
  const ticks: string[] = [];
  for (const m of axisX.hours) {
    const mw = measure(m.label, 12, false);
    if (m.x - mw / 2 < free || m.x + mw / 2 > X.a1 - nowW - 8) continue;
    free = m.x + mw / 2 + 8;
    ticks.push(`M${m.x} ${r1(hy - 11)}v4`);
    write(m.x, hy + 4, m.label, mw + 1, 'm', 12, 'middle');
  }

  const paths: CPath[] = [
    ...areas.paths(),
    ...(lines.length ? [{ d: lines.join(''), cls: 'ridge' }] : []),
    ...strips.paths(),
    ...(rules.length ? [{ d: rules.join(''), cls: 'rule' }] : []),
    ...(ticks.length ? [{ d: ticks.join(''), cls: 'rule' }] : []),
    ...marks,
  ];
  return { series, kind: read.by, rows: said.map((l) => l.key), side: client ? 'client' : 'broker', guilty, fault, under: [...under, ...threads.paths(0.85)], boxes: [...lit, ...boxes], paths, faults, pics, texts, hits, minH: MIN_H };
}

/** The object under a point: the last drawn of those that hold it. */
export function crowdAt(f: CrowdFrame, x: number, y: number): number {
  for (let i = f.hits.length - 1; i >= 0; i--) {
    const h = f.hits[i];
    if (x >= h.x0 && x <= h.x1 && y >= h.y0 && y <= h.y1) return i;
  }
  return -1;
}
