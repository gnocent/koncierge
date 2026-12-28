import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The arrival of the page of a consumer group (`?fil=1` still opens it): the Activity tab for an ordinary group, the thread of 0.39 for the others.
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


/** The Activity tab of an ordinary consumer group is drawn. */
async function drawnActivity(page: Page) {
  await expect(page.getByTestId('group-activity')).toBeVisible();
  await expect(page.getByTestId('activity-flux')).toBeVisible({ timeout: 30_000 });
}
const picks = (page: Page, kind: string) => page.locator(`[data-testid="activity-pick"][data-kind="${kind}"]`);
const keysOf = (page: Page, kind: string) => picks(page, kind).evaluateAll((els) => els.map((e) => e.getAttribute('data-key') ?? ''));
const bare = (host: string | undefined) => (host ?? '').replace(/^\//, '');
const BANDS = ['activity-flux', 'activity-topics', 'activity-members', 'activity-partitions', 'activity-tank'];

/** The pairs of texts of a same band whose boxes cover one another by more than their line spacing. */
function covered(page: Page): Promise<string[]> {
  return page.locator('[data-testid="group-activity"] svg.draw').evaluate((svg) => {
    const out: string[] = [];
    for (const band of svg.querySelectorAll('[data-testid="activity-flux"], [data-testid="activity-topics"], [data-testid="activity-members"], [data-testid="activity-turns"], [data-testid="activity-partitions"], [data-testid="activity-tank"]')) {
      const boxes = [...band.querySelectorAll('text')].map((t) => ({ said: t.textContent?.trim() ?? '', r: t.getBoundingClientRect() })).filter((b) => b.said && b.r.width);
      boxes.forEach((a, i) => boxes.slice(i + 1).forEach((b) => {
        const x = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left);
        const y = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top);
        if (x > 1 && y > 3) out.push(`${a.said} / ${b.said}`);
      }));
    }
    return out;
  });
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

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a group of one topic: the flow, the axis, the unit, one band of topic, the reservoir', async ({ page }) => {
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  await page.goto(fil(ONE));
  await drawnActivity(page);
  const flux = page.getByTestId('activity-flux');
  await expect(flux).toContainText('msg/s');
  await expect(page.getByTestId('group-activity').locator('text', { hasText: /^\d{2}:\d{2}$/ }).first()).toBeVisible();
  await expect(picks(page, 'topic')).toHaveCount(1);
  await expect(page.getByTestId('activity-tank')).toBeVisible();
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  expect(problems).toEqual([]);
});

/** A group of two topics, found by the API, that Activity draws whole. `MANY` is gathered as a large group is: it does not fit. */
async function firstWhole(page: Page): Promise<{ cluster: string; group: string }> {
  for (const cluster of ['demo', 'streams', 'clients', 'gestes', 'storm']) {
    const r = await page.request.get(`/api/v1/clusters/${cluster}/groups`);
    if (!r.ok()) continue;
    const names = ((await r.json()).items ?? []).map((g: { name?: string; group?: string }) => g.name ?? g.group).filter(Boolean) as string[];
    for (const group of names.slice(0, 40)) {
      const d = await page.request.get(`/api/v1/clusters/${cluster}/groups/${encodeURIComponent(group)}`);
      if (!d.ok()) continue;
      const g = await d.json();
      const pos = (g.positions ?? []) as { topic: string; behind?: number }[];
      const n = new Set(pos.map((p) => p.topic)).size;
      if (g.summary?.type === 'share' || g.summary?.coordination === 'manual' || n !== 2 || pos.length > 48 || !g.group?.members?.length) continue;
      return { cluster, group };
    }
  }
  throw new Error('no e2e consumer group of two topics with members');
}

/** The strip of a topic in the drawing of Activity. */
const firstTopic = (page: Page, name: string) => page.locator(`[data-testid="activity-pick"][data-kind="topic"][data-key="${name}"]`);

