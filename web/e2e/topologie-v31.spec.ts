import { test, expect } from '@playwright/test';
import { view } from './frame-helpers';
import { login } from './helpers';
import { openFilters, groupUrl } from './conso-helpers';
import type { Balance } from '../src/lib/api';
import { assignParts, balanceCell, balanceFigures, leaderView, netBlocks, timeoutFigures } from '../src/lib/topology';

// Lot B3 of v31: the topology of the consumers, the coordinator and the leader, the share of the load between the members. One `describe` per
// step of the interface. The cluster `topologie` (the preset of the same name, serve.sh).

test.describe('fonctions', () => {
  // orders-enricher: 3 members for 4 partitions of 300 msg/s (figure 4a).
  const orders: Balance = {
    state: 'unbalanced',
    members: [
      { id: 'm1', partitions: 2, rate: 600, x: 1.5 },
      { id: 'm2', partitions: 1, rate: 300, x: 0.75 },
      { id: 'm3', partitions: 1, rate: 300, x: 0.75 },
    ],
    fair_rate: 400,
    worst_x: 1.5,
    best_x: 1.5,
    cause: 'partitions',
    even: { partitions: 6, members: [2, 4] },
  };

  test('la répartition d’orders-enricher : le pire membre, la part équitable, la cause et les options', () => {
    const f = balanceFigures(orders)!;
    expect(f.unbalanced).toBe(true);
    expect(f.worst?.id).toBe('m1');
    expect(f.partitions).toBe(4);
    expect(f.cause).toBe('partitions');
    expect(f.even).toEqual({ partitions: 6, members: [2, 4] });
    // The bars are rates, the busiest makes the full bar and the dash of the fair share is at 400/600.
    expect(f.measured).toBe(true);
    expect(f.bars.map((b) => Math.round(b.pct))).toEqual([100, 50, 50]);
    expect(Math.round(f.fairPct ?? 0)).toBe(67);
    expect(f.bars.filter((b) => b.worst).map((b) => b.id)).toEqual(['m1']);
  });

  test('6 membres sans partition sur 12 (figure 4b) ; sans débit, des partitions ; sans membre, rien', () => {
    const idle: Balance = { state: 'idle', idle: 6, members: Array.from({ length: 12 }, (_, i) => ({ id: `m${i}`, partitions: i < 6 ? 1 : 0, rate: i < 6 ? 5 : 0, x: i < 6 ? 2 : 0 })), fair_rate: 2.5 };
    const f = balanceFigures(idle)!;
    expect([f.unbalanced, f.idle, f.members, f.partitions]).toEqual([false, 6, 12, 6]);
    const u = balanceFigures({ state: 'unmeasured', members: [{ id: 'a', partitions: 3 }, { id: 'b', partitions: 1 }] })!;
    expect(u.measured).toBe(false);
    expect(u.fairPct).toBeUndefined();
    expect(u.bars.map((b) => b.pct)).toEqual([100, 33.33333333333333]);
    expect(balanceFigures({ state: 'no_member' })).toBeUndefined();
    expect(balanceFigures({ state: 'not_applicable' })).toBeUndefined();
    expect(balanceFigures(undefined)).toBeUndefined();
  });

  test('la case du tableau et le leader : classique, consumer, share, inconnu', () => {
    expect(balanceCell('unbalanced', 1.5, 0)).toEqual({ code: 'unbalanced', x: 1.5, idle: 0 });
    expect(balanceCell('idle', undefined, 6)).toEqual({ code: 'idle', idle: 6 });
    expect(balanceCell('no_member').code).toBe('none');
    const coordinator = { id: 7, coordinated: 41 };
    expect(leaderView({ coordinator, leader: { member: 'm1', client_id: 'orders-enricher-1', host: '10.20.3.14', assign_ms: 14_000, from: 'stream' } }).kind).toBe('member');
    expect(leaderView({ coordinator, leader_reason: 'consumer' }).kind).toBe('consumer');
    expect(leaderView({ coordinator, leader_reason: 'none' }).kind).toBe('hidden');
    expect(leaderView({ coordinator, leader_reason: 'no_stream' })).toEqual({ kind: 'unknown', reason: 'no_stream' });
  });

  test('la durée d’affectation, les délais d’un membre et les cartes par sous-réseau', () => {
    expect(assignParts(14_000)).toEqual({ unit: 's', value: 14 });
    expect(assignParts(400)).toEqual({ unit: 'ms', value: 400 });
    expect(assignParts(2_340)).toEqual({ unit: 's', value: 2.3 });
    expect(timeoutFigures({ session_ms: 45_000, rebalance_ms: 1_800_000, rebalance_high: true })).toEqual({ session: 45_000, rebalance: 1_800_000, sessionHigh: false, rebalanceHigh: true });
    expect(timeoutFigures({})).toBeUndefined();
    const host = (h: string, net: string, act = 0) => ({ host: h, net, members: 1, groups: 1, topics: 1, lag: 0, lag_known: true, read_rate: 0, rate_known: true, leaders: 0, idle_members: 0, states: {}, classes: act ? { act } : {}, client_roots: [] });
    const hosts = [host('10.20.3.1', '10.20.3.0/24', 1), host('2a01::1', ''), host('10.40.7.3', '10.40.7.0/24'), host('10.20.3.2', '10.20.3.0/24')];
    const nets = [{ net: '', hosts: 1, members: 1, groups: 1, classes: {} }, { net: '10.20.3.0/24', hosts: 2, members: 2, groups: 2, classes: {} }, { net: '10.40.7.0/24', hosts: 1, members: 1, groups: 1, classes: {} }];
    const blocks = netBlocks(nets, hosts, 1);
    // The sub-networks in the order of their first machine, the addresses that are no IP address last; one card shown, one folded.
    expect(blocks.map((b) => b.net?.net)).toEqual(['10.20.3.0/24', '10.40.7.0/24', '']);
    expect(blocks[0].hosts.length).toBe(1);
    expect(blocks[0].more).toBe(1);
    expect(blocks[0].moreCalm).toBe(true);
  });
});

