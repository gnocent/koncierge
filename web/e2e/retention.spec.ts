import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, groupTab, expectGroupView } from './conso-helpers';
import { todo } from './frame-helpers';

// The corridor of retention of a group (v16, item 11, criterion 10): the view « Rétention » of
// the page of a group, one small chart per partition, the most threatened first. The cluster `verdicts` has a group that the retention
// has caught (archivage-sessions, on a topic kept 5 minutes); its series are those of the replay, 15 minutes, so that nothing is
// projected there. The projections (the zones, the dates, the states that say they cannot project) are drawn from an answer that the
// spec writes itself, whose series are straight lines, for the route of the corridor of that group.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const GROUP = 'archivage-sessions';
const CORRIDOR = new RegExp(`/api/v1/clusters/verdicts/groups/${GROUP}/retention(\\?|$)`);

/** The corridor of the group, asked until the replay has made its two partitions overrun, from the readings before the last 5 minutes. */
const caught = (page: Page) =>
  expect
    .poll(
      async () => {
        const r = await page.request.get(`/api/v1/clusters/verdicts/groups/${GROUP}/retention`);
        if (!r.ok()) return -1;
        const body = await r.json();
        return (body.items as { overrun_at?: number }[]).every((i) => (i.overrun_at ?? Infinity) < body.to - 300_000) ? body.summary.zones.overrun : 0;
      },
      { timeout: 120_000, intervals: [1000] },
    )
    .toBe(2);

/** The group is known to the page once the first reading of the cluster is made. */
const known = (page: Page) =>
  expect
    .poll(async () => (await page.request.get(`/api/v1/clusters/verdicts/groups/${GROUP}`)).status(), { timeout: 120_000, intervals: [1000] })
    .toBe(200);

test('the corridor opens from the problem of the home and from the verdict, and says the partitions caught', async ({ page }) => {
  test.setTimeout(150_000);
  await caught(page);

  // From the home: the one group of the problem leads to its corridor.
  await page.goto('/c/verdicts');
  const issue = page.getByTestId('issue-retention_risk');
  await expect(issue).toContainText(GROUP, { timeout: 60_000 });
  await issue.click();
  await expectGroupView(page, 'retention', GROUP);
  // The corridor is read under the tab of the lag; the tab is read by aria-current.
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-retention')).toBeVisible();

  // The page has six tabs: the history, the rebalances and the retention are no tab of their own.
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveText(['Activité', 'Description', 'Retard', 'Membres', 'Réglages', 'Historique']);

  // The summary says the two partitions caught, the messages lost and the retention of the topic.
  const summary = page.getByTestId('retention-summary');
  await expect(summary).toHaveAttribute('data-tone', 'bad');
  await expect(page.getByTestId('retention-overrun')).toHaveText('2 partitions déjà dépassées');
  await expect(summary).toContainText(/\(~[\d\s  ]+ messages perdus\)\./);
  await expect(page.getByTestId('retention-soon')).toHaveCount(0);
  await expect(page.getByTestId('retention-topics')).toHaveText('Rétention de sessions.expirees : 5 min (retention.ms).');
  await expect(page.getByTestId('retention-legend').locator('span')).toHaveCount(8);

  // One chart for each partition, each with its badge and its sentence; no projection on 15 minutes of data, so no future.
  const cards = page.getByTestId('retention-partition');
  await expect(cards).toHaveCount(2);
  await expect(page.getByTestId('retention-chart')).toHaveCount(2);
  await expect(page.getByTestId('retention-badge')).toHaveText(['déjà dépassée', 'déjà dépassée']);
  await expect(page.getByTestId('retention-say').first()).toContainText(/Le plus ancien message encore présent est plus récent que la position du consumer group depuis .+ : ~[\d\s  ]+ messages perdus avant d’être lus\./);
  // The catch is older than the readings (the replay has 15 minutes): red from the first of them, no yellow or orange hour before.
  await expect(cards.first().locator('[data-zone="zr"]')).toHaveCount(1);
  await expect(cards.first().locator('[data-zone="zy"], [data-zone="zo"]')).toHaveCount(0);
  await expect(cards.first().locator('polygon.band')).not.toHaveCount(0);
  await expect(cards.first().locator('path.low')).not.toHaveCount(0);
  await expect(cards.first().locator('polyline.read')).not.toHaveCount(0);
  await expect(cards.first().getByTestId('retention-chart')).not.toContainText('+6 h');
  // Two partitions: nothing more to show.
  await expect(page.getByTestId('retention-all')).toHaveCount(0);

  // From the verdict at the head of the page of the group.
  await page.goto(groupUrl('verdicts', GROUP));
  await expect(page.getByTestId('group-verdict')).toHaveAttribute('data-verdict', 'retention');
  await page.getByTestId('group-verdict-retention').click();
  await expectGroupView(page, 'retention');
  await expect(page.getByTestId('retention-partition')).toHaveCount(2);
  // The verdict stays in the state of the screen (the Summary alone holds its block); its link is for the other views.
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
  const advice = await todo(page);
  await expect(advice.getByTestId('group-advice-proof').first()).toBeVisible();
});

