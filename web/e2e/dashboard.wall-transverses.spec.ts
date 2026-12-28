import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { put, empty, rect, drawing } from './dashboard-fit';

// The cross-cutting forms (quadrant, balance, waterfall, before-after, horizon, ranking, deviation) and the five that came after them (cumulative
// flow, candles, ridges, parallel coordinates, Marimekko) follow the single column under 900 px and the wall at 1920 x 1080 like the others: each
// is drawn whole inside its cell. Run on `tidy` (the demo replayed over 10 days), where every one of them has its history. The file name sorts after dashboard.spec.ts on purpose (see dashboard.wall-layout.spec.ts).
const cluster = 'tidy';
const path = `/c/${cluster}/dashboard`;
const TOP10 = { object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: 'topic_rate' };
type Forms = [string, Record<string, unknown>][];
const transverse: Forms = [
  ['quadrant', { ...TOP10, measure_y: 'topic_size', window: 'now' }],
  ['balance', { object: 'broker', selection: { mode: 'all' }, measure: 'broker_in', window: 'now' }],
  ['waterfall', { object: 'cluster', selection: { mode: 'names', names: [cluster] }, measure: 'cluster_size', window: '24h' }],
  ['beforeafter', { ...TOP10, window: '24h' }],
  ['horizon', { ...TOP10, window: '24h' }],
  ['ranking', { ...TOP10, window: '24h' }],
  ['deviation', { ...TOP10, window: '24h' }],
];
const five: Forms = [
  ['cumulative', { object: 'group', selection: { mode: 'names', names: ['billing'] }, window: '24h' }],
  ['candles', { object: 'topic', selection: { mode: 'names', names: ['orders'] }, measure: 'topic_size', window: '24h' }],
  ['ridges', { object: 'topic', selection: { mode: 'names', names: ['orders'] }, measure: 'topic_size', window: '7d' }],
  ['parallel', { ...TOP10, measures: ['topic_size', 'topic_readers'], window: 'now' }],
  ['marimekko', { ...TOP10, measure: 'topic_size', window: 'now' }],
];

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

async function pose(page: Page, forms: Forms) {
  let i = 0;
  for (const [form, block] of forms) expect((await put(page, cluster, `t${i++}`, { form, ...block })).ok(), `${form} is accepted`).toBe(true);
}

async function drawnInside(page: Page, cell: string, forms: Forms) {
  for (const [form] of forms) {
    const d = drawing(page.locator('body'), form);
    await expect(d, `${form} is drawn`).toHaveCount(1, { timeout: 60_000 });
    const r = await rect(d);
    const c = await rect(d.locator(`xpath=ancestor::*[@data-testid="${cell}"]`));
    expect(r.width, `${form} has a width`).toBeGreaterThan(40);
    expect(r.height, `${form} has a height`).toBeGreaterThan(40);
    expect(r.x, `${form} starts in its cell`).toBeGreaterThanOrEqual(c.x - 1);
    expect(r.x + r.width, `${form} ends in its cell`).toBeLessThanOrEqual(c.x + c.width + 1);
    expect(r.y + r.height, `${form} stops in its cell`).toBeLessThanOrEqual(c.y + c.height + 1);
    // Every text it writes stays inside the body of its block (a label cut by the edge, or written over the title, is a defect).
    const out = await d.evaluate((e) => {
      const body = e.closest('[data-testid="dashboard-body"]')?.getBoundingClientRect();
      if (!body) return ['no body'];
      return [...e.querySelectorAll('svg text')]
        .map((t) => ({ t: t.textContent ?? '', r: t.getBoundingClientRect() }))
        .filter(({ r }) => r.width > 0 && (r.left < body.left - 1 || r.right > body.right + 1 || r.top < body.top - 1 || r.bottom > body.bottom + 1))
        .map(({ t }) => t.slice(0, 30));
    });
    expect(out, `${form} writes its texts inside its body`).toEqual([]);
  }
}

for (const [which, forms] of [['the cross-cutting forms', transverse], ['the five forms after them', five]] as [string, Forms][]) {
  test(`${which} are drawn inside their cell in the single column under 900 px`, async ({ page }) => {
    await pose(page, forms);
    await page.setViewportSize({ width: 412, height: 900 });
    await page.goto(path);
    await expect(page.getByTestId('dashboard-cell')).toHaveCount(forms.length);
    await drawnInside(page, 'dashboard-cell', forms);
    const over = await page.getByTestId('dashboard-grid').evaluate((e) => ({ s: e.scrollWidth, c: e.clientWidth }));
    expect(over.s).toBeLessThanOrEqual(over.c);
  });

  test(`${which} are drawn inside their cell on the wall at 1920 x 1080`, async ({ page }) => {
    await pose(page, forms);
    await page.setViewportSize({ width: 1920, height: 1080 });
    await page.goto(path);
    await expect(page.getByTestId('dashboard-grid')).toBeVisible();
    await page.getByTestId('dashboard-wall').click();
    await expect(page.getByTestId('dashboard-wall-cell')).toHaveCount(forms.length);
    await drawnInside(page, 'dashboard-wall-cell', forms);
  });
}
