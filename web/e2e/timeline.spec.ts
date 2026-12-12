import { test, expect, type Page, type Route } from '@playwright/test';
import { login, scenario } from './helpers';

// The partitions of a topic on an axis of time, in the view of a topic (TimeStrip.svelte). `demo`
// has the stream of a topic that is produced and a group that is behind (clickstream, read by
// clickstream-agg); `timeline` has a topic of 1,200 partitions and a day of readings of its ends
// (serve.sh and e2e/seed).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const strip = (page: Page) => page.getByTestId('time-strip');
const area = (page: Page, p: number) => page.getByTestId(`time-area-${p}`);

/** The messages of a topic, with the strip on a range. */
async function open(page: Page, query = '', cluster = 'demo', topic = 'clickstream') {
  await page.goto(`/c/${cluster}/t/${topic}?tab=messages${query ? `&${query}` : ''}`);
}

/** What the person reads under the cursor: the same words as the date the server is asked for. */
const words = (ms: number) =>
  new Date(ms).toLocaleString('fr-FR', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' });

/**
 * The pointer on a line at a fraction of its width, once the layout has stopped moving (the readers and the groups
 * arrive after the strip, and push the lines down) and the cursor answers. The box is measured again for each try: a
 * pointer placed from a box that has moved since lands elsewhere, where the cursor says nothing.
 */
async function pointAt(page: Page, line: number, f: number) {
  const lane = page.getByTestId(`time-line-${line}`);
  let box = (await lane.boundingBox())!;
  let still = 0;
  await expect
    .poll(
      async () => {
        const now = (await lane.boundingBox())!;
        still = now.x === box.x && now.y === box.y && now.width === box.width && now.height === box.height ? still + 1 : 0;
        box = now;
        return still;
      },
      { intervals: [150] },
    )
    .toBeGreaterThanOrEqual(3);
  await expect(async () => {
    box = (await lane.boundingBox())!;
    await page.mouse.move(box.x + box.width * f, box.y + box.height / 2);
    await expect(page.getByTestId('time-cursor-date')).toBeVisible({ timeout: 500 });
  }).toPass();
  return { x: box.x + box.width * f, y: box.y + box.height / 2, box };
}

/** An answer of the axis of time that nothing real could give: the states that are hard to meet. */
function mockTimeline(page: Page, topic: string, commit: (group: string, partition: number, from: number, to: number) => unknown) {
  return page.route(`**/api/v1/clusters/demo/topics/${topic}/timeline*`, async (route: Route) => {
    const url = new URL(route.request().url());
    const group = url.searchParams.get('group') ?? '';
    const to = Math.floor(Date.now() / 1000) * 1000;
    const from = to - 240 * 360_000;
    const items = [0, 1, 2, 3].map((partition) => ({
      partition,
      // Partition 1 was not read by Koncierge (-1 everywhere).
      produced: Array.from({ length: 240 }, (_, i) => (partition === 1 ? -1 : 40 + 30 * Math.sin(i / 9 + partition))),
      ...(group ? { commit: commit(group, partition, from, to) } : {}),
    }));
    await route.fulfill({ json: { at: to, live: true, from, to, step: 360, data_from: from, ...(group ? { group } : {}), items } });
  });
}

test('the axis is the period of the band: no choice of range, no strip of offsets, and `win` in the address moves it', async ({ page }) => {
  await open(page);
  // A day by default, as the band: on the 96 columns of the period of a day (15 minutes each), said in the legend; one area a partition.
  await expect(strip(page)).toBeVisible();
  await expect(page.getByTestId('log-strip')).toHaveCount(0);
  await expect(page.locator('[data-testid^="time-range-"]')).toHaveCount(0);
  await expect(strip(page)).toHaveAttribute('data-steps', '96');
  await expect(strip(page)).toHaveAttribute('data-step', '900');
  await expect(page.getByTestId('time-step')).toContainText('15 min');
  await expect(page.getByTestId('log-period')).toHaveText('production par partition sur 24 h');
  await expect(area(page, 0)).toHaveAttribute('d', /^M\d+,26L/);
  await expect(page.locator('[data-testid^="time-area-"]')).toHaveCount(12);
  // One area per partition of the answer of the server.
  const answer = await (await page.request.get('/api/v1/clusters/demo/topics/clickstream/timeline?range=24h')).json();
  expect(answer.items).toHaveLength(12);
  expect(answer.items[0].produced).toHaveLength(240);

  // The other periods of the band.
  await open(page, 'win=6h');
  await expect(page.getByTestId('time-step')).toContainText('5 min');
  await expect(strip(page)).toHaveAttribute('data-steps', '72');
  await open(page, 'win=7d');
  await expect(page.getByTestId('log-period')).toHaveText('production par partition sur 7 j');
  await expect(strip(page)).toHaveAttribute('data-steps', '84');
  await expect(strip(page)).toBeVisible();
  expect(Number(await strip(page).getAttribute('data-to')) - Number(await strip(page).getAttribute('data-from'))).toBe(7 * 24 * 3_600_000);
});

test('the position of a group is between two dates, in the colour of the group, and what the data lack is hatched', async ({ page }) => {
  // clickstream-agg is behind: the marks of its delay are those of the readings since the start, so
  // its bracket may still be open on the left (see the mocked answers below for both).
  await open(page, 'range=24h&group=clickstream-agg');
  const band = page.getByTestId('time-band-0-clickstream-agg');
  await expect(band).toBeVisible();
  const since = await band.getAttribute('data-since');
  const until = Number(await band.getAttribute('data-until'));
  const from = Number(await strip(page).getAttribute('data-from'));
  const to = Number(await strip(page).getAttribute('data-to'));
  expect(until).toBeGreaterThan(from);
  expect(until).toBeLessThan(to);
  if (since) {
    expect(Number(since)).toBeGreaterThan(from);
    expect(Number(since)).toBeLessThan(until);
    await expect(page.getByTestId('time-lag-0')).toHaveText(/^retard .+–.+$/);
  } else {
    await expect(page.getByTestId('time-lag-0')).toHaveText(/^retard ≥ /);
  }
  // The colour of the group is the one of its dot in the list, never a colour of state.
  const dot = await page.getByTestId('log-dot-clickstream-agg').evaluate((e) => (e as HTMLElement).style.background);
  expect(dot).toMatch(/^var\(--series-\d\)$/);
  // (The browser writes a space after the colon.)
  const written = ((await band.getAttribute('style')) ?? '').replace(/\s/g, '');
  expect(written).toContain(`--g:${dot}`.replace(/\s/g, ''));
  // The cluster has been read for minutes, not a day: the rest of the axis says so.
  const missing = page.getByTestId('time-missing');
  await expect(missing).toBeVisible();
  await expect(missing).toContainText('pas de données avant');
  const width = (await missing.boundingBox())!.width;
  const lane = (await page.getByTestId('time-line-0').boundingBox())!.width;
  expect(width).toBeGreaterThan(lane / 2);
  expect(width).toBeLessThan(lane);
});

test('a partition not read, a group without position, a group before the range, a bracket open on the left', async ({ page }) => {
  await mockTimeline(page, 'orders', (group, partition, from, to) => {
    if (partition === 2) return null;
    if (group === 'analytics') return partition === 3 ? { since: null, until: from - 3_600_000 } : { since: null, until: to - 3_600_000 };
    return { since: to - 20 * 60_000, until: to - 12 * 60_000 };
  });
  // One group, the one that is stopped: it is before the range on partition 3.
  await open(page, 'range=24h&group=analytics', 'demo', 'orders');
  await expect(page.getByTestId('time-unread-1')).toContainText('non lue par Koncierge');
  await expect(page.getByTestId('time-lag-2')).toHaveText('aucune position');
  await expect(page.getByTestId('time-before-3')).toBeVisible();
  await expect(page.getByTestId('time-lag-3')).toHaveText('≥ 24 h');
  await expect(page.getByTestId('time-before')).toContainText('analytics n’a rien validé depuis plus de 24 h');
  // Open on the left: nothing remembered is older than the message at its commit.
  await expect(page.getByTestId('time-band-0-analytics')).toHaveClass(/open/);
  await expect(page.getByTestId('time-band-0-analytics')).toHaveAttribute('data-since', '');
  await expect(page.getByTestId('time-lag-0')).toHaveText(/^retard ≥ /);

  // Every group at once: one thin bracket each, stacked, and no delay said on the right.
  await open(page, 'range=24h', 'demo', 'orders');
  await expect(page.getByTestId('time-band-0-billing')).toBeVisible();
  await expect(page.getByTestId('time-band-0-analytics')).toBeVisible();
  const [a, b] = await Promise.all([page.getByTestId('time-band-0-analytics').boundingBox(), page.getByTestId('time-band-0-billing').boundingBox()]);
  expect(Math.abs(a!.y - b!.y)).toBeGreaterThan(4);
  await expect(page.getByTestId('time-lag-0')).toHaveText('');
});

test('a replayed view has no position of group, and says why', async ({ page }) => {
  const at = Date.now() - 5 * 60_000;
  await open(page, `range=24h&group=clickstream-agg&at=${at}`);
  await expect(strip(page)).toBeVisible();
  await expect(page.getByTestId('time-past')).toContainText('en rejeu, l’axe montre la production seule');
  await expect(area(page, 0)).toHaveAttribute('d', /^M/);
  await expect(page.locator('[data-testid^="time-band-"]')).toHaveCount(0);
  // The server does not date a group at a past date: the question was not even asked.
  const live = await page.request.get(`/api/v1/clusters/demo/topics/clickstream/timeline?range=24h&group=clickstream-agg&at=${at}`);
  expect((await live.json()).items[0].commit).toBeUndefined();
  // Live, the words are not there.
  await open(page, 'range=24h&group=clickstream-agg');
  await expect(strip(page)).toBeVisible();
  await expect(page.getByTestId('time-past')).toHaveCount(0);
});

test('the cursor is common to all the lines and gives the date; a click reads the messages at that date', async ({ page }) => {
  test.setTimeout(90_000); // the end of the replay of `demo`, if the test runs first on a server just started
  // `demo` replays 15 minutes in 30 s from the start of the server: until it is over the axis ends in the past and
  // moves by minutes a second, and the last tenth of the hour holds no data yet.
  await scenario(page);
  await open(page, 'win=1h');
  await expect(area(page, 2)).toHaveAttribute('d', /^M/);
  // The last tenth of an hour: the data are there.
  const { x, y } = await pointAt(page, 2, 0.93);
  const label = page.getByTestId('time-cursor-date');
  const at = Number(await label.getAttribute('data-at'));
  expect(at % 1000).toBe(0);
  expect(await label.textContent()).toBe(words(at));
  // One cursor, from the first line to the last on screen.
  const cursor = await page.getByTestId('time-cursor').boundingBox();
  const rows = (await page.getByTestId('time-rows').boundingBox())!;
  expect(cursor!.y).toBeLessThanOrEqual(rows.y + 1);
  expect(cursor!.y + cursor!.height).toBeGreaterThanOrEqual(rows.y + rows.height - 1);
  // Moving along the same lines moves the date, to the second.
  await page.mouse.move(x - 40, y);
  await expect.poll(async () => Number(await label.getAttribute('data-at'))).toBeLessThan(at);

  // Back on the place: the click reads the date the cursor says at that moment (the axis follows the readings, so it
  // is read here, not taken from the first move).
  await page.mouse.move(x, y);
  await expect(label).toBeVisible();
  const said = Number(await label.getAttribute('data-at'));
  const asked = page.waitForRequest((r) => /\/topics\/clickstream\/messages\?/.test(r.url()) && new URL(r.url()).searchParams.has('from'));
  await page.mouse.click(x, y);
  const q = new URL((await asked).url()).searchParams;
  // The partition of the line, and the date that was under the cursor.
  expect(q.get('partition')).toBe('2');
  expect(Number(q.get('from'))).toBe(said);
  await expect(page).toHaveURL(new RegExp(`partition=2.*from=${said}|from=${said}.*partition=2`));
  await expect(page.getByTestId('messages-status')).toBeVisible();
  // The date is typed in the form, to the second (the browser leaves out the seconds of a field when they are 00), and
  // is the one that was clicked; it is marked on the axis.
  const typed = page.getByTestId('messages-from');
  await expect(typed).toHaveValue(/T\d\d:\d\d(:\d\d)?$/);
  expect(new Date(await typed.inputValue()).getTime()).toBe(said);
  await expect(page.getByTestId('time-fixed')).toHaveAttribute('data-at', String(said));
});

test('a click where the data do not reach reads nothing', async ({ page }) => {
  await open(page, 'range=24h');
  await expect(page.getByTestId('time-missing')).toBeVisible();
  const lane = (await page.getByTestId('time-line-0').boundingBox())!;
  await page.mouse.move(lane.x + 20, lane.y + 10);
  await expect(page.getByTestId('time-cursor')).toHaveCount(0);
  await page.mouse.click(lane.x + 20, lane.y + 10);
  await expect(page).not.toHaveURL(/from=/);
});

test('1,200 partitions on a day open in under 3 s: an aggregate, then the lines on screen only', async ({ page }) => {
  // From the opening of the tab to the area on screen.
  const t0 = Date.now();
  await open(page, '', 'timeline', 'wide.events');
  await expect(strip(page)).toHaveAttribute('data-mode', 'aggregate');
  await expect(page.getByTestId('time-area')).toHaveAttribute('d', /^M/);
  const opened = Date.now() - t0;
  console.log(`1,200 partitions on 24 h: opened in ${opened} ms`);
  expect(opened).toBeLessThan(3000);
  await expect(page.getByTestId('time-say')).toContainText(/1.200 partitions/);
  await expect(page.getByTestId('time-lines-aggregate')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('time-step')).toContainText('15 min');

  // One by one: a handful of lines are drawn, the others as one scrolls.
  const t1 = Date.now();
  await page.getByTestId('time-lines-one').click();
  await expect(area(page, 0)).toHaveAttribute('d', /^M/);
  expect(Date.now() - t1).toBeLessThan(3000);
  const drawn = await page.locator('[data-testid^="time-area-"]').count();
  expect(drawn).toBeGreaterThan(5);
  expect(drawn).toBeLessThan(60);
  await page.getByTestId('time-rows').evaluate((e) => (e.scrollTop = e.scrollHeight));
  await expect(area(page, 1199)).toHaveAttribute('d', /^M/);
  await expect(page.locator('[data-testid^="time-area-"]')).not.toHaveCount(1200);
  // A line stays a path: nothing heavier than one per partition on screen.
  expect(await page.locator('[data-testid^="time-line-"] svg').count()).toBeLessThan(60);
});

// The cursor and the click say a date by the same function (TimeStrip.dateAt), so a test that only compares the label
// with the click cannot see a layer of the pointer that is not on the lines. This one computes the date from the scale
// of the axis (data-from, data-to) and the place of the pointer on a line, with nothing of the component's own.
test('the date under the pointer is the scale of the axis read on the line, for the label and for the click', async ({ page }) => {
  test.setTimeout(90_000); // the end of the replay of `demo`, if the test runs first on a server just started
  await scenario(page); // the replay of `demo` is over: the axis ends now, and the last tenth of the hour has data
  await open(page, 'win=1h');
  await expect(area(page, 2)).toHaveAttribute('d', /^M/);
  const [from, to, step] = await Promise.all(['data-from', 'data-to', 'data-step'].map(async (a) => Number(await strip(page).getAttribute(a))));
  expect(to - from).toBe(3_600_000);
  const label = page.getByTestId('time-cursor-date');
  // The data are in the last tenth of an hour (see the test above): the points are taken there.
  for (const f of [0.94, 0.96, 0.985]) {
    const { x, box: lane } = await pointAt(page, 2, f);
    // A step is the finest that the data tell: the pointer must not be off by more.
    const want = from + ((x - lane.x) / lane.width) * (to - from);
    expect(Math.abs(Number(await label.getAttribute('data-at')) - want)).toBeLessThanOrEqual(step * 1000);
  }
  const { x, y, box: lane } = await pointAt(page, 2, 0.95);
  const want = from + ((x - lane.x) / lane.width) * (to - from);
  const asked = page.waitForRequest((r) => /\/topics\/clickstream\/messages\?/.test(r.url()) && new URL(r.url()).searchParams.has('from'));
  await page.mouse.click(x, y);
  const read = Number(new URL((await asked).url()).searchParams.get('from'));
  expect(Math.abs(read - want)).toBeLessThanOrEqual(step * 1000);
});
