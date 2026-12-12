import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs, view } from './frame-helpers';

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
  await page.goto('/c/offsets/g/analytics?view=activity');
  const line = page.locator('[data-testid="group-change"][data-type="group_rebalanced"]');
  await expect(line).toHaveCount(1);
  await expect(line).toContainText('Consumer group rééquilibré');
  // The line says the short cause and leads to its detail (v28 lot 5); the generation is in the tab of the rebalances.
  await expect(line).toContainText('un membre est arrivé');
  await expect(line.getByTestId('group-change-detail')).toBeVisible();
  await expect(line.locator('span.muted').last()).toHaveAttribute('title', /^\+ analytics-/);
  // The explanation is a bubble since v34 C4a.5: it is read in the attribute of its « i ».
  await expect(page.getByTestId('group-changes').locator('[role="note"]')).toHaveAttribute('aria-label', /à leur heure exacte/);
});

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
  const panel = page.getByTestId('group-commits');
  await expect(panel).toHaveAttribute('data-source', 'stream');
  await expect(page.getByTestId('group-commits-source')).toContainText('flux de __consumer_offsets');
  await expect(page.getByTestId('group-commits-last')).toContainText(/\d{2}:\d{2}:\d{2}/);
  await expect(page.getByTestId('group-commits-rate')).toContainText(/\d+ commits par minute/);
  // The commits are a curve like the others, under the title that says its unit, with its axis and a value under the pointer.
  const curve = page.getByTestId('curve-group_commits');
  await expect(curve).toBeVisible();
  await expect(curve.locator('figcaption')).toContainText('Commits par 30 s');
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 40_000, intervals: [1000] }).toBeGreaterThan(1);
  await expect(curve.locator('rect.bar').nth(1)).toBeVisible(); // bars, a curve of several points (see the test of the bars below)
  await curve.locator('svg[role="img"]').hover();
  await expect(curve.getByTestId('curve-value')).toHaveText(/^\d+$/);
  await expect(page.getByTestId('group-commits-minutes')).toHaveCount(0);
  // The rows of the oldest commits are the Table view of the block (the bars come first).
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
  await view(page, 'group-commits-view-table');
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

