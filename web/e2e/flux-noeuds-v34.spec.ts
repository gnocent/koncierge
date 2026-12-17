import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// v34 L2.1 (A7): a node of the flow draws what fits, and the rest stands in a card at the hover or the focus, with no click: the whole
// name, the curves, the facts. `kafka4-replay` has 72 hours of readings: a group of it lags, with a curve of its lag.
const AGG = 'g:clickstream-agg';
const node = (page: Page, id: string) => page.getByTestId(`flow-node-${id}`);

// kafka4-replay replays its 72 hours in the first seconds of the server: the curves are whole when its series has them all.
async function replayed(page: Page) {
  await expect
    .poll(
      async () => {
        const to = Date.now();
        const f = await (await page.request.get(`/api/v1/clusters/kafka4-replay/flow?level=topics&series=1&cols=72&from=${to - 6 * 3600_000}&to=${to}`)).json();
        return (f.lag_series?.[AGG]?.cells ?? []).filter((v: number | null) => v !== null).length;
      },
      { timeout: 200_000, intervals: [1000] },
    )
    .toBeGreaterThanOrEqual(70);
}

test.describe('la carte d’un nœud', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
    await replayed(page);
    await page.goto('/c/kafka4-replay/flow?topic=clickstream');
    await expect(node(page, AGG)).toBeVisible();
  });

  test('the hover of a node shows the card with its curve, no click, and Escape closes it', async ({ page }) => {
    await expect(page.getByTestId('flow-node-tip')).toHaveCount(0);
    await node(page, AGG).locator('.facts').first().hover();
    const card = page.getByTestId('flow-node-tip');
    await expect(card).toBeVisible();
    await expect(card.getByTestId('flow-node-tip-name')).toContainText('clickstream-agg');
    await expect(card.getByTestId('flow-node-tip-spark').first()).toBeVisible();
    await expect(card).toContainText(/Clic|Click/);
    await page.keyboard.press('Escape');
    await expect(card).toHaveCount(0);
    // The card leaves with the pointer (Escape holds while the pointer stays on the node: it goes away first).
    await page.mouse.move(2, 2);
    await node(page, AGG).locator('.facts').first().hover();
    await expect(card).toBeVisible();
    await page.mouse.move(2, 2);
    await expect(card).toHaveCount(0);
  });

  test('the focus of a node shows the card too, and the card leaves with the pointer', async ({ page }) => {
    await node(page, AGG).locator('a.hit').focus();
    await expect(page.getByTestId('flow-node-tip')).toBeVisible();
    // The card is tied to the node by aria-describedby, and the pointer that goes over another node does not take it away.
    await expect(node(page, AGG).locator('a.hit')).toHaveAttribute('aria-describedby', /.+/);
    await expect(page.getByTestId('flow-node-tip')).toHaveAttribute('role', 'tooltip');
    await page.locator(`[data-testid^="flow-node-"]:not([data-testid="flow-node-${AGG}"]) .name`).first().hover();
    await page.mouse.move(2, 2);
    await expect(page.getByTestId('flow-node-tip-name')).toContainText('clickstream-agg');
    await node(page, AGG).locator('a.hit').blur();
    await expect(page.getByTestId('flow-node-tip')).toHaveCount(0);
  });

  test('no name of a node is cut, and the curve stays on the nodes at least 64 px high', async ({ page }) => {
    await page.goto('/c/kafka4-replay/flow?level=topics');
    await expect(node(page, AGG)).toBeVisible();
    const seen = await page.locator('[data-testid^="flow-node-"]').evaluateAll((els) =>
      els.map((e) => {
        const name = e.querySelector('.name') as HTMLElement | null;
        return {
          id: e.getAttribute('data-testid'),
          name: (name?.textContent ?? '').trim(),
          h: e.getBoundingClientRect().height,
          curve: e.querySelectorAll('[data-testid^="flow-lag-curve-"], [data-testid^="flow-curve-"]').length,
          high: name ? name.scrollHeight - name.clientHeight : 0,
        };
      }),
    );
    expect(seen.length).toBeGreaterThan(3);
    for (const n of seen) {
      // The width of a name is not tested: `overflow-wrap: anywhere` breaks it into lines, it cannot be cut sideways (its height is tested).
      // Only a name of 80 characters or more ends in an ellipsis (the last resort): the card gives it whole.
      if (n.name.length < 80) expect(n.high, `${n.id}: the name is cut in height`).toBeLessThanOrEqual(1);
      if (n.h < 64) expect(n.curve, `${n.id}: ${n.h}px high keeps no curve`).toBe(0);
      else expect(n.curve, `${n.id}: ${n.h}px high keeps its curve`).toBeGreaterThan(0);
    }
  });
});

