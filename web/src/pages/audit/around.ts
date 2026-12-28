// The three thin lanes of the Audit, out of the answer of `/audit/around`: read as the Events screen reads them.
import type { LanesData, Mark } from '../../components/lanes/types';
import type { LanesRead } from '../../lib/api/chronicle';
import type { AuditAround } from '../../lib/api/platform';
import { lanesData as eventsLanes } from '../events/data.ts';
import type { Words } from './data';

/** The three thin lanes, as the Events screen reads them, each thing told with its cluster; what followed the gesture `entry` is tied to it. */
export function aroundLanes(r: AuditAround, past: boolean, words: Words, entry?: number, unread?: boolean) {
  if (unread) {
    const none = { total: null, why: words.t('aub.lane.later'), items: [] };
    return { alerts: none, events: none, operations: none };
  }
  const read = { ...r, moment: undefined, focus: undefined, notes: [], gestures: undefined } as unknown as LanesRead;
  const { alerts, events, operations } = eventsLanes(read, r.to, past, words).lanes;
  const of = (m: Mark, id: string, cluster: string): Mark => ({ ...m, id: `${id}@${cluster}`, title: `${m.title}, ${words.cluster(cluster)}` });
  return {
    events,
    alerts: {
      ...alerts,
      items: alerts.items.map((m, i) => {
        const x = r.alerts[i];
        const link = entry === undefined ? undefined : r.links.find((l) => l.to === 'alert' && l.id === x.id);
        return { ...of(m, m.id, x.cluster), ...(link && { tie: link.link, from: `gesture:${entry}` }) };
      }),
    },
    operations: { ...operations, items: operations.items.map((m, i) => of(m, m.id, r.operations[i].cluster)) },
  };
}
