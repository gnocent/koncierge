import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The section Rules of the screen Alerts, on `kafka4-replay`: the 72 hours of the preset kafka4 replayed at 6000x
// (internal/sim/relative.go, `Kafka4Episodes`) with the rules of serve.sh. The replay of a rule is made once and kept 30
// minutes, so it must be asked after the replay of the cluster is over: `replayed` waits for it before anything reads the
// route. The series of that replay are noisy (the rates measured vary from a slice to the next): the specs say that the
// known episodes are there, never that nothing else rang; the exact counts are proved by the tests of Go
// (internal/clusters/rules_replay_test.go).

const H = 3_600_000;
const CLUSTER = 'kafka4-replay';
const LONG = 'reseau-entrant-des-machines-kafka-par-rapport-aux-heures-ouvrees-du-site-principal';

interface Replay {
  state: string;
  count?: number;
  from?: number;
  to?: number;
  coarse?: boolean;
  capped?: boolean;
  episodes?: { start: number; end?: number; duration_ms: number; objects: number; top: string; events?: number }[];
}
interface RuleAnswer {
  name: string;
  kind: string;
  replay: Replay;
}

const rules = async (page: Page): Promise<RuleAnswer[]> => (await (await page.request.get(`/api/v1/clusters/${CLUSTER}/rules`)).json()).items;

/** Waits for the end of the replay of the cluster, then for the replay of its rules over all of it. */
async function replayed(page: Page) {
  await expect
    .poll(
      async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${CLUSTER}/curve`, { params: { kind: 'topic_end', key: 'web.pages', from: now - 80 * H, to: now } });
        const points = r.ok() ? ((await r.json()).points ?? []) : [];
        return points.length ? (points[points.length - 1].t - points[0].t) / 3600 : 0;
      },
      { timeout: 150_000, intervals: [2000] },
    )
    .toBeGreaterThan(70);
  await expect
    .poll(
      async () => {
        const w = (await rules(page)).find((r) => r.name === 'chute-production')?.replay;
        return w?.state === 'ok' ? ((w.to ?? 0) - (w.from ?? 0)) / H : 0;
      },
      { timeout: 90_000, intervals: [2000], message: 'the replay of the rules was made before the replay of the cluster was over' },
    )
    .toBeGreaterThan(70);
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

const row = (page: Page, name: string) => page.locator(`[data-testid="rules-lane"][data-id="rule:${name}"]`);
const detail = (page: Page) => page.getByTestId('rules-detail');
const episodes = (page: Page) => detail(page).getByTestId('rules-episode');

/** Chooses a rule by its line: the column on the right says it. */
async function choose(page: Page, name: string) {
  const button = row(page, name).locator('g.name').first();
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
}

async function shown(page: Page) {
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`);
  await expect(row(page, 'chute-production')).toBeVisible({ timeout: 30_000 });
}

async function open(page: Page) {
  // The wait is that of the replay of the cluster; the screen has the delays of the screen.
  test.setTimeout(300_000);
  await replayed(page);
  await shown(page);
}

