// The rights of an account: read in two steps, and what stays on screen when they could not be read again.
import type { SecurityAccess } from '../../lib/api/security';

/** The rights already read stay, told as stale; without any, the failure stands for them. */
export const failedReading = (before: SecurityAccess | null, message: string): { access: SecurityAccess; stale: boolean } =>
  before && before.state !== 'error' ? { access: before, stale: true } : { access: { state: 'error', message } as SecurityAccess, stale: false };

/** The rights held, only if they are those of this account on this cluster: the same name elsewhere is another account. */
export const heldRights = (held: SecurityAccess | null, on: string, cluster: string, principal: string): SecurityAccess | null =>
  on === cluster && held?.principal?.principal === principal ? held : null;

/**
 * What it may do first (`ask(0)`), then how much of it was used, which takes longer. Only a failure of the first leaves the rights
 * of an earlier reading; after it, the rights are of now and the usage alone is not read.
 */
export async function readRights(
  ask: (touches?: 0) => Promise<SecurityAccess>,
  held: SecurityAccess | null,
  show: (access: SecurityAccess, stale: boolean) => void,
  stopped: () => boolean,
): Promise<void> {
  let first: SecurityAccess;
  try {
    first = await ask(0);
  } catch (e) {
    if (stopped()) return;
    console.warn(e);
    const kept = failedReading(held, (e as Error).message);
    show(kept.access, kept.stale);
    return;
  }
  if (stopped()) return;
  show(held?.touches ? { ...first, touches: held.touches, touches_absent: undefined } : first, false);
  try {
    const full = await ask();
    if (!stopped()) show(full, false);
  } catch (e) {
    if (stopped()) return;
    console.warn(e);
    show({ ...first, touches: undefined, touches_absent: 'unread' }, false);
  }
}
