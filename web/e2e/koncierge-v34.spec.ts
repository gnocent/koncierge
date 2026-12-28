import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The screens of Koncierge in v34 (lot H2: Santé, Droits).

test.beforeEach(async ({ page }, info) => {
  test.setTimeout(150_000);
  // The page of the rights, and the bar of actions (the diagnostic button) of Santé, are for a super administrator.
  await login(page, /Droits|diagnostic button/.test(info.title) ? 'supa' : 'admin');
});

test('the header pill of Santé says the level of the verdict of the body', async ({ page }) => {
  await page.goto('/koncierge/health');
  const verdict = page.getByTestId('health-verdict');
  await expect(verdict).toBeVisible();
  const level = await verdict.getAttribute('data-level');
  const niveau = level === 'ok' || level === 'warn' || level === 'bad' ? level : 'mute';
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', niveau);
  await expect(page.getByTestId('state-pill')).toContainText((await verdict.locator('b').first().innerText()).trim());
});

test('the cell chosen is written in the address, cluster then source; Back leaves it, a copied address brings it back', async ({ page }) => {
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-cell-mute-metadata')).toBeVisible();
  await page.getByTestId('health-cell-mute-metadata').click();
  await expect(page.getByTestId('health-detail')).toBeVisible();
  await expect(page).toHaveURL(/\/koncierge\/health\?cluster=mute&source=metadata$/);
  const copied = page.url();
  await page.goBack();
  // Back leaves the cell: the address names none, the screen still reads a source of its choice.
  await expect(page).toHaveURL(/\/koncierge\/health$/);
  await page.goto(copied);
  await expect(page.getByTestId('health-detail')).toBeVisible();
});

test('the detail of a source stands in the right column; a second click on the cell takes it out of the address, the column stays open', async ({ page }) => {
  await page.goto('/koncierge/health?cluster=mute&source=metadata');
  const detail = page.getByTestId('health-detail');
  await expect(detail).toBeVisible();
  await page.getByTestId('health-cell-mute-metadata').click();
  await expect(page).toHaveURL(/\/koncierge\/health$/);
  await expect(detail).toBeVisible();
});

test('the first row of Santé holds the dials of the resources and the two counts', async ({ page }) => {
  await page.goto('/koncierge/health');
  const band = page.getByTestId('health-resources');
  await expect(band).toBeVisible();
  await expect(band).toContainText('de mémoire');
  await expect(page.getByTestId('health-volume')).toBeVisible();
  await expect(page.getByTestId('health-ind-clusters')).toBeVisible();
  await expect(page.getByTestId('health-ind-errors')).toBeVisible();
  // What Koncierge itself takes, which the dials used to carry under them, is written beside its volume.
  await expect(page.getByTestId('health-drawing')).toContainText(/dont .+de Koncierge/);
  // The failures stand at the foot of the volume, the sources in the drawing: both are on the screen, no count has to lead there.
  await expect(page.getByTestId('health-errors')).toBeInViewport();
  await expect(page.getByTestId('health-grid-block')).toBeInViewport();
});

// The awkward states of Santé: no cluster, a server that says nothing, many clusters and a very long name.
type Health = { clusters: { id: string; name: string }[] } & Record<string, unknown>;
async function reshapeHealth(page: import('@playwright/test').Page, fn: (h: Health) => void) {
  await page.route(/\/api\/v1\/koncierge\/health$/, async (route) => {
    const res = await route.fetch();
    const body = (await res.json()) as Health;
    fn(body);
    await route.fulfill({ response: res, json: body });
  });
}
const noSideScroll = (page: import('@playwright/test').Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);

test('Santé with no cluster says so, keeps the first row and offers no detail to close', async ({ page }) => {
  await reshapeHealth(page, (h) => (h.clusters = []));
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-grid-block')).toContainText('Aucun cluster');
  await expect(page.getByTestId('health-ind-clusters')).toBeVisible();
  await expect(page.getByTestId('health-detail')).toHaveCount(0);
  expect(await noSideScroll(page)).toBe(true);
});

