// The path of a write through a broker (the axis Write of the Health tab): the six places, what Kafka times, the rule of the time and the ribbons
// from each step to its length. Pure: the words are given, no Svelte, no DOM, no clock. A value that is not known is null and is said « – »,
// never 0. The facts are those of the route `writes` (see lib/api/writes.ts).
import type { WriteBroker, WriteStep, Writes } from '../../../lib/api/writes';
import { bytes as bytesOf, pct, written } from '../../../lib/format';
import { rackPaint } from '../../../lib/groupDraw';
import { when } from '../../../lib/groupSay';
import { crateShape } from '../../../lib/writes/crate.ts';
import { asUsual, duration, lotsRate, type WriteWords } from '../../../lib/writes/said';

const NB = '\u00a0';
const DASH = '–';
/** The scales of the rule, in ms: the smallest that holds the duration. */
export const SCALES = [20, 60, 120, 250, 500, 1000, 2000, 5000, 10_000, 30_000, 60_000];
export const scaleOf = (ms: number | null | undefined): number => SCALES.find((s) => (ms ?? 0) <= s) ?? Math.ceil((ms ?? 0) / 60_000) * 60_000;
/** The step between two marks of the rule: 1, 2, 2.5 or 5 times a power of ten, six marks at most. */
export function markStep(max: number): number {
  for (let p = 1; ; p *= 10) for (const m of [1, 2, 2.5, 5]) if (max / (m * p) <= 6) return m * p;
}

const WRITE_STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];
const known = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;
const or = (v: number | null | undefined): number | null => (known(v) ? v : null);

export type Mode = 'full' | 'silent' | 'empty' | 'unknown';


export interface Follower {
  id: number;
  paint: string;
  waited: boolean;
}

export interface PathModel {
  id: number;
  mode: Mode;
  /** Under one write a second: there is nothing to time. */
  quiet: boolean;
  total: number | null;
  usual: number | null;
  /** The limit of the alert, ms. */
  limit: number;
  max: number;
  /** Near its usual: « comme d'habitude » is said in place of the usual. */
  same: boolean;
  /** The step that the verdict blames; amber. */
  fault: WriteStep | null;
  steps: Partial<Record<WriteStep, number>>;
  /** `quota`: the server says that a quota holds the producers (at the limit that is set), which a little waiting does not. */
  producers: { messages: number | null; bytes: number | null; slots: number; lots: number | null; throttle: number | null; quota: boolean };
  network: { busy: number | null; threads: number | null };
  queue: { size: number | null; max: number; busy: number | null; threads: number | null };
  cpu: number | null;
  /** `leader`: the time the waited follower takes to write at home, `others`: the longest of the other followers; null when not measured or when it does not stand out (under 3 times). */
  /** `amber`: the broker is slow, not only late; `long`: the copies are the longest step of a long write that no broker explains. */
  copies: { followers: Follower[]; waited: number | null; leader: number | null; others: number | null; acks: boolean | null; slow: boolean; long: boolean; amber: boolean; fetchers: number | null };
  /** When the agent went silent, ms, and the date of the view. */
  since: number | null;
  now: number;
}

/** A batch of 16 KiB: the places it offers to messages (36 at most, one at least per message it carries). */
const BATCH = 16 * 1024;

