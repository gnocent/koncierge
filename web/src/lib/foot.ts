// The box of the links of an object stands at the foot of the column on the right, wherever it is written: the detail that
// holds it scrolls above. Its own wrapper stays where it was, so that what Svelte removes is still in place.
export function toFoot(node: HTMLElement) {
  node.closest('aside')?.querySelector('[data-foot]')?.appendChild(node);
  return { destroy: () => node.remove() };
}
