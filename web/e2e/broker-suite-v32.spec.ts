import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { brokerTab, brokerView } from './physique-helpers';
import { unmeasuredKey } from '../src/lib/shippedWords';
import { cut, deviation, evolutionQuery, noFigureWhy, sorted, type SpreadRow } from '../src/lib/brokerSpread';
import { departureKey } from '../src/lib/departure';
import { dirLed, dirsCost } from '../src/lib/dirsChange';
import { bandMid, bandOutline, spreadNothing } from '../src/lib/latency';
import { absencesIn, latestLine, marksIn, noneSpan, pendingDeparture, runningIn, startedShown } from '../src/lib/brokerRuns';

// The broker from the inside, the sequel (lot A2b of v32). On `jbod`, six brokers whose runs the
// simulator tells: the 2 restarts five times, the 4 leaves cleanly and stays away, the 5 returns with a directory fewer.
// Open to actions for the form of the maintenance only: nothing is run.

test.beforeEach(async ({ page }) => {
  test.setTimeout(90_000);
  await login(page);
});

interface Runs {
  state: string;
  restarts_24h?: number;
  at_least?: boolean;
  items: { left_at?: number; back_at?: number; how?: string }[];
}

const runsOf = async (page: Page, cluster: string, broker: number): Promise<Runs> => {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/brokers/${broker}/runs`);
  expect(r.ok()).toBe(true);
  return r.json();
};

test.describe('redémarrages', () => {
  test('the section counts the returns of the broker 2 and says how it left each time', async ({ page }) => {
    test.setTimeout(300_000);
    await expect.poll(async () => (await runsOf(page, 'jbod', 2)).items.filter((l) => l.back_at).length, { timeout: 240_000 }).toBeGreaterThanOrEqual(5);
    const runs = await runsOf(page, 'jbod', 2);
    await page.goto('/c/jbod/b/2?tab=restarts');
    const box = page.getByTestId('broker-runs');
    await expect(box).toBeVisible();
    await expect(box).toHaveAttribute('data-state', 'live');
    await expect(page.getByTestId('runs-count')).toContainText(`${runs.restarts_24h}`);
    await expect(page.getByTestId('runs-line')).toHaveCount(Math.min(5, runs.items.length));
    await expect(box.getByTestId('runs-line').first()).toContainText(/Arrêt propre|Parti sans arrêt contrôlé|Non établi/);
    await expect(box).not.toContainText('— →');
    await expect(page.getByTestId('runs-life')).toBeVisible();
    await expect(page.getByTestId('runs-frise')).toHaveAttribute('href', /\/c\/jbod\/events\?.*subject=2/);
    await expect(page.getByTestId('runs-rule')).toHaveAttribute('href', /\/c\/jbod\/alerts\?.*view=rules/);
  });

  // A stop whose departure was not seen says when the broker came back and that the departure is not known: said, not only not "— →".
  // The simulator always tells the departure, so the answer of the API is read and its first item loses its `left_at`.
  test('a return without a departure seen reads "Revenu le" and "départ non relevé"', async ({ page }) => {
    await page.route('**/brokers/2/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, items: [{ back_at: Date.now() - 600_000, how: 'clean' }, ...(real.items ?? []).slice(1)] } });
    });
    await page.goto('/c/jbod/b/2?tab=restarts');
    const line = page.getByTestId('runs-line').first();
    await expect(line).toContainText('Revenu le');
    await expect(line).toContainText('départ non relevé');
    await expect(line).not.toContainText('— →');
  });

  test('a broker that left and did not come back shows its departure, not counted', async ({ page }) => {
    test.setTimeout(200_000);
    await expect.poll(async () => (await runsOf(page, 'jbod', 4)).items.some((l) => l.left_at && !l.back_at), { timeout: 150_000 }).toBe(true);
    await page.goto('/c/jbod/b/4?tab=restarts');
    await expect(page.getByTestId('runs-away')).toContainText('pas revenu');
    await expect(page.getByTestId('runs-away')).toContainText('ne compte pas');
  });
});

test.describe('redémarrages, date passée', () => {
  test('at a past date the section counts what the log held then', async ({ page }) => {
    test.setTimeout(300_000);
    await expect.poll(async () => (await runsOf(page, 'jbod', 2)).items.filter((l) => l.back_at).length, { timeout: 240_000 }).toBeGreaterThanOrEqual(2);
    const back = (await runsOf(page, 'jbod', 2)).items.filter((l) => l.back_at).map((l) => l.back_at as number).sort((a, b) => a - b);
    const at = back[0] + 1_000;
    const r = await page.request.get(`/api/v1/clusters/jbod/brokers/2/runs?at=${at}`);
    expect(r.ok()).toBe(true);
    const then: Runs = await r.json();
    expect(then.items.every((l) => (l.back_at ?? l.left_at ?? 0) <= at)).toBe(true);
    expect(then.items.length).toBeLessThan((await runsOf(page, 'jbod', 2)).items.length);
    await page.goto(`/c/jbod/b/2?tab=restarts&at=${at}`);
    await expect(page.getByTestId('broker-runs')).toBeVisible();
    await expect(page.getByTestId('runs-line')).toHaveCount(Math.min(5, then.items.length));
  });
});

test.describe('départ dans l’alerte', () => {
  const declare = (page: Page) => page.locator('[data-testid="issue-declare-link"][href*="brokers=4"]');

  test('a controlled shutdown leads to the form of the maintenance, filled', async ({ page }) => {
    test.setTimeout(200_000);
    await page.goto('/c/jbod');
    const lost = page.locator('[data-testid="issue-broker_lost"][data-issue="broker_lost:4"]');
    await expect(lost).toBeVisible({ timeout: 150_000 });
    await lost.click();
    await expect(lost).toContainText('arrêt contrôlé');
    const link = declare(page);
    await expect(link).toBeVisible();
    await expect(link).toHaveAttribute('href', /operations\?.*declare=1/);
    await expect(link).toHaveAttribute('href', /kind=rolling_restart/);
    await expect(link).toHaveAttribute('href', /brokers=4/);
    await link.click();
    await expect(page).toHaveURL(/declare=1/);
    // the form itself is filled, not only the address
    await expect(page.getByTestId('operation-kind-rolling_restart')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('operation-scope')).toContainText('1');
  });

  test('a reader sees the departure and no link', async ({ page }) => {
    test.setTimeout(200_000);
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/jbod');
    await expect(page.locator('[data-testid="issue-broker_lost"][data-issue="broker_lost:4"]')).toBeVisible({ timeout: 150_000 });
    await page.locator('[data-testid="issue-broker_lost"][data-issue="broker_lost:4"]').click();
    await expect(page.locator('[data-testid="issue-broker_lost"][data-issue="broker_lost:4"]')).toHaveAttribute('aria-expanded', 'true');
    await expect(declare(page)).toHaveCount(0);
  });
});

test.describe('états a b c g l', () => {
  test('a: controllers not declared, the log is not read', async ({ page }) => {
    await page.route('**/brokers/1/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, state: 'not_declared', restarts_24h: undefined, started_at: undefined, items: [] } });
    });
    await page.goto('/c/atelier/b/1?tab=restarts');
    const box = page.getByTestId('broker-runs');
    await expect(box).toBeVisible();
    await expect(page.getByTestId('runs-unread')).toContainText('ne sont pas lus');
    await expect(page.getByTestId('runs-count')).toHaveCount(0);
  });

  test('b: an interrupted log says at least, over the departures it holds', async ({ page }) => {
    await page.route('**/brokers/1/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      const now = Date.now();
      const items = [1, 2, 3, 4].map((n) => ({ left_at: now - n * 3_600_000, back_at: now - n * 3_600_000 + 600_000, how: 'abrupt' }));
      await route.fulfill({ json: { ...real, state: 'live', restarts_24h: 4, at_least: true, gap_from: now - 5 * 3_600_000, gap_to: now - 5 * 3_600_000 + 900_000, items } });
    });
    await page.goto('/c/jbod/b/1?tab=restarts');
    await expect(page.getByTestId('runs-count')).toContainText('Au moins 4 redémarrages');
    await expect(page.getByTestId('runs-incomplete')).toContainText(/n’a pas été lu de \d\d:\d\d à \d\d:\d\d/);
    await expect(page.getByTestId('runs-line')).toHaveCount(4);
    await expect(page.getByTestId('runs-none')).toHaveCount(0);
  });

  test('c: no departure says so, with no count of restarts', async ({ page }) => {
    await page.route('**/brokers/1/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, state: 'live', restarts_24h: 0, at_least: false, items: [] } });
    });
    await page.goto('/c/jbod/b/1?tab=restarts');
    await expect(page.getByTestId('runs-none')).toContainText(/Aucun départ depuis (15 jours|le )/);
    await expect(page.getByTestId('runs-line')).toHaveCount(0);
    await expect(page.getByTestId('runs-incomplete')).toHaveCount(0);
  });

  test('g: a silent broker is said silent, never stopped', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto('/c/mute/b/7?tab=restarts');
    await expect(page.getByTestId('broker-mute-banner')).toBeVisible({ timeout: 120_000 });
    await expect(page.getByTestId('runs-silent')).toContainText('Silencieux depuis');
    await expect(page.getByTestId('runs-silent')).toContainText('rien ne dit');
  });
});

test.describe('répertoires', () => {
  test('two directories: a click opens Réplicas filtered on one, the filter is removed by its cross', async ({ page }) => {
    await page.goto('/c/jbod/b/1?tab=health&view=disk');
    const dirs = page.getByTestId('disk-dir');
    await expect(dirs).toHaveCount(2, { timeout: 60_000 });
    await expect(dirs.first()).toContainText('réplica');
    const path = (await dirs.first().getAttribute('data-dir')) as string;
    await dirs.first().click();
    await expect(page).toHaveURL(/tab=replicas/);
    await expect(page).toHaveURL(/dir=/);
    const badge = page.getByTestId('inside-dir');
    await expect(badge).toBeVisible();
    await expect(page.getByTestId('inside-dir-note')).toContainText('Rôle et Disque');
    await expect(page.getByTestId('inside-dir-role')).toContainText('dans ce répertoire');
    await expect(page.locator('[data-testid="broker-inside"] [data-testid="inside-failed"]')).toHaveCount(0);
    // the measures that Kafka cannot give by directory are not offered
    await expect(page.getByTestId('inside-measure-role')).toBeVisible();
    await expect(page.getByTestId('inside-measure-disk')).toBeVisible();
    await expect(page.getByTestId('inside-measure-growth')).toHaveCount(0);
    const total = await (await page.request.get(`/api/v1/clusters/jbod/brokers/1/inside?measure=disk&dir=${encodeURIComponent(path)}`)).json();
    expect(total.replicas).toBeGreaterThan(0);
    await page.getByTestId('inside-dir-clear').click();
    await expect(badge).toHaveCount(0);
    await expect(page).not.toHaveURL(/dir=/);
  });

  test('two directories on one disk are said so, a broker with its own disks is not', async ({ page }) => {
    await page.goto('/c/jbod/b/3?tab=health&view=disk');
    await expect(page.getByTestId('disks-same')).toContainText('même disque', { timeout: 60_000 });
    await page.goto('/c/jbod/b/1?tab=health&view=disk');
    await expect(page.getByTestId('disk-dir').first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('disks-same')).toHaveCount(0);
  });

  test('a broker back with a directory fewer announces what it costs, from the inside', async ({ page }) => {
    await page.route('**/brokers/5/inside*', async (route) => {
      const real = await (await route.fetch()).json();
      const at = real.at ?? Date.now();
      await route.fulfill({ json: { ...real, dirs_change: { at: at - 1_200_000, before: 2, now: 1, added: 0, removed: 1, replicas: 1548, gap: 1_200_000_000_000, eta_seconds: 19_800 } } });
    });
    await page.goto('/c/jbod/b/5?tab=health&view=repl&as=table');
    const box = page.getByTestId('repl-dirs');
    await expect(box).toBeVisible({ timeout: 60_000 });
    await expect(box).toContainText('1 répertoire de logs sur 2');
    await expect(box).toContainText('ne dit pas pourquoi');
    await expect(box).toContainText('1 548 réplicas à recopier');
    await expect(box).toContainText('retour estimé');
  });
});

test.describe('états d e k', () => {
  test('d: sizes refused, the count of replicas is said, the size is not', async ({ page }) => {
    await page.route('**/brokers/5/inside*', async (route) => {
      const real = await (await route.fetch()).json();
      const at = real.at ?? Date.now();
      await route.fulfill({ json: { ...real, dirs_change: { at: at - 600_000, before: 1, now: 2, added: 1, removed: 0, replicas: 802, unknown: 802 } } });
    });
    await page.goto('/c/jbod/b/5?tab=health&view=repl&as=table');
    const box = page.getByTestId('repl-dirs');
    await expect(box).toBeVisible({ timeout: 60_000 });
    await expect(box).toContainText('répertoire de logs de plus');
    await expect(box).toContainText('802 réplicas à recopier');
    await expect(page.getByTestId('repl-dirs-unknown')).toContainText('Taille inconnue');
  });

  test('e: one directory only, no filter and no warning', async ({ page }) => {
    await page.goto('/c/atelier/b/1?tab=health&view=disk');
    await expect(page.getByTestId('broker-disks')).toBeVisible({ timeout: 60_000 });
    await expect(page.locator('button[data-testid="disk-dir"]')).toHaveCount(0);
    await expect(page.getByTestId('disks-same')).toHaveCount(0);
    await brokerTab(page, 'replicas');
    await expect(page.getByTestId('broker-inside')).toBeVisible();
    await expect(page.getByTestId('inside-dir')).toHaveCount(0);
  });

  test('k: no directory told by the change, no announcement', async ({ page }) => {
    // the same broker as the case that announces (the 5), the change taken out of its answer
    await page.route('**/brokers/5/inside*', async (route) => {
      const real = await (await route.fetch()).json();
      const { dirs_change: _gone, ...rest } = real;
      await route.fulfill({ json: rest });
    });
    await page.goto('/c/jbod/b/5?tab=health&view=disk');
    await expect(page.getByTestId('broker-disks')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('disk-dir')).toHaveCount(2);
    await brokerView(page, 'repl');
    await expect(page.getByTestId('repl-dirs')).toHaveCount(0);
  });

  test('a long path is cut, the whole is in the tip', async ({ page }) => {
    await page.route(/\/brokers\/1(\?.*)?$/, async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      const real = await (await route.fetch()).json();
      // Long enough to overflow the whole width of the pane Santé (the disks stand alone on a row since v34).
      const long = `/mnt/kafka/${'un-chemin-de-montage-tres-long-impose-par-l-equipe-stockage/'.repeat(8)}data3`;
      await route.fulfill({ json: { ...real, log_dirs: [...(real.log_dirs ?? []), { broker: 1, dir: long, total: 0, usable: 0, offline: true }] } });
    });
    await page.goto('/c/jbod/b/1?tab=health&view=disk');
    const long = page.locator('[data-testid="disk-dir"][data-dir$="data3"]');
    await expect(long).toBeVisible({ timeout: 60_000 });
    await expect(long).toContainText('hors ligne');
    await expect(long).toContainText('contenu inconnu');
    const box = await long.locator('.path').evaluate((e) => e.scrollWidth > e.clientWidth);
    expect(box).toBe(true);
  });
});

test.describe('écarts', () => {
  test('the brokers as bars from the widest gap, the mean said, a link to the evolution of the same measure', async ({ page }) => {
    await page.goto('/c/jbod/spread?measure=replicas');
    const rows = page.getByTestId('spread-row');
    await expect(rows).toHaveCount(6, { timeout: 60_000 });
    await expect(page.getByTestId('spread-summary')).toContainText('Moyenne de');
    const gaps = await rows.evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.gap ?? ''));
    const abs = gaps.filter((g) => g !== '').map((g) => Math.abs(Number(g)));
    expect(abs.length).toBeGreaterThan(1);
    expect([...abs].sort((a, b) => b - a)).toEqual(abs);
    await page.getByTestId('spread-evolution').first().click();
    await expect(page).toHaveURL(/map=evolution/);
    await expect(page).toHaveURL(/measure=replicas/);
  });

  test('by rack, by number, and the export holds every measure of every broker', async ({ page }) => {
    await page.goto('/c/jbod/spread?measure=replicas&by=rack');
    await expect(page.getByTestId('spread-row')).toHaveCount(3, { timeout: 60_000 });
    await page.goto('/c/jbod/spread?sort=number');
    const keys = await page.getByTestId('spread-row').evaluateAll((els) => els.map((e) => Number((e as HTMLElement).dataset.key)));
    expect(keys).toEqual([...keys].sort((a, b) => a - b));
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('spread-json').click()]);
    const text = (await import('node:fs')).readFileSync(await download.path(), 'utf8');
    const items = JSON.parse(text).items;
    expect(items).toHaveLength(6);
    for (const k of ['replicas', 'replicas_gap', 'disk', 'cpu', 'produced_estimated']) expect(Object.keys(items[0])).toContain(k);
  });

  test('h: a measure that only an agent gives, on a cluster without agent, is said so', async ({ page }) => {
    await page.goto('/c/atelier/spread?measure=cpu');
    await expect(page.getByTestId('spread-noagent')).toBeVisible({ timeout: 60_000 });
  });
});

test.describe('latences', () => {
  test('a latency curve adds its band and the mean of the interval, both read in the address', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=health&win=24h&spread=1&mean=1&view=sat');
    await expect(page.getByTestId('curve-mean').first()).toBeAttached({ timeout: 90_000 });
    await expect(page.getByTestId('curve-spread').first()).toBeAttached({ timeout: 30_000 });
    await expect(page.getByTestId('curve-spread-legend').first()).toContainText('du plus bas au plus haut');
    await expect(page.getByTestId('curve-mean-legend').first()).toContainText('moyenne des requêtes');
    await page.goto('/c/agents/b/1?tab=health&win=24h&view=sat');
    await expect(page.getByTestId('curve-mean')).toHaveCount(0);
  });

  test('the band is refused under 6 h, with its reason', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=health&win=1h&spread=1&view=sat');
    const block = page.getByTestId('lat-spread-on').first();
    await expect(block).toBeDisabled({ timeout: 90_000 });
    await expect(page.getByTestId('curve-spread')).toHaveCount(0);
  });

  test('f: an empty mean series greys it without accusing the agent, the band and the 99th percentile stay', async ({ page }) => {
    await page.route(/curve\?.*mean_ms/, (route) => route.fulfill({ json: { speed: false, points: [] } }));
    await page.goto('/c/agents/b/1?tab=health&win=24h&mean=1&view=sat');
    await expect(page.getByText('aucune moyenne').first()).toBeVisible({ timeout: 90_000 });
    await expect(page.getByText('agent trop ancien')).toHaveCount(0);
    await expect(page.getByText('d’avant la v32')).toHaveCount(0);
    await expect(page.getByTestId('curve-mean')).toHaveCount(0);
    await expect(page.getByTestId('lat-mean-rules').first()).toHaveAttribute('href', /\/settings\?.*section=clusters/);
  });
});

test.describe('habituel', () => {
  test('the bytes in and out say their gap to the usual on the page, the tip tells the usual; a latency has no usual block', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers(\?|$)/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const v of body.volume ?? []) {
        if (v.broker === 4 || v.id === 4) v.usual = { bytes_in: { value: 1000, now: 2000, days: 7 }, bytes_out: { value: 5000, now: 5100, days: 7 } };
      }
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/agents/b/4?win=1h');
    const produced = page.getByTestId('broker-produced');
    await expect(produced).toBeVisible({ timeout: 60_000 });
    // The gap is a line of the Flux tile, beside the figures (no longer inside the testid of the figure).
    const pill = page.getByTestId('broker-band-flow').getByTestId('usual-dev');
    // The bytes in doubled against the usual: a pill of +100 %; the bytes out (+2 %) are inside the threshold and have none.
    await expect(pill).toHaveAttribute('data-pct', '100');
    await expect(pill).toHaveCount(1);
  });
});

test.describe('état i', () => {
  test('i: under 7 days of history the block Usual of the bytes in is greyed, with its reason', async ({ page }) => {
    await page.goto('/c/agents/b/4?tab=health&win=1h&usual=band&view=sat');
    const bytesIn = page.locator('figure.curve[data-testid^="curve-broker_metric"]').filter({ hasText: 'Octets produits' }).first();
    const block = bytesIn.getByTestId('curve-usual-band');
    await expect(block).toBeVisible({ timeout: 90_000 });
    await expect(block).toContainText('il faut 7 j', { timeout: 60_000 });
    await expect(block).toBeDisabled();
  });
});

test.describe('relecture A2b : redémarrages', () => {
  test('fix 1: a departure without return is away only for a lost broker, and only the latest', async ({ page }) => {
    const items = [{ left_at: 2000, how: 'abrupt' }, { left_at: 1000, back_at: 1500 }, { left_at: 500 }];
    expect(latestLine(items)?.left_at).toBe(2000);
    expect(pendingDeparture(items, true)?.away).toBe(true);
    expect(pendingDeparture(items, false)?.away).toBe(false);
    // the latest has come back: an older one without return says nothing
    expect(pendingDeparture([{ left_at: 2000, back_at: 2100 }, { left_at: 500 }], true)).toBeUndefined();
    await page.goto('/c/jbod/b/1?tab=restarts');
    await page.route('**/brokers/1/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, state: 'live', restarts_24h: 0, started_at: undefined, items: [{ left_at: Date.now() - 3_600_000, how: 'unknown' }] } });
    });
    await page.goto('/c/jbod/b/1?tab=restarts');
    await expect(page.getByTestId('runs-back-unknown')).toContainText('retour non établi');
    await expect(page.getByTestId('runs-away')).toHaveCount(0);
  });

  test('fix 2: the green bar leaves out every absence that cuts the window, and is absent when the log is not read', () => {
    const H = 3_600_000;
    const end = 100 * H;
    const from = end - 24 * H;
    const total = (g: { from: number; to: number }[]) => g.reduce((n, x) => n + x.to - x.from, 0);
    // left 30 h ago, back 2 h ago: only the last 2 h ran
    expect(runningIn([{ left_at: end - 30 * H, back_at: end - 2 * H }], from, end, true)).toEqual([{ from: end - 2 * H, to: end }]);
    // left 3 days ago, still away: nothing ran
    expect(runningIn([{ left_at: end - 72 * H }], from, end, true)).toEqual([]);
    // a return without departure date, with its duration
    expect(total(runningIn([{ back_at: end - 10 * H, down_ms: 2 * H }], from, end, true))).toBe(22 * H);
    expect(absencesIn([{ back_at: end - 10 * H, down_ms: 2 * H }], from, end)).toEqual([{ from: end - 12 * H, to: end - 10 * H }]);
    // a departure out of the window is not a mark
    expect(marksIn([{ left_at: end - 30 * H, back_at: end - 2 * H }], from, end)).toEqual([]);
    // the log is not read: no bar at all
    expect(runningIn([], from, end, false)).toEqual([]);
  });

  test('fix 3: started is silent for an absent broker, none is bounded by the history, the axis is dated at a date', () => {
    const D = 24 * 3_600_000;
    const end = 100 * D;
    const gone = pendingDeparture([{ left_at: end - D }], true);
    expect(startedShown(end - 3 * D, gone)).toBe(false);
    expect(startedShown(end - 3 * D, pendingDeparture([{ left_at: end - D }], false))).toBe(false);
    expect(startedShown(end - 3 * D, undefined)).toBe(true);
    expect(startedShown(undefined, undefined)).toBe(false);
    // an installation of one day: 15 days are not covered
    expect(noneSpan(end, 15 * D, end - D)).toEqual({ full: false, since: end - D });
    expect(noneSpan(end, 15 * D, end - 40 * D).full).toBe(true);
    expect(noneSpan(end, 15 * D, undefined).full).toBe(true);
  });

  test('fix 3 (page): a past date ends the axis with its date, not with Maintenant; no log read says no departure seen', async ({ page }) => {
    await page.route('**/brokers/1/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, state: 'not_declared', restarts_24h: undefined, started_at: undefined, items: [] } });
    });
    await page.goto('/c/jbod/b/1?tab=restarts');
    await expect(page.getByTestId('runs-none')).toContainText('Aucun départ vu par les captures');
    await expect(page.getByTestId('runs-none')).not.toContainText('15 jours');
  });

  test('fix 4: the cost of a return with other directories is decided on `unknown`, not on `gap`', () => {
    expect(dirsCost({ replicas: 3 })).toEqual({ kind: 'full', size: 0, without: 0 }); // gap 0 is omitted by the server: a real zero
    expect(dirsCost({ replicas: 3, gap: 748, unknown: 1 })).toEqual({ kind: 'partial', size: 748, without: 1 });
    expect(dirsCost({ replicas: 3, unknown: 3 })).toEqual({ kind: 'all', size: 0, without: 3 });
  });

  test('fix 4 (page): a partial size says how many have none; offline is named only when the broker says so', async ({ page }) => {
    const route = (change: object) =>
      page.route('**/brokers/1/inside*', async (r) => {
        const real = await (await r.fetch()).json();
        await r.fulfill({ json: { ...real, dirs_change: { at: Date.now() - 600_000, before: 2, now: 1, added: 0, removed: 1, replicas: 3, ...change } } });
      });
    await route({ gap: 748, unknown: 1 });
    await page.goto('/c/jbod/b/1?tab=health&view=repl&as=table');
    const box = page.getByTestId('repl-dirs');
    await expect(box).toContainText('dont 1 sans taille');
    await expect(box).toContainText('journal ne dit pas pourquoi');
    await expect(box).not.toContainText('n’est plus déclaré');
  });

  test('fix 11 (runs): a failed reading is said, not an empty place', async ({ page }) => {
    await page.route('**/brokers/1/runs*', (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/jbod/b/1?tab=restarts');
    await expect(page.getByTestId('broker-runs-failed')).toContainText('Erreur');
    await expect(page.getByTestId('broker-runs')).toHaveCount(0);
  });

  test('fix 6: the threshold of the restarts is counted in the log, its words do not send to the rules file of the agents', () => {
    expect(unmeasuredKey('broker_restarts', 0)).toBe('rules.thr.noMeasureWhy.journal');
    expect(unmeasuredKey('broker_restarts', 2)).toBe('rules.thr.measured.journal');
    expect(unmeasuredKey('produce_failures', 0)).toBe('rules.thr.noMeasureWhy');
    expect(unmeasuredKey('file_descriptors', 2)).toBe('rules.thr.measured');
  });

  test('fix 7: a rack sum that leaves out a broker is a floor, with no gap and no place in the mean', () => {
    const r = (key: string, value: number, missing?: number) => ({ key, online: true, value, estimated: false, missing });
    const d = deviation([r('a', 100), r('b', 100), r('c', 50, 1)]);
    expect(d.mean).toBe(100);
    expect(d.online).toBe(2);
    expect(d.rows.find((x) => x.key === 'c')?.gap).toBeNull();
    expect(d.rows.find((x) => x.key === 'a')?.gap).toBe(0);
  });

  test('fix 5: the replicas a directory leads come from the directories of the broker, not from the topics cut at 20', () => {
    const dirs = [{ dir: '/d/a', led: 130 }, { dir: '/d/b' }];
    expect(dirLed(dirs, '/d/a')).toBe(130);
    expect(dirLed(dirs, '/d/b')).toBeNull();
    expect(dirLed(null, '/d/a')).toBeNull();
  });

  test('fix 10: the link to the evolution of a throughput asks for bytes; no figure is said reading or failed while /brokers is not in', () => {
    expect(evolutionQuery('produced')).toEqual({ measure: 'produced', unit: 'bytes' });
    expect(evolutionQuery('read').unit).toBe('bytes');
    expect(evolutionQuery('disk').unit).toBeNull();
    expect(noFigureWhy('produced', true, 'reading')).toBe('reading');
    expect(noFigureWhy('read', true, 'failed')).toBe('failed');
    expect(noFigureWhy('produced', true, 'ok')).toBeNull();
    expect(noFigureWhy('cpu', true, 'failed')).toBeNull();
    expect(noFigureWhy('produced', false, 'failed')).toBeNull();
  });

  test('fix 9: a band asked for and not drawn says why (empty, failed); a lone column has a width; the middle is drawn', () => {
    expect(spreadNothing(true, 'ok', true, 0)).toBe('empty');
    expect(spreadNothing(true, 'failed', false, 0)).toBe('failed');
    expect(spreadNothing(true, 'waiting', false, 0)).toBeNull();
    expect(spreadNothing(true, 'ok', true, 2)).toBeNull();
    expect(spreadNothing(false, 'failed', false, 0)).toBeNull();
    const one = [{ t: 1000, lo: 1, mid: 2, hi: 3 }];
    expect(bandOutline(one, 50).map((p) => p.t)).toEqual([950, 1050, 1050, 950]);
    expect(bandMid(one, 50)).toEqual([{ t: 950, v: 2 }, { t: 1050, v: 2 }]);
    const two = [{ t: 1000, lo: 1, mid: 2, hi: 3 }, { t: 1100, lo: 2, mid: 3, hi: 5 }];
    expect(bandMid(two, 50).map((p) => p.v)).toEqual([2, 3]);
  });
});

test.describe('relecture A2b : fin du constat 11', () => {
  test('fix 11: a departure of a clean kind without how_by is told neutrally', () => {
    expect(departureKey({ how: 'clean', how_by: 'shutdown' })).toBe('issue.departure.clean');
    expect(departureKey({ how: 'clean', how_by: 'fetch' })).toBe('issue.departure.clean.fetch');
    expect(departureKey({ how: 'clean' })).toBe('issue.departure.clean.unknown');
    expect(departureKey({ how: 'abrupt' })).toBe('issue.departure.abrupt');
  });

  test('fix 11: the note and badge of a directory are in Now only, not in Compare nor in Time', async ({ page }) => {
    await page.goto('/c/jbod/b/1?tab=health&view=disk');
    const dirs = page.getByTestId('disk-dir');
    await expect(dirs).toHaveCount(2, { timeout: 60_000 });
    await dirs.first().click();
    await brokerTab(page, 'replicas');
    await expect(page.getByTestId('inside-dir-note')).toBeVisible();
    await page.getByTestId('inside-view-compare').click();
    await expect(page.getByTestId('inside-dir-note')).toHaveCount(0);
    await expect(page.getByTestId('inside-dir')).toHaveCount(0);
    await page.getByTestId('inside-view-now').click();
    await expect(page.getByTestId('inside-dir-note')).toBeVisible();
  });
});

test.describe('relecture A2b : écarts, états l et j et broker perdu', () => {
  const row = (id: number, value: number | null, online = true): SpreadRow => ({ key: String(id), id, online, value, estimated: false, gap: value === null ? null : value - 100 });

  test('l and j: past 40 brokers the rest is told by its count and its range, nothing is told under', () => {
    const many = Array.from({ length: 300 }, (_, i) => row(i + 1, 100 - i * 0.1));
    const { shown, others } = cut(sorted(many, 'number'));
    expect(shown).toHaveLength(40);
    expect(others?.n).toBe(260);
    expect(others?.max).toBeCloseTo(100 - 40 * 0.1);
    expect(others?.min).toBeCloseTo(100 - 299 * 0.1);
    expect(cut(many.slice(0, 40)).others).toBeNull();
  });

  test('an idle cluster (mean of zero): no gap is drawn as a percentage, the rows keep their values', () => {
    const idle = deviation([1, 2, 3].map((id) => ({ key: String(id), id, online: true, value: 0, estimated: false })));
    expect(idle.mean).toBe(0);
    expect(idle.rows.every((r) => r.gap === null && r.value === 0)).toBe(true);
  });

  test('a lost broker has no figure: it stays last by the gap and is left out of the range of the others', () => {
    const rows = [row(1, 90), row(2, 110), row(3, null, false), ...Array.from({ length: 40 }, (_, i) => row(10 + i, 100))];
    const by = sorted(rows, 'gap');
    expect(by[by.length - 1].id).toBe(3);
    const { others } = cut(by);
    expect(others?.n).toBe(3);
    expect(others?.min).toBe(100);
  });
});
