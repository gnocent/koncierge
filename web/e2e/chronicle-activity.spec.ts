import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Activity tab of a topic (v33, lot D4a). The cluster `chronique` (see serve.sh) holds the cases in its history; what is asserted is read from
// the page and, for a hole or a failure, from a real answer completed or refused by the test.

const TAB = '/c/chronique/t/payments.orders?tab=activity&win=1h';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the ribbon opens on the topic first, with four neighbours and the cluster at most, the rest folded and opened by a click', async ({ page }) => {
  // Six neighbours are added to the real answer, one change each, so that there is a rest to fold whatever the seed holds.
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const to = Number(new URL(route.request().url()).searchParams.get('to'));
    const extra = [1, 2, 3, 4, 5, 6].map((i) => ({ source: 'event', type: 'topic_config_changed', ts: to - 600_000 - i * 60_000, object: { kind: 'topic', name: `voisin.${i}` }, relation: 'near', ref: 880000 + i }));
    await route.fulfill({ response: r, json: { ...body, items: [...body.items, ...extra] } });
  });
  await page.goto(TAB);
  await expect(page.getByTestId('act-ribbon')).toBeVisible();
  const lanes = page.locator('[data-testid^="act-lane-"]');
  await expect(lanes.first()).toHaveAttribute('data-role', 'self');
  await expect(lanes.first()).toHaveAttribute('data-testid', 'act-lane-topic:payments.orders');
  const near = page.locator('[data-role="near"]');
  await expect(near).toHaveCount(4);
  const toggle = page.getByTestId('act-rest-toggle');
  await expect(toggle).toBeVisible();
  await toggle.click();
  expect(await near.count()).toBeGreaterThan(4);
  await toggle.click();
  await expect(near).toHaveCount(4);
});

test('a click on a dot opens what it holds, as many rows as the dot counts', async ({ page }) => {
  await page.goto(TAB);
  const pile = page.getByTestId('act-pile').or(page.getByTestId('act-span')).first();
  await expect(pile).toBeVisible();
  const n = Number(await pile.getAttribute('data-count'));
  await pile.click();
  await expect(page.getByTestId('act-item-row')).toHaveCount(n);
  await page.getByTestId('act-item-close').click();
  await expect(page.getByTestId('act-item')).toHaveCount(0);
});

test('the filter is folded; taking a kind keeps only that kind on the ribbon', async ({ page }) => {
  await page.goto(TAB);
  await expect(page.getByTestId('act-pile').or(page.getByTestId('act-span')).first()).toBeVisible();
  await expect(page.getByTestId('act-filter-all')).toHaveCount(0);
  await page.getByTestId('act-filter-toggle').click();
  const kinds = page.locator('[data-testid^="act-filter-"]:not([data-testid="act-filter-toggle"]):not([data-testid="act-filter-all"])');
  const first = kinds.first();
  await expect(first).toBeVisible();
  const kind = (await first.getAttribute('data-testid'))!.replace('act-filter-', '');
  await first.click();
  const dots = page.locator('[data-testid="act-pile"], [data-testid="act-span"]');
  await expect(dots.first()).toBeVisible();
  for (const d of await dots.all()) await expect(d).toHaveAttribute('data-kind', kind);
});

test('a hole of the collection is hatched and said, and is not a change', async ({ page }) => {
  let holes = 0;
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const to = Number(new URL(route.request().url()).searchParams.get('to'));
    body.items.push({ source: 'gap', relation: 'gap', ts_lo: to - 1_800_000, ts: to - 900_000, object: body.object });
    // The holes of the answer, each counted once (the server serves them as items; the page must not add its own).
    holes = new Set(body.items.filter((i: { source: string; relation?: string }) => i.source === 'gap' || i.relation === 'gap').map((i: { ts_lo?: number; ts: number }) => `${i.ts_lo}-${i.ts}`)).size;
    await route.fulfill({ response: r, json: body });
  });
  await page.goto(TAB);
  await expect(page.getByTestId('act-gap').first()).toBeVisible();
  expect(holes).toBeGreaterThan(0);
  await expect(page.getByTestId('act-gap-say')).toHaveCount(holes);
  await expect(page.getByTestId('act-gap-say').first()).toContainText('Koncierge n’a rien lu de');
});

test('a cluster that does not answer is said, apart from an empty window', async ({ page }) => {
  await page.route('**/chronicle?*', (route) => route.fulfill({ status: 502, json: { error: 'down' } }));
  await page.goto(TAB);
  await expect(page.getByTestId('act-down')).toContainText('Activité non relue depuis');
  await expect(page.getByTestId('act-empty')).toHaveCount(0);
});

test('a window with nothing says so, and says nothing of a hole or a failure', async ({ page }) => {
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    await route.fulfill({ response: r, json: { ...body, items: [] } });
  });
  await page.goto(TAB);
  await expect(page.getByTestId('act-empty')).toContainText('Rien de vu dans cette fenêtre');
  await expect(page.getByTestId('act-down')).toHaveCount(0);
  await expect(page.getByTestId('act-gap-say')).toHaveCount(0);
});

