// What a curve of what waits says under the pointer: the messages not read in the column, and the age of the oldest where the server
// gives it. A column without a figure is said « not measured », never 0.
import { agePaint } from '../../lib/groupDraw';
import { count, span as lasting } from '../../lib/groupSay';
import { t } from '../../lib/i18n';
import { span, type ReadLine, type Reading } from '../../lib/readout';

type Cells = (number | null)[];

/** Under a minute, the oldest unread message is not late. */
const LATE_S = 60;

function ageLine(seconds: number | null | undefined): ReadLine {
  const known = seconds !== null && seconds !== undefined;
  const paint = known ? agePaint(seconds) : 'var(--muted)';
  return { key: 'age', colour: paint, name: t('slist.read.age'), value: !known ? null : seconds < LATE_S ? t('gboard.row.upToDate') : lasting(seconds) };
}

/** `from` and `step` in ms. Without `cells`, the age alone: a bar of heat. */
export const lagRead = (from: number, step: number, ages: Cells, cells?: Cells) => (i: number): Reading => ({
  when: span(from + i * step, step),
  lines: [
    ...(cells ? [{ key: 'lag', colour: 'var(--text)', name: t('slist.read.unread'), value: cells[i] === null || cells[i] === undefined ? null : count(cells[i]!), on: true }] : []),
    ageLine(ages[i]),
  ],
});

/** The reading of a curve or a bar of heat drawn between `x0` and `x1`, its columns sharing `period` from `from`, ms. */
export function lagColumns(x0: number, x1: number, from: number, period: number, ages: Cells, cells?: Cells) {
  const n = (cells ?? ages).length;
  return { n, x0, x1, read: (i: number) => (n ? lagRead(from, period / n, ages, cells)(i) : null) };
}
