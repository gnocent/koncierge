// The bar of a family, in floors: one floor for each topic up to six, one plain bar beyond. Red at the top: its topics read late or
// left, as many floors as they are up to six, their share of the bar beyond. Pure.
import type { FamilyFact } from './top.ts';

const FLOORS = 6;

export interface Bar {
  /** The floors of the same height; 1 is a plain bar. */
  floors: number;
  /** The part of the height that is red, from the top. */
  red: number;
}

export function barOf(f: Pick<FamilyFact, 'topics' | 'late' | 'states'>): Bar {
  const topics = Math.max(1, f.topics);
  const red = Math.min(topics, Math.max(f.late ?? 0, (f.states?.late ?? 0) + (f.states?.abandoned ?? 0)));
  return { floors: topics > FLOORS ? 1 : topics, red: red / topics };
}
