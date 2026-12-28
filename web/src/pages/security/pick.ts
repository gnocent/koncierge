// The clicks of the drawings and the table of the ACLs: `open` is what is chosen, a second click narrows the ACLs to it.
import { again } from '../../lib/again.svelte';
import { securityUndo, securityZoom } from '../../lib/zoomOn';

export const secPick = again({ params: ['open'], narrow: securityZoom, widen: securityUndo });
