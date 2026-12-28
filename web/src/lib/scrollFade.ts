// The fade of a box that scrolls: what goes on past an edge melts there, only while there is something left that way. The CSS of the box
// draws it from `data-over` and `data-under` (app.css, `.fades`): a mask, so it takes no click. What gets the focus is brought out of it.

/** As tall as the fade of app.css. */
export const FADE = 24;
/** What goes past the box by no more than this scrolls without a scrollbar: a bar for a few pixels says there is more to read. */
export const SLIGHT = 12;

/** Scrolls the column just enough to show the element whole, clear of the veils; one taller than the column is shown from its top. */
export function reveal(node: HTMLElement, el: Element) {
  const box = node.getBoundingClientRect();
  const at = el.getBoundingClientRect();
  if (at.bottom > box.bottom - FADE) node.scrollTop += Math.min(at.bottom - box.bottom + FADE, at.top - box.top - FADE);
  else if (at.top < box.top + FADE) node.scrollTop -= box.top + FADE - at.top;
}

export function scrollFade(node: HTMLElement) {
  let frame = 0;
  const mark = () => {
    frame = 0;
    // Under half a pixel the browser is rounding: nothing is left to scroll.
    node.toggleAttribute('data-over', node.scrollTop > 0.5);
    const left = node.scrollHeight - node.clientHeight - node.scrollTop;
    node.toggleAttribute('data-under', left > 0.5);
    node.toggleAttribute('data-slight', node.scrollHeight - node.clientHeight <= SLIGHT);
    // No taller than what is left: a few pixels do not veil a whole line.
    node.style.setProperty('--left', `${Math.min(FADE, Math.max(0, Math.ceil(left)))}px`);
  };
  const later = () => (frame ||= requestAnimationFrame(mark));
  const size = new ResizeObserver(later);
  const watch = () => {
    size.disconnect();
    for (const el of [node, ...node.children]) size.observe(el);
    later();
  };
  const changed = new MutationObserver(watch);
  const show = (e: FocusEvent) => {
    if (e.target instanceof Element && e.target.matches(':focus-visible')) reveal(node, e.target);
  };
  node.classList.add('fades');
  node.addEventListener('scroll', later, { passive: true });
  node.addEventListener('focusin', show);
  changed.observe(node, { childList: true });
  watch();
  return {
    destroy() {
      cancelAnimationFrame(frame);
      size.disconnect();
      changed.disconnect();
      node.removeEventListener('scroll', later);
      node.removeEventListener('focusin', show);
    },
  };
}
