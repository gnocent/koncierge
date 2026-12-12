import { test, expect, type Page } from '@playwright/test';
import { login, scenario } from './helpers';
import type { ReplayJob } from '../src/lib/api';
import { openMenu } from './frame-helpers';

// The menus of the objects, v34 (A5): a click on a node marked `data-menu-node` opens its detail, whose menu is behind « Autres actions ▾ ». The floating
// menu of the right click was withdrawn at the human pass of 10/12: a right click opens nothing and selects nothing.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const floating = (page: Page) => page.locator('[role="menu"]:popover-open');
/** A click on the node (its detail opens in the column), then « Autres actions ▾ » of that detail; returns the open menu. */
async function menuOf(page: Page, node: import('@playwright/test').Locator) {
  await node.click();
  // The menu of that node's detail, by its key: never the first « Autres actions ▾ » of the page, which may still be the previous detail's.
  const key = await node.getAttribute('data-menu-node');
  await openMenu(key ? page.locator(`[data-menu-owner="${key}"]`) : page.locator('body'));
  return floating(page);
}

const principals = (page: import('@playwright/test').Page) => page.locator('[data-testid="sankey3-node"][data-node^="p:"]:not([data-node="p:others"])');

test.describe('the flow of the rights (Security)', () => {
  test('a click on a principal opens its detail, and « Autres actions ▾ » its menu: two titled groups, filter and centre in « here »', async ({ page }) => {
    await page.goto('/c/banc/security');
    const node = principals(page).first();
    await expect(node).toBeVisible();
    const key = await node.getAttribute('data-menu-node');
    expect(key).toBe(await node.getAttribute('data-node'));
    const menu = await menuOf(page, node);
    await expect(page).toHaveURL(/open=p%3A/);
    await expect(page.getByTestId('side-detail').getByTestId('security-principal-name')).toBeVisible();
    await expect(menu.locator('section[data-menu="here"]')).toBeVisible();
    await expect(menu.locator('section[data-menu="open"]')).toBeVisible();
    await expect(menu.locator('section[data-menu="here"]').getByTestId('principal-sheet-filter')).toBeVisible();
    await expect(menu.locator('section[data-menu="here"]').getByTestId('principal-sheet-menu-center')).toBeVisible();
  });

  test('Escape closes it; a click on another node opens the menu of that one', async ({ page }) => {
    await page.goto('/c/banc/security');
    const nodes = principals(page);
    await expect(nodes.nth(1)).toBeVisible();
    await menuOf(page, nodes.nth(0));
    await page.keyboard.press('Escape');
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(0);
    await menuOf(page, nodes.nth(1));
    const second = await nodes.nth(1).getAttribute('data-node');
    await expect(page).toHaveURL(new RegExp(`open=${encodeURIComponent(second!)}`));
    await expect(nodes.nth(1)).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(1);
  });

  test('« Centrer ici » puts the highlight on the node and leaves the address as it is', async ({ page }) => {
    await page.goto('/c/banc/security');
    const node = principals(page).first();
    await expect(node).toBeVisible();
    const menu = await menuOf(page, node);
    const url = page.url();
    await menu.getByTestId('principal-sheet-menu-center').click();
    await expect(node).toHaveAttribute('data-anchored', 'true');
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(0);
    expect(page.url()).toBe(url);
  });

  test('a right click on a principal opens no floating menu and selects nothing; after a left click it leaves the detail open', async ({ page }) => {
    await page.goto('/c/banc/security');
    const nodes = principals(page);
    await expect(nodes.nth(1)).toBeVisible();
    await nodes.nth(0).click({ button: 'right' });
    await expect(floating(page)).toHaveCount(0);
    expect(page.url()).not.toContain('open=');
    await expect(nodes.nth(0)).not.toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('side-detail').getByTestId('security-principal-name')).toHaveCount(0);
    await nodes.nth(1).click();
    const url = page.url();
    await nodes.nth(1).click({ button: 'right' });
    await expect(floating(page)).toHaveCount(0);
    await expect(nodes.nth(1)).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('side-detail').getByTestId('security-principal-name')).toBeVisible();
    expect(page.url()).toBe(url);
  });

  test('Shift+Tab from the first entry closes the menu and gives the focus back to its button; Tab closes it too', async ({ page }) => {
    await page.goto('/c/banc/security');
    const node = principals(page).first();
    await expect(node).toBeVisible();
    await node.click();
    const more = page.getByTestId('principal-sheet-menu-more');
    await more.click();
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(1);
    await page.keyboard.press('Shift+Tab');
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(0);
    await expect(more).toBeFocused();
    await more.click();
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(1);
    await page.keyboard.press('Tab');
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(0);
  });

  test('« Autres actions ▾ » of the detail opens the same menu', async ({ page }) => {
    await page.goto('/c/banc/security');
    const node = principals(page).first();
    await expect(node).toBeVisible();
    await node.click();
    const more = page.getByTestId('principal-sheet-menu-more');
    await expect(more).toBeVisible();
    await expect(more).toHaveAttribute('aria-expanded', 'false');
    await more.click();
    await expect(more).toHaveAttribute('aria-expanded', 'true');
    const menu = page.locator('[role="menu"]:popover-open');
    await expect(menu).toHaveCount(1);
    await expect(menu.locator('section[data-menu="here"]')).toBeVisible();
    await expect(menu.getByTestId('principal-sheet-menu-center')).toBeVisible();
  });

  test('an operation has no detail, so no mark', async ({ page }) => {
    await page.goto('/c/banc/security');
    const op = page.locator('[data-testid="sankey3-node"][data-node^="o:"]').first();
    await expect(op).toBeVisible();
    await expect(op).not.toHaveAttribute('data-menu-node', /.*/);
  });
});

