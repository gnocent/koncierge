import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { eventsList } from './exploitation-helpers';
import { groupUrl } from './conso-helpers';
import { showColumns, view } from './frame-helpers';
import { problems } from './physique-helpers';

// Lot B3b of v32: the sequel of the topology of the consumers. One `describe` per step of the interface. The cluster `suite` (the preset of
// the same name, serve.sh, replayed over 24 hours). The sentences of lib/groupSuite.ts use the translations (runes): they are checked on the
// page of a group (step 21), not in Node.

test.describe('tableau', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('la colonne Retraitement : un chiffre pour invoice-batcher, triable ; un tiret dit sa raison', async ({ page }) => {
    await page.goto('/c/suite/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'reprocess');
    const row = page.locator('tr', { hasText: 'invoice-batcher' }).first();
    await expect(row.locator('td[data-col=reprocess]')).toHaveText(/\d/);
    await page.getByTestId('sort-reprocess').click();
    await expect(page).toHaveURL(/sort=reprocess/);
    await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toBeVisible();
    // A group the stream does not know leaves a dash.
    const dashes = page.locator('td[data-col=reprocess]', { hasText: '—' });
    expect(await dashes.count()).toBeGreaterThan(0);
  });
});

test.describe('journal', () => {
  test.beforeEach(async ({ page }) => {
    // The day of `suite` is replayed when the server starts: what it did last comes last.
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('les positions effacées : un libellé, une phrase par cause, un trait sur celles qui ne sont pas anodines', async ({ page }) => {
    await page.goto('/c/suite/events?win=7d&types=offsets_removed');
    await eventsList(page);
    const lines = page.locator('[data-testid="events-line"][data-type="offsets_removed"]');
    // They are read one after the other: the second one may come after the first on a young server.
    await expect.poll(() => lines.count(), { timeout: 60_000 }).toBeGreaterThanOrEqual(2);
    const billing = lines.filter({ hasText: 'billing-archive' });
    await expect(billing).toHaveCount(1);
    // The brokers of the preset say offsets.retention.minutes (12 h): the positions of billing-archive, empty for 18 h, expired.
    await expect(billing.getByTestId('events-sentence')).toHaveText(/^Positions expirées\s: /);
    // nightly-export, empty too, left the list with its positions (Kafka forgot the group): its date of emptiness is kept, expired.
    const vanished = lines.filter({ hasText: 'nightly-export' });
    await expect(vanished).toHaveCount(1);
    await expect(vanished.getByTestId('events-sentence')).toHaveText(/^Positions expirées\s: /);
    // Those of ledger-replayer, empty for half an hour only, are not provable: the sentence says so instead of choosing one.
    const ledger = lines.filter({ hasText: 'ledger-replayer' });
    await expect(ledger).toHaveCount(1, { timeout: 60_000 });
    await expect(ledger.getByTestId('events-sentence')).toHaveText(/rien ne permet de trancher$/);
    await expect(ledger.getByTestId('events-sentence')).toHaveClass(/flag/);
  });

  test('les positions expirées : le journal d’audit dit « par Kafka », les autres restent « auteur inconnu »', async ({ page }) => {
    await page.goto('/audit?cluster=suite');
    await view(page, 'audit-view-table');
    const rows = page.locator('[data-testid="audit-entry"][data-action="change.offsets_removed"]');
    const billing = rows.filter({ hasText: 'billing-archive' });
    await expect(billing).toHaveCount(1, { timeout: 30_000 });
    await expect(billing.locator('td[data-col=actor]')).toHaveText('par Kafka');
    // Those of ledger-replayer cannot be proved either way: no author is claimed.
    const ledger = rows.filter({ hasText: 'ledger-replayer' });
    await expect(ledger).toHaveCount(1, { timeout: 60_000 });
    await expect(ledger.locator('td[data-col=actor]')).toHaveText('auteur inconnu');
  });
});

test.describe('page', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('8d et 8i : la phrase de retraitement et les brokers qui mènent ses partitions', async ({ page }) => {
    await page.goto(groupUrl('suite', 'invoice-batcher', 'description'));
    // 0.59: a count of zero is written « aucun » (orders, the topic it reads, receives nothing in this preset).
    await expect(page.getByTestId('group-reprocess')).toContainText(/valide toutes les .+(aucun|\d[\d\s\u202f\u00a0]*) relus? (après un|sur) arrêt brutal/, { timeout: 30_000 });
    await page.goto(groupUrl('suite', 'invoice-batcher', 'members'));
    await expect.poll(() => page.getByTestId('group-chain').locator('a[href*="/b/"]').count()).toBeGreaterThan(1);
    await page.goto(groupUrl('suite', 'invoice-batcher', 'members', { sub: 'balance' }));
    await expect(page.getByTestId('group-brokers-phrase')).toHaveText(/^\s*(Partitions servies par )?\d+ brokers, /);
    expect(await page.getByTestId('group-brokers-link').count()).toBeGreaterThan(1);
    await expect(page.getByTestId('group-brokers-link').first()).toHaveAttribute('href', /\/b\/\d+/);
  });

  test('8c : le membre statique parti, nommé par son instance', async ({ page }) => {
    test.setTimeout(150_000);
    // The member is judged gone once its commits have been read for long enough: not at the first readings of a young server.
    const gone = async () => ((await (await page.request.get('/api/v1/clusters/suite/groups/stock-reconciler')).json()) as { static_gone?: { instance: string }[] }).static_gone ?? [];
    await expect.poll(async () => (await gone()).length, { timeout: 60_000, intervals: [1000] }).toBeGreaterThan(0);
    await page.goto('/c/suite/g/stock-reconciler?view=description');
    // 0.59: the banner is an advice of « Que faire ? »; it names the instance that is gone.
    await expect(page.getByTestId('group-advice-do-staticGone')).toContainText((await gone())[0].instance, { timeout: 30_000 });
  });

  test('6 : la note d’assignor sur la liste des rééquilibrages', async ({ page }) => {
    await page.goto('/c/suite/g/carrier-sync?view=rebalances');
    await view(page, 'group-rebalances-view-table');
    // The note is told with a rebalance, on the right.
    await page.getByTestId('group-rebalance').first().click({ timeout: 30_000 });
    await expect(page.getByTestId('group-eager')).toHaveText(/^carrier-sync utilise range\s: chaque rééquilibrage arrête ses \d+ membres, (au moins )?\d+ fois en 24 h\. cooperative-sticky n’arrêterait/, { timeout: 30_000 });
  });

  test('6 : le problème eager_rebalances de l’accueil nomme carrier-sync et mène à ses rééquilibrages', async ({ page }) => {
    await page.goto('/c/suite');
    // 0.59: the problems are in the column of the map, the lesser ones folded.
    await problems(page, 'eager_rebalances');
    const card = page.getByTestId('issue-eager_rebalances');
    await expect(card).toBeVisible();
    // 0.59: the line counts; chosen, it lists its objects, each name leading to its rebalances.
    await card.click();
    const link = page.getByTestId('issues-panel').getByRole('link', { name: /^carrier-sync/ });
    await expect(link).toBeVisible();
    await link.click();
    await expect(page).toHaveURL(/\/g\/carrier-sync\?.*view=activity/);
    // The activity opens on the drawing; the note on the assignor is told with a rebalance.
    await view(page, 'group-rebalances-view-table');
    await page.getByTestId('group-rebalance').first().click({ timeout: 30_000 });
    await expect(page.getByTestId('group-eager')).toBeVisible({ timeout: 30_000 });
  });
});

test.describe('frise', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('8b : les positions effacées de billing-archive, posées sur les courbes et listées dessous', async ({ page }) => {
    await page.goto('/c/suite/g/billing-archive?view=activity&win=7d');
    // 0.59: the erasure is a mark of the drawing, told in the column once chosen; the table of the tab lists it.
    const mark = page.getByTestId('history-rung').and(page.getByRole('button', { name: /Positions expirées\s: / })).first();
    await mark.click({ timeout: 30_000 });
    await expect(page.getByTestId('group-moment-sentence')).toHaveText(/^Positions expirées\s: /);
    await view(page, 'group-rebalances-view-table');
    const moments = page.locator('[data-testid="group-change"][data-type="offsets_removed"]');
    await expect(moments.first()).toContainText('Positions expirées : ');
    expect(await moments.count()).toBeLessThanOrEqual(10);
  });
});

