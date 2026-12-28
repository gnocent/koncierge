// The address of the tab History of a broker, and the translation of the old ones. Pure: no DOM, no router, no clock.

export const TYPES = ['stop', 'config', 'moved', 'isr', 'disk', 'note', 'gesture', 'operation'] as const;
export type Type = (typeof TYPES)[number];

export interface Address {
  /** The id of the change chosen; null: the screen chooses. */
  lu: string | null;
  /** The types shown; all of them when the address names none. */
  show: Type[];
  /** Every neighbour is unfolded. */
  near: boolean;
}

export function readAddress(q: URLSearchParams): Address {
  const lu = q.get('lu') ?? '';
  const named = (q.get('show') ?? '').split(',');
  const show = TYPES.filter((t) => named.includes(t));
  return { lu: lu.startsWith('change:') && lu.length > 7 ? lu.slice(7) : null, show: show.length ? show : [...TYPES], near: q.get('near') === '1' };
}

export const luParam = (id: string | null): string | null => (id ? `change:${id}` : null);

/** null: all of them are shown, the address does not say it. */
export const showParam = (show: readonly Type[]): string | null => (show.length === TYPES.length ? null : TYPES.filter((t) => show.includes(t)).join(','));

/** The types shown once `id` is turned over. `present` are the types that have a pill: when none of them is left, all are shown again
 *  (an absent type has no pill, so it cannot keep the others hidden). */
export function toggled(show: readonly Type[], id: Type, present: readonly Type[]): Type[] {
  const next = show.includes(id) ? show.filter((v) => v !== id) : [...show, id];
  return next.some((v) => present.includes(v)) ? next : [...TYPES];
}

/** What an old address changes to, to be set once when the tab opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const out: Record<string, string | null> = {};
  if (q.get('near') === 'near') out.near = '1';
  if (q.get('view') === 'feed') out.view = null;
  return Object.keys(out).length ? out : null;
}
