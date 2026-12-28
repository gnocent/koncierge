// What the right column of Activity says of the delay of a chosen topic: the age of its oldest unread, and when it is caught up.
// Pure: no Svelte, no DOM, no clock. Words are codes. Times are in seconds.
import type { GroupTopic } from '../../../lib/api/groups';

export interface TopicDelay {
  /** `open`: at least that. */
  age: { s: number; open: boolean } | null;
  /** `keeping`: within a few percent of what is produced, no time is given. */
  catch: { in: number } | 'never' | 'keeping' | null;
}

export function topicDelay(reading: GroupTopic | undefined): TopicDelay {
  const b = reading?.behind;
  const ms = b?.age ?? b?.hi ?? b?.lo;
  const c = reading?.catchup;
  return {
    age: ms === undefined ? null : { s: ms / 1000, open: !!b?.open },
    catch: c?.state === 'eta' && c.eta_ms !== undefined ? { in: c.eta_ms / 1000 } : c?.state === 'never' || c?.state === 'stopped' ? 'never' : c?.state === 'keeping_pace' ? 'keeping' : null,
  };
}
