import { test, expect, type Page } from '@playwright/test';
import { login, scenario } from './helpers';
import { groupUrl } from './conso-helpers';
import { closeCompare, openCompare } from './foot-helpers';
import type { CurvePoint } from '../src/lib/api';
import { asCompare, compareShift, shifted, unavailable } from '../src/lib/curveCompare';

test.beforeEach(async ({ page }) => {
  await login(page);
});

const drawn = async (page: import('@playwright/test').Page, kind: string) => {
  const curve = page.getByTestId(`curve-${kind}`);
  await expect(curve).toBeVisible();
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 15_000 }).toBeGreaterThan(1);
  await expect(curve.locator('path.line')).toHaveAttribute('d', /^M.* L/); // a flat line has no height: it reads as hidden
};

test('a topic has its curves, a value under the pointer', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
  await drawn(page, 'topic_end');
  await drawn(page, 'topic_bytes');
  const curve = page.getByTestId('curve-topic_end');
  await curve.locator('svg[role="img"]').hover(); // the figure holds the pictogram too, which is an svg
  await expect(curve.getByTestId('curve-value')).toContainText('msg/s');
});

test('a broker has its curves', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/b/1?tab=health&view=curves&win=1h');
  await drawn(page, 'broker_replicas');
  await drawn(page, 'broker_leaders');
  await drawn(page, 'broker_disk_ratio');
});

test('a group says its delay in seconds, bounded, and its curves', async ({ page }) => {
  await scenario(page);
  // The delay is read on the Activity of the group; the rebalances are the view History.
  await page.goto(groupUrl('demo', 'billing', undefined, { win: '1h' }));
  await expect(page.getByTestId('group-behind')).toBeVisible();
  await expect(page.getByTestId('group-behind')).toContainText(/entre .+ et .+|≈ .+|plus de|à jour|^0 s$/); // a group that is up to date: nothing has waited
  await page.goto('/c/demo/g/billing?win=1h&view=activity');
  await expect(page.getByTestId('group-history')).toBeVisible();
  // The curves of the group are the drawing of its Activity: what is written above the axis, what is read below, and between them the
  // unread messages, in the colour of a lag, all in one figure. billing is up to date and has none to draw: clickstream-agg, which falls behind, has.
  await page.goto(groupUrl('demo', 'billing', undefined, { win: '1h' }));
  const flux = page.getByTestId('activity-flux');
  await expect(flux.getByTestId('activity-produced')).toBeVisible();
  await expect(flux.getByTestId('activity-read')).toBeVisible();
  await page.goto(groupUrl('demo', 'clickstream-agg', undefined, { win: '1h' }));
  await expect(flux.locator('path[stroke="var(--bad)"]').first()).toHaveAttribute('d', /^M.*L/);
});

test('at a date a group keeps the estimate, which is all that is stored', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/g/billing?at=${s.healed + 20_000}`);
  // The Activity tab of 0.59: the estimate of the unread messages is there, the bytes read, never stored, have no tile.
  await expect(page.getByTestId('group-activity')).toBeVisible();
  await expect(page.getByTestId('group-lag')).toBeVisible();
  await expect(page.getByTestId('group-top-read')).toHaveCount(0);
});

// A curve has room to be read: a plot of 170 px at least, its area fading
// under the line, its last point marked.
test('a curve is tall enough to read, its area fading under it', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await scenario(page);
  await page.goto('/c/demo/b/1?tab=health&view=curves&win=1h');
  await drawn(page, 'broker_disk_ratio');
  const curve = page.getByTestId('curve-broker_disk_ratio');
  const box = await curve.locator('svg[role="img"]').boundingBox();
  expect(box && box.height >= 170).toBe(true);
  await expect(curve.locator('polygon.area')).toHaveAttribute('fill', /^url\(#curve-fade-/);
  await expect(curve.locator('.dot')).toHaveCount(1);
  await expect(curve.getByTestId('curve-max')).toBeVisible();
});

// The comparison of a curve with itself (v25): blocks under the title, `cmp` in the address, the same series read on the
// window moved back and drawn in dashes. The cluster `kafka4-replay` has 72 hours of history (serve.sh), enough for an hour
// and a day earlier; the week earlier is proved absent there, and by pure reasoning on the dates (lib/curveCompare.ts).
const REPLAY = 'kafka4-replay';

/** Waits for the replay of the cluster to be over: its latest readings are those of the last hour. */
async function replayed(page: Page) {
  await expect
    .poll(
      async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${REPLAY}/curve?kind=topic_end&key=prod.commandes&from=${now - 3_600_000}&to=${now}`);
        return r.ok() ? ((await r.json()).points ?? []).length : 0;
      },
      { timeout: 200_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
}

