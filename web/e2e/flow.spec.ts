import { test, expect, type Page, type Route } from '@playwright/test';
import { after, appearsIn, behind, during, issue, login, scenario } from './helpers';
import { exitVia, zoomOn } from './flow-panel';
import { overlapping } from './overlap';
import { prefs, screen, timeline } from './frame-helpers';

const node = (page: Page, id: string) => page.getByTestId(`flow-node-${id}`);

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the tabs keep the date and the window', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${after(s)}&win=6h`);
  await screen(page, 'tab-flow');
  await expect(page).toHaveURL(new RegExp(`/c/demo/flow\\?at=${after(s)}&win=6h`));
  await expect(page.getByTestId('flow')).toBeVisible();
  await screen(page, 'tab-org');
  await expect(page).toHaveURL(new RegExp(`/c/demo/org\\?at=${after(s)}&win=6h`));
  await screen(page, 'tab-overview');
  await expect(page).toHaveURL(new RegExp(`/c/demo\\?at=${after(s)}&win=6h`));
  await expect(page.getByTestId('cluster-map')).toBeVisible();
});

test('the flow of the bench reads as the oracle says', async ({ page }) => {
  const s = await scenario(page);
  // The rate of the direct: at a date of the accelerated replay it comes from
  // an aggregate over few points, and says less.
  await page.goto('/c/demo/flow');
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'families');
  await expect.poll(async () => Number((await node(page, 'f:clickstream').textContent())?.match(/(\d+) msg\/s/)?.[1])).toBeGreaterThan(54);
  expect(Number((await node(page, 'f:clickstream').textContent())?.match(/(\d+) msg\/s/)?.[1])).toBeLessThan(66);

  // The states of the scenario, before the stopped group catches up.
  await page.goto(`/c/demo/flow?at=${behind(s)}`);
  await expect(node(page, 'gf:analytics')).toBeVisible();

  // Without reader, apart from the chart.
  const silent = page.getByTestId('flow-noreader');
  for (const name of ['audit-log', 'legacy-events', 'hot-events']) await expect(silent).toContainText(name);
  await expect(silent).not.toContainText('orders');

  await expect(node(page, 'gf:clickstream')).toHaveAttribute('data-state', 'bad');
  // A stopped group with a lag and no threat from the retention is to watch (v0.42, choice A).
  await expect(node(page, 'gf:analytics')).toHaveAttribute('data-state', 'warn');
  // The node draws what fits: that the group is stopped is told in its card.
  await node(page, 'gf:analytics').locator('.name').first().hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText('arrêté');
  await expect(node(page, 'gf:billing')).toHaveAttribute('data-state', 'ok');
  await node(page, 'gf:billing').locator('.name').first().hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText('2 membres');

  // A stopped group has no rate and stays visible, dashed: every ribbon that
  // comes to it from a rack.
  const stopped = page.locator('[data-testid="flow-link"][data-target="gf:analytics"]');
  await expect(stopped.first()).toHaveAttribute('data-stopped', 'true');
  const looks = await stopped.evaluateAll((els) => els.map((e) => ({ stopped: e.getAttribute('data-stopped'), width: parseFloat(getComputedStyle(e).strokeWidth), dash: getComputedStyle(e).strokeDasharray })));
  for (const look of looks) {
    expect(look.stopped).toBe('true');
    expect(look.width).toBeGreaterThanOrEqual(3);
    expect(look.dash).not.toBe('none');
  }
});

