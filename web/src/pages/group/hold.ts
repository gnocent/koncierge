// What the page of a consumer group keeps on screen: a reading belongs to one cluster, group and date. Pure.
import type { Etat } from '../../lib/frame.svelte';

/** The reading held, if it is the one asked. */
export const shownFor = <T>(held: { key: string; value: T } | null, key: string): T | null => (held?.key === key ? held.value : null);

/** The pill of a reading that could not be renewed: the level that warns stays, never green. */
export const unsurePill = (pill: Etat): Etat => (pill.niveau === 'ok' ? { ...pill, niveau: 'mute' } : pill);
