import { test, expect } from '@playwright/test';
import { act, login } from './helpers';
import { screen, showColumns, view, wholeInColumn } from './frame-helpers';
import { openFold } from './donnees-helpers';

// Teams and catalogue. Two teams own part of the small clusters (e2e/serve.sh):
// `sales` (the topics orders and clickstream, the groups billing, analytics and
// clickstream-agg) and `payments` (payments, payments-svc); the other topics
// (audit-log, legacy-events, hot-events) belong to none. The catalogue is written
// on `atelier`, and every test leaves it as it found it.
const password = process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '';
const api = '/api/v1/clusters/atelier';
const stamp = Date.now().toString(36);

/** A request context logged in as someone, to set a test up or put it back. */
async function as(request: import('@playwright/test').APIRequestContext, user: string) {
  const r = await request.post('/api/v1/login', { data: { name: user, password } });
  expect(r.ok(), await r.text()).toBe(true);
  const { csrf } = await r.json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf as string };
}

test.describe('the team is shown', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('on a topic and a group, and not on those that no team owns', async ({ page }) => {
    await page.goto('/c/banc/t/orders?tab=description');
    await expect(page.getByTestId('topic-team')).toContainText(/sales\s?↗/);
    await page.goto('/c/banc/t/payments?tab=description');
    await expect(page.getByTestId('topic-team')).toContainText(/payments\s?↗/);
    await page.goto('/c/banc/t/audit-log?tab=description');
    await expect(page.getByTestId('topic-team')).toContainText('Aucune');
    await expect(page.getByTestId('topic-team')).not.toContainText('↗');

    await page.goto('/c/banc/g/billing?view=description');
    await expect(page.getByTestId('group-desc-team')).toHaveText(/^sales\s?↗\s?équipe propriétaire\s*$/);
    await page.goto('/c/banc/g/payments-svc?view=description');
    await expect(page.getByTestId('group-desc-team')).toHaveText(/^payments\s?↗\s?équipe propriétaire\s*$/);

    // The figure leads to the team, and the team to what it owns.
    await page.getByTestId('group-desc-team').click();
    await expect(page).toHaveURL(/tab=teams&lu=team(:|%3A)payments/);
    await expect(page.getByTestId('team-sheet')).toHaveAttribute('data-team', 'payments');
    await page.getByTestId('team-groups-link').click();
    await expect(page).toHaveURL(/tab=groups&team=payments/);
    await page.goto('/c/banc/org?tab=groups&team=payments&as=table');
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(1);
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toContainText('payments-svc');
  });

  test('in the lists, in a column of the table and in the tip of a block', async ({ page }) => {
    await page.goto('/c/banc/org?tab=topics&as=table');
    const table = page.getByTestId('org-topics');
    await expect(table.locator('th', { hasText: 'Équipe' })).toBeVisible();
    const team = async (topic: string) => {
      const column = (await table.locator('th').allTextContents()).findIndex((h) => h.includes('Équipe'));
      return table.locator('tbody tr', { hasText: topic }).locator('td').nth(column);
    };
    await expect(await team('orders')).toHaveText('sales');
    await expect(await team('payments')).toHaveText('payments');
    await expect(await team('audit-log')).toHaveText('sans équipe');

    await page.goto('/c/banc/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'team');
    await expect(page.getByTestId('org-groups').locator('tbody tr', { hasText: 'billing' })).toContainText('sales');

    // The API says the same.
    const topics = await (await page.request.get('/api/v1/clusters/banc/topics')).json();
    const teams = Object.fromEntries(topics.items.map((t: { name: string; team?: string }) => [t.name, t.team ?? '']));
    expect(teams).toMatchObject({ orders: 'sales', clickstream: 'sales', payments: 'payments', 'audit-log': '' });
  });

  test('the team column of the tables is in view at 1280 px, with no horizontal scroll', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    for (const [tab, id] of [['topics', 'org-topics'], ['groups', 'org-groups']]) {
      await page.goto(`/c/banc/org?tab=${tab}&as=table`);
      const table = page.getByTestId(id);
      // The consumer groups keep the team among the columns to tick.
      if (tab === 'groups') await showColumns(page, id, 'team');
      await expect(table.locator('th', { hasText: 'Équipe' })).toBeVisible();
      // The table is not wider than the panel that holds it: nothing to scroll to reach the last columns.
      const [scroll, client] = await table.evaluate((e) => [e.parentElement!.scrollWidth, e.parentElement!.clientWidth]);
      expect(scroll, tab).toBeLessThanOrEqual(client + 1);
    }
  });

  test('on the principals of the security screen', async ({ page }) => {
    await page.goto('/c/banc/security?tab=acls&principal=payments-');
    await view(page, 'security-view-table');
    const rows = page.getByTestId('acl-row');
    await expect(rows.first()).toBeVisible();
    for (const team of await page.getByTestId('acl-team').allTextContents()) expect(team).toBe('Équipe payments');
    await expect(page.getByTestId('acl-team').first()).toBeVisible();

    await page.goto('/c/banc/security?tab=acls&principal=User:ops');
    await view(page, 'security-view-table');
    await expect(page.locator('[data-testid="acl-row"][data-principal="User:ops"]').first()).toBeVisible();
    await expect(page.getByTestId('acl-team')).toHaveCount(0);

    await page.goto('/c/banc/security?tab=users');
    await view(page, 'security-view-table');
    await expect(page.locator('[data-testid="user-row"][data-user="orders-consumer"] [data-testid="user-team"]')).toHaveText('Équipe sales');
    await expect(page.locator('[data-testid="user-row"][data-user="ops"] [data-testid="user-team"]')).toHaveCount(0);

    await page.goto('/c/banc/security?tab=principal&principal=User:payments-producer');
    await expect(page.getByTestId('principal-team')).toHaveText('Équipe payments');
  });
});