test('the section lists the rules of the cluster between the running alerts and the silences', async ({ page }) => {
  await open(page);
  // One line for each rule; what rings or is about to comes before what is calm. The silences are with the running alerts.
  const all = await rules(page);
  for (const name of ['chute-production', 'pic-trafic', 'retard-inatteignable', 'web-bruyant', 'creux-web', LONG, 'topics-prod-recrees']) await expect(row(page, name)).toHaveCount(1);
  await expect(page.locator('[data-testid="rules-lane"][data-id^="rule:"]')).toHaveCount(all.length);
  await expect(page.getByTestId('rules-card').getByText(`Vos ${all.length} règles`)).toBeVisible();
  const tones = await page.locator('[data-testid="rules-lane"][data-id^="rule:"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-tone')!));
  const rank = ['bad', 'warn', 'info', 'past', 'unmeasured', 'unknown', 'calm', 'off'].map((t, i) => [t, Math.max(0, i - 2)] as const);
  const ranks = tones.map((t) => Object.fromEntries(rank)[t]);
  expect(ranks).toEqual([...ranks].sort((a, b) => a - b));

  await choose(page, 'chute-production');
  await expect(detail(page)).toContainText('topic.produced a chuté de plus de 50 % par rapport à hier · pendant 1 min');
  await expect(detail(page)).toContainText('match ^prod\\.');
  await expect(detail(page)).toContainText('à traiter');
  await expect(detail(page)).toContainText('rejeu approché : pas de 5 min, silences et redémarrages ignorés.');
  // Read only for this account (admin is not a super administrator).
  await expect(page.getByTestId('rules-detail-edit')).toHaveCount(0);
  await expect(page.getByTestId('rules-board').getByRole('button', { name: /modifier|supprimer|ajouter/i })).toHaveCount(0);
  await choose(page, 'pic-trafic');
  await expect(detail(page)).toContainText('topic.produced a augmenté de plus de 100 % par rapport à une heure plus tôt · pendant 5 min');
  await expect(row(page, 'web-bruyant')).toContainText('> 118 msg/s');
  await page.goto(`/c/${CLUSTER}/alerts`);
  await expect(page.getByTestId('silence-open')).toBeVisible();
});

test('a fall of production says how many times it would have rung, and its episodes name the topics', async ({ page }) => {
  await open(page);
  await choose(page, 'chute-production');
  // The preset drops prod.commandes at 30 h, prod.paiements at 46 h and prod.stocks from 66 h, which runs at the end of the replay;
  // prod.audit falls too, under the floor of the rule.
  await expect(detail(page)).toContainText(/aurait sonné ([3-9]|\d{2,}) fois sur 3 jours, .+ au total\./);
  // The column gives the five latest, and says so when there are more. The replay reads its history up to 5 min 38 s apart: by the minute at
  // which the server started, slices without a reading cut the long fall of prod.stocks, which may then fill the five. The three topics are
  // read in the answer that the column is drawn from.
  await expect(async () => {
    const told = (await rules(page)).find((r) => r.name === 'chute-production')!.replay.episodes!.map((e) => e.top);
    for (const topic of ['prod.commandes', 'prod.paiements', 'prod.stocks']) expect(told).toContain(topic);
    expect(await detail(page).getByTestId('rules-episode-top').allInnerTexts()).toEqual(told.slice(0, 5));
    expect(await detail(page).getByTestId('rules-episodes-latest').count()).toBe(told.length > 5 ? 1 : 0);
  }).toPass({ timeout: 30_000 });
  // The long fall of prod.stocks is not over at the end of the history.
  const stocks = episodes(page).filter({ has: page.getByRole('link', { name: 'prod.stocks' }) }).first();
  await expect(stocks).toContainText('en cours');
  await expect(stocks.getByTestId('rules-episode-top')).toHaveAttribute('href', `/c/${CLUSTER}/t/prod.stocks`);
  // The dates are those of the preset: the drops are 16 h (prod.paiements, 46 h) and 36 h (prod.stocks, 66 h) after that of prod.commandes
  // (30 h). `replay.from` is not an origin to count from: it is the first slice the collector read, and it moves with the load of the
  // machine (10 to 15 of the 60 minutes of margin of the old test). The drop of prod.commandes is the anchor, as in the test of the
  // topics recreated below: the three episodes are read by the same rule on the same origin, so only the step of the replay (5 min)
  // and the 5 to 10 minutes that the rule takes to see a drop are left in the gaps: a quarter of an hour of margin.
  const window = (await rules(page)).find((r) => r.name === 'chute-production')!.replay;
  const start = (name: string) => window.episodes!.filter((e) => e.top === name).map((e) => e.start);
  const after = (name: string, hours: number) => start('prod.commandes').some((c) => start(name).some((s) => Math.abs(s - c - hours * H) < 0.25 * H));
  expect(start('prod.commandes').length).toBeGreaterThan(0);
  expect(after('prod.paiements', 16)).toBe(true);
  expect(after('prod.stocks', 36)).toBe(true);
  // Another rule chosen takes the column: the episodes of this one go.
  await choose(page, 'retard-inatteignable');
  await expect(detail(page).getByRole('link', { name: 'prod.stocks' })).toHaveCount(0);
});