export function pathOf(b: WriteBroker, w: Writes, mute: { since: number | null } | null, now: number): PathModel {
  const mode: Mode = b.state === 'silent' ? 'silent' : b.state === 'empty' ? 'empty' : b.state === 'unknown' ? 'unknown' : 'full';
  const steps = Object.fromEntries(WRITE_STEPS.flatMap((s) => (known(b.steps?.[s]) ? [[s, b.steps![s]]] : []))) as Partial<Record<WriteStep, number>>;
  const sum = Object.values(steps).reduce((a, v) => a + v, 0);
  const total = mode === 'full' ? or(b.mean_ms) : null;
  const usual = mode === 'full' ? or(b.usual_ms) : null;
  const slow = b.state === 'slow';
  const racks = [...new Set((w.brokers ?? []).flatMap((x) => (x.rack ? [x.rack] : [])))].sort();
  const rackOf = (id: number) => (w.brokers ?? []).find((x) => x.id === id)?.rack;
  const waited = b.waits_for !== undefined ? b.waits_for : null;
  const longest = WRITE_STEPS.filter((s) => steps[s] !== undefined).sort((x, y) => steps[y]! - steps[x]!)[0];
  const list = (b.followers ?? []).map((f) => f.broker);
  if (waited !== null && !list.includes(waited)) list.push(waited);
  const followers = list
    .map((id) => ({ id, rack: rackOf(id) }))
    .sort((a, c) => (a.rack ?? '').localeCompare(c.rack ?? '') || a.id - c.id)
    .map((f) => ({ id: f.id, paint: rackPaint(f.rack, racks), waited: f.id === waited }));
  // Why the server names the broker waited for, when its own time as a leader stands out: said by any of the brokers that wait for it.
  const why = waited === null ? undefined : (w.brokers ?? []).map((x) => x.advice).find((a) => a?.code === 'follower' && a.broker === waited && known(a.leader_ms));
  const mpl = or(b.messages_per_lot);
  const bpl = or(b.bytes_per_lot);
  const slots = mpl !== null && bpl !== null && mpl > 0 && bpl > 0 ? Math.min(36, Math.max(Math.ceil(mpl), Math.round(BATCH / (bpl / mpl)))) : 23;
  const acks = b.acks_all === undefined ? null : typeof b.acks_all === 'number' ? b.acks_all >= 0.5 : b.acks_all;
  return {
    id: b.id,
    mode,
    quiet: b.state === 'quiet',
    total,
    usual,
    limit: known(w.limit_ms) && w.limit_ms > 0 ? w.limit_ms : 20,
    max: scaleOf(Math.max(total ?? 0, sum)),
    same: total !== null && usual !== null && asUsual(total, usual),
    fault: slow && b.step ? b.step : null,
    steps,
    producers: { messages: mpl, bytes: bpl, slots, lots: or(b.lots), throttle: or(b.throttle_ms), quota: b.advice?.code === 'quota' },
    network: { busy: or(b.network_busy), threads: or(b.networks) },
    queue: { size: or(b.queue_size), max: known(b.queue_max) && b.queue_max > 0 ? b.queue_max : 500, busy: or(b.handlers_busy), threads: or(b.handlers) },
    cpu: or(b.cpu),
    copies: {
      followers,
      waited,
      leader: or(why?.leader_ms),
      others: or(why?.others_ms),
      acks,
      slow: slow && b.step === 'copies' && waited === null,
      long: b.state === 'high' && longest === 'copies' && waited === null,
      amber: slow,
      fetchers: or(b.fetchers),
    },
    since: mute?.since ?? null,
    now,
  };
}

// ---------- The columns ----------
export const BOX = { y: 50, h: 116 };
export interface Cols {
  x: number[];
  w: number[];
  tight: boolean;
}
/** Six boxes, the gaps share what is left. The widths of a narrow card are those of the small boxes. */
export function columns(W: number): Cols {
  const tight = W < 1100;
  const w = tight ? [142, 102, 214, 116, 190, 112] : [166, 116, 242, 130, 204, 117];
  const gap = (W - 28 - w.reduce((a, b) => a + b, 0)) / 5;
  const x: number[] = [];
  let at = 14;
  for (const v of w) {
    x.push(at);
    at += v + gap;
  }
  return { x, w, tight };
}

// ---------- The feet of the boxes ----------
export interface Foot {
  value: string;
  detail: string;
  warn?: boolean;
}
export interface Feet {
  producers: Foot;
  network: Foot;
  queue: Foot;
  handlers: Foot;
  leader: Foot;
  copies: Foot;
  response: Foot;
  /** The message and the size of a batch, beside the crate. */
  batch: { messages: string; size: string } | null;
}

const hot = (busy: number | null) => busy !== null && busy > 0.8;

