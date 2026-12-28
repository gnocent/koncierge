// The rows of the view in time: one for each topic, one for each family when they are many, each at its own scale, with what it draws,
// its figure now and the word at the right. Pure: the words are given; the places are the drawing's. A figure not known is a dash.
import { byteUnit, bytes, bytesFit } from '../../lib/format.ts';
import { count, DASH, kilo, part, per, span } from '../../lib/groupSay.ts';
import { meanOf } from '../../lib/volume.ts';
import { RED_STATES } from '../../lib/topicState.ts';
import { familySum, readersUnknown, type SaidFact } from './says.ts';
import type { Words } from './top.ts';

export type TimeAxisKind = 'size' | 'produced' | 'read' | 'lag';
type Cells = (number | null)[];
export type HeatRows = Map<string, { cells: Cells; /** Lag only: the age of the oldest unread message. */ behind?: Cells; /** Growth only: what the row gained (or lost, below 0) over the period. */ mean?: number; /** Growth only: the part of the growth of all the rows that grew, 0 to 1; absent when the row fell. */ share?: number }>;
/** The readings of the period, by topic or by family; an axis reads its own only. */
export type TimeHeat = Partial<Record<'produced' | 'read' | 'size' | 'lag' | 'growth', HeatRows>>;

export type TimeDraw =
  | { kind: 'flows'; up: Cells | null; down: Cells | null; most: number }
  | { kind: 'size'; delta: Cells; lo: number; hi: number; reach: number }
  | { kind: 'lag'; cells: Cells; ages: Cells | null; most: number; late: boolean };

export interface TimeRow {
  /** The name of the topic or of the family: what a click chooses. */
  key: string;
  name: string;
  family: boolean;
  /** Null without a measure over the period. */
  draw: TimeDraw | null;
  value: string;
  tone: '' | 'mute' | 'ok' | 'warn' | 'bad';
  right: string;
  rightTone: 'mute' | 'bad';
  /** The bubble of the line. */
  tip?: string;
  /** The mean size of a message produced and of one read, which give the bytes beside the messages in the bubble of a curve. */
  means?: { produced?: number; read?: number };
  /** Size only: the part of the growth of all the topics that this one holds; absent when it fell or is not known. */
  share?: string;
}

/** Under this share of its size, a topic has not moved. */
const STILL = 0.0002;

export interface Held {
  key: string;
  name: string;
  topics: SaidFact[];
  bytes?: number;
  rate?: number;
  read?: number;
  partial: boolean;
  /** The age of the oldest message not read: the worst of the topics, each judged on its own. */
  age?: number;
  /** A topic of which the age is not known: nothing says that all are on time. */
  blind: boolean;
  /** The mean size of what is produced, and of what is read where it is not the same. */
  mean?: number;
  meanRead?: number;
}

const total = (l: SaidFact[], of: (r: SaidFact) => number | undefined) => (l.some((r) => of(r) !== undefined) ? l.reduce((a, r) => a + (of(r) ?? 0), 0) : undefined);

function hold(key: string, name: string, topics: SaidFact[]): Held {
  // The reader of a topic is its worst, the living ones first: a stopped one counts from a minute behind.
  const ages = topics.flatMap((r) => (r.reader?.age_s !== undefined && (!r.reader.stopped || r.reader.age_s >= 60) ? [r.reader.age_s] : []));
  const blind = topics.some((r) => r.state === 'unmeasured' || (r.reader ? r.reader.age_s === undefined : readersUnknown(r)));
  const mean = meanOf({ rate: total(topics, (r) => r.rate), bytes_rate: total(topics, (r) => r.bytes_rate), bytes_partial: topics.some((r) => !!r.rate && r.bytes_rate === undefined) });
  // What is read is of the size of each topic that is read: the mean is weighed by what each reads, and absent when one of them has no size.
  const reads = topics.filter((r) => (r.read ?? 0) > 0);
  const sizes = reads.map((r) => meanOf({ rate: r.rate, bytes_rate: r.bytes_rate }));
  const meanRead = reads.length && sizes.every((m) => m !== undefined) ? reads.reduce((a, r, i) => a + r.read! * sizes[i]!, 0) / reads.reduce((a, r) => a + r.read!, 0) : undefined;
  return { key, name, topics, blind, mean, meanRead, bytes: total(topics, (r) => r.bytes), rate: total(topics, (r) => r.rate), read: total(topics, (r) => r.read), partial: familySum(topics, 'read').partial, age: ages.length ? Math.max(...ages) : undefined };
}

