import { test, expect, type Page } from '@playwright/test';
import { after, appearsIn, behind, during, issue, login, scenario } from './helpers';
import { chosen, line } from './flow-panel';
import { measure } from './measure';
import { overlapping } from './overlap';
import { prefs, screen, timeline } from './frame-helpers';
import { problems } from './physique-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the tabs keep the date and the window', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${after(s)}&win=6h`);
  await screen(page, 'tab-flow');
  // The menu opens the end to end axis (view=path): the date and the window ride along.
  await expect(page).toHaveURL(/\/c\/demo\/flow\?/);
  for (const part of [`at=${after(s)}`, 'win=6h', 'view=path']) await expect(page).toHaveURL(new RegExp(`[?&]${part}(&|$)`));
  await expect(page.getByTestId('flow')).toBeVisible();
  await screen(page, 'tab-org');
  await expect(page).toHaveURL(new RegExp(`/c/demo/org\\?at=${after(s)}&win=6h`));
  await screen(page, 'tab-overview');
  await expect(page).toHaveURL(new RegExp(`/c/demo\\?at=${after(s)}&win=6h`));
  await expect(page.getByTestId('board-plan')).toBeVisible();
});

test('the flow of the bench reads as the oracle says', async ({ page }) => {
  const s = await scenario(page);
  // The rate of the direct: at a date of the accelerated replay it comes from
  // an aggregate over few points, and says less.
  await page.goto('/c/demo/flow');
  const rate = async () => Number((await line(page, 'topic', 'clickstream').textContent())?.match(/(\d+(?:,\d+)?) msg\/s/)?.[1].replace(',', '.'));
  await expect.poll(rate).toBeGreaterThan(54);
  expect(await rate()).toBeLessThan(66);

  // The topics without reader, as the table of the topics names them.
  await page.goto(`/c/demo/flow?level=topics&as=table&at=${behind(s)}`);
  const rows = page.getByTestId('flow').locator('tbody tr');
  for (const name of ['audit-log', 'legacy-events', 'hot-events']) await expect(rows.filter({ hasText: name })).toContainText('aucun lecteur');
  await expect(rows.filter({ hasText: 'billing' }).first()).not.toContainText('aucun lecteur');

  // The states of the scenario, before the stopped group catches up: late, stopped (hatched), up to date.
  await page.goto(`/c/demo/flow?at=${behind(s)}`);
  await expect(line(page, 'group', 'clickstream-agg').locator('text').last()).toHaveClass(/warn/);
  await expect(line(page, 'group', 'analytics')).toContainText('arrêté');
  await expect(line(page, 'group', 'billing')).toContainText('à jour');
  await line(page, 'group', 'billing').click();
  await expect(chosen(page).getByTestId('flow-member')).toHaveCount(2);
});

test('a click chooses, the column on the right zooms: family, topic, group, with the way back', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/large/flow?at=${await largeDate(page)}`);
  const first = page.getByTestId('flow-topic').first();
  const family = (await first.getAttribute('aria-label')) ?? '';
  await first.click();
  await chosen(page).getByRole('button', { name: 'Ouvrir cette famille' }).click();
  await expect(page).toHaveURL(new RegExp(`family=${family}`));
  await expect(page.getByRole('navigation', { name: 'Position dans la hiérarchie' })).toContainText(family);
  const topicLine = page.getByTestId('flow-topic').first();
  // The address changes before the drawing: the families are still there until the topics of this one are read.
  await expect(topicLine).toHaveAttribute('aria-label', new RegExp(`^${family.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}.`));
  const topic = (await topicLine.getAttribute('aria-label')) ?? '';
  await topicLine.click();
  await chosen(page).getByRole('button', { name: 'Ne montrer que lui' }).click();
  await expect(page).toHaveURL(new RegExp(`topic=${topic}`));
  // The trail goes back up one level at a time.
  const crumbs = page.getByRole('navigation', { name: 'Position dans la hiérarchie' });
  // The line of the object keeps the way up to the level above only (« Zoom arrière : <kind> <name> »), one level at a time.
  const up = (name: string) => crumbs.getByRole('link', { name: new RegExp(`^Zoom arrière : (\\S+ )*${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`) });
  await expect(up(family)).toBeVisible();
  await up(family).click();
  await expect(page).not.toHaveURL(/topic=/);
  await up('Flux').click();
  await expect(page).not.toHaveURL(/family=/);

  // A consumer group zooms on itself, then leads to its page. A family of consumer groups is only drawn in a crowd.
  await page.goto(`/c/demo/flow?at=${after(s)}`);
  await line(page, 'group', 'clickstream-agg').click();
  await chosen(page).getByRole('button', { name: 'Ne montrer que lui' }).click();
  await expect(page).toHaveURL(/group=clickstream-agg/);
  // Alone in the drawing, its next click opens its page, as the link of the column does.
  await expect(page.getByTestId('around').getByRole('link', { name: 'Consumer group', exact: true })).toHaveAttribute('href', /\/g\/clickstream-agg/);
  await line(page, 'group', 'clickstream-agg').click();
  await expect(page).toHaveURL(/\/g\/clickstream-agg/);
});