// The retention is read at the foot of the trajectory (0.57): the advice of the verdict offers its link there from the other views, and has none once it is open.
test('the advice of the retention verdict links to the trajectory, and has no link once it is open', async ({ page }) => {
  test.setTimeout(150_000);
  await caught(page);
  await page.goto(groupUrl('verdicts', GROUP, 'members'));
  let advice = await todo(page);
  await expect(advice.getByTestId('group-advice-retention-link')).toHaveAttribute('href', /sub=trajectory/);
  await page.goto(groupUrl('verdicts', GROUP, 'retention'));
  await expect(page.getByTestId('group-retention')).toBeVisible();
  advice = await todo(page);
  await expect(advice.getByTestId('group-advice-proof').first()).toBeVisible();
  await expect(advice.getByTestId('group-advice-retention-link')).toHaveCount(0);
});

test('the line of the problem on the home says the partitions caught and the next deadline', async ({ page }) => {
  test.setTimeout(150_000);
  await caught(page);
  const next = Date.now() + 30 * 60_000;
  // What the server computes of the problem is kept 5 minutes: the page is given the figures it would show once it has them.
  await page.route(/\/api\/v1\/clusters\/verdicts\/issues(\?|$)/, async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    for (const it of body.items ?? []) {
      if (it.kind === 'retention_risk') for (const o of it.items ?? []) Object.assign(o, { overrun: 1, next: { topic: 'sessions.expirees', partition: 3, at: next } });
    }
    await route.fulfill({ response, json: body });
  });
  await page.goto('/c/verdicts');
  await expect(page.getByTestId('issue-retention_risk')).toContainText(`${GROUP} · 1 partition déjà dépassée · prochaine vers`, { timeout: 60_000 });
});

test('the page of a group says the deadline of the corridor, or how close the oldest message is, in French', async ({ page }) => {
  test.setTimeout(150_000);
  await caught(page);
  await known(page);
  const proofs = (...ps: object[]) =>
    page.route(new RegExp(`/api/v1/clusters/verdicts/groups/${GROUP}(\\?|$)`), async (route) => {
      const response = await route.fetch();
      const body = await response.json();
      body.summary.verdict = { name: 'retention', proofs: ps };
      await route.fulfill({ response, json: body });
    });
  // What the server computes needs a corridor with a projection: the page is given the proofs it would show.
  await proofs({ code: 'retention_deadline', values: { topic: 'sessions.expirees', partition: 1, at: Date.now() + 195 * 60_000, remaining_ms: 195 * 60_000 }, text: 'x' });
  await page.goto(`/c/verdicts/g/${GROUP}`);
  await expect(page.getByTestId('group-verdict-proof')).toHaveText(
    /^Au rythme actuel, la rétention rejoint la position du consumer group sur sessions\.expirees partition 1 vers \d{2}[:h]\d{2}, dans environ \d+ h \d{2} : des messages seront perdus avant d’être lus\.$/,
  );
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await proofs({ code: 'retention_near', values: { topic: 'sessions.expirees', topics: 2, age_ms: 20 * HOUR, retention_ms: 24 * HOUR, lag: 300 }, text: 'x' });
  await page.goto(`/c/verdicts/g/${GROUP}`);
  await expect(page.getByTestId('group-verdict-proof')).toHaveText(
    'Le plus ancien message non lu sur sessions.expirees et 1 autre topic a 20 h 00, pour une rétention de 1 j 0 h : peu de marge avant que des messages soient perdus.',
  );
});

