import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// v34 L2.1 (A7): a node of a small flow draws what fits, and the rest stands in a card at the hover or the focus. The nodes of the
// Flow screen are lines now, each with its bubble (flux.spec.ts, flow.spec.ts).
const node = (page: Page, id: string) => page.getByTestId(`flow-node-${id}`);

test.describe('les flux des brokers et des consommateurs', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page, 'lecteur');
  });

  test('the drawing of Topic > Consumers: no text out of it or over another, a group chosen is detailed', async ({ page }) => {
    await page.goto('/c/demo/t/orders?tab=consumers');
    const drawing = page.getByTestId('topic-consumers');
    await expect(page.getByTestId('consumer-billing')).toBeVisible();
    const boxes = await drawing.evaluate((root) => {
      const svg = root.querySelector('svg:has(text)')!;
      const frame = svg.getBoundingClientRect();
      return [...svg.querySelectorAll('text')].map((e) => { const r = e.getBoundingClientRect(); return { t: e.textContent?.trim().slice(0, 24) ?? '', l: r.left, r: r.right, top: r.top, b: r.bottom, out: r.left < frame.left - 1 || r.right > frame.right + 1 }; }).filter((b) => b.t);
    });
    expect(boxes.length).toBeGreaterThan(3);
    for (let i = 0; i < boxes.length; i++) {
      const a = boxes[i];
      expect(a.out, `${a.t}: out of the drawing`).toBe(false);
      for (const b of boxes.slice(i + 1)) {
        const over = Math.min(a.r, b.r) - Math.max(a.l, b.l) > 1 && Math.min(a.b, b.b) - Math.max(a.top, b.top) > 2;
        expect(over, `${a.t} covers ${b.t}`).toBe(false);
      }
    }
    await page.getByTestId('consumer-billing').click();
    await expect(page.getByTestId('consumers-detail')).toContainText('billing');
  });
});
