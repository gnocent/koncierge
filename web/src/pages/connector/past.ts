// One connector as it was at a past date: its states from the history of the journal; what only today's reading knows is absent.
// Pure: no Svelte, no DOM, no clock. `to`: the date of the view, Unix ms.
import type { Connector } from '../../lib/api/ecosystem';
import type { Lane } from '../../lib/connectHistory';
import { HOLDS, laneOf } from './activity.ts';

export function asOf(c: Connector, lanes: Lane[], to: number): Connector {
  const at = (l: Lane) => laneOf(l, to).state ?? '';
  const own = lanes.find((l) => l.task === undefined);
  // A task retired before the date has a lane, but no stretch that reaches it.
  const tasks = lanes.filter((l) => l.task !== undefined && (l.segs.at(-1)?.to ?? 0) >= to - HOLDS).map((l) => ({ id: l.task!, state: at(l) }));
  return {
    ...c,
    // The lane says failed for a failed task too: the connector has its own state.
    state: own && at(own) ? (own.segs.at(-1)!.own ?? at(own)) : '',
    tasks,
    task_states: { FAILED: tasks.filter((x) => x.state === 'FAILED').length },
    worker: '–',
    trace: undefined,
    causes: [],
    failed_since: undefined,
    failures_7d: 0,
    flows: [],
    sink: undefined,
    behind_ms: undefined,
    dlq: undefined,
    outside: undefined,
  };
}
