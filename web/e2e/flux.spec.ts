import { test, expect, type Page } from '@playwright/test';
import { after, login, readyIn, scenario } from './helpers';
import { exitVia, zoomOn } from './flow-panel';
import { measure } from './measure';

// The flow of step 6 (v4, point 4 and criterion 4): producers counted →
// topics → brokers by rack → groups, logical or physical, searched, with the
// deduced read copy and an animation that follows the rate.
const node = (page: Page, id: string) => page.getByTestId(`flow-node-${id}`);
const links = (page: Page, kind: string) => page.locator(`[data-testid="flow-link"][data-kind="${kind}"]`);

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the search narrows the Sankey, at every level, and is written in the address', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/flow');
  await expect(node(page, 'gf:clickstream')).toBeVisible();
  const before = await page.locator('[data-testid^="flow-node-"]').count();
  await page.getByTestId('flow-search').fill('billing');
  await expect(page).toHaveURL(/[?&]q=billing/);
  await expect(node(page, 'gf:clickstream')).toHaveCount(0);
  await expect(node(page, 'gf:billing')).toBeVisible();
  await expect(node(page, 'f:orders')).toBeVisible();
  await expect(node(page, 'f:clickstream')).toHaveCount(0);
  expect(await page.locator('[data-testid^="flow-node-"]').count()).toBeLessThan(before);

  // A zoom keeps the search.
  await zoomOn(page, node(page, 'f:orders'));
  await expect(page).toHaveURL(/family=orders/);
  await expect(page).toHaveURL(/q=billing/);
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'family');
  await expect(node(page, 'g:billing')).toBeVisible();
  await expect(node(page, 'g:analytics')).toHaveCount(0);
  await expect(page.getByTestId('flow-search')).toHaveValue('billing');

  // Nothing found says so; an empty search shows everything again.
  await page.getByTestId('flow-search').fill('nothing-like-it');
  await expect(page.getByTestId('flow-none')).toContainText('nothing-like-it');
  await page.getByTestId('flow-search').fill('');
  await expect(page).not.toHaveURL(/q=/);
  await expect(node(page, 'g:analytics')).toBeVisible();

  // A shared address opens the view searched, on a large cluster too.
  await page.goto('/c/large/flow?q=hr.sync');
  await expect(node(page, 'f:hr.sync')).toBeVisible({ timeout: 10_000 });
  const families = await page.locator('[data-testid^="flow-node-f:"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
  expect(families).toEqual(['flow-node-f:hr.sync']);
  await expect(page.getByTestId('flow-search')).toHaveValue('hr.sync');
});

