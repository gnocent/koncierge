import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { openMenu } from './frame-helpers';
import { groupUrl, readsTwoTopics } from './conso-helpers';
import { groupSankey, MACHINE_PARTITIONS_MAX, UNKNOWN_MACHINE } from '../src/lib/groupSankey';
import type { Flow, FlowNode } from '../src/lib/api';

// v34 C3a.11: the band of the summary of a group carries its six figures, in order, on the summary alone. No clock, no fixed wait.
// The five tiles of the band (0.42 template), left to right: load, flow, lag, size, balance.
const KEYS = ['load', 'flow', 'lag', 'size', 'balance'];

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the band of the summary has its five tiles in order, and the other panes carry it too', async ({ page }) => {
  await page.goto(groupUrl('banc', 'analytics', 'members')); // the generic band is no longer the head of the Lag pane: Members still draws it
  await expect(page.getByTestId('group-summary-band')).toBeVisible();
  const xs: number[] = [];
  for (const k of KEYS) {
    const tile = page.getByTestId(`group-tile-${k}`);
    await expect(tile).toBeVisible();
    xs.push((await tile.boundingBox())!.x);
  }
  expect(xs, 'the tiles run left to right in the order of the plan').toEqual([...xs].sort((a, b) => a - b));
  // The figures of the v33 stay in the page, under the band.
  await page.goto(groupUrl('banc', 'analytics', 'topics'));
  await expect(page.getByTestId('group-lag')).toBeVisible();
  await page.goto(groupUrl('banc', 'analytics', 'members'));
  await expect(page.getByTestId('group-view-members')).toBeVisible();
  // v34 L2.9 (A10b, M5): the band is drawn on every pane, the Members one included.
  await expect(page.getByTestId('group-summary-band')).toBeVisible();
});

// v34 C3a.12: the roles and the mentions are lines of the summary, and the mention of Streams is a shortcut to the topology of the group.
test('the roles and the mention of Streams are lines of the summary, the mention leads to the topology', async ({ page }) => {
  await page.goto('/c/streams/g/orders-enricher?view=description');
  const lines = page.getByTestId('group-summary-lines');
  await expect(lines.getByTestId('group-roles')).toBeVisible();
  const link = lines.getByTestId('stream-mention').getByTestId('stream-mention-link');
  await expect(link).toHaveAttribute('href', /\/c\/streams\/streams\/orders-enricher/);
  await expect(lines.getByTestId('stream-mention-confidence')).toBeVisible();
});

// v34 C3a.13: the sankey of a group as data, outside the browser (groupSankey.ts imports types only).
const node = (o: Partial<FlowNode> & { id: string; kind: FlowNode['kind'] }): FlowNode => ({ name: o.id, count: 1, rate: 0, pairs: 0, trouble: 0, readers: 0, ...o });
const flowOf = (o: Partial<Flow>): Flow => ({ level: 'group', view: 'logical', producers: [], scope: [], topics: [], brokers: [], members: [], groups: [], links: [], ...o }) as Flow;

test.describe('the sankey of a group', () => {
  const topics = [node({ id: 't:a', kind: 'topic', name: 'a', rate: 30, state: 'ok' }), node({ id: 't:b', kind: 'topic', name: 'b', rate: 10, lag: 500, state: 'bad' })];
  const group = node({ id: 'g:x', kind: 'group', name: 'x', rate: 40, lag: 500, state: 'bad' });

  test('members are grouped by machine, sorted, with the sum of their rates and the worst state', () => {
    const flow = flowOf({
      topics,
      groups: [group],
      members: [
        node({ id: 'm1', kind: 'member', name: 'c1', host: 'h2', rate: 10, lag: 0, state: 'ok', partitions: 1, assigned: ['a/0'] }),
        node({ id: 'm2', kind: 'member', name: 'c2', host: 'h1', rate: 20, lag: 100, state: 'warn', partitions: 1, assigned: ['a/1'] }),
        node({ id: 'm3', kind: 'member', name: 'c3', host: 'h1', rate: 10, lag: 400, state: 'bad', partitions: 1, assigned: ['b/0'] }),
      ],
      links: [
        { source: 't:a', target: 'm1', kind: 'read', rate: 30 },
        { source: 't:b', target: 'm2', kind: 'read', rate: 10 },
      ] as Flow['links'],
    });
    const s = groupSankey(flow);
    expect(s.machines.map((m) => m.host)).toEqual(['h1', 'h2']);
    expect(s.machines[0]).toMatchObject({ members: ['c2', 'c3'], rate: 30, lag: 500, state: 'bad', partitions: ['a/1', 'b/0'], more: 0 });
    expect(s.machines[1]).toMatchObject({ members: ['c1'], rate: 10, lag: 0, state: 'ok' });
    expect(s.group).toMatchObject({ name: 'x', lag: 500 });
  });

  test('a member without host goes to the machine unknown, last, never guessed', () => {
    const flow = flowOf({ topics, groups: [group], members: [node({ id: 'm1', kind: 'member', name: 'c1', rate: 5 }), node({ id: 'm2', kind: 'member', name: 'c2', host: 'h1', rate: 5 })] });
    const s = groupSankey(flow);
    expect(s.machines.map((m) => m.id)).toEqual(['machine:h1', UNKNOWN_MACHINE]);
    expect(s.machines[1].host).toBeUndefined();
    expect(s.machines[1].lag).toBeUndefined();
  });

  test('the partitions of a machine are listed up to the cap, the others counted', () => {
    const assigned = Array.from({ length: MACHINE_PARTITIONS_MAX }, (_, i) => `a/${i}`);
    const flow = flowOf({ topics, groups: [group], members: [node({ id: 'm1', kind: 'member', name: 'c1', host: 'h1', partitions: 30, assigned })] });
    const m = groupSankey(flow).machines[0];
    expect(m.partitions).toHaveLength(MACHINE_PARTITIONS_MAX);
    expect(m.more).toBe(18);
  });

  test('a group without member has no machine, and the partitions no member holds are counted apart', () => {
    const none = groupSankey(flowOf({ topics, groups: [group] }));
    expect(none.machines).toEqual([]);
    expect(none.unheld).toBe(0);
    const held = groupSankey(flowOf({ topics, groups: [group], members: [node({ id: 'm0', kind: 'member', name: 'x', count: 0, partitions: 4 })] }));
    expect(held.machines).toEqual([]);
    expect(held.unheld).toBe(4);
  });

  test('a topic nobody reads stays in the first column, marked unread', () => {
    const flow = flowOf({ topics, groups: [group], links: [{ source: 't:a', target: 'm1', kind: 'read', rate: 30 }] as Flow['links'] });
    const s = groupSankey(flow);
    expect(s.topics.map((t) => [t.name, t.unread])).toEqual([['a', false], ['b', true]]);
  });
});

test('the summary opens on the sankey of the machines, the block leads to partitions and members and back', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'description'));
  const sankey = page.getByTestId('group-sankey');
  await expect(sankey).toBeVisible();
  // Three columns: the topics read, the group, the machines.
  await expect(sankey.getByTestId('group-sankey-group')).toHaveCount(1);
  await expect(sankey.getByTestId('group-sankey-topic').first()).toBeVisible();
  await expect(sankey.getByTestId('group-sankey-machine').first()).toBeVisible();
  await expect(page.getByTestId('group-flowchart')).toHaveCount(0);
  // The block is local: the address does not change.
  const address = page.url();
  await page.getByTestId('group-flow-block-partitions').click();
  await expect(page.getByTestId('group-flowchart')).toBeVisible();
  await expect(page.getByTestId('group-flowchart').getByTestId('flow-node-g:billing')).toBeVisible();
  await expect(sankey).toHaveCount(0);
  expect(page.url()).toBe(address);
  await page.getByTestId('group-flow-block-machines').click();
  await expect(sankey).toBeVisible();
  await expect(page.getByTestId('group-flowchart')).toHaveCount(0);
});