test('the frieze covers the window, and what is not covered is hatched', async ({ page }) => {
  await open(page);
  const lane = row(page, 'chute-production');
  // 71 hours of history: three of the 7 days drawn, the four before are hatched.
  await expect(lane.getByTestId('rules-week-missing')).toHaveCount(1);
  const width = async (id: string) => Number(await lane.getByTestId(id).getAttribute('width'));
  const share = (await width('rules-week-missing')) / (await width('rules-week'));
  expect(share).toBeGreaterThan(0.53);
  expect(share).toBeLessThan(0.62);
  await choose(page, 'chute-production');
  await expect(detail(page)).toContainText('3 jours d’historique seulement');
});

test('a rule that never rings says 0 times, with nothing to unfold', async ({ page }) => {
  await open(page);
  const calm = row(page, 'retard-inatteignable');
  await expect(calm).toHaveAttribute('data-tone', 'calm');
  await expect(calm.getByTestId('rules-week-episode')).toHaveCount(0);
  await choose(page, 'retard-inatteignable');
  await expect(detail(page)).toContainText('aurait sonné 0 fois sur 3 jours');
  await expect(detail(page)).toContainText('calme');
  await expect(detail(page).getByTestId('rules-episodes')).toHaveCount(0);
});

test('a rule on a metric with no series says it cannot be replayed, and a long name is cut', async ({ page }) => {
  await open(page);
  const net = row(page, LONG);
  // The line is cut, the whole name is in its bubble and in the column.
  await expect(net.locator('g.name text.b')).toContainText('…');
  await expect(net.locator('g.name title')).toContainText(LONG);
  await expect(net).toContainText(/> /);
  await expect(net).toContainText('pendant 15 min');
  await choose(page, LONG);
  await expect(detail(page).locator('h4')).toContainText('…');
  await expect(detail(page).locator('h4')).toHaveAttribute('aria-description', LONG);
  await expect(detail(page)).toContainText('non rejouable');
  await expect(detail(page)).toContainText('Aucune série n’est gardée pour host.net_receive_bytes');
  await expect(detail(page)).not.toContainText('aurait sonné');
});

test('a rule on events counts the batches of the journal and gives their dates', async ({ page }) => {
  await open(page);
  await choose(page, 'topics-prod-recrees');
  await expect(detail(page)).toContainText('topic_deleted, topic_created');
  await expect(detail(page)).toContainText('match ^prod\\.');
  await expect(detail(page)).toContainText('à chaque fois');
  // No state: a rule on events is not measured.
  await expect(detail(page).getByText('État', { exact: true })).toHaveCount(0);
  // The preset deletes prod.referentiel at 44 h and makes it again half an hour later: two batches.
  await expect(detail(page).getByText('a sonné 2 fois').first()).toBeVisible();
  await expect(detail(page)).toContainText('compté dans le journal, pas rejoué');
  const eps = episodes(page);
  await expect(eps).toHaveCount(2);
  await expect(eps.first()).toContainText('prod.referentiel');
  await expect(eps.last()).toContainText('prod.referentiel');
  await expect(eps.first()).toContainText(/\d+ événements?/);
  const answer = (await rules(page)).find((r) => r.name === 'topics-prod-recrees')!.replay.episodes!;
  const [created, deleted] = answer; // the most recent first
  // The dates of the preset count from the creation of the simulated cluster, which `replay.from` is not: that one is the first slice
  // the collector read, 40 to 60 minutes later at 6000x (the clock runs while the clusters open), aligned on 10 minutes, and it moves
  // with the load of the machine. The drop of prod.commandes at 30 h is on the same origin, and the rule sees it 5 to 10 minutes after
  // it begins: the batch is 14 h after it, give or take half an hour.
  const falls = (await rules(page)).find((r) => r.name === 'chute-production')!.replay.episodes!.filter((e) => e.top === 'prod.commandes');
  expect(falls.some((e) => Math.abs(deleted.start - e.start - 14 * H) < 0.5 * H)).toBe(true);
  // Half an hour apart, each dated by the reading that saw it: on a loaded machine two readings are 10 minutes apart at 6000x.
  expect(Math.abs(created.start - deleted.start - 0.5 * H)).toBeLessThan(0.25 * H);
});