const HOUR = 3_600_000;
const STEP = 300;
const BINS = 288;

/** The series of a straight line: `x0` offsets at the date of the answer, `rate` offsets an hour; the start climbs by steps of 1,000. */
function line(at: number, x0: number, rate: number, known = BINS, steps = false): number[] {
  return Array.from({ length: BINS }, (_, i) => {
    if (i < BINS - known) return -1;
    const v = x0 + (rate * ((i + 1 - BINS) * STEP)) / 3600;
    return steps ? Math.floor(v / 1000) * 1000 : Math.round(v);
  });
}

interface Spec {
  partition: number;
  start: [number, number];
  end: [number, number];
  commit: [number, number];
  known?: number;
  more: Record<string, unknown>;
}

/** The answer of the route of the corridor for a group of 20 partitions, at the date `at`. */
function corridor(at: number, all: boolean, live = true) {
  const partition = (s: Spec) => ({
    topic: 'sessions.expirees',
    partition: s.partition,
    start: line(at, ...s.start, s.known, true),
    end: line(at, ...s.end, s.known),
    commit: line(at, ...s.commit, s.known),
    ...s.more,
  });
  // The start climbs 18,000 an hour (5 a second): a group stopped 9,000 behind it is caught in half an hour.
  const base = { start: [1_000_000, 18_000], end: [1_500_000, 18_000] } as const;
  const specs: Spec[] = [
    { partition: 11, start: [1_020_000, 18_000], end: [1_600_000, 18_000], commit: [980_000, 0], more: { zone: 'overrun', overrun_at: at - 2.2 * HOUR, lost: 40_000, purge_rate: 18_000, read_rate: 0 } },
    { partition: 7, ...base, commit: [1_009_000, 0], more: { zone: 'danger', overrun_at: at + HOUR / 2, eta: at + HOUR / 2, purge_rate: 18_000, read_rate: 0 } },
    { partition: 3, ...base, commit: [1_054_000, 0], more: { zone: 'risk', overrun_at: at + 3 * HOUR, eta: at + 3 * HOUR, purge_rate: 18_000, read_rate: 0 } },
    { partition: 0, ...base, commit: [1_360_000, 0], more: { eta: at + 20 * HOUR, purge_rate: 18_000, read_rate: 0 } },
    { partition: 5, start: [600_000, 18_000], end: [1_600_000, 36_000], commit: [1_054_000, 36_000], more: { no_overrun: true, purge_rate: 18_000, read_rate: 36_000 } },
    { partition: 2, ...base, commit: [1_054_000, 0], known: 8, more: { no_projection: 'short_history', history_ms: 40 * 60_000 } },
    { partition: 4, ...base, commit: [1_054_000, 0], more: { no_projection: 'compacted' } },
  ];
  const calm = (p: number): Spec => ({ partition: p, start: [600_000, 18_000], end: [1_600_000, 36_000], commit: [1_054_000, 36_000], more: { no_overrun: true, purge_rate: 18_000, read_rate: 36_000 } });
  const fillers = Array.from({ length: all ? 13 : 5 }, (_, i) => calm(20 + i));
  const items = [...specs, ...fillers].map(partition);
  return {
    at,
    live,
    from: at - 24 * HOUR,
    to: at,
    step: STEP,
    horizon: 21_600,
    group: GROUP,
    total: 20,
    items,
    topics: [
      { topic: 'sessions.expirees', partitions: 19, retention_ms: 3 * 86_400_000, segment_ms: HOUR },
      { topic: 'sessions.etat', partitions: 1, compacted: true },
    ],
    summary: { zones: { overrun: 1, danger: 1, risk: 1 }, lost: 40_000, next: { topic: 'sessions.expirees', partition: 7, at: at + HOUR / 2 } },
  };
}