const points = async (page: Page, key: string, from: number, to: number, at?: number): Promise<CurvePoint[]> => {
  const r = await page.request.get(`/api/v1/clusters/${REPLAY}/curve?kind=topic_end&key=${key}&from=${from}&to=${to}${at ? `&at=${at}` : ''}`);
  expect(r.ok()).toBe(true);
  return (await r.json()).points ?? [];
};

test('the blocks of comparison are in the address and draw the same series, dashed, with a legend', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await page.goto(`/c/${REPLAY}/t/prod.commandes?tab=curves&win=24h`);
  const curve = page.getByTestId('curve-topic_end');
  const blocks = page.getByTestId('foot-compare');
  await expect(curve).toBeVisible({ timeout: 30_000 });
  await openCompare(page);
  await expect(blocks).toBeVisible();
  // Blocks, not a list: four buttons, none taken at first, and nothing drawn.
  await expect(blocks.getByRole('button')).toHaveText([/Aucune/, /Heure d’avant/, /Veille/, /Semaine d’avant/]);
  await expect(page.getByTestId('foot-compare-none')).toHaveAttribute('aria-pressed', 'true');
  await expect(curve.getByTestId('curve-cmp-line')).toHaveCount(0);
  await expect(curve.getByTestId('curve-cmp-legend')).toHaveCount(0);

  await page.getByTestId('foot-compare-1d').click();
  await expect(page).toHaveURL(/[?&]cmp=1d(&|$)/);
  await expect(page.getByTestId('foot-compare-1d')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('foot-compare-none')).toHaveAttribute('aria-pressed', 'false');
  // A missed reading cuts the line: a piece of one point has nothing to show.
  await expect(curve.getByTestId('curve-cmp-line').filter({ visible: true }).first()).toBeVisible({ timeout: 30_000 });
  // The line says it is a comparison by its dashes, not by its colour alone; the legend draws the same dashes.
  expect(await curve.getByTestId('curve-cmp-line').first().evaluate((e) => getComputedStyle(e).strokeDasharray)).not.toBe('none');
  const legend = curve.getByTestId('curve-cmp-legend');
  await expect(legend).toContainText('Maintenant');
  await expect(legend).toContainText('Veille : la même fenêtre décalée de 24 h');
  expect(await legend.locator('li.cmp i').evaluate((e) => getComputedStyle(e).borderTopStyle)).toBe('dashed');
  expect(await legend.locator('li.main i').evaluate((e) => getComputedStyle(e).borderTopStyle)).toBe('solid');
  await expect(curve.getByTestId('curve-cmp-read')).toContainText('veille, même heure');
  // The main line is still there, solid.
  await expect(curve.locator('path.line')).toHaveAttribute('d', /^M.*L/);

  // One shift at a time, and the choice stays in the address.
  await page.getByTestId('foot-compare-1h').click();
  await expect(page).toHaveURL(/[?&]cmp=1h(&|$)/);
  await expect(page.getByTestId('foot-compare-1d')).toHaveAttribute('aria-pressed', 'false');
  await expect(legend).toContainText('Heure d’avant : la même fenêtre décalée de 1 h');
  await page.reload();
  await openCompare(page);
  await expect(page.getByTestId('foot-compare-1h')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('curve-topic_end').getByTestId('curve-cmp-line').first()).toBeVisible({ timeout: 30_000 });

  await page.getByTestId('foot-compare-none').click();
  await expect(page).not.toHaveURL(/cmp=/);
  await expect(page.getByTestId('curve-topic_end').getByTestId('curve-cmp-line')).toHaveCount(0);
});

test('the comparison is the same series read an hour earlier: the reference written is the one of the server', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  // A date in the past, so that both readings are fixed: the window of 6 hours ending 3 hours ago, against an hour earlier.
  const at = Date.now() - 3 * 3_600_000;
  const [win, hour] = [6 * 3_600_000, 3_600_000];
  await page.goto(`/c/${REPLAY}/t/prod.commandes?tab=curves&win=6h&at=${at}&cmp=1h`);
  const read = page.getByTestId('curve-topic_end').getByTestId('curve-cmp-read');
  await expect(read).toBeVisible({ timeout: 30_000 });
  const [main, ref] = await Promise.all([points(page, 'prod.commandes', at - win, at, at), points(page, 'prod.commandes', at - win - hour, at - hour, at - hour)]);
  const last = main[main.length - 1];
  const dated = ref.map((p) => ({ t: p.t + hour / 1000, v: p.v }));
  const expected = dated.reduce((best, p) => (Math.abs(p.t - last.t) < Math.abs(best.t - last.t) ? p : best));
  expect(Math.abs(expected.t - last.t)).toBeLessThanOrEqual(300);
  expect(Number(await read.getAttribute('data-value'))).toBeCloseTo(expected.v, 6);
  // The percentage is the change of the value against it.
  const pct = Math.round(((last.v - expected.v) / expected.v) * 100);
  if (expected.v !== 0 && Math.abs(pct) < 1000) await expect(read).toContainText(`(${pct > 0 ? '+' : pct < 0 ? '−' : ''}${Math.abs(pct)} %)`);
});

