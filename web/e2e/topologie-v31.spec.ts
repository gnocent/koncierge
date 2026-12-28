import { test, expect } from '@playwright/test';
import { showColumns, view } from './frame-helpers';
import { login } from './helpers';
import { openFilters, groupUrl } from './conso-helpers';
import type { Balance } from '../src/lib/api';
import { assignParts, balanceCell, balanceFigures, leaderView, timeoutFigures } from '../src/lib/topology';
import { chosen } from './flow-panel';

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

  test('la durée d’affectation et les délais d’un membre', () => {
    expect(assignParts(14_000)).toEqual({ unit: 's', value: 14 });
    expect(assignParts(400)).toEqual({ unit: 'ms', value: 400 });
    expect(assignParts(2_340)).toEqual({ unit: 's', value: 2.3 });
    expect(timeoutFigures({ session_ms: 45_000, rebalance_ms: 1_800_000, rebalance_high: true })).toEqual({ session: 45_000, rebalance: 1_800_000, sessionHigh: false, rebalanceHigh: true });
    expect(timeoutFigures({})).toBeUndefined();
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

    // The star and its box are gone: the coordinator is a row of the detail; the crown is on the leader among its members.
    await page.goto('/c/topologie/flow?group=orders-enricher&view=physical&members=1');
    await expect(chosen(page)).toContainText(new RegExp(`Coordinateur\\s*broker ${coordinators[0].id.replace('b:', '')}`));
    await expect(chosen(page).getByTestId('flow-member').getByRole('img', { name: /leader/i })).toHaveCount(1);
  });
});

test.describe('machines', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('les machines marchent sans filtre : l’adresse partagée par 37 membres dit la racine de leurs client.id', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology&pick=10.20.2.99');
    await expect(page).toHaveURL(/by=host/);
    await expect(page.getByTestId('groups-by-host')).toHaveAttribute('aria-pressed', 'true');
    const panel = page.getByTestId('topo-panel');
    await expect(panel).toContainText('37');
    await expect(panel.getByTestId('topo-panel-clients')).toContainText('livraisons-sync');
  });

  test('une ancienne adresse de la topologie ouvre l’axe Machine ; un tri du tableau ouvre le Tableau', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=topology&tsort=members&group_by=16');
    await expect(page).toHaveURL(/by=host/);
    await expect(page).not.toHaveURL(/tsort=|group_by=/);
    await page.goto('/c/topologie/org?tab=groups&as=topology&sort=lag');
    await expect(page.getByTestId('org-groups')).toBeVisible();
  });
});

test.describe('panneau d’une adresse', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('choisir une machine ouvre ses groupes avec le nombre de membres ici, le leader et les raccourcis', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&by=host&lu=host:10.20.2.99');
    const panel = page.getByTestId('topo-panel');
    await expect(panel).toHaveAttribute('data-host', '10.20.2.99');
    // A line of the box of links, at the foot of the column, per consumer group; its bubble says how many members are here.
    const around = page.getByTestId('around');
    const row = around.locator('a.line:not(.more)');
    await expect(row).toHaveCount(1);
    await expect(row).toContainText('livraisons-sync');
    await expect(row).toHaveAttribute('aria-description', /37 membres sur 37 ici/);
    // The shortcuts: the groups of the machine in the table, filtered by it; the physical flow of its first group.
    await expect(around.getByTestId('topo-panel-table')).toHaveAttribute('href', /host=10\.20\.2\.99/);
    await expect(around.getByTestId('topo-panel-flow')).toHaveAttribute('href', /view=physical/);
    // The leader of orders-enricher is on one of its three machines: the line « Leader » of that machine names it.
    await page.goto('/c/topologie/org?tab=groups&by=host&lu=host:10.10.1.22');
    await expect(page.getByTestId('topo-panel-leaders')).toHaveAttribute('aria-description', /orders-enricher/);
    await page.getByTestId('topo-panel-close').click();
    // The machine is let go; one that the drawing folds gives its place back to the list of the fold.
    await expect(page.getByTestId('topo-panel')).toHaveCount(0);
    await expect(page).not.toHaveURL(/lu=host/);
  });
});