test.describe('flux', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('le flux physique d’un groupe marque son coordinateur (étoile) et son leader (couronne) ; un rack compte les groupes de ses brokers', async ({ page }) => {
    // The route says it: one broker is the coordinator of orders-enricher, one member its leader (the second of its three).
    const body = await (await page.request.get('/api/v1/clusters/topologie/flow?group=orders-enricher&view=physical&members=1')).json();
    const coordinators = (body.brokers as { id: string; coordinator?: boolean }[]).filter((b) => b.coordinator);
    const leaders = (body.members as { id: string; leader?: boolean }[]).filter((m) => m.leader);
    expect(coordinators).toHaveLength(1);
    expect(leaders).toHaveLength(1);
    // The cluster level has racks: they count the groups of the flow that their brokers coordinate.
    const cluster = await (await page.request.get('/api/v1/clusters/topologie/flow?view=physical')).json();
    const counted = (cluster.brokers as { coordinates?: number }[]).reduce((n, b) => n + (b.coordinates ?? 0), 0);
    expect(counted).toBeGreaterThan(0);

    await page.goto('/c/topologie/flow?group=orders-enricher&view=physical&members=1');
    await expect(page.getByTestId(`flow-coordinator-${coordinators[0].id}`)).toContainText('coordinateur');
    await expect(page.getByTestId(`flow-leader-${leaders[0].id}`)).toContainText('leader');
    await expect(page.getByTestId('flow-coordinator-icon')).toHaveCount(1);
    await expect(page.getByTestId('flow-leader-icon')).toHaveCount(1);
  });
});

test.describe('machines', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('la topologie marche sans filtre : des sous-réseaux, des cartes par adresse, la racine des client.id, l’adresse partagée par 37 membres', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology');
    await expect(page.getByTestId('org-as-topology')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('topo-nets')).toBeVisible();
    // The sub-networks of the preset, as /24; the addresses that are no IPv4 address go under « Autres adresses ».
    for (const net of ['10.10.1.0/24', '10.10.2.0/24', '10.20.1.0/24', '10.20.2.0/24', '172.16.4.0/24']) await expect(page.getByTestId(`topo-net-${net}`)).toBeVisible();
    // The address that 37 members share: one card, 37 members, the root of their client.id under it.
    const shared = page.getByTestId('topo-host-10.20.2.99');
    await expect(shared).toContainText('37');
    await expect(shared).toContainText('livraisons-sync');
    // The leader of orders-enricher is on a machine of 10.10.1.x: its card carries a crown.
    await expect(page.getByTestId('topo-host-10.10.1.22').getByTestId('topo-host-leaders')).toBeVisible();
    await expect(page.getByTestId('topo-summary')).toContainText('adresses');
  });

  test('regrouper par /16 et trier par membres restent en Topologie ; un tri du tableau ouvre le Tableau', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology&tsort=members&group_by=16');
    await expect(page.getByTestId('topo')).toBeVisible();
    await expect(page.getByTestId('org-as-topology')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('topo-net-10.20.0.0/16')).toBeVisible();
    // Sorted by members: the shared address, with 37, comes first of its sub-network.
    await expect(page.getByTestId('topo-net-10.20.0.0/16').locator('[data-testid^="topo-host-1"]').first()).toHaveAttribute('data-host', '10.20.2.99');
    await page.goto('/c/topologie/org?tab=groups&as=topology&sort=lag');
    await expect(page.getByTestId('org-groups')).toBeVisible();
    await expect(page.getByTestId('topo')).toHaveCount(0);
  });

  test('regrouper par « Aucun » : une seule liste d’adresses', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology&group_by=0');
    await expect(page.getByTestId('topo-nets').locator('section')).toHaveCount(1);
  });
});

