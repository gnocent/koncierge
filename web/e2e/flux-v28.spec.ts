import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { openMenu } from './frame-helpers';
import { expectSpark } from './communs-lag';
import { exitVia, open, panel, zoomOn } from './flow-panel';

// The columns of the flow v28 (lot 3): the middle stage chosen by Logique / Physique (the partitions of the topic zoomed, or
// the brokers), « Détail des consommateurs » for the members, the family zoomed before its topics, the partitions folded
// beyond 30, the fan of a share group. The titles of the columns of each level are in flux.spec.ts.
const node = (page: Page, id: string) => page.getByTestId(`flow-node-${id}`);
const ribbons = (page: Page, kind: string) => page.locator(`[data-testid="flow-link"][data-kind="${kind}"]`);
const json = async (page: Page, path: string) => (await page.request.get(`/api/v1/clusters/${path}`)).json();

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the family zoomed is a column of its own, before its topics, and the producers write to it', async ({ page }) => {
  await page.goto('/c/banc/flow?family=orders');
  await expect(node(page, 'f:orders')).toBeVisible();
  await expect(node(page, 'p:f:orders')).toBeVisible();
  expect(await ribbons(page, 'contains').count()).toBeGreaterThan(0);
  // One node of producers, whatever the topics of the family.
  await expect(page.locator('[data-testid^="flow-node-p:"]')).toHaveCount(1);
  const x = async (id: string) => (await node(page, id).locator('.bar').boundingBox())?.x ?? 0;
  const topic = page.locator('[data-testid^="flow-node-t:"]').first();
  const at = (await topic.getAttribute('data-testid'))!.replace('flow-node-', '');
  expect(await x('p:f:orders')).toBeLessThan(await x('f:orders'));
  expect(await x('f:orders')).toBeLessThan(await x(at));
  // The logical view has no middle stage above the topic: the groups read from the topics.
  await expect(page.locator('[data-testid^="flow-node-pa:"], [data-testid^="flow-node-b:"], [data-testid^="flow-node-r:"]')).toHaveCount(0);
  expect(await ribbons(page, 'read').evaluateAll((els) => els.every((e) => e.getAttribute('data-source')!.startsWith('t:')))).toBe(true);
});

test('the partitions of a topic zoomed stand in the middle; the physical view puts the brokers there', async ({ page }) => {
  await page.goto('/c/banc/flow?topic=orders');
  const parts = page.locator('[data-testid^="flow-node-pa:orders/"]');
  await expect.poll(() => parts.count()).toBeGreaterThan(1);
  expect(await ribbons(page, 'partition').count()).toBe(await parts.count());
  expect(await ribbons(page, 'read').evaluateAll((els) => els.every((e) => e.getAttribute('data-source')!.startsWith('pa:')))).toBe(true);
  await expect(node(page, 'pa:orders/0')).toContainText('P0');
  await page.getByTestId('flow-view-physical').click();
  await expect(page.locator('[data-testid^="flow-node-pa:"]')).toHaveCount(0);
  await expect(page.locator('[data-testid^="flow-node-b:"]').first()).toBeVisible();
  expect(await ribbons(page, 'leader').count()).toBeGreaterThan(0);
});

