// The levels at the foot of the card, each a filter with its count, in both views.
import { num } from '../../lib/format';
import { t, tn } from '../../lib/i18n';
import type { Sev } from './address';
import { LEVELS } from './rows';

/** `holes`: the holes of the collection by level, which the table shows beside the events and the count leaves out. */
export const pillsOf = (counts: Partial<Record<Sev, number>>, sev: Sev[], holes: Partial<Record<Sev, number>> = {}) =>
  LEVELS.filter((l) => counts[l] || holes[l] || sev.includes(l)).map((l) => ({
    id: l,
    texte: t(`evb.pill.${l}`),
    compte: num(counts[l] ?? 0),
    on: sev.includes(l),
    testid: `events-level-${l}`,
    ...(holes[l] ? { bulle: tn('evb.pill.holes', holes[l], { n: num(holes[l]) }) } : {}),
  }));
