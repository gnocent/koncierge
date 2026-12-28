import { test, expect, type Page } from '@playwright/test';
import { after, login, readyIn, scenario, titleHelp } from './helpers';
import { chosen, line } from './flow-panel';
import { measure } from './measure';

// The content of the Flow screen (0.59): producers counted → topics → consumer groups, or the brokers by rack; searched,
// zoomed from the column on the right, with the deduced read copy said and an animation that follows the rate.
// Gone with the old screen, and what stands in its place:
// - the partitions and the members as columns of the drawing: « Ses partitions » of a topic, the members listed in the detail of a consumer group;
// - Logique / Physique, Familles / Topics and « Détail des consommateurs »: the one choice Famille, Topic, Broker;
// - the titles of the columns at every level: the heads of the drawing, checked below.
const FLOW = '/c/demo/flow';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the search narrows the drawing and stays through a zoom, written in the address', async ({ page }) => {
  await scenario(page);
  await page.goto(FLOW);
  await expect(line(page, 'group', 'clickstream-agg')).toBeVisible();
  await page.getByTestId('flow-search').fill('billing');
  await expect(page).toHaveURL(/[?&]q=billing/);
  await expect(line(page, 'group', 'clickstream-agg')).toHaveCount(0);
  await expect(line(page, 'group', 'billing')).toBeVisible();
  await expect(line(page, 'topic', 'orders')).toBeVisible();
  await expect(line(page, 'topic', 'clickstream')).toHaveCount(0);

  await line(page, 'topic', 'orders').click();
  await chosen(page).getByRole('button', { name: /Ouvrir cette famille|Ne montrer que lui/ }).click();
  await expect(page).toHaveURL(/(family|topic)=orders/);
  await expect(page).toHaveURL(/q=billing/);
  await expect(page.getByTestId('flow-search')).toHaveValue('billing');

  await page.getByTestId('flow-search').fill('nothing-like-it');
  await expect(page.getByTestId('flow-filter-none')).toBeVisible();
  await page.getByTestId('flow-search').fill('');
  await expect(page).not.toHaveURL(/q=/);
  await expect(line(page, 'group', 'billing')).toBeVisible();

  await page.goto('/c/large/flow?q=hr.sync');
  await expect(line(page, 'topic', 'hr.sync')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('flow-topic')).toHaveCount(1);
  await expect(page.getByTestId('flow-search')).toHaveValue('hr.sync');
});

test('the brokers have their axis, by rack: each says what it is, the replication is a figure', async ({ page }) => {
  await scenario(page);
  await page.goto(FLOW);
  await expect(line(page, 'group', 'billing')).toBeVisible();
  await expect(page.getByTestId('flow-broker')).toHaveCount(0);
  await page.goto(`${FLOW}?view=physical`);
  await expect(page.getByTestId('flow-broker')).toHaveCount(12);
  for (const rack of ['dc-a', 'dc-b', 'dc-c']) await expect(page.getByTestId('flow')).toContainText(rack);
  await expect(page.getByTestId('flow-replication')).toContainText(/recopié d’un autre broker, [\d\s ,]+.*msg\/s en tout/);
  await page.getByTestId('flow-broker').first().click();
  // The way to the broker is in the box of the links, under its detail.
  await page.getByTestId('around').getByRole('link', { name: /^Broker \d+$/ }).click();
  await expect(page).toHaveURL(/\/c\/demo\/b\/\d+/);
});

test('reduced to brokers, the head and the column say what each figure counts', async ({ page }) => {
  await scenario(page);
  await page.goto(`${FLOW}?view=physical&broker=1,2,3,4`);
  const head = page.getByTestId('flow-band-verdict');
  await expect(head).toContainText('sur tout le cluster');
  await page.getByTestId('flow-topic').first().click();
  await expect(chosen(page)).toContainText('Sur tous les brokers');
  await expect(chosen(page)).toContainText(/msg\/s ici/);
  await page.goto(`${FLOW}?view=physical&broker=1,2,3,4&trouble=1`);
  await expect(head).toContainText('sur tous les brokers');
  await expect(head).not.toContainText('sur tout le cluster');
});

test('the producers are counted per topic, never named; at a past date they are not counted', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(FLOW);
  await expect(page.getByTestId('flow')).toContainText('4 producteurs');
  await expect(page.getByTestId('flow')).toContainText('0 producteur');
  await page.goto(`${FLOW}?at=${after(s)}`);
  await page.getByTestId('flow-uncounted').first().hover();
  await expect(page.locator('#tip-bubble')).toContainText('Non comptés à une date passée');
});

test('the consumer group chosen lists its members, with their rack and their partitions; a stopped one has none', async ({ page }) => {
  await page.goto('/c/banc/flow?lu=group%3Abilling');
  const members = chosen(page).getByTestId('flow-member');
  await expect(members).toHaveCount(2);
  await expect(members.first()).toContainText('dc-');
  await expect(members.first()).toContainText('orders');
  await expect(chosen(page)).toContainText('Coordinateur');
});

