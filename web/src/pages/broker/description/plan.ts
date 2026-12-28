// The geometry of the drawing of the Description tab of a broker, in px: what comes in on the left, the broker with its rack, what it
// carries and its disks in the middle, what goes out on the right; every ribbon at one scale of bytes a second. Pure: no Svelte, no
// DOM, no word and no colour. The legend is that of the card: nothing of it is in here.
import type { BrokerFlow, FlowDisk, FlowGroup, FlowRack, FlowRow } from '../../../lib/api/brokerFlow';
import { link } from '../../../lib/groupDraw.ts';
import type { Lu } from './address';

export interface Box { x0: number; x1: number; y0: number; y1: number }
export interface Chip { id: number; leads: boolean; hot: boolean; x: number; y: number; w: number; h: number }
export interface Carried {
  row: FlowRow;
  box: Box;
  /** The partitions one by one; empty when they are too many: the screen then counts, or draws `squares`. */
  chips: Chip[];
}
export interface Line extends Carried {
  /** The bar of its size; `w` is null when the size is not read. */
  place: { x0: number; x1: number; w: number | null };
  /** Families: the bars of the partitions led and copied. */
  bars: { x: number; lead: number; copy: number } | null;
}
export interface Zone { rack: FlowRack; box: Box }
export interface GroupBox { group: FlowGroup; box: Box }
export interface Ribbon {
  kind: 'written' | 'read' | 'late' | 'copied';
  /** The row it starts or ends on; null: the folded lines. */
  row: string | null;
  /** Its consumer group, or its rack. */
  to: string | null;
  d: string;
  w: number;
  /** What comes into the broker, or goes out of it. */
  side: 'in' | 'out';
  /** Null when not measured: `unknown` is then true and it is as thin as can be. */
  bytes: number | null;
  unknown: boolean;
  /** It carries what is chosen: drawn after the others. */
  on: boolean;
}
export interface DiskLine { disk: FlowDisk; y: number; x0: number; w: number; ratio: number | null }
export interface DescriptionPlan {
  /** The width drawn: that received, 900 at least. */
  w: number;
  /** The height the drawing needs: the one received, or more when the least lines do not hold in it. */
  minH: number;
  narrow: boolean;
  /** The columns: what comes in, the broker, what goes out. */
  x: { i0: number; i1: number; b0: number; b1: number; o0: number; o1: number };
  top: number;
  foot: number;
  /** px of a byte a second. */
  scale: number;
  body: Box;
  band: Box;
  /** The room of what it carries: all of it is one empty box for a broker that holds nothing. */
  room: Box;
  first: (Carried & { squares: { x: number; y: number; s: number; lead: boolean }[] }) | null;
  others: { box: Box; head: number; lines: Line[]; folded: Box | null } | null;
  /** The columns of the lines: partitions, size (right), written (right). */
  cols: { name: number; parts: number; size: number; rate: number };
  disk: { box: Box; lines: DiskLine[]; more: number };
  producers: Box;
  got: Zone[];
  sent: Zone[];
  groups: GroupBox[];
  /** The consumer groups that do not hold, counted with those the server folded. */
  more: { box: Box; count: number; late: number; bytes: number | null; partial: boolean } | null;
  /** A stopped consumer group: its ribbon cut, at `y` from `x0` to `x1`. */
  cuts: { name: string; x0: number; x1: number; y: number }[];
  /** In the order to draw them: the calmest first, the chosen ones last. */
  ribbons: Ribbon[];
}

const TOP = 36;
const NARROWEST = 900;
const BAND = 40;
const FIRST_LEAST = 92;
const HEAD = 24;
const LINE_LEAST = 22;
const GROUP_LEAST = 24;
const GROUP_GAP = 4;
const ZONE_LEAST = 46;
const ZONE_GAP = 8;
/** Over the racks copied: their words. */
const LABEL = 28;
/** Lines of disks: six at most, fewer when the height is short, never under three. */
const DISKS = 6;
const DISKS_LEAST = 3;
const THINNEST = 1.6;

