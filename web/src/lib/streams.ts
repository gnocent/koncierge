// The Kafka Streams applications on screen: the order of the list, how a lag is judged, and
// the layout of the drawing of a topology (boxes and links, in a grid of SVG units). The
// drawing itself is StreamTopology.svelte; nothing here reads the server.
import type { StreamApp, StreamItem } from './api';


/** From that many messages behind, a lag of an application that consumes is shown in amber. */
export const LAG_WARN = 1000;

/** How a lag stands: a group nobody consumes for (no member) and that is behind is bad; a large lag is a warning. */
export function lagTone(lag: number, members: number | null, known = true): '' | 'warn' | 'bad' {
  if (!known || lag <= 0) return '';
  if (members === 0) return 'bad';
  return lag >= LAG_WARN ? 'warn' : '';
}

/** The members of an application where they are known (instances read); null otherwise: a stop is never told from members that were not read. */
export function membersKnown(a: { members: number; instances?: { known: boolean } }): number | null {
  return a.instances?.known === true ? a.members : null;
}

/** The instances of an application of the list: the machines of the last pass, never the threads of its group (`members`); null where they are not known. */
export function instanceCount(a: { instances?: { known: boolean; items: unknown[] | null } }): number | null {
  return a.instances?.known && a.instances.items ? a.instances.items.length : null;
}

/** What goes wrong comes first: nobody consumes, then a group that moves, then the stable ones. */
const stateRank = (a: StreamItem) => (a.state === 'Empty' || a.state === 'Dead' ? 0 : a.instances?.before?.red ? 1 : a.state === 'Stable' ? 2 : 1);

/** The list as the screen has it: by state, then by lag (the largest first), then by name. */
export function sortApps(items: StreamItem[]): StreamItem[] {
  return [...items].sort((a, b) => stateRank(a) - stateRank(b) || b.lag - a.lag || a.name.localeCompare(b.name));
}

/** The structure is unknown when no internal topic was found: one empty sub-topology and no store. */
export const structureUnknown = (a: { subtopologies: number; stores: number }) => a.subtopologies <= 1 && a.stores === 0;

/** A name cut to fit a box of the drawing, the end kept when it is the end that tells (a changelog). */
export function cut(s: string, n: number, keepEnd = false): string {
  if (s.length <= n) return s;
  return keepEnd ? `…${s.slice(s.length - (n - 1))}` : `${s.slice(0, n - 1)}…`;
}

// --- the drawing ----------------------------------------------------------------------------

const SRC_W = 190;
const SRC_H = 46;
const SRC_GAP = 14;
const SUB_W = 210;
/** A sub-topology grows to read its longest store name, up to that. */
const SUB_W_MAX = 330;
const REP_W = 240;
const OUT_W = 200;
const GAP_IN = 110;
const GAP = 90;
const TOP = 30;
const STORE_H = 40;
const STORE_GAP = 8;
const HEAD_H = 46;
const ANCHOR = 30;
/** The room kept at the right of a store for its barrel and its size. */
const BARREL = 78;
const CURVE_H = 56;

export interface TopicBox {
  topic: string;
  x: number;
  y: number;
  w: number;
  h: number;
  partitions: number;
  /** For a source: the lag of the group on it. */
  lag?: number;
}

export interface StoreBox {
  name: string;
  changelog: string;
  x: number;
  y: number;
  w: number;
  h: number;
  approx: boolean;
  /** How many characters of the name, and of the changelog (its end), the box holds: more than that is cut, and the whole is in the tooltip. */
  nameChars: number;
  logChars: number;
  /** The barrel of the size of its changelog: its box, its fill (0 to 1; null: size unknown) and the size. */
  barrel: { x: number; y: number; w: number; h: number; fill: number | null; bytes: number | null };
}