test('the words that qualify a replay: 5 minutes, short history, noisy rule', async ({ page }) => {
  await open(page);
  // A duration under 5 minutes is played at 5.
  for (const [name, coarse] of [['chute-production', true], ['creux-web', true], ['pic-trafic', false], ['web-bruyant', true]] as const) {
    await choose(page, name);
    await expect(detail(page)).toContainText(/aurait sonné \d+ fois/);
    await expect(detail(page).getByText('rejouée au pas de 5 min', { exact: true })).toHaveCount(coarse ? 1 : 0);
  }
  // A rule that rings at each peak of the day: a few times, not enough for « très sensible ». (It rang dozens of
  // times while a rate was divided by 300 s whatever the real time between two samples: that noise was the defect.)
  await expect(detail(page)).toContainText(/aurait sonné [1-9]\d? fois sur/);
  await expect(detail(page)).not.toContainText('très sensible');
  // The event rule has the window of the journal, not of the series: no word about the days of history.
  await choose(page, 'topics-prod-recrees');
  await expect(detail(page)).not.toContainText('jours d’historique seulement');
});

test('what the cluster cannot make of the replay is said: very sensitive, cut list, capped, still being computed (simulated answer)', async ({ page }) => {
  await open(page);
  // The preset has no rule that rings a hundred times over 72 hours: the answer of the route is changed on its way to the page.
  const real = await rules(page);
  const day = 86_400_000;
  const to = real[0].replay.to!;
  // 50 episodes, one every 7 hours: they cover the 15 days that the 312 of the answer are over. One every hour: they do not fill a week.
  const every = (step: number) => Array.from({ length: 50 }, (_, i) => ({ start: to - (i + 1) * step, end: to - (i + 1) * step + 600_000, duration_ms: 600_000, objects: 2, top: `prod.t${i}` }));
  let asked = 0;
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules*`, async (route) => {
    asked++;
    const response = await route.fetch();
    const json = await response.json();
    json.items = json.items.map((r: RuleAnswer) => {
      if (r.name === 'web-bruyant') return { ...r, replay: { ...r.replay, count: 312, total_ms: 312 * 600_000, from: to - 15 * day, episodes: every(7 * H) } };
      if (r.name === 'pic-trafic') return { ...r, replay: { ...r.replay, capped: true, count: 312, from: to - 15 * day, episodes: every(H) } };
      // The first answers do not have the replay of this one yet.
      if (r.name === 'creux-web' && asked < 4) return { ...r, replay: { state: 'pending' } };
      return r;
    });
    await route.fulfill({ response, json });
  });
  await shown(page);
  // Still being computed: said, and asked again by itself until it is there.
  await choose(page, 'creux-web');
  await expect(detail(page)).toContainText('calcul en cours');
  await expect(detail(page)).toContainText(/aurait sonné \d+ fois/, { timeout: 20_000 });
  expect(asked).toBeGreaterThanOrEqual(4);
  await choose(page, 'web-bruyant');
  await expect(detail(page)).toContainText('aurait sonné 312 fois sur 15 jours, ');
  await expect(detail(page)).toContainText('très sensible : plus de 100 fois sur 15 jours');
  // 15 days covered: no word about a short history, and the frieze has no hatched day.
  await expect(detail(page)).not.toContainText('jours d’historique seulement');
  await expect(row(page, 'web-bruyant').getByTestId('rules-week')).toHaveCount(1);
  await expect(row(page, 'web-bruyant').getByTestId('rules-week-missing')).toHaveCount(0);
  // The 5 latest episodes are listed; the count says them all, and the week, whole, is not a lower bound.
  await expect(episodes(page)).toHaveCount(5);
  await expect(detail(page)).not.toContainText('≥');
  await choose(page, 'pic-trafic');
  await expect(detail(page)).toContainText('les 500 objets les plus proches du seuil seulement');
  await expect(detail(page)).toContainText('≥ 50 fois');
});

test('a replay that failed says so, with its cause (simulated answer)', async ({ page }) => {
  await open(page);
  const real = await rules(page);
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules*`, async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.items = real.map((r) => (r.name === 'pic-trafic' ? { ...r, replay: { state: 'failed', reason: 'timeout' } } : r));
    await route.fulfill({ response, json });
  });
  await shown(page);
  await choose(page, 'pic-trafic');
  await expect(detail(page)).toContainText('rejeu impossible : timeout');
  await expect(detail(page)).not.toContainText('aurait sonné');
});

