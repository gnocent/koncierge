// The height of each section block of the list at the left, from the top of the drawing beside it: what the lanes of the history and the
// ribbons of the export start from. A block that stands above the drawing, on a narrow screen, gives none; the file is `file`.
export function blockCenters(root: HTMLElement, box: HTMLElement): Record<string, number> {
  const { top, left } = box.getBoundingClientRect();
  const out: Record<string, number> = {};
  for (const el of root.querySelectorAll<HTMLElement>('[data-section], [data-testid="settings-nav-bootstrap"]')) {
    const r = el.getBoundingClientRect();
    if (r.height && r.right <= left) out[el.dataset.section ?? 'file'] = r.top + r.height / 2 - top;
  }
  return out;
}