test('the folded nodes lead to the organization', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/c/large/flow');
  // The screen of 25,000 topics draws once its short lines are read: the reading is waited for, then the drawing.
  const read = page.waitForResponse((r) => /\/clusters\/large\/topics\?.*rows=short/.test(r.url()), { timeout: 60_000 });
  await page.getByTestId('flow-rest').first().click();
  await expect(page).toHaveURL(/\/org\?tab=topics/);
  await read;
  await expect(page.getByTestId('org-blocks')).toBeVisible({ timeout: 60_000 });
});

// The speed of a couple at a date is that of the last two finished slices of 5 minutes before the one of the date (the history keeps one
// point per slice): the replay of `demo` starts 15 minutes back, and where its first slice falls on the grid decides whether the date
// `after(s)` has two of them or one, and with one the speed is not measured and the product rightly says « — ». The test therefore
// takes the first date from `after(s)` on, by steps of a slice, where the couple of the group clickstream is measured.
async function measuredDate(page: Page, from: number): Promise<number> {
  let found = 0;
  await expect
    .poll(
      async () => {
        for (let at = from; at < Date.now() - 60_000; at += 300_000) {
          const r = await page.request.get(`/api/v1/clusters/demo/flow?at=${at}`);
          const n = r.ok() ? ((await r.json()).groups ?? []).find((g: { id: string }) => g.id === 'gf:clickstream') : undefined;
          if (n?.catchup?.state === 'never') return (found = at);
        }
        return 0;
      },
      { timeout: 60_000, intervals: [1000] },
    )
    .toBeGreaterThan(0);
  return found;
}