test('a rule already crossed at the first reading says it rang since before a time (simulated answer)', async ({ page }) => {
  await open(page);
  const since = Date.now() - 3 * H;
  const over = [{ name: 'web.pages', value: 500 }];
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules*`, async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.items = json.items.map((r: RuleAnswer) => {
      if (r.name === 'pic-trafic') return { ...r, state_now: { state: 'crossed', since, since_before: true, objects: 2, waiting: 0, measured: 2, over } };
      if (r.name === 'web-bruyant') return { ...r, state_now: { state: 'crossed', since, objects: 1, waiting: 0, measured: 1, over } };
      return r;
    });
    await route.fulfill({ response, json });
  });
  await shown(page);
  await expect(row(page, 'pic-trafic').locator('g.name')).toContainText(/sonne depuis avant .+/);
  await expect(row(page, 'pic-trafic')).toContainText('et 1 autre');
  await expect(row(page, 'web-bruyant').locator('g.name')).toContainText(/sonne depuis (?!avant).+/);
});

test('the key of a curve recalls what the rule would have done', async ({ page }) => {
  await open(page);
  await page.goto(`/c/${CLUSTER}/t/web.pages?tab=curves&win=24h`);
  const key = page.getByTestId('curve-topic_end').getByTestId('curve-rules').locator('li[data-rule="web-bruyant"]');
  await expect(key).toContainText('web-bruyant > 118');
  await expect(key.getByTestId('curve-replay')).toHaveText(/^aurait sonné \d+ fois sur 3 jours, tout le cluster compté$/);
  // A relative rule says it in its note.
  await expect(page.getByTestId('curve-replay-pic-trafic')).toHaveText(/^aurait sonné \d+ fois? sur 3 jours, tout le cluster compté$/);
});

test('without any rule the view says so', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'alice');
  // `alice` has no role on kafka4-replay: its rules are not hers to read, and the cluster is not there for her.
  expect((await page.request.get(`/api/v1/clusters/${CLUSTER}/rules`)).status()).toBe(404);
  await page.goto('/c/banc/alerts?view=rules');
  await expect(page.getByTestId('rules-empty')).toContainText('Aucune règle à vous.');
  // The shipped rules already watch the cluster; no example to copy, and no button for someone who does not write the rules.
  await expect(page.getByTestId('rules-top')).toContainText(/\d+ veillent/);
  await expect(page.getByTestId('rules-board').locator('pre')).toHaveCount(0);
  await expect(page.getByTestId('rules-new')).toHaveCount(0);
  await expect(page.getByTestId('rules-empty-new')).toHaveCount(0);
  await expect(page.locator('[data-testid="rules-lane"][data-id^="rule:"]')).toHaveCount(0);
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`);
  await expect(page.getByRole('main')).toContainText(`Le cluster « ${CLUSTER} » n’est pas configuré.`);
  await expect(page.getByTestId('rules-board')).toHaveCount(0);
  await expect(page.getByTestId('rules-lane')).toHaveCount(0);
});