test.describe('the filter by team', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('is a row of blocks to switch, not a list, and keeps one team, another, or none', async ({ page }) => {
    await page.goto('/c/banc/org?tab=topics&as=table');
    const names = () => page.getByTestId('org-topics').locator('tbody tr td:first-child').allTextContents();

    await page.getByTestId('filter-drawer-open').click();
    const filter = page.getByTestId('filter-drawer').getByRole('group', { name: 'Équipe', exact: true });
    await expect(filter.locator('select')).toHaveCount(0);
    await expect(filter.getByRole('button')).toHaveText(['Équipe sales', 'Équipe payments', 'Sans équipe']);
    await expect(filter.locator('[aria-pressed="true"]')).toHaveCount(0);
    await page.getByTestId('org-team-sales').click();
    await expect(page).toHaveURL(/team=sales/);
    await expect(page.getByTestId('org-team-sales')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(2);
    expect((await names()).sort()).toEqual(['clickstream', 'orders']);

    await page.getByTestId('org-team-payments').click();
    await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(1);
    expect(await names()).toEqual(['payments']);

    await page.getByTestId('org-team-none').click();
    await expect(page).toHaveURL(/team=-/);
    await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(3);
    expect((await names()).sort()).toEqual(['audit-log', 'hot-events', 'legacy-events']);

    // The block that is on, clicked again, gives every team back.
    await page.getByTestId('org-team-none').click();
    await expect(page).not.toHaveURL(/team=/);
    await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(6);
  });

  test('applies to the groups and to the blocks too', async ({ page }) => {
    await page.goto('/c/banc/org?tab=groups&as=table');
    await page.getByTestId('filter-drawer-open').click();
    await page.getByTestId('org-team-sales').click();
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(3);
    await page.getByTestId('org-team-none').click();
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(0);

    await page.goto('/c/banc/org?tab=topics&team=payments');
    await expect(page.getByTestId('org-topic-payments')).toBeVisible();
    await expect(page.locator('[data-testid^="org-topic-"]')).toHaveCount(1);
  });
});

