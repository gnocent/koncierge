import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, readsTwoTopics, openRemoval } from './conso-helpers';

// 0.59: the head of Members is a verdict then its figures, in order, on one line. No clock, no fixed wait.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const figuresOfMembers = (page: import('@playwright/test').Page) => page.locator('[data-testid="group-members"] > [data-testid^="group-members-"]:not([data-testid="group-members-verdict"])');

test('the head of Members has its verdict then its figures in order, and the other panes keep theirs', async ({ page }) => {
  await page.goto(groupUrl('banc', 'analytics', 'members'));
  const verdict = page.getByTestId('group-members-verdict');
  await expect(verdict).toBeVisible();
  const figures = figuresOfMembers(page);
  await expect(figures.first()).toBeVisible();
  const xs = [(await verdict.boundingBox())!.x, ...(await figures.evaluateAll((els) => els.map((e) => e.getBoundingClientRect().x)))];
  expect(xs.length).toBeGreaterThan(2);
  expect(xs, 'the verdict first, the figures left to right').toEqual([...xs].sort((a, b) => a - b));
  // The figures of the v33 stay in the page.
  await page.goto(groupUrl('banc', 'analytics', 'topics'));
  await expect(page.getByTestId('group-lag')).toBeVisible();
  await page.goto(groupUrl('banc', 'analytics', 'members'));
  await expect(page.getByTestId('group-view-members')).toBeVisible();
  await expect(page.getByTestId('group-members-verdict')).toBeVisible();
});

// v34 C3a.12: the roles and the mentions are lines of the summary, and the mention of Streams is a shortcut to the topology of the group.
test('the roles are in the drawing and the mention of Streams in the lines of the summary, the mention leads to the topology', async ({ page }) => {
  await page.goto('/c/streams/g/orders-enricher?view=description');
  const lines = page.getByTestId('group-summary-lines');
  // 0.59: the roles are drawn on the consumer group, the mention is under the detail in the column.
  await expect(page.getByTestId('group-sankey').getByTestId('group-roles')).toBeVisible();
  const link = lines.getByTestId('stream-mention').getByTestId('stream-mention-link');
  await expect(link).toHaveAttribute('href', /\/c\/streams\/streams\/orders-enricher/);
  await expect(lines.getByTestId('stream-mention-confidence')).toBeVisible();
});

test('the Description opens on one drawing: topics, partitions, the consumer group, machines and members', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'description'));
  const sankey = page.getByTestId('group-sankey');
  await expect(sankey).toBeVisible();
  await expect(sankey.getByTestId('group-sankey-group')).toHaveCount(1);
  await expect(sankey.getByTestId('group-sankey-topic').first()).toBeVisible();
  await expect(sankey.getByTestId('group-desc-partition').first()).toBeVisible();
  await expect(sankey.getByTestId('group-sankey-machine').first()).toBeVisible();
  await expect(sankey.getByTestId('group-desc-member').first()).toBeVisible();
});

// v34 C3a.16: the detail of a node opens in the column on the right, not in the drawing; Escape closes it, a second click does not.
test('a machine of the drawing opens its detail on the right, with its facts and the way to its members; a second click keeps it, Escape closes it', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'description'));
  // The Description opens with its figures, above the drawing.
  const figures = (await page.getByTestId('group-description-top-verdict').boundingBox())!;
  const block = (await page.getByTestId('group-description').boundingBox())!;
  expect(block.y).toBeGreaterThanOrEqual(figures.y + figures.height - 1);
  const machine = page.getByTestId('group-sankey-machine').first();
  const host = (await machine.getAttribute('data-machine'))!;
  await expect(machine).toHaveAttribute('aria-pressed', 'false');
  await machine.click();
  await expect(machine).toHaveAttribute('aria-pressed', 'true');
  const sheet = page.getByTestId('side-detail').getByTestId('object-detail');
  await expect(sheet.locator('h4')).toContainText(host);
  for (const k of ['Membres', 'Partitions', 'Lit']) await expect(sheet.locator('dt', { hasText: new RegExp(`^${k}$`) })).toBeVisible();
  await expect(sheet.getByRole('link', { name: /^(Membres|Retard)$/ })).toHaveAttribute('href', /\/c\/demo\/g\/billing\?.*view=(members|topics)/);
  await expect(page.getByTestId('group-sankey').getByTestId('object-detail')).toHaveCount(0);
  await machine.click();
  await expect(machine).toHaveAttribute('aria-pressed', 'true');
  await expect(sheet.locator('h4')).toContainText(host);
  await page.keyboard.press('Escape');
  await expect(machine).toHaveAttribute('aria-pressed', 'false');
});

test('a topic of the drawing opens its detail with the ways to the topic and to the lag', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'description'));
  await page.getByTestId('group-sankey-topic').first().click();
  const sheet = page.getByTestId('side-detail').getByTestId('object-detail');
  await expect(sheet.locator('dt', { hasText: /^Produit$/ })).toBeVisible();
  await expect(sheet.getByRole('link', { name: 'Topic', exact: true })).toHaveAttribute('href', /\/c\/demo\/t\//);
  await expect(sheet.getByRole('link', { name: /^Retard/ })).toHaveAttribute('href', /\/c\/demo\/g\/billing\?.*view=topics/);
});