test('a click zooms: family, topic, group, with the way back', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/large/flow?at=${await largeDate(page)}`);
  const first = page.locator('[data-testid^="flow-node-f:"]').first();
  const family = (await first.getAttribute('data-testid'))?.replace('flow-node-f:', '') ?? '';
  // A topic stands in the middle of the flow now: its name and its bar catch the pointer.
  await zoomOn(page, first);
  await expect(page).toHaveURL(new RegExp(`family=${family}`));
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'family');
  await expect(page.getByRole('heading', { level: 1 })).toContainText(family);
  const topicNode = page.locator('[data-testid^="flow-node-t:"]').first();
  const topic = (await topicNode.getAttribute('data-testid'))?.replace('flow-node-t:', '') ?? '';
  await zoomOn(page, topicNode);
  await expect(page).toHaveURL(new RegExp(`topic=${topic}`));
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'topic');
  // The trail goes back up one level at a time.
  const crumbs = page.getByRole('navigation', { name: 'Position dans la hiérarchie' });
  // The line of the object keeps the way up to the level above only (« Zoom arrière : <kind> <name> »), one level at a time.
  const up = (name: string) => crumbs.getByRole('link', { name: new RegExp(`^Zoom arrière : (\\S+ )*${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`) });
  await expect(up(family)).toBeVisible();
  await up(family).click();
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'family');
  await up('Flux').click();
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'families');

  // A family of groups has its own zoom, then its groups, then their page.
  await page.goto(`/c/demo/flow?at=${after(s)}`);
  await zoomOn(page, node(page, 'gf:clickstream'));
  await expect(page).toHaveURL(/group_family=clickstream/);
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'group_family');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Famille de consumer groups clickstream');
  await zoomOn(page, node(page, 'g:clickstream-agg'));
  await expect(page).toHaveURL(/group=clickstream-agg/);
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'group');
  await expect(crumbs.getByRole('link', { name: /^Zoom arrière : .*clickstream$/ })).toBeVisible();
  // Zoomed on it already: no zoom in its panel, and the way out leads to its page.
  await exitVia(page, node(page, 'g:clickstream-agg'), 'groups');
  await expect(page).toHaveURL(/\/g\/clickstream-agg/);
});

test('the folded nodes lead to the organization', async ({ page }) => {
  await page.goto('/c/large/flow');
  await exitVia(page, node(page, 'others:topics'), 'topics');
  await expect(page).toHaveURL(/\/org\?tab=topics/);
  await expect(page.getByTestId('org-blocks')).toBeVisible();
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

test('hovering a node isolates its ribbons, a ribbon tells its figures', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/flow?at=${await measuredDate(page, after(s))}`);
  await node(page, 'gf:billing').hover();
  await expect(page.locator('[data-testid="flow-link"][data-target="gf:billing"]').first()).toHaveClass(/lit/);
  await expect(page.locator('[data-testid="flow-link"][data-target="gf:clickstream"]').first()).toHaveClass(/dim/);
  await expect(node(page, 'gf:clickstream')).toHaveClass(/faded/);
  await page.mouse.move(0, 0);
  await expect(page.locator('[data-testid="flow-link"][data-target="gf:clickstream"]').first()).not.toHaveClass(/dim/);

  const ribbon = page.locator('[data-testid="flow-link"][data-target="gf:clickstream"]').first();
  const box = await ribbon.boundingBox();
  await page.mouse.move((box?.x ?? 0) + (box?.width ?? 0) / 2, (box?.y ?? 0) + (box?.height ?? 0) / 2);
  const tip = page.getByTestId('flow-tip');
  await expect(tip).toContainText('clickstream');
  await expect(tip).toContainText('msg/s');
  await expect(tip).toContainText('messages de retard');
  // The ribbon says when the groups catch up (the lag over what is read less what is produced), no longer the lag over the speed of
  // reading ("≈ …" before): clickstream reads 30 msg/s of a topic written at 60, it does not catch up, and its base is said.
  await expect(tip).toContainText('Rattrapage : ne rattrape pas');
  // The produced speed comes from a window of 5 minutes of the simulated data (60 or 61 according to the instant): the sentence is checked by its form, the read speed (fixed by the simulator) and the window said.
  await expect(tip).toContainText(/au rythme actuel : 30 msg\/s lus, \d+ msg\/s produits \(sur 5 min\)/);
});

