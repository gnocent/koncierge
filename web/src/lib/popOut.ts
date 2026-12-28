// A box hung from its button, fixed to the window in the top layer: no list, panel or blurred column around the button cuts it or
// holds it (a plain `position: fixed` stays inside an ancestor with a `backdrop-filter`). It follows its button at each scroll.
const EDGE = 8;
const GAP = 6;

export function popOut(node: HTMLElement, anchor: HTMLElement, { leftward = false, upward = false }: { leftward?: boolean; upward?: boolean }): { destroy(): void } {
  node.popover = 'manual';
  node.showPopover();
  node.classList.add('out');
  const place = () => {
    const a = anchor.getBoundingClientRect();
    const width = document.documentElement.clientWidth;
    const w = node.offsetWidth;
    node.style.left = `${Math.max(EDGE, Math.min(leftward ? a.left : a.right - w, width - w - EDGE))}px`;
    node.style.right = 'auto';
    node.style.top = upward ? 'auto' : `${a.bottom + GAP}px`;
    node.style.bottom = upward ? `${window.innerHeight - a.top + GAP}px` : 'auto';
    node.style.maxHeight = `${(upward ? a.top : window.innerHeight - a.bottom) - GAP - EDGE}px`;
  };
  place();
  window.addEventListener('scroll', place, true);
  window.addEventListener('resize', place);
  return {
    destroy() {
      window.removeEventListener('scroll', place, true);
      window.removeEventListener('resize', place);
    },
  };
}
