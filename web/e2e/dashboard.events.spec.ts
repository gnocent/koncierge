import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep, headers } from './dashboard-fit';

// The form `events` of the dashboard: the frieze of events drawn without overflow at its three sizes, five lanes in the order of the contract,
// a note posted by the API shown in its lane, a mark that leads to the activity page. The blocks are written by the real routes.
const block = { form: 'events', object: 'cluster', selection: { mode: 'all' }, window: '24h', clusters: ['demo'] };
const path = '/c/demo/dashboard';
const LANES = ['alerts', 'brokers', 'topics', 'operations', 'notes'];
type Lane = { key: string; items: unknown[] };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** What the block serves: its window and its lanes, once the answer is there. */
async function served(page: Page, id: string): Promise<{ from: number; to: number; lanes: Lane[] }> {
  let events: { from: number; to: number; lanes: Lane[] } | undefined;
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        events = d.events;
        return events?.lanes?.length ?? 0;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBe(5);
  return events!;
}
const counts = (e: { lanes: Lane[] }) => Object.fromEntries(e.lanes.map((l) => [l.key, l.items.length]));

test('a frieze of events is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 'ev-cluster', block)).ok()).toBe(true);
  const e = await served(page, 'ev-cluster');
  console.log('events lanes on 24h:', JSON.stringify(counts(e)));
  await sweep(page, 'events', 'demo', 'ev-cluster', block, path, {
    each: async (cell) => {
      await expect(cell.getByTestId('dashboard-events')).toBeVisible();
      await expect(cell.getByTestId('events-lane').first()).toBeVisible({ timeout: 60_000 });
    },
  });
});

test('five lanes, in the order of the contract, at the default and the biggest size', async ({ page }) => {
  const [, def, max] = await sizesOf(page, 'events');
  for (const [i, size] of [def, max].entries()) {
    expect((await put(page, 'demo', `e2${i}`, { ...block, ...size })).ok()).toBe(true);
    await served(page, `e2${i}`);
    await openNarrow(page, path);
    const lanes = cells(page).first().getByTestId('events-lane');
    await expect(lanes).toHaveCount(5);
    expect(await lanes.evaluateAll((l) => l.map((e) => e.getAttribute('data-lane')))).toEqual(LANES);
    await empty(page, 'demo');
  }
});

test('a note posted by the API appears in the lane of the notes and its mark leads to the activity page', async ({ page }) => {
  const [, def] = await sizesOf(page, 'events');
  expect((await put(page, 'demo', 'e3', { ...block, ...def })).ok()).toBe(true);
  const before = await served(page, 'e3');
  const notesBefore = before.lanes.find((l) => l.key === 'notes')!.items.length;
  const at = Math.round((before.from + before.to) / 2);
  const text = `frieze note ${at}`;
  const r = await page.request.post('/api/v1/clusters/demo/annotations', { data: { nature: 'note', scope: 'cluster', name: '', from: at, to: 0, text, ref: '' }, headers: await headers(page) });
  expect(r.status()).toBe(201);
  const made = (await r.json()) as { id: number };
  try {
    await expect
      .poll(async () => ((await (await page.request.get(`${base('demo')}/blocks/e3/data`)).json()).events?.lanes ?? []).find((l: Lane) => l.key === 'notes')?.items.length, { timeout: 60_000, intervals: [2000] })
      .toBe(notesBefore + 1);
    await openNarrow(page, path);
    const lane = cells(page).first().locator('[data-testid=events-lane][data-lane=notes]');
    const marks = lane.getByTestId('events-mark');
    await expect(marks.first()).toBeVisible();
    expect(await marks.count(), 'the notes lane has at least one mark').toBeGreaterThan(0);
    await expect(marks.first()).toHaveAttribute('href', /^\/c\/demo\/events\?before=\d+/);
  } finally {
    await page.request.delete(`/api/v1/clusters/demo/annotations/${made.id}`, { headers: await headers(page) });
  }
});

test('a click on a mark arrives on the activity page of the cluster', async ({ page }) => {
  const [, def] = await sizesOf(page, 'events');
  expect((await put(page, 'demo', 'e4', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'e4');
  await openNarrow(page, path);
  const marks = cells(page).first().getByTestId('events-mark');
  // Every mark keeps a width that can be clicked (MIN_BAR), the shortest episode too.
  const link = marks.first();
  await expect(link).toHaveAttribute('href', /^\/c\/demo\/events\?before=\d+/);
  await link.click();
  await expect(page).toHaveURL(/\/c\/demo\/events/);
});
