import { test, expect } from '@playwright/test';
import { hasLine2, screenPaths } from './frame-helpers';
import { login } from './helpers';

// The sticky stack of the frame, on every address of the table: line 1, line 2 when there is one, the header of the screen, the column on the right, the foot.
// Read in the computed `top` and in the boxes at rest (no scroll, no wait): the sums are made in one place (app.css).
test.describe('the sticky stack of the frame', () => {
  test.use({ viewport: { width: 1500, height: 900 } });

  for (const p of screenPaths()) {
    test(`${p.path} (${p.id}, ${p.compte}): each element sticks where the one above ends`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      // The assistant to add a cluster is a full-screen page (v0.58): of the stack it has line 1 only, and starts under it.
      if (p.id === 'assistant-cluster') {
        await expect(page.getByTestId('wizard-page')).toHaveCount(1);
        await expect(page.getByTestId('menu-band')).toHaveCount(0);
        await expect(page.getByTestId('foot')).toHaveCount(0);
        const line1 = (await page.locator('header.ln1').boundingBox())!;
        const wizard = (await page.getByTestId('wizard-page').boundingBox())!;
        expect(line1.y).toBeCloseTo(0, 0);
        expect(wizard.y).toBeGreaterThanOrEqual(line1.y + line1.height - 1);
        return;
      }
      await expect(page.getByTestId('screen')).toHaveCount(1);
      await expect(page.getByTestId('side-panel')).toHaveCount(1);
      await expect(page.getByTestId('menu-band')).toHaveCount(hasLine2(p) ? 1 : 0);
      await expect(page.getByTestId('foot')).toHaveCount(p.cluster ? 1 : 0);
      const m = await page.evaluate(() => {
        const box = (el: Element | null) => (el ? el.getBoundingClientRect() : null);
        const top = (el: Element | null) => (el ? parseFloat(getComputedStyle(el).top) : NaN);
        const q = (id: string) => document.querySelector(`[data-testid="${id}"]`);
        const ln1 = box(document.querySelector('header.ln1'))!;
        const band = q('menu-band');
        const head = document.querySelector('[data-testid="screen"] .entete')!;
        const side = q('side-panel')!;
        const foot = q('foot');
        return {
          ln1Bottom: ln1.bottom,
          band: band ? { top: top(band), rectTop: band.getBoundingClientRect().top, bottom: band.getBoundingClientRect().bottom } : null,
          headTop: top(head),
          headBottom: head.getBoundingClientRect().bottom,
          sideTop: top(side),
          sideBottom: top(side) + parseFloat(getComputedStyle(side).height),
          floor: foot ? foot.getBoundingClientRect().top : window.innerHeight,
        };
      });
      const near = (a: number, b: number, what: string) => expect.soft(Math.abs(a - b), `${what}: ${a} against ${b}`).toBeLessThanOrEqual(1);
      if (m.band) {
        near(m.band.top, m.ln1Bottom, 'line 2 sticks where line 1 ends');
        near(m.band.rectTop, m.ln1Bottom, 'line 2 starts where line 1 ends');
      }
      near(m.headTop, m.band ? m.band.bottom : m.ln1Bottom, 'the header sticks where line 2 (else line 1) ends');
      near(m.sideTop, m.headBottom, 'the column sticks where the header ends');
      near(m.sideBottom, m.floor, 'the column stops at the foot (else at the bottom of the window)');
    });
  }
});
