// The magnifying glass of a drawing whose components are deep in the screen: the screen gives, for a number (a broker), what a second
// click on it does (`again().next`), and the marks ask for it. Where nothing is given, nothing is shown.
import { getContext, setContext } from 'svelte';
import { nextSaid, type Next } from './again.svelte';

export type Zoom = (id: number) => Next | undefined;
const KEY = Symbol('zoom');

export const provideZoom = (zoom: Zoom) => setContext(KEY, zoom);
export const useZoom = (): Zoom => getContext<Zoom | undefined>(KEY) ?? (() => undefined);
/** The words of its glass, empty where there is none. */
export const zoomWords = (zoom: Zoom, id: number): string => {
  const n = zoom(id);
  return n ? nextSaid(n) : '';
};