test.describe('panneau d’une adresse', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('choisir une carte ouvre ses groupes avec le nombre de membres ici, le leader et les raccourcis', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology');
    await page.getByTestId('topo-host-10.20.2.99').click();
    const panel = page.getByTestId('topo-panel');
    await expect(panel).toHaveAttribute('data-host', '10.20.2.99');
    await expect(page).toHaveURL(/pick=10\.20\.2\.99/);
    const row = panel.getByTestId('topo-panel-group');
    await expect(row).toHaveCount(1);
    await expect(row).toContainText('livraisons-sync');
    await expect(row).toContainText('37 membres sur 37 ici');
    // The shortcuts: the groups of the machine in the table, filtered by it; the physical flow of its first group.
    await expect(panel.getByTestId('topo-panel-table')).toHaveAttribute('href', /host=10\.20\.2\.99/);
    await expect(panel.getByTestId('topo-panel-flow')).toHaveAttribute('href', /view=physical/);
    // The leader of orders-enricher is on one of its three machines: the crown is on the row of that machine.
    await page.getByTestId('topo-host-10.10.1.22').getByTestId('topo-host-leaders').click();
    await expect(page.getByTestId('topo-panel-crown').first()).toBeVisible();
    await page.getByTestId('topo-panel-close').click();
    await expect(page.getByTestId('topo-panel')).toHaveCount(0);
  });
});

test.describe('brokers', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('chaque broker dit ce qu’il coordonne, les partitions de __consumer_offsets qu’il mène et ses validations ; le plus chargé est repérable', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology&side=brokers');
    await expect(page.getByTestId('topo-racks')).toBeVisible();
    // Broker 7 leads 9 of the 50 partitions of __consumer_offsets; payments-ledger commits at every message through it.
    const b7 = page.getByTestId('topo-broker-7');
    await expect(b7).toContainText('9 / 50');
    await expect(b7).toContainText('Coordonne');
    await expect(b7.getByTestId('topo-broker-offsets')).toBeVisible();
    await b7.click();
    const panel = page.getByTestId('topo-panel');
    await expect(panel).toHaveAttribute('data-broker', '7');
    await expect(panel.getByTestId('topo-panel-writers')).toContainText('payments-ledger');
    await expect(panel.getByTestId('topo-panel-writers')).toContainText('validations par seconde pour');
    await expect(panel.getByTestId('topo-panel-exposed')).toBeVisible();
    // The shortcuts filter the table of the groups by the broker.
    await expect(panel.getByTestId('topo-panel-coordinated-link')).toHaveAttribute('href', /coordinator=7/);
    await expect(panel.getByTestId('topo-panel-exposed-link')).toHaveAttribute('href', /broker=7/);
    await expect(panel.getByTestId('topo-panel-broker')).toHaveAttribute('href', /\/b\/7/);
  });

  test('le broker mis de côté se dit injoignable sur sa carte', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology&side=brokers');
    await expect(page.getByTestId('topo-broker-11').getByTestId('topo-broker-unreachable')).toBeVisible({ timeout: 40_000 });
  });
});

