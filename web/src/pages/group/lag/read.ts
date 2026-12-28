// What a curve of lag says under the pointer: the unread messages of the column, then how old the oldest was. Both are a stock, read at
// the end of the step.
import { agePaint } from '../../../lib/groupDraw.ts';
import { count, span as lasting } from '../../../lib/groupSay.ts';
import { t } from '../../../lib/i18n.ts';
import { span, type Reading } from '../../../lib/readout.ts';

/** The colour of an age; an unknown one is grey, a texture cannot colour a ring. */
export const ageColour = (age: number | null | undefined): string => (age === null || age === undefined ? 'var(--muted)' : agePaint(age));

/** An age that is a lower bound says « plus de »: the series of the ends do not reach back to date it. */
const said = (age: number, open: boolean): string => (open ? t('glag.top.over', { d: lasting(age) }) : lasting(age));

/** `win`: in seconds, as the model; `age`: left out where the columns have none. */
export function lagReading(win: { from: number; step: number }, i: number, lag: number | null | undefined, age?: number | null, open = false): Reading {
  const colour = ageColour(age);
  return {
    when: span((win.from + i * win.step) * 1000, win.step * 1000),
    lines: [
      { key: 'lag', colour, name: t('glag.read.unread'), value: lag === null || lag === undefined ? null : `${count(lag)} msg` },
      ...(age === undefined ? [] : [{ colour, name: t('glag.read.oldest'), value: age === null ? null : age ? said(age, open) : t('glag.state.ok') }]),
    ],
  };
}

/** A row of what is up to date: the age of its column, and nothing where it is not measured apart. */
export function calmReading(win: { from: number; step: number }, i: number, age: number | null | undefined, open = false): Reading {
  const value = age === null || age === undefined ? null : age ? said(age, open) : t('glag.state.ok');
  return { when: span((win.from + i * win.step) * 1000, win.step * 1000), lines: [{ colour: ageColour(age), name: t('glag.read.oldest'), value }] };
}