export function feetOf(m: PathModel, { t, tn }: WriteWords, tight: boolean): Feet {
  const dead = m.mode !== 'full';
  const gauge = (busy: number | null, n: number | null): Foot => {
    if (busy === null) return { value: DASH, detail: n === null ? '' : tn('wr.path.threads', n, { n }) };
    const p = pct(busy * 100);
    if (tight) return { value: p, detail: n === null ? '' : tn('wr.path.ofThreads', n, { n }), warn: hot(busy) };
    return { value: t('wr.path.busy', { p }), detail: n === null ? '' : tn('wr.path.threads', n, { n }), warn: hot(busy) };
  };
  const { producers: pr, queue: q, copies: c } = m;
  const lots = pr.lots === null ? DASH : tn('wr.path.lotsPerSecond', pr.lots, { n: lotsRate(pr.lots) });
  const producers: Foot = dead ? { value: DASH, detail: '' } : { value: lots, detail: pr.throttle === null ? '' : pr.throttle > 0 ? t('wr.path.throttled', { ms: duration(pr.throttle)! }) : t('wr.path.noThrottle') };
  const queue: Foot = dead || q.size === null ? { value: DASH, detail: '' } : { value: t('wr.path.waiting', { n: written(q.size, 0) }), detail: t('wr.path.places', { n: q.max }), warn: q.size > q.max * 0.1 };
  let copies: Foot;
  if (dead) copies = { value: DASH, detail: t('wr.path.copiesUnknown') };
  else if (c.acks === false) copies = { value: t('wr.path.notWaited'), detail: t('wr.path.notWaited.sub') };
  else if (c.waited !== null) {
    const home = c.leader === null || c.others === null ? '' : t('wr.path.lateBy', { leader: duration(c.leader)!, others: c.others < 1 ? t('wr.path.under') : duration(c.others)! });
    copies = { value: t('wr.path.late', { id: c.waited }), detail: home || (c.followers.length > 7 ? tn('wr.path.othersUp', c.followers.length - 1, { n: c.followers.length - 1 }) : ''), warn: c.amber };
  } else if (c.slow || c.long) copies = { value: t('wr.path.slowAll'), detail: c.fetchers === null ? '' : tn('wr.path.fetchers', c.fetchers, { n: c.fetchers }), warn: c.slow };
  else copies = { value: t('wr.path.allUp'), detail: c.acks === null ? '' : t('wr.path.allUp.sub') };
  const batch = dead || pr.messages === null ? null : { messages: tn('wr.path.messages', pr.messages, { n: written(pr.messages, 1, pr.messages % 1 ? 1 : 0) }), size: pr.bytes === null ? '' : t('wr.path.perLot', { size: bytesOf(pr.bytes) }) };
  return {
    producers,
    network: dead ? { value: DASH, detail: '' } : gauge(m.network.busy, m.network.threads),
    queue,
    handlers: dead ? { value: DASH, detail: '' } : gauge(q.busy, q.threads),
    leader: { value: t('wr.path.broker', { id: m.id }), detail: m.mode === 'silent' ? t('wr.path.mute') : dead && m.cpu === null ? '' : t('wr.path.cpu', { p: m.cpu === null ? DASH : pct(m.cpu * 100) }), warn: m.cpu !== null && m.cpu >= 0.9 },
    copies,
    response: { value: t('wr.path.toProducer'), detail: t('wr.path.sameThreads') },
    batch,
  };
}

// ---------- The crate: the places of a batch, the messages it carries ----------
export interface Cell {
  x: number;
  y: number;
  s: number;
  full: boolean;
}
/** A crate of side `c`: one cell per message the batch could carry (`plein`), filled for those it carries (`n`). */
export const crate = (c: number, n: number, plein: number): Cell[] => {
  const shape = crateShape(c, n, plein);
  return shape.cells.map((x) => ({ x: x.x, y: x.y, s: shape.g, full: x.on }));
};

// ---------- The rule of the time ----------
export const RULER = { y: 220, h: 26 };
export interface Seg {
  step: WriteStep;
  ms: number;
  /** The span on the rule. */
  p: number;
  q: number;
  /** Where its ribbon leaves the box of the step. */
  from: number;
  wide: number;
  fault: boolean;
  label: string | null;
  labelX: number;
}
export interface Ruler {
  r0: number;
  r1: number;
  segs: Seg[];
  /** What the segments too small to be named say, and where. */
  small: { text: string; x: number } | null;
  throttle: { x: number; w: number; text: string } | null;
  limit: { x: number; textX: number; text: string; end: boolean } | null;
  usual: { x: number; text: string } | null;
  ticks: { x: number; text: string; end: boolean; start: boolean }[];
  /** The sentence of a rule that is not drawn. */
  silence: string | null;
}

/** The middle of a step, on the larger side of the line of the alert when it cuts the step. */
const away = (p: number, q: number, l: number) => (l <= p + 4 || l >= q - 4 ? (p + q) / 2 : l - p > q - l ? (p + l) / 2 : (l + q) / 2);
const STEP_COLUMN: Record<WriteStep, number> = { queue: 2, leader: 3, copies: 4, response: 5 };

