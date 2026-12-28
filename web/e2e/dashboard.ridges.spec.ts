import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `ridges` of the dashboard: one crest per day of the rate of a topic, on `lente`, replayed over 15 days (on the demo of `tidy`
// the rate is zero and every crest is flat). The screen is compared with the answer the page itself has received, so the bench may move on.
const cluster = 'lente';
const TOPIC = 'shipments.tracking-events.v1';
// The group of this topic whose lag says the replay has caught up with the present.
const GROUP = 'eta-predictor-consumer';
const block = { form: 'ridges', object: 'topic', selection: { mode: 'names', names: [TOPIC] }, measure: 'topic_rate', window: '7d', clusters: [cluster] };
const path = `/c/${cluster}/dashboard`;

type Served = { calendar?: { days: string[]; hours: (number | null)[][] } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

const measured = (row: (number | null)[]) => row.filter((v): v is number => v !== null);
/** The days before today with every hour of the clock (23 on the day of a time change). */
const complete = (s: Served) => (s.calendar?.hours ?? []).slice(0, -1).flatMap((r, i) => (measured(r).length >= 23 ? [i] : []));
/** The complete days with traffic: without one, the crests would be flat and prove nothing. */
const busy = (s: Served) => complete(s).filter((i) => measured(s.calendar!.hours[i]).some((v) => v > 0));

/** Waits until the replay, which takes minutes, has caught up, and the route of the block then serves a complete day with traffic. */
async function served(page: Page, id: string) {
  await expect
    .poll(async () => (await (await page.request.get(`/api/v1/clusters/${cluster}/groups/${GROUP}`)).json()).summary?.lag ?? 0, { timeout: 600_000, intervals: [5_000] })
    .toBeGreaterThan(5000);
  await expect
    .poll(async () => busy((await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Served).length, { timeout: 600_000, intervals: [2000, 5000] })
    .toBeGreaterThan(0);
}

/** The last answer of the block that the page has received. */
function received(page: Page, id: string) {
  const last: { data: Served } = { data: {} };
  page.on('response', async (r) => {
    if (!r.url().includes(`/blocks/${id}/data`) || !r.ok()) return;
    try {
      last.data = (await r.json()) as Served;
    } catch {
      // The page left before the body was read: the next answer replaces it.
    }
  });
  return last;
}

/** What each row should say: its day, its measured hours, its maximum, and whether it is today (the last one). */
const rows = (s: Served) =>
  s.calendar!.days.map((day, i) => {
    const v = measured(s.calendar!.hours[i]);
    return { day, points: v.length, max: v.length ? Math.max(...v) : null, today: i === s.calendar!.days.length - 1 };
  });

const onScreen = (cell: Locator) =>
  cell.getByTestId('ridges-day').evaluateAll((els) =>
    els.map((e) => ({
      day: e.getAttribute('data-day'),
      points: Number(e.getAttribute('data-points')),
      max: e.hasAttribute('data-max') ? Number(e.getAttribute('data-max')) : null,
      today: e.getAttribute('data-today') === '1',
    })),
  );

/** The screen says what the answer says: a row per day, in its order, today last and alone. */
async function sameAsAnswer(cell: Locator, last: { data: Served }) {
  await expect(async () => {
    const drawn = await onScreen(cell);
    expect(drawn.length).toBeGreaterThan(0);
    expect(drawn).toEqual(rows(last.data));
  }).toPass({ timeout: 30_000 });
}

test('the crests of a topic at their three sizes are the days of the answer, today last', async ({ page }) => {
  test.setTimeout(720_000);
  const last = received(page, 'rg-orders');
  await sweep(page, 'ridges', cluster, 'rg-orders', block, path, {
    ready: () => served(page, 'rg-orders'),
    each: async (cell) => {
      await sameAsAnswer(cell, last);
      await expect(cell.getByTestId('dashboard-empty-series')).toHaveCount(0);
      // Today is always labelled, whatever the other days have room for.
      await expect(cell.getByTestId('ridges-label').last()).toHaveText(/^(aujourd’hui|today)$/);
    },
  });
});

test('the hover reads an hour of a day and a click leads to the page of the topic', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'ridges');
  expect((await put(page, cluster, 'rg-hover', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'rg-hover');
  const last = received(page, 'rg-hover');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await sameAsAnswer(cell, last);
  const cursor = cell.getByTestId('ridges-cursor');
  const tip = page.getByTestId('readout');
  const HOUR = 10; // not a time change: every complete day has it
  let point = { x: 0, y: 0 };
  await expect(async () => {
    const full = complete(last.data).at(-1)!;
    // Just above the base line of the latest complete day. The plot reaches 6 px past the first and the last hour.
    const area = (await cell.locator('rect.catch').boundingBox())!;
    const line = (await cell.getByTestId('ridges-day').nth(full).locator('line.base').boundingBox())!;
    point = { x: area.x + 6 + (HOUR / 23) * (area.width - 12), y: line.y - 2 };
    await page.mouse.move(0, 0);
    await page.mouse.move(point.x, point.y);
    await expect(cursor).toHaveAttribute('data-hour', String(HOUR), { timeout: 1000 });
    const day = (await cursor.getAttribute('data-day'))!;
    const i = last.data.calendar!.days.indexOf(day);
    expect(i, `the day ${day} of the cursor is one of the answer`).toBeGreaterThanOrEqual(0);
    expect(Number(await cursor.getAttribute('data-value'))).toBe(last.data.calendar!.hours[i][HOUR]);
    await expect(tip).toBeVisible({ timeout: 1000 });
    const text = (await tip.textContent()) ?? '';
    expect(text).toMatch(new RegExp(`(?<!\\d)${HOUR}(\\s?h|:00)`));
    expect(text).toMatch(new RegExp(`(?<!\\d)0?${Number(day.slice(8))}(?!\\d)`));
  }).toPass({ timeout: 30_000 });
  const href = `/c/${cluster}/t/${TOPIC}`;
  await expect(cell.getByTestId('ridges-link')).toHaveAttribute('href', href);
  await page.mouse.click(point.x, point.y);
  await expect(page).toHaveURL(new RegExp(href));
});

test('the crests in the light and the dark theme', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'ridges');
  expect((await put(page, cluster, 'rg-theme', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'rg-theme');
  for (const [theme, name] of [['light', 'clair'], ['dark', 'sombre']]) {
    await page.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell.getByTestId('ridges-day').first()).toBeVisible({ timeout: 60_000 });
    await cell.screenshot({ path: `../captures/v059-rendus/ridges-${name}.png` });
  }
});
