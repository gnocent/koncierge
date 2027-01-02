// The clicks of the drawings and the table of the ACLs: `open` is what is chosen, a second click narrows the ACLs to it.
import { again } from '../../lib/again.svelte';
import { keep } from '../../lib/links';
import { enc, router } from '../../lib/router.svelte';
import { match } from '../../lib/routes';
import { securityUndo, securityZoom } from '../../lib/zoomOn';

const base = again({ params: ['open'], narrow: securityZoom, widen: securityUndo });

/** The page of a team chosen in the drawing by team (`team:<name>`): its page in Organisation; none for « no team » (`-`) and « any account » (`*`). */
function teamPage(lu: string): string | null {
  const name = lu.slice(5);
  const cluster = match(router.path).params.cluster;
  return cluster === undefined || name === '' || name === '-' || name === '*' ? null : keep(`/c/${enc(cluster)}/org`, { tab: 'teams', lu });
}

/** A second click on a team opens its page; everything else goes on as elsewhere. */
export const secPick = {
  ...base,
  pick(lu: string) {
    const page = lu.startsWith('team:') && router.query.get('open') === lu ? teamPage(lu) : null;
    if (page) router.go(page);
    else base.pick(lu);
  },
  opens: (lu: string) => (lu.startsWith('team:') ? router.query.get('open') === lu && teamPage(lu) !== null : base.opens(lu)),
};
