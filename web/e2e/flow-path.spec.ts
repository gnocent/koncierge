import { test, expect, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { screen } from './frame-helpers';

// The axis Bout en bout of the Flow screen (0.59): producers, topics, brokers, consumers, consumer groups. `demo`: the clickstream topic,
// the consumer groups clickstream-agg, analytics (stopped) and billing.
const PATH = '/c/demo/flow?view=path';
const draw = (page: Page) => page.getByTestId('flow-path');
const topics = (page: Page) => page.getByTestId('flow-path-topic');
const groups = (page: Page) => page.getByTestId('flow-path-group');
const ready = async (page: Page, url = PATH) => {
  await page.goto(url);
  await expect(draw(page)).toBeVisible({ timeout: 30_000 });
  await expect(topics(page).first()).toBeVisible();
};

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the menu opens the axis, with its five columns and the sums of the chain', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${after(s)}`);
  await screen(page, 'tab-flow');
  await expect(page).toHaveURL(/[?&]view=path(&|$)/);
  await expect(draw(page)).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('flow-by-path')).toHaveAttribute('aria-pressed', 'true');
  for (const head of ['Producteurs', 'Topics', 'Brokers', 'Consumers', 'Consumer groups', 'Retard']) await expect(draw(page)).toContainText(head);
  expect(await topics(page).count()).toBeGreaterThan(0);
  expect(await groups(page).count()).toBeGreaterThan(0);
  await expect(page.getByTestId('flow-band')).toBeVisible();
});

test('a click on each nature of object lights its path and tells it on the right; a second click keeps it alone; token, cross and Escape take it off', async ({ page }) => {
  await ready(page);
  const detail = page.getByTestId('flow-detail');
  await expect(detail).toBeVisible();
  for (const kind of ['topic', 'group', 'broker', 'consumer']) {
    const one = page.getByTestId(`flow-path-${kind}`).first();
    if (!(await one.count())) continue;
    await one.click();
    await expect(page).toHaveURL(/[?&]lu=/);
    await expect(one).toHaveAttribute('aria-pressed', 'true');
    await expect(detail).toContainText(/msg\/s/);
  }
  const t = topics(page).first();
  await t.click();
  const name = (await t.getAttribute('aria-label')) ?? '';
  await expect(t).toHaveAttribute('aria-pressed', 'true');
  await t.click();
  await expect(page).toHaveURL(/[?&](topic|family)=/);
  // A family alone is one of the families of the drawer, a topic has the token of the zoom.
  await expect(page.locator('.champ .jeton').first()).toBeVisible();
  await expect(page.getByTestId('flow-path-all')).toBeVisible();
  await page.getByTestId('flow-path-all').click();
  await expect(page).not.toHaveURL(/[?&](topic|family)=/);
  await topics(page).first().click();
  await topics(page).first().click();
  // As everywhere: the choice first, then what it was narrowed to.
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);
  await expect(page).toHaveURL(/[?&](topic|family)=/);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&](topic|family)=/);
  expect(name.length).toBeGreaterThan(0);
});

test('alone already, a consumer group opens its page on the second click, a topic, of another menu, goes nowhere', async ({ page }) => {
  await page.goto('/c/demo/flow?view=path&group=billing');
  const group = page.getByRole('button', { name: /^billing\b/ }).and(page.getByTestId('flow-path-group'));
  await expect(group).toBeVisible();
  await group.click();
  await expect(group).toHaveAttribute('aria-pressed', 'true');
  await group.click();
  await expect(page).toHaveURL(/\/c\/demo\/g\/billing(\?|$)/);
  await page.goto('/c/demo/flow?view=path&topic=orders');
  const topic = topics(page).first();
  await topic.click();
  await expect(topic).toHaveAttribute('aria-pressed', 'true');
  const there = page.url();
  await topic.click();
  expect(page.url()).toBe(there);
});

test('the free filter: a broker, two words, a consumer group, a word nobody knows', async ({ page }) => {
  await ready(page);
  const find = page.getByTestId('flow-search');
  await find.fill('broker 1');
  await expect(page).toHaveURL(/[?&]q=broker(\+|%20)1/);
  await expect(draw(page)).toBeVisible();
  await expect(page.getByTestId('flow-filter-none')).toHaveCount(0);
  await find.fill('billing');
  await expect(groups(page).filter({ has: page.locator('xpath=.') })).not.toHaveCount(0);
  await expect(page.getByTestId('flow-path-group').first()).toHaveAttribute('aria-label', /billing/);
  await find.fill('billing clickstream');
  await expect(page).toHaveURL(/q=billing/);
  await find.fill('nothing-here-at-all');
  await expect(page.getByTestId('flow-filter-none')).toBeVisible();
  await expect(page.getByTestId('flow-filter-none')).toContainText('nothing-here-at-all');
  await page.getByTestId('flow-filter-none-all').click();
  await expect(page).not.toHaveURL(/q=/);
  await expect(draw(page)).toBeVisible();
});

