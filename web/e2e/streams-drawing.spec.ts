import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// The drawing of `orders-enricher` (the preset streams, e2e/serve.sh) after the captures of v14: the lag of the group on a topic read
// is not drawn over the dotted links, and the name of a store can be read.

test('the lags are off the links, and the names of the stores are whole', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams', 'orders-enricher', 'summary'));
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing.getByTestId('stream-store')).toHaveCount(3);
  await expect(drawing.getByTestId('stream-lag-label').first()).toContainText('retard');
  // A picture to look at (STREAMS_SHOT=path), not an assertion.
  if (process.env.STREAMS_SHOT) await drawing.screenshot({ path: process.env.STREAMS_SHOT });

  // No point of a link falls on the box of a lag label (a little margin around it).
  const touched = await drawing.evaluate((root) => {
    const hits: string[] = [];
    const links = Array.from(root.querySelectorAll<SVGPathElement>('[data-testid="stream-link"]'));
    for (const label of Array.from(root.querySelectorAll<SVGTextElement>('[data-testid="stream-lag-label"]'))) {
      const b = label.getBBox();
      // The box of the label is in the units of its own parent: a link is in those of the drawing, the same for the boxes of this drawing.
      for (const l of links) {
        const n = l.getTotalLength();
        for (let at = 0; at <= n; at += 2) {
          const p = l.getPointAtLength(at);
          if (p.x > b.x - 2 && p.x < b.x + b.width + 2 && p.y > b.y - 2 && p.y < b.y + b.height + 2) {
            hits.push(`${label.textContent} on ${l.getAttribute('d')}`);
            break;
          }
        }
      }
    }
    return hits;
  });
  expect(touched).toEqual([]);

  // Every name is written whole, and inside its box: the longest store, orders-by-customer-store, was cut at 22 characters.
  const stores = await drawing.getByTestId('stream-store').evaluateAll((els) =>
    els.map((g) => {
      const rect = g.querySelector('rect')!.getBBox();
      const text = g.querySelector('text.t') as SVGTextElement;
      const b = text.getBBox();
      return { name: g.getAttribute('data-store'), said: (text.textContent ?? '').replace(/ ≈$/, ''), inside: b.x >= rect.x && b.x + b.width <= rect.x + rect.width };
    }),
  );
  expect(stores).toHaveLength(3);
  for (const s of stores) {
    expect(s.said, s.name ?? '').toBe(s.name);
    expect(s.inside, s.name ?? '').toBe(true);
  }
});

test('a very long store name is cut, and the whole name is in the tooltip', async ({ page }) => {
  await login(page);
  const long = `orders-by-customer-and-by-delivery-slot-and-by-warehouse-${'x'.repeat(30)}`;
  await page.route(/\/api\/v1\/clusters\/streams\/streams\/orders-enricher(\?.*)?$/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.stores[0].name = long;
    await route.fulfill({ response: r, json: body });
  });
  await page.goto(streamUrl('streams', 'orders-enricher', 'summary'));
  const store = page.locator(`[data-testid="stream-store"][data-store="${long}"]`);
  await expect(store).toHaveCount(1);
  expect(await store.locator('text.t').textContent()).toMatch(/…/);
  expect(await store.locator('title').textContent()).toContain(long);
  // The box grows to a limit and no further, and the text stays inside it.
  const fits = await store.evaluate((g) => {
    const rect = g.querySelector('rect')!.getBBox();
    const b = (g.querySelector('text.t') as SVGTextElement).getBBox();
    return { width: rect.width, inside: b.x + b.width <= rect.x + rect.width };
  });
  expect(fits.inside).toBe(true);
  expect(fits.width).toBeLessThanOrEqual(330);
});

test('the boxes of v33 draw the lag as a curve and the size of a store as a barrel, and the banner folds the machines', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'summary'));
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing.getByTestId('stream-curve').first()).toBeVisible({ timeout: 120000 });
  const barrels = drawing.getByTestId('stream-barrel');
  await expect(barrels).not.toHaveCount(0);
  // The fullest barrel is the largest changelog: its fill is 1.
  const fills = (await barrels.evaluateAll((els) => els.map((e) => e.getAttribute('data-fill')))).filter(Boolean).map(Number);
  expect(Math.max(...fills)).toBe(1);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  const band = page.getByTestId('stream-band');
  await expect(band.getByTestId('stream-band-count')).toContainText('instance');
  await expect(page.locator('[data-slot="instances"]')).toHaveCount(0);
  await band.getByTestId('stream-band-toggle').click();
  await expect(page.locator('[data-slot="instances"]')).toHaveCount(1);
});

test('the label of the curve says what the points cover, with the end the server gave', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await page.route(/\/api\/v1\/clusters\/streams33\/streams\/orders-enricher(\?.*)?$/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const l of body.lags) {
      l.known = true;
      l.now_known = true;
      l.rising = true;
      l.first = 1000;
      l.now = 9000;
      l.points = [0, 1, 2, 3].map((i) => ({ at: body.at - (3 - i) * 3600_000, lag: [1000, 2000, 4000, 9000][i] }));
    }
    await route.fulfill({ response: r, json: body });
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'summary'));
  const curve = page.getByTestId('stream-curve').first();
  await expect(curve).toContainText('retard, 24 h', { timeout: 120000 });
  await expect(curve).toContainText(/1\D000 → 9\D000 en 3 h$/);
});

test('the page names the group and the client machines, and the curve says the period of the time band', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'summary'));
  await expect(page.getByTestId('stream-strip')).toHaveCount(0);
  await expect(page.getByTestId('stream-group')).toContainText('Consumer group ↗');
  await expect(page.getByTestId('stream-group-icon')).toHaveAttribute('data-icon', 'people');
  await expect(page.getByTestId('stream-machines')).toContainText('Machines clientes ↗');
  await expect(page.getByTestId('stream-machines')).toHaveAttribute('href', /\/g\/orders-enricher\?.*sub=machines/);
  const curve = page.getByTestId('stream-curve').first();
  await expect(curve).toBeVisible({ timeout: 120000 });
  await expect(curve).toContainText('retard, 24 h');
  await page.goto(streamUrl('streams33', 'orders-enricher', 'summary', { win: '6h' }));
  await expect(page.getByTestId('stream-curve').first()).toContainText('retard, 6 h', { timeout: 120000 });
  // "pourquoi ?" leads to what cannot be seen.
  await page.getByTestId('stream-unseen').click();
  await expect(page.getByTestId('stream-blind')).toBeInViewport();
});