export function rulerOf(m: PathModel, cols: Cols, W: number, words: WriteWords): Ruler {
  const { t, tn } = words;
  const r0 = 14;
  const r1 = W - 14;
  const k = (r1 - r0) / m.max;
  const said = (s: WriteStep) => t(`wr.step.${s}`);
  const none = { r0, r1, segs: [], small: null, throttle: null, limit: null, usual: null, ticks: [] };
  if (m.mode !== 'full') {
    const text = m.mode === 'silent' ? (m.since === null ? t('wr.path.silent', { id: m.id }) : t('wr.path.silentSince', { id: m.id, time: when(m.since / 1000, m.now / 1000) })) : m.mode === 'empty' ? t('wr.path.emptyRuler') : t('wr.path.unknownRuler');
    return { ...none, silence: text };
  }
  const entries = (['queue', 'leader', 'copies', 'response'] as const).flatMap((s) => (m.steps[s] ? [[s, m.steps[s]!] as const] : []));
  // Not one step known: nothing to draw. All of them known and at 0 (Kafka rounds to the millisecond): the rule is drawn, with its marks.
  if (!Object.keys(m.steps).length) return { ...none, silence: t(m.quiet ? 'wr.path.quietRuler' : 'wr.path.noSteps') };
  const limitX = m.limit <= m.max ? r0 + m.limit * k : null;
  let v = 0;
  const segs: Seg[] = entries.map(([step, ms]) => {
    const p = r0 + v * k;
    const q = r0 + (v + ms) * k;
    v += ms;
    const i = STEP_COLUMN[step];
    const wide = q - p > 120;
    return { step, ms, p, q, from: cols.x[i] + 14, wide: cols.w[i] - 28, fault: m.fault === step, label: wide ? `${said(step)}${NB}${duration(ms)}` : null, labelX: away(p, q, limitX ?? -1) };
  });
  const fin = r0 + v * k;
  const small = segs.filter((s) => !s.label);
  let say: string | null = null;
  if (small.length) {
    const under = small.every((s) => s.ms < 1);
    const names = small.map((s) => said(s.step)).join(', ');
    const full = under ? (small.length === segs.length ? t('wr.path.small.all') : t(small.length > 1 ? 'wr.path.small.each' : 'wr.path.small.one', { steps: names })) : small.map((s) => `${said(s.step)} ${duration(s.ms)}`).join(', ');
    // Where the line lacks room: the number of the others, then their sum.
    say = fin + 12 + full.length * 6.2 > r1 ? (under ? tn('wr.path.small.others.under', small.length, { n: small.length }) : tn('wr.path.small.others', small.length, { n: small.length, ms: duration(small.reduce((a, s) => a + s.ms, 0))! })) : full;
  }
  if (!segs.length) say = t('wr.path.small.all');
  // Where the segments leave no room at their right, it is not written: the pointer and the column on the right say it.
  if (say !== null && fin + 12 + say.length * 6.2 > r1) say = null;
  const throttleAt = fin + 12 + (say?.length ?? 0) * 6.2 + 14;
  const throttle = m.producers.throttle !== null && m.producers.throttle > 0 && r1 - throttleAt > 120 ? { x: throttleAt, w: r1 - throttleAt, text: t('wr.path.throttle', { ms: duration(m.producers.throttle)! }) } : null;
  const usualX = m.usual !== null && m.usual <= m.max ? r0 + m.usual * k : null;
  const clear = usualX === null ? r0 + 20 : usualX + 128;
  const step = markStep(m.max);
  const ticks: Ruler['ticks'] = [];
  for (let at = 0; at <= m.max + 0.001; at += step) {
    const x = at === 0 ? r0 : at >= m.max ? r1 : r0 + at * k;
    if (at > 0 && (x - 18 <= clear || (limitX !== null && Math.abs(x - limitX) < 70))) continue;
    ticks.push({ x, text: at ? `${written(at, 0)}${NB}ms` : '0', end: at >= m.max && at > 0, start: at === 0 });
  }
  const end = limitX !== null && limitX > r1 - 60;
  return {
    r0,
    r1,
    segs,
    small: say === null ? null : { text: say, x: fin + 12 },
    throttle,
    limit: limitX === null ? null : { x: limitX, textX: end ? r1 : limitX, text: t('wr.path.alert', { ms: duration(m.limit)! }), end },
    usual: usualX === null ? null : { x: usualX, text: t('wr.path.usual', { ms: duration(m.usual)! }) },
    ticks,
    silence: null,
  };
}

/** The little squares of the followers when there are many: the largest side (9 down to 3) at which all of them fit in the room, and the squares of a row. */
export function grid(n: number, w: number, h: number): { s: number; cols: number } {
  for (let s = 9; s >= 3; s--) {
    const cell = s + 2.5;
    const cols = Math.max(1, Math.floor(w / cell));
    if (cols * Math.max(1, Math.floor(h / cell)) >= n) return { s, cols };
  }
  return { s: 3, cols: Math.max(1, Math.floor(w / 5.5)) };
}