test.describe('tableau', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('la colonne Coordinateur : un clic pose la puce ; la puce s’efface ; la répartition est dite dans sa colonne', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=table');
    const row = page.locator('tr', { hasText: 'payments-ledger' }).first();
    await expect(row.getByTestId('org-group-coordinator')).toContainText('b7');
    await row.getByTestId('org-group-coordinator').click();
    await expect(page).toHaveURL(/coordinator=7/);
    await expect(page.getByTestId('org-chip-coordinator')).toContainText('Coordonné par le broker 7');
    const rows = page.getByTestId('org-groups').locator('tbody tr');
    expect(await rows.count()).toBeGreaterThan(0);
    for (const co of await page.getByTestId('org-group-coordinator').all()) await expect(co).toContainText('b7');
    await page.getByTestId('org-chip-coordinator-remove').click();
    await expect(page).not.toHaveURL(/coordinator=/);
    // orders-enricher: 3 members for 4 partitions, the busiest at ×1,5.
    await expect(page.locator('tr', { hasText: 'orders-enricher' }).first()).toContainText(/déséquilibrée · ×1,[45]/);
    await expect(page.locator('tr', { hasText: 'notifications-dispatcher' }).first()).toContainText('6 membres sans partition');
  });

  test('les puces machine, sous-réseau et broker viennent de l’adresse ; le bloc Répartition filtre', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=table&host=10.20.2.99');
    await expect(page.getByTestId('org-chip-host')).toContainText('Machine : 10.20.2.99');
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(1);
    await page.goto('/c/topologie/org?tab=groups&as=table&net=' + encodeURIComponent('10.20.2.0/24'));
    await expect(page.getByTestId('org-chip-net')).toContainText('Sous-réseau : 10.20.2.0/24');
    await page.goto('/c/topologie/org?tab=groups&as=table&broker=7,8');
    await expect(page.getByTestId('org-chip-broker')).toContainText('Exposé aux brokers 7, 8');
    // A value the server would refuse is left out of the request: the list still answers.
    await page.goto('/c/topologie/org?tab=groups&as=table&coordinator=x&net=abc&broker=1;2&balance=nope');
    await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toBeVisible();
    await page.goto('/c/topologie/org?tab=groups&as=table');
    await openFilters(page);
    await page.getByTestId('org-balance-unbalanced').click();
    await expect(page).toHaveURL(/balance=unbalanced/);
    await expect(page.locator('tr', { hasText: 'orders-enricher' }).first()).toBeVisible();
    await expect(page.locator('tr', { hasText: 'edge-gateway' })).toHaveCount(0);
  });
});

test.describe('rôles', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('un groupe classique dit son coordinateur (un broker) et son leader (un membre) avec la durée de l’affectation', async ({ page }) => {
    await page.goto('/c/topologie/g/orders-enricher?view=description');
    const co = page.getByTestId('group-role-coordinator');
    await expect(co).toContainText('Coordinateur');
    await expect(co.getByTestId('group-coordinator-name')).toContainText(/broker \d+/);
    await expect(co.getByTestId('group-coordinator-link')).toHaveAttribute('href', /\/b\/\d+/);
    await expect(co.getByTestId('group-coordinator-topology')).toHaveAttribute('href', /side=brokers/);
    const lead = page.getByTestId('group-role-leader');
    await expect(lead).toHaveAttribute('data-kind', 'member');
    await expect(lead.getByTestId('group-leader-name')).toContainText('orders-enricher');
    // 14 s to compute the assignment: past 10 s it is underlined.
    await expect(lead.getByTestId('group-assign-slow')).toContainText('14 s');
    await expect(lead.getByTestId('group-leader-note')).toContainText('A calculé l’affectation en 14 s');
  });

  test('le protocole consumer n’a pas de leader (le broker calcule) ; un groupe share n’a pas de case Leader', async ({ page }) => {
    await page.goto('/c/topologie/g/inventory-sync?view=description');
    await expect(page.getByTestId('group-role-leader')).toHaveAttribute('data-kind', 'consumer');
    await expect(page.getByTestId('group-leader-none')).toHaveText('Aucun');
    await expect(page.getByTestId('group-leader-note')).toContainText('KIP-848');
    await page.goto('/c/topologie/g/mail-queue');
    await expect(page.getByTestId('group-role-coordinator')).toBeVisible();
    await expect(page.getByTestId('group-role-leader')).toHaveCount(0);
  });

  test('le flux de __consumer_offsets non lu : le leader est inconnu, avec sa raison et le lien vers les droits', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/topologie\/groups\/orders-enricher(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      delete body.roles.leader;
      body.roles.leader_reason = 'no_stream';
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topologie/g/orders-enricher?view=description');
    await expect(page.getByTestId('group-leader-unknown')).toHaveText('Inconnu');
    await expect(page.getByTestId('group-leader-note')).toContainText('__consumer_offsets');
    await expect(page.getByTestId('group-leader-rights')).toHaveCount(0);
  });

  test('la bulle de l’état dit quoi faire ; CompletingRebalance nomme le leader quand la page le connaît', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/topologie\/groups\/orders-enricher(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.summary.state = 'CompletingRebalance';
      body.group.state = 'CompletingRebalance';
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topologie/g/orders-enricher');
    await page.getByTestId('group-state').hover();
    await expect(page.locator('.tip-bubble')).toContainText('par le leader (orders-enricher');
  });
});