test('a group of several topics: one strip per topic, a click chooses a topic, a second one shows it alone, the filter isolates it', async ({ page }) => {
  const whole = await firstWhole(page);
  const topics = await topicsOf(page, whole);
  expect(topics.length).toBeGreaterThanOrEqual(2);
  expect(topics.length).toBeLessThanOrEqual(6);
  await page.goto(fil(whole));
  await drawnActivity(page);
  await expect(picks(page, 'topic')).toHaveCount(topics.length);
  await expect.poll(async () => (await keysOf(page, 'topic')).sort()).toEqual([...topics].sort());

  const one = topics[0];
  const row = firstTopic(page, one);
  await row.click();
  await expect.poll(() => new URL(page.url()).searchParams.get('lu')).toBe(`topic:${one}`);
  await expect(row).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('object-detail')).toContainText(one);
  await expect(page.getByTestId('object-detail')).toContainText(/Produit|Produced/);

  // A second click shows the topic alone; « Back » undoes it, Escape lets go of the choice.
  await row.click();
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBe(one);
  await expect(picks(page, 'topic')).toHaveCount(1);
  await page.goBack();
  await expect(picks(page, 'topic')).toHaveCount(topics.length);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);

  const field = page.getByTestId('group-filter-topic');
  await field.fill(one);
  await expect(picks(page, 'topic')).toHaveCount(1);
  await expect(picks(page, 'topic')).toHaveAttribute('data-key', one);
  await field.fill('');
  await expect(picks(page, 'topic')).toHaveCount(topics.length);
});

test('the bubbles: at one place of the scale of time, the bands say their readings at the same hour', async ({ page }) => {
  const whole = await firstWhole(page);
  await page.goto(fil(whole));
  await drawnActivity(page);
  const bubble = page.getByTestId('readout');
  await expect(bubble).toBeHidden();
  const shapes = [page.getByTestId('activity-produced'), page.getByTestId('activity-read'), firstTopic(page, (await keysOf(page, 'topic'))[0]).locator('rect.plate')];
  const plot = (await page.getByTestId('activity-produced').boundingBox())!;
  const x = plot.x + plot.width * 0.9;
  const said: string[] = [];
  for (const shape of shapes) {
    const box = (await shape.boundingBox())!;
    // The topic strip is read beside its name plate, under the same x as the two curves.
    const y = box.y + box.height / 2;
    await page.mouse.move(0, 0);
    await expect(bubble).toBeHidden();
    // The fill of a curve may be thin at this x: the first height of the shape that answers.
    for (const part of [0.5, 0.75, 0.9, 0.97, 0.25, 0.1]) {
      await page.mouse.move(x, shape === shapes[2] ? y : box.y + box.height * part);
      if (await bubble.isVisible()) break;
    }
    await expect(bubble).toBeVisible();
    said.push(await bubble.innerText());
  }
  const hours = said.map((s) => s.match(/\d{2}:\d{2}/)?.[0]);
  expect(hours[0]).toBeTruthy();
  expect(new Set(hours).size, said.join(' | ')).toBe(1);
  expect(said[0]).toMatch(/produit|produced|msg\/s|pas mesuré|not measured/i);
});

test('the arrival of the page, with or without fil=1: Activity for a group of one topic or of several; the other panes do not draw it', async ({ page }) => {
  for (const c of [ONE, MANY]) {
    for (const q of ['', '?fil=1']) {
      await page.goto(`/c/${c.cluster}/g/${c.group}${q}`);
      await drawnActivity(page);
      await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page');
    }
    await page.goto(`/c/${c.cluster}/g/${c.group}?view=description`);
    await expect(page.getByTestId('state-pill')).toBeVisible();
    await expect(page.getByTestId('group-activity')).toHaveCount(0);
  }
});

