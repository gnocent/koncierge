// What the curve at the foot of a tile says under the pointer: the date of the column, then what is produced, read or left to read.
import { count, per, span as age } from '../../lib/groupSay';
import { TINTS } from '../../lib/groupDraw';
import { t } from '../../lib/i18n';
import { span, type Reading } from '../../lib/readout';
import { inBytes } from '../../lib/volume';
import type { Cells } from '../../lib/fil';

/** `from` and `step` in Unix seconds, as the server gives them. */
export interface FootCurve { cells: Cells; behind?: Cells; from: number; step: number }

/** `mean`: the mean size of the messages counted, which gives the bytes beside them. */
export function footReading(c: FootCurve, axis: 'produced' | 'read' | 'lag', col: number, mean?: number): Reading {
  const v = c.cells[col] ?? null;
  const when = span((c.from + col * c.step) * 1000, c.step * 1000);
  if (axis !== 'lag') {
    const read = axis === 'read';
    return { when, lines: [{ key: 'v', colour: read ? TINTS.read : TINTS.produced, name: t(read ? 'tboard.detail.read' : 'tboard.detail.produced'), value: v === null ? null : t('tboard.top.rate', { v: per(v) }), also: inBytes(v, mean) }] };
  }
  const old = c.behind?.[col] ?? null;
  return {
    when,
    lines: [
      { key: 'v', colour: 'var(--bad)', name: t('tboard.detail.unread'), value: v === null ? null : count(v) },
      ...(c.behind ? [{ colour: 'var(--bad)', name: t('tboard.detail.oldest'), value: old === null ? null : age(old) }] : []),
    ],
  };
}