test('Santé when the server goes mute keeps the last reading, said as the last, with its grid', async ({ page }) => {
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-cell-mute-metadata')).toBeVisible();
  await page.route(/\/api\/v1\/koncierge\/health$/, (route) => route.abort());
  await expect(page.getByTestId('health-old')).toBeVisible({ timeout: 40_000 });
  await expect(page.getByTestId('health-cell-mute-metadata')).toBeVisible();
  await expect(page.getByTestId('health-verdict')).toBeVisible();
});

test('Santé with more than sixteen clusters and a very long name keeps the page whole and the name in its bubble', async ({ page }) => {
  const long = 'Cluster de production du site principal, région nord, répliqué sur trois datacenters pour la reprise';
  await reshapeHealth(page, (h) => {
    const first = h.clusters[0] as Record<string, unknown> & { id: string; name: string };
    const copies = Array.from({ length: 18 }, (_, i) => ({ ...first, id: `x${i}`, name: i === 0 ? long : `Extra ${i}` }));
    h.clusters = [...h.clusters, ...copies];
  });
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-filter')).toBeVisible();
  await expect(page.getByTestId(/^health-row-x0$|^health-card-x0$/)).toBeVisible();
  expect(await noSideScroll(page)).toBe(true);
  await expect(page.getByTestId('health-ind-clusters')).toBeVisible();
});

// Droits: the first row of five counts, then the awkward states.
type RightsBody = { clusters: Record<string, unknown>[] };
async function reshapeRights(page: import('@playwright/test').Page, fn: (r: RightsBody) => void) {
  await page.route(/\/api\/v1\/koncierge\/rights$/, async (route) => {
    const res = await route.fetch();
    const body = (await res.json()) as RightsBody;
    fn(body);
    await route.fulfill({ response: res, json: body });
  });
}

test('the counts of Droits are the first row, those of a state each a link to the first function of its state', async ({ page }) => {
  await reshapeRights(page, (r) => {
    for (const c of r.clusters) Object.assign(c, { counts: { complete: 3, degraded: 2, closed: 1, unknown: 4, shut: 5 } });
  });
  await page.goto('/koncierge/rights');
  const row = page.getByTestId('rights-counts');
  await expect(row).toBeVisible();
  // The closed functions are the verdict; the others are figures of the same row.
  await expect(page.getByTestId('rights-counts-verdict')).toContainText(/1 .*ferm/);
  for (const [k, n] of [['complete', '3'], ['degraded', '2'], ['shut', '5'], ['unknown', '4']] as const) await expect(row.getByTestId(`rights-count-${k}`)).toContainText(n);
  const complete = row.getByTestId('rights-count-complete');
  const target = new URL((await complete.getAttribute('href')) ?? '', 'http://x').searchParams.get('lu');
  expect(target).toBeTruthy();
  await complete.click();
  await expect(page).toHaveURL(new RegExp(`\\/koncierge\\/rights\\?.*lu=${target}`));
  await expect(page.getByTestId(`rights-fn-${target}`)).toBeInViewport();
});

test('Droits with no cluster says so and shows no count', async ({ page }) => {
  await reshapeRights(page, (r) => (r.clusters = []));
  await page.goto('/koncierge/rights');
  await expect(page.getByTestId('rights-page')).toContainText('Aucun cluster');
  await expect(page.locator('[data-testid^="rights-count-"]')).toHaveCount(0);
});

test('Droits says a reading that is impossible, a failed reading and a recheck that must wait', async ({ page }) => {
  // The order of the drawing is not that of the answer: the ids are those of the clusters rewritten.
  let ids: string[] = [];
  await reshapeRights(page, (r) => {
    const [a, b, c] = r.clusters;
    ids = r.clusters.slice(0, 3).map((x) => String(x.id));
    Object.assign(a, { readable: false });
    Object.assign(b, { readable: true, err: 'boom', err_kind: 'timeout' });
    Object.assign(c ?? b, { readable: true, err: undefined, refresh_at: Date.now() + 3_600_000 });
  });
  await page.goto('/koncierge/rights');
  await expect(page.locator('[data-testid^="rights-cluster-"]').first()).toBeVisible();
  expect(ids.length).toBeGreaterThanOrEqual(2);
  // The column reads the cluster itself (a second click on the cluster read, or its address).
  const read = (id: string) => page.goto(`/koncierge/rights?cluster=${id}&lu=cluster`);
  await read(ids[0]);
  await expect(page.getByTestId('rights-cannot')).toBeVisible();
  await read(ids[1]);
  await expect(page.getByTestId('rights-error')).toBeVisible();
  if (ids.length > 2) {
    await read(ids[2]);
    await expect(page.getByTestId('rights-recheck')).toBeDisabled();
  }
});

