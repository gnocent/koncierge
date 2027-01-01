import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';
import { problems } from './physique-helpers';
import { todo } from './frame-helpers';

// The retention against a consumer group (v16, item 11, criterion 10). On the Lag tab of the group (0.59) it is told partition by
// partition, in the right column, and for the whole group in the bubble of the margin. The cluster `verdicts` has a group that the retention
// has caught (archivage-sessions, on a topic kept 5 minutes); its series are those of the replay, 15 minutes, so that nothing is
// projected there. The projections (the zones, the dates, the states that say they cannot project) are told from an answer that the
// spec writes itself, for the route of the corridor of that group.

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

// A reading that a test has not awaited must not fall in the next one.
test.afterEach(({ page }) => page.unrouteAll({ behavior: 'ignoreErrors' }));

/** One partition of the group, chosen on the Lag tab: what the retention does to it is told in the right column. */
const chosen = (p = 0) => `/c/verdicts/g/${GROUP}?view=topics&lu=partition%3Asessions.expirees%2F${p}`;
const sheet = (page: Page) => page.getByTestId('group-part-sheet');
const line_ = (page: Page, id: string) => page.getByTestId(`group-part-sheet-${id}`);

/** The group is known to the page once the first reading of the cluster is made. */
const known = (page: Page) =>
  expect
    .poll(async () => (await page.request.get(`/api/v1/clusters/verdicts/groups/${GROUP}`)).status(), { timeout: 120_000, intervals: [1000] })
    .toBe(200);

test('the retention opens from the problem of the home and from the verdict, and says the partitions caught', async ({ page }) => {
  test.setTimeout(150_000);
  await caught(page);

  // From the home: the one group of the problem leads to its corridor.
  await page.goto('/c/verdicts');
  await problems(page, 'retention_risk');
  const issue = page.getByTestId('issue-retention_risk');
  await expect(issue).toContainText('1 consumer group', { timeout: 60_000 });
  await issue.click();
  await page.getByTestId('issues-panel').getByRole('link', { name: GROUP }).click();
  await expect(page).toHaveURL(new RegExp(`/g/${GROUP}\\?(?=.*view=topics)(?=.*sub=retention)`));
  // The retention is read under the tab of the lag; the tab is read by aria-current.
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');

  // The page has six tabs: the history, the rebalances and the retention are no tab of their own.
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveText(['Activité', 'Description', 'Retard', 'Membres', 'Réglages', 'Historique']);

  // On the tab: the messages deleted unread at the head, both partitions, and the chosen one with what it has lost.
  await expect(page.getByTestId('group-lag-erased').or(page.getByTestId('group-lag-margin'))).toContainText(/effacés? sans être lus?/, { timeout: 60_000 });
  await expect(page.getByTestId('group-lag-line')).toHaveCount(2);
  await expect(sheet(page)).toBeVisible();
  await expect(page.getByTestId('group-part-sheet-erased')).toContainText(/\d/);
  await expect(sheet(page)).toContainText('5 min gardés');

  // Both partitions caught: the margin of the group says them, with the messages lost, and each one says it once chosen.
  await page.getByTestId('group-lag-erased').or(page.getByTestId('group-lag-margin')).first().hover();
  await expect(page.locator('#tip-bubble')).toContainText(/2 partitions déjà dépassées \(~[\d\s]+ messages perdus\)/);
  await expect(page.locator('#tip-bubble')).not.toContainText('rattrapées dans les');
  for (const p of [0, 1]) {
    await page.goto(chosen(p));
    await expect(line_(page, 'retention')).toHaveText('rattrapée', { timeout: 60_000 });
    await expect(line_(page, 'retention')).toHaveClass(/bad/);
    await expect(line_(page, 'erased')).toHaveText(/\d/);
    await expect(line_(page, 'since')).toHaveText(/^il y a /);
    await expect(sheet(page)).toContainText('5 min gardés');
  }

  // From the verdict at the head of the page of the group.
  await page.goto(groupUrl('verdicts', GROUP));
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad', { timeout: 60_000 });
  await (await todo(page)).getByTestId('group-advice-retention-link').click();
  await expect(page).toHaveURL(/(?=.*view=topics)(?=.*sub=retention)/);
  await expect(sheet(page)).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
});

