import { test, expect, type Locator, type Page } from '@playwright/test';
import type { GroupClients, GroupHolders } from '../src/lib/api';
import { login, shownTime } from './helpers';
import { dateWords } from '../src/lib/dateWords';
import type { ConsumerTopology, GroupDetail } from '../src/lib/api';
import { clientsFigures, holdKind, holdersByMember, hostNewSince, namesBeyond } from '../src/lib/groupClients';

/** A sentence and its dates as the screen writes them: the date takes the words of the sentence (its own unit test is dateWords). */
const worded = (text: string, ...at: number[]): string => {
  const [a, b] = at.map((ms) => shownTime(ms));
  return dateWords(text.replace('{a}', a).replace('{b}', b ?? ''), { a, b: b ?? '' }, 'fr');
};

// Lot B3c of v33: the clients told new or gone, the new addresses, "held since". One `describe` per step of the interface. The cluster
// `clients` (the preset of the same name, serve.sh, ten days of readings seeded by web/e2e/seed). The functions are played in Node on fixed
// instants: no clock, no server.

const NOW = Date.UTC(2026, 10, 30, 12, 0, 0);

// 0.57: what a member tells (its marks, its « held since ») is in its sheet, in the column on the right, opened by a click on its row of the
// balance table (`view=messages` opens that table). Runs `fn` on the sheet of each member in turn, one click each.
async function eachMember(page: Page, fn: (sheet: Locator, id: string) => Promise<void>): Promise<void> {
  const ids = await page.getByTestId('balance-member').evaluateAll((els) => els.map((e) => e.getAttribute('data-member')!));
  for (const id of ids) {
    await page.locator(`[data-testid="balance-member"][data-member="${id}"]`).click();
    const sheet = page.locator(`[data-testid="group-member-sheet"][data-member="${id}"]`);
    await expect(sheet).toBeVisible();
    await fn(sheet, id);
  }
}

test.describe('fonctions', () => {
  test('un groupe lu : les noms nouveaux et partis, les comptes entiers au-delà des 20 noms', () => {
    const c: GroupClients = { new: ['a-4', 'a-5'], new_total: 23, gone: ['a-1'], gone_total: 1, since_ms: NOW - 864e5, ready_ms: NOW - 1 };
    const f = clientsFigures(c, NOW)!;
    expect([f.newNames.length, f.newTotal, f.goneTotal, f.quiet]).toEqual([2, 23, 1, false]);
    expect(namesBeyond(f.newNames, f.newTotal)).toBe(21);
    expect(f.newFrom).toBeUndefined();
  });

  test('moins de 24 h de suivi et fenêtre d’un démarrage : les dates à venir sont dites, celles passées non', () => {
    const f = clientsFigures({ since_ms: NOW - 36e5, ready_ms: NOW + 36e5, gone_from_ms: NOW + 72e5 }, NOW)!;
    expect([f.newFrom, f.goneFrom, f.quiet]).toEqual([NOW + 36e5, NOW + 72e5, false]);
    expect(clientsFigures({ since_ms: NOW - 9e8, ready_ms: NOW - 5, gone_from_ms: NOW - 5 }, NOW)!.quiet).toBe(true);
  });

  test('non lu ou noms changeants : aucun nom, et « non lu » ne se confond pas avec « rien »', () => {
    const u = clientsFigures({ new: ['x'], new_total: 1, unread: true, since_ms: NOW - 9e8 }, NOW)!;
    expect([u.unread, u.newNames, u.newTotal, u.quiet]).toEqual([true, [], 0, false]);
    const ch = clientsFigures({ churning: true, new: ['y'], new_total: 12, since_ms: NOW - 9e8 }, NOW)!;
    expect([ch.churning, ch.newNames, ch.quiet]).toEqual([true, [], false]);
    expect(clientsFigures(undefined, NOW)).toBeUndefined();
  });

  test('l’adresse nouvelle se lit sur la carte', () => {
    expect(hostNewSince({ seen: { new_since: NOW - 72e5 } })).toBe(NOW - 72e5);
    expect(hostNewSince({})).toBeUndefined();
  });

  test('tenue depuis : repliée par membre, le plus chargé d’abord ; exacte, « au moins » ou « vers »', () => {
    const h: GroupHolders = {
      from: NOW - 7 * 864e5,
      holders: [
        { topic: 't', partition: 1, member: 'm-b', since: NOW - 5e6, exact: true },
        { topic: 't', partition: 7, member: 'm-a', instance: 'w-4', since: NOW - 3e6, at_least: true },
        { topic: 't', partition: 3, member: 'm-a2', instance: 'w-4', since: NOW - 9e6 },
      ],
    };
    const by = holdersByMember(h);
    expect(by.map((m) => [m.instance ?? m.member, m.partitions.map((p) => p.partition)])).toEqual([['w-4', [3, 7]], ['m-b', [1]]]);
    expect([by[0].since, by[0].atLeast, by[1].atLeast]).toEqual([NOW - 9e6, true, false]);
    expect(h.holders.map(holdKind)).toEqual(['since', 'atLeast', 'toward']);
    expect(holdersByMember(undefined)).toEqual([]);
  });
});