test('Droits with more than eight clusters shows a filter that fills its block and stays inside the page', async ({ page }) => {
  await reshapeRights(page, (r) => {
    const first = r.clusters[0] as Record<string, unknown> & { id: string };
    r.clusters = [...r.clusters, ...Array.from({ length: 10 }, (_, i) => ({ ...first, id: `x${i}`, name: `Extra ${i}` }))];
  });
  await page.goto('/koncierge/rights');
  const filter = page.getByTestId('rights-filter');
  await expect(filter).toBeVisible();
  const box = (await filter.boundingBox())!;
  const parent = (await filter.locator('xpath=..').boundingBox())!;
  expect(box.width).toBeGreaterThan(100);
  expect(box.width).toBeLessThanOrEqual(parent.width + 1);
  expect(await noSideScroll(page)).toBe(true);
});

// H2.18: the criteria of Santé and Droits at 1440 x 900.
test.describe('1440 x 900', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
  });

  for (const [name, path, grid] of [
    ['Santé', '/koncierge/health', 'health-grid-block'],
    ['Droits', '/koncierge/rights', 'rights-counts'],
  ] as const) {
    test(`${name}: the first row and the grid begin on the first screen, the diagnostic button is in the bar of actions, 35 commands at most`, async ({ page }) => {
      test.setTimeout(120_000);
      await page.goto(path);
      await expect(page.getByTestId(grid)).toBeVisible();
      const top = (await page.getByTestId(grid).boundingBox())!.y;
      expect(top, `top of ${grid}`).toBeLessThan(900);
      const diag = page.getByTestId('diagnostic-open');
      await expect(diag).toBeVisible();
      expect((await diag.boundingBox())!.y, 'diagnostic-open above the work zone').toBeLessThan(top);
      // The commands of the work zone, not the objects of the drawing (the blocks of the clusters, the grid): rule 13 of the ergonomics plan.
      const all = await page.getByTestId('screen').locator('button:visible, a:visible, input:visible, select:visible').evaluateAll((els) => {
        const drawn = (e: Element) => !!e.closest('[data-testid="health-grid-block"]') || /^rights-cluster-/.test(e.getAttribute('data-testid') ?? '');
        const kept = els.filter((e) => !drawn(e));
        const by: Record<string, number> = {};
        for (const e of kept) {
          const k = e.closest('[data-testid]')?.getAttribute('data-testid') ?? '?';
          by[k] = (by[k] ?? 0) + 1;
        }
        return { n: kept.length, by };
      });
      const n = all.n;
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, `visible commands ${JSON.stringify(all.by)}`).toBeLessThanOrEqual(35);
    });
  }
});

test('with the detail open at 1280 the grid block holds in its column, no horizontal scroll (diagnostic button account)', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/koncierge/health?cluster=demo&source=metadata');
  await expect(page.getByTestId('health-detail')).toBeVisible();
  const block = page.getByTestId('health-grid-block');
  await expect(block).toBeVisible();
  const m = await block.evaluate((e) => ({ sw: e.scrollWidth, cw: e.clientWidth }));
  expect(m.sw, `grid block scrollWidth ${m.sw} / clientWidth ${m.cw}`).toBeLessThanOrEqual(m.cw);
  const page_ = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, cw: document.documentElement.clientWidth }));
  expect(page_.sw, 'page has no horizontal scroll').toBeLessThanOrEqual(page_.cw);
});
