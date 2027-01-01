import { test, expect, type Browser, type Locator, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { actionCall, login } from './helpers';
import { pictos } from '../src/lib/pictos';
import { view } from './frame-helpers';
import { openFilters } from './conso-helpers';

// The journal of audit of the v30 (lot G1): one page for the journal of a cluster, the audit of all the clusters, of an access and "Mes actions".
// One describe by step of the page, on the clusters of serve.sh: `atelier` (gestures, readings, a topic created by the API), `rewind`.
const stamp = Date.now();

// The detail of a line of the table, on the right: a click on the line chooses it.
async function told(page: Page, row: Locator): Promise<Locator> {
  await row.locator('td').first().click();
  return page.getByTestId('object-detail');
}

async function seed(page: Page, topic: string) {
  const body = { kind: 'topic.create', topic, partitions: 1, replication: 1 };
  const plan = await (await actionCall(page, 'plan', body)).json();
  expect((await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint })).ok()).toBe(true);
  expect((await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=0&offset=10&limit=2')).ok()).toBe(true);
}

test.describe('the journal of a cluster, the same page filtered', () => {
  test('it is the journal of audit, of its cluster alone, with the gestures and the readings', async ({ page }) => {
    await login(page);
    const topic = `e2e-g1-${stamp}`;
    await seed(page, topic);
    await page.goto('/c/atelier/journal');
    await view(page, 'audit-view-table');
    await expect(page.getByRole('heading', { name: 'Journal', level: 1 })).toBeVisible();
    await expect(page.getByRole('banner').getByRole('button', { name: /atelier/ })).toBeVisible();
    await expect(page.getByTestId('journal-all')).toBeVisible();
    const created = page.locator(`[data-testid="journal-entry"][data-action="action.topic.create"][data-target="${topic}"]`);
    await expect(created).toHaveCount(1);
    await expect(page.locator('[data-testid="journal-entry"][data-action="messages.read"]').first()).toBeVisible();
  });
});

test.describe('the nature and the type of action are filtered by the server', () => {
  test('a nature or a type is in the address, kept after a reload, and keeps what it says', async ({ page }) => {
    await login(page);
    await seed(page, `e2e-g1n-${stamp}`);
    await page.goto('/c/atelier/journal');
    await view(page, 'audit-view-table');
    const actions = page.getByTestId('journal-entry');
    await openFilters(page);
    await page.getByTestId('audit-nature-reads').click();
    await expect(page).toHaveURL(/show=reads/);
    await expect(actions.first()).toBeVisible();
    // The rows are those of the filter once the answer is in: poll, never read the rows of the answer before.
    await expect.poll(async () => { const l = await actions.evaluateAll((els) => els.map((e) => e.getAttribute('data-action') ?? '')); return l.length > 0 && l.every((a) => /^(messages\.|assistant\.tool)/.test(a)); }).toBe(true);
    await page.reload();
    await expect(page.getByTestId('audit-nature-reads-retirer')).toBeVisible();
    await openFilters(page);
    await page.getByTestId('audit-nature-actions').click();
    await expect(page).toHaveURL(/show=actions/);
    await expect(actions.first()).toBeVisible();
    await expect.poll(async () => { const l = await actions.evaluateAll((els) => els.map((e) => e.getAttribute('data-action') ?? '')); return l.length > 0 && l.every((a) => !/^(messages\.|assistant\.tool)/.test(a)); }).toBe(true);
    await page.getByTestId('audit-nature-actions-retirer').click();
    await expect(page).not.toHaveURL(/show=/);
    // A type of action: the topics only, then the messages.
    await openFilters(page);
    await page.getByTestId('audit-kind-topics').click();
    await expect(page).toHaveURL(/kind=topics/);
    await expect(actions.first()).toBeVisible();
    await expect.poll(async () => { const l = await actions.evaluateAll((els) => els.map((e) => e.getAttribute('data-action') ?? '')); return l.length > 0 && l.every((a) => /topic[._]|catalog\.|critical\./.test(a)); }).toBe(true);
    // The period: 24 h is the default; "Tout" reads the whole journal and is in the address.
    await page.getByTestId('audit-period-all').click();
    await expect(page).toHaveURL(/period=all/);
  });
});

test.describe('the author, the object and the text', () => {
  test('they narrow the journal and stay in the address', async ({ page }) => {
    await login(page);
    const topic = `e2e-g1f-${stamp}`;
    await seed(page, topic);
    await page.goto('/c/atelier/journal');
    await view(page, 'audit-view-table');
    await openFilters(page);
    await page.getByTestId('audit-object').fill(topic);
    await page.getByTestId('audit-object').press('Enter');
    await expect(page).toHaveURL(new RegExp(`object=${topic}`));
    const rows = page.getByTestId('journal-entry');
    await expect(rows).toHaveCount(1);
    await expect(rows.first()).toHaveAttribute('data-target', topic);
    await page.reload();
    await expect(page.getByTestId('audit-typed-object')).toBeVisible();
    await openFilters(page);
    await expect(page.getByTestId('audit-object')).toHaveValue(topic);
    await expect(rows).toHaveCount(1);
    // Another author: nothing of that topic.
    await page.getByTestId('audit-actor').fill('nobody-here');
    await page.getByTestId('audit-actor').press('Enter');
    await expect(page.getByTestId('journal-none-shown')).toBeVisible();
    await page.getByTestId('audit-actor').fill('');
    await openFilters(page);
    await page.getByTestId('audit-actor-me').click();
    await expect(page).toHaveURL(/actor=me/);
    await expect(rows).toHaveCount(1);
    // A text.
    await page.getByTestId('audit-object').fill('');
    await page.getByTestId('audit-text').fill('no-such-text-anywhere');
    await page.getByTestId('audit-text').press('Enter');
    await expect(page.getByTestId('journal-none-shown')).toBeVisible();
  });
});

test.describe('the changes that the collection saw', () => {
  test('a change that nothing explains has no author; a gesture of Koncierge is told "constaté à" under it', async ({ page }) => {
    test.setTimeout(120_000);
    await login(page);
    // Positions pushed back outside Koncierge on `rewind`, twenty seconds after the start: an unknown author.
    await expect(async () => {
      await page.goto('/c/rewind/journal?show=changes&period=all');
      await view(page, 'audit-view-table');
      await expect(page.locator('[data-testid="journal-entry"][data-action="change.offsets_rewound"]').first()).toBeVisible({ timeout: 3000 });
    }).toPass({ timeout: 60_000 });
    const outside = page.locator('[data-testid="journal-entry"][data-action="change.offsets_rewound"]').first();
    await expect(outside).toContainText('auteur inconnu');
    await expect(outside).toHaveAttribute('data-nature', 'change');
    await expect((await told(page, outside)).getByTestId('audit-change-unknown')).toHaveText('auteur inconnu');
    // A topic created through Koncierge: its gesture, then the change that the collection sees, folded under the gesture.
    const topic = `e2e-g1c-${stamp}`;
    await seed(page, topic);
    const gesture = page.locator(`[data-testid="journal-entry"][data-action="action.topic.create"][data-target="${topic}"]`);
    await expect(async () => {
      await page.goto('/c/atelier/journal');
      await view(page, 'audit-view-table');
      await expect((await told(page, gesture)).getByTestId('audit-seen')).toContainText('constaté à', { timeout: 3000 });
    }).toPass({ timeout: 90_000 });
    await expect(page.locator(`[data-testid="journal-entry"][data-action="change.topic_created"]`).filter({ hasText: topic })).toHaveCount(0);
    // The nature "Changements constatés" shows it as a line of its own, by Koncierge, with the link to the gesture.
    await page.goto('/c/atelier/journal?show=changes&period=all');
    await view(page, 'audit-view-table');
    const line = page.locator('[data-testid="journal-entry"][data-action="change.topic_created"]').filter({ hasText: topic });
    await expect(line).toHaveCount(1);
    await expect((await told(page, line)).getByTestId('audit-change-gesture')).toHaveText('par Koncierge');
  });
});

test.describe('all the clusters', () => {
  test('the page of the menu reads every cluster the person operates, the journal of a cluster leads to it', async ({ page }) => {
    await login(page);
    await seed(page, `e2e-g1a-${stamp}`);
    await page.goto('/');
    await page.locator('header details.user summary').click();
    await page.getByTestId('menu-audit').click();
    await expect(page).toHaveURL(/\/audit$/);
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Audit', level: 1 })).toBeVisible();
    // The journal of a cluster: « Tous les clusters » leaves it, the other filters stay.
    await page.goto('/c/atelier/journal?show=reads&as=table');
    await page.getByTestId('journal-all').click();
    await expect(page).toHaveURL(/\/audit\?show=reads&as=table$/);
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    // A filter by cluster is in the address.
    await openFilters(page);
    await page.getByTestId('audit-cluster-atelier').click();
    await expect(page).toHaveURL(/cluster=atelier/);
    await expect(page.getByTestId('audit-cluster-atelier-retirer')).toBeVisible();
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    await expect(async () => {
      for (const c of await page.getByTestId('audit-entry').evaluateAll((els) => els.map((e) => e.getAttribute('data-target')))) expect(c).toMatch(/^atelier(\/|$)/);
    }).toPass();
  });
});

test.describe('my actions, and a reader of a journal', () => {
  test('a reader has no journal of a cluster, and no request is made; "Mes actions" is theirs', async ({ page }) => {
    await login(page, 'lecteur');
    const asked: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/api/v1/audit')) asked.push(r.url());
    });
    await page.goto('/c/atelier/journal');
    await expect(page.getByTestId('journal-denied')).toBeVisible();
    await expect(page.getByTestId('audit-to-mine')).toBeVisible();
    expect(asked).toEqual([]);
    await page.getByTestId('audit-to-mine').click();
    await expect(page).toHaveURL(/\/audit\?mine=1$/);
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-mine-chip')).toBeVisible();
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    for (const who of await page.getByTestId('audit-entry').evaluateAll((els) => els.map((e) => e.children[2].textContent))) expect(who).toBe('lecteur (vous)');
    expect((await page.request.get('/api/v1/audit')).status()).toBe(403);
    // The ways in are exclusive blocks.
    await openFilters(page);
    await page.getByTestId('audit-via-ui').click();
    await expect(page).toHaveURL(/via=ui/);
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
  });
});