test('the commits are a bar chart: a bar per slice on the band of the time, lower than the lines, a hole where a slice was not read', async ({ page }) => {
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
  // v34 L2.11 (M5): the lines are under Retard > Curves and the commits under Activité: the height of the lines is read on their page first.
  await page.goto('/c/offsets/g/billing?view=topics&sub=curves&win=1h');
  const tall = await page.getByTestId('curve-group_total').locator('svg[role="img"]').boundingBox();
  await page.goto('/c/offsets/g/billing?view=activity&win=1h');
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'stream');
  const curve = page.getByTestId('curve-group_commits');
  const bars = curve.locator('rect.bar');
  await expect(bars).toHaveCount(read.length);
  // Bars, not a line under an area.
  await expect(curve.locator('path.line')).toHaveCount(0);
  await expect(curve.locator('polygon.area')).toHaveCount(0);

  // About 60 % of the height of the lines of the same page.
  const plot = (c: typeof curve) => c.locator('svg[role="img"]').boundingBox();
  await curve.scrollIntoViewIfNeeded();
  const low = await plot(curve);
  expect(low && tall).toBeTruthy();
  expect(low!.height / tall!.height).toBeGreaterThan(0.5);
  expect(low!.height / tall!.height).toBeLessThan(0.7);

  // The same band as the lines: the last five minutes are at the right end of the plot, and every bar is inside it.
  // (A bar at zero has no height: its box is read from the page, not from the layout of the test.)
  const boxes = await bars.evaluateAll((all) =>
    all.map((b) => {
      const r = b.getBoundingClientRect();
      return { x: r.x, y: r.y, width: r.width, height: r.height };
    }),
  );
  for (const b of boxes) {
    expect(b.x).toBeGreaterThanOrEqual(low!.x - 0.5);
    expect(b.x + b.width).toBeLessThanOrEqual(low!.x + low!.width + 0.5);
    expect(b.width).toBeGreaterThan(1);
    expect(Math.abs(b.width - boxes[0].width)).toBeLessThan(1); // a slice is a slice
  }
  expect(boxes[0].x).toBeGreaterThan(low!.x + 0.88 * low!.width);
  // A slice after the other leaves a thin gap; the slice that was not read leaves a hole of a bar at least.
  const gap = (i: number) => boxes[i + 1].x - (boxes[i].x + boxes[i].width);
  for (const i of [0, 1, 3, 4]) expect(gap(i), `bars ${i} and ${i + 1}`).toBeLessThan(boxes[0].width * 0.5);
  expect(gap(2)).toBeGreaterThan(boxes[0].width);
  // The bar of a slice with no commit is a hairline on the floor (it was read: it is not a hole), and the highest is the fifth.
  const heights = boxes.map((b) => b.height);
  expect(heights[2]).toBeGreaterThan(0);
  expect(heights[2]).toBeLessThan(3);
  expect(heights[4]).toBe(Math.max(...heights));

  // The pointer reads the value and the date of the bar under it, and the bar shows it.
  const value = curve.getByTestId('curve-value');
  await expect(value).toHaveText('24'); // the last slice, until the pointer reads another
  await expect(curve.getByTestId('curve-when')).toHaveCount(0);
  const middle = (b: { x: number; width: number }) => b.x + b.width / 2;
  await page.mouse.move(middle(boxes[4]), low!.y + low!.height / 2);
  await expect(value).toHaveText('40');
  await expect(curve.getByTestId('curve-when')).toContainText(/\d{2}:\d{2}/);
  await expect(curve.locator('rect.bar.on')).toHaveCount(1);
  expect(await bars.nth(4).evaluate((b) => b.classList.contains('on'))).toBe(true);
  await page.mouse.move(middle(boxes[2]), low!.y + low!.height / 2);
  await expect(value).toHaveText('0');
  // Off the plot the curve goes back to its last slice, and no date is written.
  await page.mouse.move(low!.x + low!.width / 2, low!.y - 40);
  await expect(value).toHaveText('24');
  await expect(curve.getByTestId('curve-when')).toHaveCount(0);

  // The axis and its graduation are those of the lines: the top of the scale, the highest bar reaching it.
  await expect(curve.getByTestId('curve-max')).toHaveText('40');
  // The other curves of the group stay lines (v34 L2.11, M5: they are under Retard > Curves).
  await page.goto('/c/offsets/g/billing?view=topics&sub=curves&win=1h');
  await expect(page.getByTestId('curve-group_total').locator('path.line')).toHaveCount(1);
  await expect(page.getByTestId('curve-group_total').locator('rect.bar')).toHaveCount(0);
});

test('without the stream the page says that the commits are those of the captures', async ({ page }) => {
  const c = await commitsOf(page, 'banc', 'billing');
  expect(c).toMatchObject({ source: 'captures', stream: 'off' });
  await page.goto('/c/banc/g/billing?view=activity');
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'captures');
  await expect(page.getByTestId('group-commits-source')).toContainText('captures');
  await expect(page.getByTestId('group-commits-why')).toContainText('ne lit pas __consumer_offsets');
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
  // No series, so no curve: the page says it in a sentence rather than draw an empty one.
  await expect(page.getByTestId('group-commits-nocurve')).toContainText('Pas de courbe des commits');
  await expect(page.getByTestId('curve-group_commits')).toHaveCount(0);
  const summary = await (await page.request.get('/api/v1/clusters/banc/summary')).json();
  expect(summary.collection.offset_stream).toBeUndefined();
});