test.describe('répartition', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('le problème des membres qui se partagent mal les partitions : le facteur, la cause et le remède sont dits sur l’accueil', async ({ page }) => {
    await page.goto('/c/topologie');
    const problem = page.getByTestId('issue-members_unbalanced');
    await problem.click();
    await expect(page.getByTestId('issue-unbalanced-line').first()).toContainText('fois sa part · le découpage ne permet pas mieux');
    await page.locator(`[data-testid="issue-ask"][data-issue="${await problem.getAttribute('data-issue')}"]`).click();
    await expect(page.getByTestId('issues-panel')).toContainText('Changer d’assignor ou le nombre d’instances');
  });

  test('orders-enricher : 4 partitions pour 3 membres, la cause est le découpage, pas l’assignor ; les options d’égalité sont dites', async ({ page }) => {
    await page.goto(groupUrl('topologie', 'orders-enricher', 'members', { sub: 'balance' }));
    const banner = page.getByTestId('group-balance-banner');
    await expect(banner).toContainText('Répartition entre membres déséquilibrée');
    await expect(page.getByTestId('group-balance-head')).toContainText('fois sa part équitable');
    await expect(page.getByTestId('group-balance-cause')).toContainText('4 partitions ne se répartissent pas également entre 3 membres');
    await expect(page.getByTestId('group-balance-cause')).toContainText('pas un défaut de l’assignor');
    await expect(page.getByTestId('group-balance-even')).toContainText('6 partitions sur le topic commandes');
    await expect(page.getByTestId('group-balance-topic')).toHaveAttribute('href', /\/t\/commandes/);
    // 0.57: the bars are those of the table by machine: a row per member, the rate bar of the busiest in the warning colour, and the dash of the fair share on each.
    await expect(page.getByTestId('balance-member')).toHaveCount(3);
    await expect(page.locator('[data-testid="balance-bar-rate"] i.hi')).toHaveCount(1);
    for (const k of ['partitions', 'rate', 'lag']) await expect(page.getByTestId(`balance-bar-${k}`).locator('.fair')).toHaveCount(3);
  });

  test('12 membres pour 6 partitions : six n’ont rien à lire ; un groupe équilibré le dit en une ligne', async ({ page }) => {
    await page.goto(groupUrl('topologie', 'notifications-dispatcher', 'members', { sub: 'balance' }));
    await expect(page.getByTestId('group-balance-idle')).toContainText('6 membres sur 12 n’ont aucune partition');
    await page.goto(groupUrl('topologie', 'edge-gateway', 'members', { sub: 'balance' }));
    await expect(page.getByTestId('group-balance-ok')).toBeVisible();
    await expect(page.getByTestId('group-balance-banner')).toHaveCount(0);
  });
});