// 0.59: a `group_clients_changed` event is a line of the table of the « Activité » tab of a consumer group.
const clientLines = (page: Page) => page.locator('[data-testid="group-change"][data-type="group_clients_changed"]');

// The sentence of an event is read from the page for an event of the server of which one field is changed (never an event written whole).
// The page cannot be played in Node (the words use runes), so the test of the pure function is this one, outside the captures.
test.describe('phrases des mouvements', () => {
  type Ev = { type: string; ts_lo: number; ts_hi: number; details: Record<string, unknown> };
  const said = async (page: import('@playwright/test').Page, group: string, change: (e: Ev) => void) => {
    await page.route(/\/events\?.*group_clients_changed/, async (route) => {
      const res = await route.fetch();
      const body = (await res.json()) as { items: Ev[] | null };
      for (const e of body.items ?? []) change(e);
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(`/c/clients/g/${group}?view=activity&rbview=table&win=7d`);
    // 0.59: the movements are lines of the table of « Activité », the latest first; the sentence of one is read on the right once it is chosen.
    await clientLines(page).first().click();
    return page.getByTestId('group-moment-clients');
  };
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('nouveaux bornés par un seul relevé : coïncide avec un déploiement', async ({ page }) => {
    const line = await said(page, 'checkout-api', (e) => { e.details.one_reading = true; e.ts_lo = e.ts_hi - 9e5; });
    await expect(line).toHaveText(/^2 membres avec un client\.id jamais vu\s: coïncide avec un déploiement$/);
  });
  test('nouveaux sans one_reading : « entre » deux relevés, jamais « coïncide »', async ({ page }) => {
    const line = await said(page, 'checkout-api', (e) => { delete e.details.one_reading; e.ts_lo = e.ts_hi - 72e5; });
    await expect(line).toHaveText(/^2 membres avec un client\.id jamais vu \((entre (le \d\d\/\d\d à )?\d\d:\d\d et (le \d\d\/\d\d à )?\d\d:\d\d|le \d\d\/\d\d entre \d\d:\d\d et \d\d:\d\d)\)$/);
  });
  test('nouveaux dont la borne basse vaut 0 : aucune date', async ({ page }) => {
    const line = await said(page, 'checkout-api', (e) => { delete e.details.one_reading; e.ts_lo = 0; });
    await expect(line).toHaveText(/^2 membres avec un client\.id jamais vu$/);
  });
  test('partis : « constaté à », jamais « entre » ni « coïncide », même avec one_reading et une borne basse', async ({ page }) => {
    const line = await said(page, 'report-builder', (e) => { e.details.one_reading = true; e.ts_lo = e.ts_hi - 72e5; });
    await expect(line).toHaveText(/^2 membres partis après (\d+ à )?\d+ (jours?|heures?|min) \(constaté (à|le \d\d\/\d\d à) \d\d:\d\d\)$/);
  });
});

test.describe('topologie', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('contrôle sur le vrai serveur : report-builder a 2 membres et checkout-api 5', async ({ page }) => {
    for (const [name, members] of [['report-builder', 2], ['checkout-api', 5]] as const) {
      const r = await page.request.get(`/api/v1/clusters/clients/groups/${name}`);
      expect(r.ok()).toBe(true);
      const g = (await r.json()) as GroupDetail;
      expect(g.summary.members, name).toBe(members);
    }
  });

  test('la carte porte « nouvelle adresse depuis » exactement pour les adresses que le serveur dit nouvelles, avec son heure', async ({ page }) => {
    const r = await page.request.get('/api/v1/clusters/clients/consumers/topology');
    const topo = (await r.json()) as ConsumerTopology;
    const hosts = topo.hosts ?? [];
    expect(hosts.length).toBeGreaterThan(0);
    // The follow has begun (ten days of readings) and, the server having just started, "gone" is not told yet: a date ahead, not a guess.
    expect(topo.since_ms).toBeGreaterThan(0);
    await page.goto(`/c/clients/org?tab=groups&by=host&lu=host:${hosts[0].host}`);
    await expect(page.getByTestId('topo-panel')).toBeVisible();
    // No address is new in the state this server starts in: the badge is then on no card; with one, its time is the one of the reply.
    for (const h of hosts) {
      await page.goto(`/c/clients/org?tab=groups&by=host&lu=host:${h.host}`);
      await expect(page.getByTestId('topo-panel')).toHaveAttribute('data-host', h.host);
      const badge = page.getByTestId('topo-panel-new');
      if (h.seen?.new_since) await expect(badge).toHaveText(worded('nouvelle adresse depuis {a}', h.seen.new_since));
      else await expect(badge).toHaveCount(0);
    }
  });

  test('sous la vue : les adresses disparues, ou la date à partir de laquelle elles se diront, lues de la réponse du serveur', async ({ page }) => {
    const r = await page.request.get('/api/v1/clusters/clients/consumers/topology');
    const topo = (await r.json()) as ConsumerTopology;
    // The clock of the page is fixed at the instant the test compares with: the page and the test judge « ahead of now » by the same time.
    const now = Date.now();
    await page.clock.setFixedTime(now);
    await page.goto('/c/clients/org?tab=groups&by=host');
    const follow = page.getByTestId('topo-follow');
    await expect(follow).toBeVisible();
    const gone = topo.gone_hosts ?? [];
    await expect(page.getByTestId('topo-gone-host')).toHaveCount(gone.length);
    if (topo.gone_from_ms && topo.gone_from_ms > now) {
      await expect(page.getByTestId('topo-follow-goneFrom')).toContainText(shownTime(topo.gone_from_ms).slice(-5)); // another day is said with its date before the hour
    } else {
      await expect(page.getByTestId('topo-follow-goneFrom')).toHaveCount(0);
    }
    // A reading that was not made says so; it never shows an empty list as « nothing ».
    await expect(page.getByTestId('topo-follow-unread')).toHaveCount(topo.unread ? 1 : 0);
  });

  test('les faits semés dans les 24 dernières heures sont montrés : 2 clients nouveaux dont une adresse neuve, 2 partis et leur machine', async ({ page }) => {
    const group = async (name: string) => ((await (await page.request.get(`/api/v1/clusters/clients/groups/${name}`)).json()) as GroupDetail).clients;
    const checkout = await group('checkout-api');
    expect([...(checkout?.new ?? [])].sort()).toEqual(['checkout-api-4', 'checkout-api-5']);
    expect(checkout?.new_total).toBe(2);
    const report = await group('report-builder');
    expect([...(report?.gone ?? [])].sort()).toEqual(['report-builder-3', 'report-builder-4']);
    expect(report?.gone_total).toBe(2);
    const topo = (await (await page.request.get('/api/v1/clusters/clients/consumers/topology')).json()) as ConsumerTopology;
    // The member that arrived on a fourth machine: that address is new; the machine of the two names gone is gone.
    expect((topo.hosts ?? []).filter((h) => h.seen?.new_since).map((h) => h.host)).toEqual(['10.30.1.13']);
    expect((topo.gone_hosts ?? []).map((h) => h.host)).toEqual(['10.30.2.12']);
    await page.goto('/c/clients/org?tab=groups&by=host&lu=host:10.30.1.13');
    await expect(page.getByTestId('topo-panel-new')).toContainText('nouvelle adresse depuis');
    await page.goto('/c/clients/org?tab=groups&by=host');
    await expect(page.getByTestId('topo-gone-host')).toHaveCount(1);
    await expect(page.getByTestId('topo-gone-host')).toHaveAttribute('data-host', '10.30.2.12');
  });
});

test.describe('membres', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('checkout-api : les deux membres au client.id jamais vu portent la marque, et le groupe les nomme', async ({ page }) => {
    await page.goto('/c/clients/g/checkout-api?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(5);
    for (const [n, isNew] of [[3, false], [4, true], [5, true]] as const) {
      // The row is named by the label of the member; its client id is in the bubble of the name.
      await page.getByTestId('balance-member').filter({ has: page.locator(`[title^="checkout-api-${n}"]`) }).locator('td').first().click();
      const sheet = page.getByTestId('group-member-sheet');
      await expect(sheet.getByTestId('group-member-sheet-client')).toHaveText(`checkout-api-${n}`);
      await expect(sheet.getByTestId('group-member-new')).toHaveCount(isNew ? 1 : 0);
    }
    // v34 C3a.12: the facts about the clients are a line of the summary, not of the members.
    await page.goto('/c/clients/g/checkout-api?view=description');
    await expect(page.getByTestId('group-clients-new')).toContainText('2 membres avec un client.id jamais vu');
    await expect(page.getByTestId('group-clients-new-name')).toHaveText(['checkout-api-4', 'checkout-api-5']);
  });

  test('les noms au-delà de ceux listés se comptent : « et 1 autre », « et 3 autres »', async ({ page }) => {
    const real = (await (await page.request.get('/api/v1/clusters/clients/groups/checkout-api')).json()) as GroupDetail;
    const listed = real.clients?.new?.length ?? 0;
    expect(listed).toBeGreaterThan(0);
    for (const [extra, said] of [[1, 'et 1 autre'], [3, 'et 3 autres']] as const) {
      await page.route(/\/groups\/checkout-api(\?.*)?$/, (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...real, clients: { ...real.clients, new_total: listed + extra } }) }));
      await page.goto('/c/clients/g/checkout-api?view=description');
      await expect(page.getByTestId('group-clients-new').locator('xpath=following-sibling::ul[1]').getByText(said, { exact: true })).toBeVisible();
      await page.unroute(/\/groups\/checkout-api(\?.*)?$/);
    }
  });

  test('report-builder : les deux membres partis sont nommés, sans marque sur ceux qui restent', async ({ page }) => {
    await page.goto('/c/clients/g/report-builder?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(2);
    await eachMember(page, async (sheet) => expect(sheet.getByTestId('group-member-new')).toHaveCount(0));
    await page.goto('/c/clients/g/report-builder?view=description'); // v34 C3a.12: the facts about the clients are a line of the summary
    await expect(page.getByTestId('group-clients-gone')).toContainText('2 membres partis');
    await expect(page.getByTestId('group-clients-gone-name')).toHaveText(['report-builder-3', 'report-builder-4']);
  });

  test('un groupe sans client nouveau ni parti ne les dit pas : inventory-sync', async ({ page }) => {
    await page.goto('/c/clients/g/inventory-sync?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(2);
    await expect(page.getByTestId('group-clients-new')).toHaveCount(0);
    await expect(page.getByTestId('group-clients-gone')).toHaveCount(0);
    await eachMember(page, async (sheet) => expect(sheet.getByTestId('group-member-new')).toHaveCount(0));
  });
});

