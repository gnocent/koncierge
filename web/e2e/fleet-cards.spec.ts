import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The cards of the fleet (0.62): every check is on what the page draws, never on a total of the demo.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const blocks = (page: Page) => page.locator('[data-testid^="fleet-block-"]');
const park = (page: Page) => page.getByTestId('fleet-card').locator('[role="group"]').first();

/** The fleet is drawn, and its blocks have come: racks are drawn and a subject is written. */
async function drawn(page: Page) {
  await expect(blocks(page).first()).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('fleet-card').locator('svg.tp rect.rack').first()).toBeAttached({ timeout: 90_000 });
  await expect(page.getByTestId('fleet-card').locator('.su').first()).not.toBeEmpty();
}

for (const [width, height] of [[1440, 900], [1536, 864]]) {
  // Fourteen and forty clusters are in fleet-sizes. Here, the clusters of serve.sh: none is cut sideways, and the page does not scroll.
  test(`criterion 1: the cards sit in their box at ${width} x ${height}, and the page does not scroll`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width, height });
    await page.goto('/');
    await drawn(page);
    const m = await park(page).evaluate((el) => {
      const box = el.getBoundingClientRect();
      const out = [...el.querySelectorAll('[data-testid^="fleet-block-"]')].filter((b) => b.getBoundingClientRect().right > box.right + 1).length;
      return { out, page: document.documentElement.scrollHeight - innerHeight };
    });
    expect(m.out, 'cards cut on the right').toBe(0);
    expect(m.page, 'scroll of the page').toBeLessThanOrEqual(1);
    expect(await page.getByTestId('fleet-band').count()).toBe(await blocks(page).count());
  });
}

test('criterion 2: the numbers of a card are those of its ring, « à traiter » for the red ones and for them only, none for a cluster not read', async ({ page }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  await drawn(page);
  // the list and the blocks are read one after the other while the simulator lives: what differs for an instant is not kept
  const wrong = () =>
    blocks(page).evaluateAll((els) =>
      els.flatMap((e) => {
        const ring = e.querySelector('.mid > svg:first-child text, :scope > svg:first-of-type text')?.textContent ?? '';
        if (e.classList.contains('lost')) return ring === '' ? [] : [`${e.getAttribute('data-testid')} is not read, its ring says ${ring}`];
        if (!e.querySelector('.lv')) return [];
        const sum = [...e.querySelectorAll('.lv b')].reduce((a, b) => a + Number(b.textContent), 0);
        const red = e.getAttribute('data-level') === 'bad', act = !!e.querySelector('.lv .pt.bad');
        return sum === Number(ring || 0) && red === act ? [] : [`${e.getAttribute('data-testid')} ring ${ring}, sum ${sum}, red ${red}, to handle ${act}`];
      }),
    );
  await expect.poll(wrong, { timeout: 60_000 }).toEqual([]);
  expect(await page.locator('[data-testid^="fleet-block-"] .lv').count()).toBeGreaterThan(0);
  expect(await page.locator('[data-testid^="fleet-block-"].lost').count()).toBeGreaterThan(0);
});

test('criterion 3: a rack that has a name shows it, and keeps its colour from one card to the next', async ({ page }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  await drawn(page);
  const racks = await page.getByTestId('fleet-card').locator('svg.tp rect.rack').evaluateAll((els) =>
    els.map((e) => ({ title: e.parentElement?.querySelector('title')?.textContent ?? '', label: e.parentElement?.querySelector('text')?.textContent ?? '', of: e.closest('[data-testid]')!.getAttribute('data-testid')!, stroke: getComputedStyle(e).stroke })),
  );
  const named = racks.filter((r) => r.title);
  expect(named.length).toBeGreaterThan(0);
  expect(named.filter((r) => !r.label)).toEqual([]);
  // the colour is the place of the rack among those of its cluster: the same set of names has the same colours
  const sets = new Map<string, string>();
  for (const of of new Set(named.map((r) => r.of))) {
    const own = named.filter((r) => r.of === of).sort((a, b) => a.title.localeCompare(b.title));
    const key = own.map((r) => r.title).join(' '), colours = own.map((r) => r.stroke).join(' ');
    expect(sets.get(key) ?? colours, `colours of ${of}`).toBe(colours);
    sets.set(key, colours);
  }
});

test('criterion 6: nothing overflows, nothing is written under 12 px, in the sizes of the fleet', async ({ page }) => {
  test.setTimeout(180_000);
  for (const [width, height] of [[1280, 720], [1440, 900], [1920, 1080], [390, 844]]) {
    await page.setViewportSize({ width, height });
    await page.goto('/');
    await drawn(page);
    const m = await page.evaluate(() => {
      const small = new Set<string>();
      const walker = document.createTreeWalker(document.querySelector('[data-testid="fleet-card"]')!, NodeFilter.SHOW_TEXT);
      for (let n; (n = walker.nextNode()); ) {
        const e = n.parentElement!;
        if (!n.textContent?.trim() || e.closest('title, defs')) continue;
        const r = e.getBoundingClientRect();
        if (r.width > 0 && r.height > 0 && parseFloat(getComputedStyle(e).fontSize) < 12) small.add(n.textContent.trim().slice(0, 30));
      }
      return { wide: document.documentElement.scrollWidth - innerWidth, small: [...small] };
    });
    expect(m.wide, `width overflow at ${width}`).toBeLessThanOrEqual(0);
    expect(m.small, `texts under 12 px at ${width}`).toEqual([]);
  }
});

test('criterion 7: a cluster alone is one big card, and a filter with no result says so', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/?q=nom-long');
  await expect(page.getByTestId('fleet-block-nom-long')).toBeVisible({ timeout: 60_000 });
  await expect(blocks(page)).toHaveCount(1);
  await expect(page.getByTestId('fleet-block-nom-long')).toHaveClass(/\bl\b/);
  await expect(page.getByTestId('fleet-card')).toContainText(/Le cluster|The cluster/);
  await page.goto('/?q=aucun-cluster-de-ce-nom-zzz');
  await expect(page.getByTestId('fleet-nomatch')).toBeVisible();
  // the column does not say that all is well of clusters that the search leaves out
  await expect(page.getByTestId('fleet-park-nothing')).toHaveCount(0);
  await expect(blocks(page)).toHaveCount(0);
});

test('criterion 7: a cluster not read has no number and no zero', async ({ page }) => {
  await page.goto('/?q=perdu');
  const b = page.getByTestId('fleet-block-perdu');
  await expect(b).toBeVisible({ timeout: 60_000 });
  await expect(b).toHaveClass(/lost/);
  await expect(b).toHaveAttribute('data-level', 'bad');
  await expect(b.locator('svg[aria-label*="point"] text')).toHaveCount(0);
  // never read, it has no rate to say: no zero in its place (its last rates are in fleet-sizes)
  await expect(b).not.toContainText('msg/s');
});

test('the keys of a card: a second key goes to the next card and the focus follows', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  await drawn(page);
  const ids = await blocks(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('fleet-block-', '')));
  const first = page.getByTestId(`fleet-block-${ids[0]}`).getByRole('button');
  await first.focus();
  await first.press('ArrowRight');
  await expect(page.getByTestId(`fleet-block-${ids[1]}`).getByRole('button')).toBeFocused();
  await expect(page.getByTestId(`fleet-block-${ids[1]}`).getByRole('button')).toHaveAttribute('aria-pressed', 'true');
});