test('the detail of the consumers is a switch kept in the address, on by default on a group', async ({ page }) => {
  await page.goto('/c/banc/flow?topic=orders');
  const members = page.getByTestId('flow-members');
  await expect(members).toHaveAttribute('aria-checked', 'false');
  await expect(page.locator('[data-testid^="flow-node-m:"]')).toHaveCount(0);
  await members.click();
  await expect(page).toHaveURL(/members=1/);
  await expect(members).toHaveAttribute('aria-checked', 'true');
  await expect(page.locator('[data-testid^="flow-node-m:billing/"]')).toHaveCount(2);
  // The member column stands between the partitions and the groups, and the ribbons go through it.
  const x = async (id: string) => (await node(page, id).locator('.bar').boundingBox())?.x ?? 0;
  const member = (await page.locator('[data-testid^="flow-node-m:billing/"]').first().getAttribute('data-testid'))!.replace('flow-node-', '');
  expect(await x('pa:orders/0')).toBeLessThan(await x(member));
  expect(await x(member)).toBeLessThan(await x('g:billing'));
  expect(await ribbons(page, 'member').count()).toBeGreaterThan(0);
  // The choice stays in a zoom and in a reload.
  await page.reload();
  await expect(page.locator('[data-testid^="flow-node-m:billing/"]')).toHaveCount(2);
  await page.getByTestId('flow-members').click();
  await expect(page).not.toHaveURL(/members=/);
  await expect(page.locator('[data-testid^="flow-node-m:"]')).toHaveCount(0);

  // On a group it is on, and the address can turn it off.
  await page.goto('/c/banc/flow?group=billing');
  await expect(page.getByTestId('flow-members')).toHaveAttribute('aria-checked', 'true');
  await expect(page.locator('[data-testid^="flow-node-m:billing/"]')).toHaveCount(2);
  await page.getByTestId('flow-members').click();
  await expect(page).toHaveURL(/members=0/);
  await expect(page.locator('[data-testid^="flow-node-m:"]')).toHaveCount(0);
  await page.getByTestId('flow-members').click();
  await expect(page).not.toHaveURL(/members=/);
  await expect(page.locator('[data-testid^="flow-node-m:billing/"]')).toHaveCount(2);

  // A zoom keeps the choice.
  await page.goto('/c/banc/flow?members=1');
  await zoomOn(page, node(page, 'f:orders'));
  await expect(page).toHaveURL(/family=orders/);
  await expect(page).toHaveURL(/members=1/);
  await expect(page.getByTestId('flow-members')).toHaveAttribute('aria-checked', 'true');
});

test('beyond 30 partitions the busiest stay and the others are folded in one node', async ({ page }) => {
  const [big] = (await json(page, 'large/topics?sort=partitions&desc=true&limit=1')).items as { name: string; partitions: number }[];
  expect(big.partitions).toBeGreaterThan(30);
  await page.goto(`/c/large/flow?topic=${big.name}`);
  await expect(node(page, 'others:partitions')).toContainText('Autres partitions', { timeout: 10_000 });
  await expect(page.locator('[data-testid^="flow-node-pa:"]')).toHaveCount(30);
  // The ribbons of what is folded reach it, and the sums are kept: what the partitions give is what the topic produces.
  const f = await json(page, `large/flow?topic=${encodeURIComponent(big.name)}`);
  const given = (f.brokers as { rate: number }[]).reduce((n, p) => n + p.rate, 0);
  expect(Math.abs(given - f.topics[0].rate)).toBeLessThan(1e-6 * Math.max(1, given));
  expect(f.brokers).toHaveLength(31);
});

test('a share group fans out: each member reads a share of each partition it holds, the ribbons say they are estimated', async ({ page }) => {
  const group = 'notifications-mail-dispatch';
  const topic = 'notifications.mail.a-envoyer';
  const f = await json(page, `kafka4/flow?topic=${topic}&members=1`);
  const share = (f.groups as { id: string; share?: boolean }[]).find((g) => g.id === `g:${group}`);
  expect(share?.share).toBe(true);
  await page.goto(`/c/kafka4/flow?topic=${topic}&members=1`);
  await expect(node(page, `g:${group}`)).toBeVisible({ timeout: 10_000 });
  const members = page.locator(`[data-testid^="flow-node-m:${group}/"]`);
  await expect.poll(() => members.count()).toBeGreaterThan(1);
  // More ribbons from the partitions to the members than there are partitions: several members hold one.
  const fan = page.locator(`[data-testid="flow-link"][data-kind="read"][data-source^="pa:"][data-target^="m:${group}/"]`);
  const partitions = await page.locator('[data-testid^="flow-node-pa:"]').count();
  expect(await fan.count()).toBeGreaterThan(partitions);
  expect(await fan.evaluateAll((els) => els.every((e) => e.getAttribute('data-approx') === 'true'))).toBe(true);
  // And its words: a quarter of a partition for four members, with the sign of an estimate.
  await fan.first().dispatchEvent('pointermove', { clientX: 400, clientY: 400 });
  await expect(page.getByTestId('flow-tip')).toContainText('≈');
});