function families(rows: SaidFact[]): Held[] {
  const by = new Map<string, SaidFact[]>();
  for (const r of rows) {
    const key = r.family ?? r.name;
    const held = by.get(key);
    if (held) held.push(r);
    else by.set(key, [r]);
  }
  // The word that all the families of several topics begin with is said once by the screen.
  const first = new Set([...by].filter(([, l]) => l.length > 1).map(([k]) => k.split('.')[0]));
  const prefix = first.size === 1 ? `${[...first][0]}.` : '';
  return [...by].map(([key, l]) => hold(key, prefix && key.startsWith(prefix) ? key.slice(prefix.length) : key, l));
}

// The quarter of an hour under way is not measured yet: the one before stands for it.
const whole = (l: Cells | undefined): Cells | null => (!l ? null : l.length < 2 ? l : [...l.slice(0, -1), l[l.length - 2]]);
const greatest = (l: Cells | null) => Math.max(0, ...(l ?? []).map((v) => v ?? 0));

export function timeRows({ rows, axis, heat, families: many, words }: { rows: SaidFact[]; axis: TimeAxisKind; heat: TimeHeat; families: boolean; words: Words }): TimeRow[] {
  return timeRowsOf({ held: many ? families(rows) : rows.map((r) => hold(r.name, r.name, [r])), axis, heat, many, words });
}