test('a ribbon tells its figures', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/flow?at=${await measuredDate(page, after(s))}`);
  await expect(line(page, 'group', 'clickstream-agg')).toBeVisible();
  const ribbons = page.getByTestId('flow').locator('g.ribbon path');
  const tip = page.locator('#tip-bubble');
  // The ribbons cross: the one of clickstream-agg is asked for its bubble without the pointer.
  await expect
    .poll(async () => {
      for (let i = 0; i < (await ribbons.count()); i++) {
        await ribbons.nth(i).dispatchEvent('pointerenter');
        await ribbons.nth(i).hover({ force: true });
        if ((await tip.textContent())?.includes('→ clickstream-agg')) return true;
      }
      return false;
    })
    .toBe(true);
  // clickstream reads 30 msg/s of a topic written at 60: it does not catch up.
  await expect(tip).toContainText(/(?<!\d)30(,\d)? msg\/s lus/);
  await expect(tip).toContainText('non lus');
  await expect(tip).toContainText('jamais rattrapé à ce rythme');
});

test('the export keeps its name for the bubble and the screen readers', async ({ page }) => {
  await page.goto('/c/demo/flow');
  await expect(page.getByTestId('export-button')).toHaveAttribute('aria-label', 'Exporter en JSON');
});

test('ribbons and nodes live from a reading to the next, the replay runs on the flow', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/flow?at=${behind(s)}&win=1h`);
  await timeline(page);
  await line(page, 'group', 'analytics').evaluate((e) => e.setAttribute('data-mark', 'kept'));
  await page.getByRole('button', { name: 'Maintenant' }).click();
  // The analytics group has caught up: the same node changes colour, nothing is redrawn.
  await expect(line(page, 'group', 'analytics')).toContainText('à jour', { timeout: 8000 });
  await expect(line(page, 'group', 'analytics')).toHaveAttribute('data-mark', 'kept');

  await page.goto(`/c/demo/flow?at=${during(s)}&win=1h`);
  await timeline(page);
  await page.getByTestId('play').click();
  await expect(page.getByTestId('play')).toHaveAttribute('data-state', 'playing');
  const start = new URL(page.url()).searchParams.get('at');
  await expect.poll(() => new URL(page.url()).searchParams.get('at'), { timeout: 8000 }).not.toBe(start);
  await expect(page.getByTestId('flow')).toBeVisible();
  await page.getByRole('button', { name: 'Arrêter la lecture' }).click();
});

test('the colour tells the share in trouble: a large cluster is not uniformly red', async ({ page }) => {
  await page.goto('/c/large/flow');
  // In a crowd a line is a family of consumer groups, with its late readings written and their share painted.
  const lines = page.getByTestId('flow-group');
  await expect(lines.first()).toBeVisible();
  const late = await page.getByTestId('flow').locator('text:has(> tspan.b):has(> tspan.m) > tspan.b:first-child').allTextContents();
  expect(new Set(late).size).toBeGreaterThan(1);
  await page.goto('/c/large/org');
  await expect(page.getByTestId('org-family-sales.orders')).toBeVisible();
  const tiles = await page.locator('[data-testid^="org-family-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-state')));
  expect(tiles.filter((s) => s === 'bad').length).toBeLessThan(tiles.length / 2);
});



test('a large cluster: legible and drawn, what does not fit is folded', async ({ page }) => {
  // The first reading of the cluster is not the drawing: alone on a server just started, the test met it and counted 6.5 s.
  // The server is asked for the map until it has one; the flow itself is not asked for before the page is timed.
  await expect
    .poll(async () => {
      const r = await page.request.get('/api/v1/clusters/large/map');
      return r.ok() ? ((await r.json()).racks ?? []).length : 0;
    }, { timeout: 60_000 })
    .toBeGreaterThan(0);
  // Timed in the page, polled on every frame (see readyIn).
  const t0 = Date.now();
  await page.goto('/c/large/flow');
  const drawn = await appearsIn(page, '[data-testid="flow-group"]', t0, { timeout: 60_000 });
  measure('flow: large cluster', drawn, 3000);
  // A line takes 38 px: as many as the height holds, not a fixed number any more.
  expect(await page.getByTestId('flow-group').count()).toBeGreaterThanOrEqual(5);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

  await page.goto('/c/large/flow?family=sales.orders');
  await expect(page.getByTestId('flow-topic').first()).toBeVisible();
  await expect(page.getByTestId('flow-rest').first()).toBeVisible();
  await expect.poll(() => page.evaluate(overlapping)).toEqual([]);
});

