import { untrack } from 'svelte';
import type { Attachment } from 'svelte/attachments';

// The inner size of a box (padding in, scrollbars out, as `clientWidth` and `clientHeight`), rounded down from its real size. At a
// fractional density (Windows at 150 %) a box is 1132.67 px wide and `clientWidth` says 1133: a drawing of that width overflows the box and
// brings a scrollbar, which takes 10 px and brings the other one.
const down = (x: number) => Math.max(0, Math.floor(x + 0.01));

/** `{@attach room((w, h) => …)}`, in place of `bind:clientWidth` and `bind:clientHeight`. */
export function room(set: (w: number, h: number) => void): Attachment<HTMLElement> {
  return (el) => {
    const give = (w: number, h: number) => untrack(() => set(down(w), down(h)));
    const pad = (c: CSSStyleDeclaration, a: 'Left' | 'Right' | 'Top' | 'Bottom') => parseFloat(c[`padding${a}`]) || 0;
    const bar = (whole: number, inner: number, borders: number) => {
      const x = whole - inner - borders;
      return x >= 3 ? x : 0;
    };
    // At the mount, before the observer speaks: the box less its borders and its scrollbars.
    const c = getComputedStyle(el);
    const bw = parseFloat(c.borderLeftWidth) + parseFloat(c.borderRightWidth);
    const bh = parseFloat(c.borderTopWidth) + parseFloat(c.borderBottomWidth);
    const r = el.getBoundingClientRect();
    give(r.width - bw - bar(el.offsetWidth, el.clientWidth, bw), r.height - bh - bar(el.offsetHeight, el.clientHeight, bh));
    const watch = new ResizeObserver((entries) => {
      const e = entries[entries.length - 1];
      const s = getComputedStyle(el);
      give(e.contentRect.width + pad(s, 'Left') + pad(s, 'Right'), e.contentRect.height + pad(s, 'Top') + pad(s, 'Bottom'));
    });
    watch.observe(el);
    return () => watch.disconnect();
  };
}