// 0.59: the lag of a consumer group opens on its drawing and offers two views; the retention is read in the figures, the table and the sheet.
test('the lag opens on the drawing, offers a drawing and a table, and says the retention in the figures, the table and the sheet', async ({ page }) => {
  await page.goto(groupUrl('retard', 'ledger-writer') + '?view=topics');
  const forms = page.locator('[data-testid^="group-form-"]:not([data-testid$="-icon"])');
  await expect(forms).toHaveCount(2, { timeout: 60_000 });
  await expect(page.getByTestId('group-form-map')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-lag-margin')).toContainText('avant perte', { timeout: 60_000 });
  await expect(page.getByTestId('group-part-sheet-purge')).toBeVisible();
  await page.getByTestId('group-form-table').click();
  await expect(page).toHaveURL((u) => u.searchParams.get('view') === 'topics' && u.searchParams.get('form') === 'table');
  await expect(page.getByTestId('group-form-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-lag-table').locator('th[data-head="margin"]')).toContainText('Avant perte');
});

// 0.59: by topic, a value per topic read and a line per partition, a line opens the sheet on the right and the sheet leads to the crossing; the table lists the same topics.
test('Retard by topic: a value per topic read, a line opens the sheet on the right and the sheet leads to the crossing', async ({ page }) => {
  // The demo group reads one topic: its real answer is given a second topic.
  await readsTwoTopics(page, 'demo', 'billing');
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&by=topic');
  const values = page.getByTestId('group-lag-value');
  await expect(values).toHaveCount(2, { timeout: 30_000 });
  const topics = await values.evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
  expect(new Set(topics).size).toBe(topics.length);
  await page.getByTestId('group-form-table').click();
  const cards = await page.getByTestId('group-lag-row').evaluateAll((els) => els.map((e) => e.getAttribute('data-topic')));
  expect([...topics].sort()).toEqual([...new Set(cards)].sort());
  await page.getByTestId('group-form-map').click();
  // A line carries its topic and its partition; a click chooses it and the sheet tells it; a second click changes nothing.
  const line = page.getByTestId('group-lag-line').last();
  const topic = (await line.getAttribute('data-topic'))!;
  await expect(line).toHaveAttribute('data-partition', /^\d+$/);
  await line.click();
  await expect(page).toHaveURL(/[?&]lu=partition/);
  const sheet = page.getByTestId('group-part-sheet');
  await expect(sheet).toHaveAttribute('data-topic', topic);
  await expect(page.getByTestId('group-part-sheet-lag')).toContainText(/\d/);
  // 0.59: the crossing screen is gone (the sheet tells the partition itself); the topic of the line is one click from it.
  await expect(page.getByTestId('group-part-sheet-topic-link')).toHaveAttribute('href', new RegExp(`/c/demo/t/${encodeURIComponent(topic)}`));
  await line.click();
  await expect(page).toHaveURL(/[?&]lu=partition/);
  // The pointer leaves the drawing: under it, the first Escape would only close the bubble of the curve.
  await page.mouse.move(0, 0);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);
});

// v34 C3a.20 (GP-20, GP-21): each particular situation is told where it stands.
test.describe('Retard: the particular situations are told', () => {
  test.setTimeout(150_000);

  test('a position past the end of the log: the answer says it, the line and the sheet give the reason', async ({ page }) => {
    await page.goto('/c/rewind/g/audit-archivage?view=topics');
    await expect(page.getByTestId('group-lag-top-verdict')).toContainText('après la fin du log', { timeout: 100_000 });
    await expect(page.getByTestId('group-lag-top-verdict')).toContainText('position plus loin que le dernier message');
    await expect(page.locator('[data-testid="group-lag-line"][data-state="past"]').first()).toBeVisible();
    await expect(page.getByTestId('group-part-sheet')).toContainText(/trop loin de/i);
  });

  // 0.59: no more note nor grid: the axis of members says why it is shut, and every line of the table says its reader is not declared.
  test('partitions assigned by hand: the axis says why, and every line of the table is marked', async ({ page }) => {
    await page.goto('/c/manual/g/ledger-sink?view=topics');
    await expect(page.getByRole('button', { name: /^Membre, inconnu, Kafka ne connaît pas son lecteur/ })).toBeDisabled({ timeout: 100_000 });
    await page.getByTestId('group-form-table').click();
    const rows = page.getByTestId('group-lag-row');
    await expect(rows).toHaveCount(6);
    await expect(rows.filter({ hasText: 'Lecteur non déclaré' })).toHaveCount(6);
  });

  test('a group without position on a topic: the line that says it is read', async ({ page }) => {
    await page.goto('/c/noposition/g/commandes-notifications?view=topics');
    await expect(page.getByTestId('group-pg-note-nopos')).toContainText('aucune position', { timeout: 100_000 });
  });

  test('a share group: the line says the broker holds the positions, the table keeps its rows', async ({ page }) => {
    await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=topics');
    // 0.59: the sheet of the chosen partition says who holds the positions.
    await expect(page.getByTestId('group-share-never')).toContainText('le broker tient les positions', { timeout: 100_000 });
    await page.getByRole('button', { name: 'Tableau', exact: true }).click();
    await expect(page.getByTestId('group-share-table').locator('tbody tr')).toHaveCount(6);
    await expect(page.getByTestId('group-map-frame')).toHaveCount(0);
  });
});

// v34 C3a.22: Retard › Tableau: a bar of lag beside every figure, the figure still read; Retard › Partitions: the map of one topic is small.
test('Retard › Tableau: every partition line carries its bar of lag and keeps its figure', async ({ page }) => {
  let behind = 0;
  const check = async (lines: import('@playwright/test').Locator) => {
    for (let i = 0; i < (await lines.count()); i++) {
      const cell = lines.nth(i).locator('td[data-col="lag"]');
      await expect(cell.locator('svg .track')).toHaveCount(1);
      await expect(cell.locator('.mini > span')).toHaveText(/^\s*(\d[\d\s .,kM]*|–)\s*$/);
      // A partition behind (a figure other than 0 and the dash) has its bar filled.
      const figure = ((await cell.locator('.mini > span').textContent()) ?? '').replace(/\D/g, '');
      if (figure !== '' && Number(figure) > 0) {
        behind++;
        expect((await cell.locator('svg rect').nth(1).boundingBox())?.width ?? 0).toBeGreaterThan(0);
      }
    }
  };
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=map&form=table');
  const lines = page.getByTestId('group-lag-row');
  await expect(lines.first()).toBeVisible();
  await check(lines);
  // `analytics` of banc is stopped on orders with a lag: its partitions behind have their bar filled.
  await page.goto(groupUrl('banc', 'analytics') + '?view=topics&sub=map&form=table');
  const orders = page.locator('[data-testid="group-lag-row"][data-topic="orders"]');
  await expect(orders.first()).toBeVisible({ timeout: 30_000 });
  await check(orders);
  expect(behind, 'a partition behind in the table').toBeGreaterThan(0);
});

