// What the page holds, said on its root: `use:pageMark={'gesture'}` keeps `data-page-gesture` on `<html>` as long as the element is there.
// A rule reads that mark instead of `:has(…)`: over `.contenu > *`, `:has(…)` made every insertion, the bubble of a curve first, style the
// whole page again (138 ms on 96 brokers, 0.1 ms with the mark).
export type PageMark = 'foot' | 'holds' | 'gesture' | 'unknown';

const held = new Map<PageMark, number>();

/** Two elements may carry the same mark while one screen gives way to the next: the last one out takes it off. */
function count(mark: PageMark, by: 1 | -1) {
  const n = (held.get(mark) ?? 0) + by;
  held.set(mark, n);
  document.documentElement.toggleAttribute(`data-page-${mark}`, n > 0);
}

export function pageMark(_: Element, mark: PageMark | false) {
  if (mark) count(mark, 1);
  return {
    update(next: PageMark | false) {
      if (next === mark) return;
      if (next) count(next, 1);
      if (mark) count(mark, -1);
      mark = next;
    },
    destroy() {
      if (mark) count(mark, -1);
    },
  };
}