test('a problem of one group leads to its flow, a problem of topics keeps the map', async ({ page }) => {
  const s = await scenario(page);
  await page.goto('/c/demo');
  await problems(page, 'growing_lag');
  await issue(page, 'growing_lag').click();
  await page.getByTestId('issues-panel').getByRole('link', { name: 'clickstream-agg' }).click();
  await expect(page).toHaveURL(/\/c\/demo\/flow\?group=clickstream-agg/);
  await expect(page.getByTestId('flow')).toBeVisible();

  await page.goto(`/c/demo?at=${during(s)}`);
  await problems(page, 'exposed_machine');
  await issue(page, 'exposed_machine').click();
  await expect(page).toHaveURL(/\/c\/demo\?.*focus=exposed_machine/);
  await expect(page.getByTestId('board-plan')).toBeVisible();
  // Its objects lead to their page.
  await page.getByTestId('issues-panel').getByRole('link', { name: 'hot-events' }).click();
  await expect(page).toHaveURL(/\/c\/demo\/t\/hot-events/);
});

test('the organization draws the families, a click opens their topics', async ({ page }) => {
  await page.goto('/c/large/org');
  const tile = page.getByTestId('org-family-sales.orders');
  await expect(tile).toBeVisible();
  await expect(page.locator('[data-testid^="org-family-"]')).toHaveCount(40);
  const area = async (name: string) => page.getByTestId(`org-family-${name}`).evaluate((e) => e.getBoundingClientRect().width * e.getBoundingClientRect().height);
  expect(await area('sales.orders')).toBeGreaterThan(await area('hr.events'));
  // A narrow tile keeps the whole name, on two lines or in its bubble: the drawing has a native one.
  const small = page.getByTestId('org-family-mobile.metrics');
  await expect(small.locator(':scope > title')).toContainText('mobile.metrics');
  await expect(small).toHaveAttribute('aria-label', /mobile\.metrics/);
  // A family in trouble counts its pairs, in the column once chosen, and the way out leads to the flow of the family.
  const r = await page.request.get('/api/v1/clusters/large/families?limit=1000');
  const sick = ((await r.json()).items as { name: string; trouble?: number }[]).find((f) => f.trouble)!;
  await page.getByTestId(`org-family-${sick.name}`).click();
  await expect(page.getByTestId('side-panel')).toContainText(/\d\s+sur\s+\d/);
  await page.getByTestId('family-detail-flows').click();
  await expect(page).toHaveURL(/\/flow\?.*family=/);

  await page.goto('/c/large/org');
  await tile.click();
  await page.getByTestId('family-detail-topics').click();
  await expect(page).toHaveURL(/tab=topics&family=sales\.orders/);
  await expect(page.locator('[data-testid="critere"][data-param="family"]')).toContainText('sales.orders');
  await page.getByTestId('org-as-table').click();
  await expect(page.getByTestId('org-range')).toContainText('sur 2');
  const first = page.getByTestId('org-topics').locator('tbody tr').first();
  await expect(first).toContainText('sales.orders');
});

test('the lists page through the API, 25,000 topics are never loaded', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (/\/clusters\/large\/topics\?/.test(r.url())) asked.push(r.url());
  });
  await page.goto('/c/large/org?tab=topics&as=table');
  await expect(page.getByTestId('org-range')).toContainText('sur 25');
  await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(200);
  await page.getByTestId('org-next').click();
  await expect(page.getByTestId('org-range')).toContainText('201–400');
  await expect(page).toHaveURL(/offset=200/);
  // The table asks for a page; the figures of the screen ask for the short lines, bounded at 10,000 (c1 fiche): never the whole list.
  for (const url of asked) {
    const q = new URL(url).searchParams;
    expect(q.get('limit')).toBe(q.get('rows') === 'short' ? '10000' : '200');
  }
  await page.getByTestId('org-filter').fill('fraud.audit');
  await expect(page).toHaveURL(/q=fraud\.audit/);
  await expect(page.getByTestId('org-topics').locator('tbody tr').first()).toContainText('fraud.audit');
});