export interface SubBox {
  index: number;
  x: number;
  y: number;
  w: number;
  h: number;
  stores: StoreBox[];
  /** How many stores the step has, and how many are not drawn (past 4, counted). */
  total: number;
  more: number;
  /** The lag of the sub-topology over the period, when it is known with two points at least. */
  curve: { x: number; y: number; w: number; h: number; d: string; first: number; now: number | null; rising: boolean; span: number } | null;
}

/** The width of the boxes of the sub-topologies: the one that reads the longest store name (the sign ≈ included), within a limit. */
export function subWidth(app: Pick<StreamApp, 'stores'>): number {
  const widest = Math.max(0, ...app.stores.map((s) => Math.ceil((s.name.length + (s.approx ? 2 : 0)) * NAME_CH) + 16));
  return Math.min(SUB_W_MAX, Math.max(SUB_W, widest + 20 + BARREL));
}
const NAME_CH = 7; // the width of a character of a store name (12 px, semi-bold), over what it measures
const LOG_CH = 6.4; // that of its changelog (10.5 px, monospace)

export interface Link {
  id: string;
  d: string;
  /** Supposed, not proven: drawn dotted. */
  sup: boolean;
  /** Nothing seen on the other side: dotted and fainter. */
  unk: boolean;
  tone: '' | 'warn' | 'bad';
  /** Where the label goes, and its text (a lag), when it has one: only the link of a repartition, whose line is straight; the lag on a source is in its box. */
  lx: number;
  ly: number;
  lag?: number;
}

export interface Heading {
  x: number;
  kind: 'sources' | 'sub' | 'structure' | 'rep' | 'out';
  index?: number;
}

export interface Drawing {
  width: number;
  height: number;
  headings: Heading[];
  sources: TopicBox[];
  /** The sub-topologies; none when the structure is unknown. */
  subs: SubBox[];
  /** The box that stands for a structure that could not be deduced. */
  ghost: { x: number; y: number; w: number; h: number } | null;
  repartitions: (TopicBox & { certain: boolean; stranger?: string })[];
  written: TopicBox[];
  /** The box of the outputs that are not seen, when none is. */
  unseen: { x: number; y: number; w: number; h: number } | null;
  links: Link[];
  /** The block that counts the topics read beyond the sixth; it opens on click. */
  moreSources: { x: number; y: number; w: number; h: number; n: number } | null;
}

const curve = (x1: number, y1: number, x2: number, y2: number) => {
  const m = (x1 + x2) / 2;
  return `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`;
};

