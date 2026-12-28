// What History gives the frieze of lanes: the thin lanes of the chronicle, without its cause, and the operations of the list. Pure: the
// words and the clock are given.
import type { Focus, LanesData } from '../../../components/lanes/types';
import type { LanesRead } from '../../../lib/api/chronicle';
import { lanesData, type LaneWords } from '../../events/data.ts';
import { pastLanes } from './lanes.ts';
import type { Row } from './rows.ts';

const NOTHING = { total: null, items: [] };

/** `period`: what is drawn while the chronicle does not answer. The moment is that of the object opened: the cause of the chronicle and
 *  what it ties to it are left to the screen of the events. */
export function friezeData(lanes: LanesRead | null, rows: Row[], focus: Focus | undefined, period: { from: number; to: number }, now: number, past: boolean, words: LaneWords, held?: { text: string; short: string }): LanesData {
  const base: LanesData = lanes
    ? lanesData({ ...lanes, moment: undefined }, now, past, words)
    : { ...period, now, past, gaps: [], lanes: { alerts: NOTHING, events: NOTHING, operations: NOTHING, gestures: NOTHING } };
  const drawn = pastLanes(base, rows, focus);
  // What the operation opened held back: a branch to the lane of the alerts.
  return held && focus ? { ...drawn, expected: { ...held, from: focus.at, to: focus.end ?? focus.to, from_id: focus.id } } : drawn;
}