// The retention is read on the Lag tab (0.59): the advice of the verdict offers its link there from the other views, and has none once it is open.
test('the advice of the retention verdict links to the Lag tab, and has no link once it is open', async ({ page }) => {
  test.setTimeout(150_000);
  await caught(page);
  await page.goto(groupUrl('verdicts', GROUP, 'members'));
  const advice = await todo(page);
  await expect(advice.getByTestId('group-advice-retention-link')).toHaveAttribute('href', /(?=.*view=topics)(?=.*sub=retention)/);
  await page.goto(groupUrl('verdicts', GROUP, 'retention'));
  await expect(sheet(page)).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('group-advice-retention-link')).toHaveCount(0);
  // The proofs of the verdict are in the bubble of the state of the screen.
  await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /rétention|messages/i);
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
  await problems(page, 'retention_risk');
  const issue = page.getByTestId('issue-retention_risk');
  await expect(issue).toContainText('1 consumer group', { timeout: 60_000 });
  await issue.click();
  const item = page.getByTestId('issues-panel').locator('li', { has: page.getByRole('link', { name: GROUP }) }).last();
  await expect(item.getByTestId('issue-retention-line')).toContainText('1 partition déjà dépassée · prochaine vers');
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
  await expect(page.getByTestId('state-pill')).toHaveAttribute(
    'title',
    /Au rythme actuel, la rétention rejoint la position du consumer group sur sessions\.expirees partition 1 vers \d{2}[:h]\d{2}, dans environ \d+ h \d{2}\s: des messages seront perdus avant d’être lus\./,
  );
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await proofs({ code: 'retention_near', values: { topic: 'sessions.expirees', topics: 2, age_ms: 20 * HOUR, retention_ms: 24 * HOUR, lag: 300 }, text: 'x' });
  await page.goto(`/c/verdicts/g/${GROUP}`);
  await expect(page.getByTestId('state-pill')).toHaveAttribute(
    'title',
    /Le plus ancien message non lu sur sessions\.expirees et 1 autre topic a 20 h 00, pour une rétention de 1 j\s: peu de marge avant que des messages soient perdus\./,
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

type Item = Record<string, unknown>;

/** The group as the server gives it, its positions late by an hour with nothing lost: the projections of the retention are what is told. */
const unlost = (page: Page) =>
  page.route(new RegExp(`/api/v1/clusters/verdicts/groups/${GROUP}(\\?|$)`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const p of body.positions ?? []) Object.assign(p, { lost: 0, lag: 9000, behind: 3_600_000 });
    body.summary.lost = 0;
    await route.fulfill({ response: res, json: body });
  });

/** The answer of the corridor gives the item `of()` to the chosen partition, the figures of the whole group being those of `whole()`. */
function answers(page: Page, of: () => Item, whole: () => ReturnType<typeof corridor>) {
  return page.route(CORRIDOR, (route) => {
    const w = whole();
    const partition = Number(new URL(route.request().url()).searchParams.get('partition') ?? 0);
    const series = { start: line(w.at, 1_000_000, 18_000), end: line(w.at, 1_500_000, 18_000), commit: line(w.at, 1_054_000, 0) };
    return route.fulfill({ json: { ...w, items: [{ topic: 'sessions.expirees', partition, ...series, ...of() }] } });
  });
}

/** The figure of the head whose bubble says the retention of the whole group: the group has no member, so no margin; nothing being lost here, what is left to read. */
const margin = (page: Page) => page.getByTestId('group-lag-margin').or(page.getByTestId('group-lag-readable')).first();