const sum = <T>(l: T[], of: (v: T) => number | undefined) => l.reduce((a, v) => a + (of(v) ?? 0), 0);
const box = (x0: number, y0: number, x1: number, y1: number): Box => ({ x0, y0, x1, y1 });
const middle = (b: Box) => (b.y0 + b.y1) / 2;

function columns(w: number): DescriptionPlan['x'] {
  const narrow = w < 1131, spare = Math.max(0, w - 1131);
  const i = (narrow ? 128 : 152) + 0.05 * spare, a = (narrow ? 34 : 58) + 0.22 * spare;
  const o = (narrow ? 232 : 256) + 0.1 * spare, b = (narrow ? 44 : 74) + 0.28 * spare;
  return { i0: 14, i1: 14 + i, b0: 14 + i + a, b1: w - 14 - o - b, o0: w - 14 - o, o1: w - 14 };
}

function disksOf(disks: FlowDisk[], most: number): { shown: FlowDisk[]; more: number } {
  if (disks.length <= most) return { shown: disks, more: 0 };
  const taken = (d: FlowDisk) => (d.offline ? 2 : d.total && d.used !== undefined ? d.used / d.total : -1);
  return { shown: [...disks].sort((a, b) => taken(b) - taken(a)).slice(0, most - 1), more: disks.length - most + 1 };
}

/** The partitions of the first line, one by one; the one written far more than the others takes the room they leave. */
function firstChips(row: FlowRow, x0: number, w: number, y: number, h: number, narrow: boolean, tall: number): Chip[] {
  const parts = row.parts ?? [];
  if (!parts.length) return [];
  const gap = 3, room = w - gap * (parts.length - 1);
  const hot = parts.some((p) => p.leads && p.id === row.hot?.partition);
  const small = Math.min(hot ? (narrow ? 17 : 19) : 44, room / parts.length);
  const ch = Math.min(h, 34 * tall);
  let x = x0;
  return parts.map((p) => {
    const isHot = p.leads && p.id === row.hot?.partition;
    const cw = isHot ? Math.max(small, Math.min(room - small * (parts.length - 1), 160)) : small;
    const chip = { id: p.id, leads: p.leads, hot: isHot, x, y: y + (h - ch) / 2, w: cw, h: ch };
    x += cw + gap;
    return chip;
  });
}

/** Too many partitions to number: a square each, on as many lines as keep them visible. */
function squaresOf(row: FlowRow, x0: number, w: number, y: number, h: number) {
  const n = row.leads + row.copies, g = 3;
  const sideOf = (lines: number) => Math.min(18, (h + g) / lines - g, (w + g) / Math.ceil(n / lines) - g);
  let lines = n > 30 && h >= 28 ? 2 : 1;
  while (sideOf(lines) < 4 && (h + g) / (lines + 1) - g >= 4) lines++;
  const s = sideOf(lines);
  // Under 3 px nothing can be told apart: the screen says the two counts only.
  if (!n || s < 3) return [];
  const per = Math.ceil(n / lines), from = y + (h - lines * (s + g) + g) / 2;
  return Array.from({ length: n }, (_, i) => ({ x: x0 + (i % per) * (s + g), y: from + Math.floor(i / per) * (s + g), s, lead: i < row.leads }));
}

/** Bands stacked above `foot`, the last one against it. */
function stacked(racks: FlowRack[], k: number, x0: number, x1: number, foot: number): Zone[] {
  const heights = racks.map((r) => Math.max(ZONE_LEAST, (r.bytes ?? 0) * k + 14));
  let y = foot - sum(heights, (v) => v) - ZONE_GAP * Math.max(0, racks.length - 1);
  return racks.map((rack, i) => {
    const zone = { rack, box: box(x0, y, x1, y + heights[i]) };
    y += heights[i] + ZONE_GAP;
    return zone;
  });
}

/** An end of a ribbon on a side of the broker: the ends of one place are stacked around its middle. */
function ends(gap: number) {
  const at = new Map<number, { w: number; y: number }[]>();
  return {
    take(y: number, w: number) {
      const end = { w, y: 0 };
      at.set(y, [...(at.get(y) ?? []), end]);
      return end;
    },
    settle() {
      for (const [c, list] of at) {
        let y = c - (sum(list, (e) => e.w) + gap * (list.length - 1)) / 2;
        for (const e of list) (e.y = y + e.w / 2), (y += e.w + gap);
      }
    },
  };
}

