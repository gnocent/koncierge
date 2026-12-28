// Pure (no router): the specs import it in Node, where the runes of `router.svelte.ts` do not exist.
import { topicPartition } from './topics/address.ts';

/**
 * What a pane of a topic takes along from the address of the pane in view (the date and the window go through `keep`):
 * the partition in Messages and Activity, the marks of the curves in Activity and of the thread in the Résumé, the cut-off `before` in every pane but Activity, the broker everywhere.
 */
export function paneQuery(pane: string, q: URLSearchParams): Record<string, string | undefined> {
  const own = (k: string, on: boolean) => (on ? (q.get(k) ?? undefined) : undefined);
  const onFeed = q.get('tab') === 'activity' && !q.get('view');
  return {
    tab: pane === 'summary' ? undefined : pane,
    broker: own('broker', true),
    partition: pane === 'messages' || pane === 'activity' ? topicPartition(q) : undefined,
    // The reader the thread of the Résumé follows.
    reader: own('reader', pane === 'summary'),
    marks: own('marks', pane === 'activity' || pane === 'summary'),
    // « Just before » goes with Messages and History (v33): kept from anywhere but the feed of Activité.
    before: own('before', !onFeed),
  };
}
