import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { eventsList } from './exploitation-helpers';
import { groupUrl } from './conso-helpers';
import { view } from './frame-helpers';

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
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('les positions effacées : un libellé, une phrase par cause, un trait sur celles qui ne sont pas anodines', async ({ page }) => {
    await page.goto('/c/suite/events?win=7d&types=offsets_removed');
    await eventsList(page);
    const lines = page.locator('[data-testid="events-line"][data-type="offsets_removed"]');
    await expect(lines.first()).toBeVisible({ timeout: 30_000 });
    expect(await lines.count()).toBeGreaterThanOrEqual(2);
    const billing = lines.filter({ hasText: 'billing-archive' });
    await expect(billing).toHaveCount(1);
    // The brokers of the preset say offsets.retention.minutes (12 h): the positions of billing-archive, empty for 18 h, expired.
    await expect(billing.getByTestId('events-sentence')).toHaveText(/^Positions expirées : /);
    // nightly-export, empty too, left the list with its positions (Kafka forgot the group): its date of emptiness is kept, expired.
    const vanished = lines.filter({ hasText: 'nightly-export' });
    await expect(vanished).toHaveCount(1);
    await expect(vanished.getByTestId('events-sentence')).toHaveText(/^Positions expirées : /);
    // Those of ledger-replayer, empty for half an hour only, are not provable: the sentence says so instead of choosing one.
    const ledger = lines.filter({ hasText: 'ledger-replayer' });
    await expect(ledger).toHaveCount(1);
    await expect(ledger.getByTestId('events-sentence')).toHaveText(/rien ne permet de trancher$/);
    await expect(ledger.getByTestId('events-sentence')).toHaveClass(/flag/);
  });

  test('les positions expirées : le journal d’audit dit « par Kafka », les autres restent « auteur inconnu »', async ({ page }) => {
    await page.goto('/audit?cluster=suite');
    await view(page, 'audit-view-table');
    const rows = page.locator('[data-testid="audit-change"][data-action="change.offsets_removed"]');
    const billing = rows.filter({ hasText: 'billing-archive' });
    await expect(billing).toHaveCount(1, { timeout: 30_000 });
    await expect(billing.getByTestId('audit-change-kafka')).toHaveText('par Kafka');
    // Those of ledger-replayer cannot be proved either way: no author is claimed.
    const ledger = rows.filter({ hasText: 'ledger-replayer' });
    await expect(ledger).toHaveCount(1);
    await expect(ledger.getByTestId('audit-change-kafka')).toHaveCount(0);
  });
});

test.describe('page', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('8d et 8i : la phrase de retraitement et les brokers qui mènent ses partitions', async ({ page }) => {
    await page.goto(groupUrl('suite', 'invoice-batcher', 'description'));
    await expect(page.getByTestId('group-reprocess')).toHaveText(/^Le consumer group valide toutes les .+ : un arrêt brutal lui fait relire environ [\d\s\u202f\u00a0]+ messages\.$/, { timeout: 30_000 });
    await page.goto(groupUrl('suite', 'invoice-batcher', 'members'));
    await expect(page.getByTestId('group-brokers-phrase')).toHaveText(/^\s*Ses partitions sont menées par \d+ brokers/);
    expect(await page.getByTestId('group-brokers-row').count()).toBeGreaterThan(1);
    await expect(page.getByTestId('group-brokers-link').first()).toHaveAttribute('href', /\/b\/\d+/);
  });

  test('8c : le membre statique parti, avec l’heure où sa place expire', async ({ page }) => {
    await page.goto('/c/suite/g/stock-reconciler?view=description');
    await expect(page.getByTestId('group-static-gone')).toHaveText(/^Membre statique parti : .+ ne valide plus depuis .+ mais garde ses \d+ partitions\. .+ au plus tôt vers \d{2}:\d{2} : aucun rééquilibrage ne viendra avant\.$/, { timeout: 30_000 });
  });

  test('6 : la note d’assignor sur la liste des rééquilibrages', async ({ page }) => {
    await page.goto('/c/suite/g/carrier-sync?view=rebalances');
    await view(page, 'group-rebalances-view-table');
    await expect(page.getByTestId('group-eager')).toHaveText(/^carrier-sync utilise range : chaque rééquilibrage arrête ses \d+ membres, (au moins )?\d+ fois en 24 h\. cooperative-sticky n’arrêterait/, { timeout: 30_000 });
  });

  test('6 : le problème eager_rebalances de l’accueil nomme carrier-sync et mène à ses rééquilibrages', async ({ page }) => {
    await page.goto('/c/suite');
    const card = page.getByTestId('issue-eager_rebalances');
    await expect(card).toBeVisible({ timeout: 60_000 });
    await expect(card).toContainText('carrier-sync');
    // One group: the line leads to its rebalances.
    await card.click();
    await expect(page).toHaveURL(/\/g\/carrier-sync\?.*view=activity/);
    // The activity opens on the ribbon; the note on the assignor is on the table of the rebalances.
    await view(page, 'group-rebalances-view-table');
    await expect(page.getByTestId('group-eager')).toBeVisible({ timeout: 30_000 });
  });
});