export function plan({ flow, w: width, h, chosen }: { flow: BrokerFlow; w: number; h: number; chosen: Lu | null }): DescriptionPlan {
  const w = Math.max(width, NARROWEST);
  const narrow = w < 1131;
  const x = columns(w);
  const tall = Math.min(1.5, Math.max(1, (h + 36) / 612));
  const family = flow.by === 'family';
  const [head, ...rest] = flow.rows;
  const n = rest.length + (flow.others ? 1 : 0);
  // What the drawing needs without its disks, then the lines of disks that the rest can hold.
  const body = TOP + 22 + BAND + 8 + FIRST_LEAST + (n ? 8 + HEAD + n * LINE_LEAST + 5 : 0) + 8 + 9 + 10;
  const disks = disksOf(flow.disks ?? [], Math.min(DISKS, Math.max(DISKS_LEAST, Math.floor((h - body - 16) / 24))));
  const diskRows = disks.shown.length + (disks.more ? 1 : 0);
  const dh = diskRows > 1 ? 16 + 24 * diskRows : 50;
  const gotRacks = (flow.copied_in ?? []).filter((r) => r.bytes !== 0);
  const sentRacks = (flow.copied_out ?? []).filter((r) => r.bytes !== 0);
  const zonesLeast = (l: FlowRack[]) => (l.length ? LABEL + l.length * (ZONE_LEAST + ZONE_GAP) : 0);

  // ── the height: what it carries, or the least that each side needs
  const minH = Math.max(h, body + dh, TOP + zonesLeast(sentRacks) + 3 * (GROUP_LEAST + GROUP_GAP) + 10, TOP + zonesLeast(gotRacks) + 120);
  const foot = minH - 10;

  const ix = x.b0 + 11, iw = x.b1 - x.b0 - 22, right = ix + iw;
  const band = box(ix, TOP + 58, right, TOP + 58 + BAND);
  const disk = box(ix, foot - 9 - dh, right, foot - 9);
  const room = box(ix, band.y1 + 8, right, disk.y0 - 8);

  // ── what it carries: the line that weighs has the room, the others a line each
  const cols = { name: ix + 12, parts: ix + (family ? (narrow ? 132 : 150) : narrow ? 200 : 212), size: right - 12 - (narrow ? 82 : 84), rate: right - 12 };
  const fh = !n ? Math.min(136 * tall, room.y1 - room.y0) : Math.min(136 * tall, Math.max(FIRST_LEAST, room.y1 - room.y0 - 8 - HEAD - n * 34 * tall - 6));
  let first: DescriptionPlan['first'] = null;
  if (head) {
    const b = box(ix, room.y0, right, room.y0 + fh), cy = b.y0 + 52, ch = fh - 62;
    const chips = family ? [] : firstChips(head, cols.name, iw - 24, cy, ch, narrow, tall);
    first = { row: head, box: b, chips, squares: chips.length ? [] : squaresOf(head, cols.name, iw - 24, cy, ch) };
  }
  let others: DescriptionPlan['others'] = null;
  if (first && n) {
    const b = box(ix, first.box.y1 + 8, right, room.y1);
    const rh = (b.y1 - b.y0 - HEAD - 5) / n;
    const sw = narrow ? 58 : 62, pw = cols.size - sw - cols.parts - 6;
    const most = Math.max(1, ...rest.map((r) => r.size ?? 0)), mostN = Math.max(1, ...rest.map((r) => r.leads + r.copies));
    const line = (i: number) => box(ix, b.y0 + HEAD + i * rh, right, b.y0 + HEAD + (i + 1) * rh);
    const lines = rest.map((row, i): Line => {
      const lb = line(i), ch = Math.min(20 * tall, rh - 7), y = middle(lb) - ch / 2;
      const chips: Chip[] = [];
      const lead = narrow ? 33 : 34, led = (row.parts ?? []).filter((p) => p.leads).length, copies = (row.parts ?? []).length - led;
      if (!family && row.parts && led * (lead + 3) + copies * 11 <= pw) {
        // The copies keep their number as long as all of them fit.
        const copy = led * (lead + 3) + copies * ((narrow ? 20 : 21) + 3) <= pw ? (narrow ? 20 : 21) : 8;
        let at = cols.parts;
        for (const p of row.parts) {
          const cw = p.leads ? lead : copy;
          chips.push({ id: p.id, leads: p.leads, hot: p.leads && p.id === row.hot?.partition, x: at, y, w: cw, h: ch });
          at += cw + 3;
        }
      }
      const unit = (pw - 58) / mostN;
      return {
        row, box: lb, chips,
        place: { x0: cols.size - sw, x1: cols.size, w: row.size === undefined ? null : row.size ? Math.max(2, (sw * row.size) / most) : 0 },
        bars: family ? { x: cols.parts, lead: Math.max(2, row.leads * unit), copy: Math.max(2, row.copies * unit) } : null,
      };
    });
    others = { box: b, head: b.y0 + 18, lines, folded: flow.others ? line(rest.length) : null };
  }

  // ── the disks
  const many = diskRows > 1;
  const gx = ix + (many ? (narrow ? 142 : 150) : 98), gw = right - gx - (many ? (narrow ? 150 : 170) : narrow ? 166 : 170);
  const diskLines = disks.shown.map((d, i): DiskLine => ({ disk: d, y: many ? disk.y0 + 8 + 24 * (i + 0.5) : middle(disk), x0: gx, w: gw, ratio: d.total && d.used !== undefined ? d.used / d.total : null }));

  // ── one scale: it holds in the first line, in the others, and in each side
  const groupsOf = flow.groups ?? [];
  const readBy = (name: string | null) => sum(groupsOf, (g) => sum((g.from ?? []).filter((f) => (f.row === head?.name) === (name !== null)), (f) => f.bytes));
  const lineRoom = others ? others.box.y1 - others.box.y0 : 0;
  const restOut = sum(rest, (r) => r.copied_out) + (flow.others?.copied_out ?? 0);
  const restIn = sum(rest, (r) => (r.leads ? r.bytes : 0)) + sum(rest, (r) => r.copied_in) + (flow.others?.bytes ?? 0) + (flow.others?.copied_in ?? 0);
  const limits: [number, number][] = [
    [fh - 14, readBy(head?.name ?? null) + (head?.copied_out ?? 0)],
    [fh - 14, (head?.bytes ?? 0) + (head?.copied_in ?? 0)],
    [lineRoom * 0.86, readBy(null) + restOut],
    [lineRoom * 0.86, restIn],
    [(foot - TOP) * 0.42, sum(sentRacks, (r) => r.bytes)],
    [(foot - TOP) * 0.42, sum(gotRacks, (r) => r.bytes)],
    [(foot - TOP) * 0.55, sum(groupsOf, (g) => g.bytes)],
  ];
  const fits = limits.filter(([px, bytes]) => px > 0 && bytes > 0).map(([px, bytes]) => px / bytes);
  const k = fits.length ? Math.min(...fits) : 0;
  const th = (v: number | undefined | null) => Math.max(THINNEST, (v ?? 0) * k);

  // ── the right: the consumer groups that hold over the racks copied to
  const sent = stacked(sentRacks, k, x.o0, x.o1, foot);
  const under = sent.length ? sent[0].box.y0 - LABEL : foot;
  const places = Math.max(1, Math.floor((under - TOP + GROUP_GAP) / (GROUP_LEAST + GROUP_GAP)));
  const folded = groupsOf.length > places || !!flow.groups_others;
  // The server sends them the most pressing first: the cut follows it, the drawing puts the readers of the first line on top.
  const kept = folded ? groupsOf.slice(0, Math.max(0, Math.min(groupsOf.length, places - 1))) : groupsOf;
  const readsFirst = (g: FlowGroup) => (!family && g.from?.some((f) => f.row === head?.name) ? 0 : 1);
  const shown = [...kept].sort((a, b) => readsFirst(a) - readsFirst(b));
  const need = (g: FlowGroup) => Math.max(GROUP_LEAST, (g.bytes ?? 0) * k + 10);
  const slots = shown.length + (folded ? 1 : 0);
  const free = under - TOP - GROUP_GAP * Math.max(0, slots - 1);
  let base = free / Math.max(1, slots);
  for (let i = 0; i < 12; i++) {
    const big = shown.filter((g) => need(g) > base);
    base = (free - sum(big, need)) / Math.max(1, slots - big.length);
  }
  base = Math.max(GROUP_LEAST, Math.min(base, 62 * tall));
  // When the thick ones do not leave the room, all give up in proportion, never under the least.
  const wanted = sum(shown, (g) => Math.max(base, need(g)) - GROUP_LEAST) + (folded ? base - GROUP_LEAST : 0);
  const squeeze = Math.min(1, Math.max(0, free - slots * GROUP_LEAST) / (wanted || 1));
  let gy = TOP;
  const place = (height: number) => {
    const b = box(x.o0, gy, x.o1, gy + GROUP_LEAST + (height - GROUP_LEAST) * squeeze);
    gy = b.y1 + GROUP_GAP;
    return b;
  };
  const groups = shown.map((group): GroupBox => ({ group, box: place(Math.max(base, need(group))) }));
  let more: DescriptionPlan['more'] = null;
  if (folded) {
    const left = groupsOf.filter((g) => !kept.includes(g));
    const unknown = left.some((g) => g.bytes === undefined) || (!!flow.groups_others && flow.groups_others.bytes === undefined);
    more = {
      box: place(base),
      count: left.length + (flow.groups_others?.count ?? 0),
      late: left.filter((g) => g.late).length + (flow.groups_others?.late ?? 0),
      bytes: unknown ? null : sum(left, (g) => g.bytes) + (flow.groups_others?.bytes ?? 0),
      partial: left.some((g) => g.partial) || !!flow.groups_others?.partial,
    };
  }

  // ── the left: the producers over the racks copied from
  const got = stacked(gotRacks, k, x.i0, x.i1, foot);
  const producers = box(x.i0, TOP, x.i1, got.length ? got[0].box.y0 - LABEL : foot);

  // ── the ribbons
  const drawn = flow.rates !== 'not_kept' && !!head;
  const lineOf = new Map((others?.lines ?? []).map((l) => [l.row.name, middle(l.box)]));
  const block = others ? middle(others.box) : first ? middle(first.box) : middle(room);
  const yOf = (row: string | null) => (row === head?.name ? middle(first!.box) : ((row === null || family ? undefined : lineOf.get(row)) ?? block));
  const chosenOn = (row: string | null, to: string | null) =>
    !!chosen && (chosen.kind === 'group' ? to === chosen.name : (chosen.kind === 'topic' || chosen.kind === 'family') && row === chosen.name);
  const wires: (Omit<Ribbon, 'd' | 'on'> & { d: () => string })[] = [];
  const cuts: DescriptionPlan['cuts'] = [];
  const leave = ends(1.5), arrive = ends(3);
  const out = (kind: Ribbon['kind'], row: string | null, to: string, bytes: number | undefined, y: number) => {
    const a = leave.take(yOf(row), th(bytes));
    wires.push({ kind, side: 'out', row, to, w: a.w, bytes: bytes ?? null, unknown: bytes === undefined, d: () => link(right, a.y - a.w / 2, x.o0, y - a.w / 2, a.w, a.w) });
    return a.w;
  };
  const into = (kind: Ribbon['kind'], row: string | null, to: string | null, bytes: number | undefined, y: number) => {
    const b = arrive.take(yOf(row), th(bytes));
    wires.push({ kind, side: 'in', row, to, w: b.w, bytes: bytes ?? null, unknown: bytes === undefined, d: () => link(x.i1, y - b.w / 2, ix, b.y - b.w / 2, b.w, b.w) });
  };
  if (drawn) {
    for (const { group, box: b } of groups) {
      if (group.verdict === 'stopped') {
        cuts.push({ name: group.name, x0: x.b1 + 26, x1: x.o0, y: middle(b) });
        continue;
      }
      // Who reads an unknown copy, or messages of unknown size, has no rate in bytes: one hatched ribbon says that it reads.
      const from = group.from?.length ? group.from : flow.read_unknown || (group.bytes === undefined && group.messages) ? [{ row: undefined, bytes: undefined }] : [];
      const widths = from.map((f) => th(f.bytes));
      let at = middle(b) - (sum(widths, (v) => v) + 1.5 * (from.length - 1)) / 2;
      from.forEach((f, i) => {
        out(group.late ? 'late' : 'read', f.row ?? null, group.name, f.bytes, at + widths[i] / 2);
        at += widths[i] + 1.5;
      });
    }
    for (const { rack, box: b } of sent) {
      const rows = rack.bytes === undefined ? [head.name] : [head.name, null];
      const parts = rack.bytes === undefined ? [undefined] : [rack.first ?? 0, rack.bytes - (rack.first ?? 0)];
      const widths = parts.map((v) => (v === 0 ? 0 : th(v)));
      let at = middle(b) - (sum(widths, (v) => v) + (widths.every(Boolean) ? widths.length - 1 : 0)) / 2;
      parts.forEach((v, i) => {
        if (v !== 0) at += out('copied', rows[i], rack.rack, v, at + widths[i] / 2) + 1;
      });
    }
    // The producers write to what it leads; the lines of families are one block for them.
    // The folded ones have a ribbon, unknown when nothing of them is measured; a measured zero has none.
    const folds = (family ? [...rest, flow.others] : [flow.others]).filter((r) => r?.leads);
    const measured = folds.some((r) => r!.bytes !== undefined);
    const folded = folds.length && (measured ? folds.some((r) => r!.bytes) : !folds.every((r) => r!.messages === 0));
    const written: { row: string | null; bytes: number | undefined }[] = [
      ...(family ? [head] : [head, ...rest]).filter((r) => r.leads && (r.bytes || r.messages)).map((r) => ({ row: r.name, bytes: r.bytes })),
      ...(folded ? [{ row: null, bytes: measured ? sum(folds, (r) => r!.bytes) : undefined }] : []),
    ];
    const widths = written.map((v) => th(v.bytes));
    const tallness = producers.y1 - producers.y0;
    const step = Math.max(0, Math.min(16 * tall, (tallness - 30 - sum(widths, (v) => v)) / Math.max(1, written.length - 1)));
    let at = middle(producers) - (sum(widths, (v) => v) + step * (written.length - 1)) / 2;
    written.forEach((v, i) => {
      into('written', v.row, null, v.bytes, at + widths[i] / 2);
      at += widths[i] + step;
    });
    for (const { rack, box: b } of got) {
      const parts = rack.bytes === undefined ? [undefined] : [rack.first ?? 0, rack.bytes - (rack.first ?? 0)];
      const widths = parts.map((v) => (v === 0 ? 0 : th(v)));
      let y = middle(b) - (sum(widths, (v) => v) + (widths.every(Boolean) ? 2 * (widths.length - 1) : 0)) / 2;
      parts.forEach((v, i) => {
        if (v === 0) return;
        into('copied', i ? null : head.name, rack.rack, v, y + widths[i] / 2);
        y += widths[i] + 2;
      });
    }
  }
  leave.settle();
  arrive.settle();
  const calm = { copied: 0, written: 1, read: 2, late: 3 };
  const ribbons = wires
    .map((r): Ribbon => ({ ...r, d: r.d(), on: chosenOn(r.row, r.to) }))
    .sort((a, b) => Number(a.on) - Number(b.on) || calm[a.kind] - calm[b.kind]);

  return {
    w, minH, narrow, x, top: TOP, foot, scale: k, body: box(x.b0, TOP, x.b1, foot), band, room, first, others, cols,
    disk: { box: disk, lines: diskLines, more: disks.more }, producers, got, sent, groups, more, cuts, ribbons,
  };
}