test.describe('D2: the brokers of the spread and of the comparison', () => {
  test('a click on a broker of the spread opens its sheet, and « Autres actions ▾ » its menu (« Centrer ici », and its shortcuts under « Ouvrir »)', async ({ page }) => {
    await page.goto('/c/jbod/spread?measure=replicas');
    // The rows are waited for as the other specs of the spread do (60 s under load) before the click: a reliability fix, not a change of the test.
    await expect(page.getByTestId('spread-row').first()).toBeVisible({ timeout: 60_000 });
    const node = page.locator('[data-testid="spread-open"][data-menu-node^="b:"]').first();
    await expect(node).toBeVisible();
    const key = await node.getAttribute('data-menu-node');
    const menu = await menuOf(page, node);
    await expect(page).toHaveURL(new RegExp(`[?&]b=${key!.slice(2)}(&|$)`));
    await expect(page.getByTestId('side-detail').getByTestId('broker-sheet-menu-more')).toBeVisible();
    await expect(menu.locator('section[data-menu="here"]').getByTestId('broker-sheet-menu-center')).toBeVisible();
    await expect(menu.locator('section[data-menu="open"]').getByTestId('broker-sheet-replicas')).toBeVisible();
  });
});

test.describe('D3', () => {
  test('a click on a topic of the sankey of a connector opens its sheet and the menu of ConnectorNodePanel', async ({ page }) => {
    await page.goto('/c/pilote/connect/main/audit-sink?view=flow');
    const pick = page.getByTestId('connector-sankey-topic').first().getByTestId('connector-sankey-pick');
    await expect(pick).toBeVisible();
    const key = await pick.getAttribute('data-menu-node');
    expect(key).toMatch(/^t:/);
    const menu = await menuOf(page, pick);
    const sheet = page.getByTestId('connector-node-sheet');
    await expect(sheet).toBeVisible();
    expect(`t:${await sheet.getAttribute('data-node')}`).toBe(key);
    await expect(menu.getByTestId('connector-node-topic')).toBeVisible();
  });

  test('a click on a box of a Streams drawing opens its detail and its menu, the key being the `node=` of the address', async ({ page }) => {
    await page.goto('/c/streams/streams/orders-enricher');
    const box = page.locator('[data-testid="stream-source"][data-topic="orders.v2.events"]');
    await expect(box).toBeVisible();
    expect(await box.getAttribute('data-menu-node')).toBe('src:orders.v2.events');
    const menu = await menuOf(page, box);
    await expect(page).toHaveURL(/node=src%3Aorders\.v2\.events|node=src:orders\.v2\.events/);
    await expect(page.getByTestId('stream-node-panel')).toHaveAttribute('data-node', 'orders.v2.events');
    await expect(menu.getByTestId('stream-node-topic-link')).toBeVisible();
  });

  test('a subject block of Schemas carries its key `s:<subject>`', async ({ page }) => {
    await page.goto('/c/atelier/schemas');
    const col = page.getByTestId('schemas-col').first();
    await expect(col).toBeVisible();
    expect(await col.getAttribute('data-menu-node')).toBe(`s:${await col.getAttribute('data-subject')}`);
  });
});

