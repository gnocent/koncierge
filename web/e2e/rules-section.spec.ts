import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { rulesTable } from './exploitation-helpers';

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

const row = (page: Page, name: string) => page.locator(`[data-testid="rule"][data-name="${name}"]`);
const episodes = (page: Page, name: string) => page.locator(`[data-testid="rule-episodes"][data-name="${name}"]`);

async function open(page: Page) {
  test.setTimeout(300_000);
  await replayed(page);
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`);
  await rulesTable(page);
  await expect(row(page, 'chute-production').getByTestId('rule-count')).toBeVisible();
}

test('the section lists the rules of the cluster between the running alerts and the silences', async ({ page }) => {
  await open(page);
  // The rules are a view of their own since the page of the alerts of v29 (frame of 26/11, 18 h): two zones, the shipped problems above the table (v30, D2).
  // Since the v34 the silences are a zone of the pane of the rules (AL-7), after them.
  await expect(page.locator('section.zone h2')).toHaveText(['Règles livrées', 'Règles', 'Silences']);
  await expect(page.getByTestId('rules-summary')).toHaveText(`7 règles s’appliquent à ${CLUSTER}`);
  expect(await page.getByTestId('rule').evaluateAll((els) => els.map((e) => e.getAttribute('data-name')))).toEqual([
    'chute-production',
    'pic-trafic',
    'retard-inatteignable',
    'web-bruyant',
    'creux-web',
    LONG,
    'topics-prod-recrees',
  ]);
  const chute = row(page, 'chute-production');
  await expect(chute.getByTestId('rule-condition')).toHaveText('topic.produced a chuté de plus de 50 % par rapport à hier · pendant 1 min');
  await expect(chute).toContainText('match ^prod\\.');
  await expect(chute).toContainText('à traiter');
  await expect(row(page, 'pic-trafic').getByTestId('rule-condition')).toHaveText('topic.produced a augmenté de plus de 100 % par rapport à une heure plus tôt · pendant 5 min');
  await expect(row(page, 'web-bruyant').getByTestId('rule-condition')).toHaveText('topic.produced > 118 msg/s');
  // Read only for this account (admin is not a super administrator), and said where the rules are written.
  await expect(page.getByTestId('rules-declare')).toHaveText('Les règles se créent et se règlent ici ; elles sont gardées dans les réglages (section alerts).');
  await expect(page.getByTestId('rules-approx')).toHaveText('rejeu approché : pas de 5 min, silences et redémarrages ignorés.');
  await expect(page.getByTestId('rules').getByRole('button', { name: /modifier|supprimer|ajouter/i })).toHaveCount(0);
});

test('a fall of production says how many times it would have rung, and its episodes name the topics', async ({ page }) => {
  await open(page);
  const chute = row(page, 'chute-production');
  // The preset drops prod.commandes at 30 h, prod.paiements at 46 h and prod.stocks from 66 h, which runs at the end of the replay;
  // prod.audit falls too, under the floor of the rule.
  await expect(chute.getByTestId('rule-count')).toContainText(/^aurait sonné ([3-9]|\d{2,}) fois · /);
  await expect(chute.getByTestId('rule-count')).toContainText('au total');
  await expect(episodes(page, 'chute-production')).toHaveCount(0);
  await chute.getByTestId('rule-toggle').click();
  const list = episodes(page, 'chute-production');
  await expect(list).toBeVisible();
  const tops = await list.getByTestId('rule-episode').evaluateAll((els) => els.map((e) => (e.querySelectorAll('td')[3] as HTMLElement).innerText.trim()));
  for (const topic of ['prod.commandes', 'prod.paiements', 'prod.stocks']) expect(tops).toContain(topic);
  // The long fall of prod.stocks is not over at the end of the history.
  const stocks = list.getByTestId('rule-episode').filter({ has: page.getByRole('link', { name: 'prod.stocks' }) }).first();
  await expect(stocks).toContainText('en cours');
  await expect(stocks.getByTestId('rule-top')).toHaveAttribute('href', `/c/${CLUSTER}/t/prod.stocks`);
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
  // A click on the row folds the list again.
  await chute.getByTestId('rule-condition').click();
  await expect(episodes(page, 'chute-production')).toHaveCount(0);
});

test('the frieze covers the window, and what is not covered is hatched', async ({ page }) => {
  await open(page);
  const bars = row(page, 'chute-production').locator('.fr i');
  await expect(bars).toHaveCount(15);
  // 71 hours of history: three days drawn, the twelve before are hatched, as a cluster followed for three days is.
  const hatched = await bars.evaluateAll((els) => els.filter((e) => e.classList.contains('n')).length);
  expect(hatched).toBeGreaterThanOrEqual(11);
  expect(hatched).toBeLessThanOrEqual(12);
  await expect(row(page, 'chute-production')).toContainText('3 jours d’historique seulement');
});

test('a rule that never rings says 0 times, with nothing to unfold', async ({ page }) => {
  await open(page);
  const calm = row(page, 'retard-inatteignable');
  await expect(calm.getByTestId('rule-count')).toHaveText('aurait sonné 0 fois');
  await expect(calm.getByTestId('rule-toggle')).toHaveCount(0);
  await expect(calm.getByTestId('rule-state')).toHaveText('calme');
  await expect(calm.locator('.fr i:not(.n)').first()).toHaveClass(/z/);
});

test('a rule on a metric with no series says it cannot be replayed, and a long name is cut', async ({ page }) => {
  await open(page);
  const net = row(page, LONG);
  await expect(net.getByTestId('rule-unreplayable')).toHaveText('non rejouable');
  await expect(net.getByTestId('rule-count')).toHaveCount(0);
  await expect(net.getByTestId('rule-condition')).toContainText(/^host\.net_receive_bytes > .+ · pendant 15 min$/);
  // The whole name is the tooltip of the cut one.
  await expect(net.locator('.nm')).toHaveAttribute('title', LONG);
  const cut = await net.locator('.nm').evaluate((e) => e.scrollWidth > e.clientWidth);
  expect(cut).toBe(true);
});

test('a rule on events counts the batches of the journal and gives their dates', async ({ page }) => {
  await open(page);
  const ev = row(page, 'topics-prod-recrees');
  await expect(ev.getByTestId('rule-condition')).toHaveText('à chaque topic_deleted, topic_created sur ^prod\\.');
  await expect(ev.getByTestId('rule-state')).toHaveText('—');
  // The preset deletes prod.referentiel at 44 h and makes it again half an hour later: two batches.
  await expect(ev.getByTestId('rule-count')).toHaveText('a sonné 2 fois');
  await expect(ev).toContainText('compté dans le journal, pas rejoué');
  await ev.getByTestId('rule-toggle').click();
  const eps = episodes(page, 'topics-prod-recrees').getByTestId('rule-episode');
  await expect(eps).toHaveCount(2);
  await expect(eps.first()).toContainText('prod.referentiel');
  await expect(eps.last()).toContainText('prod.referentiel');
  const answer = (await rules(page)).find((r) => r.name === 'topics-prod-recrees')!.replay.episodes!;
  const [created, deleted] = answer; // the most recent first
  // The dates of the preset count from the creation of the simulated cluster, which `replay.from` is not: that one is the first slice
  // the collector read, 40 to 60 minutes later at 6000x (the clock runs while the clusters open), aligned on 10 minutes, and it moves
  // with the load of the machine. The drop of prod.commandes at 30 h is on the same origin, and the rule sees it 5 to 10 minutes after
  // it begins: the batch is 14 h after it, give or take half an hour.
  const falls = (await rules(page)).find((r) => r.name === 'chute-production')!.replay.episodes!.filter((e) => e.top === 'prod.commandes');
  expect(falls.some((e) => Math.abs(deleted.start - e.start - 14 * H) < 0.5 * H)).toBe(true);
  expect(created.start - deleted.start).toBeGreaterThan(0.4 * H);
  expect(created.start - deleted.start).toBeLessThan(0.7 * H);
});

test('the words that qualify a replay: 5 minutes, short history, noisy rule', async ({ page }) => {
  await open(page);
  // A duration under 5 minutes is played at 5.
  await expect(row(page, 'chute-production')).toContainText('rejouée au pas de 5 min');
  await expect(row(page, 'creux-web')).toContainText('rejouée au pas de 5 min');
  await expect(row(page, 'pic-trafic')).not.toContainText('rejouée au pas de 5 min');
  await expect(row(page, 'web-bruyant')).toContainText('rejouée au pas de 5 min');
  // A rule that rings at each peak of the day: a few times, not enough for « très sensible ». (It rang dozens of
  // times while a rate was divided by 300 s whatever the real time between two samples: that noise was the defect.)
  await expect(row(page, 'web-bruyant').getByTestId('rule-count')).toContainText(/^aurait sonné [1-9]\d? fois/);
  await expect(row(page, 'web-bruyant')).not.toContainText('très sensible');
  // The event rule has the window of the journal, not of the series: no word about the days of history.
  await expect(row(page, 'topics-prod-recrees')).not.toContainText('jours d’historique seulement');
});

test('what the cluster cannot make of the replay is said: very sensitive, cut list, capped, still being computed (simulated answer)', async ({ page }) => {
  await open(page);
  // The preset has no rule that rings a hundred times over 72 hours: the answer of the route is changed on its way to the page.
  const real = await rules(page);
  const day = 86_400_000;
  const to = real[0].replay.to!;
  // 50 episodes, one every 7 hours: they cover the 15 days that the 312 of the answer are over.
  const many = Array.from({ length: 50 }, (_, i) => ({ start: to - (i + 1) * 7 * H, end: to - (i + 1) * 7 * H + 600_000, duration_ms: 600_000, objects: 2, top: `prod.t${i}` }));
  let asked = 0;
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules`, async (route) => {
    asked++;
    const items = real.map((r) => {
      if (r.name === 'web-bruyant') return { ...r, replay: { ...r.replay, count: 312, total_ms: 312 * 600_000, from: to - 15 * day, episodes: many } };
      if (r.name === 'pic-trafic') return { ...r, replay: { ...r.replay, capped: true } };
      // The first answers do not have the replay of this one yet.
      if (r.name === 'creux-web' && asked < 3) return { ...r, replay: { state: 'pending' } };
      return r;
    });
    await route.fulfill({ json: { items } });
  });
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`);
  await rulesTable(page);
  const noisy = row(page, 'web-bruyant');
  await expect(noisy.getByTestId('rule-count')).toContainText('aurait sonné 312 fois · ');
  await expect(noisy.locator('[data-kind="sensitive"]')).toContainText('très sensible : plus de 100 fois sur 15 jours');
  // 15 days covered: no word about a short history, and the frieze has no hatched day.
  await expect(noisy).not.toContainText('jours d’historique seulement');
  expect(await noisy.locator('.fr i.n').count()).toBe(0);
  await noisy.getByTestId('rule-toggle').click();
  await expect(episodes(page, 'web-bruyant')).toContainText('les 50 derniers épisodes sur 312');
  await expect(episodes(page, 'web-bruyant').getByTestId('rule-episode')).toHaveCount(50);
  await expect(row(page, 'pic-trafic').locator('[data-kind="capped"]')).toHaveText('les 500 objets les plus proches du seuil seulement');
  // Still being computed: said, and asked again by itself until it is there.
  await expect(row(page, 'creux-web').getByTestId('rule-pending')).toHaveText('calcul en cours…');
  await expect(row(page, 'creux-web').getByTestId('rule-count')).toBeVisible({ timeout: 20_000 });
  expect(asked).toBeGreaterThanOrEqual(3);
});

test('a replay that failed says so, with its cause (simulated answer)', async ({ page }) => {
  await open(page);
  const real = await rules(page);
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules`, async (route) => {
    await route.fulfill({ json: { items: real.map((r) => (r.name === 'pic-trafic' ? { ...r, replay: { state: 'failed', reason: 'timeout' } } : r)) } });
  });
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`);
  await rulesTable(page);
  await expect(row(page, 'pic-trafic').getByTestId('rule-failed')).toHaveText('rejeu impossible : timeout');
  await expect(row(page, 'pic-trafic').getByTestId('rule-count')).toHaveCount(0);
});

test('a rule already crossed at the first reading says it rang since before a time (simulated answer)', async ({ page }) => {
  await open(page);
  const real = await rules(page);
  const since = Date.now() - 3 * H;
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules`, async (route) => {
    const items = real.map((r) => {
      if (r.name === 'pic-trafic') return { ...r, state_now: { state: 'crossed', since, since_before: true, objects: 2 } };
      if (r.name === 'web-bruyant') return { ...r, state_now: { state: 'crossed', since, objects: 1 } };
      return r;
    });
    await route.fulfill({ json: { items } });
  });
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`);
  await rulesTable(page);
  await expect(row(page, 'pic-trafic').getByTestId('rule-state')).toHaveText(/^sonne depuis avant .+ · 2 /);
  await expect(row(page, 'web-bruyant').getByTestId('rule-state')).toHaveText(/^sonne depuis (?!avant).+ · 1 /);
});

test('the key of a curve recalls what the rule would have done', async ({ page }) => {
  await open(page);
  await page.goto(`/c/${CLUSTER}/t/web.pages?tab=curves&win=24h`);
  const key = page.getByTestId('curve-topic_end').getByTestId('curve-rules').locator('li[data-rule="web-bruyant"]');
  await expect(key).toContainText('web-bruyant > 118');
  await expect(key.getByTestId('curve-replay')).toHaveText(/^aurait sonné \d+ fois sur 3 jours$/);
  // A relative rule says it in its note.
  await expect(page.getByTestId('curve-replay-pic-trafic')).toHaveText(/^aurait sonné \d+ fois? sur 3 jours$/);
});

test('without any rule the view says so', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'alice');
  // `alice` has no role on kafka4-replay: its rules are not hers to read, and the cluster is not there for her.
  expect((await page.request.get(`/api/v1/clusters/${CLUSTER}/rules`)).status()).toBe(404);
  await page.goto('/c/banc/alerts?view=rules');
  await expect(page.getByTestId('rules-empty')).toContainText('Aucune règle créée.');
  await expect(page.getByTestId('rules-empty')).toContainText('Les règles se créent et se règlent ici ; elles sont gardées dans les réglages (section alerts).');
  // Figure 5a: the shipped problems already watch the cluster; no example to copy, and no button for someone who does not write the rules.
  await expect(page.getByTestId('rules-empty')).toContainText('problèmes livrés veillent déjà sur ce cluster');
  await expect(page.getByTestId('rules-empty').locator('pre')).toHaveCount(0);
  await expect(page.getByTestId('rules-new')).toHaveCount(0);
  await expect(page.getByTestId('rules-empty-new')).toHaveCount(0);
  await expect(page.getByTestId('rule')).toHaveCount(0);
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`);
  await expect(page.getByTestId('rule')).toHaveCount(0);
  await expect(page.getByTestId('rules-section')).toHaveCount(0);
});
