import { expect, type Page } from '@playwright/test';

/**
 * The band of six blocks (components/SummaryBand.svelte), as the pages of the overview, the organization and the groups
 * must show it: six blocks on one line at 1280 px, a block under the bar of the view, a cut detail with its bubble.
 */
export async function expectSummaryBand(page: Page) {
  await page.setViewportSize({ width: 1280, height: 900 });
  const band = page.getByTestId('summary-band');
  await expect(band).toBeVisible();
  const blocks = band.locator(':scope > *');
  await expect(blocks).toHaveCount(6);
  const boxes = await blocks.evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).map((r) => ({ top: r.top, bottom: r.bottom, left: r.left, right: r.right })));
  for (const [i, b] of boxes.entries()) {
    expect(Math.abs(b.top - boxes[0].top), `block ${i} on the line of the first`).toBeLessThan(1);
    if (i > 0) expect(b.left, `block ${i} on the right of the previous one`).toBeGreaterThanOrEqual(boxes[i - 1].right - 1);
  }
  // A detail cut by "…" carries its full text in its bubble.
  const cut = await band.locator('[data-testid$="-detail"]').evaluateAll((els) =>
    els.filter((e) => e.scrollWidth > e.clientWidth).map((e) => ({ id: e.getAttribute('data-testid'), tip: e.getAttribute('aria-description') ?? '', text: e.textContent ?? '' })),
  );
  for (const c of cut) expect(c.tip, `the cut detail ${c.id}`).toBe(c.text);
  // Under the bar of the view, not above it.
  const bar = await page.getByTestId('viewbar').first().boundingBox();
  const top = await band.boundingBox();
  if (!bar || !top) throw new Error('the bar of the view or the band is not drawn');
  expect(top.y, 'the band under the bar of the view').toBeGreaterThanOrEqual(bar.y + bar.height - 1);
}