test('a block that cannot be taken stays in view with its word: the week is out of the history of a cluster of 72 hours, before any click', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await page.goto(`/c/${REPLAY}/t/prod.commandes?tab=curves&win=24h`);
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve).toBeVisible({ timeout: 30_000 });
  await openCompare(page);
  // The summary of the cluster says where its history starts (history_from): the week is judged on it, with nothing read.
  await expect(page.getByTestId('foot-compare-1w')).toContainText('hors historique', { timeout: 30_000 });
  await expect(page.getByTestId('foot-compare-1w')).toBeDisabled();
  // The reason is in the bubble of the block switched off (no paragraph under the blocks), and in its name for the screen readers.
  await expect(page.getByTestId('foot-compare-1w')).toHaveAttribute('aria-label', /Le cluster n’a pas d’historique aussi loin/);
  await page.getByTestId('foot-compare-1w').locator('..').hover();
  await expect(page.getByRole('tooltip')).toContainText('Le cluster n’a pas d’historique aussi loin');
  await page.mouse.move(0, 0);
  await expect(curve.getByTestId('curve-cmp-line')).toHaveCount(0);
  await expect(curve.getByTestId('curve-cmp-legend')).toHaveCount(0);
  // The shorter shifts stay open, and still draw.
  await expect(page.getByTestId('foot-compare-1d')).toBeEnabled();
  await page.getByTestId('foot-compare-1d').click();
  await closeCompare(page);
  await expect(curve.getByTestId('curve-cmp-line').first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('foot-compare-1w')).toContainText('hors historique');
});

test('over seven days an hour and a day overlap, over fifteen the week is out of the history', async ({ page }) => {
  await scenario(page);
  // Since v28 a comparison older than the history of the cluster is greyed before any reading (decision of 22/11); the
  // demo is younger than the shift, so the summary claims an old history for the reading itself to be tested here.
  await page.route('**/api/v1/clusters', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const c of body.items ?? []) c.history_from = 1;
    await route.fulfill({ response: r, json: body });
  });
  await page.goto('/c/demo/t/clickstream?tab=curves&win=7d');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve).toBeVisible({ timeout: 30_000 });
  await openCompare(page);
  for (const c of ['1h', '1d']) {
    await expect(page.getByTestId(`foot-compare-${c}`)).toBeDisabled();
    await expect(page.getByTestId(`foot-compare-${c}`)).toContainText('se recouvre');
  }
  await expect(page.getByTestId('foot-compare-1w')).toBeEnabled();
  await page.goto('/c/demo/t/clickstream?tab=curves&win=15d');
  await expect(page.getByTestId('foot-compare-1w')).toBeDisabled({ timeout: 30_000 });
  await expect(page.getByTestId('foot-compare-1w')).toContainText('hors historique');
  // An address that asks for what cannot be read draws nothing and says nothing wrong.
  await expect(page.getByTestId('foot-compare-1w')).toHaveAttribute('aria-label', /au-delà des 15 jours/);
  await page.goto('/c/demo/t/clickstream?tab=curves&win=15d&cmp=1w');
  await openCompare(page);
  await expect(page.getByTestId('foot-compare-1w')).toHaveAttribute('aria-pressed', 'true');
  await expect(curve.getByTestId('curve-cmp-line')).toHaveCount(0);
});

