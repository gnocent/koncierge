// What a family says on the axis taken: its figure, the line under it and its short form; and what is wrong with it. Pure.
import { bytes, written } from '../../lib/format.ts';
import type { Family } from '../../lib/api/flow.ts';
import { count, kilo, per, span } from '../../lib/groupSay.ts';
import { estimated } from '../../lib/volume.ts';
import type { Words } from '../topics/top.ts';
import type { Axis } from './address.ts';
import { oldestOf, readOf, type FamilyFact } from './top.ts';

/** A family as the map says it: `grown` in bytes over 24 h, absent when not measured. */
export type SaidFamily = FamilyFact & { bytes_rate?: number; bytes_partial?: boolean; /** What its groups read, in bytes/s. */ read_bytes_rate?: number; read_bytes_partial?: boolean; team?: string; late: number; groups: number; grown?: number; catchup?: Family['catchup']; under_replicated?: number; trouble?: number; pairs?: number; /** What `grown` is measured over: a day, less in a cluster that has not been followed as long. */ over?: string; lag?: number; /** At a date: the bytes are not kept. */ past?: boolean };

export interface Said {
  big: string;
  tone: '' | 'm' | 'ok' | 'warn' | 'bad';
  under: string;
  few: string;
}

/** A family of several topics, and how many of them are late. */
export const topicsLate = (f: SaidFamily, { t, tn }: Words): string => {
  const topics = tn('fboard.top.topics', f.topics, { n: count(f.topics) });
  return f.topics > 1 && f.late ? t('fboard.says.topicsLate', { topics, late: count(f.late) }) : topics;
};

export const DAY = '24 h';
/** Below this share of its size, a family has not moved. */
const STILL = 0.0005;
/** A minute late is said; five are a fault. */
const LATE_S = 60;
const FAULT_S = 300;

export { oldestOf };
export const liveOf = (f: FamilyFact) => (f.readers ?? []).filter((r) => !r.stopped);
export const lateOf = (f: FamilyFact) => f.late_readers ?? liveOf(f).filter((r) => (r.age_s ?? 0) >= FAULT_S).length;
/** What the reads in trouble of a family are: late from five minutes on, as the figures above count them; to watch from one; else stopped. */
export const readsIn = (f: SaidFamily): 'late' | 'watched' | 'halted' =>
  f.late || lateOf(f) ? 'late' : liveOf(f).length && oldestOf(f) >= LATE_S ? 'watched' : 'halted';
/** The share gained over the size it had; undefined without one to start from. */
export const relOf = (f: SaidFamily) => (f.grown !== undefined && f.bytes - f.grown > 0 ? f.grown / (f.bytes - f.grown) : undefined);
export const stillOf = (f: SaidFamily) => {
  const rel = relOf(f);
  return rel === undefined ? f.grown === 0 : Math.abs(rel) < STILL;
};
export const signed = (v: number, of: (v: number) => string) => `${v >= 0 ? '+' : '−'}${of(Math.abs(v))}`;

const times = (v: number) => written(v, v >= 10 ? 0 : v < 0.1 ? 2 : 1);

/** The first word that most names share (`cdc.`), said once; none under two names. */
export function commonPrefix(names: string[]): string {
  const n = new Map<string, number>();
  for (const name of names) {
    const i = name.indexOf('.');
    if (i > 0) n.set(name.slice(0, i + 1), (n.get(name.slice(0, i + 1)) ?? 0) + 1);
  }
  const top = [...n].sort((a, b) => b[1] - a[1])[0];
  return top && top[1] > 1 && top[1] > names.length / 2 ? top[0] : '';
}

/** What enters a family, as words: a floor says so, and what is not measured is not 0. */
/** The mean size of the messages read by its groups; undefined when the bytes of a pair are not known. */
export const readMeanOf = (f: Pick<SaidFamily, 'read' | 'read_bytes_rate' | 'read_bytes_partial'>): number | undefined =>
  f.read && f.read_bytes_rate !== undefined && !f.read_bytes_partial ? f.read_bytes_rate / f.read : undefined;