test.describe('the states that get in the way', () => {
  test('nothing on the period, a failed reading, a cluster that did not start, a long name', async ({ page }) => {
    await login(page);
    await seed(page, `e2e-g1s-${stamp}`);
    // Nothing on the period for an author that has none: the last entry is told, and 7 days offered.
    await page.goto('/c/atelier/journal?as=table&actor=nobody-here');
    await expect(page.getByTestId('journal-none-shown')).toBeVisible();
    await page.goto('/audit?as=table&q=zzzz-nothing-zzzz');
    await expect(page.getByTestId('audit-none-shown')).toBeVisible();
    await expect(page.getByTestId('audit-seven')).toBeVisible();
    await page.goto('/audit?as=table&period=other&from=1577836800000&to=1577840400000');
    await expect(page.getByTestId('audit-none-shown')).toBeVisible();
    await expect(page.getByTestId('audit-last')).toContainText('Sa dernière entrée');
    await page.getByTestId('audit-lift-all').click();
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    // A reading that fails keeps the filters and offers to try again.
    let fail = true;
    await page.route('**/api/v1/audit*', (route) => (fail ? route.fulfill({ status: 500, contentType: 'application/json', body: '{"code":"internal","error":"boom"}' }) : route.continue()));
    await page.goto('/audit?as=table&show=reads');
    await expect(page.getByTestId('audit-failed')).toBeVisible();
    fail = false;
    await page.getByTestId('audit-retry').click();
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    await expect(page.getByTestId('audit-nature-reads-retirer')).toBeVisible();
    // A search that stopped on its budget says so, and goes on from its cursors.
    const seen: string[] = [];
    await page.route('**/api/v1/audit*', (route) => {
      seen.push(route.request().url());
      const stop = { id: 0, ts: Date.now() - 3600_000, actor: '', action: 'scan.stopped', details: { before: 4242, cbefore: '5/6/atelier', scanned_to: Date.now() - 3600_000 } };
      return route.fulfill({ json: seen.length === 1 ? [stop] : [] });
    });
    await page.goto('/audit?as=table&q=sepa');
    await expect(page.getByTestId('audit-stopped')).toBeVisible();
    await page.getByTestId('audit-continue').click();
    await expect.poll(() => seen.some((u) => u.includes('before=4242'))).toBe(true);
    expect(decodeURIComponent(seen.find((u) => u.includes('before=4242')) ?? '')).toContain('cbefore=5/6/atelier');
    await page.unroute('**/api/v1/audit*');
    // A cluster that did not start.
    await page.unroute('**/api/v1/audit*');
    await page.route('**/api/v1/clusters', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = body.items.map((c: { id: string }) => (c.id === 'rewind' ? { ...c, failed: true } : c));
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/audit?as=table');
    await expect(page.getByTestId('audit-unreachable')).toBeVisible();
  });
});

test.describe('who read a topic', () => {
  test('the page of a topic leads to the readings of its content, on 7 days', async ({ page }) => {
    await login(page);
    await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=0&offset=10&limit=2');
    await page.goto('/c/atelier/t/orders?tab=messages');
    await page.getByTestId('topic-reads').click();
    // The drawing takes the 7 days as its window, the table as its period.
    await expect(page).toHaveURL(/\/c\/atelier\/journal\?show=reads&object=orders&win=7d/);
    await view(page, 'audit-view-table');
    await expect(page).toHaveURL(/period=7d/);
    const rows = page.getByTestId('journal-entry');
    await expect(rows.first()).toBeVisible();
    for (const a of await rows.evaluateAll((els) => els.map((e) => e.getAttribute('data-action')))) expect(a).toMatch(/^messages\./);
  });
});

// What the fixes after the first review keep: the file of an export that crosses a search stopped on its budget, an entry that lies past
// such a stop, the object of a line as a filter and a way out, the search among many clusters, the retention, a history that cannot be read.
const line = (id: number) => ({ id, ts: Date.now() - id * 1000, actor: 'admin', action: 'login', target: '', nature: 'gesture', family: 'platform' });
const stop = (before: number) => ({ id: 0, ts: Date.now() - 3600_000, actor: '', action: 'scan.stopped', details: { before, scanned_to: Date.now() - 3600_000 } });

test.describe('a search stopped on its budget is not the end', () => {
  test('the export goes on from the stop until the journal ends, and says nothing less than all of it', async ({ page }) => {
    await login(page);
    const asked: string[] = [];
    await page.route('**/api/v1/audit*', (route) => {
      const u = new URL(route.request().url());
      asked.push(u.search);
      // The first page is cut short by its budget: one line, then the stop; the next one holds the rest.
      return route.fulfill({ json: u.searchParams.get('before') === '4242' ? [line(4000)] : [line(5), stop(4242)] });
    });
    await page.goto('/audit?as=table&q=sepa');
    await expect(page.getByTestId('audit-stopped')).toBeVisible();
    await page.getByTestId('export-button').click();
    const [d] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    const text = readFileSync(await d.path(), 'utf8');
    const ids = text.split('\r\n').filter((l) => /^\d+,/.test(l)).map((l) => l.split(',')[0]);
    expect(ids).toEqual(['5', '4000']);
    expect(asked.some((q) => q.includes('before=4242'))).toBe(true);
    expect(text).not.toContain('scan.stopped');
  });

  test('an entry that lies beyond the stop is found by going on from it', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/audit*', (route) => {
      const u = new URL(route.request().url());
      return route.fulfill({ json: u.searchParams.get('before') === '700' ? [line(650), line(600)] : [line(900), stop(700)] });
    });
    await page.goto('/audit?entry=650');
    await view(page, 'audit-view-table');
    await expect(page.locator('[data-testid="audit-entry"][data-id="650"]')).toHaveClass(/chosen/);
    await expect(page.getByTestId('journal-entry-missing')).toHaveCount(0);
  });
});