/** The rows of lines already held: the Families screen holds its own. */
export function timeRowsOf({ held, axis, heat, many, words }: { held: Held[]; axis: TimeAxisKind; heat: TimeHeat; many: boolean; words: Words }): TimeRow[] {
  const { t } = words;
  const down = (a: number | undefined, b: number | undefined) => (b ?? -1) - (a ?? -1);
  const flows = axis === 'produced' || axis === 'read';
  // The sizes are ranked by what they gained, when something did: the one that lost, or is not known, comes after.
  const gain = (h: Held) => heat.growth?.get(h.key)?.mean ?? 0;
  const ranked = axis === 'size' && held.some((h) => (heat.growth?.get(h.key)?.share ?? 0) > 0);
  held.sort((a, b) => (ranked ? down(gain(a), gain(b)) : 0) || (axis === 'lag' ? down(a.age, b.age) : 0) || (axis === 'read' ? down(a.read, b.read) : flows ? down(a.rate, b.rate) : 0) || down(a.bytes, b.bytes) || a.key.localeCompare(b.key));
  const speed = (v: number | undefined) => (v === undefined ? DASH : v >= 1e4 ? kilo(v) : per(v));

  // The sizes are compared with each other: the bubble says each in the unit of the biggest, and in full.
  const fit = bytesFit(held.map((h) => h.bytes));

  return held.map((h): TimeRow => {
    const row: TimeRow = { key: h.key, name: h.name, family: many, means: { produced: h.mean, read: h.meanRead }, draw: null, value: DASH, tone: '', right: '', rightTone: 'mute' };
    const one = many ? undefined : h.topics[0];
    switch (axis) {
      case 'produced':
      case 'read': {
        const up = whole(heat.produced?.get(h.key)?.cells);
        const under = whole(heat.read?.get(h.key)?.cells);
        const most = Math.max(greatest(up), greatest(under));
        if (up || under) row.draw = { kind: 'flows', up, down: under, most };
        row.value = t('tboard.top.rate', { v: speed(axis === 'produced' ? h.rate : h.read) });
        const short = axis === 'read' ? h.partial && h.read !== undefined : h.rate !== undefined && familySum(h.topics, 'produced').partial;
        if (short) row.value = t('tboard.atLeast', { v: row.value });
        const hi = greatest(axis === 'produced' ? up : under);
        const upTo = hi ? t('tboard.time.upTo', { v: speed(hi) }) : '';
        if (one && RED_STATES.includes(one.state) && one.reader && ((one.live_readers ?? 0) > 1 || one.read === undefined)) {
          // What the topic reads is the sum of its readers, or was not measured: it says nothing of the one behind.
          row.rightTone = 'bad';
          row.right = one.reader.age_s === undefined ? upTo : t('tboard.tile.behind', { age: span(one.reader.age_s) });
        } else if (one && RED_STATES.includes(one.state) && one.reader) {
          // A reader that takes about as much as what arrives, or more, is catching up: nothing to alarm about.
          const catching = !!one.read && !!one.rate && one.read >= 0.95 * one.rate;
          row.rightTone = catching ? 'mute' : 'bad';
          const share = one.read && one.rate ? t('tboard.time.readShare', { p: part(one.read, one.rate) }) : t('tboard.time.noLonger');
          row.right = catching ? t('tboard.time.catching', { v: share }) : share;
        } else if (h.topics.some(readersUnknown)) row.right = one ? t('tboard.tile.unmeasured') : upTo;
        else if (one ? !one.live_readers : !!h.rate && h.read !== undefined && !h.partial && h.read / h.rate < 0.01) row.right = t('tboard.tile.nobody');
        else row.right = upTo;
        return row;
      }
      case 'lag': {
        const got = heat.lag?.get(h.key);
        const cells = whole(got?.cells);
        const ages = whole(got?.behind);
        if (cells) {
          row.draw = { kind: 'lag', cells, ages, most: Math.max(1000, greatest(cells)), late: greatest(ages) >= 60 };
          const now = [...cells].reverse().find((v) => v !== null);
          if (now !== undefined && now !== null) row.right = t('tboard.tile.unread', { n: kilo(now) });
        }
        if (one && !one.reader) [row.value, row.tone] = [t(readersUnknown(one) ? 'tboard.tile.unmeasured' : 'tboard.tile.noReader'), 'mute'];
        else if (h.blind && !(h.age !== undefined && h.age >= 60)) [row.value, row.tone] = [t('tboard.tile.unmeasured'), 'mute'];
        else if (h.age === undefined) row.tone = 'mute';
        else [row.value, row.tone] = h.age < 60 ? [t('tboard.tile.onTime'), 'ok'] : [span(h.age), h.age < 300 ? 'warn' : 'bad'];
        return row;
      }
      case 'size': {
        const share = heat.growth?.get(h.key)?.share;
        if (share !== undefined && share > 0) row.share = share < 0.01 ? t('tboard.time.shareLess') : t('tboard.time.share', { v: Math.round(share * 100) });
        if (h.bytes !== undefined) row.tip = `${fit(h.bytes)} · ${count(h.bytes)} ${byteUnit(0)}`;
        const cells = heat.size?.get(h.key)?.cells;
        const first = cells?.find((v) => v !== null);
        if (!cells || first === undefined || first === null) {
          row.value = h.bytes === undefined ? DASH : bytes(h.bytes);
          return row;
        }
        const delta = cells.map((v) => (v === null ? null : v - first));
        const known = delta.filter((v): v is number => v !== null);
        const lo = Math.min(0, ...known);
        const hi = Math.max(0, ...known);
        // The least reach keeps the noise of a still topic flat.
        row.draw = { kind: 'size', delta, lo, hi, reach: Math.max(first * STILL, hi - lo) };
        const gained = known[known.length - 1];
        // A topic that holds a part of the gain has gained: it is not said stable.
        const still = (!gained || Math.abs(gained) < first * STILL) && !row.share;
        row.value = still ? t('tboard.time.stable') : `${gained > 0 ? '+' : gained < 0 ? '−' : ''}${bytes(Math.abs(gained))}`;
        row.tone = still ? 'mute' : '';
        row.right = h.bytes === undefined ? '' : t('tboard.time.over', { v: bytes(h.bytes) });
        return row;
      }
    }
  });
}
