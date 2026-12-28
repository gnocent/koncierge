// What the curves of Activity say under the pointer (see lib/readout.ts): the time a column covers, and the lines they share.
import { agePaint } from '../../../lib/groupDraw';
import { count, per, span as duration } from '../../../lib/groupSay';
import { TOP } from '../../../lib/groupDay';
import { t } from '../../../lib/i18n';
import { estimated, inBytes } from '../../../lib/volume';
import { fewest, span, type ReadLine, type Reading } from '../../../lib/readout';
import type { Win } from '../../../lib/fil';
import type { DayFrame } from './frame';
import { sizeOf, type Member, type Size, type Sums } from '../../../lib/groupModel';
import type { Cells } from '../../../lib/fil';

export const when = (win: Win, i: number) => span((win.from + i * win.step) * 1000, win.step * 1000);

export const rate = (v: number | null | undefined) => (v === null || v === undefined ? null : t('gactivity.rate', { v: per(v) }));
/** What a line says of a rate, and its bytes when the size of the messages is known. */
export const said = (v: number | null | undefined, size: Size | null): Pick<ReadLine, 'value' | 'also' | 'bytes'> => ({ value: rate(v), also: inBytes(v, size?.mean, size?.short), bytes: weight(v, size) });
/** A rate in bytes per second; undefined when a part of its messages has no known size. */
const weight = (v: number | null | undefined, size: Size | null): number | undefined =>
  v === null || v === undefined ? undefined : v === 0 ? 0 : size && !size.short ? v * size.mean : undefined;

/** The bytes between two curves in the column `i`, from the messages of each partition: produced and not read or, with `past`, produced where the
 *  position is past the end. undefined when a size is not known; null without the columns of the partitions (a large consumer group). */
function gapBytes(of: Sums, i: number, past: boolean): number | null | undefined {
  if (of.rows.length < of.partitions || of.rows.every((r) => (r.producedCells[i] ?? null) === null)) return null;
  let sum = 0;
  for (const r of of.rows) {
    const v = (r.past > 0 === past ? (r.producedCells[i] ?? 0) : 0) - (past ? 0 : (r.readCells[i] ?? 0));
    if (v && r.mean === undefined) return undefined;
    sum += v * (r.mean ?? 0);
  }
  return sum;
}

/** All the messages of a sum have one size: its partitions say so, or its topics when there are too many of them. */
const oneSize = (of: Sums): boolean => (of.rows.length && of.rows.length >= of.partitions ? of.rows.every((r) => r.mean === of.rows[0].mean) : !!of.sizes?.one);

/** What is between two curves, `v` messages, and their own bytes: not `v` times the mean size of all that is produced, unless there is one
 *  size for all. */
export function gapSaid(v: number, of: Sums, i: number, past = false): Pick<ReadLine, 'value' | 'also'> {
  const bytes = gapBytes(of, i, past);
  if (bytes !== null) return { value: rate(v), also: bytes && bytes > 0 ? estimated(bytes) : undefined };
  const size = oneSize(of) ? sizeOf(of, 'produced', i) : null;
  return { value: rate(v), also: size && !size.short ? inBytes(v, size.mean) : undefined };
}

export const age = (v: number | null | undefined) => (v === null || v === undefined ? null : v < 60 ? t('gactivity.ontime') : duration(v));
const ageColour = (v: number | null | undefined) => (v === null || v === undefined ? 'var(--muted)' : agePaint(v));

/** The age of the oldest unread, under the name it has at the left of the band. */
export const lagLine = (v: number | null | undefined, name = t('gactivity.line.lag'), key?: string): ReadLine => ({ key, colour: ageColour(v), name, value: age(v) });
export const backlogLine = (v: number | null | undefined, ages: number | null | undefined): ReadLine => ({ key: 'lag', colour: ageColour(ages), name: t('gactivity.line.backlog'), value: v === null || v === undefined ? null : count(Math.round(v)) });

/** A band of the drawing under the pointer: its columns, and the rule across the whole drawing. */
export const band = (f: DayFrame, n: number, read: (i: number, aimed?: string) => Reading) => ({ n, x0: f.x.x0, x1: f.x.xe, top: TOP, bottom: f.h - 28, read });

/** A machine: what each of its members reads, six lines at the most, then what is produced for it and what of it is not read.
 *  `of`: what it sums up; `made`: of the topics that can be read; `all`: with those that cannot. */
export const machine = (f: DayFrame, of: Sums, members: Member[], made: Cells, all: Cells = made) => (i: number, aimed?: string): Reading => {
  const known = members.map((m) => m.readCells[i]).filter((v): v is number => v !== null && v !== undefined);
  const sum = known.length ? known.reduce((a, v) => a + v, 0) : null;
  const apart = (low: number | null, high: number | null | undefined) => (low !== null && high !== null && high !== undefined && high - low > 0.002 * Math.max(high, 1) ? high - low : null);
  const unread = apart(sum, made[i]);
  const missing = apart(made[i] ?? null, all[i]);
  const size = sizeOf(of, 'produced', i);
  const sizes = members.map((m) => sizeOf(m, 'read', i));
  const rest: ReadLine[] = [{ colour: 'var(--series-1)', name: t('gactivity.line.produced'), ...said(all[i], size) }];
  if (unread !== null) rest.push({ colour: 'var(--bad)', name: t('gactivity.line.unread'), ...gapSaid(unread, of, i) });
  if (missing !== null) rest.push({ colour: 'var(--muted)', name: t('gactivity.line.missing'), ...gapSaid(missing, of, i, true) });
  const kept = fewest(
    members.map((m, j) => ({ key: m.id, colour: 'var(--series-2)', name: m.label.replace(/^…/, ''), ...said(m.readCells[i], sizes[j]), rank: m.readCells[i] ?? undefined, on: m.id === aimed })),
    6 - rest.length,
  );
  return { when: when(f.model.win, i), lines: [...kept.lines, ...rest], more: missing === null ? kept.more : t('gactivity.tip.missing') };
};