/** The topology of an application, from its sources to its outputs, left to right as the data flows. */
export function draw(app: StreamApp, open = false): Drawing {
  const subW = subWidth(app);
  const unknown = structureUnknown({ subtopologies: app.subtopologies.length, stores: app.stores.length });
  const tone = (lag: number) => lagTone(lag, membersKnown(app), app.lag_known);
  const sizes = new Map((app.kept_state?.stores ?? []).map((s) => [s.changelog, s.bytes] as const));
  const biggest = Math.max(0, ...(app.kept_state?.stores ?? []).map((s) => s.bytes ?? 0));
  const out: Drawing = { width: 0, height: 0, headings: [], sources: [], subs: [], ghost: null, repartitions: [], written: [], unseen: null, links: [], moreSources: null };
  const srcs = open ? app.sources : app.sources.slice(0, LIMITS.topics);

  // The sources, in a column.
  out.headings.push({ x: SRC_W / 2, kind: 'sources' });
  srcs.forEach((s, i) => {
    out.sources.push({ topic: s.topic, partitions: s.partitions, lag: s.lag, x: 0, y: TOP + 7 + i * (SRC_H + SRC_GAP), w: SRC_W, h: SRC_H });
  });
  let bottom = out.sources.length ? out.sources[out.sources.length - 1].y + SRC_H : TOP + 7 + SRC_H;
  if (srcs.length < app.sources.length) {
    out.moreSources = { x: 0, y: bottom + SRC_GAP, w: SRC_W, h: 28, n: app.sources.length - srcs.length };
    bottom = out.moreSources.y + 28;
  }

  const subX = (i: number) => SRC_W + GAP_IN + i * (subW + GAP + REP_W + GAP);
  const anchorY = TOP + ANCHOR;

  if (unknown) {
    const x = subX(0);
    out.ghost = { x, y: TOP + 10, w: subW, h: 64 };
    out.headings.push({ x: x + subW / 2, kind: 'structure' });
    bottom = Math.max(bottom, TOP + 74);
    srcs.forEach((s, i) => {
      const y1 = out.sources[i].y + SRC_H / 2;
      out.links.push({ id: `s${i}`, d: curve(SRC_W, y1, x, anchorY + 2), sup: true, unk: true, tone: tone(s.lag), lx: 0, ly: 0 });
    });
    placeOut(out, app, x + subW, TOP + 10 + 32, `o`);
    out.width = out.unseen ? out.unseen.x + out.unseen.w : out.written.length ? out.written[0].x + OUT_W : x + subW;
    out.height = bottom + 10;
    return out;
  }

  // The sub-topologies and the repartitions between them.
  for (const st of app.subtopologies) {
    const x = subX(st.index);
    const every = app.stores.filter((s) => s.subtopology === st.index);
    const mine = open ? every : every.slice(0, LIMITS.stores);
    const more = every.length - mine.length;
    const lag = app.lags?.find((l) => l.index === st.index);
    const withCurve = !!lag && lag.known && lag.points.length >= 2;
    const h = HEAD_H + mine.length * (STORE_H + STORE_GAP) + 8 + (more > 0 ? 18 : 0) + (withCurve ? CURVE_H : 0);
    const box: SubBox = { index: st.index, x, y: TOP, w: subW, h: Math.max(h, 64), stores: [], total: every.length, more, curve: null };
    mine.forEach((s, k) => {
      const sy = TOP + 46 + k * (STORE_H + STORE_GAP);
      const bytes = sizes.get(s.changelog) ?? null;
      box.stores.push({ name: s.name, changelog: s.changelog, x: x + 10, y: sy, w: subW - 20, h: STORE_H, approx: s.approx, nameChars: Math.floor((subW - 20 - 16 - BARREL) / NAME_CH) - (s.approx ? 2 : 0), logChars: Math.floor((subW - 20 - 16 - BARREL) / LOG_CH) - 2, barrel: { x: x + subW - 10 - BARREL + 4, y: sy + 6, w: 18, h: 28, fill: barrelFill(bytes, biggest), bytes } });
    });
    if (withCurve && lag) {
      const cy = TOP + 46 + mine.length * (STORE_H + STORE_GAP) + 14 + (more > 0 ? 18 : 0);
      box.curve = { x: x + 12, y: cy, w: subW - 24, h: CURVE_H - 30, d: curvePath(lag.points, subW - 24, CURVE_H - 30), first: lag.first, now: lag.now_known === false ? null : lag.now, rising: lag.rising, span: lag.span ?? lag.points[lag.points.length - 1].at - lag.points[0].at };
    }
    out.subs.push(box);
    out.headings.push({ x: x + subW / 2, kind: 'sub', index: st.index });
    bottom = Math.max(bottom, box.y + box.h);
  }
  for (const r of app.repartitions) {
    const x = subX(r.from) + subW + GAP;
    const stranger = app.anomalies.find((a) => a.topic === r.topic)?.group;
    out.repartitions.push({ topic: r.topic, partitions: r.partitions, lag: r.lag, x, y: anchorY - SRC_H / 2, w: REP_W, h: SRC_H, certain: r.certain, stranger });
    out.headings.push({ x: x + REP_W / 2, kind: 'rep' });
    // Which sub-topology writes a repartition is never seen: the order of the chain is that of the
    // names. A commit on the topic proves that the application reads it, not which sub-topology
    // does, unless there is only one repartition, and so only one sub-topology to read it.
    out.links.push({ id: `w${r.from}`, d: curve(subX(r.from) + subW, anchorY, x, anchorY), sup: true, unk: false, tone: '', lx: 0, ly: 0 });
    out.links.push({
      id: `r${r.to}`,
      d: curve(x + REP_W, anchorY, subX(r.to), anchorY),
      sup: !r.certain || app.repartitions.length > 1,
      unk: false,
      tone: tone(r.lag),
      lx: x + REP_W + GAP / 2,
      ly: anchorY - 8,
      lag: r.lag,
    });
    if (stranger) bottom = Math.max(bottom, anchorY - SRC_H / 2 + SRC_H + 22);
  }

  // The sources go to the first sub-topology: which one reads which topic is not known.
  const first = subX(0);
  srcs.forEach((s, i) => {
    const y1 = out.sources[i].y + SRC_H / 2;
    out.links.push({ id: `s${i}`, d: curve(SRC_W, y1, first, anchorY + (i % 2 ? 6 : -6)), sup: true, unk: false, tone: tone(s.lag), lx: 0, ly: 0 });
  });

  const last = out.subs[out.subs.length - 1];
  placeOut(out, app, last.x + last.w, anchorY, 'o');
  out.width = out.unseen ? out.unseen.x + out.unseen.w : out.written.length ? out.written[0].x + OUT_W : last.x + last.w;
  out.height = Math.max(bottom, out.written.length ? out.written[out.written.length - 1].y + SRC_H : 0) + 10;
  return out;
}