test('a corridor with a deadline draws its zones, tells each partition and offers all of them', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  const at = Date.now();
  const asked: string[] = [];
  await page.route(CORRIDOR, (route) => {
    const url = route.request().url();
    asked.push(url);
    return route.fulfill({ json: corridor(at, url.includes('all=1')) });
  });
  await page.goto(`/c/verdicts/g/${GROUP}?view=topics&sub=trajectory`);

  // The summary: the caught, then the nearest deadline from the date of the answer, and the retention of the topic.
  const summary = page.getByTestId('retention-summary');
  await expect(summary).toHaveAttribute('data-tone', 'bad');
  await expect(page.getByTestId('retention-overrun')).toHaveText('1 partition déjà dépassée');
  await expect(summary).toContainText('(~40 000 messages perdus), 2 rattrapées dans les 6 h');
  await expect(page.getByTestId('retention-soon')).toHaveText('2 rattrapées dans les 6 h');
  await expect(summary).toContainText(/: la première, sessions\.expirees partition 7, vers (\d{2}:\d{2}|\d{2}\/\d{2} \d{2}:\d{2}), dans 30 min\./);
  await expect(page.getByTestId('retention-topics')).toHaveText('Rétention de sessions.expirees : 3 j (retention.ms), segments de 1 h.');

  // The compacted partition has no chart: its topic says it.
  const card = (p: number) => page.locator(`[data-testid="retention-partition"][data-partition="${p}"]`);
  await expect(page.getByTestId('retention-partition')).toHaveCount(11);
  await expect(card(4)).toHaveCount(0);
  await expect(page.getByTestId('retention-compacted')).toHaveText('sessions.etat est compacté : la compaction ne purge pas par l’âge, aucun dépassement à prévoir.');

  // Already caught: red after the catch, with the past of the zones, and no dot to put on the future.
  await expect(card(11).getByTestId('retention-badge')).toHaveText('déjà dépassée');
  await expect(card(11)).toHaveAttribute('data-status', 'overrun');
  await expect(card(11).locator('[data-zone="zr"]')).toHaveCount(1);
  await expect(card(11).locator('[data-zone="zo"]')).toHaveCount(1);
  await expect(card(11).getByTestId('retention-hit')).toHaveCount(0);
  await expect(card(11).getByTestId('retention-say')).toHaveText(/^Le plus ancien message encore présent est plus récent que la position du consumer group depuis 2 h 1\d : ~40\s000 messages perdus avant d’être lus\.$/);

  // In the last hour: orange, then red; the dot where the trends meet.
  await expect(card(7).getByTestId('retention-badge')).toHaveText(/^dépassement vers (\d{2}:\d{2}|\d{2}\/\d{2} \d{2}:\d{2}) · dans moins d’1 h$/);
  await expect(card(7).getByTestId('retention-badge')).toHaveClass(/tone-bad/);
  await expect(card(7).locator('[data-zone="zy"]')).toHaveCount(1);
  await expect(card(7).locator('[data-zone="zo"]')).toHaveCount(1);
  await expect(card(7).locator('[data-zone="zr"]')).toHaveCount(1);
  await expect(card(7).getByTestId('retention-hit')).toHaveCount(1);
  await expect(card(7).getByTestId('retention-chart')).toContainText('+6 h');
  await expect(card(7).locator('line.lowp')).toHaveCount(1);
  await expect(card(7).locator('line.readp')).toHaveCount(1);
  await expect(card(7).getByTestId('retention-say')).toHaveText('Dans environ 30 min au rythme actuel : la rétention purge 18 k msg/h, le consumer group en lit 0 msg/h.');

  // Within six hours: in the yellow zone now, the warning colour of the badge; the orange hour and the red after are ahead.
  await expect(card(3).getByTestId('retention-badge')).toHaveClass(/tone-warn/);
  await expect(card(3).locator('[data-zone="zy"]')).toHaveCount(1);
  await expect(card(3).locator('[data-zone="zo"]')).toHaveCount(1);
  await expect(card(3).locator('[data-zone="zr"]')).toHaveCount(1);
  await expect(card(3).getByTestId('retention-hit')).toHaveCount(1);

  // Beyond the horizon: no zone, no dot, but the date is said.
  await expect(card(0).getByTestId('retention-badge')).toHaveText('dans plus de 6 h');
  await expect(card(0).getByTestId('retention-zone')).toHaveCount(0);
  await expect(card(0).getByTestId('retention-hit')).toHaveCount(0);
  await expect(card(0).locator('line.lowp')).toHaveCount(1);
  await expect(card(0).getByTestId('retention-say')).toHaveText('Au rythme actuel, rattrapée dans environ 20 h 00 (purge 18 k msg/h, lecture 0 msg/h).');

  // A group that reads faster than the purge.
  await expect(card(5).getByTestId('retention-badge')).toHaveText('pas de dépassement');
  await expect(card(5).getByTestId('retention-badge')).toHaveClass(/tone-ok/);
  await expect(card(5).getByTestId('retention-zone')).toHaveCount(0);
  await expect(card(5).getByTestId('retention-say')).toContainText('aucun dépassement à prévoir');

  // Under two hours of data: the corridor of what is known, nothing projected.
  await expect(card(2).getByTestId('retention-badge')).toHaveText('historique court');
  await expect(card(2).getByTestId('retention-say')).toHaveText('Pas assez d’historique pour projeter (40 min).');
  await expect(card(2).locator('line.lowp')).toHaveCount(0);
  await expect(card(2).getByTestId('retention-chart')).not.toContainText('+6 h');

  // Twenty partitions: all of them on request, asked of the server with all=1.
  expect(asked.every((u) => !u.includes('all=1'))).toBe(true);
  await page.getByTestId('retention-all').click();
  await expect(page.getByTestId('retention-all')).toHaveText('Voir les 12 plus menacées');
  await expect(page.getByTestId('retention-partition')).toHaveCount(19);
  expect(asked.some((u) => u.includes('all=1'))).toBe(true);
  await page.getByTestId('retention-all').click();
  await expect(page.getByTestId('retention-partition')).toHaveCount(11);
});