test('the Teams tab gathers what each team owns, and what none does', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc');
  await screen(page, 'org-tab-teams');
  await expect(page).toHaveURL(/tab=teams/);
  await view(page, 'teams-view-table');
  await expect(page.getByTestId('org-teams')).toBeVisible();
  const rowOf = (team: string) => page.locator(`[data-testid="teams-row"][data-team="${team}"]`);
  const cell = (team: string, col: string) => rowOf(team).locator(`[data-col="${col}"]`);
  const sheet = page.getByTestId('team-sheet');
  const open = async (team: string) => {
    await cell(team, 'topics').click();
    await expect(sheet).toHaveAttribute('data-team', team);
  };

  await expect(rowOf('sales')).toContainText('sales');
  await expect(cell('sales', 'topics')).toHaveText('2');
  await expect(cell('sales', 'groups')).toHaveText('3');
  await expect(cell('sales', 'accounts')).toHaveText('4');
  await expect(cell('sales', 'told')).toHaveText('aucun canal');
  // The names of what it owns are in the bubble of its name.
  for (const name of ['clickstream', 'orders', 'billing', 'analytics', 'clickstream-agg']) await expect(cell('sales', 'name')).toHaveAttribute('aria-description', new RegExp(name));
  await open('sales');
  await expect(page.getByTestId('team-security-link')).toHaveAttribute('href', /team=sales/);

  await expect(cell('payments', 'topics')).toHaveText('1');
  await expect(cell('payments', 'groups')).toHaveText('1');
  await expect(cell('payments', 'name')).toHaveAttribute('aria-description', /payments-svc/);

  await expect(rowOf('')).toContainText('À personne');
  await expect(cell('', 'topics')).toHaveText('3');
  await expect(cell('', 'groups')).toHaveText('0');
  await expect(cell('', 'name')).toHaveAttribute('aria-description', /audit-log/);
  await cell('', 'topics').click();
  await expect(page.getByTestId('team-security-link')).toHaveAttribute('href', /team=-/);

  // The counts are those of the API, and a link opens the list of the team.
  const owned = await (await page.request.get('/api/v1/clusters/banc/teams')).json();
  expect(owned.items.map((t: { name: string; topics: number }) => `${t.name}:${t.topics}`)).toEqual(['sales:2', 'payments:1']);
  expect(owned.none.topics).toBe(3);
  await open('sales');
  await page.getByTestId('team-topics-link').click();
  await expect(page).toHaveURL(/tab=topics&team=sales/);
  await expect(page.getByTestId('critere')).toContainText('de l’équipe sales');
});

test('the Teams tab is on the clusters one sees only', async ({ page }) => {
  await login(page, 'alice');
  await page.goto('/c/demo/org?tab=teams&as=table');
  await expect(page.locator('[data-testid="teams-row"][data-team="sales"]')).toBeVisible();
  const hidden = await page.request.get('/api/v1/clusters/wide/teams');
  expect(hidden.status()).toBe(404);
});

