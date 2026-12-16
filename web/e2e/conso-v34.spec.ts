import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { view } from './frame-helpers';

// v34 C5.36: the consumption screens against the criteria of the domain. Two things: the eight screens draw without any request other than a GET
// and without `settle=1`; the shortcuts from one object to its other views carry the pictogram of the screen they reach (and the arrow where the
// link has one), keep the date and the window, and arrive on the page they promise. Nothing here reads a clock, a threshold or an order.
const WIN = '7d';
// The date of the shortcuts is the server's own date of answer, a minute back: a date in the history of the simulator, never the clock of the browser.
let AT = '';
async function posed(page: Page, cluster: string, group: string) {
  const live = (await (await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}/retention`)).json()) as { at: number };
  AT = String(live.at - 60_000);
}

const SCREENS: { name: string; path: string; ready: string }[] = [
  { name: 'Flux', path: '/c/streams/flow', ready: 'flow' },
  { name: 'Groupes', path: '/c/demo/org?tab=groups', ready: 'org-blocks' },
  { name: 'Groupe', path: '/c/demo/g/billing', ready: 'group-summary-band' },
  { name: 'Croisement', path: '/c/demo/g/billing/t/orders', ready: 'crossing-group' },
  { name: 'Streams', path: '/c/streams/streams', ready: 'streams-cards' },
  { name: 'Application', path: '/c/streams/streams/orders-enricher', ready: 'stream-group' },
  { name: 'Connect', path: '/c/atelier/connect', ready: 'connector-row' },
  { name: 'Fiche', path: '/c/atelier/connect/main/audit-sink', ready: 'connector-name' },
];

test.describe('rendering of the eight screens', () => {
  for (const s of SCREENS) {
    test(`${s.name}: only GET requests, no settle=1`, async ({ page }) => {
      await login(page);
      const bad: string[] = [];
      page.on('request', (r) => {
        if (r.method() !== 'GET') bad.push(`${r.method()} ${r.url()}`);
        else if (/[?&]settle=1\b/.test(r.url())) bad.push(`settle ${r.url()}`);
      });
      await page.goto(s.path);
      if (s.name === 'Connect') await view(page, 'connect-view-table');
      await expect(page.getByTestId(s.ready).first()).toBeVisible();
      await page.waitForLoadState('networkidle');
      expect(bad).toEqual([]);
    });
  }
});

const kept = (page: Page) =>
  expect(page).toHaveURL((u) => u.searchParams.get('at') === AT && u.searchParams.get('win') === WIN);
const withDate = (path: string) => `${path}${path.includes('?') ? '&' : '?'}at=${AT}&win=${WIN}`;
const keepsDate = () => new RegExp(`[?&]at=${AT}(&|$)`);

/** The link carries the pictogram `icon` and keeps the date and the window in its address. */
async function shows(page: Page, link: string, icon: string, pictoTestid: string) {
  const a = page.getByTestId(link).first();
  await expect(a).toBeVisible();
  await expect(a.getByTestId(pictoTestid)).toHaveAttribute('data-icon', icon);
  await expect(a).toHaveAttribute('href', keepsDate());
  await expect(a).toHaveAttribute('href', /[?&]win=7d(&|$)/);
  return a;
}

test.describe('shortcuts between the axes keep the date and the window', () => {
  test('Connect: the group of a connector', async ({ page }) => {
    await login(page);
    await posed(page, 'atelier', 'connect-warehouse-sink');
    await page.goto(withDate('/c/atelier/connect'));
    await view(page, 'connect-view-table');
    const a = await shows(page, 'connector-group-link', 'people', 'connector-group-icon');
    await expect(a).toContainText('↗');
    await a.click();
    await expect(page).toHaveURL(/\/c\/atelier\/g\/[^/?]+/);
    await kept(page);
  });

  test('the sheet: the group of the sink, and the topics in the table', async ({ page }) => {
    await login(page);
    await posed(page, 'atelier', 'connect-warehouse-sink');
    const sheet = '/c/atelier/connect/main/warehouse-sink';
    await page.goto(withDate(sheet));
    const g = await shows(page, 'sink-group', 'people', 'sink-group-icon');
    await expect(g).toContainText('↗');
    await g.click();
    await expect(page).toHaveURL(/\/c\/atelier\/g\/connect-warehouse-sink/);
    await kept(page);

    await page.goto(withDate(`${sheet}?view=flow&flow=table`));
    const t = await shows(page, 'connector-topic', 'cylinder', 'connector-topic-icon');
    await expect(t).toContainText('↗');
    await t.click();
    await expect(page).toHaveURL(/\/c\/atelier\/t\/[^/?]+/);
    await kept(page);
  });

  test('the group of a connector shows its connectors, with the plug and the arrow', async ({ page }) => {
    await login(page);
    await posed(page, 'atelier', 'connect-warehouse-sink');
    await page.goto(withDate('/c/atelier/g/connect-warehouse-sink?view=description'));
    const a = await shows(page, 'connector-mention', 'plug', 'connector-mention-icon');
    expect(await a.evaluate((e) => getComputedStyle(e, '::after').content)).toContain('↗');
    await a.click();
    await expect(page).toHaveURL(/\/c\/atelier\/connect\/[^/]+\/warehouse-sink/);
    await kept(page);
  });

  test('Streams: the application leads to its group and its machines', async ({ page }) => {
    await login(page);
    await posed(page, 'streams', 'orders-enricher');
    const app = '/c/streams/streams/orders-enricher';
    await page.goto(withDate(app));
    const g = await shows(page, 'stream-group', 'people', 'stream-group-icon');
    await g.click();
    await expect(page).toHaveURL(/\/c\/streams\/g\/orders-enricher/);
    await kept(page);

    await page.goto(withDate(app));
    const m = await shows(page, 'stream-machines', 'machine', 'stream-machines-icon');
    await m.click();
    await expect(page).toHaveURL((u) => u.pathname.endsWith('/g/orders-enricher') && u.searchParams.get('view') === 'members' && u.searchParams.get('sub') === 'machines');
    await kept(page);
  });

  test('the group of a Streams application leads to its topology, with the pictogram and the arrow', async ({ page }) => {
    await login(page);
    await posed(page, 'streams', 'orders-enricher');
    await page.goto(withDate('/c/streams/g/orders-enricher?view=description'));
    const a = await shows(page, 'stream-mention-link', 'streams', 'stream-mention-icon');
    expect(await a.evaluate((e) => getComputedStyle(e.closest('p')!.querySelector('a')!, '::after').content)).toContain('↗');
    await a.click();
    await expect(page).toHaveURL(/\/c\/streams\/streams\/orders-enricher/);
    await kept(page);
  });
});
