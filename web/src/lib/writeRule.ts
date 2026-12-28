import type { Closed } from './actions';

/**
 * Why nothing is written from a screen, if nothing is: a reader, a cluster closed to the actions, a past date. A screen that shuts closes its write forms.
 */
export function closedBy(operates: boolean, actions: boolean, at: number | undefined): Closed | null {
  if (!operates) return 'reader';
  if (!actions) return 'readonly';
  return at === undefined ? null : 'past';
}
