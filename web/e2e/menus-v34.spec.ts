import { test, expect, type Page } from '@playwright/test';
import { login, scenario } from './helpers';
import type { ReplayJob } from '../src/lib/api';
import { chosen } from './flow-panel';

// The menus of the objects, v34 (A5): a click on an object opens its detail, whose ways are in the column or behind « Autres actions ▾ ». The floating
// menu of the right click was withdrawn at the human pass of 10/12: a right click opens nothing and selects nothing.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const floating = (page: Page) => page.locator('[role="menu"]:popover-open');

// Security draws the rights as pills by resource: a pill opens the account in the column, whose ways are written out there (no menu).
const pills = (page: Page) => page.getByTestId('acl-pill');
const pill = (page: Page, principal: string) => page.locator(`[data-testid="acl-pill"][data-principal="${principal}"]`).first();
/** The accounts drawn, each one once. */
async function accounts(page: Page): Promise<string[]> {
  await expect(pills(page).first()).toBeVisible();
  return [...new Set(await pills(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-principal')!)))];
}
const sheetName = (page: Page) => page.getByTestId('side-detail').getByTestId('security-principal-name');
const opened = (principal: string) => new RegExp(`open=${encodeURIComponent(`p:${principal}`).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(&|$)`);

test.describe('the flow of the rights (Security)', () => {
  test('a click on a principal opens its detail, with its ways written out in the column: the filter, then the other screens', async ({ page }) => {
    await page.goto('/c/banc/security');
    const [who] = await accounts(page);
    await pill(page, who!).click();
    await expect(page).toHaveURL(opened(who!));
    await expect(sheetName(page)).toBeVisible();
    const sheet = page.getByTestId('account-sheet');
    await expect(sheet).toHaveAttribute('data-principal', who!);
    for (const way of ['filter', 'groups', 'topics', 'notes', 'journal']) await expect(sheet.getByTestId(`principal-sheet-${way}`)).toBeVisible();
    await expect(floating(page)).toHaveCount(0);
  });

  test('Escape closes it; a click on another principal opens the detail of that one', async ({ page }) => {
    await page.goto('/c/banc/security');
    const [first, second] = await accounts(page);
    expect(second).toBeTruthy();
    await pill(page, first!).click();
    await expect(page.getByTestId('account-sheet')).toHaveAttribute('data-principal', first!);
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/open=/);
    await expect(page.getByTestId('account-sheet')).toHaveCount(0);
    await pill(page, second!).click();
    await expect(page).toHaveURL(opened(second!));
    await expect(page.getByTestId('account-sheet')).toHaveAttribute('data-principal', second!);
    await expect(pill(page, second!)).toHaveAttribute('aria-pressed', 'true');
    await expect(pill(page, first!)).toHaveAttribute('aria-pressed', 'false');
  });

  test('a right click on a principal opens no floating menu and selects nothing; after a left click it leaves the detail open', async ({ page }) => {
    await page.goto('/c/banc/security');
    const [first, second] = await accounts(page);
    await pill(page, first!).click({ button: 'right' });
    await expect(floating(page)).toHaveCount(0);
    expect(page.url()).not.toContain('open=');
    await expect(pill(page, first!)).toHaveAttribute('aria-pressed', 'false');
    await expect(sheetName(page)).toHaveCount(0);
    await pill(page, second!).click();
    await expect(sheetName(page)).toBeVisible();
    const url = page.url();
    await pill(page, second!).click({ button: 'right' });
    await expect(floating(page)).toHaveCount(0);
    await expect(pill(page, second!)).toHaveAttribute('aria-pressed', 'true');
    await expect(sheetName(page)).toBeVisible();
    expect(page.url()).toBe(url);
  });

  test('nothing of the drawing of the rights carries the mark of a menu', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(pills(page).first()).toBeVisible();
    await expect(page.getByTestId('security-acl-card').locator('[data-menu-node]')).toHaveCount(0);
  });
});

test.describe('D2: the brokers of the spread and of the comparison', () => {
  test('a click on a broker of the spread opens its detail in the column, with the ways to the broker and to its copies', async ({ page }) => {
    await page.goto('/c/jbod/spread?measure=replicas');
    const node = page.locator('[data-testid^="spread-broker-"]').first();
    // 60 s under load, as the other specs of the spread do.
    await expect(node).toBeVisible({ timeout: 60_000 });
    const id = (await node.getAttribute('data-testid'))!.slice('spread-broker-'.length);
    await node.click();
    await expect(page).toHaveURL(new RegExp(`[?&]b=${id}(&|$)`));
    const detail = page.getByTestId('spread-detail');
    // The ways stand in the box of links at the foot of the column, under the detail.
    await expect(detail).toBeVisible();
    const around = page.getByTestId('around');
    await expect(around.getByRole('link', { name: `Broker ${id}`, exact: true })).toHaveAttribute('href', new RegExp(`/b/${id}(\\?|$)`));
    await expect(around.getByTestId('spread-open-replicas')).toHaveAttribute('href', new RegExp(`/b/${id}\\?.*tab=replicas`));
  });
});

test.describe('D3', () => {
  test('a click on a topic of the drawing of a connector shows its detail and its links in the column', async ({ page }) => {
    // The consumer group of the sink is posed: the link to it is there only once the group is known.
    await page.route(/\/clusters\/pilote\/connect\/main\/audit-sink(\?|$)/, async (route) => {
      const r = await route.fetch();
      await route.fulfill({ response: r, json: { ...(await r.json()), group: 'connect-audit-sink' } });
    });
    await page.goto('/c/pilote/connect/main/audit-sink?view=flow');
    const node = page.getByTestId('connector-flow-node').first();
    await expect(node).toBeVisible();
    await node.click();
    const sheet = page.getByTestId('connector-node-sheet');
    await expect(sheet).toBeVisible();
    const topic = (await sheet.getAttribute('data-node'))!;
    await expect(node).toContainText(topic.slice(0, 8));
    await expect(sheet.getByTestId('connector-node-topic')).toHaveAttribute('href', new RegExp(`/c/pilote/t/${encodeURIComponent(topic)}(\\?|$)`));
    await expect(sheet.getByTestId('connector-node-messages')).toHaveAttribute('href', new RegExp(`/c/pilote/messages\\?.*topic=${encodeURIComponent(topic)}`));
    // Its consumers: the consumer group of the sink, in the box of the connector.
    await expect(page.getByTestId('connector-side-group')).toHaveAttribute('href', /\/c\/pilote\/g\//);
  });

  test('a click on a box of a Streams drawing opens its detail and its way to the topic, the key being the `lu=` of the address', async ({ page }) => {
    await page.goto('/c/streams/streams/orders-enricher?view=summary');
    await page.locator('[data-testid="stream-source"][data-topic="orders.v2.events"]').click();
    await expect(page).toHaveURL(/lu=src(%3A|:)orders\.v2\.events/);
    const panel = page.getByTestId('stream-node-panel');
    await expect(panel).toHaveAttribute('data-node', 'orders.v2.events');
    await expect(panel.getByTestId('stream-node-topic-link')).toBeVisible();
  });

  test('the subject chosen in Schemas carries its key `s:<subject>` on the menu of its column', async ({ page }) => {
    await page.goto('/c/atelier/schemas');
    const card = page.getByTestId('schema-row').first();
    await expect(card).toBeVisible();
    const subject = await card.getAttribute('data-subject');
    await card.click();
    await expect(page.locator(`[data-menu-owner="s:${subject}"]`).getByTestId('schema-card-menu-more')).toBeVisible();
  });
});

// The other drawings: a click opens the detail of the object in the column, and the address stays the one of the screen.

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
  test('Replays: a click on a past replay opens its sheet (job=), then on a topic of its drawing opens the sheet of the topic', async ({ page }) => {
    await poseReplays(page, [replay(2, { state: 'running', done_messages: 400 }), replay(1)]);
    await page.goto('/c/atelier/replays?by=past&as=table');
    const row = page.getByTestId('replay-row-1').getByRole('link');
    await expect(row).toBeVisible();
    expect(page.url()).not.toContain('job=');
    await row.click();
    await expect(page).toHaveURL(/job=1/);
    expect(new URL(page.url()).pathname).toBe('/c/atelier/replays');
    await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '1');
    await page.getByTestId('replay-draw-source').click();
    await expect(page.getByTestId('replay-topic-sheet')).toHaveAttribute('data-topic', 'source:commandes');
  });

  test('Replays: a click on a topic opens the sheet of the topic, without job= in the address', async ({ page }) => {
    await poseReplays(page, [replay(2, { state: 'running', done_messages: 400 }), replay(1)]);
    await page.goto('/c/atelier/replays');
    await page.getByTestId('replay-draw-source').click();
    const sheet = page.getByTestId('replay-topic-sheet');
    await expect(sheet).toHaveAttribute('data-topic', 'source:commandes');
    await expect(page.getByTestId('replay-topic-go-topic')).toBeVisible();
    expect(page.url()).not.toContain('job=');
    expect(new URL(page.url()).pathname).toBe('/c/atelier/replays');
  });

  test('the map: a click on a broker keeps the screen and opens its detail in the column', async ({ page }) => {
    await page.goto('/c/banc');
    const tile = page.locator('[data-testid^="board-broker-"]').first();
    await expect(tile).toBeVisible();
    const id = (await tile.getAttribute('data-testid'))!.slice('board-broker-'.length);
    await tile.click();
    await expect(page).toHaveURL(new RegExp(`lu=broker(%3A|:)${id}(&|$)`));
    expect(new URL(page.url()).pathname).toBe('/c/banc');
    await expect(page.getByTestId('board-open')).toHaveAttribute('href', new RegExp(`/b/${id}(\\?|$)`));
    await expect(page.getByTestId('board-open-replicas')).toBeVisible();
    await expect(floating(page)).toHaveCount(0);
  });

  test('the teams: a click on a team opens its sheet, on the same screen', async ({ page }) => {
    await page.goto('/c/banc/org?tab=teams');
    const team = page.getByTestId('team-band').first();
    await expect(team).toBeVisible();
    await team.click();
    const sheet = page.getByTestId('team-sheet');
    await expect(sheet).toBeVisible();
    await expect(team).toHaveAttribute('aria-pressed', 'true');
    expect(new URL(page.url()).pathname).toBe('/c/banc/org');
    expect(new URL(page.url()).searchParams.get('lu')).toBe(`team:${await sheet.getAttribute('data-team')}`);
  });

  test('CompareRacks: a click on a broker opens its sheet of the comparison, with its ways', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const broker = page.getByTestId('compare-by-rack').locator('[data-menu-node^="b"]').first();
    await expect(broker).toBeVisible();
    const key = (await broker.getAttribute('data-menu-node'))!;
    await broker.click();
    const sheet = page.getByTestId('compare-sheet');
    await expect(sheet).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`open=${key}`));
    expect(new URL(page.url()).pathname).toBe('/c/demo/compare');
    await expect(sheet.getByTestId('compare-sheet-moves')).toBeVisible();
    await expect(page.getByTestId('around').getByTestId('compare-sheet-events')).toBeVisible();
    await expect(floating(page)).toHaveCount(0);
  });
});