test('at a past date the commits keep their curve, which follows the time band, and say that the rest is live', async ({ page }) => {
  // The replay of `offsets` covers the 15 minutes before the start: a date 2 minutes ago has its slices.
  await expect.poll(async () => (await commitsOf(page, 'offsets', 'billing')).commits_total, { timeout: 60_000, intervals: [1000] }).toBeGreaterThan(0);
  const at = (await clock(page)) - 120_000;
  await page.goto(`/c/offsets/g/billing?view=activity&at=${at}&win=1h`);
  const panel = page.getByTestId('group-commits');
  await expect(panel).toBeVisible();
  const curve = panel.getByTestId('curve-group_commits');
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 30_000, intervals: [1000] }).toBeGreaterThan(1);
  // What is live is not shown at a date, and the page says so.
  await expect(page.getByTestId('group-commits-past')).toContainText('direct');
  await expect(page.getByTestId('group-commits-last')).toHaveCount(0);
  await expect(page.getByTestId('group-commits-rate')).toHaveCount(0);
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
  // The curve follows the band: 6 hours is still at 30 s (72 h of them are kept), and the unit does not change.
  await page.goto(`/c/offsets/g/billing?view=activity&at=${at}&win=6h`);
  const wide = page.getByTestId('group-commits').getByTestId('curve-group_commits');
  await expect.poll(async () => Number(await wide.getAttribute('data-points')), { timeout: 30_000, intervals: [1000] }).toBeGreaterThan(0);
  await wide.locator('svg[role="img"]').hover();
  await expect(wide.getByTestId('curve-value')).toHaveText(/^(2[4-9]|3\d|4[0-8])(,\d)?$/);
});

test('at a past date a cluster that does not read the stream shows an empty curve, not a made-up one', async ({ page }) => {
  // `banc` is not replayed: it has been read since the start of the server, so a date a few seconds ago has a capture.
  await expect.poll(async () => (await page.request.get(`/api/v1/clusters/banc/groups/billing?at=${(await clock(page)) - 10_000}`)).status(), { timeout: 60_000, intervals: [1000] }).toBe(200);
  await page.goto(`/c/banc/g/billing?view=activity&at=${(await clock(page)) - 10_000}`);
  const panel = page.getByTestId('group-commits');
  await expect(panel).toBeVisible();
  await expect(panel.getByTestId('curve-group_commits')).toContainText('Pas encore de mesure');
  await expect(page.getByTestId('group-commits-past')).toBeVisible();
});

test('a stream that is denied says what is missing, and the page goes on with the captures', async ({ page }) => {
  // Sim cannot refuse a right: the answer of a cluster whose account lacks Read, as the API gives it.
  await page.route('**/groups/billing/commits*', (route) =>
    route.fulfill({ json: { source: 'captures', stream: 'denied', error: '__consumer_offsets/3: TOPIC_AUTHORIZATION_FAILED', commits_total: 0, partitions_total: 0 } }),
  );
  await page.goto('/c/banc/g/billing?view=activity');
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-stream', 'denied');
  await expect(page.getByTestId('group-commits-why')).toContainText('Read');
  await expect(page.getByTestId('group-commits-why')).toContainText('koncierge check');
  await expect(page.getByTestId('group-commits-source')).toContainText('captures');
  await expect(page.getByTestId('group-commits-nocurve')).toBeVisible();
  await expect(page.getByTestId('curve-group_commits')).toHaveCount(0);
  // The rest of the page stands (v34 L2.11, M5: the curves of the group are under Retard).
  await page.goto('/c/banc/g/billing?view=topics&sub=curves');
  await expect(page.getByTestId('group-curves')).toBeVisible();
});

test('a stream that has no room for every group says that this one may be among the others', async ({ page }) => {
  // The simulator does not run out of room: the answer of a cluster whose stream left groups out, as the API gives it.
  await page.route('**/groups/billing/commits*', (route) =>
    route.fulfill({ json: { source: 'captures', stream: 'live', dropped: true, since: Date.now() - 600_000, commits_total: 0, partitions_total: 0 } }),
  );
  await page.goto('/c/banc/g/billing?view=activity');
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'captures');
  await expect(page.getByTestId('group-commits-why')).toContainText('plus de place');
  await expect(page.getByTestId('group-commits-why')).not.toContainText('group.commits.why');
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
});

test('the page of a group in English says the same', async ({ page }) => {
  await page.goto('/c/offsets/g/billing?view=activity');
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'stream');
  await prefs(page).lang('en');
  await expect(page.getByTestId('group-commits-source')).toContainText('the stream of __consumer_offsets, exact times');
  await expect(page.getByTestId('group-commits-rate')).toContainText(/commits per minute|not yet/);
  await expect(page.getByTestId('curve-group_commits').locator('figcaption')).toContainText('Commits per 30 s');
  // Back to French, which the account keeps.
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('fr');
  await saved;
  await expect(page.getByTestId('group-commits-source')).toContainText('flux de __consumer_offsets');
});