test.describe('the object of a line, the retention, a history that cannot be read', () => {
  test('the detail of a line keeps the lines of its object, and leads to its page with the pictogram of the tab', async ({ page }) => {
    await login(page);
    const topic = `e2e-g1o-${stamp}`;
    await seed(page, topic);
    await page.goto('/c/atelier/journal');
    await view(page, 'audit-view-table');
    const row = page.locator(`[data-testid="journal-entry"][data-action="action.topic.create"][data-target="${topic}"]`);
    const detail = await told(page, row);
    // In the box of the links of the object, at the foot of the column.
    const go = page.getByTestId('audit-picked-object');
    await expect(go).toHaveAttribute('href', `/c/atelier/t/${topic}`);
    // The pictogram of the tab the link arrives on: the cylinder of the topics.
    const cylinder = await page.evaluate((svg) => Object.assign(document.createElementNS('http://www.w3.org/2000/svg', 'svg'), { innerHTML: svg }).innerHTML, pictos.cylinder);
    expect(await go.locator('svg').innerHTML()).toContain(cylinder);
    await detail.getByRole('link', { name: 'Journal sur cet objet' }).click();
    await expect(page).toHaveURL(new RegExp(`object=${topic}`));
    await openFilters(page);
    await expect(page.getByTestId('audit-object')).toHaveValue(topic);
    await expect(page.getByTestId('journal-entry')).toHaveCount(1);
    await page.keyboard.press('Escape');
    await told(page, row);
    await page.getByTestId('audit-picked-object').click();
    await expect(page).toHaveURL(new RegExp(`/c/atelier/t/${topic}$`));
  });

  test('past eight clusters the filters offer a search', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const first = body.items[0];
      for (let i = 1; i <= 9; i++) body.items.push({ ...first, id: `extra-${i}`, name: `extra-${i}` });
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/audit?as=table');
    await expect(page.getByTestId('filter-drawer-open')).toBeVisible();
    await openFilters(page);
    await expect(page.getByTestId('audit-cluster-search')).toBeVisible();
    // The drawer draws 20 choices at the most: the search brings the ones it left out.
    await page.getByTestId('audit-cluster-search').fill('extra');
    await expect(page.getByTestId('audit-cluster-extra-4')).toBeVisible();
    await page.getByTestId('audit-cluster-search').fill('extra-3');
    await expect(page.getByTestId('audit-cluster-extra-3')).toBeVisible();
    await expect(page.getByTestId('audit-cluster-extra-4')).toHaveCount(0);
  });

  test('the retention is told on the journal of a cluster and on all of them', async ({ page }) => {
    await login(page);
    for (const path of ['/c/atelier/journal?as=table', '/audit?as=table']) {
      await page.goto(path);
      await expect(page.getByTestId('audit-retention')).toContainText('365 jours');
    }
  });

  test('a cluster whose history cannot be read is named, and the settings entries have words', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/audit*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.push({ id: 0, ts: 0, actor: '', action: 'scan.missing', details: { clusters: ['rewind'] } });
      body.unshift({ id: 999999, ts: Date.now(), actor: 'admin', action: 'settings.save', target: 'settings', details: {}, nature: 'gesture', family: 'platform' });
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/audit');
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-history-unreadable')).toContainText('historique de');
    await expect(page.getByTestId('audit-history-unreadable')).toContainText('illisible');
    const saved = page.locator('[data-testid="audit-entry"][data-action="settings.save"][data-id="999999"]');
    await expect(saved).toContainText('Réglages enregistrés');
    await expect(page.getByTestId('audit-entry').filter({ hasText: 'scan.missing' })).toHaveCount(0);
  });
});