test('the sort and the family are the server\'s: on the whole list, not on a page', async ({ page }) => {
  const asked: URL[] = [];
  page.on('request', (r) => {
    if (/\/clusters\/large\/topics\?/.test(r.url())) asked.push(new URL(r.url()));
  });
  await page.goto('/c/large/org?tab=topics&as=table&family=sales.orders');
  await expect(page.getByTestId('org-range')).toContainText('sur 2');
  await page.getByTestId('sort-partitions').click();
  await expect(page).toHaveURL(/sort=partitions&dir=desc/);
  // The biggest of 2,192 topics, whatever the first page was.
  await expect(page.getByTestId('org-topics').locator('tbody tr').first().locator('td[data-col="partitions"]')).toHaveText(/^48\b/);
  // The page of the table is asked 200 rows at a time; the figures and the drawing above ask for their own.
  const secondTable = () => asked.filter((u) => u.searchParams.get('limit') === '200');
  const last = secondTable()[secondTable().length - 1].searchParams;
  expect(last.get('family')).toBe('sales.orders');
  expect(last.get('q')).toBeNull();
  expect(last.get('sort')).toBe('partitions');
  expect(last.get('desc')).toBe('true');
  await expect(page.getByTestId('org')).not.toContainText('Tri sur');
  // A column the API does not sort has no button.
  await expect(page.getByTestId('sort-replication')).toHaveCount(0);
  // The filter narrows the family, it does not replace it.
  await page.getByTestId('org-filter').fill('.eu.');
  await expect(page).toHaveURL(/q=\.eu\./);
  await expect(page.locator('[data-testid="critere"][data-param="family"]')).toBeVisible();
  await expect.poll(() => secondTable()[secondTable().length - 1].searchParams.get('family')).toBe('sales.orders');
});

test('a list sorts on its columns and remembers it in the address', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics&as=table');
  await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(6);
  await page.getByTestId('sort-partitions').click();
  await expect(page).toHaveURL(/sort=partitions&dir=desc/);
  await expect(page.getByTestId('org-topics').locator('tbody tr').first()).toContainText('clickstream');
  await page.getByTestId('sort-partitions').click();
  await expect(page.getByTestId('org-topics').locator('tbody tr').last()).toContainText('clickstream');
  await screen(page, 'org-tab-groups');
  // Consumer groups open on their drawing: the table is the other view.
  await page.getByTestId('org-as-table').click();
  await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(4);
});

test('the page of a topic shows where its partitions are, broker by broker', async ({ page }) => {
  await page.goto('/c/demo/t/hot-events?tab=partitions');
  // Three partitions of three copies: each of the first three brokers leads one and holds three, the fifth holds none.
  for (const id of [1, 2, 3]) await expect(page.getByTestId(`topic-broker-${id}`)).toHaveAttribute('aria-label', /: 1 leader, 3 copies(,|$)/);
  await expect(page.getByTestId('topic-broker-5')).toHaveAttribute('aria-label', /: 0 leaders?, 0 copies?(,|$)/);
  await expect(page.locator('[data-testid^="partition-row-"] rect.paper')).toHaveCount(9);

  // The groups that read it are on the Description.
  await page.goto('/c/demo/t/hot-events?tab=description');
  await expect(page.getByTestId('topic-readers')).toContainText('aucun consumer group');
  await page.goto('/c/demo/t/orders?tab=description');
  await expect(page.getByTestId('topic-reader-billing')).toBeVisible();
  await page.goto('/c/demo/t/orders');
  await page.getByTestId('topic-flow-physical').click();
  await expect(page).toHaveURL(/\/flow\?topic=orders/);
  await expect(page.getByTestId('flow')).toBeVisible();
});

test('what a hovered copy says is its partition, its broker and its role', async ({ page }) => {
  await page.goto('/c/demo/t/hot-events?tab=partitions');
  const copies = page.getByTestId('partition-row-1').locator('g:has(> rect.paper)');
  await expect(copies).toHaveCount(3);
  for (let i = 0; i < 3; i++) {
    await copies.nth(i).hover();
    await expect(page.locator('#tip-bubble')).toContainText(/p1 sur le broker [123], .+\s: (leader|copie à jour)/);
  }
});

