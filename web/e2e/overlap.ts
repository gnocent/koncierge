// Texts that cover each other (v28, lot 7, step 8): the labels of the Flux and the bars. Runs in the page (`page.evaluate(overlapping)`):
// no import, no closure on Node. It is the proof of flow.spec.ts and the control (g) of the catalogue.

/** The pairs of texts that overlap by more than 3 px both ways: the labels of the nodes of the Flux (name, facts, counter of trouble, note,
 *  value) taken at the extent of their words, and the elements of the bars (the bar of the view and the tabs) taken at their box. */
export function overlapping(): { where: string; a: string; b: string }[] {
  interface Box {
    id: string;
    l: number;
    t: number;
    r: number;
    b: number;
  }
  const TOL = 3;
  const seen = (el: Element) => {
    const r = el.getBoundingClientRect();
    return r.width > 1 && r.height > 1 && el.checkVisibility({ opacityProperty: true, visibilityProperty: true });
  };
  const said = (el: Element) => ((el as HTMLElement).innerText ?? el.textContent ?? '').replace(/\s+/g, ' ').trim().slice(0, 28);
  // The words of an element as they stand: the extent of its text, cut by its own box (what an ellipsis hides is not there).
  const words = (el: Element, id: string): Box | null => {
    if (!seen(el) || !(el.textContent ?? '').trim()) return null;
    const range = document.createRange();
    range.selectNodeContents(el);
    let l = Infinity;
    let t = Infinity;
    let r = -Infinity;
    let b = -Infinity;
    for (const x of range.getClientRects()) {
      if (x.width < 1) continue;
      l = Math.min(l, x.left);
      t = Math.min(t, x.top);
      r = Math.max(r, x.right);
      b = Math.max(b, x.bottom);
    }
    if (l === Infinity) return null;
    const own = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    r = Math.min(r, own.right - (parseFloat(cs.paddingRight) || 0));
    return r - l > 1 ? { id: `${id} « ${said(el)} »`, l, t, r, b } : null;
  };
  const whole = (el: Element, id: string): Box | null => {
    if (!seen(el)) return null;
    const r = el.getBoundingClientRect();
    return { id: `${id} « ${said(el)} »`, l: r.left, t: r.top, r: r.right, b: r.bottom };
  };
  const at = (x: Box) => `${x.id} (x ${Math.round(x.l)}-${Math.round(x.r)}, y ${Math.round(x.t)}-${Math.round(x.b)})`;
  const clash = (boxes: Box[], where: string, out: { where: string; a: string; b: string }[]) => {
    for (let i = 0; i < boxes.length; i++) {
      for (let j = i + 1; j < boxes.length; j++) {
        const a = boxes[i];
        const b = boxes[j];
        if (Math.min(a.r, b.r) - Math.max(a.l, b.l) > TOL && Math.min(a.b, b.b) - Math.max(a.t, b.t) > TOL) out.push({ where, a: at(a), b: at(b) });
      }
    }
  };

  const out: { where: string; a: string; b: string }[] = [];
  const labels: Box[] = [];
  for (const node of document.querySelectorAll('[data-testid^="flow-node-"]')) {
    const id = (node.getAttribute('data-testid') ?? '').replace('flow-node-', '');
    for (const sel of ['.name', '.facts:not(.folded)', '.more', '.trouble', '.note', '.cur', '.nolag']) {
      for (const el of node.querySelectorAll(sel)) {
        const box = sel === '.trouble' ? whole(el, `${id} ${sel}`) : words(el, `${id} ${sel}`);
        if (box) labels.push(box);
      }
    }
  }
  clash(labels, 'flow', out);
  for (const bar of document.querySelectorAll('[data-testid="viewbar"], [data-testid="menu-band"] nav.line')) {
    const boxes: Box[] = [];
    for (const el of bar.children) {
      const box = whole(el, el.getAttribute('data-testid') ?? el.tagName.toLowerCase());
      if (box) boxes.push(box);
    }
    clash(boxes, bar.getAttribute('data-testid') ?? 'tabs', out);
  }
  return out;
}