test('a view at a past date has no future, and a group in good order says it', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  const at = Date.now() - 3 * HOUR;
  const past = corridor(at, false, false);
  past.items = past.items
    .filter((p) => [11, 5].includes(p.partition))
    .map((p) => (p.partition === 11 ? { ...p, purge_rate: undefined, read_rate: undefined, no_projection: 'past' } : { ...p, no_overrun: undefined, purge_rate: undefined, read_rate: undefined, no_projection: 'past' }));
  past.total = 2;
  past.topics = [past.topics[0]];
  past.summary = { zones: { overrun: 1, danger: 0, risk: 0 }, lost: 40_000, next: undefined as never };
  await page.route(CORRIDOR, (route) => route.fulfill({ json: past }));
  await page.goto(`/c/verdicts/g/${GROUP}?view=topics&sub=trajectory`);
  const cards = page.getByTestId('retention-partition');
  await expect(cards).toHaveCount(2);
  // A fact is told, a projection is not.
  await expect(cards.nth(0).getByTestId('retention-badge')).toHaveText('déjà dépassée');
  await expect(cards.nth(1).getByTestId('retention-badge')).toHaveText('pas de projection');
  await expect(cards.nth(1).getByTestId('retention-say')).toHaveText('Vue à une date passée : le couloir finit à cette date, rien n’est projeté.');
  await expect(page.getByTestId('retention-chart')).toHaveCount(2);
  for (const c of await page.getByTestId('retention-chart').all()) await expect(c).not.toContainText('+6 h');
  await expect(page.getByTestId('retention-summary')).toContainText('1 partition déjà dépassée');
});

test('a corridor that cannot be read, or that has nothing to show, says so', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  await page.route(CORRIDOR, (route) => route.fulfill({ status: 500, json: { code: 'internal', error: 'boom' } }));
  await page.goto(`/c/verdicts/g/${GROUP}?view=topics&sub=trajectory`);
  await expect(page.getByTestId('retention-failed')).toHaveText('Le couloir de rétention n’a pas pu être lu.');
  await page.unroute(CORRIDOR);
  await page.route(CORRIDOR, (route) => route.fulfill({ json: { ...corridor(Date.now(), false), total: 0, items: [], topics: [], summary: { zones: { overrun: 0, danger: 0, risk: 0 } } } }));
  await page.goto(`/c/verdicts/g/${GROUP}`);
  await groupTab(page, 'retention');
  await expect(page.getByTestId('retention-empty')).toContainText('ne commite aucune partition');
});