test('the columns name what they hold: the partitions counted when folded, the members of a share group', async ({ page }) => {
  const columns = page.getByTestId('flow-columns').locator('.col');
  const [big] = (await json(page, 'large/topics?sort=partitions&desc=true&limit=1')).items as { name: string; partitions: number }[];
  await page.goto(`/c/large/flow?topic=${big.name}`);
  await expect(columns.nth(2)).toHaveText(`Partitions (30 sur ${big.partitions}, les plus actives)`, { timeout: 10_000 });
  await page.goto('/c/kafka4/flow?topic=notifications.mail.a-envoyer&members=1');
  await expect(columns.nth(3)).toHaveText('Membres (share)', { timeout: 10_000 });
  // The note of the share group is under its node.
  await expect(page.getByTestId('flow-share-g:notifications-mail-dispatch')).toContainText('share');
  await page.goto('/c/banc/flow?topic=orders&members=1');
  await expect(columns.nth(3)).toHaveText('Membres');
  // Share groups and others together: the column is not said to be a share's.
  await page.goto('/c/kafka4/flow?level=topics&members=1');
  await expect(page.locator('[data-testid="flow-columns"] .col', { hasText: /^Membres/ })).toHaveText('Membres', { timeout: 10_000 });
});

test('the summary counts the stages the flow draws, and the bubble of the title holds what the flow says apart', async ({ page }) => {
  await page.goto('/c/banc/flow?topic=orders&members=1');
  const f = await json(page, 'banc/flow?topic=orders&members=1');
  const parts = f.topics[0].partitions;
  await expect(page.getByTestId('flow-summary')).toHaveText(`1 topic → ${parts} partitions → ${f.consumers_total} membres → ${f.groups_total} consumer groups`);
  await page.goto('/c/banc/flow');
  await expect(page.getByTestId('flow-summary')).toHaveText(/^\d+ topics? → \d+ consumer groups?$/);
  await page.goto('/c/banc/flow?view=physical');
  await expect(page.getByTestId('flow-summary')).toHaveText(/^\d+ topics? → \d+ brokers → \d+ consumer groups?$/);

  // The lines about the replication, the copy read and the producers are behind the (i): closed, then opened by the pointer or by the keyboard.
  const said = page.getByTestId('flow-said');
  await expect(said).toBeHidden();
  await expect(said.getByTestId('flow-replication')).toContainText('Réplication');
  await page.getByTestId('flow-said-info').hover();
  await expect(said).toBeVisible();
  await expect(said.getByTestId('flow-deduced')).toBeVisible();
  await page.mouse.move(5, 5);
  await expect(said).toBeHidden();
  await page.getByTestId('flow-said-info').focus();
  await expect(said).toBeVisible();
});

test('nothing overflows at 1280 px, the bubble open included', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const [big] = (await json(page, 'large/topics?sort=partitions&desc=true&limit=1')).items as { name: string }[];
  for (const url of ['/c/banc/flow?topic=orders&members=1', `/c/large/flow?topic=${big.name}&members=1`, '/c/kafka4/flow?topic=notifications.mail.a-envoyer&members=1', '/c/demo/flow?view=physical']) {
    await page.goto(url);
    await expect(page.locator('[data-testid="flow-link"]').first()).toBeVisible({ timeout: 15_000 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), url).toBe(true);
    await page.getByTestId('flow-said-info').hover();
    const box = (await page.getByTestId('flow-said').boundingBox())!;
    expect(box.x, url).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width, url).toBeLessThanOrEqual(1280);
    // The chart stays in the panel: no label goes out of it on either side.
    const panel = (await page.getByTestId('flow').boundingBox())!;
    const outside = await page.locator('[data-testid^="flow-node-"] .label').evaluateAll(
      (els, p) => els.filter((e) => e.getBoundingClientRect().right > p.x + p.width + 1 || e.getBoundingClientRect().left < p.x - 1).length,
      panel,
    );
    expect(outside, url).toBe(0);
  }
});