test('a group of one topic has no axis by topic, its lines are of that topic, and the page does not scroll sideways at 1280 x 800', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&by=topic');
  await expect(page.getByTestId('group-lag-line').first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-by-topic')).toBeDisabled();
  expect(new Set(await page.getByTestId('group-lag-line').evaluateAll((els) => els.map((e) => e.getAttribute('data-topic'))))).toEqual(new Set(['orders']));
  await expect(page.getByTestId('group-treemap')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
});

// 0.59: the drawing and the grids follow the master strip of the foot: the period (win) of the address is the one they are asked for.
test('Retard asks the lag grids for the period of the strip given in the address, and a past date projects nothing', async ({ page }) => {
  const spans: number[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname.endsWith('/clusters/demo/groups/billing/lag-grid')) spans.push(Number(u.searchParams.get('to')) - Number(u.searchParams.get('from')));
  });
  const spanFor = async (win: string) => {
    spans.length = 0;
    await page.goto(groupUrl('demo', 'billing') + `?view=topics&win=${win}`);
    await expect(page.getByTestId('group-lag-top-verdict')).toBeVisible({ timeout: 30_000 });
    await expect.poll(() => spans.length, { timeout: 30_000 }).toBeGreaterThan(0);
    return Math.min(...spans);
  };
  const one = await spanFor('1h');
  const week = await spanFor('7d');
  expect(week).toBeGreaterThan(one);
  // The date is posed from the server's own date of answer, ten minutes back: a date in the history of the simulator.
  const live = (await (await page.request.get('/api/v1/clusters/demo/groups/billing/retention')).json()) as { at: number };
  await page.goto(groupUrl('demo', 'billing') + `?view=topics&at=${live.at - 600_000}`);
  await expect(page.getByTestId('group-lag-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-lag-margin')).toHaveCount(0);
  await expect(page.getByTestId('group-lag-catch')).toHaveCount(0);
});

// v34 C3a.23b: the cells of a row of the Tableau stand on one line, left to right (a table now: the rules of the grid live with the markup).
test('Retard › Tableau: the titles and a row of partitions lay their cells on one line', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=map&form=table');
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
    await page.goto(groupUrl('demo', 'billing', 'members', { sub: 'balance' }));
    return page.getByTestId('balance-member').first();
  };

  test('a member opens its sheet on the right with its client, its partitions and the shortcut to its machine; Escape closes it, a second choice does not', async ({ page }) => {
    const pick = await open(page);
    await pick.click();
    const sheet = page.getByTestId('side-detail').getByTestId('group-member-sheet');
    await expect(sheet).toBeVisible();
    for (const k of ['client', 'host', 'count', 'lag', 'facts']) await expect(sheet.getByTestId(`group-member-sheet-${k}`)).toBeVisible();
    // The partitions are named on their line; past five, or across topics, they are listed topic by topic as well.
    await expect(sheet.getByTestId('group-member-sheet-count')).toHaveText(/p\d+|\d+/);
    await expect(sheet).toContainText('Partitions');
    await expect(sheet).toContainText('Non lus');
    await expect(sheet.getByTestId('group-member-sheet-machine')).toHaveAttribute('href', /\/c\/demo\/org\?tab=groups&by=host&lu=host/);
    // The table of the balance is not narrowed to a member: a second click changes nothing.
    await pick.click();
    await expect(sheet).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(sheet).toHaveCount(0);
  });

  test('the choice stays in the address from one pane to another', async ({ page }) => {
    const pick = await open(page);
    await pick.click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
    await page.getByTestId('group-view-topics').click();
    await expect(page.getByTestId('group-member-sheet')).toHaveCount(0);
    await expect(page).toHaveURL(/[?&]lu=member/);
    await page.getByTestId('group-view-members').click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
  });

  test('a very long client name is cut in the middle in the title, its bubble says it whole, and nothing overflows', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    const LONG = `consumer-${'very-long-client-name-'.repeat(6)}end`;
    const real = (await (await page.request.get('/api/v1/clusters/demo/groups/billing')).json()) as { group: { members: Record<string, unknown>[] } } & Record<string, unknown>;
    const cut = { ...real, group: { ...real.group, members: real.group.members.map((m, i) => (i === 0 ? { ...m, client_id: LONG } : m)) } };
    await page.route(/\/clusters\/demo\/groups\/billing(\?.*)?$/, (route) => route.fulfill({ json: cut }));
    await open(page);
    await page.getByTestId('balance-member').filter({ has: page.locator('[title^="consumer-very-long"]') }).first().locator('td').first().click();
    const title = page.getByTestId('group-member-sheet-title');
    await expect(title).toContainText('…');
    await title.hover();
    await expect(page.locator('#tip-bubble')).toContainText(LONG);
    expect(await title.evaluate((e) => e.getBoundingClientRect().right <= e.closest('[data-testid="object-detail"]')!.getBoundingClientRect().right + 1)).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });
});