test.describe('zoom', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('8h : au zoom d’un rack et d’une machine, les groupes touchés par ses brokers, avec le lien vers la liste filtrée', async ({ page }) => {
    await page.goto('/c/suite/rack/dc-a');
    const link = page.getByTestId('board-groups');
    // In the box of the links: the name of the list, those that are late, how many there are.
    await expect(link).toHaveText(/^\s*Consumer groups.*\d+\s*↗$/, { timeout: 30_000 });
    await expect(link).toHaveAttribute('href', /broker=\d+/);
    await link.click();
    await expect(page).toHaveURL(/tab=groups/);
    await expect(page).toHaveURL(/broker=\d+/);
    await page.goto('/c/suite/m/kafka-a');
    await expect(page.getByTestId('board-groups')).toHaveText(/^\s*Consumer groups.*\d+\s*↗$/, { timeout: 30_000 });
  });
});

test.describe('états', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  // As from every object, the list narrowed to it (and no longer the topology by broker, one axis further).
  test('le raccourci de la page du broker ouvre les consumer groups qui le lisent', async ({ page }) => {
    await page.goto('/c/suite/b/1');
    const link = page.getByTestId('broker-to-topology');
    await expect(link).toHaveAttribute('href', /tab=groups/, { timeout: 30_000 });
    await expect(link).toHaveAttribute('href', /[?&]broker=1(&|$)/);
    await link.click();
    await expect(page.getByTestId('critere')).toContainText('sur le broker 1');
  });

  test('8h : zoom sans groupe, puis lecture en échec : la ligne le dit, la carte reste', async ({ page }) => {
    await page.route('**/api/**/consumers/board?*broker=*', (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ total: 0, rows: [] }) }),
    );
    // The box of the links counts them by its own reading.
    await page.route(
      (u) => u.pathname === '/api/v1/clusters/suite/groups' && u.searchParams.has('broker'),
      (route) => route.fulfill({ json: { total: 0, items: [] } }),
    );
    await page.goto('/c/suite/rack/dc-a');
    const aside = page.getByTestId('board-aside');
    await expect(aside.getByText('Aucun consumer group ne lit de partition menée par ses brokers.')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('board-groups')).toHaveText(/^\s*Consumer groups\s*0\s*↗$/);
    await page.unroute('**/api/**/consumers/board?*broker=*');
    await page.route('**/api/**/consumers/board?*broker=*', (route) => route.fulfill({ status: 500, body: 'x' }));
    await page.goto('/c/suite/m/kafka-a');
    await expect(aside.getByText('Les consumer groups touchés par ses brokers n’ont pas pu être lus.')).toBeVisible({ timeout: 30_000 });
    // The rest of the page stays: the column still names the machine.
    await expect(aside.getByRole('heading', { name: 'kafka-a' })).toBeVisible();
  });
});