// v28, lot 7 (catalogue): the bar of the view holds on one line from 1280 px, whatever the zoom; the nodes say their name and their figures
// whole in their bubble, since the column cuts them.
test('the bar of the view stays on one line from 1280 to 1920 px, and the nodes say what the column cuts', async ({ page }) => {
  const oneLine = () =>
    page.getByTestId('viewbar').evaluate((bar) => {
      const rects = [...bar.children].map((e) => e.getBoundingClientRect()).filter((r) => r.width > 0 && r.height > 0);
      return !rects.some((a) => rects.some((b) => b.top >= a.bottom - 1));
    });
  for (const width of [1280, 1920]) {
    await page.setViewportSize({ width, height: 900 });
    for (const url of ['/c/demo/flow', '/c/demo/flow?view=physical&lag=time', '/c/demo/flow?group_family=clickstream']) {
      await page.goto(url);
      await expect(page.getByTestId('flow-lag-unit')).toBeVisible();
      expect(await oneLine(), `${width} px, ${url}`).toBe(true);
    }
  }
  // The export keeps its name for the bubble and the screen readers: the bar has no room for it in words.
  await expect(page.getByTestId('export-button')).toHaveAttribute('aria-label', 'Exporter en JSON');

  // Every node carries its name and its figures in its description for the screen readers, and its card says them at the hover.
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/c/demo/flow?view=physical');
  await expect(node(page, 'f:clickstream')).toBeVisible();
  const hits = page.locator('[data-testid^="flow-node-"] a.hit');
  const n = await hits.count();
  expect(n).toBeGreaterThan(5);
  for (let i = 0; i < n; i++) {
    const hit = hits.nth(i);
    const [said, name, facts, cardName, more] = await hit.evaluate((e) => [
      e.getAttribute('aria-description') ?? '',
      e.querySelector('.name')?.textContent ?? '',
      (e.querySelector('.facts')?.textContent ?? '').replace(/\s+/g, ' ').trim(),
      e.querySelector('.name')?.firstChild?.textContent ?? '',
      (e.querySelector('.more')?.textContent ?? '').replace(/\s+/g, ' ').trim(),
    ]);
    expect(said, `node ${i}`).toContain(name.trim());
    expect(said, `node ${i}`).toContain(facts);
    // The card of the same node says them too: its name (without what the node adds after it) and the figure.
    await hit.locator('.name').hover();
    await expect(page.getByTestId('flow-node-tip-name'), `node ${i}`).toContainText(cardName.trim());
    await expect(page.getByTestId('flow-node-tip'), `node ${i}`).toContainText(facts);
    // The secondary facts, drawn only on a tall node, are read and said by the card as well.
    if (more) {
      expect(said, `node ${i}`).toContain(more);
      // (the card gives the partitions of a member on a row of its own: each fact is checked, not their line)
      for (const fact of more.split(' · ')) await expect(page.getByTestId('flow-node-tip'), `node ${i}`).toContainText(fact);
    }
  }
  await node(page, 'f:clickstream').locator('.name').first().hover(); // the words of a middle node, not the blank beside them
  await expect(page.getByTestId('flow-node-tip')).toContainText(/clickstream\n?.*msg\/s produits/s);
});