test('the brokers stand between the topics and the groups in the physical view, by rack at the level of the cluster', async ({ page }) => {
  // Once the demo has played its scenario: while kafka-b is lost, its rack leads nothing.
  await scenario(page);
  // The logical view has no brokers at the level of the cluster.
  await page.goto('/c/demo/flow');
  await expect(node(page, 'gf:billing')).toBeVisible();
  await expect(page.locator('[data-testid^="flow-node-r:"]')).toHaveCount(0);
  await page.goto('/c/demo/flow?view=physical');
  await expect(page.getByTestId('flow-columns')).toContainText('Producteurs');
  await expect(page.getByTestId('flow-columns')).toContainText('Brokers par rack');
  for (const rack of ['dc-a', 'dc-b', 'dc-c']) {
    await expect(node(page, `r:${rack}`)).toContainText(`Rack ${rack}`);
    await expect(node(page, `r:${rack}`)).toContainText('4 brokers');
  }
  // Produced on the left, read on the right: a broker says both.
  await expect(node(page, 'r:dc-a').locator('.facts')).toContainText('produits');
  await expect(node(page, 'r:dc-a').locator('.facts')).toContainText('lus');
  // What is produced goes to the brokers, what is read leaves them.
  expect(await links(page, 'leader').evaluateAll((els) => els.every((e) => e.getAttribute('data-target')?.startsWith('r:')))).toBe(true);
  expect(await links(page, 'read').evaluateAll((els) => els.every((e) => e.getAttribute('data-source')?.startsWith('r:')))).toBe(true);
  expect(await links(page, 'read').count()).toBeGreaterThan(0);
  const x = async (id: string) => (await node(page, id).locator('.bar').boundingBox())?.x ?? 0;
  expect(await x('p:f:clickstream')).toBeLessThan(await x('f:clickstream'));
  expect(await x('f:clickstream')).toBeLessThan(await x('r:dc-a'));
  expect(await x('r:dc-a')).toBeLessThan(await x('gf:billing'));
  // The replication between brokers is a figure, not a ribbon.
  await expect(page.getByTestId('flow-replication')).toContainText(/Réplication : les suiveurs recopient [\d\s ,]+ msg\/s produits/);

  // Zoomed, the brokers one by one; a broker leads to its page.
  await page.goto('/c/demo/flow?topic=clickstream&view=physical');
  await expect(page.getByTestId('flow-columns')).toContainText('Brokers');
  const broker = page.locator('[data-testid^="flow-node-b:"]').first();
  await expect(broker).toContainText('Broker ');
  const id = (await broker.getAttribute('data-testid'))?.replace('flow-node-b:', '');
  await exitVia(page, broker, 'overview');
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/${id}`));
});

test('the producers are one anonymous node per topic, counted, never named', async ({ page }) => {
  const s = await scenario(page);
  await page.goto('/c/demo/flow');
  const producers = node(page, 'p:f:clickstream');
  await expect(producers).toContainText('4 producteurs');
  await expect(producers).toContainText('actifs ces 15 min');
  await producers.locator('.name').hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText('idempotents');
  await expect(page.getByTestId('flow-node-tip')).toContainText('jamais nommés');
  // A topic that nobody writes to has none.
  await expect(node(page, 'p:f:orders')).toContainText('0 producteur');
  // Nothing keeps them: at a past date they are not counted.
  await page.goto(`/c/demo/flow?at=${after(s)}`);
  await expect(node(page, 'p:f:clickstream')).toContainText('Producteurs non comptés');
  await expect(page.getByTestId('flow-uncounted')).toContainText('date passée');
});

test('the logical or the physical view, in the address, and from the page of a group', async ({ page }) => {
  await page.goto('/c/demo/flow?topic=orders');
  await expect(node(page, 'g:billing')).toBeVisible();
  // Logical: the partitions of the topic between it and its groups.
  await expect(page.getByTestId('flow-columns')).toContainText('Partitions');
  await expect(page.locator('[data-testid^="flow-node-pa:orders/"]').first()).toBeVisible();
  await page.getByTestId('flow-view-physical').click();
  await expect(page).toHaveURL(/view=physical/);
  await expect(page).toHaveURL(/topic=orders/);
  await expect(page.getByTestId('flow-view-physical')).toHaveAttribute('aria-pressed', 'true');
  // Physical: the brokers instead; the members come with the detail of the consumers.
  await expect(page.getByTestId('flow-columns')).toContainText('Brokers');
  await expect(page.locator('[data-testid^="flow-node-pa:"]')).toHaveCount(0);
  await expect(page.locator('[data-testid^="flow-node-m:"]')).toHaveCount(0);
  await page.getByTestId('flow-members').click();
  await expect(page).toHaveURL(/members=1/);
  await expect(page.getByTestId('flow-columns')).toContainText('Membres');
  const members = page.locator('[data-testid^="flow-node-m:billing/"]');
  await expect(members).toHaveCount(2);
  // The member says its group, its rack and its partitions in its card (the node draws what fits).
  await members.first().locator('.name').hover();
  const memberCard = page.getByTestId('flow-node-tip');
  await expect(memberCard).toContainText('billing');
  await expect(memberCard).toContainText('rack dc-');
  await expect(memberCard).toContainText('orders/');
  await page.getByTestId('flow-view-logical').click();
  await expect(page).not.toHaveURL(/view=/);
  await expect(node(page, 'g:billing')).toBeVisible();

  await page.goto('/c/demo/g/billing');
  await page.getByTestId('group-flow-physical').click();
  await expect(page).toHaveURL(/\/flow\?.*group=billing/);
  await expect(page).toHaveURL(/view=physical/);
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'group');
  // On a group the detail of the consumers is on, without being in the address.
  await expect(page.locator('[data-testid^="flow-node-m:billing/"]')).toHaveCount(2);
});

test('the copy a member reads is deduced, and says so', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/flow?topic=orders&view=physical&members=1');
  await expect(page.getByTestId('flow-deduced')).toContainText('déduite');
  await expect(page.getByTestId('flow-deduced')).toContainText(/\d+ partitions? lues? sur une copie du rack/);
  const ribbon = page.locator('[data-testid="flow-link"][data-kind="read"][data-target^="m:billing/"]').first();
  await ribbon.dispatchEvent('pointermove', { clientX: 400, clientY: 400 });
  await expect(page.getByTestId('flow-tip')).toContainText('Copie lue, déduite');
  await expect(page.getByTestId('flow-tip')).toContainText('msg/s lus');
  // The bench keeps Kafka's default: the leader, deduced too.
  await page.goto('/c/banc/flow?topic=orders&view=physical&members=1');
  await expect(page.getByTestId('flow-deduced')).toContainText('le leader');
  await expect(page.getByTestId('flow-deduced')).toContainText('déduite');
});

test('dashes run faster on a busier ribbon, stop on demand, and not at all under reduced motion', async ({ page }) => {
  await page.goto('/c/demo/flow');
  const dashes = page.getByTestId('flow-dash');
  await expect(dashes.first()).toBeAttached();
  const seen = await dashes.evaluateAll((els) => els.map((e) => ({ rate: Number(e.getAttribute('data-rate')), s: parseFloat(getComputedStyle(e).animationDuration), name: getComputedStyle(e).animationName })));
  expect(seen.every((d) => d.name.includes('flow-dash'))).toBe(true);
  const sorted = [...seen].sort((a, b) => a.rate - b.rate);
  for (let i = 1; i < sorted.length; i++) expect(sorted[i].s).toBeLessThanOrEqual(sorted[i - 1].s);
  expect(sorted[0].s).toBeGreaterThan(sorted[sorted.length - 1].s);
  // A switch named Animation, whose knob slides; its words turn it too.
  const toggle = page.getByRole('switch', { name: 'Animation' });
  await expect(toggle).toHaveAttribute('aria-checked', 'true');
  const knob = toggle.locator('.knob');
  const on = (await knob.boundingBox())?.x ?? 0;
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-checked', 'false');
  await expect(dashes).toHaveCount(0);
  await expect.poll(async () => (await knob.boundingBox())?.x ?? 0).toBeLessThan(on);
  await toggle.getByText('Animation').click();
  await expect(toggle).toHaveAttribute('aria-checked', 'true');
  await expect(dashes.first()).toBeAttached();

  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.reload();
  await expect(page.locator('[data-testid="flow-link"]').first()).toBeAttached();
  await expect(dashes).toHaveCount(0);
  await expect(page.getByTestId('flow-animate')).toBeDisabled();
  await expect(page.getByTestId('flow-animate')).toHaveAttribute('aria-checked', 'false');
});

test('the cluster by families or by topics, in the address; the search reaches what is folded', async ({ page }) => {
  await page.goto('/c/banc/flow');
  await expect(page.getByTestId('flow-level-families')).toHaveAttribute('aria-pressed', 'true');
  await expect(node(page, 'f:orders')).toBeVisible();
  await page.getByTestId('flow-level-topics').click();
  await expect(page).toHaveURL(/level=topics/);
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'topics');
  await expect(page.getByTestId('flow-level-topics')).toHaveAttribute('aria-pressed', 'true');
  // The topics and the groups themselves; the racks are the physical view's.
  await expect(node(page, 't:orders')).toBeVisible();
  await expect(page.locator('[data-testid^="flow-node-f:"]')).toHaveCount(0);
  await expect(node(page, 'g:billing')).toBeVisible();
  await expect(page.locator('[data-testid^="flow-node-gf:"]')).toHaveCount(0);
  await expect(page.locator('[data-testid^="flow-node-r:"]')).toHaveCount(0);
  await page.getByTestId('flow-view-physical').click();
  await expect(page.locator('[data-testid^="flow-node-r:"]').first()).toBeVisible();
  await page.getByTestId('flow-view-logical').click();
  // A topic zooms on itself; the choice of level belongs to the cluster, and comes back with it.
  await zoomOn(page, node(page, 't:orders'));
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'topic');
  await expect(page.getByTestId('flow-level-topics')).toHaveCount(0);
  await page.goBack();
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'topics');
  await page.getByTestId('flow-level-families').click();
  await expect(page).not.toHaveURL(/level=/);
  await expect(node(page, 'f:orders')).toBeVisible();

  // Large: 30 topics in trouble or busiest, the others folded, one search away.
  await page.goto('/c/large/flow?level=topics');
  await expect(node(page, 'others:topics')).toContainText('Autres topics', { timeout: 10_000 });
  const shown = await page.locator('[data-testid^="flow-node-t:"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')?.replace('flow-node-t:', '')));
  expect(shown).toHaveLength(30);
  const family = await (await page.request.get('/api/v1/clusters/large/flow?family=hr.sync')).json();
  const hidden = (family.topics as { kind: string; name: string }[]).find((n) => n.kind === 'topic' && !shown.includes(n.name))?.name ?? '';
  expect(hidden).not.toBe('');
  await page.getByTestId('flow-search').fill(hidden);
  await expect(page).toHaveURL(new RegExp(`q=${hidden}`));
  await expect(node(page, `t:${hidden}`)).toBeVisible();
});

test('each column says what it holds, at every level', async ({ page }) => {
  const columns = page.getByTestId('flow-columns').locator('.col');
  for (const [url, titles] of [
    ['/c/banc/flow', ['Producteurs', 'Familles de topics', 'Familles de consumer groups']],
    ['/c/banc/flow?level=topics', ['Producteurs', 'Topics', 'Consumer groups']],
    ['/c/banc/flow?view=physical', ['Producteurs', 'Familles de topics', 'Brokers par rack', 'Familles de consumer groups']],
    ['/c/banc/flow?family=orders', ['Producteurs', 'Famille orders', 'Topics de la famille orders', 'Consumer groups']],
    ['/c/banc/flow?family=orders&view=physical', ['Producteurs', 'Famille orders', 'Topics de la famille orders', 'Brokers', 'Consumer groups']],
    ['/c/banc/flow?topic=orders', ['Producteurs', 'Topic orders', 'Partitions', 'Consumer groups']],
    ['/c/banc/flow?topic=orders&view=physical', ['Producteurs', 'Topic orders', 'Brokers', 'Consumer groups']],
    ['/c/banc/flow?topic=orders&members=1', ['Producteurs', 'Topic orders', 'Partitions', 'Membres', 'Consumer groups']],
    ['/c/banc/flow?group=billing', ['Producteurs', 'Topics lus par le consumer group billing', 'Membres', 'Consumer group billing']],
    ['/c/banc/flow?group=billing&members=0', ['Producteurs', 'Topics lus par le consumer group billing', 'Consumer group billing']],
    ['/c/banc/flow?group_family=billing', ['Producteurs', 'Topics lus par la famille billing', 'Consumer groups de la famille billing']],
  ] as const) {
    await page.goto(url);
    await expect(columns, url).toHaveText([...titles]);
  }
  // What is folded says what it gathers.
  await page.goto('/c/large/flow');
  await expect(node(page, 'others:topics')).toContainText('Autres familles', { timeout: 10_000 });
  await page.goto('/c/large/flow?family=sales.orders&view=physical&members=1');
  await expect(node(page, 'others:topics')).toContainText('Autres topics', { timeout: 10_000 });
  await expect(node(page, 'others:members')).toContainText('Autres membres');
});

test('a family zoom, with the detail of the consumers, shows the members and the partitions each one reads', async ({ page }) => {
  await page.goto('/c/banc/flow?family=orders');
  await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'family');
  await expect(node(page, 'g:billing')).toBeVisible();
  await expect(page.locator('[data-testid^="flow-node-m:"]')).toHaveCount(0);
  await expect(page.getByTestId('flow-members')).toHaveAttribute('aria-checked', 'false');
  await page.getByTestId('flow-members').click();
  await expect(page).toHaveURL(/family=orders/);
  await expect(page).toHaveURL(/members=1/);
  await expect(page.getByTestId('flow-members')).toHaveAttribute('aria-checked', 'true');
  const members = page.locator('[data-testid^="flow-node-m:billing/"]');
  await expect(members).toHaveCount(2);
  // The groups stay, after their members.
  await expect(node(page, 'g:billing')).toBeVisible();
  await members.first().locator('.name').hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText(/\d+ partitions?/);
  await expect(page.getByTestId('flow-node-tip')).toContainText('rack ');
  // A stopped group has no member: a node under its name says what nobody reads, and it is no consumer.
  await node(page, 'm:analytics/').locator('.name').first().hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText(/\d+ partitions? sans membre/);
  // Off again: the groups alone.
  await page.getByTestId('flow-members').click();
  await expect(page).not.toHaveURL(/members=/);
  await expect(node(page, 'g:billing')).toBeVisible();
  await expect(page.locator('[data-testid^="flow-node-m:"]')).toHaveCount(0);
});

test('the flow of large and wide clusters is drawn, its time measured @measure', async ({ page }) => {
  test.setTimeout(300_000); // four addresses, each warmed then measured, up to 30 s each time
  for (const url of ['/c/large/flow', '/c/large/flow?family=sales.orders&view=physical', '/c/wide/flow', '/c/wide/flow?group=ingest&view=physical']) {
    // Once to warm the first reading, then measured.
    await page.goto(url);
    await expect(page.locator('[data-testid="flow-link"]').first()).toBeVisible({ timeout: 15_000 });
    await page.goto('/c/demo');
    // Timed by readyIn, polling every frame: the retries of `expect` would read a page that is
    // ready at 0.9 s at 1.9 s.
    const t0 = Date.now();
    await page.goto(url);
    const ms = await readyIn(
      page,
      () => {
        const link = document.querySelector('[data-testid="flow-link"]');
        return !!link && link.getBoundingClientRect().width > 0;
      },
      t0,
      30_000,
    );
    await expect(page.locator('[data-testid="flow-link"]').first()).toBeVisible();
    measure(`flux: ${url}`, ms, 2000);
    // The drawing is bounded: 31 nodes at most in a column (30 and the folded one), whatever the cluster.
    const perColumn = await page.evaluate(() => {
      const count: Record<string, number> = {};
      for (const n of document.querySelectorAll('[data-testid^="flow-node-"]')) {
        const col = [...n.classList].find((c) => /^c\d$/.test(c)) ?? '?';
        count[col] = (count[col] ?? 0) + 1;
      }
      return count;
    });
    expect(Object.keys(perColumn).length, `${url}: columns drawn`).toBeGreaterThan(0);
    for (const [col, n] of Object.entries(perColumn)) expect(n, `${url}: nodes in column ${col}`).toBeLessThanOrEqual(31);
    // Folded beyond 30 nodes a column, the page stays in its frame.
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
});