test.describe('membres', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('un délai de rééquilibrage de 30 min est souligné et dit ce qu’il coûte ; le leader porte la couronne ; chaque partition mène à son broker', async ({ page }) => {
    // 0.57: the facts of a member (delays, crown) are in its sheet, opened by a click on its row of the balance table.
    const sheetOf = async (i: number) => {
      const row = page.getByTestId('balance-member').nth(i);
      const id = (await row.getAttribute('data-member'))!;
      await row.click();
      const sheet = page.locator(`[data-testid="group-member-sheet"][data-member="${id}"]`);
      await expect(sheet).toBeVisible();
      return sheet;
    };
    await page.goto('/c/topologie/g/report-builder?view=members&sub=balance');
    const rows = page.getByTestId('balance-member');
    await expect(rows.first()).toBeVisible();
    let found = false;
    for (let i = 0, n = await rows.count(); i < n && !found; i++) {
      const sheet = await sheetOf(i);
      const long = sheet.getByTestId('group-member-rebalance');
      if ((await long.count()) === 0 || (await long.getAttribute('data-high')) !== 'true') continue;
      found = true;
      await expect(long).toContainText('rééquilibrage 30 min');
      await expect(sheet.getByTestId('group-member-session')).toContainText('session 90 s');
      await expect(sheet.getByTestId('group-member-session')).toHaveAttribute('data-high', 'true');
      await long.hover();
      await expect(page.locator('.tip-bubble')).toContainText('peut durer jusqu’à 30 min');
    }
    expect(found).toBe(true);
    await page.goto('/c/topologie/g/orders-enricher?view=members&sub=balance');
    await expect(rows.first()).toBeVisible();
    let crowns = 0;
    for (let i = 0, n = await rows.count(); i < n; i++) crowns += await (await sheetOf(i)).getByTestId('group-member-leader').count();
    expect(crowns).toBe(1);
    // Each partition leads to its leader broker: the last column of the chain.
    await page.goto('/c/topologie/g/orders-enricher?view=members&sub=chain');
    await expect(page.getByTestId('group-chain')).toBeVisible();
    await expect(page.locator('[data-testid="group-chain-node"][data-col="broker"] a').first()).toHaveAttribute('href', /\/b\/\d+/);
  });

  test('la preuve « partition chaude » nomme le membre qui la tient, sa machine et son rack, avec le chemin vers « Par machine »', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/topologie\/groups\/orders-enricher(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.summary.verdict = {
        name: 'hot_partition',
        proofs: [{ code: 'hot_partition', text: '', values: { topic: 'commandes', partition: 2, lag: 15500, total: 18900, share: 82, partitions: 4, member: 'm-1', client_id: 'orders-enricher-2', host: '10.10.1.22', rack: 'dc2' } }],
      };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topologie/g/orders-enricher?view=topics');
    await expect(page.getByTestId('group-verdict-holder')).toContainText('Elle est lue par orders-enricher-2 sur 10.10.1.22 (rack dc2)');
    await expect(page.getByTestId('group-verdict-holder-link')).toHaveAttribute('href', /sub=machines/);
  });
});

test.describe('rééquilibrages', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('chaque rééquilibrage lu dans le flux dit son leader et le temps de l’affectation, dans un élément à part ; au-delà de 10 s il est souligné', async ({ page }) => {
    // The events of the group, completed here with what the simulator needs time to write: a rebalance with its leader and its assignment, and one read before the stream told them.
    const now = Date.now();
    const event = (id: number, ago: number, details: Record<string, unknown>) => ({ id, ts_lo: now - ago, ts_hi: now - ago, type: 'group_rebalanced', severity: 'info', subject: 'orders-enricher', details: { generation: id, previous_generation: id - 1, joined: ['m'], left: [], duration_ms: 22_000, ...details } });
    await page.route(/\/api\/v1\/clusters\/topologie\/events\?.*group_rebalanced.*/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = [event(900, 3_600_000, { leader: 'orders-enricher-1', leader_member: 'm1', leader_host: '10.10.1.21', assign_ms: 14_000 }), event(899, 7_200_000, { leader: 'orders-enricher-1', leader_host: '10.10.1.21', assign_ms: 400 }), event(898, 10_800_000, {})];
      body.total = 3;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topologie/g/orders-enricher?view=rebalances');
    await view(page, 'group-rebalances-view-table');
    const lines = page.getByTestId('group-rebalance-assign');
    await expect(lines).toHaveCount(3);
    await expect(lines.nth(0)).toContainText('leader orders-enricher-1 (10.10.1.21) · affectation 14 s');
    await expect(lines.nth(0)).toHaveAttribute('data-slow', 'true');
    await expect(lines.nth(1)).toContainText('affectation 400 ms');
    await expect(lines.nth(1)).toHaveAttribute('data-slow', 'false');
    await expect(lines.nth(2)).toContainText('leader inconnu · affectation inconnue');
    // The length that existed is left alone, in its own element.
    await expect(page.getByTestId('group-rebalance-took').first()).toContainText('durée 22 s');
  });
});

