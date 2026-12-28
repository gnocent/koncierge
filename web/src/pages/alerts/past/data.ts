// The period of the history of the alerts and what the frieze of lanes is given for it. Pure: the words and the clock are given.
import type { LanesData } from '../../../components/lanes/types';
import type { AlertHistory } from '../../../lib/api/alerts';
import type { LanesRead } from '../../../lib/api/chronicle';
import { periodRange } from '../../../lib/alerts.ts';
import { lanesData, type LaneWords } from '../../events/data.ts';
import type { Address } from '../address.ts';
import { pastMarks } from './lanes.ts';

/** The bounds of the period (ms): the pill, else the bounds of the address, else the window of the frieze ending at its date. */
export function periodOf(address: Pick<Address, 'since' | 'range'>, win: number, at: number | undefined, now: number, visit: number, utc: boolean): { from: number; to: number } {
  if (address.since) return periodRange(address.since, now, visit, utc);
  if (address.range) return address.range;
  const to = at ?? now;
  return { from: to - win, to };
}

/** A further page of a cut list: an episode comes once, and the summary stays that of the first reading. */
export function withOlder(first: AlertHistory, more: AlertHistory): AlertHistory {
  const had = new Set((first.episodes ?? []).map((e) => e.id));
  return { ...first, episodes: [...(first.episodes ?? []), ...(more.episodes ?? []).filter((e) => !had.has(e.id))], truncated: more.truncated, next: more.next };
}

const NOTHING = { total: null, items: [] };

/** The lane of the alerts is that of the history; the three others, the gaps and the moment are those of the chronicle, when it answers. */
export function friezeData(history: AlertHistory, lanes: LanesRead | null, past: boolean, words: LaneWords): LanesData {
  const now = history.judged_at ?? history.to;
  const base: LanesData = lanes
    ? lanesData(lanes, now, past, words)
    : { from: history.from, to: history.to, now, past, gaps: [], lanes: { alerts: NOTHING, events: NOTHING, operations: NOTHING, gestures: NOTHING } };
  const cause = history.summary?.cause?.episode;
  const items = pastMarks(history.episodes ?? [], [...(lanes?.moment?.episodes ?? []), ...(cause === undefined ? [] : [cause])], now, words);
  return { ...base, lanes: { ...base.lanes, alerts: { total: items.length, items } } };
}
