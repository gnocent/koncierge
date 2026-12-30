import { expect, test, type Page } from '@playwright/test';
import { login } from './helpers';
import { writesCase, type Case } from './writes-cases';

// The axis Write of Racks et brokers: four columns per broker on one scale, the wires to the broker that is waited for, hatching for what is not
// measured. The route `writes` is replaced by the answers of `writes-cases.ts`; the cluster is `agents`, which reads the agents.
const CLUSTER = 'agents';
const SIZES = [{ width: 1280, height: 800 }, { width: 1440, height: 900 }, { width: 1920, height: 1080 }];

async function open(page: Page, kind: Case) {
  await page.route(`**/api/v1/clusters/${CLUSTER}/writes*`, (route) => route.fulfill({ json: writesCase(kind) }));
  await page.goto(`/c/${CLUSTER}?by=write`);
  await expect(page.getByTestId('board-plan')).toBeVisible();
  await expect(page.getByTestId('board-broker-1')).toBeVisible();
}

/** No text of the plan leaves its tile or the plan, and two texts of one tile do not overlap. */
async function expectClean(page: Page) {
  const bad = await page.evaluate(() => {
    const out: string[] = [];
    const plan = document.querySelector('[data-testid="board-plan"]')!.getBoundingClientRect();
    for (const g of document.querySelectorAll('[data-testid^="board-broker-"]')) {
      const tile = g.querySelector('rect.frame')?.getBoundingClientRect();
      const texts = [...g.querySelectorAll('text')].filter((t) => t.textContent?.trim() && t.getBoundingClientRect().width > 0);
      for (const t of texts) {
        const r = t.getBoundingClientRect();
        if (tile && (r.right > tile.right + 1 || r.left < tile.left - 1)) out.push(`out of its tile: ${t.textContent}`);
        if (r.right > plan.right + 1 || r.left < plan.left - 1) out.push(`out of the plan: ${t.textContent}`);
      }
      for (let i = 0; i < texts.length; i++) for (let j = i + 1; j < texts.length; j++) {
        const a = texts[i].getBoundingClientRect(), c = texts[j].getBoundingClientRect();
        if (a.left < c.right - 1 && c.left < a.right - 1 && a.top < c.bottom - 1 && c.top < a.bottom - 1) out.push(`overlap: ${texts[i].textContent} / ${texts[j].textContent}`);
      }
    }
    return out;
  });
  expect(bad).toEqual([]);
}

/** The series of the steps over the window: every broker takes 0.1 ms a step; from the middle of the window, all of them spend 30 ms at the copies when `all`. Broker 3 has holes. */
async function stepSeries(page: Page, slowFrom: 'none' | 'all') {
  await page.route(`**/api/v1/clusters/${CLUSTER}/grid*`, async (route) => {
    const url = new URL(route.request().url());
    if (url.searchParams.get('kind') !== 'broker_metric') return route.fallback();
    const cols = Number(url.searchParams.get('cols') ?? 24), from = Number(url.searchParams.get('from') ?? 0) / 1000, to = Number(url.searchParams.get('to') ?? 0) / 1000;
    const rows = url.searchParams.getAll('key').map((key) => {
      const [id, name] = key.split('|');
      const hole = id === '3' && cols > 4;
      const cells = Array.from({ length: cols }, (_, i) => (hole && i % 7 === 3 ? null : name === 'produce_remote_ms' && slowFrom === 'all' && i >= cols / 2 ? 30 : name.startsWith('produce_') && name !== 'produce_requests' ? 0.1 : name === 'produce_requests' ? 40 : 1));
      return { key, cells, now: null };
    });
    await route.fulfill({ json: { kind: 'broker_metric', from, step: (to - from) / cols, cols, speed: false, rows } });
  });
}

async function openTime(page: Page, kind: Case, series: 'none' | 'all') {
  await stepSeries(page, series);
  await page.route(`**/api/v1/clusters/${CLUSTER}/writes*`, (route) => route.fulfill({ json: writesCase(kind) }));
  await page.goto(`/c/${CLUSTER}?by=write&as=time`);
  await expect(page.getByTestId('board-time')).toBeVisible();
  await expect(page.getByTestId('board-time-row-1')).toBeVisible();
}