// The drawings marked and not yet covered: a click opens the detail of the node, its menu opens behind « Autres actions ▾ », the address stays the one of the screen.

const replay = (id: number, o: Partial<ReplayJob> = {}): ReplayJob => ({
  id, cluster: 'atelier', actor: 'admin', source: 'commandes', target: 'commandes.rejeu', spec: { keep_partitions: true }, state: 'done', created: 1_700_000_000_000, updated: 1_700_000_000_000,
  partitions: 4, partitions_done: 4, messages: 1000, bytes: 0, done_messages: 1000, done_bytes: 0, lost: 0, ...o,
});
const poseReplays = (page: Page, jobs: ReplayJob[]) =>
  page.route('**/api/v1/clusters/atelier/replays**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/replays')) return route.fulfill({ json: { items: jobs } });
    const id = Number(path.split('/').pop());
    return route.fulfill({ json: { job: jobs.find((j) => j.id === id) ?? jobs[0], items: [] } });
  });

test.describe('the other drawings marked', () => {
  test('ReplaysSankey: a click on a replay opens its sheet (job=), then on a topic opens its sheet, each with its menu', async ({ page }) => {
    await poseReplays(page, [replay(2, { state: 'running', done_messages: 400 }), replay(1)]);
    await page.goto('/c/atelier/replays');
    const job = page.locator('[data-testid="replays-flow-node"][data-node="j:2"]');
    await expect(job).toBeVisible();
    expect(page.url()).not.toContain('job=');
    await menuOf(page, job);
    await expect(page).toHaveURL(/job=2/);
    expect(new URL(page.url()).pathname).toBe('/c/atelier/replays');
    await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '2');
    await expect(floating(page)).toHaveCount(1);
    await page.keyboard.press('Escape');
    await expect(floating(page)).toHaveCount(0);
  });

  test('ReplaysSankey: a click on a topic opens the sheet of the topic, without job= in the address', async ({ page }) => {
    await poseReplays(page, [replay(2, { state: 'running', done_messages: 400 }), replay(1)]);
    await page.goto('/c/atelier/replays');
    const topic = page.locator('[data-testid="replays-flow-node"][data-kind="source"]').first();
    await expect(topic).toBeVisible();
    const key = await topic.getAttribute('data-menu-node');
    expect(key).toMatch(/^[st]:/);
    await menuOf(page, topic);
    expect(page.url()).not.toContain('job=');
    expect(new URL(page.url()).pathname).toBe('/c/atelier/replays');
    await expect(page.getByTestId('replay-topic-sheet')).toHaveAttribute('data-topic', key!);
    await expect(floating(page)).toHaveCount(1);
  });

  test('BrokerTile of the map: a click on the link of a tile keeps the address and opens the sheet in the column', async ({ page }) => {
    await page.goto('/c/banc');
    const body = page.locator('a.body[data-menu-node^="b:"]').first();
    await expect(body).toBeVisible();
    const id = (await body.getAttribute('data-menu-node'))!.slice(2);
    const before = page.url();
    await menuOf(page, body);
    await expect(page.getByTestId('broker-sheet')).toHaveAttribute('data-broker', id);
    await expect(floating(page)).toHaveCount(1);
    expect(new URL(page.url()).pathname).toBe(new URL(before).pathname);
    expect(page.url()).not.toMatch(/\/b\/\d+/);
  });

  test('Sankey3 of the teams: a click on a team opens its sheet and its menu', async ({ page }) => {
    await page.goto('/c/banc/org?tab=teams');
    const team = page.locator('[data-testid="sankey3-node"][data-node^="e:"]').first();
    await expect(team).toBeVisible();
    const key = await team.getAttribute('data-menu-node');
    expect(key).toMatch(/^team:/);
    await menuOf(page, team);
    expect(new URL(page.url()).pathname).toBe('/c/banc/org');
    await expect(page.getByTestId('team-sheet')).toHaveAttribute('data-team', key!.slice(5));
    await expect(floating(page)).toHaveCount(1);
  });

  test('CompareRacks: a click on a broker opens its sheet of the comparison and its menu', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const broker = page.getByTestId('compare-by-rack').locator('[data-menu-node^="b"]').first();
    await expect(broker).toBeVisible();
    const key = (await broker.getAttribute('data-menu-node'))!;
    await menuOf(page, broker);
    await expect(page.getByTestId('compare-sheet')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`open=${key}`));
    expect(new URL(page.url()).pathname).toBe('/c/demo/compare');
    await expect(floating(page)).toHaveCount(1);
  });
});