test('a share group and an old crossing address keep their page: no Activity drawing of an ordinary group even with fil=1', async ({ page }) => {
  await page.goto(fil(SHARE));
  await expect(page.getByTestId('group-share-top')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-activity')).toHaveCount(0);

  const topics = await topicsOf(page, MANY);
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}/t/${topics[0]}?fil=1`);
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBe(topics[0]);
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await expect(page.getByTestId('group-activity')).toHaveCount(0);
});

test('at 1280 px the page with the drawing of Activity does not scroll sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil(MANY));
  await drawnActivity(page);
  await expect(page.getByTestId('activity-tank')).toBeVisible();
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});

// Lot 2 (0.39): the lanes of the members and of the partitions, the ribbon divided towards the machines.
const LANES = ['group-fil-flux', 'group-fil-topics', 'group-fil-members', 'group-fil-partitions', 'group-fil-backlog'];
const RESERVED_MARGIN = 4;
const MANUAL = { cluster: 'manual', group: 'ledger-sink' };

interface Detail {
  group?: { members?: { id: string; client_host?: string }[] | null };
  balance?: { members?: { id: string; rate?: number }[] };
}
async function detailOf(page: Page, c: { cluster: string; group: string }): Promise<Detail> {
  const r = await page.request.get(`/api/v1/clusters/${c.cluster}/groups/${c.group}`);
  expect(r.ok()).toBe(true);
  return r.json();
}

test('five bands, in this order from top to bottom: Flow, Topics read, Members, Partitions, what is not read', async ({ page }) => {
  const whole = await firstWhole(page);
  await page.goto(fil(whole));
  await drawnActivity(page);
  const ys: number[] = [];
  for (const id of BANDS) {
    const box = page.getByTestId(id);
    await expect(box).toBeVisible();
    ys.push((await box.boundingBox())!.y);
  }
  for (let i = 1; i < ys.length; i++) expect(ys[i], `${BANDS[i]} under ${BANDS[i - 1]}`).toBeGreaterThan(ys[i - 1]);
});

test('the partitions and the machines name the topic read: each partition says its topic, the filter keeps that topic only', async ({ page }) => {
  // Partitions drawn one by one (`billing`): each says its topic.
  const read = await topicsOf(page, ONE);
  await page.goto(fil(ONE));
  await drawnActivity(page);
  const labels = () => picks(page, 'partition').evaluateAll((els) => els.map((e) => e.getAttribute('aria-label') ?? ''));
  await expect.poll(async () => (await labels()).length).toBeGreaterThan(0);
  for (const said of await labels()) expect(read.some((tp) => said.endsWith(` ${tp}`)), said).toBe(true);

  // Several topics: the filter keeps one, and the drawing names no other.
  const whole = await firstWhole(page);
  const topics = await topicsOf(page, whole);
  expect(topics.length).toBe(2);
  const [one, other] = topics;
  await page.goto(fil(whole, `&q=${encodeURIComponent(one)}`));
  await drawnActivity(page);
  await expect.poll(() => keysOf(page, 'topic')).toEqual([one]);
  await expect(page.getByTestId('group-activity').locator('svg.draw')).not.toContainText(other);
  for (const key of await keysOf(page, 'partition')) expect(key.startsWith(`${one}/`), key).toBe(true);
});

test('the band Members: a layer per member, and a sentence when there is none', async ({ page }) => {
  for (const c of [ONE]) {
    const n = ((await detailOf(page, c)).group?.members ?? []).length;
    expect(n).toBeGreaterThan(0);
    await page.goto(fil(c));
    await drawnActivity(page);
    await expect(page.getByTestId('activity-layer')).toHaveCount(n);
    await expect(page.getByTestId('activity-members')).not.toContainText(/Aucun membre|No member/);
  }
  // No e2e group of this kind stands without a member: the answer of billing, its members taken away.
  await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    return route.fulfill({ response: res, json: { ...body, group: { ...body.group, members: [] } } });
  });
  await page.goto(fil(ONE));
  await expect(page.getByTestId('activity-members')).toContainText(/Aucun membre|No member/, { timeout: 30_000 });
  await expect(page.getByTestId('activity-layer')).toHaveCount(0);
});

test('what is read is divided: a line per machine of the members; none for a manual group', async ({ page }) => {
  const whole = await firstWhole(page);
  const d = await detailOf(page, whole);
  const hosts = [...new Set((d.group?.members ?? []).map((m) => bare(m.client_host)))].sort();
  const measured = machinesOf(d);
  expect(hosts.length).toBeGreaterThan(0);
  await page.goto(fil(whole));
  await drawnActivity(page);
  if (hosts.length <= 6) {
    await expect.poll(async () => (await keysOf(page, 'host')).map(bare).sort()).toEqual(hosts);
    for (const h of measured) await expect(page.locator(`[data-testid="activity-pick"][data-kind="host"][data-key$="${h}"]`)).toHaveCount(1);
  } else {
    // The others are gathered.
    await expect(page.getByTestId('activity-thin')).toBeVisible();
  }
  await page.goto(fil(MANUAL));
  await drawnActivity(page);
  await expect(picks(page, 'host')).toHaveCount(0);
});

test('a manual group: Activity is drawn, the band Members says the reader is not declared, the page has no error', async ({ page }) => {
  test.setTimeout(120_000);
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  await page.goto(fil(MANUAL));
  await expect(page.getByTestId('group-activity')).toBeVisible();
  await expect(page.getByTestId('activity-undeclared')).toBeVisible({ timeout: 90_000 });
  await expect(page.getByTestId('activity-members')).toContainText(/Lecteur non déclaré|Undeclared reader/);
  await expect(picks(page, 'host')).toHaveCount(0);
  await expect(page.getByTestId('activity-layer')).toHaveCount(0);
  await expect(page.getByTestId('group-activity').locator('..').getByRole('alert')).toHaveCount(0);
  expect(problems).toEqual([]);
});

test('at 1280 px the five bands do not scroll the page sideways', async ({ page }) => {
  const whole = await firstWhole(page);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil(whole));
  await drawnActivity(page);
  for (const id of BANDS) await expect(page.getByTestId(id)).toBeVisible();
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});

// The second half of this file: the tiles and the line of identity of 0.39 are the figures of the Activity tab and the pill of the head.
const secondTiles = (page: Page) => page.getByTestId('group-activity-top').locator('[data-testid^="group-top-"]');
/** « Que faire ? » heads the column on the right, open at this width. */
const secondTodo = (page: Page) => page.getByRole('heading', { name: /Que faire|What to do/ });
/** The sheet of what is chosen in the drawing, in the column on the right. */
const secondSheet = (page: Page) => page.getByTestId('side-detail').getByTestId('object-detail');

// Lot 2 (0.39, step 8b): the band of five tiles, the line of identity and the alerts lifted above the thread.
test('the arrival holds the band of five tiles and its marks; the other panes do not draw the line of identity', async ({ page }) => {
  await page.goto(fil(MANY));
  await drawnActivity(page);
  await expect(page.getByTestId('group-activity-top')).toBeVisible();
  await expect(secondTiles(page)).toHaveCount(5);
  // Read, share of what is produced, age of the oldest, unread, balance between the members.
  for (const id of ['read', 'share', 'age', 'lag', 'members']) await expect(page.getByTestId(`group-top-${id}`)).toBeVisible();
  await expect(page.getByTestId('group-catchup')).toContainText(/\d/);
  await expect(page.getByTestId('group-behind')).toBeVisible();
  await expect(page.getByTestId('group-lag')).toContainText(/\d/);
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}?view=topics`);
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await expect(page.getByTestId('group-activity-top')).toHaveCount(0);
});