test('a corridor with a deadline says the zone and the figures of each partition, and offers all of them', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  const at = Date.now();
  const all = corridor(at, false);
  const of = (p: number) => all.items.find((i) => i.partition === p) as Item;
  let item: Item = {};
  await unlost(page);
  await answers(page, () => item, () => all);
  const open = async (p: number) => {
    item = { ...of(p), partition: 0 };
    await page.goto(chosen());
  };
  const state = line_(page, 'retention');

  // The summary of the group: the caught, then the two within the horizon and the nearest deadline from the date of the answer.
  await open(11);
  await expect(state).toHaveText('rattrapée', { timeout: 60_000 });
  await margin(page).hover();
  await expect(page.locator('#tip-bubble')).toContainText(/1 partition déjà dépassée \(~40\s000 messages perdus\)/);
  await expect(page.locator('#tip-bubble')).toContainText(/2 rattrapées dans les 6 h/);
  await expect(page.locator('#tip-bubble')).toContainText(/sessions\.expirees.+7.+(\d{2}:\d{2}|\d{2}\/\d{2} \d{2}:\d{2}).+30 min/);
  // Every partition of the group is on the drawing, none to be asked for.
  await expect(page.getByTestId('group-lag-line')).toHaveCount(2);
  await expect(sheet(page)).toContainText('3 j gardés');

  // Already caught: the state, and since when.
  await expect(state).toHaveClass(/bad/);
  await expect(line_(page, 'since')).toHaveText(/^il y a 2 h 1\d/);

  // In the last hour: the deadline and the two rates.
  await open(7);
  await expect(state).toHaveText('perte proche');
  await expect(state).toHaveClass(/bad/);
  await expect(line_(page, 'purge')).toHaveText('5 msg/s');
  await expect(line_(page, 'reads')).toHaveText(/^0 msg\/s$/);
  await expect(line_(page, 'loss')).toHaveText(/^(vers|demain vers) \d{2}:\d{2}$/);

  // Within six hours.
  await open(3);
  await expect(state).toHaveText('à risque');
  await expect(state).toHaveClass(/warn/);

  // Beyond the horizon: the date is still said.
  await open(0);
  await expect(state).toHaveText('au-delà de l’horizon');
  await expect(line_(page, 'loss')).toHaveText(/^(vers|demain vers|dans) .+/);

  // A group that reads faster than the purge.
  await open(5);
  await expect(state).toHaveText('sûre');
  await expect(line_(page, 'loss')).toHaveAttribute('title', 'Aucune perte à ce rythme');
  await expect(line_(page, 'reads')).toHaveText('10 msg/s');

  // Under two hours of data: nothing projected.
  await open(2);
  await expect(state).toHaveText('historique trop court');
  await expect(line_(page, 'loss')).toHaveText('–');
  await expect(line_(page, 'loss')).toHaveAttribute('title', 'Pas assez d’historique pour projeter');

  // A compacted partition: no projection, and why.
  await open(4);
  await expect(state).toHaveText('compactée');
  await expect(line_(page, 'purge')).toHaveAttribute('title', /compacté/i);
});