test('the page of a group shows its state, its members and its lag by partition', async ({ page }) => {
  const s = await scenario(page);
  // Its members are the rows of the Balance, its partitions the rows of the table of the map.
  await page.goto('/c/demo/g/billing?view=members&sub=balance');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'ok');
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
  await page.goto('/c/demo/g/billing?view=topics&sub=map&form=table');
  await expect(page.getByTestId('group-lag-row')).toHaveCount(6);
  await page.goto(`/c/demo/g/analytics?at=${behind(s)}&view=topics&sub=map&form=table`);
  // Stopped with a lag, the retention far: to watch (v0.42, choice A).
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'warn');
  const widths = await page.locator('[data-testid="group-lag-row"] .mini rect.track + rect').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().width));
  expect(Math.max(...widths)).toBeGreaterThan(20);
  // « Ouvrir dans Flux » is a shortcut of the tab Description (where the flow of the group lives), not a button of the head.
  await page.getByTestId('group-view-description').click();
  await page.getByTestId('group-flow-physical').click();
  await expect(page).toHaveURL(/\/flow\?.*group=analytics/);
});

test('a date that has no such object says so', async ({ page }) => {
  await page.goto('/c/demo/t/nope');
  await expect(page.getByTestId('topic-unknown')).toContainText('nope');
  await page.goto('/c/demo/g/nope');
  await expect(page.getByTestId('group-unknown')).toContainText('nope');
});

test('the search opens with / and Ctrl+K, groups its results and walks with the keyboard', async ({ page }) => {
  await page.goto('/c/demo');
  await expect(page.getByTestId('board-plan')).toBeVisible();
  const input = page.getByTestId('search-input');
  await page.keyboard.press('/');
  await expect(input).toBeFocused();
  await input.fill('a');
  const results = page.getByTestId('search-results');
  await expect(results).toContainText('Machines');
  await expect(results).toContainText('Topics');
  await expect(results).toContainText('Consommateurs');
  // Enter on the second hit, the first machine being the first.
  await page.keyboard.press('ArrowDown');
  await expect(page.locator('[data-testid="search-hit"][aria-selected="true"]')).toContainText('kafka-b');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/c\/demo\/m\/kafka-b/);

  await page.keyboard.press('Control+k');
  await expect(input).toBeFocused();
  await input.fill('billing');
  await page.getByTestId('search-hit').first().hover();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/c\/demo\/g\/billing/);

  await page.keyboard.press('/');
  await input.fill('orders');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/c\/demo\/t\/orders/);

  await page.keyboard.press('/');
  await input.fill('9');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/c\/demo\/b\/9/);

  // Esc leaves, and a / typed in a field stays in it.
  await page.keyboard.press('/');
  await input.fill('x');
  await page.keyboard.press('Escape');
  await expect(input).not.toBeFocused();
});