// v34 L2.2 and L2.3 (A7): the flow of a broker and the small flow of a topic follow the same rule: the name on 3 lines at most, the key figure,
// and the rest in the card at the hover or the focus.
test.describe('les flux des brokers et des consommateurs', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page, 'lecteur');
  });

  test('the flow of a broker of demo: no name cut, no curve on a node of 48 px, the card at the hover has its curve and the figure', async ({ page }) => {
    const ids = (((await (await page.request.get('/api/v1/clusters/demo/brokers')).json()) as { brokers?: { id: number }[] | null }).brokers ?? []).map((b) => b.id);
    let id = 0;
    for (const b of ids) {
      const f = (await (await page.request.get(`/api/v1/clusters/demo/flow?view=physical&replication=1&broker=${b}`)).json()) as { links?: { source: string; target: string }[] | null };
      if ((f.links ?? []).some((l) => l.source === `b:${b}` || l.target === `b:${b}`)) {
        id = b;
        break;
      }
    }
    expect(id, 'a broker with a flow').toBeGreaterThan(0);
    // The flow of a broker is in its Description since 0.40 (the arrival is its thread).
    await page.goto(`/c/demo/b/${id}?tab=description&flow=1`);
    const flow = page.getByTestId('broker-flow');
    await expect(flow).toBeVisible();
    const seen = await flow.getByTestId('broker-flow-node').evaluateAll((els) =>
      els.map((e) => {
        const nom = e.querySelector('.nom') as HTMLElement;
        const box = e.getBoundingClientRect();
        // What the node holds (the name and the line of facts) lies within its bounds: nothing is cut by its overflow.
        const out = [...e.querySelectorAll('.nom, .faits')].filter((c) => c.getBoundingClientRect().top < box.top - 0.5 || c.getBoundingClientRect().bottom > box.bottom + 0.5).length;
        return { out, wide: nom.scrollWidth - nom.clientWidth, high: nom.scrollHeight - nom.clientHeight, h: e.getBoundingClientRect().height, curve: e.querySelectorAll('[data-testid="broker-flow-spark"], svg').length };
      }),
    );
    expect(seen.length).toBeGreaterThan(1);
    for (const n of seen) {
      expect(n.wide).toBeLessThanOrEqual(1);
      expect(n.high).toBeLessThanOrEqual(1);
      expect(n.out, 'the name and the facts stay within the node').toBe(0);
      if (n.h < 64) expect(n.curve).toBe(0);
    }
    await expect(page.getByTestId('flow-node-tip')).toHaveCount(0);
    const self = flow.locator('[data-testid="broker-flow-node"].self');
    await self.hover();
    const card = page.getByTestId('flow-node-tip');
    await expect(card).toBeVisible();
    await expect(card.getByTestId('flow-node-tip-key')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(card).toHaveCount(0);
    // The node of the broker itself is reached by the keyboard: its card opens at the focus and Escape closes it; it says nothing of a click.
    await self.locator('.choix').focus();
    await expect(page.getByTestId('flow-node-tip')).toBeVisible();
    await expect(page.getByTestId('flow-node-tip')).not.toContainText(/Clic|Click/);
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('flow-node-tip')).toHaveCount(0);
    // The card of a node that reads or produces has its curve (strengthened: the curve of the card, under its own testid).
    const others = flow.locator('[data-testid="broker-flow-node"]:not(.self)');
    const count = await others.count();
    expect(count).toBeGreaterThan(0);
    let withCurve = 0;
    for (let i = 0; i < count && withCurve === 0; i++) {
      await others.nth(i).hover();
      await expect(page.getByTestId('flow-node-tip')).toBeVisible();
      withCurve = await page.getByTestId('flow-node-tip-curve').count();
    }
    expect(withCurve, 'a node of the flow whose card has its curve').toBeGreaterThan(0);
    await expect(page.getByTestId('broker-flow-spark').first()).toBeVisible();
  });

  test('the small flow of Topic > Consumers: no name cut in width, the card of a node at the hover', async ({ page }) => {
    await page.goto('/c/demo/t/orders?tab=consumers');
    const flow = page.getByTestId('topic-miniflow');
    await expect(flow).toBeVisible();
    const seen = await flow.locator('.name, .title').evaluateAll((els) => els.map((e) => ({ t: e.textContent, wide: e.scrollWidth - e.clientWidth, high: e.scrollHeight - e.clientHeight })));
    expect(seen.length).toBeGreaterThan(3);
    for (const n of seen) {
      expect(n.wide, `${n.t}: cut in width`).toBeLessThanOrEqual(1);
      expect(n.high, `${n.t}: cut in height`).toBeLessThanOrEqual(1);
    }
    // No label covers its neighbour (the gap between two nodes is 20 px).
    const boxes = await flow.locator('.label').evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { t: e.textContent?.trim().slice(0, 24) ?? '', l: r.left, r: r.right, top: r.top, b: r.bottom }; }));
    for (let i = 0; i < boxes.length; i++) {
      for (let j = i + 1; j < boxes.length; j++) {
        const [a, b] = [boxes[i], boxes[j]];
        const over = Math.min(a.r, b.r) - Math.max(a.l, b.l) > 1 && Math.min(a.b, b.b) - Math.max(a.top, b.top) > 1;
        expect(over, `${a.t} covers ${b.t}`).toBe(false);
      }
    }
    await page.getByTestId('topic-miniflow-node-topic').hover();
    await expect(page.getByTestId('flow-node-tip-name')).toContainText('orders');
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('flow-node-tip')).toHaveCount(0);
  });
});