// The menu that remains behind « Autres actions ▾ »: the one of a subject, in the column of Schemas.
const subject = async (page: Page) => {
  await page.goto('/c/atelier/schemas');
  const row = page.getByTestId('schema-row').first();
  await expect(row).toBeVisible();
  return row;
};

test.describe('the keys of the menu', () => {
  test('« Autres actions ▾ » of the detail opens the menu', async ({ page }) => {
    await (await subject(page)).click();
    const more = page.getByTestId('schema-card-menu-more');
    await expect(more).toBeVisible();
    await expect(more).toHaveAttribute('aria-expanded', 'false');
    await more.click();
    await expect(more).toHaveAttribute('aria-expanded', 'true');
    await expect(floating(page)).toHaveCount(1);
    await expect(floating(page).locator('section[data-menu="open"]')).toBeVisible();
    await expect(floating(page).getByTestId('schema-card-events')).toBeVisible();
  });

  test('Shift+Tab from the first entry closes the menu and gives the focus back to its button; Tab closes it too', async ({ page }) => {
    await (await subject(page)).click();
    const more = page.getByTestId('schema-card-menu-more');
    await more.click();
    await expect(floating(page)).toHaveCount(1);
    await page.keyboard.press('Shift+Tab');
    await expect(floating(page)).toHaveCount(0);
    await expect(more).toBeFocused();
    await more.click();
    await expect(floating(page)).toHaveCount(1);
    await page.keyboard.press('Tab');
    await expect(floating(page)).toHaveCount(0);
  });

  test('Escape on the menu closes it and gives the focus back to « Autres actions ▾ »', async ({ page }) => {
    await (await subject(page)).click();
    await page.getByTestId('schema-card-menu-more').click();
    await expect(floating(page)).toHaveCount(1);
    await page.keyboard.press('Escape');
    await expect(floating(page)).toHaveCount(0);
    await expect(page.getByTestId('schema-card-menu-more')).toBeFocused();
  });

  test('in the menu of the button of a sheet: End goes to the last entry, Home to the first, ArrowUp from the first to the last', async ({ page }) => {
    await (await subject(page)).click();
    await page.getByTestId('schema-card-menu-more').click();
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
  // The panel of a node is gone, and « Centrer ici » with it: the chosen line is the marked one, and the column has the ways.
  test('a click on a topic of the flow marks its line and shows its ways out in the column: here, then the other screens', async ({ page }) => {
    await page.goto('/c/banc/flow?family=orders');
    const topic = page.getByTestId('flow-topic').first();
    const name = (await topic.getAttribute('aria-label')) ?? '';
    await topic.click();
    await expect(topic).toHaveAttribute('aria-pressed', 'true');
    await expect(chosen(page)).toContainText(name);
    await expect(chosen(page).getByRole('button', { name: 'Ne montrer que lui' })).toBeVisible();
    await expect(page.getByTestId('around').getByRole('link', { name: 'Topic', exact: true })).toBeVisible();
    await expect(page.locator('[role="menu"]:popover-open')).toHaveCount(0);
  });
});