test.describe('brokers', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('chaque broker dit ce qu’il coordonne, les partitions de __consumer_offsets qu’il mène et ses validations', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&by=broker&lu=broker:7');
    const panel = page.getByTestId('topo-panel');
    await expect(panel).toHaveAttribute('data-broker', '7');
    // Broker 7 leads 9 of the 50 partitions of __consumer_offsets; payments-ledger commits at every message through it.
    await expect(panel).toContainText('9');
    await expect(panel.getByTestId('topo-panel-writers')).toContainText('payments-ledger');
    await expect(panel.getByTestId('topo-panel-writers')).toContainText('validations par seconde pour');
    await expect(panel.getByTestId('topo-panel-exposed')).toBeVisible();
    // The shortcuts filter the table of the groups by the broker.
    await expect(panel.getByTestId('topo-panel-coordinated-link')).toHaveAttribute('href', /coordinator=7/);
    await expect(page.getByTestId('around').getByTestId('topo-panel-exposed-link')).toHaveAttribute('href', /broker=7/);
    await expect(page.getByTestId('around').getByTestId('topo-panel-broker')).toHaveAttribute('href', /\/b\/7/);
  });
});

test.describe('tableau', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('la colonne Coordinateur : un clic pose la puce ; la puce s’efface ; la répartition est dite dans sa colonne', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=table');
    await showColumns(page, 'org-groups', 'coordinator', 'balance');
    const row = page.locator('tr', { hasText: 'payments-ledger' }).first();
    await expect(row.getByTestId('org-group-coordinator')).toContainText('b7');
    await row.getByTestId('org-group-coordinator').click();
    await expect(page).toHaveURL(/coordinator=7/);
    await expect(page.getByTestId('critere')).toContainText('coordonnés par le broker 7');
    const rows = page.getByTestId('org-groups').locator('tbody tr');
    expect(await rows.count()).toBeGreaterThan(0);
    for (const co of await page.getByTestId('org-group-coordinator').all()) await expect(co).toContainText('b7');
    await page.getByTestId('critere-off-coordinator').click();
    await expect(page).not.toHaveURL(/coordinator=/);
    // orders-enricher: 3 members for 4 partitions, the busiest at ×1,5.
    await expect(page.locator('tr', { hasText: 'orders-enricher' }).first()).toContainText(/mal partagée · ×1,[45]/);
    await expect(page.locator('tr', { hasText: 'notifications-dispatcher' }).first()).toContainText('6 membres sans partition');
  });

  test('les puces machine, sous-réseau et broker viennent de l’adresse ; le bloc Répartition filtre', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&as=table&host=10.20.2.99');
    await expect(page.getByTestId('critere')).toContainText('sur la machine 10.20.2.99');
    await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(1);
    await page.goto('/c/topologie/org?tab=groups&as=table&net=' + encodeURIComponent('10.20.2.0/24'));
    await expect(page.getByTestId('critere')).toContainText('du sous-réseau 10.20.2.0/24');
    await page.goto('/c/topologie/org?tab=groups&as=table&broker=7,8');
    await expect(page.getByTestId('critere')).toContainText('sur les brokers 7, 8');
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
    await expect(co).toContainText('coordinateur');
    await expect(co.getByTestId('group-coordinator-name')).toContainText(/broker \d+/);
    await expect(co.getByTestId('group-coordinator-link')).toHaveAttribute('href', /\/b\/\d+/);
    await expect(co.getByTestId('group-coordinator-topology')).toHaveAttribute('href', /by=broker&lu=broker(%3A|:)\d+/);
    const lead = page.getByTestId('group-role-leader');
    await expect(lead).toHaveAttribute('data-kind', 'member');
    // 0.59: the leader is named by its member in the drawing, cut in the middle where the room is short; the crown beside it says it whole.
    await expect(page.getByTestId('group-leader-name')).toHaveText(/^enricher-\d+$/);
    await expect(lead).toContainText('orders-enricher');
    await expect(lead.getByTestId('group-leader-note')).toContainText('a réparti les partitions en 14 s');
    // 14 s to compute the assignment: past 10 s it is underlined.
    await expect(page.getByTestId('group-assign-slow')).toContainText('14 s');
  });

  test('le protocole consumer n’a pas de leader (le broker calcule) ; un groupe share n’a pas de case Leader', async ({ page }) => {
    await page.goto('/c/topologie/g/inventory-sync?view=description');
    await expect(page.getByTestId('group-role-leader')).toHaveAttribute('data-kind', 'consumer');
    await expect(page.getByTestId('group-leader-none')).toHaveText('Aucun');
    await expect(page.getByTestId('group-leader-note')).toContainText('KIP-848');
    // A share group has no Description: its coordinator is said at the head of its Activity, with the way to the broker.
    await page.goto('/c/topologie/g/mail-queue');
    await expect(page.getByRole('link', { name: /coordonné par le broker \d+/ })).toHaveAttribute('href', /\/b\/\d+/);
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
    await expect(page.getByTestId('group-leader-unknown')).toHaveText('leader inconnu');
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
    // The bubble of the pill is its title.
    await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /par le leader \(orders-enricher/);
  });
});

