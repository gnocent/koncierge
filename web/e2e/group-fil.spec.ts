import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The thread of a consumer group (0.39, lot 1, step 6b), behind `?fil=1` on the flow pane of the page of a group.
// `demo`: `billing` reads one topic (`orders`). `streams`: `orders-enricher` reads several topics. `kafka4`: a share group.
const ONE = { cluster: 'demo', group: 'billing' };
const MANY = { cluster: 'streams', group: 'orders-enricher' };
const SHARE = { cluster: 'kafka4', group: 'notifications-mail-dispatch' };
const fil = (c: { cluster: string; group: string }, query = '') => `/c/${c.cluster}/g/${c.group}?fil=1${query}`;

/** The topics the server says the group reads (its own answer, readings and topics together), in no particular order. */
async function topicsOf(page: Page, c: { cluster: string; group: string }): Promise<string[]> {
  const r = await page.request.get(`/api/v1/clusters/${c.cluster}/groups/${c.group}`);
  expect(r.ok()).toBe(true);
  const g = await r.json();
  const names = new Set<string>();
  for (const x of [...(g.readings ?? []), ...(g.topics ?? [])]) names.add(x.topic);
  return [...names];
}

/** The distinct layers drawn in the Flux lane. */
async function layersOf(page: Page): Promise<string[]> {
  const ids = await page.getByTestId('group-fil-flux-layer').evaluateAll((els) => els.map((e) => e.getAttribute('data-layer') ?? ''));
  return [...new Set(ids)];
}

/** The thread is drawn with its series. */
async function drawn(page: Page) {
  await expect(page.getByTestId('group-fil')).toBeVisible();
  await expect(page.getByTestId('group-fil-flux-produced').first()).toBeAttached({ timeout: 20_000 });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a group of one topic: the ribbons, the axis, the unit, one line of topic, the reservoir, no stacked layer', async ({ page }) => {
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  expect((await topicsOf(page, ONE)).length).toBe(1);
  await page.goto(fil(ONE));
  await drawn(page);
  await expect(page.getByTestId('group-fil-flux-read').first()).toBeAttached({ timeout: 20_000 });
  await expect(page.getByTestId('fil-axis')).toBeVisible();
  await expect(page.getByTestId('fil-axis').locator('.tick').first()).toBeVisible();
  await expect(page.getByTestId('group-fil').locator('.head .title').first()).toContainText('msg/s');
  await expect(page.getByTestId('group-fil-topics')).toBeVisible();
  await expect(page.getByTestId('group-fil-topics-rows').locator('[data-testid^="group-fil-topic-"]')).toHaveCount(1);
  await expect(page.getByTestId('group-fil-backlog')).toBeVisible();
  await expect(page.getByTestId('group-fil-flux-layer')).toHaveCount(0);
  expect(problems).toEqual([]);
});

test('a group of several topics: one layer and one line per topic, a click isolates a topic, a second click frees it', async ({ page }) => {
  const topics = await topicsOf(page, MANY);
  expect(topics.length).toBeGreaterThanOrEqual(2);
  expect(topics.length).toBeLessThanOrEqual(6);
  await page.goto(fil(MANY));
  await drawn(page);
  const rows = page.getByTestId('group-fil-topics-rows').locator('[data-testid^="group-fil-topic-"]');
  await expect(rows).toHaveCount(topics.length);
  await expect.poll(async () => (await layersOf(page)).sort()).toEqual([...topics].sort());

  const one = topics[0];
  const row = page.getByTestId(`group-fil-topic-${one}`);
  await expect(row).not.toHaveAttribute('aria-current', 'true');
  await row.click();
  await expect(page).toHaveURL(new RegExp(`lu=${encodeURIComponent(one).replace(/\./g, '\\.')}`));
  await expect(page.getByTestId(`group-fil-topic-${one}`)).toHaveAttribute('aria-current', 'true');
  await expect(page.getByTestId('group-fil-flux-layer')).toHaveCount(0);
  await expect(page.getByTestId('group-fil-flux-produced').first()).toBeAttached();

  await page.getByTestId(`group-fil-topic-${one}`).click();
  await expect(page).not.toHaveURL(/[?&]lu=/);
  await expect(page.getByTestId(`group-fil-topic-${one}`)).not.toHaveAttribute('aria-current', 'true');
  await expect.poll(async () => (await layersOf(page)).length).toBe(topics.length);
});