test('the line of identity says the state and the members the server tells, and leads to the pane of the members', async ({ page }) => {
  const d = (await detailOf(page, MANY)) as Detail & { summary?: { state?: string } };
  const members = (d.group?.members ?? []).length;
  expect(d.summary?.state).toBeTruthy();
  expect(members).toBeGreaterThanOrEqual(1);
  await page.goto(fil(MANY));
  await drawnActivity(page);
  // The state Kafka tells is in the bubble of the pill of the head; the members are a layer each in the drawing.
  await expect(page.getByTestId('state-pill')).toHaveAttribute('title', new RegExp(d.summary!.state!, 'i'));
  await expect(page.getByTestId('activity-layer')).toHaveCount(members);
  await expect(page.getByTestId('group-top-members')).toHaveAttribute('href', /[?&]view=members/);
});

test('an alert of the group rises above the line of identity, once; a group with none has no such block', async ({ page }) => {
  const manual = (await detailOf(page, MANUAL)) as { summary?: { active?: string } };
  await page.goto(fil(MANUAL));
  await drawnActivity(page);
  // What the banner of a manual group said: nobody is declared (said once, under the figures), and how it is judged (bubble of the verdict).
  const said = page.getByTestId('activity-undeclared');
  await expect(said).toHaveCount(1);
  const verdict = page.getByTestId('group-activity-top-verdict');
  const top = (await page.getByTestId('group-activity-top').boundingBox())!;
  expect(top.y + top.height).toBeLessThanOrEqual((await said.boundingBox())!.y + 1);
  if (manual.summary?.active === 'inactive') await expect(verdict).not.toHaveAttribute('data-niveau', 'ok');
  else {
    await verdict.hover();
    await expect(page.getByRole('tooltip')).toContainText(/jug|judg/i);
  }

  // A group in good order: no alert (what the server says of its verdict decides, not the name of the group).
  const d = (await detailOf(page, ONE)) as { summary?: { verdict?: { name?: string }; blocked?: unknown[] } };
  test.skip(!!d.summary?.verdict && d.summary.verdict.name !== 'healthy', 'the group has a verdict that is not healthy');
  await page.goto(fil(ONE));
  await drawnActivity(page);
  await expect(secondTodo(page)).toBeVisible();
  await expect(page.getByTestId('activity-undeclared')).toHaveCount(0);
  await expect(page.locator('[data-testid^="group-advice-do-"]:not([data-testid="group-advice-do-none"])')).toHaveCount(0);
});