/** The outputs: the topics written when a producer is attributed to the application, else a box that says they are not seen. */
function placeOut(out: Drawing, app: StreamApp, fromX: number, fromY: number, id: string) {
  const x = fromX + GAP;
  out.headings.push({ x: x + OUT_W / 2, kind: 'out' });
  if (app.written_seen && app.written.length) {
    app.written.forEach((topic, i) => {
      const y = TOP + 7 + i * (SRC_H + SRC_GAP);
      out.written.push({ topic, partitions: 0, x, y, w: OUT_W, h: SRC_H });
      out.links.push({ id: `${id}${i}`, d: curve(fromX, fromY, x, y + SRC_H / 2), sup: true, unk: false, tone: '', lx: 0, ly: 0 });
    });
    return;
  }
  const y = fromY - SRC_H / 2;
  out.unseen = { x, y, w: OUT_W, h: SRC_H };
  out.links.push({ id: `${id}u`, d: curve(fromX, fromY, x, y + SRC_H / 2), sup: true, unk: true, tone: '', lx: 0, ly: 0 });
}

// --- the layout of the drawing of v33: curve, barrels, bars, aggregation (pure; the figures 2a, 2c, 3a) ----------

/** Past these counts the drawing groups: more than 12 instances, 6 topics read, 4 stores, 3 steps (figures 1a and 2c). */
export const LIMITS = { instances: 12, topics: 6, stores: 4, steps: 3 } as const;
/** Instances drawn as silhouettes when there are too many, and absent ones named before "+ n". */
export const SILHOUETTES = 8;
export const ABSENT_SHOWN = 3;

/** A list cut to a limit: what is drawn and how many are left in a block that opens on click. */
export function limited<T>(items: T[], limit: number): { shown: T[]; hidden: number } {
  return items.length <= limit ? { shown: items, hidden: 0 } : { shown: items.slice(0, limit), hidden: items.length - limit };
}

/** The instances of a machines banner: all of them up to 12, else 8 silhouettes, a count, and 3 absent at most ("+ n" for the others). */
export function silhouettes(present: number, absent: number): { drawn: number; more: number; absentDrawn: number; absentMore: number } {
  const drawn = present + absent <= LIMITS.instances ? present : Math.min(present, SILHOUETTES);
  const absentDrawn = Math.min(absent, present + absent <= LIMITS.instances ? absent : ABSENT_SHOWN);
  return { drawn, more: present - drawn, absentDrawn, absentMore: absent - absentDrawn };
}