test.describe('tenue', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  test('chaque membre qui tient des partitions porte sa tenue, repliée, avec une phrase par partition lue de la réponse', async ({ page }) => {
    const asked = page.waitForResponse((r) => r.url().includes('/groups/checkout-api/holders'));
    await page.goto('/c/clients/g/checkout-api?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(5);
    await page.getByTestId('balance-member').first().click(); // « Tenue depuis » is asked once a member is open
    const got = (await (await asked).json()) as GroupHolders;
    const by = holdersByMember(got);
    expect(by.length).toBeGreaterThan(0);
    const shown: (string | null)[][] = [];
    const sizes: number[] = [];
    let withHolds = 0;
    let first = true;
    for (const id of await page.getByTestId('balance-member').evaluateAll((els) => els.map((e) => e.getAttribute('data-member')!))) {
      if (!first) await page.locator(`[data-testid="balance-member"][data-member="${id}"]`).click();
      first = false;
      const sheet = page.locator(`[data-testid="group-member-sheet"][data-member="${id}"]`);
      await expect(sheet).toBeVisible();
      await expect(sheet.getByTestId('group-holds-failed')).toHaveCount(0);
      const hold = by.find((m) => m.member === id);
      const holds = sheet.getByTestId('group-member-holds');
      if (!hold) {
        await expect(holds).toHaveCount(0);
        continue;
      }
      withHolds++;
      await expect(holds).toHaveCount(1);
      await expect(sheet.getByTestId('group-member-hold').first()).toBeHidden(); // folded: the phrases are inside
      await sheet.getByTestId('group-member-holds-summary').click();
      await expect(sheet.getByTestId('group-member-hold').first()).toBeVisible();
      shown.push(...(await sheet.getByTestId('group-member-hold').evaluateAll((els) => els.map((e) => [(e.textContent ?? '').split(/\s: /)[0], e.getAttribute('data-kind')]))));
      sizes.push(await sheet.getByTestId('group-member-hold').count());
    }
    expect(withHolds).toBe(by.length);
    // The phrases of the members are the partitions of the response, each held by one member only, with the date told the way the response says it.
    const expected = got.holders.map((h) => [`${h.topic} p${h.partition}`, holdKind(h)]);
    expect(new Set(expected.map((e) => e[0])).size).toBe(got.holders.length);
    expect(shown.sort()).toEqual(expected.sort());
    expect(sizes.sort()).toEqual(by.map((m) => m.partitions.length).sort());
  });

  test('la partition reprise au dernier rééquilibrage le dit, et le résumé replié donne la reprise la plus récente', async ({ page }) => {
    const real = (await (await page.request.get('/api/v1/clusters/clients/groups/checkout-api/holders')).json()) as GroupHolders;
    const last = Math.max(...real.holders.map((h) => h.since));
    const resumed = real.holders.filter((h) => h.since === last).length;
    await page.route('**/groups/checkout-api/holders*', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...real, last_rebalance: last }) }));
    await page.goto('/c/clients/g/checkout-api?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(5);
    let marks = 0;
    let phrases = 0;
    let withHolds = 0;
    const holding = holdersByMember(real);
    await eachMember(page, async (sheet, id) => {
      const holds = sheet.getByTestId('group-member-holds');
      if (!holding.some((m) => m.member === id)) return expect(holds).toHaveCount(0);
      withHolds++;
      await expect(holds).toBeVisible();
      const resumedMark = sheet.getByTestId('group-member-resumed');
      marks += await resumedMark.count();
      if (await resumedMark.count()) await expect(resumedMark).toContainText('reprise la plus récente');
      await sheet.getByTestId('group-member-holds-summary').click();
      phrases += await sheet.getByTestId('group-hold-resumed').count();
    });
    expect(withHolds).toBeGreaterThan(0);
    expect(marks).toBe(holdersByMember(real).filter((m) => m.partitions.some((p) => p.since === last)).length);
    expect(marks).toBeGreaterThan(0);
    expect(phrases).toBe(resumed);
    await expect(page.getByTestId('group-hold-resumed').first()).toHaveText('(reprise au dernier rééquilibrage : un retard récent est attendu)');
  });

  test('lecture en échec : « non lue », jamais « jamais », et la liste des partitions reste', async ({ page }) => {
    await page.route('**/groups/checkout-api/holders*', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"x"}' }));
    await page.goto('/c/clients/g/checkout-api?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(5);
    await eachMember(page, async (sheet) => {
      await expect(sheet.getByTestId('group-holds-failed')).toHaveCount(1);
      await expect(sheet.getByTestId('group-member-holds')).toHaveCount(0);
    });
  });

  test('droit manquant : la réponse vide dit « non lu » et non « rien »', async ({ page }) => {
    await page.route('**/groups/checkout-api/holders*', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ holders: [], from: 0, unread: true }) }));
    await page.goto('/c/clients/g/checkout-api?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(5);
    await eachMember(page, async (sheet) => {
      await expect(sheet.getByTestId('group-holds-unread')).toHaveCount(1);
      await expect(sheet.getByTestId('group-member-holds')).toHaveCount(0);
    });
  });

  test('« Tenue depuis » n’est demandée que là où elle est montrée : la fiche d’un membre', async ({ page }) => {
    const asked: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/groups/checkout-api/holders')) asked.push(r.url());
    });
    await page.goto('/c/clients/g/checkout-api?view=members&sub=chain');
    await expect(page.getByTestId('group-chain')).toBeVisible();
    await page.waitForLoadState('networkidle');
    expect(asked).toEqual([]);
    // The balance asks it only once a member is open (its sheet shows it).
    await page.goto('/c/clients/g/checkout-api?view=members&sub=balance');
    await expect(page.getByTestId('balance-member')).toHaveCount(5);
    await page.waitForLoadState('networkidle');
    expect(asked).toEqual([]);
    await page.getByTestId('balance-member').first().click();
    await expect.poll(() => asked.length).toBeGreaterThan(0);
  });

  test('une lecture qui dépasse son délai est dite « non lue », l’horloge de la page avancée', async ({ page }) => {
    await page.clock.install();
    await page.route('**/groups/checkout-api/holders*', () => undefined);
    await page.goto('/c/clients/g/checkout-api?view=messages');
    await expect(page.getByTestId('balance-member')).toHaveCount(5);
    await page.getByTestId('balance-member').first().click();
    await expect(page.getByTestId('group-member-sheet')).toBeVisible();
    await expect(page.getByTestId('group-holds-failed')).toHaveCount(0);
    await page.clock.runFor(61_000);
    await expect(page.getByTestId('group-member-sheet').getByTestId('group-holds-failed')).toHaveCount(1);
  });
});