// The lag in time of a group node (step 4): the lag over the reference read rate, which is the usual of the group when the server
// serves one, the mean read rate of the period otherwise (the mean of the cells of its curve of the read rate, so it follows the period
// of the band); the bubble says which, and keeps the oldest message not read apart.
test('the lag in time of a group node is its lag over the reference read rate, and says which', async ({ page }) => {
  test.setTimeout(240_000);
  type Cells = { cells?: (number | null)[] };
  type Node = { id: string; lag?: number; rate: number; behind?: { lo: number; hi?: number; open?: boolean } };
  type Flow = { groups: Node[] | null; usual?: Record<string, unknown>; read_series?: Record<string, Cells> };
  const COLS: Record<string, [number, number]> = { '1h': [12, 3600_000], '24h': [96, 24 * 3600_000] };
  const bodyOf = async (win: string): Promise<Flow> => {
    const [cols, span] = COLS[win];
    const to = Date.now();
    return (await page.request.get(`/api/v1/clusters/kafka4-replay/flow?level=topics&series=1&cols=${cols}&from=${to - span}&to=${to}`)).json();
  };
  let day: Flow = { groups: [] };
  let hour: Flow = { groups: [] };
  // The node must have cells on both windows read (24 h and 1 h): the mean of the hour divides by the cells of its curve, and a node with
  // none there (no read in the last hour) has no mean to compare with: that was a limit of this test (a division by zero, NaN), not of the flow.
  const cellsOf = (f: Flow, id: string) => (f.read_series?.[id]?.cells ?? []).filter((c) => c !== null);
  const usable = (n: Node) => n.behind && (n.lag ?? 0) > 0 && n.rate > 0 && cellsOf(day, n.id).length > 0 && cellsOf(hour, n.id).length > 0;
  await expect
    .poll(
      async () => {
        day = await bodyOf('24h');
        hour = await bodyOf('1h');
        return (day.groups ?? []).filter(usable).length;
      },
      { timeout: 120_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  const node = day.groups!.find(usable)!;
  const meanOf = (f: Flow) => {
    const v = cellsOf(f, node.id) as number[];
    return v.reduce((a, b) => a + b, 0) / v.length;
  };
  const words = (secs: number) => {
    const s = Math.round(Math.max(1, secs));
    if (s < 60) return `${s} s`;
    if (s < 3600) return `${Math.floor(s / 60)} min`;
    const h = Math.floor(s / 3600);
    return h < 24 ? `${h} h ${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}` : `${Math.floor(h / 24)} j ${h % 24} h`;
  };
  const value = page.getByTestId(`flow-lag-value-${node.id}`);
  // The responses are frozen (one by period of the band), so that the figure on screen is the calculation made on them, to the word.
  const frozen = async (bodies: Record<number, Flow>, usual?: unknown) => {
    await page.unroute(/\/api\/v1\/clusters\/kafka4-replay\/flow\?level=topics/);
    await page.route(/\/api\/v1\/clusters\/kafka4-replay\/flow\?level=topics/, async (route) => {
      const r = await route.fetch();
      const cols = Number(new URL(route.request().url()).searchParams.get('cols'));
      const body = { ...(await r.json()), ...(bodies[cols] ?? {}) } as Flow;
      body.usual = usual === undefined ? undefined : { [node.id]: usual };
      await route.fulfill({ response: r, json: body });
    });
  };
  const frozenBodies = { 12: { groups: hour.groups, read_series: hour.read_series }, 96: { groups: day.groups, read_series: day.read_series } } as Record<number, Flow>;
  const lagOf = (f: Flow) => f.groups!.find((n) => n.id === node.id)!.lag!;

  await frozen(frozenBodies);
  await page.goto('/c/kafka4-replay/flow?level=topics&lag=time&win=24h');
  await expect(value).toHaveText(`≈ ${words(lagOf(day) / meanOf(day))}`);
  await value.hover();
  await expect(page.locator('.tip-bubble:visible')).toContainText('débit lu moyen de la période');
  await expect(page.locator('.tip-bubble:visible')).toContainText('Retard ÷ débit lu de référence');
  // The mean is that of the period of the band: another window, another reference rate, another figure.
  await page.goto('/c/kafka4-replay/flow?level=topics&lag=time&win=1h');
  await expect(value).toHaveText(`≈ ${words(lagOf(hour) / meanOf(hour))}`);
  expect(Math.abs(meanOf(hour) - meanOf(day)), 'the mean read rate of the two periods is not the same').toBeGreaterThan(1e-9);

  // With a usual served, the lag is divided by it, whatever the period, and by the part of it that this node reads: the usual is that of the
  // whole group, here twice what the node reads now, so the node takes half of it.
  await frozen(frozenBodies, { read: { value: node.rate * 4, now: node.rate * 2, days: 7 } });
  await page.goto('/c/kafka4-replay/flow?level=topics&lag=time&win=24h');
  await expect(value).toHaveText(`≈ ${words(lagOf(day) / (node.rate * 4 * 0.5))}`);
  await value.hover();
  await expect(page.locator('.tip-bubble:visible')).toContainText('habituel du consumer group');
  // The oldest message not read stays a quantity of its own, in the card of the node.
  await page.mouse.move(2, 2);
  await page.getByTestId(`flow-node-${node.id}`).locator('.name').hover();
  await expect(page.getByTestId('flow-node-tip')).toContainText('Âge du plus ancien non lu');

  // A curve of the busiest series only says nothing of the mean read rate: no reference, and the bubble says why.
  const partial = { 12: { groups: hour.groups, read_series: { ...hour.read_series, [node.id]: { ...hour.read_series![node.id], partial: { n: 200, of: 1000 } } } } } as Record<number, Flow>;
  await frozen(partial);
  await page.goto('/c/kafka4-replay/flow?level=topics&lag=time&win=1h');
  await expect(value).toHaveText('—');
  await value.hover();
  await expect(page.locator('.tip-bubble:visible')).toContainText('plus actifs');
  // The block says what the figure is.
  await expect(page.getByTestId('flow-lag-unit-time')).toContainText('retard ÷ débit lu de référence');
});

// The selection and the panel (step 6): a click on a node opens its panel and never leaves the flow; « Zoomer ici » zooms, the
// ways out lead to the tab where the same object is seen.
test.describe('the panel of a node', () => {
  const path = (page: Page) => new URL(page.url()).pathname + new URL(page.url()).search;

  test('a click on a node selects it and leaves the flow where it is; the void and Escape close the panel', async ({ page }) => {
    await page.goto('/c/banc/flow');
    const here = path(page);
    for (const id of ['f:orders', 'gf:billing', 'p:f:orders']) {
      await open(page, node(page, id));
      expect(path(page), id).toBe(here);
      await expect(panel(page)).toHaveAttribute('data-node', id);
      await expect(node(page, id)).toHaveClass(/sel/);
      // The node keeps its ribbons lit, the others are sent back.
      await expect(page.locator('[data-testid="flow-link"].lit').first()).toBeAttached();
    }
    await expect(page.locator('[data-testid^="flow-node-"].faded').first()).toBeAttached();
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
    await expect(page.locator('[data-testid^="flow-node-"].sel')).toHaveCount(0);
    await open(page, node(page, 'f:orders'));
    await page.mouse.click(5, 5);
    await expect(panel(page)).toHaveCount(0);
    // The button of the panel closes it too, and a second click on the node.
    await open(page, node(page, 'f:orders'));
    await page.getByTestId('flow-panel-close').click();
    await expect(panel(page)).toHaveCount(0);
    await open(page, node(page, 'f:orders'));
    await node(page, 'f:orders').locator('.name').click();
    await expect(panel(page)).toHaveCount(0);
    expect(path(page)).toBe(here);
    // A ribbon selects the node it ends at.
    await page.locator('[data-testid="flow-link"][data-kind="read"]').first().dispatchEvent('click');
    await expect(panel(page)).toBeVisible();
    expect(path(page)).toBe(here);
  });

  test('the panel says the name, three figures and, for a node that zooms, « Zoomer ici »', async ({ page }) => {
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, 'g:billing'));
    await expect(page.getByTestId('flow-panel-title')).toHaveText('billing');
    for (const k of ['lag', 'read', 'members']) await expect(page.getByTestId(`flow-panel-${k}`)).toBeVisible();
    await expect(page.getByTestId('flow-panel-zoom')).toContainText('Zoomer ici');
    // A topic gives its figures too; a node that is the zoom already has no zoom.
    await open(page, node(page, 't:orders'));
    for (const k of ['produced', 'volume', 'readers']) await expect(page.getByTestId(`flow-panel-${k}`)).toBeVisible();
    await page.goto('/c/banc/flow?topic=orders');
    await open(page, node(page, 't:orders'));
    await expect(page.getByTestId('flow-panel-zoom')).toHaveCount(0);
    // Nor a partition, a broker, a member.
    await open(page, node(page, 'pa:orders/0'));
    await expect(page.getByTestId('flow-panel-zoom')).toHaveCount(0);
    await expect(page.getByTestId('flow-panel-title')).toHaveText('P0');
  });

  test('« Zoomer ici » zooms, and the zoom starts without a panel', async ({ page }) => {
    await page.goto('/c/banc/flow?view=physical');
    await zoomOn(page, node(page, 'f:orders'));
    await expect(page).toHaveURL(/family=orders/);
    await expect(page).toHaveURL(/view=physical/);
    await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'family');
    await expect(panel(page)).toHaveCount(0);
    await zoomOn(page, node(page, 't:orders'));
    await expect(page.getByTestId('flow')).toHaveAttribute('data-level', 'topic');
    // The producers zoom to what they write to.
    await page.goto('/c/banc/flow');
    await open(page, node(page, 'p:f:orders'));
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-zoom').click();
    await expect(page).toHaveURL(/family=orders/);
  });

  test('each way out leads to the same object, with the pictogram of its tab, in the group « Ouvrir » and without ↗', async ({ page }) => {
    const picto = (key: string) => page.getByTestId(`flow-panel-exit-${key}`).getByTestId('flow-panel-picto');
    // A partition: its history, and the messages around it.
    await page.goto('/c/banc/flow?topic=orders');
    await open(page, node(page, 'pa:orders/3'));
    await expect(page.locator('[data-menu="open"]').getByTestId('flow-panel-exit-partition')).toHaveCount(1);
    await expect(page.getByTestId('flow-panel-exit-partition')).not.toContainText('↗');
    await expect(picto('around')).toHaveAttribute('data-icon', 'messages');
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-around').click();
    await expect(page).toHaveURL(/\/c\/banc\/messages\?.*topic=orders/);
    await expect(page).toHaveURL(/partition=3/);
    await page.goBack();
    await open(page, node(page, 'pa:orders/3'));
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-partition').click();
    await expect(page).toHaveURL(/\/c\/banc\/t\/orders\?.*tab=activity&view=curves/);
    await expect(page).toHaveURL(/partition=3/);

    // A broker: the overview.
    await page.goto('/c/banc/flow?topic=orders&view=physical');
    const broker = page.locator('[data-testid^="flow-node-b:"]').first();
    const id = (await broker.getAttribute('data-testid'))!.replace('flow-node-b:', '');
    await open(page, broker);
    await expect(picto('overview')).toHaveAttribute('data-icon', 'overview');
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-overview').click();
    await expect(page).toHaveURL(new RegExp(`/c/banc/b/${id}`));

    // A group: its page, as the consumers; a topic: its page, the messages, its consumers.
    await page.goto('/c/banc/flow?topic=orders');
    await open(page, node(page, 'g:billing'));
    await expect(picto('groups')).toHaveAttribute('data-icon', 'people');
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-groups').click();
    await expect(page).toHaveURL(/\/c\/banc\/g\/billing/);
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, 't:orders'));
    await expect(picto('topics')).toHaveAttribute('data-icon', 'cylinder');
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-messages').click();
    await expect(page).toHaveURL(/\/c\/banc\/messages\?.*topic=orders/);
    await page.goBack();
    await open(page, node(page, 't:orders'));
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-topics').click();
    await expect(page).toHaveURL(/\/c\/banc\/t\/orders/);

    // A member: its group's page.
    await page.goto('/c/banc/flow?topic=orders&members=1');
    await open(page, page.locator('[data-testid^="flow-node-m:billing/"]').first());
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-groups').click();
    await expect(page).toHaveURL(/\/c\/banc\/g\/billing/);

    // A family: Familles, Topics (its topics), Consommateurs.
    await page.goto('/c/banc/flow');
    await open(page, node(page, 'f:orders'));
    await expect(picto('families')).toHaveAttribute('data-icon', 'folder');
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-topics').click();
    await expect(page).toHaveURL(/\/org\?.*tab=topics/);
    await expect(page).toHaveURL(/family=orders/);

    // What is folded leads to its list.
    await page.goto('/c/large/flow');
    await exitVia(page, node(page, 'others:topics'), 'topics');
    await expect(page).toHaveURL(/\/org\?tab=topics/);
  });

  test('the ways out of a family, a broker and a rack are named for what they open, and the counter of the pairs in trouble leads to its tab', async ({ page }) => {
    // A family of topics: Familles and Topics, no list of consumers (a family of topics has none).
    await page.goto('/c/banc/flow');
    await open(page, node(page, 'f:orders'));
    await openMenu(page.getByTestId('flow-panel'));
    await expect(page.getByTestId('flow-panel-exit-families')).toBeVisible();
    await expect(page.getByTestId('flow-panel-exit-groups')).toHaveCount(0);
    await page.keyboard.press('Escape');
    // A rack and a broker: « Ouvrir le rack ↗ », « Ouvrir le broker ↗ ».
    await page.goto('/c/banc/flow?view=physical');
    await open(page, page.locator('[data-testid^="flow-node-r:"]').first());
    await expect(page.getByTestId('flow-panel-exit-overview')).toContainText('Ouvrir le rack');
    await expect(page.locator('[data-menu="open"]').getByTestId('flow-panel-exit-overview')).toHaveCount(1);
    await expect(page.getByTestId('flow-panel-exit-overview')).not.toContainText('↗');
    await page.goto('/c/banc/flow?topic=orders&view=physical');
    await open(page, page.locator('[data-testid^="flow-node-b:"]').first());
    await expect(page.getByTestId('flow-panel-exit-overview')).toContainText('Ouvrir le broker');
    // The counter of the pairs in trouble of a node is a link: the pictogram of its tab, and the arrow.
    await page.goto('/c/large/flow');
    const counter = page.locator('[data-testid^="flow-trouble-"]').first();
    await expect(counter).toBeVisible({ timeout: 15_000 });
    await expect(counter.getByTestId('flow-picto-trouble')).toBeAttached();
    await expect(counter).toContainText('↗');
  });

  test('back up the path, the detail of the consumers and the unit of the lag stay', async ({ page }) => {
    await page.goto('/c/banc/flow?topic=orders&members=1&lag=vol');
    const crumbs = page.locator('nav.crumbs');
    await crumbs.getByRole('link', { name: 'Zoom arrière : Flux', exact: true }).click();
    await expect(page).not.toHaveURL(/[?&]topic=/);
    const kept = new URL(page.url()).searchParams;
    expect([kept.get('members'), kept.get('lag')]).toEqual(['1', 'vol']);
  });
});

