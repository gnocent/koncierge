// Readable tooltips: one bubble for the whole application, shown
// at once on hover or keyboard focus, in a normal font size and on several
// lines. Usage: <span use:tip={text}>…</span>. The native title attribute
// is small, slow to appear and cannot be styled.

import { marks } from './i18n';

let bubble: HTMLDivElement | null = null;
let owner: Element | null = null;

function ensure(): HTMLDivElement {
  if (!bubble) {
    bubble = document.createElement('div');
    bubble.className = 'tip-bubble';
    bubble.setAttribute('role', 'tooltip');
    bubble.id = 'tip-bubble';
    document.body.appendChild(bubble);
    addEventListener('scroll', follow, true);
    // Capture: heard even when something else takes the press (`keys`). The bubble of a focus alone takes none.
    addEventListener('keydown', (e) => e.key === 'Escape' && hide(), true);
  }
  return bubble;
}

function hide() {
  if (bubble) bubble.style.display = 'none';
  owner = null;
}

// A scroll hides the bubble, unless its element is still under the pointer or holds the focus: the scroll that
// brings a hovered or focused element into view comes after its mouseenter or focus, and must not take its
// bubble away. The bubble then moves with the element.
function follow() {
  if (bubble && owner && owner.matches(':hover, :focus') && bubble.textContent) show(owner, bubble.textContent);
  else hide();
}

function show(node: Element, text: string) {
  const b = ensure();
  // A panel open in the top layer would cover a bubble left in the body.
  const host = node.closest(':popover-open') ?? document.body;
  if (b.parentElement !== host) host.appendChild(b);
  b.textContent = marks(text);
  b.style.display = 'block';
  owner = node;
  // Below the element, centred; above when there is no room; kept on screen.
  const r = node.getBoundingClientRect();
  const w = b.offsetWidth;
  const h = b.offsetHeight;
  const gap = 8;
  let left = r.left + r.width / 2 - w / 2;
  left = Math.max(gap, Math.min(left, innerWidth - w - gap));
  let top = r.bottom + gap;
  if (top + h > innerHeight - gap && r.top - h - gap > 0) top = r.top - h - gap;
  b.style.left = `${left}px`;
  b.style.top = `${top}px`;
}

/** Shows `text` in the bubble for `node` at once: a reading that follows the pointer. An empty text hides the bubble of `node`. */
export function showTip(node: Element, text: string) {
  if (text) show(node, text);
  else hideTip(node);
}

/** Hides the bubble when `node` holds it. */
export function hideTip(node: Element) {
  if (owner === node) hide();
}

/** Svelte action: shows text in the tooltip bubble on hover and focus. */
export function tip(node: Element, text: string | undefined | null) {
  let current = text ?? '';
  const enter = () => current && show(node, current);
  const leave = () => owner === node && hide();
  node.addEventListener('mouseenter', enter);
  node.addEventListener('mouseleave', leave);
  node.addEventListener('focus', enter);
  node.addEventListener('blur', leave);
  const describe = () => {
    if (current) node.setAttribute('aria-description', current);
    else node.removeAttribute('aria-description');
  };
  describe();
  return {
    update(t: string | undefined | null) {
      current = t ?? '';
      describe();
      if (owner === node) {
        if (current) show(node, current);
        else hide();
      }
    },
    destroy() {
      node.removeEventListener('mouseenter', enter);
      node.removeEventListener('mouseleave', leave);
      node.removeEventListener('focus', enter);
      node.removeEventListener('blur', leave);
      if (owner === node) hide();
    },
  };
}
