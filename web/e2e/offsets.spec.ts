import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';

// The commits and the rebalances read in __consumer_offsets (v9, point 5), as a person sees them. The
// cluster `offsets` plays the stream (the scenario of `demo`, replayed in about 30 s: a machine is lost and
// returns, the stopped group `analytics` starts again at the twelfth minute); `banc` has none and shows
// the captures. The oracle is the scenario itself, and the API.
const clock = (page: Page) => page.evaluate(() => Date.now());

interface Ev {
  id: number;
  ts_lo: number;
  ts_hi: number;
  type: string;
  subject: string;
  details: Record<string, unknown>;
}

async function events(page: Page, cluster: string, query: string): Promise<Ev[]> {
  const now = await clock(page);
  const r = await page.request.get(`/api/v1/clusters/${cluster}/events?from=${now - 3_600_000}&to=${now}&limit=500&${query}`);
  return r.ok() ? (((await r.json()).items ?? []) as Ev[]) : [];
}

interface Commits {
  source: string;
  stream: string;
  since?: number;
  last_commit?: number;
  commits_total: number;
  per_minute?: number[];
  rate?: number;
  partitions_total: number;
  partitions?: { topic: string; partition: number; offset: number; at: number }[];
}

async function commitsOf(page: Page, cluster: string, group: string): Promise<Commits> {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}/commits`);
  expect(r.ok()).toBe(true);
  return (await r.json()) as Commits;
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a rebalance of the stream is in the journal at its exact time, once, and the captures do not deduce it', async ({ page }) => {
  test.setTimeout(90_000);
  await expect
    .poll(async () => (await events(page, 'offsets', 'subject=analytics&types=group_rebalanced')).length, { timeout: 60_000, intervals: [1000] })
    .toBe(1);
  const all = await events(page, 'offsets', 'subject=analytics');
  const rb = all.find((e) => e.type === 'group_rebalanced')!;
  // Exact: a date, no window between two captures; generation 2 after the group was made, who joined.
  expect(rb.ts_lo).toBe(0);
  expect(rb.details).toMatchObject({ generation: 2, previous_generation: 1, members: 1, duration_ms: 3000, protocol: 'roundrobin' });
  expect(rb.details.joined as string[]).toHaveLength(1);
  expect(rb.details.left as string[]).toHaveLength(0);
  // Never both: the same change, on the same group, is not also deduced from the captures.
  expect(all.filter((e) => e.type === 'group_state_changed' || e.type === 'group_members_changed')).toHaveLength(0);

  // The scenario is the oracle: the machine is lost at the second minute and the group starts at the twelfth, ten
  // minutes later to the millisecond. The loss is seen by the capture that follows it, in ]ts_lo, ts_hi].
  const lost = (await events(page, 'offsets', 'types=broker_left'))[0];
  expect(rb.ts_hi - lost.ts_hi).toBeLessThanOrEqual(600_000);
  expect(rb.ts_hi - lost.ts_lo).toBeGreaterThanOrEqual(600_000);

  // The control: without the stream, the captures deduce the very same change of `demo`.
  await expect
    .poll(async () => (await events(page, 'demo', 'subject=analytics&types=group_state_changed')).length, { timeout: 60_000, intervals: [1000] })
    .toBeGreaterThan(0);
  expect(await events(page, 'demo', 'subject=analytics&types=group_rebalanced')).toHaveLength(0);

  // On the page of the group.
  await page.goto('/c/offsets/g/analytics?view=activity&rbview=table');
  const line = page.locator('[data-testid="group-rebalance"][data-type="group_rebalanced"]');
  await expect(line).toHaveCount(1);
  // To the second.
  await expect(line).toContainText(/\d{2}:\d{2}:\d{2}/);
  // Choosing the line tells the rebalance: its cause and the generation.
  await line.click();
  const body = page.getByTestId('group-rebalance-body');
  await expect(body).toContainText('un membre est arrivé');
  await expect(body).toContainText('1 → 2');
  // Who is there after is what the reading of 30 seconds later says: a replay on a loaded machine may hold no reading after the end,
  // and the screen has then nobody to show.
  const after = await (await page.request.get(`/api/v1/clusters/offsets/groups/analytics?at=${rb.ts_hi + 30_000}`)).json();
  test.skip(after.read_at < rb.ts_hi, 'no reading after the end of the rebalance: the machine is loaded');
  await expect(body.getByTestId('group-rebalance-after').getByTestId('group-rebalance-member').first()).toContainText('analytics-');

  // The same readings, their date as new but without who joined (a coordinator that did not answer): they are not the members after.
  await page.route(/\/api\/v1\/clusters\/offsets\/groups\/analytics\?(.*&)?at=/, async (route) => {
    const res = await route.fetch();
    const said = await res.json();
    await route.fulfill({ response: res, json: { ...said, group: { ...said.group, members: [] } } });
  });
  await page.reload();
  await expect(body.getByTestId('group-rebalance-after-unread')).toBeVisible();
  await expect(body.getByTestId('group-rebalance-after').getByTestId('group-rebalance-member')).toHaveCount(0);
});

/** The commits are told on the right once their band is chosen. */
const openCommits = (page: Page) => page.getByTestId('group-history').getByRole('button', { name: /Voir les commits par partition|See the commits of each partition/ }).click();

test('the commits of a group come from the stream: when it committed last on each partition, and how many a minute', async ({ page }) => {
  test.setTimeout(90_000);
  // Wait for the replay to catch up with the present: the commits are those of now.
  await expect
    .poll(async () => (await clock(page)) - ((await commitsOf(page, 'offsets', 'billing')).last_commit ?? 0), { timeout: 60_000, intervals: [1000] })
    .toBeLessThan(15_000);
  const a = await commitsOf(page, 'offsets', 'billing');
  expect(a).toMatchObject({ source: 'stream', stream: 'live', partitions_total: 6 });
  expect(a.per_minute).toHaveLength(15);
  expect(a.partitions).toHaveLength(6);
  expect(a.partitions!.every((p) => p.at === a.last_commit)).toBe(true);
  // N commits written, N commits counted: a round is one commit on each of the 6 partitions of `orders`.
  await page.waitForTimeout(7_000);
  const b = await commitsOf(page, 'offsets', 'billing');
  const added = b.commits_total - a.commits_total;
  expect(added).toBeGreaterThanOrEqual(6);
  expect(added % 6).toBe(0);
  expect(b.last_commit!).toBeGreaterThan(a.last_commit!);
  // On the page, in the history of the group.
  await page.goto('/c/offsets/g/billing?view=activity');
  await openCommits(page);
  const panel = page.getByTestId('group-commits');
  await expect(panel).toHaveAttribute('data-source', 'stream');
  await expect(page.getByTestId('group-commits-source')).toContainText('flux de __consumer_offsets');
  await expect(page.getByTestId('group-commits-last')).toContainText(/\d{2}:\d{2}:\d{2}/);
  await expect(page.getByTestId('group-history-top').getByTestId('group-commits-rate')).toContainText(/\d+ commits\s*(par min|\/min)/);
  // The commits are a band of the drawing, that says its unit, and a value under the pointer.
  await expect(page.getByTestId('group-history')).toContainText('par minute');
  const slices = page.getByTestId('history-commit-slice');
  await expect.poll(() => slices.count(), { timeout: 40_000, intervals: [1000] }).toBeGreaterThan(1);
  await slices.nth(1).hover();
  await expect(page.locator('.tip-bubble')).toContainText(/\d+ par min/);
  // The commit of each partition, the oldest first.
  await expect(page.getByTestId('group-commit-row')).toHaveCount(6);
  // The oracle is the scenario: billing commits to the 6 partitions of orders every 5 s, so 36 commits in a slice of 30 s.
  const now = await clock(page);
  const r = await page.request.get(`/api/v1/clusters/offsets/curve?kind=group_commits&key=billing&from=${now - 3_600_000}&to=${now}`);
  const { speed, points } = (await r.json()) as { speed: boolean; points: { t: number; v: number }[] };
  expect(speed).toBe(false);
  expect(points.length).toBeGreaterThan(1);
  for (const p of points) {
    expect(p.v).toBeGreaterThanOrEqual(24); // 36, give or take a round for a boundary taken late
    expect(p.v).toBeLessThanOrEqual(48);
  }
  // On the boundaries of the clock; a slice that was not read (a boundary taken late) is a hole, not a zero.
  for (const p of points) expect(p.t % 30).toBe(0);
  // And the state of the collection tells the stream.
  const summary = await (await page.request.get('/api/v1/clusters/offsets/summary')).json();
  expect(summary.collection.offset_stream).toMatchObject({ state: 'live' });
  expect(summary.collection.offset_stream.groups).toBeGreaterThan(0);
});

test('the commits are a band of the drawing: a value per slice on the axis of the time, a hole where a slice was not read', async ({ page }) => {
  test.setTimeout(60_000);
  // The series as the API gives it, with the slice that ends at the fourth boundary not read: no point, which is not a zero.
  const base = Math.floor((await clock(page)) / 30_000) * 30;
  const read = [
    { t: base - 270, v: 36 },
    { t: base - 240, v: 35 },
    { t: base - 210, v: 0 }, // a slice that was read, and in which nothing was committed: a point at zero
    { t: base - 150, v: 36 },
    { t: base - 120, v: 40 },
    { t: base - 90, v: 24 },
  ];
  await page.route(/\/curve\?.*kind=group_commits/, (route) => route.fulfill({ json: { speed: false, points: read } }));
  await page.goto('/c/offsets/g/billing?view=activity&win=1h');
  const slices = page.getByTestId('history-commit-slice');
  await expect(slices).toHaveCount(read.length);
  // Per minute: twice the count of 30 s.
  expect(await slices.evaluateAll((all) => all.map((e) => Number(e.getAttribute('data-v'))))).toEqual(read.map((p) => p.v * 2));
  await expect(page.getByTestId('group-history')).toContainText('80 au plus');
  const boxes = await slices.evaluateAll((all) =>
    all.map((b) => {
      const r = b.getBoundingClientRect();
      return { x: r.x, width: r.width };
    }),
  );
  const plot = (await page.getByTestId('group-ribbon').boundingBox())!;
  for (const b of boxes) {
    expect(b.x).toBeGreaterThanOrEqual(plot.x - 0.5);
    expect(b.x + b.width).toBeLessThanOrEqual(plot.x + plot.width + 0.5);
    expect(b.width).toBeGreaterThan(0);
  }
  // A slice after the other touches it; the slice that was not read leaves a hole of a slice at least.
  const gap = (i: number) => boxes[i + 1].x - (boxes[i].x + boxes[i].width);
  for (const i of [0, 1, 3, 4]) expect(gap(i), `slices ${i} and ${i + 1}`).toBeLessThan(boxes[0].width * 0.5);
  expect(gap(2)).toBeGreaterThan(boxes[0].width * 0.5);
  // The pointer reads the value and the date of the slice under it.
  const bubble = page.locator('.tip-bubble');
  await slices.nth(4).hover();
  await expect(bubble).toContainText(/\d{2}:\d{2}.* 80 par min/);
  await slices.nth(2).hover();
  await expect(bubble).toContainText(/ 0 par min/);
  // The Lag tab (where the former address of the trajectory arrives) does not draw the bars of the commits.
  await page.goto('/c/offsets/g/billing?view=topics&sub=trajectory&win=1h');
  await expect(page.getByTestId('group-lag-card')).toBeVisible();
  await expect(page.getByTestId('history-commit-slice')).toHaveCount(0);
  await expect(page.getByTestId('curve-group_commits')).toHaveCount(0);
});

test('without the stream the page says that the commits are those of the captures', async ({ page }) => {
  const c = await commitsOf(page, 'banc', 'billing');
  expect(c).toMatchObject({ source: 'captures', stream: 'off' });
  await page.goto('/c/banc/g/billing?view=activity');
  await openCommits(page);
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'captures');
  await expect(page.getByTestId('group-commits-source')).toContainText('captures');
  await expect(page.getByTestId('group-commits-why')).toContainText('ne lit pas __consumer_offsets');
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
  // No series, so no histogram: the band says why in a sentence rather than draw an empty one.
  await expect(page.getByTestId('group-commits-nocurve')).toContainText('ne lit pas __consumer_offsets');
  await expect(page.getByTestId('history-commit-slice')).toHaveCount(0);
  const summary = await (await page.request.get('/api/v1/clusters/banc/summary')).json();
  expect(summary.collection.offset_stream).toBeUndefined();
});

test('at a past date the commits keep their curve, which follows the time band, and say that the rest is live', async ({ page }) => {
  // The replay of `offsets` covers the 15 minutes before the start: a date 2 minutes ago has its slices.
  await expect.poll(async () => (await commitsOf(page, 'offsets', 'billing')).commits_total, { timeout: 60_000, intervals: [1000] }).toBeGreaterThan(0);
  const at = (await clock(page)) - 120_000;
  await page.goto(`/c/offsets/g/billing?view=activity&at=${at}&win=1h`);
  const slices = page.getByTestId('history-commit-slice');
  await expect.poll(() => slices.count(), { timeout: 30_000, intervals: [1000] }).toBeGreaterThan(1);
  // What is live is not shown at a date, and the page says so.
  await openCommits(page);
  await expect(page.getByTestId('group-commits-past')).toContainText('direct');
  await expect(page.getByTestId('group-commits-last')).toHaveCount(0);
  await expect(page.getByTestId('group-history-detail').getByTestId('group-commits-rate')).toHaveCount(0);
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
  // The band follows the time band: 6 hours is still read at 30 s (72 h of them are kept), and the unit does not change.
  await page.goto(`/c/offsets/g/billing?view=activity&at=${at}&win=6h`);
  await expect.poll(() => slices.count(), { timeout: 30_000, intervals: [1000] }).toBeGreaterThan(0);
  await expect(page.getByTestId('group-history')).toContainText('par minute');
  for (const v of await slices.evaluateAll((all) => all.map((e) => Number(e.getAttribute('data-v'))))) expect(v).toBeLessThanOrEqual(96);
});

test('at a past date a cluster that does not read the stream shows an empty curve, not a made-up one', async ({ page }) => {
  // `banc` is not replayed: it has been read since the start of the server, so a date a few seconds ago has a capture.
  await expect.poll(async () => (await page.request.get(`/api/v1/clusters/banc/groups/billing?at=${(await clock(page)) - 10_000}`)).status(), { timeout: 60_000, intervals: [1000] }).toBe(200);
  await page.goto(`/c/banc/g/billing?view=activity&at=${(await clock(page)) - 10_000}`);
  await expect(page.getByTestId('group-commits-nocurve')).toContainText('date passée');
  await expect(page.getByTestId('history-commit-slice')).toHaveCount(0);
  await openCommits(page);
  await expect(page.getByTestId('group-commits-past')).toBeVisible();
});

test('a stream that is denied says what is missing, and the page goes on with the captures', async ({ page }) => {
  // Sim cannot refuse a right: the answer of a cluster whose account lacks Read, as the API gives it.
  await page.route('**/groups/billing/commits*', (route) =>
    route.fulfill({ json: { source: 'captures', stream: 'denied', error: '__consumer_offsets/3: TOPIC_AUTHORIZATION_FAILED', commits_total: 0, partitions_total: 0 } }),
  );
  await page.goto('/c/banc/g/billing?view=activity');
  await openCommits(page);
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-stream', 'denied');
  await expect(page.getByTestId('group-commits-why')).toContainText('Read');
  await expect(page.getByTestId('group-commits-why')).toContainText('koncierge check');
  await expect(page.getByTestId('group-commits-source')).toContainText('captures');
  await expect(page.getByTestId('group-commits-nocurve')).toBeVisible();
  await expect(page.getByTestId('history-commit-slice')).toHaveCount(0);
  // The rest of the page stands: the Lag tab of the group, its figures and its card.
  await page.goto('/c/banc/g/billing?view=topics');
  await expect(page.getByTestId('group-lag-top')).toBeVisible();
  await expect(page.getByTestId('group-lag-card')).toBeVisible();
});

test('a stream that has no room for every group says that this one may be among the others', async ({ page }) => {
  // The simulator does not run out of room: the answer of a cluster whose stream left groups out, as the API gives it.
  await page.route('**/groups/billing/commits*', (route) =>
    route.fulfill({ json: { source: 'captures', stream: 'live', dropped: true, since: Date.now() - 600_000, commits_total: 0, partitions_total: 0 } }),
  );
  await page.goto('/c/banc/g/billing?view=activity');
  await openCommits(page);
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'captures');
  await expect(page.getByTestId('group-commits-why')).toContainText('plus de place');
  await expect(page.getByTestId('group-commits-why')).not.toContainText('group.commits.why');
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
});

test('the page of a group in English says the same', async ({ page }) => {
  await page.goto('/c/offsets/g/billing?view=activity');
  await openCommits(page);
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'stream');
  await prefs(page).lang('en');
  await expect(page.getByTestId('group-commits-source')).toContainText('the stream of __consumer_offsets, exact times');
  await expect(page.getByTestId('group-history-top').getByTestId('group-commits-rate')).toContainText(/commits?\s*(per min|\/min)/);
  await expect(page.getByTestId('group-history')).toContainText('per minute');
  // Back to French, which the account keeps.
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('fr');
  await saved;
  await expect(page.getByTestId('group-commits-source')).toContainText('flux de __consumer_offsets');
});