test.describe('problèmes', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('17 : neuf groupes sans coordinateur joignable, et la page de chacun existe et le dit', async ({ page }) => {
    test.setTimeout(240_000);
    let names: string[] = [];
    await expect
      .poll(
        async () => {
          const r = await page.request.get('/api/v1/clusters/suite/issues');
          const body = await r.json();
          const issue = (body.items ?? []).find((i: { kind: string }) => i.kind === 'group_coordinator_lost');
          names = (issue?.items ?? []).map((o: { name: string }) => o.name);
          return names.length;
        },
        { timeout: 120_000 },
      )
      .toBe(9);
    await page.goto('/c/suite');
    await problems(page, 'group_coordinator_lost');
    await expect(page.getByTestId('issue-group_coordinator_lost')).toBeVisible();
    const api = await page.request.get(`/api/v1/clusters/suite/groups/${encodeURIComponent(names[0])}`);
    expect(api.status(), await api.text()).toBe(200);
    await page.goto(`/c/suite/g/${encodeURIComponent(names[0])}`);
    await expect(page.getByTestId('group-coord-lost')).toContainText(/n’est plus listé depuis \d{2}:\d{2}/, { timeout: 30_000 });
    await expect(page.getByTestId('group-coord-lost')).toContainText('broker 3');
  });
});