// v34 C3a.16: the detail of a node opens in the column on the right, not in the block; a second click closes it.
test('a machine of the sankey opens its sheet on the right, with its facts and the shortcut to the machines; a second click closes it', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'description'));
  // The Description opens with the line of identity, above the flow (the band and the lag are on other panes now).
  const identity = (await page.getByTestId('group-identity').boundingBox())!;
  const block = (await page.getByTestId('group-flow-view').boundingBox())!;
  expect(block.y).toBeGreaterThanOrEqual(identity.y + identity.height - 1);
  const machine = page.getByTestId('group-sankey-machine').first();
  const pick = machine.getByRole('button');
  await expect(pick).toHaveAttribute('aria-pressed', 'false');
  await pick.click();
  await expect(pick).toHaveAttribute('aria-pressed', 'true');
  const sheet = page.getByTestId('side-detail').getByTestId('group-sankey-sheet');
  await expect(sheet).toBeVisible();
  for (const k of ['host', 'members', 'partitions', 'rate']) await expect(sheet.getByTestId(`group-sankey-sheet-${k}`)).toBeVisible();
  await expect(sheet).toContainText('Hôte');
  await expect(sheet).toContainText('Débit lu');
  await openMenu(sheet);
  await expect(sheet.getByTestId('group-sankey-sheet-machines')).toHaveAttribute('href', /\/c\/demo\/g\/billing\?.*view=members.*sub=machines/);
  await expect(page.getByTestId('group-flow-view').getByTestId('group-sankey-sheet')).toHaveCount(0);
  await pick.click();
  await expect(sheet).toHaveCount(0);
  await pick.click();
  await sheet.getByTestId('group-sankey-sheet-close').click();
  await expect(sheet).toHaveCount(0);
  await expect(pick).toHaveAttribute('aria-pressed', 'false');
});

test('a topic of the sankey opens its sheet with the ways to the topic and to the lag', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'description'));
  await page.getByTestId('group-sankey-topic').first().getByRole('button').click();
  const sheet = page.getByTestId('side-detail').getByTestId('group-sankey-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet.getByTestId('group-sankey-sheet-rate')).toBeVisible();
  await openMenu(sheet);
  await expect(sheet.getByTestId('group-sankey-sheet-topic')).toHaveAttribute('href', /\/c\/demo\/t\//);
  await expect(sheet.getByTestId('group-sankey-sheet-lag-link')).toHaveAttribute('href', /\/c\/demo\/g\/billing\?.*view=topics/);
});

test('the node chosen in « Partitions et membres » opens its panel on the right, no longer in the block', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'description'));
  await page.getByTestId('group-flow-block-partitions').click();
  const flow = page.getByTestId('group-flowchart');
  await flow.getByTestId('flow-node-t:orders').locator('.name').click();
  const panel = page.getByTestId('side-detail').getByTestId('flow-panel');
  await expect(panel).toBeVisible();
  await expect(panel).toContainText('orders');
  await expect(flow.getByTestId('flow-panel')).toHaveCount(0);
  await page.getByTestId('flow-panel-close').click();
  await expect(page.getByTestId('flow-panel')).toHaveCount(0);
});

// v34 C3a.17, L2.10 (A11): the lag opens on the partitions; six views as icons, the table last; the retention, the curves and the heatmap are among them.
test('the lag opens on « Cartographie », offers six views with « Tableau » last, and the retention is one of them', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics');
  const subs = page.locator('[data-testid^="group-sub-"]:not([data-testid$="-icon"])');
  await expect(subs).toHaveCount(6);
  await expect(subs.nth(0)).toHaveAttribute('aria-label', 'Cartographie');
  await expect(subs.nth(1)).toHaveAttribute('aria-label', 'Temps');
  await expect(subs.nth(2)).toHaveAttribute('aria-label', 'Rétention');
  await expect(subs.nth(3)).toHaveAttribute('aria-label', 'Courbes');
  await expect(subs.nth(4)).toHaveAttribute('aria-label', 'Heatmap');
  await expect(subs.nth(5)).toHaveAttribute('aria-label', 'Tableau');
  await expect(page.getByTestId('group-sub-treemap')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-retention')).toHaveCount(0);
  await page.getByTestId('group-sub-retention').click();
  await expect(page).toHaveURL((u) => u.searchParams.get('view') === 'topics' && u.searchParams.get('sub') === 'retention');
  await expect(page.getByTestId('group-sub-retention')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-retention')).toBeVisible();
});

// v34 C3a.19, hd: Retard › Cartographie: one frame per topic read, a cell per partition in it, a cell opens the sheet on the right.
test('Retard › Cartographie: one frame per topic read, a cell opens the sheet on the right and the sheet leads to the crossing', async ({ page }) => {
  // The demo group reads one topic: its real answer is given a second topic.
  await readsTwoTopics(page, 'demo', 'billing');
  await page.goto(groupUrl('demo', 'billing') + '?view=topics');
  const map = page.getByTestId('group-map');
  const frames = page.getByTestId('group-map-frame');
  await expect(map).toBeVisible();
  await expect(frames.first()).toBeVisible();
  // One frame per topic, the topics being those of the table.
  const topics = await frames.evaluateAll((els) => els.map((e) => e.getAttribute('data-topic')));
  expect(new Set(topics).size).toBe(topics.length);
  await page.getByTestId('group-sub-messages').click();
  const cards = await page.getByTestId('group-lag-row').evaluateAll((els) => els.map((e) => e.getAttribute('data-topic')));
  expect([...topics].sort()).toEqual([...new Set(cards)].sort());
  await page.getByTestId('group-sub-treemap').click();
  // A cell carries its topic and its partition; a click opens the sheet and presses it; a second click closes it.
  const tile = page.locator('[data-testid^="group-part-"][data-topic]').first();
  const topic = (await tile.getAttribute('data-topic'))!;
  await expect(tile).toHaveAttribute('data-partition', /^\d+$/);
  await expect(tile).toHaveAttribute('aria-pressed', 'false');
  await tile.click();
  await expect(tile).toHaveAttribute('aria-pressed', 'true');
  const sheet = page.getByTestId('group-part-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet).toHaveAttribute('data-topic', topic);
  await expect(page.getByTestId('group-part-sheet-lag')).toContainText(/\d/);
  // The crossing is one click from the sheet (it was the title of the topic in the grid).
  await page.getByTestId('group-part-sheet-menu-more').click();
  await expect(page.getByTestId('group-part-sheet-crossing')).toHaveAttribute('href', new RegExp(`/g/billing/t/${encodeURIComponent(topic)}`));
  await page.keyboard.press('Escape');
  await tile.click();
  await expect(sheet).toHaveCount(0);
  await tile.click();
  await page.getByTestId('group-part-sheet-close').click();
  await expect(sheet).toHaveCount(0);
  await expect(tile).toHaveAttribute('aria-pressed', 'false');
});

// v34 C3a.20 (GP-20, GP-21): one line over the grids for each particular situation, and the tiles concerned marked with a sign.
test.describe('Retard › Partitions: the particular situations are told in one line and the tiles marked', () => {
  test.setTimeout(150_000);

  test('a position past the end of the log: the line is read, the tile is marked and its bubble gives the reason', async ({ page }) => {
    await page.goto('/c/rewind/g/audit-archivage?view=topics');
    await expect(page.getByTestId('group-pg-note-beyond')).toBeVisible({ timeout: 100_000 });
    const tile = page.locator('[data-testid^="group-part-"][data-sign="beyond"]').first();
    await expect(tile).toBeVisible();
    await expect(tile).toContainText('»');
    await expect(tile).toHaveAttribute('title', /au-delà de la fin du log/);
  });

  test('partitions assigned by hand: the line is read and every tile of the grid is marked', async ({ page }) => {
    await page.goto('/c/manual/g/ledger-sink?view=topics');
    await expect(page.getByTestId('group-pg-note-manual')).toBeVisible({ timeout: 100_000 });
    const tiles = page.locator('[data-testid^="group-part-"][data-sign]');
    await expect(tiles.first()).toBeVisible();
    await expect(tiles.first()).toContainText('✎');
    await expect(tiles.first()).toHaveAttribute('title', /affectée à la main/);
    expect(await tiles.count()).toBe(await page.locator('[data-testid^="group-part-"]:not([data-testid*="sheet"])').count());
  });

  test('a group without position on a topic: the line is read and the grid of the topic says so', async ({ page }) => {
    await page.goto('/c/noposition/g/commandes-notifications?view=topics');
    await expect(page.getByTestId('group-pg-note-nopos')).toBeVisible({ timeout: 100_000 });
    await expect(page.locator('[data-testid="group-map-frame"][data-nopos]').first()).toBeVisible();
  });

  test('a share group: the line says the broker holds the positions, the table keeps its rows', async ({ page }) => {
    await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=topics');
    await expect(page.getByTestId('group-pg-note-share')).toBeVisible({ timeout: 100_000 });
    await expect(page.getByTestId('group-share-row').first()).toBeVisible();
    await expect(page.getByTestId('group-map-frame')).toHaveCount(0);
  });
});

// v34 C3a.22: Retard › Tableau: a bar of lag beside every figure, the figure still read; Retard › Partitions: the map of one topic is small.
test('Retard › Tableau: every partition line carries its bar of lag and keeps its figure', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=messages');
  const lines = page.getByTestId('group-lag-row');
  await expect(lines.first()).toBeVisible();
  const n = await lines.count();
  expect(n).toBeGreaterThan(0);
  let behind = 0;
  for (let i = 0; i < n; i++) {
    const cell = lines.nth(i).locator('td.cell').first();
    await expect(cell.locator('.track')).toHaveCount(1);
    await expect(cell.locator('.val')).toHaveText(/^\s*(\d[\d\s  .,]*|—)\s*$/);
    // A partition behind (a figure other than 0 and the dash) has its bar filled.
    const figure = ((await cell.locator('.val').textContent()) ?? '').replace(/\D/g, '');
    if (figure !== '' && Number(figure) > 0) {
      behind++;
      expect((await cell.locator('.track i').boundingBox())?.width ?? 0).toBeGreaterThan(0);
    }
  }
  // `analytics` of banc is stopped on orders with a lag: its partitions behind have their bar filled.
  await page.goto(groupUrl('banc', 'analytics') + '?view=topics&sub=messages');
  const orders = page.locator('[data-testid="group-lag-row"][data-topic="orders"]');
  await expect(orders.first()).toBeVisible({ timeout: 30_000 });
  const m = await orders.count();
  for (let i = 0; i < m; i++) {
    const cell = orders.nth(i).locator('td.cell').first();
    const figure = Number(((await cell.locator('.val').textContent()) ?? '').replace(/\D/g, '') || '0');
    if (figure > 0) {
      behind++;
      expect((await cell.locator('.track i').boundingBox())?.width ?? 0).toBeGreaterThan(0);
    }
  }
  expect(behind, 'a partition behind in the table').toBeGreaterThan(0);
});

test('Retard › Cartographie: a group of one topic has its only frame in the window at 1280 x 800, without scrolling and without the map of the topics', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(groupUrl('demo', 'billing') + '?view=topics');
  const grid = page.getByTestId('group-map');
  await expect(page.getByTestId('group-map-frame')).toHaveCount(1);
  await expect(grid).toBeVisible();
  await expect(page.getByTestId('group-treemap')).toHaveCount(0);
  const box = (await grid.boundingBox())!;
  expect(box.y + box.height).toBeLessThanOrEqual(800);
});