test.describe('états', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  const answering = async (page: import('@playwright/test').Page, pattern: RegExp, patch: (b: Record<string, any>) => void) => {
    await page.route(pattern, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      patch(body);
      await route.fulfill({ response: res, json: body });
    });
  };
  const TOPOLOGY = /\/api\/v1\/clusters\/topologie\/consumers\/topology\?.*/;

  test('aucun membre connecté : la vue le dit et renvoie au tableau', async ({ page }) => {
    await answering(page, TOPOLOGY, (b) => Object.assign(b, { hosts: [], nets: [], hosts_total: 0, no_member_groups: 5 }));
    await page.goto('/c/topologie/org?tab=groups&as=topology');
    await expect(page.getByTestId('topo-empty-members')).toContainText('Aucun consumer group n’a de membre connecté');
    await expect(page.getByTestId('topo-empty-members')).toContainText('Les 5 consumer groups sans membre restent dans la vue Tableau');
  });

  test('un filtre sans résultat le dit et s’efface', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology&type=share&balance=unbalanced');
    await expect(page.getByTestId('topo-empty-filtered')).toContainText('Aucune machine ne porte de consumer group avec ces filtres');
    await page.getByTestId('topo-empty-clear').click();
    await expect(page).not.toHaveURL(/balance=/);
    await expect(page.getByTestId('topo-nets')).toBeVisible();
  });

  test('l’adresse que 37 membres partagent est dite probablement un relais ; les noms longs tiennent dans la page', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology');
    await expect(page.getByTestId('topo-state-shared').first()).toContainText('Les 37 membres de 1 consumer group arrivent de la même adresse 10.20.2.99');
    await expect(page.getByTestId('topo-host-10.20.2.99').getByTestId('topo-host-shared')).toBeVisible();
    // The address that is no IPv4 one, and the name of 80 characters of the group, do not widen the page.
    await expect(page.getByTestId('topo-host-fd00:10:5::17')).toBeVisible();
    const wide = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
    expect(wide).toBe(false);
  });

  test('un relevé ancien, des droits qui manquent, une date passée : chacun est dit, rien n’est extrapolé', async ({ page }) => {
    // The reading and the counts now come with the topology itself (no second request to the list).
    await answering(page, TOPOLOGY, (b) => {
      b.now = (b.offsets_at ?? Date.now()) + 12 * 60_000;
      b.undescribed = 7;
      b.live = false;
    });
    await page.goto('/c/topologie/org?tab=groups&as=topology');
    await expect(page.getByTestId('topo-state-stale')).toContainText('le cluster ne répond plus depuis 12 min');
    await expect(page.getByTestId('topo-state-rights')).toContainText('Les membres de 7 consumer groups ne sont pas lisibles');
    await expect(page.getByTestId('topo-state-date')).toContainText('ne sont données qu’en direct');
  });

  test('un coordinateur injoignable est dit sur la page du groupe et dans le tableau', async ({ page }) => {
    await answering(page, /\/api\/v1\/clusters\/topologie\/groups\/orders-enricher(\?.*)?$/, (b) => {
      b.roles.coordinator.unreachable = true;
    });
    await page.goto('/c/topologie/g/orders-enricher?view=description');
    await expect(page.getByTestId('group-coordinator-unreachable')).toContainText('injoignable');
    await expect(page.getByTestId('group-role-coordinator')).toContainText('peuvent manquer au relevé');
    await page.unroute(/\/api\/v1\/clusters\/topologie\/groups\/orders-enricher(\?.*)?$/);
    await answering(page, /\/api\/v1\/clusters\/topologie\/groups\?.*/, (b) => {
      for (const g of b.items ?? []) if (g.name === 'orders-enricher') g.coordinator_unreachable = true;
    });
    await page.goto('/c/topologie/org?tab=groups&as=table');
    await expect(page.locator('tr', { hasText: 'orders-enricher' }).first().getByTestId('org-group-coordinator-unreachable')).toBeVisible();
  });

  test('l’échec de la lecture : la dernière vue reste, grisée', async ({ page }) => {
    let fail = false;
    await page.route(TOPOLOGY, async (route) => (fail ? route.fulfill({ status: 500, json: { error: 'down' } }) : route.continue()));
    await page.goto('/c/topologie/org?tab=groups&as=topology');
    await expect(page.getByTestId('topo-nets')).toBeVisible();
    fail = true;
    await page.getByTestId('topo-sort-members').click();
    await expect(page.getByTestId('topo-failed')).toBeVisible({ timeout: 20_000 });
    await expect(page.getByTestId('topo-nets')).toBeVisible();
  });
});
