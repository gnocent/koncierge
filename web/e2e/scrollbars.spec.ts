import { chromium, expect, test } from '@playwright/test';
import { baseURL } from './ports';
import { login } from './helpers';

// A fractional density (Windows at 150 %) gives the boxes a size with a fraction: `clientWidth` rounds it up, a drawing of that width
// then overflows its box by a fraction and a scrollbar appears, which takes 10 px and brings the other one. The emulation of Playwright
// (`deviceScaleFactor`) does not show it: a real browser at this density, with its scrollbars, is needed.
// The project gives its contexts a density and a viewport: here the window and its density are the browser's own.
test.use({ deviceScaleFactor: undefined, isMobile: undefined, hasTouch: undefined });

const addresses = [
  '/c/banc',
  '/c/banc?by=exchanges',
  '/koncierge/health',
  '/c/banc/checks',
  '/c/banc/flow?view=path',
  '/c/banc/t/orders?tab=activity',
  '/c/banc/alerts?view=channels',
  '/c/banc/alerts?view=rules',
  '/c/banc/g/billing',
  '/c/banc/g/billing?view=flow',
  '/c/banc/org?tab=notes',
  '/c/banc/org?tab=notes&about=team%3Asales',
];
const sizes: [number, number][] = [
  [1891, 1095],
  [1893, 1097],
  [1600, 1001],
];

test('no scrollbar for a few pixels, at a density of 1.5', async () => {
  test.setTimeout(240_000);
  const browser = await chromium.launch({ ignoreDefaultArgs: ['--hide-scrollbars'], args: ['--force-device-scale-factor=1.5', '--window-size=1891,1095'] });
  try {
    const context = await browser.newContext({ viewport: null, deviceScaleFactor: undefined, baseURL, locale: 'fr-FR' });
    const page = await context.newPage();
    await login(page);
    const cdp = await context.newCDPSession(page);
    const { windowId } = await cdp.send('Browser.getWindowForTarget');
    const bars: string[] = [];
    for (const url of addresses) {
      await page.goto(url);
      await page.waitForLoadState('networkidle');
      for (const [width, height] of sizes) {
        await cdp.send('Browser.setWindowBounds', { windowId, bounds: { width, height } });
        await expect.poll(() => page.evaluate(() => innerWidth)).toBeGreaterThan(0);
        await page.waitForLoadState('networkidle');
        // The state is awaited: the same figures twice in a row, one frame apart.
        const read = () =>
          page.evaluate(() =>
            [document.documentElement, ...document.body.querySelectorAll('*')].flatMap((e) => {
              if (e.closest('svg')) return [];
              const c = getComputedStyle(e);
              const html = e === document.documentElement;
              if (!html && !/auto|scroll/.test(c.overflowX + c.overflowY)) return [];
              const bx = html ? Math.round(innerWidth - e.clientWidth) : (e as HTMLElement).offsetWidth - e.clientWidth - parseFloat(c.borderLeftWidth) - parseFloat(c.borderRightWidth);
              const by = html ? Math.round(innerHeight - e.clientHeight) : (e as HTMLElement).offsetHeight - e.clientHeight - parseFloat(c.borderTopWidth) - parseFloat(c.borderBottomWidth);
              const dx = e.scrollWidth - e.clientWidth;
              const dy = e.scrollHeight - e.clientHeight;
              if (bx < 3 && by < 3) return [];
              // A box that scrolls for more than that is read by scrolling: its bar is earned.
              if (!(bx >= 3 && dy <= 12) && !(by >= 3 && dx <= 12)) return [];
              const id = (e as HTMLElement).dataset.testid;
              return [`${e.tagName.toLowerCase()}${id ? `[${id}]` : ''}.${String(e.className).split(' ').filter((n) => !/^svelte-/.test(n)).join('.')} +${dx},+${dy} bars ${Math.round(bx)},${Math.round(by)}`];
            }),
          );
        let found: string[] = [];
        await expect
          .poll(async () => {
            const a = await read();
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            const b = await read();
            found = b;
            return JSON.stringify(a) === JSON.stringify(b);
          })
          .toBe(true);
        for (const f of found) bars.push(`${url} ${width}x${height}: ${f}`);
      }
    }
    expect(bars).toEqual([]);
  } finally {
    await browser.close();
  }
});