test.describe('frise', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1600, height: 900 });
    await login(page);
  });

  for (const name of ['checkout-api', 'report-builder']) {
    test(`${name} : les mouvements de clients sont listés dans le tableau de l’activité, lus des événements du serveur, sans cause affirmée`, async ({ page }) => {
      const asked = page.waitForResponse((r) => r.url().includes('/events?') && r.url().includes('group_clients_changed'));
      await page.goto(`/c/clients/g/${name}?view=activity&rbview=table&win=7d`);
      const got = ((await (await asked).json()) as { items: { type: string; ts_lo: number; ts_hi: number; details: { new_total?: number; gone_total?: number; gone_min_ms?: number; gone_max_ms?: number } }[] | null }).items ?? [];
      const told = got.filter((e) => e.type === 'group_clients_changed');
      expect(told.length).toBeGreaterThan(0);
      const lines = clientLines(page);
      await expect(lines).toHaveCount(told.length);
      // The sentence of the seeded event, as the server dates it: the new ones between the two readings, the gone ones seen at its date.
      const first = told[0];
      const sentence = name === 'checkout-api'
        ? worded('2 membres avec un client.id jamais vu (entre {a} et {b})', first.ts_lo, first.ts_hi)
        : new RegExp(`^2 membres partis après (\\d+ à )?\\d+ (jours?|heures?|min) \\(${worded('constaté à {a}', first.ts_hi)}\\)$`);
      if (name === 'report-builder') expect(first.details.gone_min_ms).toBeGreaterThan(0);
      // Whole in the line itself, and word for word on the right once the line is chosen.
      await expect(lines.first().getByRole('cell').nth(2)).toHaveText(sentence);
      await lines.first().click();
      await expect(page.getByTestId('group-moment-clients')).toHaveText(sentence);
    });
  }

  test('un groupe sans mouvement de clients : inventory-sync n’en liste aucun', async ({ page }) => {
    const asked = page.waitForResponse((r) => r.url().includes('/events?') && r.url().includes('group_clients_changed'));
    await page.goto('/c/clients/g/inventory-sync?view=activity&rbview=table&win=7d');
    await asked;
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible();
    await page.waitForLoadState('networkidle');
    await expect(page.getByTestId('group-clients-new')).toHaveCount(0);
    await expect(clientLines(page)).toHaveCount(0);
    await expect(page.getByTestId('group-moment-clients')).toHaveCount(0);
  });
});