test.describe('the catalogue', () => {
  test('an operator describes a topic and tags it; the change is read back, found by its tag and journaled', async ({ page, request }) => {
    await login(page);
    const headers = await as(request, 'admin');
    await request.put(`${api}/topics/orders/catalog`, { data: { description: '', tags: [] }, headers });
    try {
      await page.goto('/c/atelier/t/orders?tab=description');
      await expect(page.getByTestId('topic-catalog')).toContainText('Ni description ni fiche');
      await page.getByTestId('catalog-edit').click();
      await expect(page.getByTestId('catalog-edit')).toHaveCount(0);
      await wholeInColumn(page.getByTestId('catalog-form'));
      await page.getByTestId('catalog-description-input').fill('Commandes de la boutique, une ligne par commande.');

      // An upper case tag is refused, with the reason; nothing is kept.
      await page.getByTestId('catalog-tags-input').fill('pii Ventes');
      await page.getByTestId('catalog-save').click();
      await expect(page.getByTestId('catalog-error')).toContainText('lower case');
      expect((await (await request.get(`${api}/topics/orders`)).json()).summary.tags).toBeUndefined();

      await page.getByTestId('catalog-tags-input').fill('pii, ventes');
      await page.getByTestId('catalog-save').click();
      await expect(page.getByTestId('catalog-description')).toHaveText('Commandes de la boutique, une ligne par commande.');
      await expect(page.getByTestId('catalog-tags').locator('li')).toHaveText(['pii', 'ventes']);
      await expect(page.getByTestId('catalog-edit')).toHaveText('Modifier');

      // It is kept: another visit reads it, and so does the API, with who wrote it.
      await page.reload();
      await expect(page.getByTestId('catalog-description')).toContainText('Commandes de la boutique');
      const { summary } = await (await request.get(`${api}/topics/orders`)).json();
      expect(summary).toMatchObject({ name: 'orders', tags: ['pii', 'ventes'] });
      const entries = await (await request.get(`${api}/catalog`)).json();
      expect(entries.items.find((e: { topic: string }) => e.topic === 'orders')).toMatchObject({ tags: ['pii', 'ventes'], author: 'admin' });

      // The tags are in the lists, and a tag leads to the topics that carry it.
      await page.getByTestId('catalog-tag-pii').click();
      await expect(page).toHaveURL(/tab=topics&tag=pii/);
      await expect(page.getByTestId('critere')).toContainText('marqués pii');
      await expect(page.locator('[data-testid^="org-topic-"]')).toHaveCount(1);
      await page.goto('/c/atelier/org?tab=topics&as=table&tag=pii');
      await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(1);
      await expect(page.getByTestId('org-row-tag')).toHaveText(['pii', 'ventes']);
      await page.getByTestId('critere-off-tag').click();
      await expect(page).not.toHaveURL(/tag=/);
      await expect.poll(() => page.getByTestId('org-topics').locator('tbody tr').count()).toBeGreaterThan(1);

      // And by the topics of the API.
      const tagged = await (await request.get(`${api}/topics?tag=ventes`)).json();
      expect(tagged.items.map((x: { name: string }) => x.name)).toEqual(['orders']);

      // The change is in the journal of the cluster, with what it says now.
      await page.goto('/c/atelier/journal');
      await view(page, 'audit-view-table');
      const line = page.locator('[data-testid="journal-entry"][data-action="catalog.update"][data-target="orders"]').first();
      await expect(line).toContainText('Catalogue modifié');
      // What the gesture changed is in the column of the line chosen.
      await line.locator('td').nth(3).click();
      await expect(page.getByTestId('audit-sheet-entry').getByTestId('journal-catalog')).toContainText('pii ventes');
      const audit = await (await page.request.get('/api/v1/audit?cluster=atelier&limit=20')).json();
      const update = audit.find((e: { action: string }) => e.action === 'catalog.update');
      expect(update.details).toEqual({ before: { description: '', tags: [] }, after: { description: 'Commandes de la boutique, une ligne par commande.', tags: ['pii', 'ventes'] } });

      // Emptying it removes the entry.
      await page.goto('/c/atelier/t/orders?tab=description');
      await page.getByTestId('catalog-edit').click();
      await page.getByTestId('catalog-description-input').fill('');
      await page.getByTestId('catalog-tags-input').fill('');
      await page.getByTestId('catalog-save').click();
      await expect(page.getByTestId('catalog-empty')).toBeVisible();
      const left = await (await request.get(`${api}/catalog`)).json();
      expect(left.items.map((e: { topic: string }) => e.topic)).not.toContain('orders');
    } finally {
      await request.put(`${api}/topics/orders/catalog`, { data: { description: '', tags: [] }, headers });
    }
  });

  test('a reader sees it and cannot change it; where the person operates, she can', async ({ page, request }) => {
    const headers = await as(request, 'admin');
    try {
      const saved = await request.put(`${api}/topics/payments/catalog`, { data: { description: 'Paiements reçus.', tags: ['pii'] }, headers });
      expect(saved.ok()).toBe(true);
      await login(page, 'alice');

      // Reader of atelier: the text and the tags, no button.
      await page.goto('/c/atelier/t/payments?tab=description');
      await expect(page.getByTestId('catalog-description')).toHaveText('Paiements reçus.');
      await expect(page.getByTestId('catalog-tag-pii')).toBeVisible();
      await expect(page.getByTestId('catalog-edit')).toHaveCount(0);
      await expect(page.getByTestId('catalog-form')).toHaveCount(0);
      const { csrf } = await (await page.request.get('/api/v1/session')).json();
      const refused = await page.request.put(`${api}/topics/payments/catalog`, { data: { description: 'x', tags: [] }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
      expect(refused.status()).toBe(403);
      expect((await (await request.get(`${api}/topics/payments`)).json()).summary.description).toBe('Paiements reçus.');

      // A topic with no entry: a reader is told so, and offered nothing to write.
      await page.goto('/c/atelier/t/clickstream?tab=description');
      await expect(page.getByTestId('topic-title')).toContainText('clickstream');
      await expect(page.getByTestId('catalog-empty')).toBeVisible();
      await expect(page.getByTestId('catalog-description')).toHaveCount(0);
      await expect(page.getByTestId('catalog-edit')).toHaveCount(0);

      // Operator of banc: the button is there.
      await page.goto('/c/banc/t/payments?tab=description');
      await expect(page.getByTestId('catalog-edit')).toBeVisible();
      await page.getByTestId('catalog-edit').click();
      await page.getByTestId('catalog-description-input').fill('Paiements du banc.');
      await page.getByTestId('catalog-save').click();
      await expect(page.getByTestId('catalog-description')).toHaveText('Paiements du banc.');
      await request.put('/api/v1/clusters/banc/topics/payments/catalog', { data: { description: '', tags: [] }, headers });
    } finally {
      await request.put(`${api}/topics/payments/catalog`, { data: { description: '', tags: [] }, headers });
    }
  });

  test('the entry of a topic that is gone is listed, and an operator removes it', async ({ page, request }) => {
    await login(page);
    const topic = `catalog-${stamp}`;
    const headers = await as(request, 'admin');
    // The counts below are of this entry alone: those an interrupted run left are emptied first.
    for (const e of (await (await request.get(`${api}/catalog?orphan=true`)).json()).items as { topic: string }[])
      await request.put(`${api}/topics/${e.topic}/catalog`, { data: { description: '', tags: [] }, headers });
    await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
    const saved = await request.put(`${api}/topics/${topic}/catalog`, { data: { description: 'Provisoire', tags: ['tmp'] }, headers });
    expect(saved.ok()).toBe(true);
    await act(page, { kind: 'topic.delete', topic });

    const orphans = await (await request.get(`${api}/catalog?orphan=true`)).json();
    expect(orphans.items).toMatchObject([{ topic, orphan: true, tags: ['tmp'] }]);
    // From the drawing, « Que faire ? » counts them and leads under the table.
    await page.goto('/c/atelier/org?tab=topics');
    await expect(page.getByTestId('topics-advice-orphans')).toContainText('1 entrée du catalogue pour un topic qui n’existe plus');
    await page.getByTestId('topics-advice-orphans-link').click();
    await expect(page).toHaveURL(/as=table/);
    const box = page.getByTestId('catalog-orphans');
    await expect(box.getByTestId('catalog-orphans-summary')).toContainText('1 entrée du catalogue pour un topic qui n’existe plus');
    await openFold(page, 'catalog-orphans');
    await expect(box.locator(`[data-testid="catalog-orphan-pad"][data-topic="${topic}"]`)).toHaveCount(1);
    await box.getByTestId('orphans-view-table').click();
    const row = box.locator(`[data-testid="catalog-orphan"][data-topic="${topic}"]`);
    await expect(row).toContainText('Provisoire');
    await row.getByTestId('catalog-orphan-clear').click();
    await expect(page.getByTestId('catalog-orphans')).toHaveCount(0);
    expect((await (await request.get(`${api}/catalog?orphan=true`)).json()).total).toBe(0);
  });
});