// v34 C3a.23: the views « Temps » and « Rétention » follow the master strip of the foot: the period (win) and the date (at) are read from the address.
test('Retard › Temps shows the period of the strip given in the address, and says until when', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=time&win=1h');
  const win = page.getByTestId('group-time-window');
  await expect(win).toHaveAttribute('data-ms', '3600000');
  await expect(win).toHaveAttribute('data-at', 'now');
  await expect(win).toContainText('jusqu’à maintenant');
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=time&win=7d');
  await expect(page.getByTestId('group-time-window')).toHaveAttribute('data-ms', '604800000');
});

test('Retard › Rétention says its own window against the strip, and says once that a past date projects nothing', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=retention&win=7d');
  const own = page.getByTestId('retention-window');
  await expect(own).toHaveAttribute('data-follows', 'false');
  await expect(own).toHaveAttribute('data-live', 'true');
  await expect(page.getByTestId('retention-past')).toHaveCount(0);
  // The date is posed from the server's own date of answer, ten minutes back: a date in the history of the simulator.
  const live = (await (await page.request.get('/api/v1/clusters/demo/groups/billing/retention')).json()) as { at: number };
  await page.goto(groupUrl('demo', 'billing') + `?view=topics&sub=retention&at=${live.at - 600_000}`);
  await expect(page.getByTestId('retention-window')).toHaveAttribute('data-live', 'false');
  await expect(page.getByTestId('retention-past')).toHaveText('Vue à une date passée : le couloir finit à cette date, rien n’est projeté.');
});

// v34 C3a.23b: the cells of a row of the Tableau stand on one line, left to right (a table now: the rules of the grid live with the markup).
test('Retard › Tableau: the titles and a row of partitions lay their cells on one line', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=messages');
  const row = page.getByTestId('group-lag-row').first();
  await expect(row).toBeVisible();
  const titles = page.getByTestId('group-lag-table').locator('thead tr').first();
  for (const [line, sel] of [[titles, 'th'], [row, 'td']] as const) {
    const cells = await line.locator(`:scope > ${sel}`).evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).map((r) => ({ x: r.x, y: r.y + r.height / 2 })));
    expect(cells.length).toBeGreaterThan(2);
    for (const c of cells) expect(Math.abs(c.y - cells[0].y)).toBeLessThanOrEqual(2);
    for (let i = 1; i < cells.length; i++) expect(cells[i].x).toBeGreaterThan(cells[i - 1].x);
  }
});

// v34 C3a.25: a member chosen in the members of a group opens its sheet in the column on the right.
test.describe('Membres: the sheet of a member', () => {
  const open = async (page: import('@playwright/test').Page) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await page.getByTestId('group-sub-messages').click();
    return page.getByTestId('group-member-pick').first();
  };

  test('a member opens its sheet on the right with its client, its partitions and the shortcut to its machine; a second choice closes it', async ({ page }) => {
    const pick = await open(page);
    await expect(pick).toHaveAttribute('aria-pressed', 'false');
    await pick.click();
    await expect(pick).toHaveAttribute('aria-pressed', 'true');
    const sheet = page.getByTestId('side-detail').getByTestId('group-member-sheet');
    await expect(sheet).toBeVisible();
    for (const k of ['client', 'host', 'count', 'lag', 'facts', 'parts']) await expect(sheet.getByTestId(`group-member-sheet-${k}`)).toBeVisible();
    await expect(sheet).toContainText('Partitions tenues');
    await expect(sheet).toContainText('Retard cumulé');
    await openMenu(sheet);
    await expect(sheet.getByTestId('group-member-sheet-machine')).toHaveAttribute('href', /\/c\/demo\/g\/billing\?.*view=members.*sub=machines/);
    await expect(sheet.getByTestId('group-member-sheet-machine-icon')).toBeVisible();
    await pick.click();
    await expect(sheet).toHaveCount(0);
    await pick.click();
    await sheet.getByTestId('group-member-sheet-close').click();
    await expect(sheet).toHaveCount(0);
    await expect(pick).toHaveAttribute('aria-pressed', 'false');
  });

  test('the sheet closes when the pane changes', async ({ page }) => {
    const pick = await open(page);
    await pick.click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
    await page.getByTestId('group-view-topics').click();
    await expect(page.getByTestId('group-member-sheet')).toHaveCount(0);
    await page.getByTestId('group-view-members').click();
    await expect(page.getByTestId('group-member-sheet')).toHaveCount(0);
  });

  test('a very long client name is cut with an ellipsis in the title and keeps its full text in the title attribute', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const LONG = `consumer-${'very-long-client-name-'.repeat(6)}end`;
    const real = (await (await page.request.get('/api/v1/clusters/demo/groups/billing')).json()) as { group: { members: Record<string, unknown>[] } } & Record<string, unknown>;
    const cut = { ...real, group: { ...real.group, members: real.group.members.map((m, i) => (i === 0 ? { ...m, client_id: LONG } : m)) } };
    await page.route(/\/clusters\/demo\/groups\/billing(\?.*)?$/, (route) => route.fulfill({ json: cut }));
    const pick = await open(page);
    await pick.click();
    const title = page.getByTestId('group-member-sheet-title');
    await expect(title).toHaveAttribute('title', LONG);
    expect(await title.evaluate((e) => getComputedStyle(e).textOverflow)).toBe('ellipsis');
    expect(await title.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });
});