test('the words of the flow come in both languages', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/flow?at=${behind(s)}`);
  await expect(page.getByTestId('flow')).toContainText('sans lecteur');
  await expect(line(page, 'group', 'analytics')).toContainText('arrêté');
  await prefs(page).lang('en');
  await expect(page.getByTestId('flow')).toContainText('without a reader');
  await expect(line(page, 'group', 'analytics')).toContainText('stopped');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('flow')).toContainText('sans lecteur');
});

// Large has just started: live is its only date with a reading for sure.
async function largeDate(page: Page): Promise<number> {
  const r = await page.request.get('/api/v1/clusters/large/summary');
  return (await r.json()).at;
}

// A family that the cluster does not have is not a family with nothing in it: the screen says so, and the way back to the Flux stays.
test('a family that does not exist says so, and a family with no topic left by the search does not', async ({ page }) => {
  test.setTimeout(90_000);
  await largeDate(page);
  await page.goto('/c/large/flow?family=shop');
  await expect(page.getByTestId('flow-unknown')).toHaveText('Aucune famille « shop » dans ce cluster.', { timeout: 30_000 });
  await expect(page.getByTestId('flow-none')).toHaveCount(0);
  // The zoomed family is the last level of the trail: the screen has no other title.
  await expect(page.getByRole('navigation', { name: 'Position dans la hiérarchie' }).locator('strong')).toHaveText('shop');
  await expect(page.getByRole('link', { name: /Zoom arrière/ })).toBeVisible();
  // The way back leaves the family: the message never shows again, not even once with the name emptied (« Aucune famille «  »).
  await page.evaluate(() => {
    const w = window as unknown as { __emptyName: boolean };
    w.__emptyName = false;
    new MutationObserver(() => {
      const text = document.querySelector('[data-testid="flow-unknown"]')?.textContent ?? '';
      if (/«\s*»/.test(text)) w.__emptyName = true;
    }).observe(document.body, { childList: true, subtree: true, characterData: true });
  });
  await page.getByRole('navigation', { name: 'Position dans la hiérarchie' }).getByRole('link', { name: 'Zoom arrière : Flux', exact: true }).click();
  await expect(page).not.toHaveURL(/family=/);
  await expect(page.getByTestId('flow-unknown')).toHaveCount(0);
  await page.waitForTimeout(1500);
  expect(await page.evaluate(() => (window as unknown as { __emptyName: boolean }).__emptyName), 'the message with an empty name').toBe(false);
  // A family of the cluster that the search leaves empty: nothing answers, but the family is there.
  await page.goto('/c/large/flow?family=sales.orders&q=zzzzzz');
  await expect(page.getByTestId('flow-none')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('flow-unknown')).toHaveCount(0);
});

// Each text of a node has its place: the counters of trouble (« 1 sur 6 ↗ », « 23 sur 1 134 ») leave their room to the names, from 1280 to 1920 px.
test('the labels of a family of many topics do not cover each other, from 1280 to 1920 px', async ({ page }) => {
  test.setTimeout(120_000);
  await largeDate(page);
  for (const width of [1280, 1600, 1920]) {
    await page.setViewportSize({ width, height: 1000 });
    await page.goto('/c/large/flow?family=sales.orders');
    await expect(page.getByTestId('flow-topic').first()).toBeVisible({ timeout: 30_000 });
    // Once the nodes have come to rest (they glide to their place when the reading is renewed).
    await expect.poll(() => page.evaluate(overlapping), { message: `${width} px`, timeout: 20_000 }).toEqual([]);
  }
});

// The readers of the physical Flux of `large` (groups too numerous for a curve): the mention of the missing curve is in the bubble, so
// that the nodes, three lines before, do not cover each other.
test('the physical Flux of a cluster of many groups has no label over another, from 1280 to 1920 px', async ({ page }) => {
  test.setTimeout(120_000);
  await largeDate(page);
  for (const width of [1280, 1600, 1920]) {
    await page.setViewportSize({ width, height: 1000 });
    await page.goto('/c/large/flow?view=physical');
    await expect(page.getByTestId('flow-broker').first()).toBeVisible({ timeout: 30_000 });
    await expect(page.getByText('trop de topics pour une courbe')).toHaveCount(0);
    await expect.poll(() => page.evaluate(overlapping), { message: `${width} px`, timeout: 20_000 }).toEqual([]);
  }
});

// Human pass of the frame: the zoomed flow names its object once (the title of the line of the object), the way up leads to the level above.
test('a zoomed family is named once in the frame, on the line of the object', async ({ page }) => {
  await page.goto('/c/large/flow?family=sales.orders');
  await expect(page.getByTestId('flow')).toBeVisible();
  const line = page.locator('[data-testid="screen"] .entete');
  const trail = line.getByRole('navigation', { name: 'Position dans la hiérarchie' });
  await expect(trail.locator('strong')).toHaveText('sales.orders');
  await expect(line.getByText('sales.orders')).toHaveCount(1);
  // Nowhere else as a title of the screen.
  await expect(page.getByTestId('screen').getByRole('heading', { level: 1, name: /sales\.orders/ })).toHaveCount(0);
});