test('the Lag tab says, for the chosen partition, what the retention deletes, when it catches it, or why nothing is projected', async ({ page }) => {
  test.setTimeout(150_000);
  await caught(page);
  // The answer of the corridor, written by the spec, is given to the partition 0 of the group.
  const at = Date.now();
  let item: Record<string, unknown> = {};
  let topic: Record<string, unknown> = {};
  await page.route(CORRIDOR, (route) =>
    route.fulfill({ json: { ...corridor(at, false), items: [{ topic: 'sessions.expirees', partition: 0, start: line(at, 1_000_000, 18_000), end: line(at, 1_500_000, 18_000), commit: line(at, 1_054_000, 0), ...item }], topics: [{ topic: 'sessions.expirees', partitions: 2, retention_ms: 3 * 86_400_000, ...topic }] } }),
  );
  // Nothing is lost on this partition: the line of the loss is drawn.
  await page.route(new RegExp(`/api/v1/clusters/verdicts/groups/${GROUP}(\\?|$)`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const p of body.positions ?? []) Object.assign(p, { lost: 0, lag: 9000, behind: 3_600_000 });
    await route.fulfill({ response: res, json: body });
  });
  const open = () => page.goto(`/c/verdicts/g/${GROUP}?view=topics&lu=partition%3Asessions.expirees%2F0`);
  const purge = page.getByTestId('group-part-sheet-purge');
  const loss = page.getByTestId('group-part-sheet-loss');

  item = { purge_rate: 18_000, eta: at + HOUR / 2 };
  await open();
  await expect(purge).toHaveText('5 msg/s', { timeout: 60_000 });
  await expect(loss).toHaveText(/^(vers|demain vers) \d{2}:\d{2}$/);

  item = { purge_rate: 18_000, no_overrun: true };
  await open();
  await expect(loss).toHaveAttribute('title', /.+/);

  item = { no_projection: 'short_history' };
  await open();
  await expect(loss).toHaveText('–');
  await expect(loss).toHaveAttribute('title', /.+/);
  const short = await loss.getAttribute('title');

  item = { no_projection: 'compacted' };
  topic = { compacted: true };
  await open();
  await expect(purge).toHaveAttribute('title', /compacté/i);
  expect(await loss.getAttribute('title')).not.toBe(short);

  await page.unroute(CORRIDOR);
  await page.route(CORRIDOR, (route) => route.fulfill({ status: 500, json: { code: 'internal', error: 'boom' } }));
  await open();
  await expect(purge).toHaveAttribute('title', /.+/);
  await expect(purge).toHaveText('–');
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
  const of = (p: number) => past.items.find((i) => i.partition === p) as Item;
  let item: Item = {};
  await unlost(page);
  await answers(page, () => item, () => past);
  const open = async (p: number) => {
    item = { ...of(p), partition: 0 };
    await page.goto(chosen());
  };
  // A fact is told, a projection is not.
  await open(11);
  await expect(line_(page, 'retention')).toHaveText('rattrapée', { timeout: 60_000 });
  await margin(page).hover();
  await expect(page.locator('#tip-bubble')).toContainText('1 partition déjà dépassée');
  await open(5);
  await expect(line_(page, 'retention')).toHaveText('non projetée');
  await expect(line_(page, 'loss')).toHaveText('–');
  await expect(line_(page, 'loss')).toHaveAttribute('title', /^Vue à une date passée\s: rien n’est projeté$/);
});