// 0.57: Membres › Répartition, rule 17: no figure alone, each member of the table carries its bars of partitions, of read rate and of lag, each with its figure.
test('Membres › Répartition: every member carries a bar of partitions, of rate and of lag beside its figure', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'members', { sub: 'balance' }));
  const members = page.getByTestId('balance-member');
  await expect(members.first()).toBeVisible();
  const n = await members.count();
  for (let i = 0; i < n; i++) {
    const m = members.nth(i);
    for (const k of ['partitions', 'rate', 'lag']) {
      await expect(m.getByTestId(`balance-bar-${k}`)).toHaveCount(1);
      await expect(m.getByTestId(`balance-bar-${k}`).locator('span')).toHaveText(/\S/);
    }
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

  // 0.57: the Members of a consumer group offer two views, the chain first and by default, then the balance.
  test('Membres offers two views, the chain first and pressed', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    const subs = page.locator('[data-testid^="group-sub-"]:not([data-testid$="-icon"])');
    await expect(subs).toHaveCount(2);
    await expect(subs.nth(0)).toHaveAttribute('aria-label', 'Dessin');
    await expect(subs.nth(1)).toHaveAttribute('aria-label', 'Tableau');
    await expect(page.getByTestId('group-sub-chain')).toHaveAttribute('aria-pressed', 'true');
  });

  // The Members open on the chain; the balance is under the switch and nothing is above it.
  test('Membres › a coordinated group opens on the chain, and the balance is the first block under the switch', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await expect(page.getByTestId('group-sub-chain')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-chain')).toBeVisible();
    await expect(page.getByTestId('group-treemap')).toHaveCount(0);
    await page.getByTestId('group-sub-balance').click();
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-balance')).toBeVisible();
    const [a, b] = [(await page.getByTestId('group-sub-balance').boundingBox())!, (await page.getByTestId('group-balance').boundingBox())!];
    expect(a.y + a.height).toBeLessThanOrEqual(b.y);
  });

  test('Membres › a group whose balance does not apply still opens on the chain, with both views', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      return route.fulfill({ response: res, json: { ...body, balance: { ...(body.balance ?? {}), state: 'not_applicable' } } });
    });
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await expect(page.getByTestId('group-sub-chain')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-sub-balance')).toHaveCount(1);
    await expect(page.getByTestId('group-chain')).toBeVisible();
  });

  // 0.59: a manual group has no tab of members: the old address arrives on its Activity.
  test('Membres › a manual group has no switch and no balance', async ({ page }) => {
    await page.goto('/c/manual/g/ledger-sink?view=members');
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await expect(page.getByTestId('group-view-members')).toHaveCount(0);
    await expect(page.getByTestId('group-sub-balance')).toHaveCount(0);
    await expect(page.getByTestId('group-balance')).toHaveCount(0);
  });

  // 0.59: the balance of a coordinated group is said by the verdict of Members; a manual group says its members are unknown, and its rules of members do not apply.
  test('the verdict of Members says the balance of a coordinated group, and a manual one says it does not apply', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await expect(page.getByTestId('group-members-verdict')).toHaveText(/\S/);
    await page.getByTestId('group-sub-balance').click();
    await expect(page.getByTestId('group-sub-balance')).toHaveAttribute('aria-pressed', 'true');
    await page.goto('/c/manual/g/ledger-sink?view=members');
    await expect(page.getByRole('link', { name: /inconnu nombre de membres/ })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('group-go-balance')).toHaveCount(0);
    await page.goto('/c/manual/g/ledger-sink?view=access');
    await expect(page.getByTestId('screen')).toContainText('sans objet');
  });

  // 0.57: the brokers block is under the balance; without a balance to show it is still there.
  test('Membres › a group whose balance does not apply keeps its brokers block under the balance', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      return route.fulfill({ response: res, json: { ...body, balance: { ...(body.balance ?? {}), state: 'not_applicable' } } });
    });
    await page.goto(groupUrl('demo', 'billing', 'members', { sub: 'balance' }));
    await expect(page.getByTestId('group-brokers')).toBeVisible();
  });

  // The commands of the work zone, as the other screens of the v34 count them: not the rows, the nodes of the drawing, the menus and the column on the right.
  test('1440 x 900: 35 commands at most in the first screen, the rows and the nodes aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(groupUrl('demo', 'billing', 'description'));
    await expect(page.getByTestId('group-sankey')).toBeVisible();
    // The photo, the note and the export are at the foot of the column; no action is open on this cluster, the bar is empty.
    await expect(page.getByTestId('side-foot')).toBeVisible();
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
      ['history', 'topics', 'trajectory'],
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
    // 0.59: the bubble of the title goes on with the team and the protocol, the whole name first.
    await expect(cut).toHaveAttribute('title', new RegExp(`^${LONG}( · |$)`));
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });
});

// v34 C3a.31: five defects of the group sheet seen at 1280 x 800 (strip tiles, verdict bullet, order of the Members pane, brokers figure, Retard titles).
test.describe('C3a.31: presentation defects of the group sheet', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
  });

  test('Members › the head: no value overflows its figure and no figure covers its neighbour', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'members'));
    await expect(page.getByTestId('group-members-verdict')).toBeVisible();
    const figures = figuresOfMembers(page);
    await expect(figures.first()).toBeVisible();
    const boxes = await figures.evaluateAll((els) => els.map((e) => {
      const r = e.getBoundingClientRect();
      const v = e.querySelector('b') as HTMLElement;
      const vr = v.getBoundingClientRect();
      return { l: r.left, r: r.right, t: r.top, vr: vr.right, vw: v.scrollWidth <= v.clientWidth + 1 };
    }));
    expect(boxes.length).toBeGreaterThan(1);
    for (let i = 0; i < boxes.length; i++) {
      expect(boxes[i].vw).toBe(true);
      expect(boxes[i].vr).toBeLessThanOrEqual(boxes[i].r + 1);
      if (i > 0 && boxes[i].t === boxes[i - 1].t) expect(boxes[i].l).toBeGreaterThanOrEqual(boxes[i - 1].r - 1);
    }
    await expect(page.getByTestId('group-members-load')).toContainText('msg/s produits');
  });

  test('Résumé › a verdict of one proof has no list bullet', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing', 'topics'));
    // 0.59: the verdict is one sentence in the figures, no list: nothing in it may draw a bullet.
    const verdict = page.getByTestId('group-lag-top-verdict');
    await expect(verdict).toHaveText(/\S/);
    expect(await verdict.evaluate((e) => [e, ...e.querySelectorAll('*')].filter((n) => getComputedStyle(n).display === 'list-item' && getComputedStyle(n).listStyleType !== 'none').length)).toBe(0);
  });

  test('Membres › the views switch is the first thing of the pane, above the brokers block', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing') + '?view=members&sub=balance');
    const brokers = page.getByTestId('group-brokers');
    await expect(brokers).toBeVisible();
    const sw = page.getByTestId('group-sub-balance');
    const [a, b] = [(await sw.boundingBox())!, (await brokers.boundingBox())!];
    expect(a.y + a.height).toBeLessThanOrEqual(b.y);
  });

  test('Membres › each broker of the table says its lag in its bubble', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing') + '?view=members&sub=balance');
    await expect(page.getByTestId('group-brokers-link').first()).toHaveAttribute('title', /[\d\s\u00a0\u202f–]+ messages? non lus?$/);
  });

  test('Retard › Tableau: « Partition » is a title of its own, not cut and not over the next one', async ({ page }) => {
    await page.goto(groupUrl('demo', 'billing') + '?view=topics&sub=map&form=table');
    const cells = page.getByTestId('group-lag-table').locator('thead th');
    await expect(cells.first()).toBeVisible();
    const g = await cells.evaluateAll((els) => els.map((e) => ({ r: e.getBoundingClientRect(), ok: e.scrollWidth <= e.clientWidth + 1 })));
    expect(g[1].ok).toBe(true);
    expect(g[1].r.right).toBeLessThanOrEqual(g[2].r.left + 1);
  });
});