test('at 1280 px the band and the line of identity do not overflow: no sideways scroll, no tile that spills', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil(MANY));
  await drawnActivity(page);
  await expect(page.getByTestId('state-pill')).toBeVisible();
  const tiles = secondTiles(page);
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
    await expect(page.getByRole('heading', { level: 1, name: ONE.group })).toBeVisible();
  };
  for (const q of ['', '?view=flow', '?fil=1']) {
    await open(q);
    await expect(page.getByTestId('group-activity'), q).toBeVisible();
    await expect(page.getByTestId('group-view-flow'), q).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('group-activity-block'), q).toHaveCount(0);
    await expect(page.getByTestId('group-fil'), q).toHaveCount(0);
  }
  await open('?view=activity');
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  await expect(page.getByTestId('group-history')).toBeVisible();
  await expect(page.getByTestId('group-view-activity')).toHaveAttribute('aria-current', 'page');
  // The addresses of before the tabs: messages is the pane of the members, time the lag.
  await open('?view=messages');
  await expect(page.getByTestId('group-view-members')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  await open('?view=time');
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-fil')).toHaveCount(0);
  // A former crossing address leads to the page of the group filtered on the topic: the lag, and the Description when it asks for the flow.
  const topic = (await topicsOf(page, ONE))[0];
  for (const [q, view] of [['', 'topics'], ['?view=flow', 'description'], ['?fil=1', 'topics']]) {
    await page.goto(`${base}/t/${topic}${q}`);
    await expect(page.getByTestId(`group-view-${view}`), q).toHaveAttribute('aria-current', 'page');
    await expect.poll(() => new URL(page.url()).searchParams.get('q'), { message: q }).toBe(topic);
    expect(new URL(page.url()).pathname, q).toBe(base);
    await expect(page.getByTestId('state-pill'), q).toBeVisible();
    await expect(page.getByTestId('group-fil'), q).toHaveCount(0);
    await expect(page.getByTestId('group-activity'), q).toHaveCount(0);
  }
});

test('a share group and an open crossing have no Description pane; a group has it, second of six', async ({ page }) => {
  await page.goto(`/c/${ONE.cluster}/g/${ONE.group}`);
  await expect(page.getByTestId('group-activity')).toBeVisible();
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveCount(6);
  await expect(page.locator('[data-testid^="group-view-"]').nth(1)).toHaveAttribute('data-testid', 'group-view-description');

  await page.goto(`/c/${SHARE.cluster}/g/${SHARE.group}`);
  await expect(page.getByTestId('group-share-top')).toBeVisible();
  await expect(page.getByTestId('group-view-description')).toHaveCount(0);
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveCount(3);
  await page.goto(`/c/${SHARE.cluster}/g/${SHARE.group}?view=description`);
  await expect(page.getByTestId('group-share-top')).toBeVisible();
  await expect(page.getByTestId('group-view-description')).toHaveCount(0);
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');

  // A former crossing address is now the page of the group, filtered on the topic: the tabs of the group, its Description among them.
  const topic = (await topicsOf(page, MANY))[0];
  await page.goto(`/c/${MANY.cluster}/g/${MANY.group}/t/${topic}`);
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveCount(6);
  await expect(page.getByTestId('group-view-description')).toBeVisible();
  await expect(page.getByTestId('group-view-flow')).toBeVisible();
});

// The rebalances named on the thread (0.40, step 0a): on the preset storm, stock-reservations rebalances every two minutes.
test('a group that rebalances: the drawing has a line at the hour of its rebalance', async ({ page }) => {
  test.setTimeout(150_000);
  // The preset rebalances every two minutes: wait for the server to have seen one before loading the page.
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/clusters/storm/groups/stock-reservations')).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
    .toBeGreaterThan(0);
  await page.goto('/c/storm/g/stock-reservations');
  await expect(page.getByTestId('activity-turns')).toContainText(/rééquilibrage|rebalance/i, { timeout: 30_000 });
  await expect(page.getByTestId('activity-turn').first()).toBeAttached();
});