test('ribbons and nodes live from a reading to the next, the replay runs on the flow', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/flow?at=${behind(s)}&win=1h`);
  await timeline(page);
  await node(page, 'gf:analytics').evaluate((e) => e.setAttribute('data-mark', 'kept'));
  await page.getByRole('button', { name: 'Maintenant' }).click();
  // The analytics group has caught up: the same node changes colour, nothing is redrawn.
  await expect(node(page, 'gf:analytics')).toHaveAttribute('data-state', 'ok', { timeout: 8000 });
  await expect(node(page, 'gf:analytics')).toHaveAttribute('data-mark', 'kept');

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
  await expect(page.locator('[data-testid^="flow-node-f:"]').first()).toBeVisible();
  // The share in trouble grows in the first minutes of the simulator: green and
  // amber at first, amber after. Never all red, and the counters keep telling
  // the families apart.
  const states = await page.locator('[data-testid^="flow-node-f:"], [data-testid^="flow-node-gf:"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-state')));
  expect(states.filter((s) => s === 'bad').length).toBeLessThan(states.length / 2);
  // Trouble clusters on a few domains: the colour tells the families apart.
  expect(new Set(states).size).toBeGreaterThan(1);
  const counts = await page.locator('[data-testid^="flow-trouble-"]').allTextContents();
  expect(new Set(counts).size).toBeGreaterThan(8);
  await page.goto('/c/large/org');
  await expect(page.getByTestId('org-family-sales.orders')).toBeVisible();
  const tiles = await page.locator('[data-testid^="org-family-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-state')));
  expect(tiles.filter((s) => s === 'bad').length).toBeLessThan(tiles.length / 2);
});

test('one stopped group does not hide in a healthy family: the counter tells it and leads to it', async ({ page }) => {
  test.setTimeout(120_000);
  // `demo` replays its scenario in its first 30 s: while it plays, a real family is in trouble (orders, stopped) and has a counter of its
  // own, so that « only one counter » depends on how soon after the start of the server the test runs. It is over when the clock of the
  // cluster is the one of the day.
  await expect.poll(async () => Math.abs(Date.now() - ((await (await page.request.get('/api/v1/clusters/demo/flow')).json()).at as number)), { timeout: 90_000, intervals: [2000] }).toBeLessThan(120_000);
  await page.route('**/api/v1/clusters/demo/flow*', async (route: Route) => {
    const res = await route.fetch();
    const flow = await res.json();
    for (const n of flow.groups) if (n.id === 'gf:billing') Object.assign(n, { state: 'ok', pairs: 605, trouble: 3 });
    for (const l of flow.links) if (l.target === 'gf:billing') Object.assign(l, { state: 'ok', pairs: 40, trouble: 2 });
    await route.fulfill({ response: res, json: flow });
  });
  await page.goto('/c/demo/flow');
  // The counter is a link to another tab: the pictogram of the tab and the arrow stand beside the words.
  await expect(page.getByTestId('flow-trouble-gf:billing')).toHaveText('3 sur 605↗');
  await expect(page.getByTestId('flow-trouble-gf:billing').getByTestId('flow-picto-trouble')).toBeAttached();
  await expect(node(page, 'gf:billing')).toHaveAttribute('data-state', 'ok');
  // Nothing on what is not in trouble, nor on a pair alone, whose state is exact.
  await expect(page.getByTestId('flow-trouble-gf:payments')).toHaveCount(0);
  await expect(page.locator('[data-testid^="flow-trouble-"]')).toHaveCount(1);

  // The ribbon tells it too, when its node is hovered and under the pointer.
  await node(page, 'gf:billing').hover();
  await expect(page.getByTestId('flow-link-trouble').first()).toHaveText('2 sur 40');
  const ribbon = page.locator('[data-testid="flow-link"][data-target="gf:billing"]').first();
  const box = await ribbon.boundingBox();
  await page.mouse.move((box?.x ?? 0) + (box?.width ?? 0) / 2, (box?.y ?? 0) + (box?.height ?? 0) / 2);
  await expect(page.getByTestId('flow-tip')).toContainText('2 sur 40 en difficulté');

  await page.getByTestId('flow-trouble-gf:billing').click();
  await expect(page).toHaveURL(/\/org\?tab=groups&sort=lag&dir=desc&family=billing/);
  await expect(page.getByTestId('org-family')).toContainText('billing');
  await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(1);
});

test('what is folded on both sides stays in the back', async ({ page }) => {
  await page.goto('/c/large/flow?family=sales.orders');
  const rest = page.locator('[data-testid="flow-link"][data-rest="true"]');
  await expect(rest.first()).toBeAttached();
  const looks = await rest.evaluateAll((els) =>
    els.map((e) => {
      const c = getComputedStyle(e);
      return { opacity: Number(c.strokeOpacity), stroke: c.stroke, dash: c.strokeDasharray };
    }),
  );
  for (const look of looks) {
    expect(look.opacity).toBeLessThanOrEqual(0.25);
    expect(look.dash).toBe('none');
  }
  const look = looks[0];
  const neutral = await page.evaluate(() => {
    const probe = document.createElement('i');
    probe.style.color = 'var(--role-follower)';
    document.body.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  });
  expect(look.stroke).toBe(neutral);
});

test('a large cluster: legible and drawn in under 3 s, 13 or 31 nodes', async ({ page }) => {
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
  const drawn = await appearsIn(page, '[data-testid="flow-link"]', t0, { timeout: 10_000 });
  await expect(page.locator('[data-testid="flow-link"]').first()).toBeVisible();
  expect(drawn).toBeLessThan(3000);
  expect(await page.locator('[data-testid^="flow-node-"]').count()).toBeGreaterThanOrEqual(13);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

  // Zoomed, the height follows the nodes and the labels do not overlap.
  await page.goto('/c/large/flow?family=sales.orders');
  await expect(page.locator('[data-testid^="flow-node-t:"]').first()).toBeVisible();
  await expect.poll(() => page.locator('[data-testid^="flow-node-g:"]').count()).toBeGreaterThanOrEqual(30);
  const tops = await page.locator('[data-testid^="flow-node-g:"] .label').evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).sort((a, b) => a.top - b.top).map((r) => [r.top, r.bottom]));
  for (let i = 1; i < tops.length; i++) expect(tops[i][0]).toBeGreaterThanOrEqual(tops[i - 1][1] - 1);
});

test('a problem of one group leads to its flow, a problem of topics keeps the map', async ({ page }) => {
  const s = await scenario(page);
  await page.goto('/c/demo');
  await issue(page, 'growing_lag').click();
  await expect(page).toHaveURL(/\/c\/demo\/flow\?group=clickstream-agg/);
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'group');

  await page.goto(`/c/demo?at=${during(s)}`);
  await issue(page, 'exposed_machine').click();
  await expect(page).toHaveURL(/\/c\/demo\?.*focus=exposed_machine/);
  await expect(page.getByTestId('cluster-map')).toBeVisible();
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
  // A narrow tile keeps the whole name, on two lines or in its bubble.
  const small = page.getByTestId('org-family-mobile.metrics');
  await small.hover();
  await expect(page.locator('#tip-bubble')).toContainText('mobile.metrics');
  expect(await small.locator('.nom').evaluate((e) => e.scrollWidth <= e.clientWidth + 1)).toBe(true);
  await expect(small).toContainText('mobile.metrics');
  // A family in trouble counts its pairs, and the counter leads to the flow of the family.
  const count = page.locator('[data-testid^="org-trouble-"]').first();
  await expect(count).toHaveText(/^\d[\d\s\u202f]* sur \d/);
  await count.click();
  await expect(page).toHaveURL(/\/flow\?family=/);

  await page.goto('/c/large/org');
  await tile.click();
  await expect(page).toHaveURL(/tab=topics&family=sales\.orders/);
  await expect(page.getByTestId('org-family')).toContainText('sales.orders');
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
  await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(100);
  await page.getByTestId('org-next').click();
  await expect(page.getByTestId('org-range')).toContainText('101–200');
  await expect(page).toHaveURL(/offset=100/);
  for (const url of asked) expect(new URL(url).searchParams.get('limit')).toBe('100');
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
  await expect(page.getByTestId('org-topics').locator('tbody tr').first().locator('td').nth(1)).toHaveText(/^48\b/); // the count, then its pads ("+24" beyond the drawn ones, v34 D1)
  const last = asked[asked.length - 1].searchParams;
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
  await expect(page.getByTestId('org-family')).toBeVisible();
  await expect.poll(() => asked[asked.length - 1].searchParams.get('family')).toBe('sales.orders');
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
  await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(4);
});

test('the page of a topic shows where its partitions are, a hover lights their replicas', async ({ page }) => {
  await page.goto('/c/demo/t/hot-events?tab=placement');
  for (const id of [1, 2, 3]) await expect(page.getByTestId(`topic-broker-${id}`)).toHaveAttribute('data-replicas', '3');
  await expect(page.getByTestId('topic-broker-5')).toHaveAttribute('data-replicas', '0');
  // Three partitions, one leader of each on its broker.
  await expect(page.locator('.part[data-role="leader"]')).toHaveCount(3);
  await expect(page.locator('.part[data-role="follower"]')).toHaveCount(6);

  // The grid: a row per partition, a tile per copy under its broker; the hovered row and the brokers that hold it light up.
  await page.getByTestId('topic-grid-row-0').locator('a.part[data-role]').first().hover();
  await expect(page.getByTestId('topic-grid-row-0')).toHaveClass(/\bon\b/);
  for (const id of [1, 2, 3]) await expect(page.getByTestId(`topic-broker-${id}`)).toHaveClass(/\blit\b/);
  await expect(page.getByTestId('topic-broker-5')).not.toHaveClass(/\blit\b/);

  // The groups that read it are on the Résumé.
  await page.goto('/c/demo/t/hot-events?tab=description');
  await expect(page.getByTestId('topic-readers')).toContainText('Aucun consumer group');
  await page.goto('/c/demo/t/orders?tab=description');
  await expect(page.getByTestId('topic-reader-billing')).toBeVisible();
  await page.goto('/c/demo/t/orders');
  await page.getByTestId('topic-flow').click();
  await expect(page).toHaveURL(/\/flow\?topic=orders/);
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'topic');
});

test('what a hovered copy says stands above the map, never over a copy it lights', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await page.goto('/c/demo/t/hot-events?tab=placement');
  const said = page.getByTestId('topic-hover');
  await expect(said).toContainText('Survolez une copie');
  for (const broker of [1, 2, 3]) {
    await page.getByTestId('topic-grid-row-1').locator('a.part', { hasText: new RegExp(`^${broker}$`) }).hover();
    await expect(said).toContainText(`Partition 1 sur le broker ${broker}`);
    await expect(said).toContainText('Réplicas : 2, 3, 1');
    await expect(page.getByTestId('topic-grid-row-1')).toHaveClass(/\bon\b/);
    // No floating bubble, and the strip covers none of the copies lit.
    await expect(page.locator('#tip-bubble')).not.toBeVisible();
    const box = await said.evaluate((e) => e.getBoundingClientRect().toJSON());
    const lit = await page.getByTestId('topic-grid-row-1').locator('a.part').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().toJSON()));
    for (const r of lit) expect(r.bottom <= box.top || r.top >= box.bottom || r.right <= box.left || r.left >= box.right, JSON.stringify({ box, r })).toBe(true);
  }
  await page.mouse.move(0, 0);
  await expect(said).toContainText('Survolez une copie');
});

test('the page of a group shows its state, its members and its lag by partition', async ({ page }) => {
  const s = await scenario(page);
  // Its members are the rows of the Balance, its partitions the rows of the table of the map.
  await page.goto('/c/demo/g/billing?view=members&sub=balance');
  await expect(page.getByTestId('group-state')).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
  await page.goto('/c/demo/g/billing?view=topics&sub=map&form=table');
  await expect(page.getByTestId('group-lag-row')).toHaveCount(6);
  await page.goto(`/c/demo/g/analytics?at=${behind(s)}&view=topics&sub=map&form=table`);
  // Stopped with a lag, the retention far: to watch (v0.42, choice A).
  await expect(page.getByTestId('group-state')).toHaveAttribute('data-state', 'warn');
  const widths = await page.locator('[data-testid="group-lag-row"] .track i').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().width));
  expect(Math.max(...widths)).toBeGreaterThan(20);
  // « Ouvrir dans Flux » is a shortcut of the tab Description (where the flow of the group lives), not a button of the head.
  await page.getByTestId('group-view-description').click();
  await page.getByTestId('group-flow').click();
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
  await expect(page.getByTestId('cluster-map')).toBeVisible();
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
  await expect(page.getByTestId('flow')).toContainText('Sans lecteur');
  await prefs(page).lang('en');
  await expect(page.getByTestId('flow')).toContainText('Without reader');
  await node(page, 'gf:analytics').locator('.name').first().hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText('stopped');
  await node(page, 'gf:billing').locator('.name').first().hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText('2 members');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('flow')).toContainText('Sans lecteur');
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
  await expect(page.getByRole('heading', { level: 1 })).toContainText('shop');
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
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'families');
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
    await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'family', { timeout: 30_000 });
    await expect(page.locator('[data-testid^="flow-trouble-"]').first()).toBeVisible({ timeout: 30_000 });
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
    await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'families', { timeout: 30_000 });
    await expect(page.locator('[data-testid^="flow-node-"]').first()).toBeVisible({ timeout: 30_000 });
    await expect(page.getByText('trop de topics pour une courbe')).toHaveCount(0);
    await expect.poll(() => page.evaluate(overlapping), { message: `${width} px`, timeout: 20_000 }).toEqual([]);
  }
});

// Human pass of the frame: the zoomed flow names its object once (the title of the line of the object), the way up leads to the level above.
test('a zoomed family is named once in the frame, on the line of the object', async ({ page }) => {
  await page.goto('/c/large/flow?family=sales.orders');
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'family');
  const line = page.locator('[data-testid="screen"] .entete');
  await expect(line.getByRole('heading', { level: 1 })).toContainText('sales.orders');
  await expect(line).toHaveClass(/objet/);
  await expect(line.getByText('sales.orders')).toHaveCount(1);
  await expect(line.getByRole('navigation', { name: 'Position dans la hiérarchie' }).getByText('sales.orders')).toHaveCount(0);
});