/** The partitions of the review that follows the first release of the view: the age of the message, the segments, a catch recovered from. */
function review(at: number) {
  const flat = (v: number) => Array.from({ length: BINS }, () => v);
  const partition = (p: number, more: Record<string, unknown>, start = flat(1_000_000), commit = flat(1_050_000)) => ({
    topic: 'sessions.expirees',
    partition: p,
    start,
    end: line(at, 1_900_000, 18_000),
    commit,
    ...more,
  });
  const age = { method: 'age', read_rate: 0, write_rate: 18_000 };
  return {
    at,
    live: true,
    from: at - 24 * HOUR,
    to: at,
    step: STEP,
    horizon: 21_600,
    group: GROUP,
    total: 9,
    items: [
      // Already caught, on a compacted topic: a fact that the page must not hide.
      partition(9, { zone: 'overrun', overrun_at: at - HOUR, lost: 1200, no_projection: 'compacted' }),
      // The age of the message says 3 h 48 at the earliest, a segment later at the latest.
      partition(1, { ...age, zone: 'risk', eta: at + 3.8 * HOUR, eta_late: at + 30 * HOUR, overrun_at: at + 3.8 * HOUR }),
      // Only the latest date is known, within the hour: danger.
      partition(2, { ...age, zone: 'danger', eta_late: at + 40 * 60_000, overrun_at: at + 40 * 60_000 }),
      // Caught this morning, the group started again since.
      partition(3, { overrun_seen_at: at - 6 * HOUR, lost: 31_700, purge_rate: 18_000, read_rate: 18_000, method: 'steps', no_overrun: true }),
      // The date came and no reading says it yet.
      partition(4, { method: 'steps', purge_rate: 18_000, read_rate: 0, eta: at - 20 * 60_000 }),
      // Beyond the horizon, by age.
      partition(5, { ...age, eta: at + 11 * HOUR, eta_late: at + 36 * HOUR }),
      // The age of the message does not grow (the group reads at the pace of the writes).
      partition(6, { method: 'age', read_rate: 9_000, write_rate: 9_100, no_overrun: true }),
      // Segments too far apart.
      partition(7, { no_projection: 'segments' }),
      // A date beyond the horizon whose earliest date has passed: the latest one is all there is.
      partition(8, { ...age, eta: at - HOUR, eta_late: at + 20 * HOUR }),
    ],
    topics: [{ topic: 'sessions.expirees', partitions: 8, retention_ms: 3 * 86_400_000 }, { topic: 'sessions.etat', partitions: 1, compacted: true }],
    summary: { zones: { overrun: 1, danger: 1, risk: 1 }, lost: 1200, resumed: 1, resumed_lost: 31_700, next: { topic: 'sessions.expirees', partition: 2, at: at + 40 * 60_000 } },
  };
}