/** No text of the drawing leaves it, no label of hour overlaps another, and the page does not scroll sideways. */
async function expectTimeClean(page: Page) {
  const bad = await page.evaluate(() => {
    const svg = document.querySelector('[data-testid="board-time"]')!.getBoundingClientRect();
    const all = [...document.querySelectorAll('[data-testid="board-time"] text')].filter((t) => t.textContent?.trim());
    const out = all.filter((t) => t.getBoundingClientRect().right > svg.right + 1 || t.getBoundingClientRect().left < svg.left - 1).map((t) => `out: ${t.textContent}`);
    const hours = all.filter((t) => !t.closest('[data-testid^="board-time-row-"]') && !t.closest('g[transform]') && !t.hasAttribute('data-testid') || t.getAttribute('data-testid') === 'board-time-since-hour');
    for (let i = 0; i < hours.length; i++) for (let j = i + 1; j < hours.length; j++) {
      const a = hours[i].getBoundingClientRect(), c = hours[j].getBoundingClientRect();
      if (a.left < c.right && c.left < a.right && a.top < c.bottom && c.top < a.bottom) out.push(`overlap: ${hours[i].textContent} / ${hours[j].textContent}`);
    }
    if (document.documentElement.scrollWidth > innerWidth) out.push('page scrolls sideways');
    return out;
  });
  expect(bad).toEqual([]);
}

for (const size of SIZES) {
  test.describe(`${size.width} px`, () => {
    test.use({ viewport: size });
    const errors: string[] = [];
    test.beforeEach(async ({ page }) => {
      errors.length = 0;
      page.on('console', (m) => m.type() === 'error' && errors.push(m.text()));
      page.on('pageerror', (e) => errors.push(String(e)));
      await login(page);
    });
    test.afterEach(() => expect(errors).toEqual([]));

    test('slow: the longest step in amber, the broker waited for washed, the wires named', async ({ page }) => {
      await open(page, 'slow');
      await expect(page.getByTestId('board-write-col-5-leader')).toHaveAttribute('data-look', 'fault');
      await expect(page.getByTestId('board-write-col-1-copies')).toHaveAttribute('data-look', 'fault');
      await expect(page.getByTestId('board-write-col-1-queue')).toHaveAttribute('data-look', 'step');
      await expect(page.getByTestId('board-write-awaited-5')).toBeVisible();
      await expect(page.getByTestId('board-write-awaited-1')).toHaveCount(0);
      // Broker 2 waits without being slow: its wire exists, its columns are not amber.
      await expect(page.getByTestId('board-write-wire-2-5').first()).toBeAttached();
      await expect(page.getByTestId('board-write-col-2-copies')).toHaveAttribute('data-look', 'step');
      await expect(page.getByTestId('board-write-wire-5-5')).toHaveCount(0);
      expect(await page.locator('[data-testid^="board-write-wire-"]').evaluateAll((e) => new Set(e.map((x) => x.getAttribute('data-testid'))).size)).toBe(8);
      await expect(page.getByTestId('board-rack-par1-a').or(page.getByTestId('board-rack-dc-a')).first()).toContainText(/ms par écriture/);
      await expect(page.getByTestId('board-plan')).toContainText('plein');
      await expect(page.getByTestId('board-plan')).toContainText('attend');
      await expectClean(page);
    });

    test('calm: columns, no wire, no amber', async ({ page }) => {
      await open(page, 'calm');
      await expect(page.getByTestId('board-write-col-1-copies')).toHaveAttribute('data-look', 'step');
      await expect(page.locator('[data-testid^="board-write-wire-"]')).toHaveCount(0);
      await expect(page.locator('[data-look="fault"]')).toHaveCount(0);
      await expect(page.locator('[data-testid^="board-write-awaited-"]')).toHaveCount(0);
      await expectClean(page);
    });

    test('silent: hatched columns and a dash for the broker that is mute', async ({ page }) => {
      await open(page, 'silent');
      await expect(page.getByTestId('board-write-col-3-copies')).toHaveAttribute('data-look', 'hatched');
      await expect(page.getByTestId('board-write-total-3')).toHaveText('–');
      await expect(page.getByTestId('board-write-col-1-copies')).toHaveAttribute('data-look', 'step');
      await expectClean(page);
    });

    test('unnamed: slow copies without a name draw no wire', async ({ page }) => {
      await open(page, 'unnamed');
      await expect(page.getByTestId('board-write-col-1-copies')).toHaveAttribute('data-look', 'fault');
      await expect(page.locator('[data-testid^="board-write-wire-"]')).toHaveCount(0);
      await expectClean(page);
    });

    test('none: nothing is measured, everything hatched', async ({ page }) => {
      await open(page, 'none');
      await expect(page.getByTestId('board-write-col-1-copies')).toHaveAttribute('data-look', 'hatched');
      await expect(page.locator('[data-look="fault"]')).toHaveCount(0);
      await expectClean(page);
    });

    test('time, slow: durations above the line, the amber step from since, the line dated, the scale said', async ({ page }) => {
      await openTime(page, 'slow', 'all');
      await expect(page.getByTestId('board-time-stack-1')).toHaveAttribute('data-amber', '1');
      await expect(page.getByTestId('board-time-stack-12')).toHaveAttribute('data-amber', '0');
      // The areas are filled by gradients that exist in the page.
      const fills = await page.getByTestId('board-time-stack-1').locator('path[fill^="url(#"]').evaluateAll((l) => l.map((p) => p.getAttribute('fill')!.slice(5, -1)));
      expect(fills).toContain('wt-warn');
      for (const id of new Set(fills)) await expect(page.locator(`#${id}`)).toHaveCount(1);
      await expect(page.getByTestId('board-time-since').first()).toBeAttached();
      await expect(page.getByTestId('board-time-since-hour').first()).toHaveText(/^\d{2}:\d{2}$/);
      await expect(page.getByTestId('board-time-scale')).toContainText(/60|120/);
      await expect(page.getByTestId('board-time-row-1')).toContainText('attend broker 5');
      await page.getByTestId('board-time-row-1').hover();
      await expect(page.getByTestId('readout')).toContainText('Étape la plus longue');
      await expectTimeClean(page);
    });

    test('time, calm: no amber, no dated line', async ({ page }) => {
      await openTime(page, 'calm', 'none');
      await expect(page.getByTestId('board-time-stack-1')).toHaveAttribute('data-amber', '0');
      await expect(page.getByTestId('board-time-since')).toHaveCount(0);
      await expect(page.getByTestId('board-time-row-1')).toContainText('comme d’habitude');
      await expectTimeClean(page);
    });

    test('time, silent: the mute broker and the empty one say so', async ({ page }) => {
      await openTime(page, 'silent', 'none');
      await expect(page.getByTestId('board-time-row-3')).toContainText('muet');
      await expect(page.getByTestId('board-time-row-7')).toContainText('vide');
      await expectTimeClean(page);
    });
  });
}

