import { FADE, reveal } from './scrollFade';

/** How long after a click what appears in the column is still its answer. */
const SOON_MS = 1500;

/** What a button of a column that scrolls opens under it (a question, a short form) is brought in sight: under the fold, its own buttons were
 *  hidden. Too tall for the column, it is marked `data-tall`: the CSS of the column gives it more room for as long as it stays. */
export function inSight(node: HTMLElement) {
  // The button pressed, then the boxes around it, the nearest first.
  let around: Element[] = [];
  let at = 0;
  let frame = 0;
  const pressed = (e: Event) => {
    around = [];
    let el: Element | null = e.target instanceof Element ? e.target.closest('button') : null;
    for (; el && el !== node; el = el.parentElement) around.push(el);
    at = performance.now();
  };
  const changed = new MutationObserver((list) => {
    if (!around.length || performance.now() - at > SOON_MS) return;
    const still = around.find((el) => el.isConnected);
    const added = list.flatMap((m) => [...m.addedNodes]).filter((n): n is HTMLElement => n instanceof HTMLElement && n.isConnected);
    // Under the button that stays; or a form in the place of the button. Anything else that comes is another object, read from its top.
    const made =
      still === around[0]
        ? added.find((n) => !!n.querySelector('button, input, textarea') && !!(still.compareDocumentPosition(n) & Node.DOCUMENT_POSITION_FOLLOWING))
        : added.find((n) => !!still?.contains(n) && (n.matches('form') || !!n.querySelector('form')));
    if (!made) return;
    around = [];
    cancelAnimationFrame(frame);
    frame = requestAnimationFrame(() => {
      if (!made.isConnected) return;
      if (made.offsetHeight > node.clientHeight - 2 * FADE) made.dataset.tall = '';
      frame = requestAnimationFrame(() => reveal(node, made));
    });
  });
  node.addEventListener('click', pressed, true);
  changed.observe(node, { childList: true, subtree: true });
  return {
    destroy() {
      cancelAnimationFrame(frame);
      node.removeEventListener('click', pressed, true);
      changed.disconnect();
    },
  };
}