test('a hole in the series of the day before breaks the dashed line, and the curve says when', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  // prod.referentiel was away from 44 h to 44 h 30 of the replay: a day later, its comparison has a hole of half an hour.
  await page.goto(`/c/${REPLAY}/t/prod.referentiel?tab=curves&win=24h&cmp=1d`);
  const curve = page.getByTestId('curve-topic_end');
  const gap = curve.getByTestId('curve-cmp-gap');
  await expect(gap).toBeVisible({ timeout: 60_000 });
  await expect(gap).toHaveText(/^Veille\s: .+ sans relevé \((de \d\d:\d\d à|à) \d\d:\d\d(, (de \d\d:\d\d à|à) \d\d:\d\d)*\)\. Le trait pointillé est interrompu, jamais relié en ligne droite\.$/);
  // Two pieces at least, one on each side: the hole is not joined.
  expect(await curve.getByTestId('curve-cmp-line').count()).toBeGreaterThanOrEqual(2);
});

test('a comparison that cannot be read says so and leaves the curve as it was', async ({ page }) => {
  test.setTimeout(90_000);
  await scenario(page);
  // Since v28 a comparison older than the history of the cluster is greyed before any reading (decision of 22/11); the
  // demo is younger than the shift, so the summary claims an old history for the reading itself to be tested here.
  await page.route('**/api/v1/clusters', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const c of body.items ?? []) c.history_from = 1;
    await route.fulfill({ response: r, json: body });
  });
  // Only the series moved back fails: the reading of the window itself ends now, the one of the comparison an hour before.
  await page.route('**/api/v1/clusters/demo/curve?*', (route) => {
    const to = Number(new URL(route.request().url()).searchParams.get('to'));
    return to < Date.now() - 1_800_000 ? route.abort() : route.continue();
  });
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h&cmp=1h');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve.getByTestId('curve-cmp-error')).toContainText('Erreur', { timeout: 30_000 });
  // In the words of the project, not those of the browser (« Failed to fetch »).
  await expect(curve.getByTestId('curve-cmp-error')).toHaveText('Erreur : le serveur ne répond pas');
  await expect(curve.getByTestId('curve-cmp-line')).toHaveCount(0);
  await expect(curve.locator('path.line')).toHaveAttribute('d', /^M.*L/);
  await openCompare(page);
  await expect(page.getByTestId('foot-compare')).toBeVisible();
});

// What can be read at each shift, by reasoning on the dates only (the end of a partition and the commits of a group are kept
// at their step for 72 hours: no curve of the screens asks for them to be compared yet).
test('what can be compared is judged on the dates, and the week is not a rule shift', () => {
  const [h, d] = [3_600_000, 86_400_000];
  const now = 1_800_000_000_000;
  expect(['1h', '1d', '1w', '1m'].map(asCompare)).toEqual(['1h', '1d', '1w', undefined]);
  expect(['1h', '1d', '1w'].map((c) => compareShift(c as '1h'))).toEqual([3600, 86400, 604800]);
  // A topic: 5 minutes for 15 days.
  expect(unavailable('1w', 'topic_end', d, now, now)).toBeUndefined();
  expect(unavailable('1w', 'topic_end', 7 * d, now, now)).toBeUndefined();
  expect(unavailable('1w', 'topic_end', 15 * d, now, now)).toBe('history');
  expect(unavailable('1d', 'topic_end', 7 * d, now, now)).toBe('overlap');
  expect(unavailable('1h', 'topic_end', 15 * d, now, now)).toBe('overlap');
  // A date in the past counts from that date: the window and the shift must be inside the 15 days from now.
  expect(unavailable('1d', 'topic_end', d, now - 13 * d, now)).toBeUndefined();
  expect(unavailable('1d', 'topic_end', d, now - 14 * d, now)).toBe('history');
  // A partition: a point a minute for 72 hours, the day before only.
  expect(unavailable('1h', 'end', d, now, now)).toBeUndefined();
  expect(unavailable('1d', 'end', d, now, now)).toBeUndefined();
  expect(unavailable('1w', 'end', d, now, now)).toBe('kept');
  expect(unavailable('1d', 'end', d, now - 2 * d, now)).toBe('kept');
  expect(unavailable('1h', 'end', h, now, now)).toBeUndefined();

  // The series moved onto the window and cut at its holes, which a line never joins.
  const base = 1_800_000_000;
  const at = (...ts: number[]) => ts.map((i) => ({ t: base + 300 * i, v: i }));
  const s = shifted(at(0, 1, 2, 3, 10, 11), '1d');
  expect(s.slice).toBe(300);
  expect(s.runs.map((r) => r.map((p) => p.t))).toEqual([[0, 1, 2, 3].map((i) => base + 86400 + 300 * i), [10, 11].map((i) => base + 86400 + 300 * i)]);
  expect(s.holes).toEqual([[base + 86400 + 300 * 4, base + 86400 + 300 * 9]]);
  expect(shifted(at(0, 1, 2), '1w').runs).toHaveLength(1);
});