// The curves of the nodes (step 5): on the period of the band, in the columns of its table, each node its own.
test.describe('the curves of the nodes', () => {
  const CLICKSTREAM = '/c/kafka4-replay/flow?topic=clickstream';
  // kafka4-replay replays its 72 hours in the first seconds of the server: the curves are whole when the series has them all.
  async function replayed(page: Page) {
    await expect
      .poll(
        async () => {
          const to = Date.now();
          const f = await json(page, `kafka4-replay/flow?level=topics&series=1&cols=72&from=${to - 6 * 3600_000}&to=${to}`);
          return (f.lag_series?.['g:clickstream-agg']?.cells ?? []).filter((v: number | null) => v !== null).length;
        },
        { timeout: 200_000, intervals: [1000] },
      )
      .toBeGreaterThanOrEqual(70);
  }
  const spark = (page: Page, id: string) => page.getByTestId(id);
  // The curve of a node: on the node when it is tall enough (A7), in its card at the hover when it is not (the one of the rate written or read, found by its label).
  const curveOf = async (page: Page, id: string, key: 'produced' | 'read' = 'produced') => {
    const own = page.getByTestId(`flow-curve-${key}-${id}`);
    if ((await own.count()) > 0) return own;
    await page.getByTestId(`flow-node-${id}`).locator('.name').first().hover();
    const label = key === 'produced' ? /Débit écrit|Rate written/ : /Débit lu|Rate read/;
    const card = page.getByTestId('flow-node-tip').getByTestId('flow-node-tip-curve').filter({ hasText: label }).getByTestId('flow-node-tip-spark');
    await expect(card).toBeVisible();
    return card;
  };
  // On a node the curve says its range in its bubble (hover); in the card, which takes no pointer, its label says the same: same proof, no hover.
  const expectCurve = async (curve: Locator, points: number) => {
    if ((await curve.getAttribute('data-testid')) !== 'flow-node-tip-spark') return expectSpark(curve, points);
    await expect(curve).toHaveAttribute('data-points', String(points));
    await expect(curve).not.toHaveAttribute('data-na', /.*/);
    await expect(curve.locator('path.ln, circle.dot').first()).toBeAttached();
    await expect(curve).toHaveAttribute('aria-label', /Plus haut point/);
  };

  test('each node draws what it produces or reads, with as many points as the period has columns (1 h, then 24 h)', async ({ page }) => {
    test.setTimeout(180_000);
    await replayed(page);
    for (const [win, cols] of [
      ['1h', 12],
      ['24h', 96],
    ] as const) {
      await page.goto(`${CLICKSTREAM}&win=${win}`);
      // A topic what it produces, a group what it reads and its lag.
      await expectSpark(spark(page, 'flow-curve-produced-t:clickstream'), cols);
      await expectSpark(spark(page, 'flow-curve-read-g:clickstream-agg'), cols);
      await expectSpark(spark(page, 'flow-lag-curve-g:clickstream-agg'), cols);
      // A partition, in the logical view.
      await expectCurve(await curveOf(page, 'pa:clickstream/0'), cols);
    }
    // A broker takes in and gives, in the physical view; the members of the groups read and lag.
    await page.goto(`${CLICKSTREAM}&view=physical&members=1&win=1h`);
    const broker = page.locator('[data-testid^="flow-node-b:"]').first();
    const id = (await broker.getAttribute('data-testid'))!.replace('flow-node-', '');
    await expectCurve(await curveOf(page, id, 'produced'), 12);
    await expectCurve(await curveOf(page, id, 'read'), 12);
    const member = page.locator('[data-testid^="flow-node-m:"]').first();
    const mid = (await member.getAttribute('data-testid'))!.replace('flow-node-', '');
    await expectCurve(await curveOf(page, mid, 'read'), 12);
    // A family, at the level of the cluster.
    await page.goto('/c/kafka4-replay/flow?win=1h');
    const family = page.locator('[data-testid^="flow-node-f:"]').first();
    const fid = (await family.getAttribute('data-testid'))!.replace('flow-node-', '');
    await expectCurve(await curveOf(page, fid, 'produced'), 12);
  });

  test('the series of a partition are kept 72 hours: at 7 days its curve is hatched and says why', async ({ page }) => {
    await page.goto(`${CLICKSTREAM}&win=7d`);
    const part = await curveOf(page, 'pa:clickstream/0');
    await expect(part).toHaveAttribute('data-na', '');
    // On the node the bubble of the curve says why; in the card, the curve carries the words (its label) and the card shows it hatched.
    if ((await page.getByTestId('flow-curve-produced-pa:clickstream/0').count()) > 0) {
      await part.hover();
      await expect(page.locator('#tip-bubble')).toContainText('72 heures');
    } else await expect(part).toHaveAttribute('aria-label', /72 heures/);
    // The topic keeps its curve over the week, as far back as the history goes: 72 hours of kafka4-replay, 36 columns
    // of 2 hours, 37 where the two ends of the columns, which follow the clock, cut one at each side.
    const topic = spark(page, 'flow-curve-produced-t:clickstream');
    await expect(topic).toHaveAttribute('data-points', /^3[67]$/);
    await expectSpark(topic, Number(await topic.getAttribute('data-points')));
  });

  test('the panel of a node draws its curves at 200 × 40, two for a group', async ({ page }) => {
    await page.goto(`${CLICKSTREAM}&win=1h`);
    await open(page, page.getByTestId('flow-node-g:clickstream-agg'));
    for (const k of ['lag', 'read']) {
      const c = page.getByTestId(`flow-panel-spark-${k}`);
      await expect(c).toBeVisible();
      expect((await c.boundingBox())!.width).toBeGreaterThanOrEqual(199);
      expect((await c.boundingBox())!.height).toBeGreaterThanOrEqual(39);
    }
    await expect(page.getByTestId('flow-panel-curve-lag')).toContainText('Retard');
    await page.keyboard.press('Escape');
    await open(page, page.getByTestId('flow-node-t:clickstream'));
    await expect(page.getByTestId('flow-panel-spark-produced')).toBeVisible();
    await expect(page.getByTestId('flow-panel-spark-lag')).toHaveCount(0);
  });
});