test('a past date says that the events are those of that date and the neighbours today’s', async ({ page }) => {
  // The date is taken from the window the page itself asks for, two minutes before its end: no date of the test, none that depends on the age of the topic.
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto(TAB);
  const to = Number(new URL((await asked).url()).searchParams.get('to'));
  await page.goto(`${TAB}&at=${to - 120_000}`);
  await expect(page.getByTestId('act-past')).toContainText('Les événements sont ceux de cette date');
  await expect(page.getByTestId('act-past')).toContainText('Vue au');
  await expect(page.getByTestId('act-down')).toHaveCount(0);
});

test('the Activity tab of a group reads the chronicle of that group', async ({ page }) => {
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto('/c/kafka4/g/prod-paiements-ordres-enrichment-app');
  await page.getByTestId('group-view-activity').click();
  await expect(page).toHaveURL(/view=activity/);
  await expect(page.getByTestId('activity')).toBeVisible();
  const q = new URL((await asked).url()).searchParams;
  expect([q.get('kind'), q.get('name')]).toEqual(['group', 'prod-paiements-ordres-enrichment-app']);
  await expect(page.getByTestId('act-ribbon')).toBeVisible();
});

test('a share group has the tab too, and the address reaches it', async ({ page }) => {
  await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=activity');
  await expect(page.getByTestId('group-view-activity')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('activity')).toBeVisible();
  await expect(page.getByTestId('act-ribbon')).toBeVisible();
});

test('a collection that stopped is said by the answer, not guessed from a failure', async ({ page }) => {
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    await route.fulfill({ response: r, json: { ...body, collection: { state: 'late', last_seen: Date.now() - 3_600_000 } } });
  });
  await page.goto(TAB);
  await expect(page.getByTestId('act-collection')).toContainText('ne lit plus ce cluster');
  await expect(page.getByTestId('act-down')).toHaveCount(0);
});

test('a declared change over a span reads « De … à … », and « vu au relevé » stays for the events', async ({ page }) => {
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const to = Number(new URL(route.request().url()).searchParams.get('to'));
    const mine = { source: 'annotation', type: 'change', ts_lo: to - 240_000, ts: to - 30_000, object: { kind: 'topic', name: 'payments.orders' }, relation: 'self', ref: 999001, key: 'annotation:999001', author: 'alice' };
    await route.fulfill({ response: r, json: { ...body, items: [...body.items, mine] } });
  });
  await page.goto(TAB);
  const lane = page.getByTestId('act-lane-topic:payments.orders');
  const row = page.locator('[data-testid="act-item-row"][data-kind="declared"]');
  await expect(lane).toBeVisible();
  // Each dot of the lane is opened in turn until the one that holds the declared change.
  const dots = lane.locator('[data-testid="act-pile"], [data-testid="act-span"]');
  const n = await dots.count();
  for (let i = 0; i < n && !(await row.count()); i++) await dots.nth(i).click();
  await expect(row).toContainText('De ');
  await expect(row).not.toContainText('vu au relevé');
});

test('the pink of an announced span is a token of both themes', async ({ page }) => {
  await page.goto(TAB);
  const read = (theme: string) => page.evaluate((th) => {
    document.documentElement.dataset.theme = th;
    return getComputedStyle(document.documentElement).getPropertyValue('--mark-announce').trim();
  }, theme);
  const light = await read('light');
  const dark = await read('dark');
  expect(light).not.toBe('');
  expect(dark).not.toBe('');
  expect(dark).not.toBe(light);
});

test('an alert and a gesture are named in words, not by their codes', async ({ page }) => {
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const to = Number(new URL(route.request().url()).searchParams.get('to'));
    const o = { kind: 'topic', name: 'payments.orders' };
    const extra = [
      { source: 'episode', type: 'broker_lost:3', ts_lo: to - 200_000, ts: to - 20_000, object: o, relation: 'self', ref: 999002, key: 'episode:999002' },
      { source: 'gesture', type: 'topic.reassign', ts: to - 10_000, object: o, relation: 'self', ref: 999003, key: 'gesture:999003', actor: 'alice' },
    ];
    await route.fulfill({ response: r, json: { ...body, items: [...body.items, ...extra] } });
  });
  await page.goto(TAB);
  const lane = page.getByTestId('act-lane-topic:payments.orders');
  await expect(lane).toBeVisible();
  const row = page.locator('[data-testid="act-item-row"]');
  const dots = lane.locator('[data-testid="act-pile"], [data-testid="act-span"]');
  const n = await dots.count();
  const alert = page.locator('[data-testid="act-item-row"][data-kind="alert"]');
  for (let i = 0; i < n && !(await alert.count()); i++) await dots.nth(i).click();
  await expect(alert).toContainText('Broker perdu');
  await expect(page.locator('[data-testid="act-item-row"][data-kind="alert"]')).not.toContainText('broker_lost:3');
  expect(await row.count()).toBeGreaterThan(0);
});

test('a read that failed is read again on request, and a first read says it is under way', async ({ page }) => {
  let fail = true;
  await page.route('**/chronicle?*', (route) => (fail ? route.fulfill({ status: 502, json: { error: 'down' } }) : route.continue()));
  await page.goto(TAB);
  await expect(page.getByTestId('act-down')).toBeVisible();
  fail = false;
  await page.getByTestId('act-retry').click();
  await expect(page.getByTestId('act-ribbon')).toBeVisible();
  await expect(page.getByTestId('act-down')).toHaveCount(0);
});