/** A reading older than this (against the date of the server) is said so: the cards stay those of the last reading. */
export const STALE_MS = 5 * 60_000;

/** The date of a live reading that is stale, by the date the server gave with it; undefined when fresh, at a date, or when the server gave none. */
export function staleSinceOf(x: { live?: boolean; at: number; now_ms?: number } | null | undefined): number | undefined {
  return x?.live && x.now_ms && x.now_ms - x.at > STALE_MS ? x.at : undefined;
}

/** A pass older than this (against the date of the server) is said so: its judgments are not told as current. */
export const PASS_OLD_MS = 20 * 60_000;

/** The date of the pass of a live reading whose judgments are old, by the dates the server gave; undefined when fresh, at a date, or when the server gave none. */
export function passOldSince(x: { live?: boolean; pass_at?: number; now_ms?: number } | null | undefined): number | undefined {
  return x?.live && x.pass_at && x.now_ms && x.now_ms - x.pass_at > PASS_OLD_MS ? x.pass_at : undefined;
}

/** The lags of the sub-topologies cut to the window of the time band. The screen judges nothing: `now` and `rising` are the server's (`rising` is false where `now_known` is false); `first` and the span are those of the points kept. */
export function lagsInWindow(lags: StreamApp['lags'], windowMs: number): StreamApp['lags'] {
  return lags?.map((l) => {
    const all = l.points ?? [];
    const end = all.length ? all[all.length - 1].at : 0;
    const points = all.filter((p) => p.at >= end - windowMs);
    if (!points.length) return l;
    return { ...l, points, first: points[0].lag, span: points[points.length - 1].at - points[0].at, rising: l.now_known !== false && l.rising };
  });
}

/** The curve of a lag over the period in a box of `w` by `h`: `''` below two points, flat at mid-height when nothing moves. */
export function curvePath(points: { at: number; lag: number }[], w: number, h: number): string {
  if (points.length < 2) return '';
  const t0 = points[0].at;
  const span = points[points.length - 1].at - t0 || 1;
  const lo = Math.min(...points.map((p) => p.lag));
  const hi = Math.max(...points.map((p) => p.lag));
  const y = (v: number) => (hi === lo ? h / 2 : h - ((v - lo) / (hi - lo)) * h);
  return points.map((p, i) => `${i ? 'L' : 'M'}${(((p.at - t0) / span) * w).toFixed(1)},${y(p.lag).toFixed(1)}`).join(' ');
}

/** The fill of a barrel, 0 to 1, from the size of a changelog against the largest of the application; an unknown size is `null` (empty, hatched). */
export function barrelFill(bytes: number | null, max: number): number | null {
  if (bytes === null || bytes < 0) return null;
  return max <= 0 ? 0 : Math.min(1, bytes / max);
}

/** The path of a barrel (a cylinder: top ellipse, body, round bottom) in a box at (x, y). */
export function barrelPath(x: number, y: number, w: number, h: number): string {
  const ry = Math.min(5, h / 4);
  const rx = w / 2;
  return `M${x},${y + ry}V${y + h - ry}A${rx},${ry} 0 0 0 ${x + w},${y + h - ry}V${y + ry}A${rx},${ry} 0 0 0 ${x},${y + ry}Z`;
}

/** A bar of an instance (partitions read, then repartition) over a fixed width: the width does not depend on how many partitions there are, only on the share of the largest instance. */
export function bar(read: number, rep: number, most: number, width: number): { read: number; rep: number } {
  if (most <= 0) return { read: 0, rep: 0 };
  return { read: (read / most) * width, rep: (rep / most) * width };
}

/** The points of the small curve of a card in a box of `w` × `h`, the scale from 0 to the largest; '' under two points. */
export function lagPath(points: number[] | null | undefined, w: number, h: number): string {
  if (!points || points.length < 2) return '';
  const top = Math.max(...points, 1);
  const f = (n: number) => Math.round(n * 10) / 10;
  return points.map((v, i) => `${i ? 'L' : 'M'}${f((i / (points.length - 1)) * w)},${f(h - 1 - (v / top) * (h - 2))}`).join('');
}