// The refusals of Koncierge that the journal holds for `lecteur` on the cluster atelier, read by a session of `admin`.
async function deniedOf(browser: Browser, baseURL: string | undefined, who = 'lecteur') {
  const ctx = await browser.newContext({ baseURL });
  const admin = await ctx.newPage();
  await login(admin);
  const r = await admin.request.get('/api/v1/audit?show=denied&cluster=atelier');
  expect(r.ok()).toBe(true);
  const entries = (((await r.json()) as { action: string; actor: string }[] | null) ?? []).filter((e) => e.action === 'auth.denied' && e.actor === who);
  await ctx.close();
  return entries;
}

test.describe('the refusals: a reader provokes none', () => {
  test('five pages of a reader: the browser receives no 403 and the journal gets no refusal', async ({ page, browser, baseURL }) => {
    const before = (await deniedOf(browser, baseURL)).length;
    await login(page, 'lecteur');
    const refused: string[] = [];
    page.on('response', (r) => {
      if (r.status() === 403) refused.push(r.url());
    });
    for (const path of ['/c/atelier/messages?topic=orders', '/c/atelier/t/orders', '/c/atelier/t/orders?tab=masking', '/c/atelier/journal', '/c/atelier/approvals']) {
      await page.goto(path);
      await page.waitForLoadState('networkidle');
    }
    await page.goto('/c/atelier/t/orders?tab=masking');
    await expect(page.getByTestId('masking-denied').or(page.getByTestId('topic-masking')).first()).toBeVisible();
    expect(refused).toEqual([]);
    expect((await deniedOf(browser, baseURL)).length).toBe(before);
  });

  test('a direct call writes a refusal that reads as a sentence', async ({ page, browser, baseURL }) => {
    await login(page, 'lecteur');
    const r = await actionCall(page, 'execute', { kind: 'topic.create', topic: `e2e-denied-${stamp}`, partitions: 1, replication: 1 });
    expect(r.status()).toBe(403);
    // The answer keeps its code; one line per person, route and cluster every ten minutes: another spec may have written it first.
    expect((await r.json()).code).toBe('forbidden');
    expect((await deniedOf(browser, baseURL)).length).toBeGreaterThan(0);
    const ctx = await browser.newContext({ baseURL });
    const admin = await ctx.newPage();
    await login(admin);
    // The entry is taken by the API (the refusal of `lecteur` on the route of the execution), then its line by identifier: a text filter
    // on 'lecteur' would also catch the line of another person whose sentence says "est lecteur".
    const entries = (await (await admin.request.get('/api/v1/audit?show=denied&cluster=atelier')).json()) as { id: number; action: string; actor: string; details?: { route?: string } }[];
    const mine = entries.find((e) => e.action === 'auth.denied' && e.actor === 'lecteur' && /actions\/execute/.test(e.details?.route ?? ''));
    expect(mine, JSON.stringify(entries.slice(0, 5))).toBeTruthy();
    await admin.goto('/c/atelier/journal?show=denied');
    await view(admin, 'audit-view-table');
    const line = admin.locator(`[data-testid="journal-entry"][data-id="${mine!.id}"]`);
    await expect(line).toContainText('Refusé par Koncierge');
    const say = (await told(admin, line)).getByTestId('audit-denied-say');
    await expect(say).toContainText('Exécuter un geste préparé');
    await expect(say).toContainText('opérateur');
    await expect(say).toContainText('lecteur est lecteur');
    await ctx.close();
  });
});