test('a corridor by the age of the message says the dates, the intervals and what it cannot project', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  const at = Date.now();
  await page.route(CORRIDOR, (route) => route.fulfill({ json: review(at) }));
  await page.goto(`/c/verdicts/g/${GROUP}?view=topics&sub=trajectory`);
  const card = (p: number) => page.locator(`[data-testid="retention-partition"][data-partition="${p}"]`);
  const clock = '(\\d{2}:\\d{2}|\\d{2}/\\d{2} \\d{2}:\\d{2})';

  // A caught partition of a compacted topic is not hidden (the zone says it); the compacted topic has no card of its own.
  await expect(card(9)).toHaveCount(1);
  await expect(card(9).getByTestId('retention-badge')).toHaveText('déjà dépassée');

  // The earliest date from the age, the interval in the sentence, the latest one drawn.
  await expect(card(1).getByTestId('retention-badge')).toHaveText(new RegExp(`^dépassement dès ${clock}$`));
  await expect(card(1).getByTestId('retention-say')).toHaveText(new RegExp(`^Entre ${clock} et ${clock}, selon la fermeture du segment`));
  await expect(card(1).locator('[data-zone="zy"]')).toHaveCount(1);
  await expect(card(1).getByTestId('retention-hit')).toHaveCount(1);
  await expect(card(1).getByTestId('retention-late')).toHaveCount(1);
  // The start climbs by segments: its line is not projected, the position's is.
  await expect(card(1).locator('line.lowp')).toHaveCount(0);
  await expect(card(1).locator('line.readp')).toHaveCount(1);

  // Without an earliest date: the latest, and the danger of the hour said in words, not only in colour.
  await expect(card(2).getByTestId('retention-badge')).toHaveText(new RegExp(`^au plus tard vers ${clock} · dans moins d’1 h$`));
  await expect(card(2)).toHaveAttribute('data-status', 'danger');

  // Recovered: the fact stays.
  await expect(card(3).getByTestId('retention-badge')).toHaveText(new RegExp(`^dépassée à ${clock}$`));
  await expect(card(3).getByTestId('retention-say')).toHaveText(new RegExp(`^Dépassée à ${clock}, ~31\\s700 messages perdus ; le consumer group a repris depuis\\.$`));
  await expect(card(3).getByTestId('retention-seen')).toHaveCount(1);

  // The date has come: no zone, the page waits.
  await expect(card(4).getByTestId('retention-badge')).toHaveText('échéance dépassée');
  await expect(card(4).getByTestId('retention-say')).toHaveText('Échéance dépassée, en attente du relevé.');
  await expect(card(4).getByTestId('retention-zone')).toHaveCount(0);

  // Beyond six hours by age; and when the earliest date has passed, only the latest.
  await expect(card(5).getByTestId('retention-badge')).toHaveText('dans plus de 6 h');
  await expect(card(8).getByTestId('retention-badge')).toHaveText(new RegExp(`^au plus tard vers ${clock}$`));

  // Safe, with the two rates; no date to give for segments too far apart.
  await expect(card(6).getByTestId('retention-badge')).toHaveText('pas de dépassement');
  await expect(card(6).getByTestId('retention-say')).toContainText('9 k msg/h');
  await expect(card(6).getByTestId('retention-say')).toContainText('9,1 k msg/h');
  await expect(card(6).getByTestId('retention-say')).toContainText('aucun dépassement à prévoir');
  await expect(card(7).getByTestId('retention-badge')).toHaveText('segments espacés');
  await expect(card(7).getByTestId('retention-say')).toContainText('Segments trop espacés pour projeter');
  await expect(card(7).getByTestId('retention-chart')).not.toContainText('+6 h');

  // The summary: the caught ones by number, the recovered one, the date that has come.
  const summary = page.getByTestId('retention-summary');
  await expect(page.getByTestId('retention-overrun-parts')).toHaveText('Partitions déjà dépassées : sessions.expirees/9.');
  await expect(page.getByTestId('retention-resumed')).toHaveText(/^1 partition dépassée plus tôt, reprise depuis \(~31\s700 messages perdus\)\.$/);
  await expect(page.getByTestId('retention-due')).toHaveText('1 échéance passée, en attente du relevé.');
  await expect(summary).not.toContainText('Aucune partition');
});

test('the banner does not reassure when nothing could be projected, and says no more of the stream of offsets', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  const at = Date.now();
  const none = review(at);
  none.items = none.items.filter((p) => p.partition === 7);
  none.total = 1;
  none.summary = { zones: { overrun: 0, danger: 0, risk: 0 } } as never;
  await page.route(CORRIDOR, (route) => route.fulfill({ json: none }));
  await page.goto(`/c/verdicts/g/${GROUP}?view=topics&sub=trajectory`);
  await expect(page.getByTestId('retention-summary')).toContainText('Pas de projection possible');
  await expect(page.getByTestId('retention-summary')).not.toContainText('Aucune partition');
  await expect(page.getByTestId('retention-summary')).toHaveAttribute('data-tone', 'none');

  // One partition projected, and safe: the reassuring sentence.
  const safe = review(at);
  safe.items = safe.items.filter((p) => p.partition === 6);
  safe.total = 1;
  safe.summary = { zones: { overrun: 0, danger: 0, risk: 0 } } as never;
  await page.unroute(CORRIDOR);
  await page.route(CORRIDOR, (route) => route.fulfill({ json: safe }));
  await page.goto(`/c/verdicts/g/${GROUP}`);
  await groupTab(page, 'retention');
  await expect(page.getByTestId('retention-summary')).toContainText('Aucune partition n’est rattrapée par la rétention dans les 6 h');
  // The stream of __consumer_offsets does not change what the black line is made of: nothing is said of it.
  await expect(page.getByTestId('retention-captures')).toHaveCount(0);
});
