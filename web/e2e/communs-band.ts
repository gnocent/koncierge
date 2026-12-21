import { expect, type Page } from '@playwright/test';

/**
 * The band of six blocks (components/SummaryBand.svelte), as the pages of the overview, the organization and the groups
 * must show it: six tiles of 150 px at least at 1280 px, on one row or on two even rows (criterion 6 of the plan 0.42; the
 * template Band.svelte), a block under the bar of the view, a cut detail with its bubble.
 */
export async function expectSummaryBand(page: Page) {
  await page.setViewportSize({ width: 1280, height: 900 });
  const band = page.getByTestId('summary-band');
  await expect(band).toBeVisible();
  const blocks = band.locator(':scope > *');
  await expect(blocks).toHaveCount(6);
  const boxes = await blocks.evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).map((r) => ({ top: r.top, bottom: r.bottom, left: r.left, right: r.right })));
  const tops = [...new Set(boxes.map((b) => Math.round(b.top)))];
  expect([1, 2], 'one row or two').toContain(tops.length);
  const rows = tops.map((t) => boxes.filter((b) => Math.abs(b.top - t) < 1));
  if (rows.length === 2) expect(rows[0].length, 'two even rows').toBe(rows[1].length);
  for (const [i, b] of boxes.entries()) {
    expect(b.right - b.left, `tile ${i} keeps 150 px`).toBeGreaterThanOrEqual(149.5);
    const prev = boxes[i - 1];
    if (i > 0 && Math.abs(b.top - prev.top) < 1) expect(b.left, `tile ${i} on the right of the previous one`).toBeGreaterThanOrEqual(prev.right - 1);
  }
  // A detail cut by "…" carries its full text in its bubble.
  const cut = await band.locator('[data-testid$="-detail"]').evaluateAll((els) =>
    els.filter((e) => e.scrollWidth > e.clientWidth).map((e) => ({ id: e.getAttribute('data-testid'), tip: e.getAttribute('aria-description') ?? '', text: e.textContent ?? '' })),
  );
  for (const c of cut) expect(c.tip, `the cut detail ${c.id}`).toBe(c.text);
  // Above the bar of the view, not under it: since 0.56 the band comes first under the title line (screen landmarks, adapted to the change).
  const bar = await page.getByTestId('viewbar').first().boundingBox();
  const top = await band.boundingBox();
  if (!bar || !top) throw new Error('the bar of the view or the band is not drawn');
  expect(bar.y, 'the bar of the view under the band').toBeGreaterThanOrEqual(top.y + top.height - 1);
}