/** The slope of the lag of the last hour (first against last point of the grain collected); none under two points, and at a date. */
export function lagTrend(points: number[] | null | undefined): 'up' | 'down' | 'flat' | undefined {
  if (!points || points.length < 2) return undefined;
  const [a, b] = [points[0], points[points.length - 1]];
  return b > a ? 'up' : b < a ? 'down' : 'flat';
}

/** How far an application that lost instances has come back: the machines present against those of before, 0 to 1; none where nothing was lost. */
export function recoveryShare(a: { instances?: { known: boolean; items: unknown[] | null; before: { state: string; count: number } } }): number | undefined {
  const n = instanceCount(a);
  const before = a.instances?.before;
  if (n === null || !before || before.state !== 'dropped' || before.count <= 0) return undefined;
  return Math.min(1, n / before.count);
}

// --- the state and the strip of an application (the header of its page) -------------------------

export type StreamLevel = 'ok' | 'warn' | 'bad' | 'mute';

/** What the page says of the application at the top, worst first: stopped, an anomaly, an old reading, a lag that rises, else nothing to report. */
export function streamEtat(
  a: Pick<StreamApp, 'anomalies' | 'members' | 'instances' | 'lags'>,
  stale: boolean,
): { niveau: StreamLevel; why: 'stopped' | 'anomaly' | 'stale' | 'rising' | 'ok' } {
  if (a.members === 0 && a.instances?.known === true) return { niveau: 'bad', why: 'stopped' };
  if (a.anomalies.length > 0) return { niveau: 'bad', why: 'anomaly' };
  if (stale) return { niveau: 'warn', why: 'stale' };
  if (a.lags?.some((l) => l.rising)) return { niveau: 'warn', why: 'rising' };
  return { niveau: 'ok', why: 'ok' };
}

export type StreamBandItem = {
  id: 'instances' | 'lag' | 'kept' | 'restore' | 'subs' | 'anomalies';
  /** The figure; null where it is not known (never zero). */
  value: number | null;
  /** « At least »: the figure counts only what was seen. */
  atLeast?: boolean;
  niveau: StreamLevel;
  trend?: 'up';
  /** The pane that explains it. */
  pane: 'summary' | 'members';
};

/** The strip of indicators of the page, from what the reading holds (no new reading): instances, lag, state kept, restoration, sub-topologies, anomalies. */
export function streamBand(a: StreamApp): StreamBandItem[] {
  const n = instanceCount(a);
  const known = membersKnown(a);
  const tone = lagTone(a.lag, known, a.lag_known);
  const app = a.estimates?.find((e) => e.id === '' && e.known);
  const unknown = structureUnknown({ subtopologies: a.subtopologies.length, stores: a.stores.length });
  const rising = a.lags?.some((l) => l.rising) ?? false;
  return [
    { id: 'instances', value: n, niveau: n === null ? 'mute' : n === 0 ? 'bad' : 'ok', pane: 'members' },
    { id: 'lag', value: a.lag_known ? a.lag : null, niveau: !a.lag_known ? 'mute' : tone === '' ? 'ok' : tone, trend: rising ? 'up' : undefined, pane: 'summary' },
    { id: 'kept', value: a.kept_state?.total ?? null, atLeast: a.kept_state ? !a.kept_state.complete || a.kept_state.all_approx : undefined, niveau: 'mute', pane: 'members' },
    { id: 'restore', value: app ? (app.max_ms ?? app.min_ms ?? null) : null, niveau: 'mute', pane: 'members' },
    { id: 'subs', value: unknown ? null : a.subtopologies.length, atLeast: !unknown, niveau: 'mute', pane: 'summary' },
    { id: 'anomalies', value: a.anomalies.length, niveau: a.anomalies.length > 0 ? 'bad' : 'ok', pane: 'summary' },
  ];
}
