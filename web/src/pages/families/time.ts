// The rows of the families in time: the lines and the curves are those of the topics (pages/topics/time.ts), on the period of the foot of the page.
// What is the families' own: the families beyond the room are added up in one line (the worst for an age), the chosen one keeps its line, and the
// figure and the word of a flow or of a lag follow their rules (an age worst of all, a reading not measured, a floor, no reader). Pure.
import { bytes } from '../../lib/format.ts';
import { kilo, per, span } from '../../lib/groupSay.ts';
import { estimated, meanOf } from '../../lib/volume.ts';
import { timeRowsOf, type Held, type HeatRows, type TimeAxisKind, type TimeHeat, type TimeRow } from '../topics/time.ts';
import type { Words } from '../topics/top.ts';
import type { Axis } from './address.ts';
import { liveOf, oldestOf, readMeanOf, type SaidFamily } from './says.ts';
import { readOf } from './top.ts';

/** The readings of the period to ask for, by axis: a size also asks for what each gained. */
export const bysOf = (axis: Axis): (TimeAxisKind | 'growth')[] => (axis === 'produced' || axis === 'read' ? ['produced', 'read'] : axis === 'size' ? ['size', 'growth'] : ['lag']);

/** Lines that hold in the drawing, the others included. */
export const MAX_ROWS = 27;

function held(f: SaidFamily, key: string, name: string): Held {
  const read = readOf(f).v ?? undefined;
  const blind = f.topic_state === 'unmeasured' || !!f.states?.unmeasured || !!f.age_unknown || liveOf(f).some((r) => r.age_s === undefined);
  return {
    key, name, topics: [], blind, bytes: f.past ? undefined : f.bytes, rate: f.rate, read, partial: !!f.read_partial, age: f.readers?.length ? oldestOf(f) : undefined,
    mean: meanOf(f), meanRead: readMeanOf(f),
  };
}

type HeatRow = HeatRows extends Map<string, infer R> ? R : never;
const known = (l: (number | null)[]) => l.filter((v): v is number => v !== null);
/** Column by column: added up, or the worst. */
function fold(lines: ((number | null)[] | undefined)[], worst: boolean): (number | null)[] | undefined {
  const some = lines.filter((l): l is (number | null)[] => !!l);
  if (!some.length) return undefined;
  return Array.from({ length: Math.max(...some.map((l) => l.length)) }, (_, i) => {
    const v = known(some.map((c) => c[i] ?? null));
    return !v.length ? null : worst ? Math.max(...v) : v.reduce((a, x) => a + x, 0);
  });
}
function foldRows(rows: HeatRow[]): HeatRow {
  const sum = (of: (r: HeatRow) => number | undefined) => (rows.some((r) => of(r) !== undefined) ? rows.reduce((a, r) => a + (of(r) ?? 0), 0) : undefined);
  const out: HeatRow = { cells: fold(rows.map((r) => r.cells), false) ?? [] };
  const behind = fold(rows.map((r) => r.behind), true);
  if (behind) out.behind = behind;
  const [mean, share] = [sum((r) => r.mean), sum((r) => r.share)];
  if (mean !== undefined) out.mean = mean;
  if (share !== undefined) out.share = share;
  return out;
}

