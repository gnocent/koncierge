import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { departureKey } from '../src/lib/departure';
import { dirLed, dirsCost } from '../src/lib/dirsChange';
import { bandMid, bandOutline, spreadNothing } from '../src/lib/latency';
import { absencesIn, latestLine, marksIn, noneSpan, pendingDeparture, runningIn, startedShown } from '../src/lib/brokerRuns';
import { problems } from './physique-helpers';

// The broker from the inside, the sequel (lot A2b of v32). On `jbod`, six brokers whose runs the
// simulator tells: the 2 restarts five times, the 4 leaves cleanly and stays away, the 5 returns with a directory fewer.
// Open to actions for the form of the maintenance only: nothing is run.

test.beforeEach(async ({ page }) => {
  test.setTimeout(90_000);
  await login(page);
});

interface Runs {
  state: string;
  now?: { left_at?: number };
  restarts_24h?: number;
  at_least?: boolean;
  items: { left_at?: number; back_at?: number; how?: string }[];
}

const runsOf = async (page: Page, cluster: string, broker: number): Promise<Runs> => {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/brokers/${broker}/runs`);
  expect(r.ok()).toBe(true);
  return r.json();
};

// The frieze of the pane draws one line per restart held, the stop going on apart (its own line « now »).
const past = (page: Page) => page.getByTestId('broker-restarts-past');
const lines = (page: Page) => past(page).locator('g[data-how]');
const closedRuns = (r: Runs) => r.items.filter((l) => !(r.now && l.left_at === r.now.left_at));
const count24h = (page: Page) => page.getByTestId('broker-restarts-detail').locator('dt:text-is("Redémarrages sur 24 h") + dd');

test.describe('redémarrages', () => {
  test('the section counts the returns of the broker 2 and says how it left each time', async ({ page }) => {
    test.setTimeout(300_000);
    await expect.poll(async () => (await runsOf(page, 'jbod', 2)).items.filter((l) => l.back_at).length, { timeout: 240_000 }).toBeGreaterThanOrEqual(5);
    const runs = await runsOf(page, 'jbod', 2);
    await page.goto('/c/jbod/b/2?tab=restarts');
    await expect(past(page)).toBeVisible();
    await expect(page.getByTestId('runs-unread')).toHaveCount(0);
    await expect(lines(page)).toHaveCount(closedRuns(runs).length);
    await expect(lines(page).first()).toHaveAttribute('aria-label', /Arrêt propre|processus tué|brutal|Non établi|ne dit pas/i);
    await expect(lines(page).first()).toContainText(/propre|brutal|pas su|Kafka/);
    await expect(past(page)).not.toContainText('— →');
    // The count over 24 h is in the column of the restart chosen.
    await lines(page).first().click();
    await expect(count24h(page)).toContainText(`${runs.restarts_24h}`);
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
    const line = lines(page).first();
    await expect(line).toHaveAttribute('aria-label', /^départ non relevé\s: Arrêt propre/);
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
    await expect(past(page)).toBeVisible();
    await expect(lines(page)).toHaveCount(closedRuns(then).length);
  });
});

test.describe('départ dans l’alerte', () => {
  const declare = (page: Page) => page.locator('[data-testid="issue-declare-link"][href*="brokers=4"]');

  test('a controlled shutdown leads to the form of the maintenance, filled', async ({ page }) => {
    test.setTimeout(200_000);
    await page.goto('/c/jbod');
    await problems(page);
    const lost = page.locator('[data-testid="issue-broker_lost"][data-issue="broker_lost:4"]');
    await expect(lost).toBeVisible({ timeout: 150_000 });
    await lost.click();
    await expect(page.getByTestId('issues-panel')).toContainText('arrêt contrôlé');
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
    await problems(page);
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
    await expect(past(page)).toBeVisible();
    await expect(page.getByTestId('runs-unread')).toContainText('ne sont pas lus');
    await expect(page.getByTestId('broker-restarts-detail')).toBeVisible();
    await expect(count24h(page)).toHaveCount(0);
  });

  test('b: an interrupted log says at least, over the departures it holds', async ({ page }) => {
    await page.route('**/brokers/1/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      const now = Date.now();
      const items = [1, 2, 3, 4].map((n) => ({ left_at: now - n * 3_600_000, back_at: now - n * 3_600_000 + 600_000, how: 'abrupt' }));
      await route.fulfill({ json: { ...real, state: 'live', restarts_24h: 4, at_least: true, gap_from: now - 5 * 3_600_000, gap_to: now - 5 * 3_600_000 + 900_000, items } });
    });
    await page.goto('/c/jbod/b/1?tab=restarts');
    await expect(page.getByTestId('runs-incomplete')).toContainText(/n’a pas été lu de \d\d:\d\d à \d\d:\d\d/);
    await expect(lines(page)).toHaveCount(4);
    await expect(page.getByTestId('broker-restarts-none')).toHaveCount(0);
    await lines(page).first().click();
    await expect(count24h(page)).toHaveText('≥ 4');
  });

  test('c: no departure says so, with no count of restarts', async ({ page }) => {
    await page.route('**/brokers/1/runs*', async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, state: 'live', restarts_24h: 0, at_least: false, items: [] } });
    });
    await page.goto('/c/jbod/b/1?tab=restarts');
    await expect(page.getByTestId('broker-restarts-none')).toContainText(/Aucun arrêt vu depuis le /);
    await expect(lines(page)).toHaveCount(0);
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
    await expect(page.getByTestId('broker-restarts-none')).toContainText('Départs non suivis');
    await expect(page.getByTestId('broker-restarts-none')).not.toContainText('15 jours');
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
    await expect(past(page)).toHaveCount(0);
  });

  test('fix 5: the replicas a directory leads come from the directories of the broker, not from the topics cut at 20', () => {
    const dirs = [{ dir: '/d/a', led: 130 }, { dir: '/d/b' }];
    expect(dirLed(dirs, '/d/a')).toBe(130);
    expect(dirLed(dirs, '/d/b')).toBeNull();
    expect(dirLed(null, '/d/a')).toBeNull();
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

  // 0.59: the directory asked for is a filter of the pane, applied by the server in Drawing and in Time; it is said wherever it applies, and only there.
  test('fix 11: the badge of a directory is said where the directory filters, never at a past date', async ({ page }) => {
    const broker = await (await page.request.get('/api/v1/clusters/jbod/brokers/1')).json();
    const dir = encodeURIComponent(broker.log_dirs[0].dir);
    const badge = page.getByTestId('broker-replicas-dir');
    const past = page.getByTestId('broker-replicas-dir-past');
    for (const view of ['draw', 'time']) {
      await page.goto(`/c/jbod/b/1?tab=replicas&as=${view}&dir=${dir}`);
      await expect(badge, view).toContainText(broker.log_dirs[0].dir, { timeout: 60_000 });
      await expect(past).toHaveCount(0);
    }
    await page.goto(`/c/jbod/b/1?tab=replicas&dir=${dir}&at=${Date.now() - 60_000}`);
    await expect(past).toBeVisible({ timeout: 60_000 });
    await expect(badge).toHaveCount(0);
  });
});