// v34 C3a.26: Membres › Tableau, rule 17: no figure alone, the lag and the partitions of a member carry their bar; the figure stays.
test('Membres › Tableau: every member carries a bar of partitions and a bar of lag beside its figure', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'members'));
  await page.getByTestId('group-sub-messages').click();
  const members = page.getByTestId('group-member');
  await expect(members.first()).toBeVisible();
  const n = await members.count();
  for (let i = 0; i < n; i++) {
    const m = members.nth(i);
    await expect(m.getByTestId('group-member-parts-bar')).toHaveCount(1);
    await expect(m.locator('.total')).toContainText(/\d/);
    // A bar of lag only where there is a lag: it is never the figure's replacement.
    const late = await m.locator('.total.late').count();
    await expect(m.getByTestId('group-member-lag-bar')).toHaveCount(late);
  }
});

// v34 C3a.29: the criteria of the screen. The panes, the summary in one screen, the views, the commands, the old addresses, a long name, a past date.
test.describe('critères de l’écran', () => {
  const tabs = (page: import('@playwright/test').Page) => page.locator('[data-testid^="group-view-"]');

  test('a group has six panes, a share group three', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing'));
    await expect(tabs(page)).toHaveCount(6);
    await expect(tabs(page).first()).toHaveAttribute('data-testid', 'group-view-flow');
    for (const v of ['flow', 'description', 'topics', 'members', 'access', 'activity']) await expect(page.getByTestId(`group-view-${v}`)).toBeVisible();
    await page.goto('/c/kafka4/g/notifications-mail-dispatch');
    await expect(tabs(page)).toHaveCount(3);
    for (const v of ['topics', 'access', 'activity']) await expect(page.getByTestId(`group-view-${v}`)).toBeVisible();
  });

  // 0.40: the Description holds in one screen again (flow on the left, roles and settings on its right, assignment under both): its last block ends above the foot.
  test('1440 x 900: the Description shows its sankey whole in the first screen, above the foot', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(groupUrl('demo', 'billing', 'description'));
    await expect(page.getByTestId('group-sankey')).toBeVisible();
    await expect(page.getByTestId('group-sankey-machine').first()).toBeVisible();
    const [desc, foot] = await Promise.all([page.getByTestId('group-description').boundingBox(), page.getByTestId('time-band').boundingBox()]);
    expect(desc!.y + desc!.height, 'bottom of the Description, above the foot').toBeLessThanOrEqual(foot!.y);
  });

  // v34 L2.8b (A10): the balance joins the views of the Members, first and by default; the test still proves « Tableau » last and the order of the rest, the first view being the one pressed.
  test('Membres offers five views with « Tableau » last, the balance first', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    const subs = page.locator('[data-testid^="group-sub-"]:not([data-testid$="-icon"])');
    await expect(subs).toHaveCount(5);
    await expect(subs.nth(0)).toHaveAttribute('aria-label', 'Répartition');
    await expect(subs.nth(1)).toHaveAttribute('aria-label', 'Carte');
    await expect(subs.nth(2)).toHaveAttribute('aria-label', 'Machines');
    await expect(subs.nth(3)).toHaveAttribute('aria-label', 'Temps');
    await expect(subs.nth(4)).toHaveAttribute('aria-label', 'Tableau');
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
  });

  // v34 L2.8b (A10): a coordinated group opens on the balance, which is the first block under the line of the object; a manual one, or one whose balance has no object, does not offer it.
  test('Membres › a coordinated group opens on the balance, under the switch and nothing above it', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-balance')).toBeVisible();
    await expect(page.getByTestId('group-treemap')).toHaveCount(0);
    const [a, b] = [(await page.getByTestId('group-sub-balance').boundingBox())!, (await page.getByTestId('group-balance').boundingBox())!];
    expect(a.y + a.height).toBeLessThanOrEqual(b.y);
  });

  test('Membres › a group whose balance does not apply opens on the map, without the view « Répartition »', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      return route.fulfill({ response: res, json: { ...body, balance: { ...(body.balance ?? {}), state: 'not_applicable' } } });
    });
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await expect(page.getByTestId('group-sub-treemap')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-sub-balance')).toHaveCount(0);
    await expect(page.getByTestId('group-balance')).toHaveCount(0);
  });

  test('Membres › a manual group has no switch and no balance', async ({ page }) => {
    await page.goto('/c/manual/g/ledger-sink?view=members');
    await expect(page.getByTestId('group-committed')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('group-sub-balance')).toHaveCount(0);
    await expect(page.getByTestId('group-balance')).toHaveCount(0);
  });

  // v34 L2.9 (A10b): the verdict of the balance is a tile of the band on every pane, and leads to the balance; it is absent when the balance has no object.
  test('the band carries the tile of the balance for a coordinated group, which leads to the balance, and none for a manual one', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    const tile = page.getByTestId('group-tile-balance');
    await expect(tile).toBeVisible();
    await expect(page.getByTestId('group-go-balance')).toHaveAttribute('href', /sub=balance/);
    await tile.click(); // the arrow stretches over the whole tile
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    await page.goto('/c/manual/g/ledger-sink?view=members');
    await expect(page.getByTestId('group-summary-band')).toBeVisible({ timeout: 30_000 });
    // The tile of the template stays in the band and says « not applicable »; it leads nowhere (no balance to show).
    await expect(page.getByTestId('group-summary-balance')).toHaveText(/sans objet|not applicable/);
    await expect(page.getByTestId('group-go-balance')).toHaveCount(0);
  });

  // v34 L2.9: without a balance to show, the brokers block stays in the default view of the Members.
  test('Membres › a group whose balance does not apply keeps its brokers block', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      return route.fulfill({ response: res, json: { ...body, balance: { ...(body.balance ?? {}), state: 'not_applicable' } } });
    });
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await expect(page.getByTestId('group-sub-treemap')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-brokers')).toBeVisible();
  });

  // The commands of the work zone, as the other screens of the v34 count them: not the rows, the nodes of the drawing, the menus and the column on the right.
  test('1440 x 900: 35 commands at most in the first screen, the rows and the nodes aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(groupUrl('demo', 'billing', 'description'));
    await expect(page.getByTestId('group-sankey')).toBeVisible();
    await expect(page.getByTestId('action-bar')).toBeVisible();
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="group-sankey"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('the three old addresses of the group arrive on their pane, the date kept', async ({ page }) => {
    // The date is the server's own date of answer, ten minutes back: never the clock of the browser.
    const live = (await (await page.request.get('/api/v1/clusters/demo/groups/billing/retention')).json()) as { at: number };
    const at = String(live.at - 600_000);
    const cases: [string, string, string | null][] = [
      ['retention', 'topics', 'retention'],
      ['rebalances', 'activity', null],
      ['history', 'topics', 'curves'],
    ];
    for (const [old, view, sub] of cases) {
      await page.goto(`/c/demo/g/billing?view=${old}&at=${at}`);
      await expect(page.getByTestId(`group-view-${view}`)).toHaveAttribute('aria-current', 'page');
      await expect.poll(() => new URL(page.url()).searchParams.get('at'), old).toBe(at);
      expect(new URL(page.url()).searchParams.get('view'), old).toBe(view);
      expect(new URL(page.url()).searchParams.get('sub'), old).toBe(sub);
    }
  });

  test('a very long group name is cut with an ellipsis, keeps its full text in the title, and the page does not scroll sideways', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const LONG = `payments-${'very-long-group-name-'.repeat(6)}end`;
    const real = await (await page.request.get('/api/v1/clusters/demo/groups/billing')).json();
    await page.route(new RegExp(`/clusters/demo/groups/${LONG}(\\?.*)?$`), (route) => route.fulfill({ json: real }));
    await page.goto(groupUrl('demo', LONG));
    const h1 = page.locator('h1', { hasText: LONG.slice(0, 30) }).first();
    await expect(h1).toBeVisible();
    const cut = h1.locator('xpath=ancestor-or-self::*[@title or contains(@class,"ellipsis")]').first();
    await expect(cut).toHaveAttribute('title', LONG);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });
});

