import { expect, test, type Page } from '@playwright/test';
import { login } from './helpers';

// The box « Autour de » of an object: every list it leads to is narrowed to the object, says so by a chip, and holds the number written in
// the box; the chip gives the whole list back.
test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await login(page);
});

const whole = (s: string) => Number(s.replace(/\D/g, ''));
/** The link of the box that opens a tab of Organisation, with its figure. */
async function way(page: Page, from: string, tab: 'topics' | 'groups') {
  await page.goto(from);
  const link = page.getByTestId('around').locator(`a[href*="tab=${tab}"]`).first();
  await expect(link.locator('.n')).toHaveText(/\d/);
  return { link, count: whole(await link.locator('.n').innerText()) };
}
const LISTS = [
  { from: '/c/banc/t/orders', tab: 'groups', chip: 'topic', says: 'orders' },
  { from: '/c/banc/g/billing', tab: 'topics', chip: 'group', says: 'billing' },
  { from: '/c/banc/b/1', tab: 'topics', chip: 'broker', says: '1' },
  { from: '/c/banc/b/1', tab: 'groups', chip: 'broker', says: '1' },
] as const;
for (const { from, tab, chip, says } of LISTS)
  test(`from ${from}, the ${tab} are those of the object, as many as the box says`, async ({ page }) => {
    const { link, count } = await way(page, from, tab);
    await link.click();
    await expect(page.locator(`[data-testid="critere"][data-param="${chip}"]`)).toContainText(says);
    await page.goto(`${page.url()}&as=table`);
    // The lists of this cluster hold on one page.
    const rows = page.getByTestId(`org-${tab}`).locator('tbody tr');
    await expect(rows).toHaveCount(count);
    await page.getByTestId(`critere-off-${chip}`).click();
    await expect(page.locator(`[data-testid="critere"][data-param="${chip}"]`)).toHaveCount(0);
    const all = (await (await page.request.get(`/api/v1/clusters/banc/${tab}${tab === 'topics' ? '?nature=all' : ''}`)).json()).total;
    await expect(rows).toHaveCount(all);
  });

test('the alerts of a broker are asked for by its name, and one press gives them all back', async ({ page }) => {
  await page.goto('/c/banc/b/1');
  await page.getByTestId('around').locator('a[href*="/alerts?"]').click();
  await expect(page).toHaveURL(/[?&]on=broker(:|%3A)1/);
  await page.getByTestId('critere-off-on').click();
  await expect(page).not.toHaveURL(/[?&]on=/);
});

test('the events of a topic are asked for by its name', async ({ page }) => {
  await page.goto('/c/banc/t/orders');
  await page.getByTestId('around').locator('a[href*="/events?"]').click();
  await expect(page).toHaveURL(/[?&]subject=orders(&|$)/);
  await expect(page).toHaveURL(/[?&]of=topic(&|$)/);
});