// The margin before loss of the reservoir is drawn as a gauge (0.40, step 0b): the part of the retention left, the label under it.
test('the reservoir says the margin before loss the server gives', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const positions = (body.positions ?? []).map((p: object) => ({ ...p, retention_left_ms: 10 * 3_600_000 }));
    return route.fulfill({ response: res, json: { ...body, positions, summary: { ...body.summary, retention_left: { ms: 10 * 3_600_000, retention_ms: 40 * 3_600_000, topic: 'orders' } } } });
  });
  await page.goto(fil(ONE));
  await expect(page.getByTestId('activity-loss')).toContainText(/10\s?h/, { timeout: 30_000 });
});

// « Que faire ? » follows the tile Équilibre (0.40, step 0d): a group the server says is unbalanced gets a piece of advice toward the members, and none otherwise.
test('the server says unbalanced: « Que faire ? » advises the members, without raising the verdict', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const positions = (body.positions ?? []).map((p: object) => ({ ...p, behind: 0 }));
    return route.fulfill({ response: res, json: { ...body, positions, balance: { ...(body.balance ?? {}), state: 'unbalanced' } } });
  });
  await page.goto(fil(ONE));
  await expect(secondTodo(page)).toBeVisible();
  const advice = page.locator('[data-testid="group-advice-do-unbalanced"], [data-testid="group-advice-do-hotPartitions"]');
  await expect(advice).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-activity-top-verdict')).not.toHaveAttribute('data-niveau', 'bad');
  await advice.locator('xpath=..').getByRole('link').first().click();
  await expect(page).toHaveURL(/view=(members|topics)/);
});

test('a balanced group has no balance advice', async ({ page }) => {
  await page.goto(fil(ONE));
  await drawnActivity(page);
  await expect(secondTodo(page)).toBeVisible();
  await expect(page.locator('[data-testid="group-advice-do-unbalanced"], [data-testid="group-advice-do-hotPartitions"]')).toHaveCount(0);
});

test('the Flux lane says the rate produced now beside the ribbon, and the machines say their members', async ({ page }) => {
  await page.goto(fil(MANY));
  await drawnActivity(page);
  // The rate produced now is said beside the rate read, in the figure of the share.
  const share = page.getByTestId('group-top-share');
  await expect(share).toContainText(/msg\/s/);
  await expect(share).toContainText(/(sur|of)\s+\d/);
  const d = await detailOf(page, MANY);
  expect(machinesOf(d).length).toBeGreaterThan(0);
  const ofHost = (h: string) => (d.group?.members ?? []).filter((m) => bare(m.client_host) === h).length;
  await expect(page.getByTestId('activity-layer')).toHaveCount((d.group?.members ?? []).length);
  // A machine says how many members it holds in its sheet: the drawing of a large group on one machine names its members, not it.
  for (const h of machinesOf(d)) {
    await page.goto(fil(MANY, `&lu=${encodeURIComponent(`host:${h}`)}`));
    await drawnActivity(page);
    const sheet = secondSheet(page);
    await expect(sheet.locator('h4')).toContainText(h);
    await expect(sheet.locator('dt', { hasText: /^(Membres|Members)$/ }).locator('xpath=following-sibling::dd[1]')).toHaveText(String(ofHost(h)));
  }
});

test('the box produced now keeps above the band the split reserves', async ({ page }) => {
  await page.goto(fil(MANY));
  await drawnActivity(page);
  const flux = (await page.getByTestId('activity-flux').boundingBox())!;
  const members = (await page.getByTestId('activity-members').boundingBox())!;
  expect(flux.y + flux.height).toBeLessThanOrEqual(members.y + 0.5);
});

test('on a group read from several machines, no text of a band covers another', async ({ page }) => {
  test.setTimeout(120_000);
  // A consumer group whose members stand on two machines or more, on the new screen, found by the API.
  let found: { cluster: string; group: string } | undefined;
  for (const cluster of ['clients', 'gestes', 'streams', 'demo']) {
    const r = await page.request.get(`/api/v1/clusters/${cluster}/groups`);
    if (!r.ok()) continue;
    const names = ((await r.json()).items ?? []).map((g: { name?: string; group?: string }) => g.name ?? g.group).filter(Boolean) as string[];
    for (const group of names.slice(0, 40)) {
      const dr = await page.request.get(`/api/v1/clusters/${cluster}/groups/${encodeURIComponent(group)}`);
      if (!dr.ok()) continue;
      const d = await dr.json();
      const hosts = new Set((d.group?.members ?? []).map((m: { client_host?: string }) => m.client_host));
      if (hosts.size >= 2 && (d.group?.members ?? []).length <= 12 && (d.positions ?? []).length <= 48 && d.summary?.type !== 'share') { found = { cluster, group }; break; }
    }
    if (found) break;
  }
  expect(found, 'no e2e cluster has a group that reads from two machines or more').toBeDefined();
  await page.goto(fil(found!));
  await drawnActivity(page);
  await expect.poll(async () => picks(page, 'host').count()).toBeGreaterThanOrEqual(2);
  expect(await covered(page)).toEqual([]);
});