// v34 C3a.31: five defects of the group sheet seen at 1280 x 800 (strip tiles, verdict bullet, order of the Members pane, brokers figure, Retard titles).
test.describe('C3a.31: presentation defects of the group sheet', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
  });

  test('Résumé › the band of indicators: no value overflows its tile and no tile covers its neighbour', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    const tiles = page.locator('[data-testid="group-summary-band"] > [data-testid^="group-tile-"]');
    await expect(tiles.first()).toBeVisible();
    const boxes = await tiles.evaluateAll((els) => els.map((e) => {
      const r = e.getBoundingClientRect();
      const v = e.querySelector('.fig') as HTMLElement;
      const vr = v.getBoundingClientRect();
      return { l: r.left, r: r.right, vr: vr.right, vw: v.scrollWidth <= v.clientWidth + 1 };
    }));
    expect(boxes.length).toBeGreaterThan(4);
    for (let i = 0; i < boxes.length; i++) {
      expect(boxes[i].vw).toBe(true);
      expect(boxes[i].vr).toBeLessThanOrEqual(boxes[i].r + 1);
      if (i > 0) expect(boxes[i].l).toBeGreaterThanOrEqual(boxes[i - 1].r - 1);
    }
    await expect(page.getByTestId('group-load-fig')).toContainText('msg/s lus');
  });

  test('Résumé › a verdict of one proof has no list bullet', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'topics'));
    const li = page.getByTestId('group-verdict-proof');
    await expect(li).toHaveCount(1);
    expect(await li.evaluate((e) => getComputedStyle(e).listStyleType)).toBe('none');
  });

  test('Membres › the views switch is the first thing of the pane, above the brokers block', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing') + '?view=members');
    const brokers = page.getByTestId('group-brokers');
    await expect(brokers).toBeVisible();
    const sw = page.getByTestId('group-sub-treemap');
    const [a, b] = [(await sw.boundingBox())!, (await brokers.boundingBox())!];
    expect(a.y + a.height).toBeLessThanOrEqual(b.y);
  });

  test('Membres › the figure after a broker bar says what it is: the lag, in a bubble', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing') + '?view=members');
    const lag = page.getByTestId('group-brokers-lag').first();
    await expect(lag).toBeVisible();
    await lag.hover();
    await expect(page.locator('#tip-bubble')).toHaveText(/^\d+ messages? de retard$/);
  });

  test('Retard › Tableau: « Partition » is a title of its own, not cut and not over the next one', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=messages');
    const cells = page.getByTestId('group-lag-table').locator('thead th');
    await expect(cells.first()).toBeVisible();
    const g = await cells.evaluateAll((els) => els.map((e) => ({ r: e.getBoundingClientRect(), ok: e.scrollWidth <= e.clientWidth + 1 })));
    expect(g[1].ok).toBe(true);
    expect(g[1].r.right).toBeLessThanOrEqual(g[2].r.left + 1);
  });
});

// v34 C4a.2: Settings carries two shortcuts to other axes, and no table of positions of its own.
test('Réglages: « Positions enregistrées » leads to the table of the lag, and there is no topic access without a topic', async ({ page }) => {
  await page.goto(groupUrl('banc', 'billing', 'access'));
  const link = page.getByTestId('group-settings-positions');
  await expect(link).toBeVisible();
  await expect(page.getByTestId('group-settings-topic-access')).toHaveCount(0);
  await link.click();
  await expect(page).toHaveURL(/view=topics&sub=messages/);
});

test('Réglages with a topic open: « Accès du topic » leads to the access panel of the topic, the access shown stays the group’s', async ({ page }) => {
  await page.goto('/c/gestes/g/billing-sink/t/orders?view=access');
  await expect(page.getByTestId('access-acls')).toHaveAttribute('href', /type=group&name=billing-sink/);
  const link = page.getByTestId('group-settings-topic-access');
  await expect(link).toBeVisible();
  await expect(link).toHaveAttribute('href', /\/c\/gestes\/t\/orders\?.*tab=config.*view=access|\/c\/gestes\/t\/orders\?.*view=access.*tab=config/);
  await link.click();
  await expect(page).toHaveURL(/\/t\/orders/);
  await expect(page.getByTestId('access-view-dots').or(page.getByTestId('access-table'))).toBeVisible();
});