test('the cursor: over the Flux lane the bubble lists readings of several lanes at the same hour', async ({ page }) => {
  await page.goto(fil(MANY));
  await drawn(page);
  await expect(page.getByTestId('fil-bubble')).toHaveCount(0);
  const axis = (await page.getByTestId('fil-axis').boundingBox())!;
  const lane = (await page.getByTestId('group-fil-flux').boundingBox())!;
  // The column under the pointer may hold no reading (a series that starts late): the first place of the plot that reads in several lanes.
  const lines = page.getByTestId('fil-bubble').locator('.line');
  let found = 0;
  for (let i = 0; i < 50 && found < 2; i++) {
    const part = 0.99 - i * 0.02;
    await page.mouse.move(axis.x + axis.width * part, lane.y + lane.height / 2);
    await expect(page.getByTestId('fil-bubble')).toBeVisible();
    await expect(page.getByTestId('fil-cursor')).toBeVisible();
    found = await lines.count();
  }
  expect(found).toBeGreaterThanOrEqual(2);
  const labels = await lines.locator('.lab').allInnerTexts();
  expect(new Set(labels).size).toBe(labels.length);
});

test('the thread is the arrival of the page, with or without fil=1; the other panes have none', async ({ page }) => {
  await page.goto(`/c/${ONE.cluster}/g/${ONE.group}`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-fil')).toBeVisible();
  await page.goto(`/c/${ONE.cluster}/g/${ONE.group}?view=description`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-fil')).toBeVisible();
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}?view=description`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
});

test('a share group and an open crossing keep their page: no thread even with fil=1', async ({ page }) => {
  await page.goto(fil(SHARE));
  await expect(page.getByTestId('group-share-banner')).toBeVisible();
  await expect(page.getByTestId('group-fil')).toHaveCount(0);

  const topics = await topicsOf(page, MANY);
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}/t/${topics[0]}?fil=1`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
});

test('at 1280 px the page with the thread does not scroll sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil(MANY));
  await drawn(page);
  await expect(page.getByTestId('group-fil-backlog')).toBeVisible();
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});

// Lot 2 (0.39): the lanes of the members and of the partitions, the ribbon divided towards the machines.
const MANUAL = { cluster: 'manual', group: 'ledger-sink' };
const LANES = ['group-fil-flux', 'group-fil-topics', 'group-fil-members', 'group-fil-partitions', 'group-fil-backlog'];