export function familyLines({ families, axis, heat, chosen, prefix, words }: { families: SaidFamily[]; axis: Axis; heat: TimeHeat; chosen: string | undefined; prefix: string; words: Words }): TimeRow[] {
  const { t, tn } = words;
  const name = (f: SaidFamily) => (f.name.startsWith(prefix) ? f.name.slice(prefix.length) : f.name);
  const make = (list: Held[], h: TimeHeat) => timeRowsOf({ held: list, axis, heat: h, many: true, words });
  const order = make(families.map((f) => held(f, f.name, name(f))), heat).map((r) => r.key);
  const first = families.length > MAX_ROWS ? MAX_ROWS - 1 : families.length;
  const byName = new Map(families.map((f) => [f.name, f]));
  let kept = order.slice(0, first).map((n) => byName.get(n)!);
  let others: SaidFamily[] = [];
  if (families.length > MAX_ROWS) {
    // The chosen one keeps its line.
    const c = families.find((f) => f.name === chosen);
    if (c && !kept.includes(c)) kept = [...kept.slice(0, -1), c];
    others = families.filter((f) => !kept.includes(f));
  }
  const byKey = new Map(kept.map((f) => [f.name, f]));
  let list = kept.map((f) => held(f, f.name, name(f)));
  let folded = heat;
  let all: SaidFamily | undefined;
  if (others.length) {
    const sum = (of: (f: SaidFamily) => number | undefined) => (others.every((f) => of(f) === undefined) ? undefined : others.reduce((a, f) => a + (of(f) ?? 0), 0));
    const states: NonNullable<SaidFamily['states']> = {};
    for (const f of others) {
      for (const [k, v] of Object.entries(f.states ?? (f.topic_state === 'unmeasured' ? { unmeasured: f.topics } : {})) as [keyof typeof states, number][]) states[k] = (states[k] ?? 0) + v;
    }
    all = {
      name: '', topics: sum((f) => f.topics)!, partitions: sum((f) => f.partitions)!, bytes: sum((f) => f.bytes)!, offline: sum((f) => f.offline)!,
      rate: sum((f) => f.rate), rate_partial: others.some((f) => f.rate === undefined || f.rate_partial), read: sum((f) => f.read)!, read_partial: others.some((f) => f.read_partial),
      bytes_rate: sum((f) => f.bytes_rate), bytes_partial: others.some((f) => (f.rate !== 0 && f.bytes_rate === undefined) || f.bytes_partial),
      read_bytes_rate: sum((f) => f.read_bytes_rate), read_bytes_partial: others.some((f) => (f.read !== 0 && f.read_bytes_rate === undefined) || f.read_bytes_partial),
      oldest_age_s: Math.max(0, ...others.map(oldestOf)), lag: sum((f) => f.lag), grown: others.every((f) => f.grown !== undefined) ? sum((f) => f.grown) : undefined,
      // Each family has judged its own age above: the stopped readers must not be weighed again, mixed.
      readers: others.flatMap((f) => (f.readers ?? []).map((r) => (r.stopped ? { ...r, age_s: undefined } : r))),
      topic_state: others.every((f) => f.topic_state === 'unmeasured') ? 'unmeasured' : 'ok', past: others.every((f) => f.past), states, age_unknown: others.some((f) => f.age_unknown), late: sum((f) => f.late) ?? 0, groups: 0,
    };
    byKey.set('', all);
    list = [...list, held(all, '', tn('fboard.time.others', others.length, { n: others.length }))];
    const names = new Set(others.map((f) => f.name));
    // What they gained is drawn and said only when each of them is measured from the start to the end of the period.
    const whole = others.every((f) => {
      const c = heat.size?.get(f.name)?.cells;
      return !!c && c[0] != null && c.slice(-2).some((v) => v != null);
    });
    // The lines of the others are one, added up; none when none of them has a reading.
    folded = Object.fromEntries(
      Object.entries(heat).map(([k, rows]) => {
        const mine = [...rows].filter(([n]) => names.has(n)).map(([, r]) => r);
        const said = mine.length && (whole || (k !== 'size' && k !== 'growth'));
        return [k, new Map([...rows].filter(([n]) => !names.has(n)).concat(said ? [['', foldRows(mine)]] : []))];
      }),
    ) as TimeHeat;
  }
  // The line of the others is the last, whatever it adds up to.
  const lines = make(list, folded).sort((a, b) => Number(a.key === '' && !!all) - Number(b.key === '' && !!all));
  // Several families added up: a sum that misses one of them is a floor.
  const floor = (of: (q: SaidFamily) => boolean) => (others.length && others.some(of) ? '≥ ' : '');
  for (const row of lines) {
    const f = byKey.get(row.key)!;
    const isOthers = row.key === '' && !!all;
    if (axis === 'produced' || axis === 'read') {
      const read = readOf(f);
      row.rightTone = 'mute';
      row.right = '';
      if (axis === 'produced') {
        row.tone = '';
        row.value = f.rate === undefined ? t('fboard.says.unmeasured') : f.rate_partial ? t('fboard.top.atLeast', { v: t('fboard.top.rate', { v: per(f.rate) }) }) : t('fboard.top.rate', { v: per(f.rate) });
        // The column holds one rate: the bytes are said on hover.
        if (f.bytes_rate !== undefined) row.tip = estimated(f.bytes_rate, f.bytes_partial);
      } else if (!liveOf(f).length) [row.value, row.tone] = [t('fboard.says.nobody'), 'mute'];
      else if (read.v === null) [row.value, row.tone] = [t('fboard.says.unmeasured'), 'mute'];
      else {
        const said = t('fboard.top.rate', { v: per(read.v) });
        [row.value, row.tone] = [read.floor ? t('fboard.top.atLeast', { v: said }) : said, ''];
      }
      const main = row.draw?.kind === 'flows' ? (axis === 'produced' ? row.draw.up : row.draw.down) : null;
      const k = main ? known(main) : [];
      if (k.length) row.right = t('fboard.time.range', { lo: per(Math.min(...k)), hi: per(Math.max(...k)) });
      else if (axis === 'read' && !liveOf(f).length) row.right = t('fboard.time.noReader');
    } else if (axis === 'lag') {
      const live = liveOf(f);
      const s = oldestOf(f);
      const blind = f.topic_state === 'unmeasured' || !!f.states?.unmeasured || !!f.age_unknown || live.some((r) => r.age_s === undefined);
      row.right = '';
      if (!(f.readers ?? []).length) [row.value, row.tone] = [t('fboard.says.noReader'), 'mute'];
      else if (f.topic_state === 'unmeasured' || (s < 60 && blind)) [row.value, row.tone] = [t('fboard.says.unmeasured'), 'mute'];
      else [row.value, row.tone] = s < 60 ? [t('fboard.says.onTime'), 'ok'] : [span(s), s < 300 ? 'warn' : 'bad'];
      if (f.lag !== undefined && (f.readers ?? []).length && row.value !== t('fboard.says.unmeasured')) row.right = t('fboard.time.unread', { n: (isOthers ? floor((q) => q.lag === undefined && (!!q.readers?.length || q.topic_state === 'unmeasured')) : '') + kilo(f.lag) });
    }
  }
  return lines;
}