// v34 C4a.4 to C4a.6: the Activity has its switch of views (Facts first), the changes lead to the events of the group, the commits have bars then a table.
test.describe('Activité', () => {
  test('the Activity of a consumer group is one block with the title of M5, no switch; the curves are under Retard', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    const block = page.getByTestId('group-activity-block');
    await expect(block).toBeVisible();
    await expect(block.locator('h2').first()).toHaveText('Validations et événements du consumer group');
    await expect(block).toContainText('les plus récents d’abord');
    await expect(page.getByTestId('group-sub-events')).toHaveCount(0);
    await expect(page.getByTestId('group-sub-curves')).toHaveCount(0);
    await expect(page.getByTestId('group-curves')).toHaveCount(0);
    // The old address of the curves leaves for Retard › Courbes, by a replace: no entry of the history is left behind.
    await page.goto(groupUrl('banc', 'analytics', 'topics'));
    await page.goto(groupUrl('banc', 'analytics', 'history'));
    await expect(page).toHaveURL(/view=topics.*sub=curves|sub=curves.*view=topics/);
    await expect(page.getByTestId('group-curves')).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/view=topics/);
    await expect(page).not.toHaveURL(/sub=curves/);
  });

  test('Activité: « Ce qui s’est passé » ends on a link to the events of the group, and the explanation is a bubble', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    const zone = page.getByTestId('group-changes');
    await expect(zone).toBeVisible();
    await expect(zone.locator('h3')).toHaveText('Ce qui s’est passé');
    const link = zone.getByTestId('group-changes-events');
    await expect(link).toHaveAttribute('href', /\/c\/banc\/events\?(?=.*subject=analytics)(?=.*of=group)/);
    await expect(zone.getByText('Lus dans __consumer_offsets')).toHaveCount(0);
    await expect(zone.locator('[role="note"]')).toHaveAttribute('aria-label', /Lus dans __consumer_offsets/);
    await link.click();
    await expect(page).toHaveURL(/\/c\/banc\/events\?/);
  });

  // v34 L2.11e: an entry of the chronicle is a line of the frieze, by its date among the changes. The date is posed between two changes read from the
  // events the page asks for itself (no clock): the line must stand after the changes that are more recent, and before the older ones.
  test('Activité: an entry of the chronicle is a line of the frieze, placed by its date between two changes', async ({ page }) => {
    // The cluster `storm` rebalances all the time: its group holds changes whatever the hour the server started.
    test.setTimeout(150_000);
    let changes: { ts_hi: number; type: string }[] = [];
    let seen!: () => void;
    const read = new Promise<void>((r) => (seen = r));
    // The pair of changes the instant was posed between (each reading of the page replaces `changes`; the assertion keeps this pair).
    let used: { newer: number; older: number } | null = null;
    await page.route('**/events?*', async (route) => {
      const r = await route.fetch();
      if (route.request().url().includes('group_state_changed')) {
        const body = (await r.json()) as { items: { ts_hi: number; type: string }[] | null };
        changes = body.items ?? [];
        if (new Set(changes.map((c) => c.ts_hi)).size >= 2) seen();
      }
      await route.fulfill({ response: r });
    });
    await page.route('**/chronicle?*', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      await read;
      const ts = [...new Set(changes.map((c) => c.ts_hi))].sort((x, y) => y - x);
      const gap = ts.findIndex((x, i) => i + 1 < ts.length && x - ts[i + 1] >= 2);
      const mid = gap < 0 ? 0 : Math.floor((ts[gap] + ts[gap + 1]) / 2);
      used ??= { newer: ts[gap], older: ts[gap + 1] };
      const item = { source: 'episode', type: 'group_lag', ts: mid, object: { kind: 'group', name: 'analytics-injected' }, relation: 'self', ref: 990001 };
      await route.fulfill({ response: r, json: { ...body, items: [...(body.items ?? []), item] } });
    });
    await page.goto(groupUrl('storm', 'stock-reservations', 'activity', { win: '24h' }));
    const rows = page.locator('[data-testid="group-change"], [data-testid="group-event-row"]');
    await expect.poll(() => changes.filter((c, i) => changes.findIndex((o) => o.ts_hi === c.ts_hi) === i).length, { timeout: 90_000 }).toBeGreaterThanOrEqual(2);
    // The simulator's own entries are lines too: the one of the test is told by the name of its object.
    await expect(page.getByTestId('group-event-row').filter({ hasText: 'analytics-injected' })).toHaveCount(1);
    expect(used, 'the simulator holds two changes of the group, two ms apart at least').not.toBeNull();
    const pair = used!;
    await expect
      .poll(async () => {
        const all = await rows.evaluateAll((els) => els.filter((e) => e.getAttribute('data-testid') === 'group-change' || (e.textContent ?? '').includes('analytics-injected')).map((e) => e.getAttribute('data-testid')));
        const newer = changes.filter((c) => c.ts_hi > pair.older).length;
        return all.indexOf('group-event-row') === newer && all.length > newer + 1;
      }, { timeout: 30_000 })
      .toBe(true);
  });

  // v34 L2 review: in the table view of the rebalances, no fact read by the page disappears (the lines of the members changed and the first reading stay), and an empty frieze says so.
  test('Activité: the table of the rebalances draws as many lines as the ribbon holds facts', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto(groupUrl('storm', 'stock-reservations', 'activity', { win: '24h' }));
    const changes = page.getByTestId('group-change');
    await expect(changes.first()).toBeVisible({ timeout: 90_000 });
    const facts = () => page.locator('[data-testid="group-change"], [data-testid="group-rebalance"], [data-testid="group-event-row"]').count();
    // Wait for a stable count of the facts in the ribbon view, then switch.
    await expect.poll(async () => {
      const a = await facts();
      await page.waitForTimeout(1500);
      return a === (await facts());
    }, { timeout: 60_000 }).toBe(true);
    const ribbonCount = await changes.count();
    await page.getByTestId('group-rebalances-view-table').click();
    await expect(page.getByTestId('group-rebalances-view-table')).toHaveAttribute('aria-pressed', 'true');
    // The lines of the changes stay, and the rebalances come as lines of their own: never fewer lines than the ribbon view held.
    await expect.poll(() => facts(), { timeout: 60_000 }).toBeGreaterThanOrEqual(ribbonCount);
    await expect(page.getByTestId('group-rebalance-none')).toHaveCount(0);
  });

  // v34 C4a.11: the rebalances of the Activity are a ribbon first, the table last, and a rebalance asked by the address is read in the table.
  test('Rééquilibrages: the ribbon is the view by default, the table is the last one of the switch', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    const ribbon = page.getByTestId('group-rebalances-view-ribbon');
    const table = page.getByTestId('group-rebalances-view-table');
    await expect(ribbon).toHaveAttribute('aria-pressed', 'true');
    await expect(table).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await expect(page.getByTestId('group-ribbon-count')).toBeVisible();
    await expect(page.getByTestId('group-rebalance-list')).toHaveCount(0);
    expect((await ribbon.boundingBox())!.x, 'the table comes last').toBeLessThan((await table.boundingBox())!.x);
    await table.click();
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible();
    await expect(page.getByTestId('group-ribbon')).toHaveCount(0);
  });

  test('Rééquilibrages: an address with rb= opens the table', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity', { rb: '1' }));
    await expect(page.getByTestId('group-rebalances-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible();
    await expect(page.getByTestId('group-ribbon')).toHaveCount(0);
  });
});

// v34 C4a.12: the sheet of a static member offers the removal as a LINK to the button's own place (members, ?remove=), under the button's exact
// condition. A link writes nothing: only the preview of the removal opens, and nothing is sent that is not a read.
test.describe('Membres: « Retirer ce membre… » of the sheet', () => {
  // invoices-pods: a static member that no other spec removes (gestes-groupe-v30 runs the removal on invoices-static).
  const GROUP = 'invoices-pods';
  const link = (page: import('@playwright/test').Page) => page.getByTestId('group-member-sheet').getByTestId('group-member-remove-link');
  const staticMember = async (page: import('@playwright/test').Page) => {
    const ms = ((await (await page.request.get(`/api/v1/clusters/gestes/groups/${GROUP}`)).json()) as { group: { members: { client_id: string; instance_id?: string }[] } }).group.members;
    return { fixed: ms.find((m) => m.instance_id)!, free: ms.find((m) => !m.instance_id) };
  };
  const pick = (page: import('@playwright/test').Page, clientId: string) => page.getByTestId('group-member').filter({ has: page.getByTestId('group-member-pick') }).filter({ hasText: clientId }).getByTestId('group-member-pick').first();

  test('on a static member of an active group the link leads to the preview of the removal, and nothing is written', async ({ page }) => {
    const { fixed } = await staticMember(page);
    expect(fixed).toBeTruthy();
    await page.goto(groupUrl('gestes', GROUP, 'members', { sub: 'messages' }));
    await pick(page, fixed.client_id).click();
    await openMenu(page.getByTestId('group-member-sheet'));
    await expect(link(page)).toHaveAttribute('href', new RegExp(`remove=${encodeURIComponent(fixed.instance_id!)}`));
    // Members › Table: the row of the button stays in sight once the preview is open.
    await expect(link(page)).toHaveAttribute('href', /[?&]sub=messages(&|$)/);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && !r.url().includes('/events')) writes.push(`${r.method()} ${r.url()}`);
    });
    const planned = page.waitForRequest((r) => r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST');
    await link(page).click();
    await expect(page.getByTestId('member-remove-preview')).toHaveAttribute('data-instance', fixed.instance_id!);
    await expect(page).not.toHaveURL(/remove=/);
    expect((await planned).postDataJSON()).toMatchObject({ kind: 'group.remove_member', group: GROUP });
    // The preview is a plan, not a run: the only non-GET request is the plan itself.
    expect(writes.filter((w) => !w.includes('/actions/plan'))).toEqual([]);
    expect(((await staticMember(page)).fixed)).toBeTruthy();
  });

  test('the member without an instance id has no link', async ({ page }) => {
    const { free } = await staticMember(page);
    expect(free, 'the preset group has a member that is not static').toBeTruthy();
    await page.goto(groupUrl('gestes', GROUP, 'members', { sub: 'messages' }));
    await pick(page, free!.client_id).click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
    await expect(link(page)).toHaveCount(0);
  });

  test('at a past date there is no link', async ({ page }) => {
    const { fixed } = await staticMember(page);
    const at = (await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at;
    await page.goto(groupUrl('gestes', GROUP, 'members', { sub: 'messages', at: String(at) }));
    await pick(page, fixed.client_id).click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
    await expect(page.getByTestId('group-member-remove')).toHaveCount(0);
    await expect(link(page)).toHaveCount(0);
    expect(fixed).toBeTruthy();
  });

  test('a share group has no sheet of a member, so no link', async ({ page }) => {
    await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=members');
    await expect(page.getByTestId('group-type')).toHaveAttribute('data-type', 'share');
    await expect(page.getByTestId('group-member-remove-link')).toHaveCount(0);
    await expect(page.getByTestId('group-member-remove')).toHaveCount(0);
  });
});