test.describe('the keys of the menu', () => {
  test('Escape on the menu opened from a node of Sankey3 closes it and gives the focus back to « Autres actions ▾ »', async ({ page }) => {
    await page.goto('/c/banc/security');
    const node = principals(page).first();
    await expect(node).toBeVisible();
    await menuOf(page, node);
    await page.keyboard.press('Escape');
    await expect(floating(page)).toHaveCount(0);
    await expect(page.getByTestId('principal-sheet-menu-more')).toBeFocused();
  });

  test('in the menu of the button of a sheet: End goes to the last entry, Home to the first, ArrowUp from the first to the last', async ({ page }) => {
    await page.goto('/c/banc/security');
    const node = principals(page).first();
    await expect(node).toBeVisible();
    await node.click();
    await page.getByTestId('principal-sheet-menu-more').click();
    const menu = floating(page);
    await expect(menu).toHaveCount(1);
    const items = menu.locator('a.it, button.it');
    expect(await items.count()).toBeGreaterThan(1);
    await expect(items.first()).toBeFocused();
    await page.keyboard.press('End');
    await expect(items.last()).toBeFocused();
    await page.keyboard.press('Home');
    await expect(items.first()).toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(items.last()).toBeFocused();
  });
});

test.describe('D4: the drawings of the flow', () => {
  test('a click on a topic of the flow shows its actions already unfolded in the panel: here, then the ways out; « Centrer ici » highlights the node', async ({ page }) => {
    await page.goto('/c/banc/flow?family=orders');
    const topic = page.locator('[data-testid^="flow-node-t:"]').first();
    await expect(topic).toBeVisible();
    const key = (await topic.getAttribute('data-testid'))!.replace('flow-node-', '');
    const hit = topic.locator('a.hit');
    await expect(hit).toHaveAttribute('data-menu-node', key);
    // The ribbons layer lies over the link: the click goes to the name, and the node under it carries the key.
    await topic.locator('.name').first().click();
    const menu = page.getByTestId('flow-panel');
    await expect(menu).toHaveAttribute('data-node', key);
    await expect(menu.getByTestId('flow-panel-menu-more')).toHaveCount(0);
    await expect(menu.getByTestId('flow-panel-zoom')).toBeVisible();
    await expect(menu.getByTestId('flow-panel-filter')).toBeVisible();
    await expect(menu.getByTestId('flow-panel-menu-center')).toBeVisible();
    expect(await menu.locator('[data-testid^="flow-panel-exit-"]').count()).toBeGreaterThan(0);
    await menu.getByTestId('flow-panel-menu-center').click();
    // The highlight goes to the element that carries the key (the link of the node).
    await expect(hit).toHaveAttribute('data-anchored', 'true');
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(0);
  });
});