export function inSaid(f: FamilyFact, { t }: Words): string {
  if (f.rate === undefined) return t('fboard.says.unmeasured');
  const said = t('fboard.top.rate', { v: per(f.rate) });
  return f.rate_partial ? t('fboard.top.atLeast', { v: said }) : said;
}

export function says(f: SaidFamily, axis: Axis, { t, tn }: Words): Said {
  const moved = !stillOf(f);
  const arrow = !moved || f.grown === undefined ? '' : f.grown > 0 ? '↗ ' : '↘ ';
  const delta = f.grown === undefined ? '–' : signed(f.grown, bytes);
  const move = f.grown === undefined ? t('fboard.grownUnmeasured') : moved ? t('fboard.top.grown', { v: delta, d: f.over ?? DAY }) : t('fboard.stable24', { d: f.over ?? DAY });
  const size = bytes(f.bytes);
  const msg = (v: number) => t('fboard.top.rate', { v: per(v) });
  const read = readOf(f);
  const produced = inSaid(f, { t, tn });
  const floor = (s: string) => (read.floor ? t('fboard.top.atLeast', { v: s }) : s);
  switch (axis) {
    case 'size':
      if (f.past) {
        const partitions = tn('fboard.partitions', f.partitions, { n: count(f.partitions) });
        return { big: partitions, tone: '', under: '', few: '' };
      }
      return { big: size, tone: '', under: arrow + move, few: f.grown === undefined ? move : arrow + (moved ? delta : t('fboard.stable')) };
    case 'produced':
      return { big: produced, tone: f.rate === undefined ? 'm' : '', under: f.bytes_rate === undefined ? '' : estimated(f.bytes_rate, f.bytes_partial), few: '' };
    case 'read': {
      if (!liveOf(f).length) return { big: t('fboard.says.nobody'), tone: 'm', under: t('fboard.says.noRead'), few: '' };
      if (read.v === null) return { big: t('fboard.says.unmeasured'), tone: 'm', under: '', few: '' };
      // Without the produced side there is no ratio to say.
      if (f.rate === undefined) return { big: floor(msg(read.v)), tone: '', under: '', few: '' };
      const x = times(read.v / (f.rate || 1));
      const often = floor(t('fboard.says.timesShort', { x }));
      return { big: floor(msg(read.v)), tone: '', under: often, few: often };
    }
    case 'lag': {
      const s = oldestOf(f);
      if (!(f.readers ?? []).length) return { big: t('fboard.says.noReader'), tone: 'm', under: '', few: '' };
      // A reader of unknown age may be late: nothing says the family is on time.
      const blind = f.topic_state === 'unmeasured' || !!f.states?.unmeasured || !!f.age_unknown || liveOf(f).some((r) => r.age_s === undefined);
      if (f.topic_state === 'unmeasured' || (s < LATE_S && blind)) return { big: t('fboard.says.unmeasured'), tone: 'm', under: '', few: '' };
      const big = s < LATE_S ? t('fboard.says.onTime') : span(s);
      const tone = s < LATE_S ? 'ok' : s < FAULT_S ? 'warn' : 'bad';
      // The red of the age says the trouble, the count of unread messages what it is made of.
      const lag = f.lag ?? 0;
      const unread = t('fboard.says.unreadN', { n: lag >= 1e6 ? kilo(lag) : count(lag) });
      return { big, tone, under: unread, few: s < LATE_S ? '' : unread };
    }
  }
}

export function trouble(f: SaidFamily, { t, tn }: Words): string {
  if (f.offline) return tn('fboard.says.offline', f.offline, { n: count(f.offline) });
  const short = f.states?.under_min_isr ?? 0;
  if (f.topic_state === 'under_min_isr') return tn('fboard.says.underIsr', short, { n: count(short) });
  return liveOf(f).length && oldestOf(f) ? t('fboard.says.behind', { d: span(oldestOf(f)) }) : t('fboard.says.unread');
}
