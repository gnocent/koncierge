import { test, expect, type Page, type Route } from '@playwright/test';
import { during, login, scenario, tile } from './helpers';
import { expectSummaryBand } from './communs-band';
import { domain } from './frame-helpers';
import { brokerTab, expectMapView, mapView } from './physique-helpers';

// The overview of v28 (lot 2): each broker is a card of health, the overview has its six blocks and its tab of evolution.
test.use({ viewport: { width: 1500, height: 950 } });

test.beforeEach(async ({ page }) => {
  await login(page);
});

const T = 1_000_000_000_000;

/** What the cards read of the bytes (`grid`, `broker_est`, a counter that needs two readings): the page waits for it before judging a figure. */
async function volumeRead(page: Page, cluster: string) {
  await expect
    .poll(
      async () => {
        const to = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${cluster}/grid?kind=broker_est&key=1|bytes_in&from=${to - 900_000}&to=${to}&cols=1`);
        return r.ok() ? ((await r.json()).rows?.[0]?.cells?.[0] ?? null) : null;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .not.toBeNull();
}

/** A map rewritten by the test: `edit` gets the brokers, in the order of the machines. */
async function rewriteMap(page: Page, cluster: string, edit: (brokers: Record<string, any>[], map: any) => void) {
  await page.route(`**/api/v1/clusters/${cluster}/map*`, async (route: Route) => {
    const res = await route.fetch();
    const map = await res.json();
    edit(map.racks.flatMap((d: any) => d.machines).flatMap((m: any) => m.brokers), map);
    await route.fulfill({ response: res, json: map });
  });
}

test('without agents: a half-dial of the disk, the produced and the read estimated (≈) and hatched', async ({ page }) => {
  // `streams` has no agent and a history of estimates (a counter needs a slice of 5 minutes before it says anything).
  await volumeRead(page, 'streams');
  await page.goto('/c/streams');
  const t1 = tile(page, 1);
  await expect(t1).toBeVisible();
  // One half-dial, the disk: no CPU, no RAM without an agent.
  await expect(t1.locator('.dl')).toHaveCount(1);
  await expect(page.getByTestId('dial-disk-1')).toContainText('Disque');
  // Replicas keep their stacked bar, the figures in words, and the mean of the cluster as a tick.
  await expect(t1.locator('.seg.leaders')).toHaveCount(1);
  await expect(t1).toContainText(/\d+ L · \d+ S/);
  await expect(t1.locator('.rows .g').first().locator('.bar u')).toHaveCount(1);
  // The produced and the read are estimates (≈), hatched, from the partitions the broker leads.
  for (const [i, what] of [[1, 'produced'], [2, 'read']] as const) {
    await expect(page.getByTestId(`tile-${what}-1`)).toContainText('≈');
    const row = t1.locator('.rows .g').nth(i);
    await expect(row).toHaveClass(/\bhat\b/);
    expect(await row.locator('.bar i').first().evaluate((e) => getComputedStyle(e).backgroundImage)).toContain('repeating-linear-gradient');
  }
  await page.getByTestId('tile-read-1').hover();
  await expect(page.locator('#tip-bubble')).toContainText('estimés d’après la hausse des positions');
  // The cards are the ones of the brokers: all of them, with the same structure.
  await expect(page.locator('[data-testid^="dial-disk-"]')).toHaveCount(await page.locator('[data-testid^="map-broker-"]').count());
});

test('the disk dial takes its colour from the thresholds of the alert', async ({ page }) => {
  await rewriteMap(page, 'banc', (brokers) => {
    const disk = (i: number, used: number) => Object.assign(brokers[i], { disk_total: T, disk_usable: Math.round(T * (1 - used)) });
    disk(0, 0.5);
    disk(1, 0.9);
    disk(2, 0.97);
    Object.assign(brokers[3], { disk_total: -1, disk_usable: -1 });
  });
  await page.goto('/c/banc');
  const ids = await page.locator('[data-testid^="map-broker-"]').evaluateAll((els) => els.slice(0, 4).map((e) => Number(e.getAttribute('data-testid')!.replace('map-broker-', ''))));
  await expect(page.getByTestId(`dial-disk-${ids[0]}`)).toHaveAttribute('data-fill', 'ok');
  await expect(page.getByTestId(`dial-disk-${ids[0]}`)).toContainText('50 %');
  await expect(page.getByTestId(`dial-disk-${ids[1]}`)).toHaveAttribute('data-fill', 'warn');
  await expect(page.getByTestId(`dial-disk-${ids[2]}`)).toHaveAttribute('data-fill', 'bad');
  await expect(page.getByTestId(`dial-disk-${ids[3]}`)).toContainText('—');
  const colour = (id: number) => page.getByTestId(`dial-disk-${id}`).locator('path:not(.trk)').evaluate((e) => getComputedStyle(e).stroke);
  const [ok, warn, bad] = await Promise.all([colour(ids[0]), colour(ids[1]), colour(ids[2])]);
  expect(new Set([ok, warn, bad]).size).toBe(3);
  // A disk of 90 % is a hot point, a disk of 50 % is not.
  await expect(tile(page, ids[1])).toHaveAttribute('data-hot', /disk/);
  await expect(tile(page, ids[0])).toHaveAttribute('data-hot', '');
});

test('with agents: the produced is exact, the broker whose agent is silent says it and falls back to an estimate', async ({ page }) => {
  await volumeRead(page, 'agents');
  await page.goto('/c/agents');
  await expect(page.getByTestId('tile-produced-1')).not.toContainText('≈');
  await expect(page.getByTestId('tile-produced-1')).toContainText('/s');
  await expect(tile(page, 1).locator('.rows .g').nth(1)).not.toHaveClass(/\bhat\b/);
  await expect(page.getByTestId('tile-read-1')).toContainText('/s');
  // Broker 3: the agent is silent.
  await expect(page.getByTestId('broker-agent-mute-3')).toContainText('agent muet depuis');
  // Its produced and its read are estimates (≈), from the partitions it leads: the others are exact.
  await expect(page.getByTestId('tile-produced-3')).toContainText('≈');
  await expect(page.getByTestId('tile-read-3')).toContainText('≈');
  await expect(page.getByTestId('tile-read-1')).not.toContainText('≈');
  await expect(page.getByTestId('broker-agent-mute-1')).toHaveCount(0);
});

test('a broker that is offline is hatched, says since when, and its gauges are "—"', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  for (const id of [5, 6, 7, 8]) {
    const t5 = tile(page, id);
    await expect(t5).toHaveAttribute('data-lost', 'true');
    await expect(t5).toHaveClass(/hatch-lost/);
    await expect(t5).toContainText(/hors ligne depuis \d\d:\d\d/);
    await expect(page.getByTestId(`tile-produced-${id}`)).toHaveText('—');
    await expect(page.getByTestId(`tile-read-${id}`)).toHaveText('—');
    await expect(page.getByTestId(`dial-disk-${id}`)).toContainText('—');
    await expect(t5).not.toContainText('perdu');
  }
  await expect(tile(page, 1)).toHaveAttribute('data-lost', 'false');
  await expect(tile(page, 1)).not.toContainText('hors ligne');
  // At a date in the past the estimate of the partitions of a broker is read at that date: ≈ everywhere, for a cluster without agents.
  await expect(page.getByTestId('tile-produced-1')).toContainText('≈', { timeout: 30_000 });
  await page.getByTestId('tile-produced-1').hover();
  await expect(page.locator('#tip-bubble')).toContainText('estimés (messages/s × taille moyenne)');
  // `demo` reads from the replica of the rack (RackAwareReplicaSelector): no read is given to a leader, and the bubble says why.
  await expect(page.getByTestId('tile-read-1')).toHaveText('—');
  await page.getByTestId('tile-read-1').hover();
  await expect(page.locator('#tip-bubble')).toContainText('RackAwareReplicaSelector');
});

test('a hot point has its triangle, its words and its amber edge; it is off on a cluster at rest', async ({ page }) => {
  await rewriteMap(page, 'banc', (brokers) => {
    brokers[0].leaders *= 2;
    brokers[0].replicas += brokers[0].leaders / 2;
  });
  await page.goto('/c/banc');
  const hot = await page.locator('[data-testid^="map-broker-"]').first().getAttribute('data-testid');
  const id = Number(hot!.replace('map-broker-', ''));
  await expect(tile(page, id)).toHaveAttribute('data-hot', /leaders/);
  await expect(page.getByTestId(`broker-hot-${id}`)).toContainText(/point chaud : .*leaders/);
  await expect(tile(page, id).locator('.hotl img, .hotl svg')).toHaveCount(1);
  const edge = (n: number) => tile(page, n).evaluate((e) => getComputedStyle(e).borderTopColor);
  const other = Number((await page.locator('[data-testid^="map-broker-"]').nth(5).getAttribute('data-testid'))!.replace('map-broker-', ''));
  await expect(tile(page, other)).not.toHaveAttribute('data-hot', /leaders/);
  expect(await edge(id)).not.toBe(await edge(other));
});

test('a figure that stands out on a cluster at rest is no hot point: the mean must reach 1', async ({ page }) => {
  await rewriteMap(page, 'banc', (brokers) => {
    for (const b of brokers) Object.assign(b, { leaders: 0, followers: 0, replicas: 0, out_of_isr: 0, adding: 0 });
    brokers[0].leaders = 5;
  });
  await page.goto('/c/banc');
  await expect(tile(page, 1)).toBeVisible();
  const hot = await page.locator('[data-testid^="map-broker-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-hot') ?? ''));
  expect(hot.filter((h) => /leaders|replicas/.test(h))).toEqual([]);
});

test('a compact card (17 to 64 brokers): the number and four micro-bars, the values in the tooltip, a bolt without words', async ({ page }) => {
  test.setTimeout(90_000);
  // `large` has 36 brokers.
  await page.goto('/c/large');
  await expect(page.locator('[data-testid^="map-broker-"]')).toHaveCount(36, { timeout: 40_000 });
  const t1 = tile(page, 1);
  await expect(t1).toHaveClass(/compact/);
  await expect(t1.locator('.mb')).toHaveCount(4);
  await expect(t1.locator('.dl')).toHaveCount(0);
  await expect(t1.locator('.bolt-label')).toHaveCount(0);
  await expect(page.getByTestId('sim-broker-1')).toBeVisible();
  expect(await t1.evaluate((e) => e.getBoundingClientRect().width)).toBeLessThan(190);
  // The key of the four micro-bars is in the legend, which says exact or estimated as the cluster is.
  await expect(page.getByTestId('map-legend-micro')).toContainText('réplicas, disque, produit, lu');
  await t1.locator('a.body').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Broker 1 sur');
  await expect(page.locator('#tip-bubble')).toContainText('Produit');
});

test('at 1920 px the full card shows its « Si ça tombe » in words, and the legend is that of the mock-up', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto('/c/banc');
  await expect(tile(page, 1)).toHaveClass(/full/);
  for (const id of [1, 5, 12]) await expect(tile(page, id).locator('.bolt-label')).toBeVisible();
  const legend = page.getByTestId('map-legend');
  await expect(legend).toContainText('pleine = le broker le plus chargé');
  await expect(legend).toContainText('barre plus soutenue, liseré ambre');
  await expect(page.getByTestId('map-legend-estimated')).toBeVisible();
  await expect(page.getByTestId('map-legend-exact')).toHaveCount(0);
  await expect(page.getByTestId('map-legend-micro')).toHaveCount(0);
  await page.goto('/c/agents');
  await expect(page.getByTestId('map-legend-exact')).toContainText('valeurs exactes (agents)');
  await expect(page.getByTestId('map-legend-estimated')).toHaveCount(0);
});

test('the legend tells the card, and says when there is no agent for CPU and RAM', async ({ page }) => {
  await page.goto('/c/banc');
  const legend = page.getByTestId('map-legend');
  await expect(legend).toContainText('repère = moyenne du cluster');
  await expect(legend).toContainText('pleine = le broker le plus chargé');
  await expect(legend).toContainText('estimé sans agent');
  await expect(legend).toContainText('point chaud');
  await expect(legend).toContainText('contrôleur actif');
  await expect(legend).toContainText('CPU et RAM : pas d’agents sur ce cluster');
  await expect(legend).not.toContainText('occupé à moins de');
  await page.goto('/c/agents');
  await expect(page.getByTestId('map-legend')).toBeVisible();
  await expect(page.getByTestId('map-legend-noagents')).toHaveCount(0);
});

test('the racks and the hosts are named by their kind and their picture; the selector of what the map shows is gone', async ({ page }) => {
  await page.goto('/c/banc');
  const rack = page.locator('[data-testid^="map-rack-"] > header a.name').first();
  await expect(rack).toContainText('Rack');
  await expect(rack.locator('[data-icon="rack"]')).toHaveCount(1);
  const host = page.locator('[data-testid^="map-machine-"] > header a.name').first();
  await expect(host).toContainText('Host');
  await expect(host.locator('[data-icon="host"]')).toHaveCount(1);
  await expect(tile(page, 1).locator('[data-icon="broker"]')).toHaveCount(1);
  await expect(page.getByTestId('map-show')).toHaveCount(0);
  await expect(page.getByTestId('brokers-volume')).toHaveCount(0);
  // The brain and the diamond of the controller leader, on one card only.
  await expect(page.locator('[data-testid^="broker-brain-"]')).toHaveCount(1);
});

test('the bar of the view chooses the map or the evolution in the address, and nothing is on two lines at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/c/banc');
  await expectMapView(page, 'map');
  await expect(page.getByTestId('cluster-map')).toBeVisible();
  // Each line holds on one line: what it holds is level, and the bar is as high as one button.
  const oneLine = async (selector: string) => {
    const levels = await page.locator(selector).evaluateAll((els) =>
      els.map((e) => {
        const tops = [...e.children].filter((c) => (c as HTMLElement).offsetParent !== null).map((c) => c.getBoundingClientRect()).map((r) => r.top + r.height / 2);
        return Math.max(...tops) - Math.min(...tops);
      }),
    );
    expect(levels.length, selector).toBeGreaterThan(0);
    for (const l of levels) expect(l, `${selector} on one line`).toBeLessThan(10);
  };
  await oneLine('[data-testid^="map-rack-"] > header');
  await oneLine('[data-testid^="map-machine-"] > header');
  await oneLine('[data-testid^="map-broker-"] .bh');
  await oneLine('[data-testid="viewbar"]');
  await expect(page.getByTestId('viewbar')).not.toContainText('brokers ·');

  await mapView(page, 'evolution');
  await expect(page).toHaveURL(/[?&]map=evolution/);
  await expectMapView(page, 'evolution');
  await expect(page.getByTestId('cluster-map')).toHaveCount(0);
  await mapView(page, 'map');
  await expect(page).not.toHaveURL(/map=/);
  await expect(page.getByTestId('cluster-map')).toBeVisible();
  // Zoomed on a rack, the choice is not there and the map keeps its cards.
  await page.locator('[data-testid^="map-rack-"] > header a.name').first().click();
  await expect(page.getByTestId('map-view')).toHaveCount(0);
  await expect(page.getByTestId('cluster-map')).toBeVisible();
});

test('the six blocks: tiles of 150 px at least, one or two even rows at 1280 px above the bar, and neither the band nor the map overflows', async ({ page }) => {
  await page.goto('/c/banc');
  await expect(page.getByTestId('summary-brokers')).toContainText('12 en ligne');
  // Criterion 6 of the plan 0.42: a tile keeps 150 px at 1280 px, beyond that the band makes two even rows (checked by expectSummaryBand).
  await expectSummaryBand(page);
  const labels = await page.getByTestId('summary-band').locator('.name').allTextContents();
  expect(labels).toEqual(['Brokers', 'Topics', 'Consommateurs', 'Produit', 'Lu', 'Stockage']);
  await expect(page.getByTestId('summary-brokers-detail')).toContainText('contrôleur :');
  await expect(page.getByTestId('summary-topics')).toContainText('partitions');
  await expect(page.getByTestId('summary-topics')).toContainText('topics');
  await expect(page.getByTestId('summary-groups')).toContainText('consumer groups');
  await expect(page.getByTestId('summary-produced')).toContainText('msg/s');
  await expect(page.getByTestId('summary-read')).toContainText('msg/s');
  // Produced and read carry no deviation chip and no "≈" for the read.
  await expect(page.getByTestId('summary-read-detail')).not.toContainText('≈');
  await expect(page.getByTestId('summary-storage')).toContainText('sur');
  await expect(page.getByTestId('summary-storage-detail')).toContainText('le plus plein : broker');
  // Nothing sticks out: the page, the band in the column, the cards in their machines.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const out = await page.evaluate(() => {
    const bad: string[] = [];
    const inside = (child: Element, parent: Element, what: string) => {
      const [c, p] = [child.getBoundingClientRect(), parent.getBoundingClientRect()];
      if (c.right > p.right + 1 || c.left < p.left - 1) bad.push(what);
    };
    const band = document.querySelector('[data-testid="summary-band"]')!;
    for (const b of band.children) inside(b, band, 'a block out of the band');
    for (const m of document.querySelectorAll('[data-testid^="map-machine-"]'))
      for (const c of m.querySelectorAll('[data-testid^="map-broker-"]')) inside(c, m, `a card out of ${m.getAttribute('data-testid')}`);
    const map = document.querySelector('[data-testid="cluster-map"]')!;
    if (map.scrollWidth > map.clientWidth + 1) bad.push('the map scrolls');
    return bad;
  });
  expect(out).toEqual([]);
});

test('the brokers block names those that are offline, and the version of Kafka comes with the features', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  await expect(page.getByTestId('summary-brokers')).toContainText('8 en ligne');
  await expect(page.getByTestId('summary-brokers-detail')).toContainText('4 hors ligne : brokers 5, 6, 7, 8');
  // The version of Kafka is not read at a past date: the bubble says it.
  await expect(page.getByTestId('summary-brokers-detail')).not.toContainText('Kafka ');
  await page.getByTestId('summary-brokers').locator('.fig').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Version de Kafka : non lue');
  await page.goto('/c/kafka4');
  await expect(page.getByTestId('summary-brokers-detail')).toContainText('Kafka 4.4', { timeout: 30_000 });
  await page.goto('/c/kafka4/versions');
  // The panel of the features: the order of the mock-up, and the quorum said whether the broker gives it or not.
  const names = await page.locator('[data-testid^="feature-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.slice('feature-'.length)));
  expect(names.slice(0, 2)).toEqual(['metadata.version', 'kraft.version']);
  expect(names.indexOf('group.version')).toBeLessThan(names.indexOf('share.version'));
  await expect(page.getByTestId('feature-kraft.version').locator('.badge')).toHaveText('0');
  await expect(page.getByTestId('feature-kraft.version')).toContainText('quorum statique');
  // A date in the past does not read them, and says why in the bubble.
  await page.goto(`/c/demo/versions?at=${during(s)}`);
  await expect(page.getByTestId('features-unread')).toHaveAttribute('aria-description', 'Les features ne sont pas conservées dans l’historique : elles se lisent en direct seulement.');
  await page.goto('/c/banc/versions');
  await expect(page.getByTestId('features-unread')).toHaveAttribute('aria-description', 'Aucun broker n’a répondu à la demande de features.');
});

// The same count on the v34 frame: on the domain Exploitation, then on the entry Alertes once the domain is open.
test.describe('the alerts under way', () => {

  test('the domain Exploitation and the entry Alertes count the alerts under way', async ({ page }) => {
    await page.goto('/c/atelier');
    await expect
      .poll(async () => (((await (await page.request.get('/api/v1/alerts?cluster=atelier')).json()).items ?? []) as { gone?: number }[]).filter((a) => !a.gone).length, { timeout: 60_000 })
      .toBeGreaterThan(0);
    await page.reload();
    const n = ((await (await page.request.get('/api/v1/alerts?cluster=atelier')).json()).items as { gone?: number }[]).filter((a) => !a.gone).length;
    await expect(page.getByTestId('dom-alerts-count')).toHaveText(String(n));
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-alerts-count')).toHaveText(String(n));
    // The count is the cluster's own, and a cluster with none shows nothing.
    await page.goto('/c/agents');
    const own = (((await (await page.request.get('/api/v1/alerts?cluster=agents')).json()).items ?? []) as { gone?: number }[]).filter((a) => !a.gone).length;
    await domain(page, 'exploitation');
    // Since the human pass of the v34 frame the panes of the alerts stand on line 3: the entries of the domain stay in view on line 2.
    await expect(page.getByTestId('tab-alerts')).toBeVisible();
    if (own === 0) {
      await expect(page.getByTestId('dom-alerts-count')).toHaveCount(0);
      await expect(page.getByTestId('tab-alerts-count')).toHaveCount(0);
    } else {
      await expect(page.getByTestId('dom-alerts-count')).toHaveText(String(own));
      await expect(page.getByTestId('tab-alerts-count')).toHaveText(String(own));
    }
  });
});

test('with agents: three half-dials, the CPU of the broker and the memory of its machine, "—" where an agent says nothing', async ({ page }) => {
  await volumeRead(page, 'agents');
  const to = Date.now();
  await expect
    .poll(
      async () => {
        const r = await page.request.get(`/api/v1/clusters/agents/grid?kind=broker_metric&key=1|process_cpu&from=${to - 900_000}&to=${to}&cols=1`);
        return r.ok() ? ((await r.json()).rows?.[0]?.cells?.[0] ?? null) : null;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .not.toBeNull();
  await page.goto('/c/agents');
  for (const id of [1, 2, 3]) await expect(tile(page, id).locator('.dl')).toHaveCount(3);
  await expect(page.getByTestId('dial-disk-1')).toContainText('Disque');
  await expect(page.getByTestId('dial-cpu-1')).toContainText('CPU');
  await expect(page.getByTestId('dial-ram-1')).toContainText('RAM');
  await expect(page.getByTestId('dial-cpu-1')).toContainText('%');
  await expect(page.getByTestId('dial-ram-1')).toContainText('%');
  // Broker 2 exports no CPU, the agent of broker 3 is silent, the node_exporter of kafka-c is silent.
  await expect(page.getByTestId('dial-cpu-2')).toContainText('—');
  await expect(page.getByTestId('dial-cpu-3')).toContainText('—');
  for (const id of [9, 10, 11, 12]) await expect(page.getByTestId(`dial-ram-${id}`)).toContainText('—');
  await page.getByTestId('dial-ram-9').hover();
  await expect(page.locator('#tip-bubble')).toContainText('pas de mesure de la machine kafka-c');
  await page.getByTestId('dial-cpu-1').hover();
  await expect(page.locator('#tip-bubble')).toContainText('le pic des 15 dernières minutes');
  // A dial is coloured by its level; no CPU dial without agents.
  await expect(page.getByTestId('dial-cpu-1')).toHaveAttribute('data-fill', /ok|warn|bad/);
  await page.goto('/c/banc');
  await expect(tile(page, 1)).toBeVisible();
  await expect(page.locator('[data-testid^="dial-cpu-"]')).toHaveCount(0);
  await expect(page.locator('[data-testid^="dial-ram-"]')).toHaveCount(0);
});

test('a CPU or a RAM of 85 % is a hot point', async ({ page }) => {
  await page.route('**/api/v1/clusters/agents/grid*', async (route: Route) => {
    const url = new URL(route.request().url());
    const res = await route.fetch();
    const g = await res.json();
    if (url.searchParams.get('kind') === 'broker_metric') for (const r of g.rows ?? []) r.cells = [r.key.startsWith('1|') ? 0.91 : 0.2];
    else for (const r of g.rows ?? []) r.cells = [r.key.startsWith('kafka-a|') ? 0.5 : 0.3];
    await route.fulfill({ response: res, json: g });
  });
  await page.goto('/c/agents');
  await expect(page.getByTestId('dial-cpu-1')).toHaveAttribute('data-fill', 'bad');
  await expect(tile(page, 1)).toHaveAttribute('data-hot', /cpu/);
  await expect(page.getByTestId('broker-hot-1')).toContainText('CPU');
  await expect(page.getByTestId('dial-ram-1')).toHaveAttribute('data-fill', 'ok');
  await expect(tile(page, 4)).not.toHaveAttribute('data-hot', /cpu/);
});

/** Moves over the canvas of the replicas until a tile answers with its bubble. */
async function hoverATile(page: Page) {
  const box = (await page.getByTestId('replica-canvas').boundingBox())!;
  await expect
    .poll(
      async () => {
        for (let y = 24; y < Math.min(box.height, 160); y += 7)
          for (let x = 6; x < Math.min(box.width, 300); x += 7) {
            await page.mouse.move(box.x + x, box.y + y);
            if (await page.getByTestId('replica-tip').isVisible()) return true;
          }
        return false;
      },
      { timeout: 20_000 },
    )
    .toBe(true);
}

test('the page of a broker with agents: the throughput, the CPU and the RAM in its strip, each with a bubble', async ({ page }) => {
  await volumeRead(page, 'agents');
  await page.goto('/c/agents/b/1');
  // The leaders are a line of the Balance tile of the band (the first tile is now the Load).
  await expect(page.getByTestId('broker-leaders')).toContainText('leaders');
  await expect(page.getByTestId('broker-produced')).toContainText('/s');
  await expect(page.getByTestId('broker-produced')).not.toContainText('≈');
  await expect(page.getByTestId('broker-read')).toContainText('/s');
  await page.getByTestId('broker-produced').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Valeur exacte, mesurée par un agent');
  await expect(page.locator('#tip-bubble')).toContainText('Moyenne du cluster');
  await expect(page.locator('#tip-bubble')).toContainText('À la date : Maintenant');
  // The broker whose agent is silent says why, and falls back to an estimate for what it takes in.
  await page.goto('/c/agents/b/3');
  await expect(page.getByTestId('broker-produced')).toContainText('≈');
  await expect(page.getByTestId('broker-read')).toContainText('≈');
  await page.getByTestId('broker-read').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Valeur estimée : la hausse des positions');
  // The CPU and the RAM of the process head the Santé pane.
  await page.goto('/c/agents/b/1?tab=health');
  await expect(page.getByTestId('broker-cpu')).toContainText('%', { timeout: 30_000 });
  await expect(page.getByTestId('broker-ram')).toContainText('%');
});

test('the page of a broker without agents: the produced is an estimate, no CPU, and a tile says the rate of its partition', async ({ page }) => {
  await volumeRead(page, 'streams');
  await page.goto('/c/streams/b/1');
  await expect(page.getByTestId('broker-produced')).toContainText('≈', { timeout: 30_000 });
  await page.getByTestId('broker-produced').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Valeur estimée');
  await expect(page.getByTestId('broker-read')).toContainText('≈');
  await page.getByTestId('broker-read').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Valeur estimée : la hausse des positions');
  await brokerTab(page, 'health');
  await expect(page.getByTestId('broker-curves')).toBeVisible();
  await expect(page.getByTestId('broker-cpu')).toHaveCount(0);
  await expect(page.getByTestId('broker-ram')).toHaveCount(0);
  await brokerTab(page, 'replicas');
  // A tile: the topic, the partition, the role, the rate in msg/s, and the way to the topic with the picture of the topics.
  await expect(page.getByTestId('replica-canvas')).toBeVisible();
  // A tile that is large enough carries the number of its partition (the bubble below is for the others as well).
  await expect(page.getByTestId('replica-canvas')).not.toHaveAttribute('data-numbered', '0');
  await hoverATile(page);
  const tipBox = page.getByTestId('replica-tip');
  await expect(tipBox).toContainText('Partition');
  await expect(tipBox).toContainText('msg/s produits');
  await expect(tipBox.getByTestId('replica-tip-picto')).toHaveAttribute('data-icon', 'cylinder');
  await expect(tipBox.getByTestId('replica-tip-go')).toContainText('↗');
});

test('a tile too small for its number does not carry it, a tile that is large enough does', async ({ page }) => {
  // A number that does not fit in its tile (six digits in a tile of 14 px) is not written, the others are.
  await page.route('**/api/v1/clusters/banc/brokers/1*', async (route: Route) => {
    const res = await route.fetch();
    const b = await res.json();
    b.items[0].partition = 123456;
    await route.fulfill({ response: res, json: b });
  });
  await page.goto('/c/banc/b/1?tab=replicas');
  const canvas = page.getByTestId('replica-canvas');
  await expect(canvas).toBeVisible();
  await expect(canvas).not.toHaveAttribute('data-numbered', '0');
  const [tiles, numbered] = [Number(await canvas.getAttribute('data-tiles')), Number(await canvas.getAttribute('data-numbered'))];
  expect(numbered).toBe(tiles - 1);
});

test('thousands of replicas make tiles of less than 14 px: no number', async ({ page }) => {
  await page.route('**/api/v1/clusters/banc/brokers/1*', async (route: Route) => {
    const res = await route.fetch();
    const b = await res.json();
    const base = b.items as { topic: string; partition: number }[];
    b.items = Array.from({ length: 4000 }, (_, i) => ({ ...base[i % base.length], partition: i }));
    await route.fulfill({ response: res, json: b });
  });
  await page.goto('/c/banc/b/1?tab=replicas');
  const canvas = page.getByTestId('replica-canvas');
  await expect(canvas).toHaveAttribute('data-tiles', '4000');
  await expect(canvas).toHaveAttribute('data-numbered', '0');
});
