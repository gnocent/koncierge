import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The History tab of a topic, and of a group. The cluster `chronique` (see serve.sh) holds the cases in its history; what is asserted is read from
// the page and, for a hole or a failure, from a real answer completed or refused by the test.

const TAB = '/c/chronique/t/payments.orders?tab=activity&win=1h';
const ORDERS = { kind: 'topic', name: 'payments.orders' };

type Item = Record<string, unknown> & { source: string; ts: number; ts_lo?: number };
type Body = { items: Item[]; object: unknown; before?: { self: Item[] } };

/** The real answer of the chronicle, completed by the test from the end of the window the page asked for. */
async function complete(page: Page, change: (body: Body, to: number) => object | void) {
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const more = change(body, Number(new URL(route.request().url()).searchParams.get('to')));
    await route.fulfill({ response: r, json: { ...body, ...more } });
  });
}

/** Opens « just before » on the History tab, with these entries as all that was seen on the topic: a note of the server never covers them. */
async function justBefore(page: Page, mine: (before: number) => object[]) {
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto(TAB);
  const before = Number(new URL((await asked).url()).searchParams.get('to')) - 60_000;
  await page.route('**/chronicle?*before=*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    await route.fulfill({ response: r, json: { ...body, before: { ...body.before, self: mine(before), late: [] } } });
  });
  await page.goto(`${TAB}&before=${before}`);
  await expect(page.getByTestId('jb-lane-self')).toBeVisible();
}

/** Each dot of the topic is opened in turn until the one that holds a row of this kind. */
async function openRow(page: Page, kind: string) {
  const row = page.locator(`[data-testid="act-item-row"][data-kind="${kind}"]`);
  const dots = page.getByTestId('jb-lane-self').locator('[data-testid="jb-pile"], [data-testid="jb-span"]');
  await expect(dots.first()).toBeVisible();
  const n = await dots.count();
  for (let i = 0; i < n && !(await row.count()); i++) await dots.nth(i).click();
  return row;
}

const hatched = (page: Page) => page.getByTestId('topic-past').locator('rect[fill="url(#gd-missing)"]');

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the changes of the topic come first, and every neighbour is drawn under them, none folded away', async ({ page }) => {
  // Six neighbours are added to the real answer, one alert each, so that there are more than a few whatever the seed holds.
  await complete(page, (body, to) => ({
    items: [...body.items, ...[1, 2, 3, 4, 5, 6].map((i) => ({ source: 'episode', type: `rule_crossed:seuil-${i}`, ts_lo: to - 600_000 - i * 240_000, ts: to - 540_000 - i * 240_000, object: { kind: 'group', name: `voisin.${i}` }, relation: 'near', ref: 880000 + i }))],
  }));
  await page.goto(TAB);
  const near = page.getByTestId('topic-past-near');
  for (const i of [1, 2, 3, 4, 5, 6]) await expect(near.filter({ hasText: `voisin.${i}` })).toHaveCount(1);
  await expect(page.getByTestId('topic-past')).toContainText('Sur ce topic');
  const [own, around] = await Promise.all([page.getByTestId('frieze-made').boundingBox(), page.getByTestId('frieze-around').boundingBox()]);
  expect(own!.y).toBeLessThan(around!.y);
});

test('a pill of the first line gives in the column each change it holds', async ({ page }) => {
  await complete(page, (body, to) => ({
    items: [{ source: 'event', type: 'topic_config_changed', ts: to - 600_000, object: ORDERS, relation: 'self', ref: 999010, key: 'event:999010', details: { changes: [{ key: 'cleanup.policy', from: 'delete', to: 'compact' }, { key: 'max.message.bytes', from: '1000000', to: '2000000' }] } }],
  }));
  await page.goto(TAB);
  // Two settings changed at the same reading: too close to be told apart, one pill, opened one change after the other.
  const pill = page.getByTestId('frieze-event:999010:cleanup.policy').or(page.getByTestId('frieze-event:999010:max.message.bytes'));
  await expect(pill).toHaveCount(1);
  const column = page.getByTestId('topic-past-detail');
  const seen = new Set<string>();
  for (let i = 0; i < 3 && seen.size < 2; i++) {
    await pill.click();
    await expect(column).toContainText(/cleanup\.policy|max\.message\.bytes/);
    seen.add((await column.innerText()).includes('cleanup.policy') ? 'cleanup.policy' : 'max.message.bytes');
  }
  expect(seen.size).toBe(2);
});

test('a filter taken off a kind takes that kind off the drawing, and only that one', async ({ page }) => {
  await complete(page, (body, to) => ({
    items: [
      { source: 'event', type: 'topic_config_changed', ts: to - 1_800_000, object: ORDERS, relation: 'self', ref: 999011, key: 'event:999011', details: { changes: [{ key: 'cleanup.policy', from: 'delete', to: 'compact' }] } },
      { source: 'event', type: 'partitions_added', ts: to - 600_000, object: ORDERS, relation: 'self', ref: 999012, key: 'event:999012', details: { from: 12, to: 16 } },
    ],
  }));
  await page.goto(TAB);
  const setting = page.getByTestId('frieze-event:999011:cleanup.policy');
  const added = page.getByTestId('frieze-event:999012');
  await expect(setting).toBeVisible();
  await expect(added).toBeVisible();
  await page.getByTestId('topic-past-show-partitions').click();
  await expect(added).toHaveCount(0);
  await expect(setting).toBeVisible();
  await page.getByTestId('topic-past-show-partitions').click();
  await expect(added).toBeVisible();
});