test('a topic nobody reads, a stopped consumer group, and a date in the past', async ({ page }) => {
  const s = await scenario(page);
  await ready(page, `${PATH}&at=${after(s)}`);
  await expect(draw(page)).toContainText('arrêté');
  await expect(draw(page)).toContainText(/sans lecteur|personne/);
  await expect(page.getByTestId('flow-path-group').filter({ hasText: /analytics/ }).first()).toBeVisible();
  await expect(page).toHaveURL(/at=/);
});

test('the producers are one number, the same on the tile and in the column, « ≥ » as soon as some are not counted', async ({ page }) => {
  const said = async (where: string) => (await page.getByTestId(where).innerText()).match(/(≥ )?[\d\s]+producteurs?/)?.[0].replace(/\s+/g, ' ').trim();
  const same = async () => expect.poll(async () => (await said('flow-detail')) === (await said('flow-band-produced'))).toBe(true);
  await ready(page);
  await expect(page.getByTestId('flow-band-produced')).toContainText(/par [\d\s]+producteurs?/);
  await same();
  // The answer of the server, with the producers of one topic not counted.
  await page.route(/\/clusters\/demo\/flow\?/, async (route) => {
    const answer = await route.fetch();
    const flow = await answer.json();
    flow.producers[0].uncounted = true;
    await route.fulfill({ response: answer, json: flow });
  });
  await ready(page);
  await expect(page.getByTestId('flow-band-produced')).toContainText(/par ≥ [\d\s]+producteurs?/);
  await same();
  // None is counted on the large cluster: no number is said, not even 0.
  await ready(page, '/c/large/flow?view=path');
  await expect(page.getByTestId('flow-band-produced')).toContainText('produits');
  await expect(page.getByTestId('flow-band-produced')).not.toContainText('producteur');
});

test('the table: the chain by line, a click chooses, the second keeps it alone, the heads sort', async ({ page }) => {
  await ready(page);
  await page.getByTestId('flow-as-table').click();
  await expect(page).toHaveURL(/[?&]as=table/);
  const table = page.getByTestId('flow-path-table');
  await expect(table).toBeVisible();
  for (const head of ['Producteurs', 'Topic', 'Écrit', 'Brokers', 'Consumers', 'Consumer group', 'Lit', 'Retard']) await expect(table.locator('thead')).toContainText(head);
  const rows = table.locator('tbody tr');
  expect(await rows.count()).toBeGreaterThan(1);
  await expect(table).toContainText('personne ne le lit');
  await table.getByTestId('flow-path-group').first().click();
  await expect(page).toHaveURL(/[?&]lu=group%3A/);
  await table.getByTestId('flow-path-group').first().click();
  await expect(page).toHaveURL(/[?&]group=/);
  await page.getByTestId('flow-path-all').click();
  const before = await rows.first().innerText();
  await table.locator('thead th[data-head="topic"] button').first().click();
  await expect(rows.first()).not.toHaveText(before);
});

test('the keyboard reaches the drawing, and a phone scrolls it', async ({ page }) => {
  await ready(page);
  const first = topics(page).first();
  await first.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=/);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(draw(page)).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)).toBe(true);
  await expect(topics(page).first()).toBeAttached();
});

test('the dark theme leaves no text unreadable', async ({ page }) => {
  await ready(page);
  // The theme of the browser, not a choice in the menu: that one stays in the account, and the tests that follow would read a dark screen.
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  const bad = await page.evaluate(() => {
    const rgb = (c: string) => (c.match(/[\d.]+/g) ?? []).slice(0, 4).map(Number);
    const lum = ([r, g, b]: number[]) => [r, g, b].map((v) => { const x = v / 255; return x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; }).reduce((a, v, i) => a + v * [0.2126, 0.7152, 0.0722][i], 0);
    const card = document.querySelector('[data-testid="flow-path"]')!;
    let bg = [255, 255, 255];
    for (let e: Element | null = card; e; e = e.parentElement) { const c = rgb(getComputedStyle(e).backgroundColor); if (c.length === 4 ? c[3] > 0.9 : c.length === 3) { bg = c; break; } }
    const out: string[] = [];
    for (const el of card.querySelectorAll('text')) {
      const cs = getComputedStyle(el);
      if (!el.textContent?.trim() || cs.opacity === '0') continue;
      const [l1, l2] = [lum(rgb(cs.fill)), lum(bg)].sort((a, b) => b - a);
      if ((l1 + 0.05) / (l2 + 0.05) < 1.5 && el.closest('rect, g')) out.push(el.textContent!.trim().slice(0, 30));
    }
    return out;
  });
  expect(bad).toEqual([]);
});