test('a corridor that cannot be read, or that has nothing to show, says so', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  await unlost(page);
  await page.route(CORRIDOR, (route) => route.fulfill({ status: 500, json: { code: 'internal', error: 'boom' } }));
  await page.goto(chosen());
  await expect(line_(page, 'purge')).toHaveAttribute('title', 'Rétention non lue', { timeout: 60_000 });
  await expect(line_(page, 'purge')).toHaveText('–');
  await page.unroute(CORRIDOR);
  await page.route(CORRIDOR, (route) => route.fulfill({ json: { ...corridor(Date.now(), false), total: 0, items: [], topics: [], summary: { zones: { overrun: 0, danger: 0, risk: 0 } } } }));
  await page.goto(chosen());
  await expect(line_(page, 'purge')).toHaveAttribute('title', 'Pas de projection pour cette partition');
  await expect(line_(page, 'purge')).toHaveText('–');
  await expect(line_(page, 'retention')).toHaveCount(0);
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
  const all = review(at);
  const of = (p: number) => all.items.find((i) => i.partition === p) as Item;
  let item: Item = {};
  await unlost(page);
  await answers(page, () => item, () => all as unknown as ReturnType<typeof corridor>);
  const open = async (p: number) => {
    item = { ...of(p), partition: 0 };
    await page.goto(chosen());
  };
  const state = line_(page, 'retention');
  const said = line_(page, 'state');
  // On another day than today the date takes its words, and two hours of one day say it once.
  const clock = '(\\d{2}:\\d{2}|le \\d{2}/\\d{2} à \\d{2}:\\d{2})';
  const between = `(entre ${clock} et ${clock}|le \\d{2}/\\d{2} entre \\d{2}:\\d{2} et \\d{2}:\\d{2})`;

  // A caught partition of a compacted topic is not hidden (the zone says it).
  await open(9);
  await expect(state).toHaveText('rattrapée', { timeout: 60_000 });
  // The summary: the caught ones by number, the recovered one.
  await margin(page).hover();
  await expect(page.locator('#tip-bubble')).toContainText(/1 partition déjà dépassée/);
  await expect(page.locator('#tip-bubble')).toContainText(/2 rattrapées dans les 6 h/);
  await expect(page.locator('#tip-bubble')).toContainText(/1 partition dépassée plus tôt, reprise depuis \(~31\s700 messages perdus\)/);

  // The interval from the age, in the sentence.
  await open(1);
  await expect(state).toHaveText('à risque');
  await expect(said).toHaveText(new RegExp(`^Perte ${between}, selon la fermeture du segment\\.$`));

  // Without an earliest date: the latest, and the danger of the hour said in words, not only in colour.
  await open(2);
  await expect(state).toHaveText('perte proche');
  await expect(said).toHaveText(new RegExp(`^Perte au plus tard vers ${clock}, selon la fermeture du segment\\.$`));

  // Recovered: the fact stays.
  await open(3);
  await expect(state).toHaveText('reprise après perte');
  await expect(said).toHaveText(new RegExp(`${clock}.*31\\s700 messages perdus`));

  // The date has come: the page waits.
  await open(4);
  await expect(state).toHaveText('à échéance');
  await expect(said).toContainText('en attente du relevé');

  // Beyond six hours by age; and when the earliest date has passed, only the latest.
  await open(5);
  await expect(state).toHaveText('au-delà de l’horizon');
  await open(8);
  await expect(said).toHaveText(new RegExp(`^Perte au plus tard vers ${clock}, `));

  // Safe, with the two rates.
  await open(6);
  await expect(state).toHaveText('sûre');
  await expect(line_(page, 'reads')).toHaveText('2,5 msg/s');
  await expect(line_(page, 'writes')).toHaveText('2,5 msg/s');
  await expect(line_(page, 'loss')).toHaveAttribute('title', 'Aucune perte à ce rythme');

  // No date to give for segments too far apart.
  await open(7);
  await expect(state).toHaveText('selon les segments');
  await expect(line_(page, 'loss')).toHaveText('–');
  await expect(line_(page, 'loss')).toHaveAttribute('title', 'Segments trop espacés pour projeter');
});

test('the banner does not reassure when nothing could be projected, and says no more of the stream of offsets', async ({ page }) => {
  test.setTimeout(150_000);
  await known(page);
  const at = Date.now();
  const none = review(at);
  none.summary = { zones: { overrun: 0, danger: 0, risk: 0 } } as never;
  let item: Item = { ...none.items.find((p) => p.partition === 7), partition: 0 };
  await unlost(page);
  await answers(page, () => item, () => none as unknown as ReturnType<typeof corridor>);
  await page.goto(chosen());
  await expect(line_(page, 'loss')).toHaveAttribute('title', 'Segments trop espacés pour projeter', { timeout: 60_000 });
  await expect(line_(page, 'loss')).toHaveText('–');
  await margin(page).hover();
  await expect(page.locator('body')).not.toContainText(/Aucune perte|Aucune partition/);

  // One partition projected, and safe: the reassuring sentence.
  item = { ...none.items.find((p) => p.partition === 6), partition: 0 };
  await page.goto(chosen());
  await expect(line_(page, 'loss')).toHaveAttribute('title', 'Aucune perte à ce rythme');
  // The stream of __consumer_offsets does not change what the black line is made of: nothing is said of it.
  await expect(page.getByTestId('retention-captures')).toHaveCount(0);
});