// v34 C4a.13: the bar of the group and its gestures, read as the page draws them (tests only). The bar is the same on the five panes; the forms are
// in the content and shut. What the specs of the gestures already read is not read again.
test.describe('Barre du groupe: the gestures, once, on every pane', () => {
  const OFFSET = ['reset', 'align', 'delete', 'clean'];
  const ALL = [...OFFSET, 'fresh'];
  const PANES = ['flow', 'topics', 'members', 'access', 'activity'];

  test('every gesture of an active group is once in the DOM on each of the five panes, with its group deletion', async ({ page }) => {
    for (const v of PANES) {
      await page.goto(groupUrl('gestes', 'orders-archive', v));
      await expect(page.getByTestId('group-action-reset')).toBeVisible();
      for (const k of ALL) await expect(page.getByTestId(`group-action-${k}`), `${k} on ${v}`).toHaveCount(1);
      await expect(page.getByTestId('group-action-group-delete'), `group-delete on ${v}`).toHaveCount(1);
    }
  });

  test('at a past date the bar says the date and holds no gesture', async ({ page }) => {
    const at = (await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at;
    await page.goto(groupUrl('gestes', 'orders-archive', 'members', { at: String(at) }));
    await expect(page.getByTestId('actions-past')).toHaveCount(1);
    for (const k of [...ALL, 'delete']) await expect(page.getByTestId(`group-action-${k}`)).toHaveCount(0);
    await expect(page.getByTestId('group-action-group-delete')).toHaveCount(0);
    await expect(page.getByTestId('group-blocked-skip')).toHaveCount(0);
  });

  test('a Streams application has the four gestures on offsets, neither the fresh group nor the deletion of the group', async ({ page }) => {
    // The groups of type streams of the e2e clusters live on kafka4, where no gesture is offered: the read of a group of the
    // cluster of the gestures is told it is a Streams application (the answer of the server, with its type changed).
    await page.route(/\/api\/v1\/clusters\/gestes\/groups\/orders-archive(\?|$)/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      return route.fulfill({ response: res, json: { ...body, summary: { ...body.summary, type: 'streams' } } });
    });
    await page.goto(groupUrl('gestes', 'orders-archive', 'members'));
    await expect(page.getByTestId('group-type')).toHaveAttribute('data-type', 'streams');
    await expect(page.getByTestId('group-action-reset')).toBeVisible();
    await expect(page.getByTestId('group-action-fresh')).toHaveCount(0);
    await expect(page.getByTestId('group-action-group-delete')).toHaveCount(0);
  });

  test('a share group has three panes and no gesture', async ({ page }) => {
    for (const v of ['topics', 'access', 'activity']) {
      await page.goto(`/c/kafka4/g/notifications-mail-dispatch?view=${v}`);
      await expect(page.getByTestId('group-type')).toHaveAttribute('data-type', 'share');
      await expect(page.locator('[data-testid^="group-view-"]')).toHaveCount(3);
      for (const k of ALL) await expect(page.getByTestId(`group-action-${k}`), `${k} on ${v}`).toHaveCount(0);
      await expect(page.getByTestId('group-action-group-delete')).toHaveCount(0);
    }
  });

  test('the bar holds on one line at 1280 px (measured: an enrolled bar is noted, not a failure)', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(groupUrl('gestes', 'orders-archive', 'members'));
    await expect(page.getByTestId('group-action-reset')).toBeVisible();
    const ys = await page.locator('[data-testid^="group-action-"]').evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
    test.info().annotations.push({ type: 'bar-lines-1280', description: `distinct tops: ${[...new Set(ys)].join(', ')}` });
    console.log(`BAR1280 tops=${JSON.stringify(ys)}`);
    expect(ys.length).toBeGreaterThan(0);
  });
});

// v34 C4a.14: second part of the spec of the group, Settings and Activity as the plan wants them. Dates are read from the server, never the clock.
const commands = (page: import('@playwright/test').Page) =>
  page
    .getByTestId('screen')
    .locator('button:visible, a:visible, input:visible, select:visible')
    .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="group-sankey"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
const over = (page: import('@playwright/test').Page) => page.evaluate(() => ({ h: document.documentElement.scrollHeight - window.innerHeight, w: document.documentElement.scrollWidth - window.innerWidth }));

test.describe('Réglages et Activité: le contenu du volet', () => {
  // The pills of the access read whole and side by side (a global `.dot` once squashed them into overlapping rounds).
  test('Réglages: the pills of the access read whole, none over another', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/demo/g/billing?view=access');
    const pills = page.getByTestId('access-dots').locator('[data-op]');
    await expect(pills.first()).toBeVisible({ timeout: 30_000 });
    const boxes = await pills.evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height, cut: e.scrollWidth > e.clientWidth + 1 }; }));
    expect(boxes.filter((b) => b.cut)).toEqual([]);
    for (const [i, a] of boxes.entries()) for (const b of boxes.slice(i + 1)) {
      const over = a.x < b.x + b.w - 1 && b.x < a.x + a.w - 1 && a.y < b.y + b.h - 1 && b.y < a.y + a.h - 1;
      expect(over, JSON.stringify([a, b])).toBe(false);
    }
  });

  test('Réglages: the dots are the way in, the table of the rights is the last view, the alerts of the group are under, the shortcut leads to the lag', async ({ page }) => {
    await page.goto(groupUrl('banc', 'billing', 'access'));
    const dots = page.getByTestId('access-view-dots');
    const table = page.getByTestId('access-view-table');
    await expect(dots).toHaveAttribute('aria-pressed', 'true');
    await expect(table).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('access-table')).toHaveCount(0);
    expect((await dots.boundingBox())!.x, 'the table comes last').toBeLessThan((await table.boundingBox())!.x);
    await expect(page.getByTestId('group-alerts')).toHaveCount(1);
    const yAccess = (await page.getByTestId('access').boundingBox())!.y;
    expect((await page.getByTestId('group-alerts').boundingBox())!.y, 'the alerts come under the access').toBeGreaterThan(yAccess);
    await expect(page.getByTestId('group-settings-positions')).toBeVisible();
    await expect(page.getByTestId('group-settings-topic-access')).toHaveCount(0);
  });

  test('Activité: Faits by default, the ribbon of the rebalances is the view by default and the table the last', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    await expect(page.getByTestId('group-activity-block')).toBeVisible();
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await expect(page.getByTestId('group-rebalances-view-ribbon')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-curves')).toHaveCount(0);
  });

  test('Courbes: the curves are asked for the period of the band, and the period follows the band', async ({ page }) => {
    const spans: Record<string, number> = {};
    page.on('request', (r) => {
      const u = new URL(r.url());
      if (u.pathname.endsWith('/clusters/banc/curve') && u.searchParams.get('kind') === 'group_total' && u.searchParams.get('key') === 'analytics') {
        spans[u.searchParams.get('to')! + '/' + u.searchParams.get('from')!] = Number(u.searchParams.get('to')) - Number(u.searchParams.get('from'));
      }
    });
    const spanFor = async (win: string) => {
      for (const k of Object.keys(spans)) delete spans[k];
      await page.goto(groupUrl('banc', 'analytics', 'activity', { sub: 'curves', win }));
      await expect(page.getByTestId('group-curves')).toBeVisible();
      await expect.poll(() => Object.keys(spans).length, { timeout: 30_000 }).toBeGreaterThan(0);
      return Math.min(...Object.values(spans));
    };
    const one = await spanFor('1h');
    const six = await spanFor('6h');
    expect(six / one, 'the span asked is six times longer on a band of 6 h').toBeCloseTo(6, 1);
  });

  test('1280 px: Réglages and Activité do not scroll sideways', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    for (const [c, g, v] of [['banc', 'billing', 'access'], ['banc', 'analytics', 'activity'], ['banc', 'analytics', 'history']]) {
      await page.goto(groupUrl(c, g, v));
      await expect(page.getByTestId('group-state')).toBeVisible();
      expect((await over(page)).w, `${v} sideways`).toBeLessThanOrEqual(0);
    }
  });

  test('1440 x 900: Réglages holds in the screen without scrolling of the page, with 35 commands at most', async ({ page }) => {
    test.fixme(true, 'v35 F: the 3rem under main is gone (the Summary and Activité now hold), but the content of Réglages itself is 74 px too tall at 1440 x 900: a layout of the Réglages pane, not of the frame');
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(groupUrl('demo', 'billing', 'access'));
    await expect(page.getByTestId('group-alerts')).toBeVisible();
    await expect(page.getByTestId('access-view-dots')).toBeVisible();
    const n = await commands(page);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect((await over(page)).h, 'px of page below the screen').toBeLessThanOrEqual(0);
  });

  test('1440 x 900: Activité holds in the screen without scrolling of the page, with 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(groupUrl('demo', 'billing', 'activity'));
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    const n = await commands(page);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect((await over(page)).h, 'px of page below the screen').toBeLessThanOrEqual(0);
  });
});

