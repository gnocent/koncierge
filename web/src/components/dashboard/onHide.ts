import { hideReading } from '../../lib/readout';

/** Svelte action for a drawing that marks what it reads: `hide` runs when the white bubble leaves it, and the bubble goes with the drawing. */
export function onHide(node: Element, hide: () => void) {
  let run = hide;
  const heard = () => run();
  node.addEventListener('readouthide', heard);
  return {
    update: (next: () => void) => void (run = next),
    destroy() {
      node.removeEventListener('readouthide', heard);
      hideReading(node);
    },
  };
}
