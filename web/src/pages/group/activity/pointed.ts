// The bubble of a curve: it says the column under the pointer (`say`), and `still` when the pointer does not tell one.
import { hideTip, showTip } from '../../../lib/tip';

export interface Pointed { x0: number; x1: number; n: number; say: (i: number) => string }

export function pointed(node: SVGElement, p: Pointed) {
  let now = p;
  const move = (e: PointerEvent) => {
    const left = node.ownerSVGElement?.getBoundingClientRect().left ?? 0;
    const i = Math.floor(((e.clientX - left - now.x0) / (now.x1 - now.x0 || 1)) * now.n);
    showTip(node, now.say(Math.max(0, Math.min(now.n - 1, i))));
  };
  const out = () => hideTip(node);
  node.addEventListener('pointermove', move);
  node.addEventListener('pointerleave', out);
  return {
    update: (next: Pointed) => (now = next),
    destroy: () => {
      out();
      node.removeEventListener('pointermove', move);
      node.removeEventListener('pointerleave', out);
    },
  };
}