test.describe('répartition', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('le problème des membres qui se partagent mal les partitions : le facteur, la cause et le remède sont dits sur l’accueil', async ({ page }) => {
    // The home is the map: with a broker chosen, « Ailleurs » brings back the list of the problems.
    await page.goto('/c/topologie');
    await page.getByTestId('board-elsewhere').click();
    const panel = page.getByTestId('issues-panel');
    await expect(panel).toBeVisible();
    const problem = panel.getByTestId('issue-members_unbalanced');
    if (!(await problem.isVisible())) await panel.getByTestId('issues-lesser').click();
    await problem.click();
    await expect(panel).toContainText('fois sa part · le découpage ne permet pas mieux');
    await panel.getByTestId('issue-ask').click();
    await expect(panel).toContainText('Changer d’assignor ou le nombre d’instances');
  });

  test('orders-enricher : 4 partitions pour 3 membres, la cause est le découpage, pas l’assignor ; les options d’égalité sont dites', async ({ page }) => {
    await page.goto(groupUrl('topologie', 'orders-enricher', 'members', { sub: 'balance' }));
    await expect(page.getByTestId('group-members-verdict')).toContainText('de plus que sa part');
    const todo = page.getByTestId('group-advice-do-evenShare');
    await expect(todo).toContainText('4 partitions ne se partagent pas également entre 3 membres');
    await expect(todo).toContainText('6 partitions sur le topic commandes');
    await expect(page.getByTestId('side-detail').locator('a[href*="/t/commandes"]').first()).toBeVisible();
    // The table by machine: a row per member, and the mark of the fair share on each of its bars of partitions and of rate.
    await expect(page.getByTestId('balance-member')).toHaveCount(3);
    for (const k of ['partitions', 'rate']) await expect(page.getByTestId(`balance-bar-${k}`).locator('.fair')).toHaveCount(3);
    // One bar goes beyond its share, on the drawing.
    await page.getByTestId('group-sub-chain').click();
    await expect(page.getByTestId('group-chain').locator('path.hook')).toHaveCount(1);
  });

  test('12 membres pour 6 partitions : six n’ont rien à lire ; un groupe équilibré le dit en une ligne', async ({ page }) => {
    await page.goto(groupUrl('topologie', 'notifications-dispatcher', 'members', { sub: 'balance' }));
    await page.getByTestId('group-members-verdict').hover();
    await expect(page.locator('#tip-bubble')).toContainText('6 membres sur 12 n’ont aucune partition');
    await page.goto(groupUrl('topologie', 'edge-gateway', 'members', { sub: 'balance' }));
    await expect(page.getByTestId('group-members-verdict')).toContainText('Travail bien partagé');
    await expect(page.getByTestId('group-members-verdict')).toHaveAttribute('data-niveau', 'ok');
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
    await expect(page.getByTestId('group-chain').locator('a[href*="/b/"]').first()).toHaveAttribute('href', /\/b\/\d+/);
  });

  test('la preuve « partition chaude » nomme le membre qui la tient, sa machine et son rack, avec le chemin vers « Par machine »', async ({ page }) => {
    // The partition 2 of commandes is made hot in the answer of the server: the verdict, and the position that goes with it.
    let holder = { client_id: '', client_host: '', rack: '' };
    await page.route(/\/api\/v1\/clusters\/topologie\/groups\/orders-enricher(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const position = (body.positions as { topic: string; partition: number; member?: string; lag?: number; behind?: number }[]).find((p) => p.topic === 'commandes' && p.partition === 2)!;
      Object.assign(position, { lag: 15_500, behind: 3_600_000 });
      holder = (body.group.members as { id: string; client_id: string; client_host: string; rack: string }[]).find((m) => m.id === position.member)!;
      body.summary.verdict = { name: 'hot_partition', proofs: [{ code: 'hot_partition', text: '', values: { topic: 'commandes', partition: 2, lag: 15_500, member: position.member, client_id: holder.client_id, host: holder.client_host, rack: holder.rack } }] };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topologie/g/orders-enricher?view=topics');
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-partition', '2');
    // The member is named without what all the names share.
    const named = (await page.getByTestId('group-part-sheet-holder').innerText()).split('\n').at(-1)!.trim();
    expect(named.length).toBeGreaterThan(0);
    expect(holder.client_id.endsWith(named), `${named} ends ${holder.client_id}`).toBe(true);
    await expect(page.getByTestId('group-part-sheet-machine')).toContainText(holder.client_host);
    // Its rack is a value of the axis by rack of the clients, its machine one of the axis by machine.
    for (const [by, value] of [['client_rack', holder.rack], ['host', holder.client_host]]) {
      await page.goto(`/c/topologie/g/orders-enricher?view=topics&by=${by}`);
      await expect(page.locator(`[data-testid="group-lag-value"][data-key="${value}"]`)).toHaveCount(1);
    }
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
    const lines = page.getByTestId('group-rebalance');
    await expect(lines).toHaveCount(3);
    const body = page.getByTestId('group-rebalance-body');
    const assign = body.getByTestId('group-rebalance-assign');
    // The length that existed is told in its own column.
    await expect(page.getByTestId('group-rebalance-took').first()).toContainText('22 s');
    await lines.nth(0).click();
    // The leader is named without what the names of the members share.
    await expect(body).toContainText('Répartie par enricher-1');
    await expect(assign).toContainText('14 s');
    await expect(assign).toHaveAttribute('data-slow', 'true');
    await lines.nth(1).click();
    await expect(assign).toContainText('400 ms');
    await expect(assign).toHaveAttribute('data-slow', 'false');
    await lines.nth(2).click();
    // Neither the leader nor the time of the assignment is known: two dashes, never 0.
    await expect(assign).toHaveText('–');
    await expect(body).not.toContainText(/Répartie par (orders-)?enricher-1/);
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

  test('un filtre sans résultat le dit et s’efface', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&by=host&type=share&balance=unbalanced');
    await expect(page.getByTestId('groups-empty')).toBeVisible();
    await page.getByTestId('groups-empty-clear').click();
    await expect(page).not.toHaveURL(/balance=/);
    await expect(page.getByTestId('groups-empty')).toHaveCount(0);
  });

  test('l’adresse que 37 membres partagent est dite probablement un relais ; les noms longs tiennent dans la page', async ({ page }) => {
    await page.goto('/c/topologie/org?tab=groups&by=host&lu=host:10.20.2.99');
    await expect(page.getByTestId('topo-panel-shared')).toContainText('37');
    const wide = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
    expect(wide).toBe(false);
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
    await showColumns(page, 'org-groups', 'coordinator');
    await expect(page.locator('tr', { hasText: 'orders-enricher' }).first().getByTestId('org-group-coordinator-unreachable')).toBeVisible();
  });

  test('l’échec de la lecture : la dernière vue reste', async ({ page }) => {
    let fail = false;
    await page.route(/\/api\/v1\/clusters\/topologie\/consumers\/board/, async (route) => (fail ? route.fulfill({ status: 500, json: { error: 'down' } }) : route.continue()));
    await page.goto('/c/topologie/org?tab=groups');
    await expect(page.getByTestId('groups-row').first()).toBeVisible();
    fail = true;
    await expect(page.getByTestId('org-list-retry')).toBeVisible({ timeout: 40_000 });
    await expect(page.getByTestId('groups-row').first()).toBeVisible();
  });
});