// v34 C4a.2: Settings carries two shortcuts to other axes, and no table of positions of its own.
test('Réglages: « Positions enregistrées » leads to the table of the lag, and the axis Accès to the access of the topics read', async ({ page }) => {
  await page.goto(groupUrl('banc', 'billing', 'access', { axe: 'access' }));
  await expect(page.getByTestId('group-settings-topic-access')).toHaveAttribute('href', /security\?.*type=topic|\/t\/[^?]+\?.*view=access/);
  await page.getByTestId('group-settings-axis-alerts').click();
  const link = page.getByTestId('group-settings-positions');
  await expect(link).toBeVisible();
  await link.click();
  await expect(page).toHaveURL(/view=topics/);
  await expect(page).toHaveURL(/form=table/);
  await expect(page.getByTestId('group-lag-table')).toBeVisible();
});

test('Réglages with a topic open: « Accès du topic » leads to the access panel of the topic, the access shown stays the group’s', async ({ page }) => {
  await page.goto('/c/gestes/g/billing-sink/t/orders?view=access');
  // 0.59: Settings opens on its alerts; the access is its second axis.
  await page.getByRole('button', { name: /^Accès, / }).click();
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
  test('the Activity of a consumer group is one block, no switch of panes; the lag is under Retard', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    await expect(page.getByTestId('group-history')).toHaveCount(1);
    await expect(page.getByTestId('group-sub-events')).toHaveCount(0);
    await expect(page.getByTestId('group-sub-curves')).toHaveCount(0);
    await expect(page.getByTestId('group-curves')).toHaveCount(0);
    // The lag over time is under Retard; the old address of the history leads there.
    await page.goto(groupUrl('banc', 'analytics', 'topics'));
    await page.goto(groupUrl('banc', 'analytics', 'history'));
    await expect(page).toHaveURL(/view=topics.*sub=trajectory|sub=trajectory.*view=topics/);
    await expect(page.getByTestId('group-lag-card')).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/view=topics/);
    await expect(page).not.toHaveURL(/sub=trajectory/);
  });

  test('Activité: the column leads to the events of the group, and the source of the measure is said with the commits', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    const zone = page.getByTestId('group-history');
    await expect(zone).toBeVisible();
    const link = page.getByTestId('group-changes-events');
    await expect(link).toHaveAttribute('href', /\/c\/banc\/events\?(?=.*subject=analytics)(?=.*of=group)/);
    await expect(zone.getByText('Lus dans __consumer_offsets')).toHaveCount(0);
    await zone.getByRole('button', { name: 'Voir les commits par partition' }).click();
    await expect(page.getByTestId('group-commits-source')).toContainText('captures');
    await link.click();
    await expect(page).toHaveURL(/\/c\/banc\/events\?/);
  });

  // v34 L2.11e: an entry of the chronicle is a line of the Table, by its date among the changes. The date is posed between two changes read from the
  // events the page asks for itself (no clock): the line must stand after the changes that are more recent, and before the older ones.
  test('Activité: an entry of the chronicle is a line of the Table, placed by its date between two rebalances', async ({ page }) => {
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
        changes = (body.items ?? []).filter((c) => c.type === 'group_rebalanced' || c.type === 'group_members_changed');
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
      const item = { source: 'episode', type: 'rule_crossed:analytics-injected', ts: mid, object: { kind: 'group', name: 'analytics-injected' }, relation: 'self', ref: 990001 };
      await route.fulfill({ response: r, json: { ...body, items: [...(body.items ?? []), item] } });
    });
    await page.goto(groupUrl('storm', 'stock-reservations', 'activity', { win: '24h', rbview: 'table' }));
    const rows = page.locator('[data-testid="group-change"], [data-testid="group-rebalance"]');
    await expect.poll(() => changes.filter((c, i) => changes.findIndex((o) => o.ts_hi === c.ts_hi) === i).length, { timeout: 90_000 }).toBeGreaterThanOrEqual(2);
    // The simulator's own entries are lines too: the one of the test is told by the name of its object.
    await expect(rows.filter({ hasText: 'analytics-injected' })).toHaveCount(1);
    expect(used, 'the simulator holds two changes of the group, two ms apart at least').not.toBeNull();
    const pair = used!;
    await expect
      .poll(async () => {
        const all = await rows.evaluateAll((els) => els.filter((e) => e.getAttribute('data-testid') === 'group-rebalance' || (e.textContent ?? '').includes('analytics-injected')).map((e) => e.getAttribute('data-testid')));
        const newer = changes.filter((c) => c.ts_hi > pair.older).length;
        return all.indexOf('group-change') === newer && all.length > newer + 1;
      }, { timeout: 30_000 })
      .toBe(true);
  });

  // v34 L2 review: in the table view of the rebalances, no fact read by the page disappears.
  test('Activité: the Table holds at least as many facts as the drawing shows', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto(groupUrl('storm', 'stock-reservations', 'activity', { win: '24h' }));
    const drawn = () => page.getByTestId('group-history').getByRole('group', { name: 'Rééquilibrages' }).getByRole('button').or(page.getByTestId('history-rung')).count();
    await expect.poll(drawn, { timeout: 90_000 }).toBeGreaterThan(0);
    // Wait for a stable count of the facts in the drawing, then switch.
    await expect.poll(async () => {
      const a = await drawn();
      await page.waitForTimeout(1500);
      return a === (await drawn());
    }, { timeout: 60_000 }).toBe(true);
    const ribbonCount = await drawn();
    await page.getByTestId('group-rebalances-view-table').click();
    await expect(page.getByTestId('group-rebalances-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible();
    // Past 24 rebalances, the older ones are folded in one line: open it.
    const others = page.locator('[data-testid="group-change"][data-type="others"]');
    if (await others.count()) await others.click();
    await expect.poll(() => page.locator('[data-testid="group-change"], [data-testid="group-rebalance"]').count(), { timeout: 60_000 }).toBeGreaterThanOrEqual(ribbonCount);
    await expect(page.getByTestId('group-rebalance-none')).toHaveCount(0);
  });

  // v34 C4a.11: the drawing comes first, the Table last.
  test('Rééquilibrages: the drawing is the view by default, the table is the last one of the switch', async ({ page }) => {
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

  test('Rééquilibrages: an address with rb= chooses the rebalance in the view that is open', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(groupUrl('storm', 'stock-reservations', 'activity'));
    const moves = page.getByTestId('group-history').getByRole('group', { name: 'Rééquilibrages' }).getByRole('button');
    await expect(moves.first()).toBeVisible({ timeout: 90_000 });
    await moves.last().click();
    await expect(page).toHaveURL(/[?&]rb=\d+/);
    const rb = new URL(page.url()).searchParams.get('rb')!;
    await page.goto(groupUrl('storm', 'stock-reservations', 'activity', { rb }));
    await expect(page.getByTestId('group-rebalances-view-ribbon')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-rebalance-body')).toBeVisible();
    await page.goto(groupUrl('storm', 'stock-reservations', 'activity', { rb, rbview: 'table' }));
    await expect(page.locator(`[data-testid="group-rebalance"][data-id="${rb}"]`)).toHaveClass(/chosen/);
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
  // The row is named by the label of the member; its client id is in the bubble of the name.
  const pick = (page: import('@playwright/test').Page, clientId: string) => page.getByTestId('balance-member').filter({ has: page.locator(`[title^="${clientId}"]`) }).first().locator('td').first();

  test('on a static member of an active group the link leads to the preview of the removal, and nothing is written', async ({ page }) => {
    const { fixed } = await staticMember(page);
    expect(fixed).toBeTruthy();
    await page.goto(groupUrl('gestes', GROUP, 'members', { sub: 'balance' }));
    await pick(page, fixed.client_id).click();
    await expect(link(page)).toHaveAttribute('href', new RegExp(`remove=${encodeURIComponent(fixed.instance_id!)}`));
    // Members › Répartition: the row of the button stays in sight once the preview is open.
    await expect(link(page)).toHaveAttribute('href', /[?&]sub=balance(&|$)/);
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
    await page.goto(groupUrl('gestes', GROUP, 'members', { sub: 'balance' }));
    await pick(page, free!.client_id).click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
    await expect(link(page)).toHaveCount(0);
  });

  test('at a past date there is no link', async ({ page }) => {
    const { fixed } = await staticMember(page);
    const at = (await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at;
    await page.goto(groupUrl('gestes', GROUP, 'members', { sub: 'balance', at: String(at) }));
    await pick(page, fixed.client_id).click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
    await expect(page.getByTestId('group-member-remove')).toHaveCount(0);
    await expect(link(page)).toHaveCount(0);
    expect(fixed).toBeTruthy();
  });

  test('a share group has no sheet of a member, so no link', async ({ page }) => {
    await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=members');
    await expect(page.locator('h1')).toHaveAttribute('title', / · share( simple)?( · |$)/);
    await expect(page.getByTestId('group-member-remove-link')).toHaveCount(0);
    await expect(page.getByTestId('group-member-remove')).toHaveCount(0);
  });
});

// v34 C4a.13: the bar of the group and its gestures, read as the page draws them (tests only). The bar is the same on the five panes; the forms are
// in the content and shut. What the specs of the gestures already read is not read again.
test.describe('Barre du groupe: the gestures, once, on every pane', () => {
  // The buttons of the bar, then the lines of the choice of what to delete: these are drawn only once it is open.
  const BAR = ['reset', 'align', 'fresh', 'transfer', 'remove'];
  const DELETIONS = ['delete', 'clean', 'group-delete'];
  const ALL = [...BAR, ...DELETIONS];
  const PANES = ['flow', 'topics', 'members', 'access', 'activity'];

  test('every gesture of an active group is once in the DOM on each of the five panes, with its group deletion', async ({ page }) => {
    for (const v of PANES) {
      await page.goto(groupUrl('gestes', 'orders-archive', v));
      await expect(page.getByTestId('group-action-reset')).toBeVisible();
      for (const k of BAR) await expect(page.getByTestId(`group-action-${k}`), `${k} on ${v}`).toHaveCount(1);
      await openRemoval(page);
      for (const k of DELETIONS) await expect(page.getByTestId(`group-action-${k}`), `${k} on ${v}`).toHaveCount(1);
      await page.keyboard.press('Escape');
      await expect(page.getByRole('menu')).toHaveCount(0);
    }
  });

  test('at a past date the bar says the date and holds no gesture', async ({ page }) => {
    const at = (await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at;
    await page.goto(groupUrl('gestes', 'orders-archive', 'members', { at: String(at) }));
    await expect(page.getByTestId('actions-past')).toHaveCount(1);
    for (const k of ALL) await expect(page.getByTestId(`group-action-${k}`)).toHaveCount(0);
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
    await expect(page.locator('h1')).toHaveAttribute('title', / · streams( [^·]+)?( · |$)/);
    await expect(page.getByTestId('group-action-reset')).toBeVisible();
    await expect(page.getByTestId('group-action-fresh')).toHaveCount(0);
    await openRemoval(page);
    await expect(page.getByTestId('group-action-delete')).toHaveCount(1);
    await expect(page.getByTestId('group-action-group-delete')).toHaveCount(0);
  });

  test('a share group has three panes and no gesture', async ({ page }) => {
    for (const v of ['topics', 'access', 'activity']) {
      await page.goto(`/c/kafka4/g/notifications-mail-dispatch?view=${v}`);
      await expect(page.locator('h1')).toHaveAttribute('title', / · share( simple)?( · |$)/);
      await expect(page.locator('[data-testid^="group-view-"]')).toHaveCount(3);
      for (const k of ALL) await expect(page.getByTestId(`group-action-${k}`), `${k} on ${v}`).toHaveCount(0);
    }
  });

  test('the five buttons of the bar hold on one row at 1280 px', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(groupUrl('gestes', 'orders-archive', 'members'));
    await expect(page.getByTestId('group-action-reset')).toBeVisible();
    const ys = await page.locator('[data-testid^="group-action-"]').evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
    expect(ys).toHaveLength(BAR.length);
    expect(new Set(ys).size, `tops: ${ys.join(', ')}`).toBe(1);
  });
});

// v34 C4a.14: second part of the spec of the group, Settings and Activity as the plan wants them. Dates are read from the server, never the clock.
// The rules of Settings are a list of repeated objects, like the rows of a table: their commands are not counted, as those of a tbody.
const commands = (page: import('@playwright/test').Page) =>
  page
    .getByTestId('screen')
    .locator('button:visible, a:visible, input:visible, select:visible')
    .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="group-shipped"], [data-testid="group-rule"], [data-testid="group-sankey"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
const over = (page: import('@playwright/test').Page) => page.evaluate(() => ({ h: document.documentElement.scrollHeight - window.innerHeight, w: document.documentElement.scrollWidth - window.innerWidth }));

test.describe('Réglages et Activité: le contenu du volet', () => {
  // The marks of the three operations read whole and side by side (a global `.dot` once squashed the pills of before into overlapping rounds).
  test('Réglages: the marks of the access read whole, none over another', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/demo/g/billing?view=access&axe=access');
    const pills = page.getByTestId('access').locator('[data-op]');
    await expect(pills.first()).toBeVisible({ timeout: 30_000 });
    const boxes = await pills.evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height, cut: e.scrollWidth > e.clientWidth + 1 }; }));
    expect(boxes.filter((b) => b.cut)).toEqual([]);
    for (const [i, a] of boxes.entries()) for (const b of boxes.slice(i + 1)) {
      const over = a.x < b.x + b.w - 1 && b.x < a.x + a.w - 1 && a.y < b.y + b.h - 1 && b.y < a.y + a.h - 1;
      expect(over, JSON.stringify([a, b])).toBe(false);
    }
  });

  test('Réglages: one axis at a time, the alerts first, the access behind its button, the shortcut leads to the lag', async ({ page }) => {
    await page.goto(groupUrl('banc', 'billing', 'access'));
    const alerts = page.getByTestId('group-settings-axis-alerts');
    const access = page.getByTestId('group-settings-axis-access');
    await expect(alerts).toHaveAttribute('aria-pressed', 'true');
    await expect(access).toHaveAttribute('aria-pressed', 'false');
    expect((await alerts.boundingBox())!.x, 'the alerts come first').toBeLessThan((await access.boundingBox())!.x);
    await expect(page.getByTestId('group-alerts')).toHaveCount(1);
    await expect(page.getByTestId('access')).toHaveCount(0);
    await expect(page.getByTestId('group-settings-positions')).toBeVisible();
    await access.click();
    await expect(page.getByTestId('access')).toBeVisible();
    await expect(page.getByTestId('group-alerts')).toHaveCount(0);
  });

  test('Activité: Faits by default, the ribbon of the rebalances is the view by default and the table the last', async ({ page }) => {
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    await expect(page.getByTestId('group-history')).toBeVisible();
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await expect(page.getByTestId('group-rebalances-view-ribbon')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-curves')).toHaveCount(0);
  });

  test('Trajectoire: the curve is asked for the period of the band, and the period follows the band', async ({ page }) => {
    const spans: Record<string, number> = {};
    page.on('request', (r) => {
      const u = new URL(r.url());
      if (u.pathname.endsWith('/clusters/banc/curve') && u.searchParams.get('kind') === 'group_total' && u.searchParams.get('key') === 'analytics') {
        spans[u.searchParams.get('to')! + '/' + u.searchParams.get('from')!] = Number(u.searchParams.get('to')) - Number(u.searchParams.get('from'));
      }
    });
    const spanFor = async (win: string) => {
      for (const k of Object.keys(spans)) delete spans[k];
      await page.goto(groupUrl('banc', 'analytics', 'topics', { sub: 'trajectory', win }));
      await expect(page.getByTestId('group-lag-card')).toBeVisible();
      await expect.poll(() => Object.keys(spans).length, { timeout: 30_000 }).toBeGreaterThan(0);
      return Math.min(...Object.values(spans));
    };
    const one = await spanFor('1h');
    const six = await spanFor('6h');
    expect(six / one, 'the span asked is six times longer on a band of 6 h').toBeCloseTo(6, 1);
  });

  test('1280 px: Réglages and Activité do not scroll sideways', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    for (const [c, g, v, axe] of [['banc', 'billing', 'access'], ['banc', 'billing', 'access', 'access'], ['banc', 'analytics', 'activity'], ['banc', 'analytics', 'history']]) {
      await page.goto(groupUrl(c, g, v, axe ? { axe } : {}));
      await expect(page.getByTestId('state-pill')).toBeVisible();
      expect((await over(page)).w, `${v} sideways`).toBeLessThanOrEqual(0);
    }
  });

  test('1440 x 900: Réglages holds in the screen without scrolling of the page, with 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(groupUrl('demo', 'billing', 'access'));
    for (const [axis, card] of [['alerts', 'group-alerts'], ['access', 'access']]) {
      await page.getByTestId(`group-settings-axis-${axis}`).click();
      await expect(page.getByTestId(card)).toBeVisible();
      const n = await commands(page);
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, 'visible commands').toBeLessThanOrEqual(35);
      expect((await over(page)).h, 'px of page below the screen').toBeLessThanOrEqual(0);
    }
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
    await expect(page.getByTestId('state-pill')).toBeVisible();
    await expect(page.getByTestId('group-settings-axis-access')).toBeVisible();
    await expect(page.getByTestId('group-alerts')).toHaveCount(1);
    expect((await over(page)).w).toBeLessThanOrEqual(0);
    await page.goto(groupUrl('gestes', 'legacy-reporting', 'activity'));
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await expect(page.getByTestId('group-history')).toBeVisible();
    await page.goto(groupUrl('gestes', 'legacy-reporting', 'topics', { sub: 'trajectory' }));
    await expect(page.getByTestId('group-lag-card')).toBeVisible();
    expect((await over(page)).w).toBeLessThanOrEqual(0);
  });

  test('a group without member and without position: both panes draw, the ribbon says there is none', async ({ page }) => {
    await page.goto(groupUrl('verdicts', 'referentiel-clients', 'access'));
    await expect(page.getByTestId('state-pill')).toBeVisible();
    await expect(page.getByTestId('group-alerts')).toHaveCount(1);
    await expect(page.getByTestId('group-settings-positions')).toBeVisible();
    await page.goto(groupUrl('verdicts', 'referentiel-clients', 'activity'));
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await expect(page.getByTestId('group-ribbon-none')).toBeVisible();
    await expect(page.getByTestId('group-history').getByRole('group', { name: 'Rééquilibrages' }).getByRole('button')).toHaveCount(0);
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
      // A redrawn tab says more after the name in the title: the name comes whole first.
      await expect(h1.locator('xpath=ancestor-or-self::*[@title]').first()).toHaveAttribute('title', new RegExp(`^${LONG}($| · )`));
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
    // One axis at a time: the alerts first, then the access behind its button; neither scrolls sideways.
    await expect(page.getByTestId('group-alerts')).toHaveCount(1, { timeout: 90_000 });
    expect((await over(page)).w).toBeLessThanOrEqual(0);
    await page.getByTestId('group-settings-axis-access').click();
    await expect(page.getByTestId('access')).toBeVisible({ timeout: 90_000 });
    expect((await over(page)).w).toBeLessThanOrEqual(0);
    await page.goto(groupUrl('wide', 'archive', 'activity'));
    await expect(page.getByTestId('group-ribbon')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('group-history')).toBeVisible();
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
      if (v === 'access') await expect(page.getByTestId('state-pill')).toBeVisible({ timeout: 90_000 });
      await expect(page.getByTestId(v === 'access' ? 'group-alerts' : 'group-ribbon')).toBeVisible({ timeout: 90_000 });
    }
    expect(errors).toEqual([]);
  });

  test('at a past date: neither the rules nor the live commits, the ribbon is on the past period', async ({ page }) => {
    const at = (await (await page.request.get('/api/v1/clusters/banc/summary')).json()).at as number;
    await page.goto(groupUrl('banc', 'analytics', 'access', { at: String(at) }));
    await expect(page.getByTestId('state-pill')).toBeVisible();
    await expect(page.getByTestId('group-settings-past')).toBeVisible();
    for (const id of ['group-rule', 'group-shipped', 'group-silence', 'group-rule-create']) await expect(page.getByTestId(id), id).toHaveCount(0);
    await expect(page.getByTestId('group-settings-positions')).toBeVisible();
    await page.goto(groupUrl('banc', 'analytics', 'activity', { at: String(at) }));
    await expect(page.getByTestId('group-ribbon')).toBeVisible();
    await page.goto(groupUrl('banc', 'analytics', 'history', { at: String(at) }));
    await expect(page.getByTestId('group-lag-card')).toBeVisible();
    // The commits at a past date are the curve of the band alone: no source line from the stream, no table, no view switch.
    await page.goto(groupUrl('banc', 'analytics', 'activity', { at: String(at) }));
    await page.getByTestId('group-history').getByRole('button', { name: 'Voir les commits par partition' }).click();
    await expect(page.getByTestId('group-commits-past')).toBeVisible();
    await expect(page.getByTestId('group-commits-source')).toHaveCount(0);
    await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
  });

  test('a failed read of the events: Activité keeps its block and says nothing false', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.route(/\/api\/v1\/clusters\/banc\/events(\?|$)/, (route) => route.fulfill({ status: 500, json: { error: 'down' } }));
    await page.goto(groupUrl('banc', 'analytics', 'activity'));
    await expect(page.getByTestId('group-history')).toBeVisible();
    await expect(page.getByTestId('group-history-top-verdict')).toContainText('Événements non lus');
    await page.goto(groupUrl('banc', 'analytics', 'topics', { sub: 'trajectory' }));
    await expect(page.getByTestId('group-lag-card')).toBeVisible();
    expect(errors).toEqual([]);
  });
});
