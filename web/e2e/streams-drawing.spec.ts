import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// The drawing of `orders-enricher` (the preset streams, e2e/serve.sh): the name of a store can be read, and the ways out of the page.

test('the names of the stores are whole, and inside their box', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams', 'orders-enricher', 'summary'));
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing.getByTestId('stream-store')).toHaveCount(3);
  // A picture to look at (STREAMS_SHOT=path), not an assertion.
  if (process.env.STREAMS_SHOT) await drawing.screenshot({ path: process.env.STREAMS_SHOT });
  const stores = await drawing.getByTestId('stream-store').evaluateAll((els) =>
    els.map((g) => {
      const rect = g.querySelector('rect.store') as SVGRectElement;
      const r = rect.getBBox();
      const text = g.querySelector('text.b') as SVGTextElement;
      const b = text.getBBox();
      // The title is a child of the text: what is drawn is the last node.
      return { name: g.getAttribute('data-store'), said: (text.lastChild?.textContent ?? '').replace(/ ≈$/, ''), inside: b.x >= r.x && b.x + b.width <= r.x + r.width };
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
  expect(await store.locator('text.b').textContent()).toMatch(/…/);
  expect(await store.locator('text.b title').textContent()).toContain(long);
});

test('the page names the group and the client machines, and the drawing says the period of the time band', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'summary'));
  const links = page.getByTestId('around');
  await expect(links.getByTestId('stream-group')).toContainText(/Consumer group\s*↗/);
  await expect(links.getByTestId('stream-group').getByTestId('way-icon')).toHaveAttribute('data-icon', 'people');
  await expect(links.getByTestId('stream-machines')).toContainText('Membres');
  await expect(links.getByTestId('stream-machines')).toHaveAttribute('href', /\/g\/orders-enricher\?.*sub=machines/);
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing).toContainText('non lus en 7 j');
  await page.goto(streamUrl('streams33', 'orders-enricher', 'summary', { win: '6h' }));
  await expect(drawing).toContainText('non lus en 6 h');
});