// The states that get in the way. The response of the server is read and then changed in one place (the clients, the members), never written whole;
// the clock of the page is fixed, so that "from 15:00" does not depend on the hour of the run.
test.describe('états', () => {
  const FIXED = Date.UTC(2026, 10, 30, 12, 0, 0);
  const patch = async (page: import('@playwright/test').Page, group: string, change: (d: { at?: number; group: { members: unknown[] }; clients?: GroupClients }) => void) => {
    await page.route(new RegExp(`/groups/${group}(\\?|$)`), async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      change(body);
      await route.fulfill({ response: res, json: body });
    });
  };
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
  });

  test('nom très long : coupé à l’écran, entier à l’infobulle, la page ne déborde pas', async ({ page }) => {
    const long = `checkout-api-${'x'.repeat(240)}`;
    await patch(page, 'checkout-api', (d) => { d.clients = { new: [long], new_total: 1, since_ms: FIXED - 3 * 864e5 }; });
    await page.goto('/c/clients/g/checkout-api?view=description');
    const name = page.getByTestId('group-clients-new-name');
    await expect(name).toHaveCount(1);
    await expect(name).toHaveAttribute('title', long);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });

  test('groupe sans membre : les partis restent dits, aucune marque ni tenue', async ({ page }) => {
    await patch(page, 'checkout-api', (d) => { d.group.members = []; d.clients = { gone: ['checkout-api-1'], gone_total: 1, since_ms: FIXED - 3 * 864e5 }; });
    await page.goto('/c/clients/g/checkout-api?view=members&sub=balance');
    await expect(page.getByTestId('group-members-nobody')).toBeVisible();
    await expect(page.getByTestId('balance-member')).toHaveCount(0);
    await page.goto('/c/clients/g/checkout-api?view=description'); // v34 C3a.12: the facts about the clients are a line of the summary
    await expect(page.getByTestId('group-clients-gone')).toContainText('Un membre parti');
  });

  test('groupe non lu : aucun nom, et la phrase dit que cela ne veut pas dire « aucun »', async ({ page }) => {
    await patch(page, 'checkout-api', (d) => { d.clients = { new: ['checkout-api-4'], new_total: 1, unread: true, since_ms: FIXED - 3 * 864e5 }; });
    await page.goto('/c/clients/g/checkout-api?view=description');
    await expect(page.getByTestId('group-clients-unread')).toContainText('ce qui ne veut pas dire qu’il n’y en a pas');
    await expect(page.getByTestId('group-clients-new-name')).toHaveCount(0);
  });

  test('suivi pas encore prêt, horloge figée : la date à partir de laquelle les nouveaux se diront est celle de la réponse', async ({ page }) => {
    await page.clock.install({ time: FIXED });
    const ready = FIXED + 3 * 3600e3;
    const at = (ms: number) => shownTime(ms, false, 'fr-FR', FIXED); // the page lives at FIXED, not at the hour of the test
    await patch(page, 'checkout-api', (d) => { d.at = FIXED; d.clients = { since_ms: FIXED - 3600e3, ready_ms: ready, gone_from_ms: ready + 3600e3 }; });
    await page.goto('/c/clients/g/checkout-api?view=description');
    // Another day is said in a sentence, « le 30/11 à 23:00 » and « du 01/12 à 02:00 »: which it is depends on the zone of the suite.
    const since = (ms: number) => at(ms).replace(/^(\d\d\/\d\d) /, 'le $1 à ');
    const onward = (ms: number) => (/^\d\d\/\d\d /.test(at(ms)) ? at(ms).replace(/^(\d\d\/\d\d) /, 'du $1 à ') : `de ${at(ms)}`);
    await expect(page.getByTestId('group-clients-since')).toHaveText(`Clients suivis depuis ${since(FIXED - 3600e3)} : les nouveaux se diront à partir ${onward(ready)}.`);
    await expect(page.getByTestId('group-clients-goneFrom')).toHaveText(`Clients partis dits à partir ${onward(ready + 3600e3)}.`);
  });
});

// The captures of the lot, at 1280 and 1500 px: the screens as the server of the preset `clients` tells them (nothing written by hand).
test.describe('captures', () => {
  for (const width of [1280, 1500]) {
    test(`écrans du lot à ${width} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await login(page);
      const shots: [string, string, string][] = [
        ['topology', '/c/clients/org?tab=groups&by=host', 'topo-follow'],
        ['members-new', '/c/clients/g/checkout-api?view=description', 'group-clients'],
        ['members-gone', '/c/clients/g/report-builder?view=description', 'group-clients'],
        ['history', '/c/clients/g/checkout-api?view=activity&win=7d', 'group-ribbon'],
      ];
      for (const [name, path, ready] of shots) {
        await page.goto(path);
        await expect(page.getByTestId(ready).first()).toBeVisible();
        await page.screenshot({ path: `test-results/clients-v33/${name}-${width}.png`, fullPage: true });
      }
    });
  }
});