// The counts under the table (lot R0, step 13): who read a topic, and the retention.
const READS = '/c/atelier/journal?as=table&show=reads&object=orders';
const readOrders = (page: Page) => page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=0&offset=10&limit=2');
const broken = (page: Page) => page.route('**/api/v1/audit/summary*', (route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"code":"internal","error":"boom"}' }));

test.describe('the summary of the journal', () => {
  test('the bars add up to the total, a line keeps its author, a long period says its bound, a failed count leaves the list', async ({ page }) => {
    await login(page);
    await readOrders(page);
    await page.goto(`${READS}&period=30d`);
    await expect(page.getByTestId('audit-summary')).toBeVisible();
    const total = Number(await page.getByTestId('audit-summary').getAttribute('data-total'));
    expect(total).toBeGreaterThan(0);
    const counts = await page.getByTestId('audit-bar-who').evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-count'))));
    expect(counts.reduce((a, b) => a + b, 0)).toBe(total);
    await expect(page.getByTestId('audit-retention')).toContainText('Rétention');
    // A click keeps one author: the bars of the readers only count, the line chosen leads to all its author did.
    await (await told(page, page.getByTestId('journal-entry').first())).getByRole('link', { name: /de cet auteur$/ }).click();
    await expect(page).toHaveURL(/actor=/);
    // A period longer than the counts bear: the bound is said.
    await page.goto(`${READS}&period=all`);
    await expect(page.getByTestId('audit-summary-clamped')).toBeVisible();
    // A text search is not counted, the list stays.
    await page.goto(`${READS}&q=orders`);
    await expect(page.getByTestId('audit-summary-none')).toBeVisible();
    await expect(page.getByTestId('journal-entry').first()).toBeVisible();
    // A failed count leaves the list.
    await broken(page);
    await page.goto(`${READS}&period=30d`);
    await expect(page.getByTestId('audit-summary-failed')).toBeVisible();
    await expect(page.getByTestId('journal-entry').first()).toBeVisible();
    await page.unroute('**/api/v1/audit/summary*');
  });

  test('a filter that changes or a count that fails does not leave the counts of the previous filter on screen', async ({ page }) => {
    await login(page);
    await readOrders(page);
    await page.goto(`${READS}&period=30d`);
    await expect(page.getByTestId('audit-summary')).toBeVisible();
    await broken(page);
    await openFilters(page);
    await page.getByTestId('audit-period-7d').click();
    await expect(page.getByTestId('audit-summary-failed')).toBeVisible();
    await expect(page.getByTestId('audit-summary')).toHaveCount(0);
    await page.unroute('**/api/v1/audit/summary*');
  });

  test('who read a topic: the readers of the object, in words', async ({ page }) => {
    await login(page);
    await readOrders(page);
    await page.goto(`${READS}&period=7d`);
    await expect(page.getByTestId('audit-readers')).toBeVisible();
    await expect(page.getByTestId('audit-bar-who').first()).toBeVisible();
    await expect(page.getByText(/seuls des opérateurs|only operators/)).toHaveCount(0);
    // Over every cluster, a topic of that name on two clusters would be added up: no readers of an object there.
    await page.goto('/audit?as=table&show=reads&object=orders&period=7d');
    await expect(page.getByTestId('audit-retention')).toBeVisible();
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    await expect(page.getByTestId('audit-readers')).toHaveCount(0);
  });
});