interface Detail {
  group?: { members?: { id: string; client_host?: string }[] | null };
  balance?: { members?: { id: string; rate?: number }[] };
}
async function detailOf(page: Page, c: { cluster: string; group: string }): Promise<Detail> {
  const r = await page.request.get(`/api/v1/clusters/${c.cluster}/groups/${c.group}`);
  expect(r.ok()).toBe(true);
  return r.json();
}
/** The machines the members that are measured read from, as the server says it (a host without a rate is not a branch). */
function machinesOf(d: Detail): string[] {
  const host = new Map((d.group?.members ?? []).map((m) => [m.id, (m.client_host ?? '').replace(/^\//, '')]));
  const out = new Set<string>();
  for (const b of d.balance?.members ?? []) {
    const h = host.get(b.id);
    if (h && b.rate && b.rate > 0) out.add(h);
  }
  return [...out];
}

test('five lanes, in this order from top to bottom: Flow, Topics read, Members, Partitions, Reservoir', async ({ page }) => {
  await page.goto(fil(MANY));
  await drawn(page);
  const ys: number[] = [];
  for (const id of LANES) {
    const box = page.getByTestId(id);
    await expect(box).toBeVisible();
    ys.push((await box.boundingBox())!.y);
  }
  for (let i = 1; i < ys.length; i++) expect(ys[i], `${LANES[i]} under ${LANES[i - 1]}`).toBeGreaterThan(ys[i - 1]);
});

test('the titles of the lanes Members and Partitions name the topic read', async ({ page }) => {
  const topics = await topicsOf(page, MANY);
  expect(topics.length).toBeGreaterThanOrEqual(2);
  await page.goto(fil(MANY));
  await drawn(page);
  // The title of a lane is its head, the block just before the lane (the testid is on the plot).
  const head = (id: string) => page.getByTestId(id).locator('xpath=preceding-sibling::div[1]');
  const members = head('group-fil-members');
  const partitions = head('group-fil-partitions');
  await expect(page.getByTestId('group-fil-members')).toBeVisible();
  // textContent: the title is drawn in capitals by the style, not in the text.
  const text = async (l: typeof members) => (await l.textContent()) ?? '';
  await expect.poll(async () => { const h = await text(members); return topics.some((tp) => h.includes(tp)); }).toBe(true);
  await expect.poll(async () => { const h = await text(partitions); return topics.some((tp) => h.includes(tp)); }).toBe(true);

  const one = topics[0];
  await page.goto(fil(MANY, `&lu=${encodeURIComponent(one)}`));
  await drawn(page);
  await expect(members).toContainText(`${one}`);
  await expect(partitions).toContainText(`${one}`);
  // The others are not the topic of these lanes.
  for (const other of topics.filter((tp) => tp !== one && !one.includes(tp) && !tp.includes(one))) {
    await expect(members).not.toContainText(other);
  }
});

test('the lane Members: a line per member from 2 to 12 members, a sentence for one member or none', async ({ page }) => {
  for (const c of [ONE, MANY]) {
    const n = ((await detailOf(page, c)).group?.members ?? []).length;
    await page.goto(fil(c));
    await drawn(page);
    await expect(page.getByTestId('group-fil-members')).toBeVisible();
    if (n >= 2 && n <= 12) {
      await expect(page.getByTestId('group-fil-member')).toHaveCount(n);
      await expect(page.getByTestId('group-fil-members-empty')).toHaveCount(0);
    } else if (n <= 1) {
      await expect(page.getByTestId('group-fil-members-empty')).toBeVisible();
      await expect(page.getByTestId('group-fil-member')).toHaveCount(0);
    }
  }
});

test('the ribbon read is divided: a branch per machine, the others gathered after six; none for a manual group', async ({ page }) => {
  const d = await detailOf(page, MANY);
  const machines = machinesOf(d);
  await page.goto(fil(MANY));
  await drawn(page);
  if (machines.length === 0) {
    await expect(page.getByTestId('group-fil-split')).toHaveCount(0);
  } else {
    await expect(page.getByTestId('group-fil-split')).toBeVisible();
    await expect(page.getByTestId('group-fil-split-branch')).toHaveCount(Math.min(machines.length, 6) + (machines.length > 6 ? 1 : 0));
    if (machines.length <= 6) {
      const hosts = await page.getByTestId('group-fil-split-branch').evaluateAll((els) => els.map((e) => e.getAttribute('data-host') ?? ''));
      expect(hosts.sort()).toEqual([...machines].sort());
    } else {
      await expect(page.locator('[data-testid="group-fil-split-branch"][data-others="true"]')).toHaveCount(1);
    }
  }
  await page.goto(fil(MANUAL));
  await expect(page.getByTestId('group-fil')).toBeVisible();
  await expect(page.getByTestId('group-fil-split')).toHaveCount(0);
});

test('a manual group: the thread is drawn, the lane Members says there is no member, the page has no error', async ({ page }) => {
  test.setTimeout(120_000);
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  await page.goto(fil(MANUAL));
  await expect(page.getByTestId('group-fil')).toBeVisible();
  await expect(page.getByTestId('group-fil-members-empty')).toBeVisible({ timeout: 90_000 });
  await expect(page.getByTestId('group-fil-member')).toHaveCount(0);
  await expect(page.getByTestId('group-fil-unavailable')).toHaveCount(0);
  expect(problems).toEqual([]);
});

test('at 1280 px the five lanes do not scroll the page sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil(MANY));
  await drawn(page);
  for (const id of LANES) await expect(page.getByTestId(id)).toBeVisible();
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});

// Lot 2 (0.39, step 8b): the band of five tiles, the line of identity and the alerts lifted above the thread.
test('the arrival holds the band of five tiles and its marks; the other panes do not draw the line of identity', async ({ page }) => {
  await page.goto(fil(MANY));
  await drawn(page);
  const band = page.getByTestId('group-summary-band');
  await expect(band).toBeVisible();
  await expect(band.locator('[data-testid^="group-tile-"]')).toHaveCount(5);
  await expect(page.getByTestId('group-summary-read')).toBeVisible();
  await expect(page.getByTestId('group-summary-produced')).toBeVisible();
  await expect(page.getByTestId('group-summary-delay').or(page.getByTestId('group-summary-lag')).first()).toBeVisible();
  await expect(page.getByTestId('group-summary-balance')).toBeVisible();
  await expect(page.getByTestId('group-identity')).toBeVisible();
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}?view=topics`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-identity')).toHaveCount(0);
});

test('the line of identity says the state and the members the server tells, and leads to the pane of the members', async ({ page }) => {
  const d = (await detailOf(page, MANY)) as Detail & { summary?: { state?: string } };
  const members = (d.group?.members ?? []).length;
  expect(d.summary?.state).toBeTruthy();
  expect(members).toBeGreaterThanOrEqual(1);
  await page.goto(fil(MANY));
  await drawn(page);
  const identity = page.getByTestId('group-identity');
  await expect(identity).toBeVisible();
  // The pill of the head says the state in the same words.
  const word = ((await page.getByTestId('group-state').textContent()) ?? '').trim();
  expect(word.length).toBeGreaterThan(0);
  expect(((await identity.textContent()) ?? '').toLowerCase()).toContain(word.toLowerCase());
  const m = page.getByTestId('group-summary-members');
  await expect(m).toBeVisible();
  expect(((await m.textContent()) ?? '').match(/\d+/)?.[0]).toBe(String(members));
  await expect(m.locator('a')).toHaveAttribute('href', /[?&]view=members/);
});

test('an alert of the group rises above the line of identity, once; a group with none has no such block', async ({ page }) => {
  await page.goto(fil(MANUAL));
  await expect(page.getByTestId('group-fil')).toBeVisible();
  const alerts = page.getByTestId('group-fil-alerts');
  await expect(alerts).toBeVisible();
  await expect(alerts.getByTestId('group-manual-banner')).toHaveCount(1);
  await expect(page.getByTestId('group-manual-banner')).toHaveCount(1);
  await expect(page.getByTestId('group-identity')).toBeVisible();
  const a = (await alerts.boundingBox())!;
  const i = (await page.getByTestId('group-identity').boundingBox())!;
  expect(a.y + a.height).toBeLessThanOrEqual(i.y + 1);

  // A group in good order: no block of alerts (what the server says of its verdict decides, not the name of the group).
  const d = (await detailOf(page, ONE)) as { summary?: { verdict?: { name?: string }; blocked?: unknown[] } };
  test.skip(!!d.summary?.verdict && d.summary.verdict.name !== 'healthy', 'the group has a verdict that is not healthy');
  await page.goto(fil(ONE));
  await drawn(page);
  await expect(page.getByTestId('group-identity')).toBeVisible();
  await expect(page.getByTestId('group-fil-alerts')).toHaveCount(0);
});

test('at 1280 px the band and the line of identity do not overflow: no sideways scroll, no tile that spills', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil(MANY));
  await drawn(page);
  await expect(page.getByTestId('group-identity')).toBeVisible();
  const tiles = page.getByTestId('group-summary-band').locator('[data-testid^="group-tile-"]');
  await expect(tiles).toHaveCount(5);
  const spill = await tiles.evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.getAttribute('data-testid')));
  expect(spill).toEqual([]);
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});

// Lot 3 (0.39, step 8): the addresses of the page of a consumer group, and the Description that a share group and a crossing do not have.
test('the addresses of the page of a group: no view, view=flow and fil=1 open the thread; view=activity the History; the old ones go to their pane', async ({ page }) => {
  const base = `/c/${ONE.cluster}/g/${ONE.group}`;
  const open = async (query: string) => {
    await page.goto(`${base}${query}`);
    await expect(page.getByTestId('group-state')).toBeVisible();
  };
  for (const q of ['', '?view=flow', '?fil=1']) {
    await open(q);
    await expect(page.getByTestId('group-fil'), q).toBeVisible();
    await expect(page.getByTestId('group-view-flow'), q).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('group-activity-block'), q).toHaveCount(0);
  }
  await open('?view=activity');
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  await expect(page.getByTestId('group-activity-block')).toBeVisible();
  await expect(page.getByTestId('group-view-activity')).toHaveAttribute('aria-current', 'page');
  // The addresses of before the tabs: messages is the pane of the members, time the lag.
  await open('?view=messages');
  await expect(page.getByTestId('group-view-members')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  await open('?view=time');
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  // A crossing opens on the lag, with no thread, even when the address asks for the flow.
  const topic = (await topicsOf(page, ONE))[0];
  for (const q of ['', '?view=flow', '?fil=1']) {
    await page.goto(`${base}/t/${topic}${q}`);
    await expect(page.getByTestId('group-state'), q).toBeVisible();
    await expect(page.getByTestId('group-fil'), q).toHaveCount(0);
    await expect(page.getByTestId('group-view-topics'), q).toHaveAttribute('aria-current', 'page');
  }
});

test('a share group and an open crossing have no Description pane; a group has it, second of six', async ({ page }) => {
  await page.goto(`/c/${ONE.cluster}/g/${ONE.group}`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveCount(6);
  await expect(page.locator('[data-testid^="group-view-"]').nth(1)).toHaveAttribute('data-testid', 'group-view-description');

  await page.goto(`/c/${SHARE.cluster}/g/${SHARE.group}`);
  await expect(page.getByTestId('group-share-banner')).toBeVisible();
  await expect(page.getByTestId('group-view-description')).toHaveCount(0);
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveCount(3);
  await page.goto(`/c/${SHARE.cluster}/g/${SHARE.group}?view=description`);
  await expect(page.getByTestId('group-share-banner')).toBeVisible();
  await expect(page.getByTestId('group-view-description')).toHaveCount(0);
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');

  const topic = (await topicsOf(page, MANY))[0];
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}/t/${topic}`);
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-view-description')).toHaveCount(0);
  await expect(page.getByTestId('group-view-flow')).toBeVisible();
});