test('a hole of the collection is hatched and said, and is not a change', async ({ page }) => {
  await complete(page, (body, to) => ({ items: [{ source: 'gap', relation: 'gap', ts_lo: to - 1_800_000, ts: to - 900_000, object: body.object }] }));
  await page.goto(TAB);
  await expect(hatched(page).first()).toBeAttached();
  await expect(page.getByTestId('topic-past').getByText('pas de relevé', { exact: true })).toBeVisible();
  await expect(page.getByTestId('topic-past-top')).toContainText('15 min sans relevé');
  await expect(page.getByTestId('topic-past').getByText('aucun changement', { exact: true })).toBeVisible();
});

test('a chronicle that does not answer is said, apart from an empty window', async ({ page }) => {
  await page.route('**/chronicle?*', (route) => route.fulfill({ status: 502, json: { error: 'down' } }));
  await page.goto(TAB);
  await expect(page.getByTestId('topic-past-unread')).toContainText('changements pas lus');
  await expect(page.getByTestId('topic-past').getByText('aucun changement', { exact: true })).toHaveCount(0);
});

test('a window with nothing says so, and says nothing of a hole or a failure', async ({ page }) => {
  await complete(page, () => ({ items: [] }));
  await page.goto(TAB);
  await expect(page.getByTestId('topic-past').getByText('aucun changement', { exact: true })).toBeVisible();
  await expect(page.getByTestId('topic-past-unread')).toHaveCount(0);
  await expect(hatched(page)).toHaveCount(0);
});

test('a past date says that the events are those of that date and the neighbours today’s', async ({ page }) => {
  // The date is taken from the window the page itself asks for, two minutes before its end: no date of the test, none that depends on the age of the topic.
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto(TAB);
  const to = Number(new URL((await asked).url()).searchParams.get('to'));
  await page.goto(`${TAB}&at=${to - 120_000}`);
  await expect(page.getByTestId('topic-past-date')).toContainText('Les événements sont ceux de cette date');
  await expect(page.getByTestId('topic-past-date')).toContainText('Vue au');
  await expect(page.getByTestId('topic-past-unread')).toHaveCount(0);
});

test('the Activity tab of a group reads the chronicle of that group', async ({ page }) => {
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto('/c/kafka4/g/prod-paiements-ordres-enrichment-app');
  await page.getByTestId('group-view-activity').click();
  await expect(page).toHaveURL(/view=activity/);
  await expect(page.getByTestId('group-history')).toBeVisible();
  const q = new URL((await asked).url()).searchParams;
  expect([q.get('kind'), q.get('name')]).toEqual(['group', 'prod-paiements-ordres-enrichment-app']);
  await expect(page.getByTestId('group-ribbon')).toBeVisible();
});

test('a share group has the tab too, and the address reaches it', async ({ page }) => {
  await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=activity');
  await expect(page.getByTestId('group-view-activity')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-history')).toBeVisible();
  await expect(page.getByTestId('group-ribbon')).toBeVisible();
});

test('a collection that stopped is said by the answer, not guessed from a failure', async ({ page }) => {
  await complete(page, () => ({ items: [], collection: { state: 'late', last_seen: Date.now() - 1_800_000 } }));
  await page.goto(TAB);
  await expect(page.getByTestId('topic-past-top')).toContainText('sans relevé');
  await expect(page.getByTestId('topic-past-detail')).toContainText('pas encore');
  await expect(hatched(page).first()).toBeAttached();
  await expect(page.getByTestId('topic-past-unread')).toHaveCount(0);
});

test('a declared change over a span reads « De … à … », and « vu au relevé » stays for the events', async ({ page }) => {
  await justBefore(page, (before) => [{ source: 'annotation', type: 'change', ts_lo: before - 240_000, ts: before - 30_000, object: ORDERS, relation: 'self', ref: 999001, key: 'annotation:999001', author: 'alice' }]);
  const row = await openRow(page, 'declared');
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
  await justBefore(page, (before) => [
    { source: 'episode', type: 'broker_lost:3', ts_lo: before - 600_000, ts: before - 20_000, object: ORDERS, relation: 'self', ref: 999002, key: 'episode:999002' },
    { source: 'gesture', type: 'topic.reassign', ts: before - 1_500_000, object: ORDERS, relation: 'self', ref: 999003, key: 'gesture:999003', actor: 'alice' },
  ]);
  const alert = await openRow(page, 'alert');
  await expect(alert).toContainText('Broker perdu');
  await expect(alert).not.toContainText('broker_lost:3');
  const gesture = await openRow(page, 'gesture');
  await expect(gesture).toContainText('alice');
  await expect(gesture).not.toContainText('topic.reassign');
});

test('a read that failed is read again on request, and a first read says it is under way', async ({ page }) => {
  let fail = true;
  await page.route('**/chronicle?*', (route) => (fail ? route.fulfill({ status: 502, json: { error: 'down' } }) : route.continue()));
  await page.goto(TAB);
  await expect(page.getByTestId('topic-past-unread')).toBeVisible();
  fail = false;
  await page.getByTestId('topic-past-unread-retry').click();
  await expect(page.getByTestId('topic-past-unread')).toHaveCount(0);
  await expect(page.getByTestId('topic-past')).toBeVisible();
});
