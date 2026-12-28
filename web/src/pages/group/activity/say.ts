// What the bands of Activity write: the figures of the six tabs, and their own words on the period.
import { hour } from '../../../lib/groupSay';
import { t, tn } from '../../../lib/i18n';
import type { DayFrame } from './frame';
import { within as withinOf } from './top';

export { count, DASH, date, hour, per, span } from '../../../lib/groupSay';

/** The time of a column of the window. */
export const colTime = (f: DayFrame, i: number) => hour(f.model.win.from + (i + 0.5) * f.model.win.step);

/** « en 24 h », or « depuis 15:10 » when the period was cut. */
export const within = (f: DayFrame): string => withinOf(f.model, { t, tn });