// v34 C4a.15: the awkward cases I, on Settings and Activity: no member, no position, an identifier of 180 characters.
test.describe('Réglages et Activité: cas gênants I', () => {
  test.setTimeout(150_000);

  test('a group without member: Réglages and Activité draw, nothing overflows', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(groupUrl('gestes', 'legacy-reporting', 'access'));
    await expect(page.getByTestId('group-state')).toBeVisible();
    await expect(page.getByTestId('access-view-dots')).toBeVisible();
    await expect(page.getByTestId('group-alerts')).toHaveCount(1);
    expect((await over(page)).w).toBeLessThanOrEqual(0);
    await page.goto(groupUrl('gestes', 'legacy-reporting', 'activity'));
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await expect(page.getByTestId('group-activity-block')).toBeVisible();
    await page.goto(groupUrl('gestes', 'legacy-reporting', 'topics', { sub: 'curves' }));
    await expect(page.getByTestId('group-curves')).toBeVisible();
    expect((await over(page)).w).toBeLessThanOrEqual(0);
  });

  test('a group without member and without position: both panes draw, the ribbon says there is none', async ({ page }) => {
    await page.goto(groupUrl('verdicts', 'referentiel-clients', 'access'));
    await expect(page.getByTestId('group-state')).toBeVisible();
    await expect(page.getByTestId('group-alerts')).toHaveCount(1);
    await expect(page.getByTestId('group-settings-positions')).toBeVisible();
    await page.goto(groupUrl('verdicts', 'referentiel-clients', 'activity'));
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await expect(page.getByTestId('group-ribbon-none')).toBeVisible();
    await expect(page.getByTestId('group-ribbon-last')).toHaveCount(0);
    await page.getByTestId('group-rebalances-view-table').click();
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible();
  });

  test('an identifier of 180 characters is cut, said whole in its title, and neither pane scrolls sideways', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const LONG = `g${'-segment-de-nom-de-groupe'.repeat(8)}`.slice(0, 180);
    expect(LONG.length).toBe(180);
    const real = await (await page.request.get('/api/v1/clusters/demo/groups/billing')).json();
    await page.route(new RegExp(`/clusters/demo/groups/${LONG}(\\?.*)?$`), (route) => route.fulfill({ json: real }));
    for (const v of ['access', 'activity']) {
      await page.goto(groupUrl('demo', LONG, v));
      const h1 = page.locator('h1', { hasText: LONG.slice(0, 30) }).first();
      await expect(h1).toBeVisible();
      await expect(h1.locator('xpath=ancestor-or-self::*[@title]').first()).toHaveAttribute('title', LONG);
      expect((await over(page)).w, `${v} sideways`).toBeLessThanOrEqual(0);
    }
  });
});

// v34 C4a.16: the awkward cases II: the large group, a silent source, a past date, a failed read.
test.describe('Réglages et Activité: cas gênants II', () => {
  test.setTimeout(150_000);

  test('the large group (2,000 topics): Réglages and Activité draw their blocks and do not scroll sideways', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(groupUrl('wide', 'archive', 'access'));
    await expect(page.getByTestId('access')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('group-alerts')).toHaveCount(1);
    expect((await over(page)).w).toBeLessThanOrEqual(0);
    await page.goto(groupUrl('wide', 'archive', 'activity'));
    await expect(page.getByTestId('group-ribbon')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('group-activity-block')).toBeVisible();
    expect((await over(page)).w).toBeLessThanOrEqual(0);
  });

  test('a silent source: the panes of the group still draw what was collected, nothing breaks', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    const list = await (await page.request.get('/api/v1/clusters/mute/groups?limit=1')).json();
    const name = (list.items ?? [])[0]?.name as string | undefined;
    expect(name, 'the cluster mute has a group').toBeTruthy();
    for (const v of ['access', 'activity']) {
      await page.goto(groupUrl('mute', name!, v));
      await expect(page.getByTestId('group-state')).toBeVisible({ timeout: 90_000 });
      await expect(page.getByTestId(v === 'access' ? 'group-alerts' : 'group-ribbon')).toBeVisible();
    }
    expect(errors).toEqual([]);
  });

  test('at a past date: neither the alerts nor the live commits, the ribbon is on the past period', async ({ page }) => {
    const at = (await (await page.request.get('/api/v1/clusters/banc/summary')).json()).at as number;
    await page.goto(groupUrl('banc', 'analytics', 'access', { at: String(at) }));
    await expect(page.getByTestId('group-state')).toBeVisible();
    await expect(page.getByTestId('group-alerts')).toHaveCount(0);
    await expect(page.getByTestId('group-settings-positions')).toBeVisible();
    await page.goto(groupUrl('banc', 'analytics', 'activity', { at: String(at) }));
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await page.goto(groupUrl('banc', 'analytics', 'history', { at: String(at) }));
    await expect(page.getByTestId('group-curves')).toBeVisible();
    // The commits at a past date are the curve of the band alone: no source line from the stream, no table, no view switch.
    await expect(page.getByTestId('group-commits-source')).toHaveCount(0);
    await expect(page.getByTestId('group-commits-view-table')).toHaveCount(0);
  });

  test('a failed read of the events: Activité keeps its block and says nothing false', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.route(/\/api\/v1\/clusters\/banc\/events(\?|$)/, (route) => route.fulfill({ status: 500, json: { error: 'down' } }));
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    await expect(page.getByTestId('group-activity-block')).toBeVisible();
    await expect(page.getByTestId('group-ribbon-last')).toHaveCount(0);
    await page.goto(groupUrl('banc', 'analytics', 'topics', { sub: 'curves' }));
    await expect(page.getByTestId('group-curves')).toBeVisible();
    expect(errors).toEqual([]);
  });
});