// The route `writes` that fails or is held: said on the axis Write, never in the way of the curves of the others.
test.describe('the durations that cannot be read', () => {
  test.use({ viewport: { width: 1440, height: 900 } });
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a failure after a first answer says the figures are old, with their hour', async ({ page }) => {
    let fail = false;
    await page.route(`**/api/v1/clusters/${CLUSTER}/writes*`, (route) => (fail ? route.fulfill({ status: 500, json: { error: 'x' } }) : route.fulfill({ json: writesCase('slow') })));
    await page.goto(`/c/${CLUSTER}?by=write`);
    await expect(page.getByTestId('summary-band')).toContainText('fait attendre');
    await expect(page.getByTestId('summary-band')).not.toContainText('chiffres de');
    fail = true;
    await page.getByTestId('board-axis-flow').click();
    await page.getByTestId('board-axis-write').click();
    await expect(page.getByTestId('summary-band')).toContainText(/chiffres de \d\d:\d\d/);
    await expect(page.getByTestId('summary-band')).toContainText('fait attendre');
  });

  test('a failure from the start says that the durations could not be read', async ({ page }) => {
    await page.route(`**/api/v1/clusters/${CLUSTER}/writes*`, (route) => route.fulfill({ status: 500, json: { error: 'x' } }));
    await page.goto(`/c/${CLUSTER}?by=write`);
    await expect(page.getByTestId('summary-band')).toContainText('La durée des écritures n’a pas pu être lue');
    await expect(page.getByTestId('summary-band')).toContainText('nouvel essai dans quelques secondes');
  });

  test('a held answer does not delay the curves of another axis', async ({ page }) => {
    let release!: () => void;
    const held = new Promise<void>((ok) => (release = ok));
    await page.route(`**/api/v1/clusters/${CLUSTER}/writes*`, async (route) => {
      await held;
      await route.fulfill({ json: writesCase('slow') }).catch(() => undefined);
    });
    await stepSeries(page, 'none');
    await page.goto(`/c/${CLUSTER}?by=flow&as=time`);
    await expect(page.getByTestId('board-time')).toBeVisible();
    await expect(page.getByTestId('board-time-row-1')).toBeVisible();
    release();
  });
});

test('a reader alone has no button to prepare the move, the text stays', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await login(page, 'lecteur');
  await page.route(`**/api/v1/clusters/${CLUSTER}/writes*`, (route) => route.fulfill({ json: writesCase('slow') }));
  await page.goto(`/c/${CLUSTER}?by=write`);
  const rack = (await page.locator('[data-testid^="board-rack-"]').first().getAttribute('data-testid'))!.slice('board-rack-'.length);
  await page.goto(`/c/${CLUSTER}/rack/${rack}?by=write`);
  await expect(page.getByTestId('write-advice').first()).toBeVisible();
  await expect(page.getByTestId('write-move')).toHaveCount(0);
});

test('the link of a broker to its Health keeps the choice Write only on the axis Write', async ({ page }) => {
  await login(page);
  await open(page, 'slow');
  await page.getByTestId('board-broker-1').click();
  await expect(page.getByTestId('board-open-health')).toHaveAttribute('href', /by=write/);
  await page.getByTestId('board-axis-flow').click();
  await expect(page.getByTestId('board-open-health')).not.toHaveAttribute('href', /by=write/);
});