test('the box produced now follows the topic isolated', async ({ page }) => {
  const topics = await topicsOf(page, MANY);
  await page.goto(fil(MANY, `&lu=${encodeURIComponent(`topic:${topics[0]}`)}`));
  await drawnActivity(page);
  const sheet = secondSheet(page);
  await expect(sheet.locator('h4')).toContainText(topics[0]);
  await expect(sheet.locator('dt', { hasText: /^(Produit|Produced)$/ }).locator('xpath=following-sibling::dd[1]')).toContainText(/\d.*msg\/s/);
});

// The head of a pin takes the pointer (its bubble gives the cause), the line itself lets it through (0.40, correction of the cold review).
test('the line of a rebalance receives the hover and says its hour and who left or joined', async ({ page }) => {
  test.setTimeout(150_000);
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/clusters/storm/groups/stock-reservations')).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
    .toBeGreaterThanOrEqual(1);
  await page.goto('/c/storm/g/stock-reservations?fil=1');
  const turn = page.getByTestId('activity-turn').last();
  await expect(turn).toBeAttached({ timeout: 30_000 });
  await expect(async () => {
    const box = (await turn.boundingBox())!;
    await page.mouse.move(0, 0);
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await expect(page.getByRole('tooltip')).toContainText(/\d{2}:\d{2}.*\S+/s, { timeout: 2000 });
  }).toPass({ timeout: 20_000 });
});

// The filter of the topics is ignored outside the panes that show it, and takes effect again on return.
test('a filter typed on the topics that keeps none leaves the arrival whole', async ({ page }) => {
  test.setTimeout(120_000);
  const wide = '/c/wide/g/ingest';
  await expect.poll(async () => (await page.request.get(`/api/v1/clusters/wide/groups/ingest`)).status(), { timeout: 60_000 }).toBe(200);
  const band = page.getByTestId('group-activity-top');
  await page.goto(`${wide}?fil=1`);
  await expect(band).toBeVisible({ timeout: 60_000 });
  await drawnActivity(page);
  const whole = await band.innerText();
  // The same group, the filter typed on the topics (a client-side move, the typed text stays), then back to the arrival.
  await page.goto(`${wide}?view=topics`);
  // A large group proposes names as one types: Enter filters on the text itself.
  await page.getByTestId('group-filter-topic').fill('nothing-like-it-zzz');
  await page.getByTestId('group-filter-topic').press('Enter');
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBe('nothing-like-it-zzz');
  await expect(page.getByTestId('group-lag-nothing')).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('group-view-flow').click();
  // One filter for the tabs: the drawing says it keeps nothing, the answer and the figures stay those of the whole.
  await expect(page.getByTestId('group-activity-nothing')).toContainText('nothing-like-it-zzz', { timeout: 60_000 });
  // The group is live: what it has not read moves by a few messages between two readings, the rest is the same to the letter.
  const unread = (s: string) => Number((/([\d\s]+)\n\s*non lus/.exec(s)?.[1] ?? '').replace(/\s/g, ''));
  const rest = (s: string) => s.replace(/[\d\s]+(?=\n\s*non lus)/, '\nN').replace(/soit [\d,.]+/, 'soit N');
  expect(unread(whole)).toBeGreaterThan(0);
  await expect.poll(async () => rest(await band.innerText()), { timeout: 30_000 }).toBe(rest(whole));
  expect(Math.abs(unread(await band.innerText()) - unread(whole)) / unread(whole)).toBeLessThan(0.1);
  // Back on the topics, the filter is still there and acts again.
  await page.getByTestId('group-view-topics').click();
  await expect(page.getByTestId('group-lag-nothing')).toBeVisible();
});