test('the copy read is deduced, and the bubble of the title says so', async ({ page }) => {
  await scenario(page);
  await page.goto(`${FLOW}?topic=orders&view=physical`);
  await expect(page.getByTestId('flow')).toBeVisible();
  const help = titleHelp(page);
  await help.hover();
  await expect(page.locator('#tip-bubble')).toContainText(/\d+ partitions? lues? sur une copie du rack/);
  await page.goto('/c/banc/flow?topic=orders');
  await expect(page.getByTestId('flow')).toBeVisible();
  await help.hover();
  await expect(page.locator('#tip-bubble')).toContainText('le leader');
  await expect(page.locator('#tip-bubble')).toContainText('déduite');
});

test('dashes run faster on a busier ribbon, stop on demand, and not at all under reduced motion', async ({ page }) => {
  // demo has one topic with a rate, so one ribbon that runs: large has ribbons of many speeds.
  await page.goto('/c/large/flow');
  const dashes = page.getByTestId('flow').locator('path.run');
  await expect(dashes.first()).toBeAttached();
  // Drawn from the busiest ribbon down: the durations never get shorter along the list.
  const seconds = await dashes.evaluateAll((els) => els.map((e) => parseFloat(getComputedStyle(e).animationDuration)));
  expect(seconds).toEqual([...seconds].sort((a, b) => a - b));
  expect(seconds[0]).toBeLessThan(seconds[seconds.length - 1]);
  const toggle = page.getByTestId('flow-animate');
  await expect(toggle).toBeChecked();
  await toggle.click();
  await expect(toggle).not.toBeChecked();
  await expect(dashes).toHaveCount(0);
  await toggle.click();
  await expect(dashes.first()).toBeAttached();
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.reload();
  await expect(page.getByTestId('flow-group').first()).toBeVisible();
  await expect(dashes).toHaveCount(0);
  await expect(toggle).toBeDisabled();
});

test('the axes Family and Topic, in the address; the search reaches what is folded', async ({ page }) => {
  await page.goto('/c/banc/flow');
  await expect(page.getByTestId('flow-by-family')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('flow-by-topic').click();
  await expect(page).toHaveURL(/level=topics/);
  await expect(page.getByTestId('flow-by-topic')).toHaveAttribute('aria-pressed', 'true');
  await expect(line(page, 'topic', 'orders')).toBeVisible();
  await expect(line(page, 'group', 'billing')).toBeVisible();

  await page.goto('/c/large/flow?level=topics');
  await expect(page.getByTestId('flow-rest').first()).toBeVisible({ timeout: 10_000 });
  const shown = await page.getByTestId('flow-topic').evaluateAll((els) => els.map((e) => e.getAttribute('aria-label')));
  const family = await (await page.request.get('/api/v1/clusters/large/flow?family=hr.sync')).json();
  const hidden = (family.topics as { kind: string; name: string }[]).find((n) => n.kind === 'topic' && !shown.includes(n.name))?.name ?? '';
  expect(hidden).not.toBe('');
  await page.getByTestId('flow-search').fill(hidden);
  await expect(page).toHaveURL(new RegExp(`q=${hidden}`));
  await expect(line(page, 'topic', hidden)).toBeVisible();
});

test('the heads of the drawing say what each column holds', async ({ page }) => {
  await page.goto('/c/banc/flow');
  for (const head of ['Producteurs', 'Topics', 'Consumer groups', 'Leur retard']) await expect(page.getByTestId('flow')).toContainText(head);
});

test('the flow of large and wide clusters is drawn, its time measured @measure', async ({ page }) => {
  test.setTimeout(300_000); // four addresses, each warmed then measured, up to 30 s each time
  for (const url of ['/c/large/flow', '/c/large/flow?family=sales.orders&view=physical', '/c/wide/flow', '/c/wide/flow?group=ingest&view=physical']) {
    await page.goto(url);
    const drawn = url.includes('view=physical') ? '[data-testid="flow-broker"]' : '[data-testid="flow-group"]';
    await expect(page.locator(drawn).first()).toBeVisible({ timeout: 15_000 });
    await page.goto('/c/demo');
    const t0 = Date.now();
    await page.goto(url);
    const ms = await readyIn(page, url.includes('view=physical') ? () => !!document.querySelector('[data-testid="flow-broker"]') : () => !!document.querySelector('[data-testid="flow-group"]'), t0, 30_000);
    measure(`flux: ${url}`, ms, 2000);
    // The drawing is bounded whatever the cluster: what does not fit is folded.
    expect(await page.getByTestId('flow-group').count(), url).toBeLessThanOrEqual(31);
    expect(await page.getByTestId('flow-topic').count(), url).toBeLessThanOrEqual(31);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
});