test.describe('frise', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('8b : les positions effacées de billing-archive, posées sur les courbes et listées dessous', async ({ page }) => {
    await page.goto('/c/suite/g/billing-archive?view=history&win=7d');
    const moments = page.getByTestId('group-moment');
    await expect(moments.first()).toBeVisible({ timeout: 30_000 });
    expect(await moments.count()).toBeLessThanOrEqual(10);
    await expect(moments.first().getByTestId('group-moment-sentence')).toHaveText(/^Positions expirées : /);
  });
});

test.describe('zoom', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('8h : au zoom d’un rack et d’une machine, les groupes touchés par ses brokers, avec le lien vers la liste filtrée', async ({ page }) => {
    await page.goto('/c/suite/rack/dc-a');
    const sentence = page.getByTestId('zoom-groups-sentence');
    await expect(sentence).toHaveText(/^Consumer groups touchés par ses brokers : \d+/, { timeout: 30_000 });
    const link = page.getByTestId('zoom-groups-link');
    await expect(link).toHaveAttribute('href', /broker=\d+/);
    await link.click();
    await expect(page).toHaveURL(/tab=groups/);
    await expect(page).toHaveURL(/broker=\d+/);
    await page.goto('/c/suite/m/kafka-a');
    await expect(page.getByTestId('zoom-groups')).toBeVisible();
    await expect(page.getByTestId('zoom-groups-sentence')).toHaveText(/^Consumer groups touchés par ses brokers : \d+/, { timeout: 30_000 });
  });
});

test.describe('états', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('le raccourci de la page du broker ouvre la topologie des brokers sur lui', async ({ page }) => {
    await page.goto('/c/suite/b/1');
    const link = page.getByTestId('broker-to-topology');
    await expect(link).toHaveAttribute('href', /as=topology/, { timeout: 30_000 });
    await expect(link).toHaveAttribute('href', /side=brokers/);
    await expect(link).toHaveAttribute('href', /pick=1/);
    await link.click();
    await expect(page.getByTestId('topo-panel')).toBeVisible();
  });

  test('8h : zoom sans groupe, puis lecture en échec : la ligne le dit, la carte reste', async ({ page }) => {
    await page.route('**/api/**/groups?*broker=*', (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ total: 0, items: [], counts: { class: {} } }) }),
    );
    await page.goto('/c/suite/rack/dc-a');
    await expect(page.getByTestId('zoom-groups-none')).toHaveText('Aucun consumer group ne lit de partition menée par ses brokers.', { timeout: 30_000 });
    await page.unroute('**/api/**/groups?*broker=*');
    await page.route('**/api/**/groups?*broker=*', (route) => route.fulfill({ status: 500, body: 'x' }));
    await page.goto('/c/suite/m/kafka-a');
    await expect(page.getByTestId('zoom-groups-failed')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('zoom-groups')).toBeVisible();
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
    await expect(page.getByTestId('issue-group_coordinator_lost')).toBeVisible({ timeout: 30_000 });
    const api = await page.request.get(`/api/v1/clusters/suite/groups/${encodeURIComponent(names[0])}`);
    expect(api.status(), await api.text()).toBe(200);
    await page.goto(`/c/suite/g/${encodeURIComponent(names[0])}`);
    await expect(page.getByTestId('group-coord-lost')).toContainText(/n’est plus listé depuis \d{2}:\d{2}/, { timeout: 30_000 });
    await expect(page.getByTestId('group-coord-lost')).toContainText('broker 3');
  });
});
