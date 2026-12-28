// What a day of production says under the pointer: the messages of the step; a step that was not collected is not zero.
import { num } from '../../lib/format';
import { span, type Reading } from '../../lib/readout';
import type { Day } from '../../pages/messages/read/what';

export const dayRead = (d: Day, name: string) => (i: number): Reading => {
  const v = d.total[i];
  return { when: span(d.from + i * d.step, d.step), lines: [{ key: 'produced', colour: 'var(--series-1)', name, value: v === null || v === undefined ? null : num(v), on: true }] };
};
