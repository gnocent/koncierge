import { test, expect } from '@playwright/test';
import { hasLine2, screenPaths, TWO_LINE_HEADER } from './frame-helpers';
import { login } from './helpers';

// The height where the content starts, on every address of the table, at 1500 px (the header on one line). It is the bottom of the header at rest
// (page not scrolled) plus the top padding of `.contenu`, and it is the constant of its group: with line 2, line 1 + line 2 + the header + one step (140 px);
// without, 108 px. 160 px at most; the first element of the content has no margin over it.
test.describe('the height where the content starts', () => {
  test.use({ viewport: { width: 1500, height: 900 } });

  for (const p of screenPaths()) {
    test(`${p.path} (${p.id}, ${p.compte}): the content starts at the constant of its group`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      // The assistant to add a cluster is a full page without the frame of the screens (no header, no constant): what holds of the rule there.
      if (p.id === 'assistant-cluster') {
        const first = page.getByTestId('wizard-page').locator(':scope > *').first();
        await expect(first).toBeVisible();
        const at = await first.evaluate((e) => ({ top: e.getBoundingClientRect().top + window.scrollY, margin: parseFloat(getComputedStyle(e).marginTop), bar: document.querySelector('header.ln1')!.getBoundingClientRect().bottom }));
        expect(at.top, 'under line 1').toBeGreaterThanOrEqual(at.bar);
        expect(at.top, `starts at ${at.top}`).toBeLessThanOrEqual(160);
        expect(at.margin, 'no margin over the first element').toBe(0);
        return;
      }
      await expect(page.getByTestId('screen')).toHaveCount(1);
      // The first element that is drawn: an empty holder of notes takes no room and has no box; a wrapper without a box (`display: contents`) is
      // seen through, down to the first box inside it.
      const first = await page.waitForFunction(() => {
        const boxed = (els: Iterable<Element>): Element | null => {
          for (const e of els) {
            const found = getComputedStyle(e).display === 'contents' ? boxed(e.children) : e.getClientRects().length > 0 ? e : null;
            if (found) return found;
          }
          return null;
        };
        return boxed(document.querySelectorAll('[data-testid="screen"] .contenu > *'));
      });
      const m = await first.evaluate((el) => {
        const firstEl = el!;
        const px = (v: string) => parseFloat(getComputedStyle(document.querySelector('[data-testid="screen"]')!).getPropertyValue(v));
        const head = document.querySelector('[data-testid="screen"] .entete')!;
        const contenu = document.querySelector('[data-testid="screen"] .contenu')!;
        return {
          ln1: px('--ln1-h'), ln2: px('--ln2-h'), ln3: px('--ln3-h'), s3: px('--s3'),
          headBottom: head.getBoundingClientRect().bottom + window.scrollY,
          padTop: parseFloat(getComputedStyle(contenu).paddingTop),
          firstTop: firstEl.getBoundingClientRect().top + window.scrollY,
          firstMargin: parseFloat(getComputedStyle(firstEl).marginTop),
        };
      });
      const near = (a: number, b: number, what: string) => expect.soft(Math.abs(a - b), `${what}: ${a} against ${b}`).toBeLessThanOrEqual(1);
      const expected = m.ln1 + m.ln2 + m.ln3 + m.s3;
      // A header of two lines (the broker, decided on 06/12) is not held to the constant: its content starts where the measured header ends, one line lower at most.
      const two = TWO_LINE_HEADER.has(p.id);
      if (!two) expect(expected, 'the constant of the group').toBe(hasLine2(p) ? 140 : 108);
      near(m.headBottom + m.padTop, expected, 'the bottom of the header plus the top padding of the content is the constant of the group');
      near(m.firstTop, expected, 'the first element of the content starts at the constant');
      expect.soft(m.firstTop, `starts at ${m.firstTop}`).toBeLessThanOrEqual(two ? 208 : 160);
      expect.soft(m.firstMargin, 'no margin over the first element').toBe(0);
    });
  }
});
