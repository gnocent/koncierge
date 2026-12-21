import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The option `usual` of the form `line`: the block is written by the real route, on a topic of the simulator, and the screen says what the data
// read by `GET …/data` of the same block says. The bench may or may not have a week of history: nothing here supposes it, nor the hour.
const block = { form: 'line', object: 'topic', selection: { mode: 'top', n: 1, by: 'topic_rate' }, measure: 'topic_rate', window: '24h', usual: true, clusters: ['demo'] };
const path = '/c/demo/dashboard';

type Usual = { lo: (number | null)[]; hi: (number | null)[]; out: number[]; worst: { t: number; value: number; bound: number } | null };
type Data = { objects?: { points?: unknown[] }[]; usual?: Usual; usual_missing?: boolean };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** What the block serves once its curve has points. */
async function served(page: Page, id: string): Promise<Data> {
  let d: Data = {};
  await expect
    .poll(
      async () => {
        d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        return (d.objects ?? []).some((o) => (o.points?.length ?? 0) > 1);
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBe(true);
  return d;
}

/** The stretches of the band the data implies: runs of at least two consecutive points that have both bounds. */
function stretches(u: Usual): number {
  let n = 0;
  let run = 0;
  for (let i = 0; i < u.lo.length; i++) {
    if (u.lo[i] != null && u.hi[i] != null) run++;
    else {
      if (run > 1) n++;
      run = 0;
    }
  }
  return run > 1 ? n + 1 : n;
}

/** The legend kind the data implies. */
const kindOf = (d: Data): 'missing' | 'inside' | 'outside' => (d.usual_missing || !d.usual ? 'missing' : d.usual.worst ? 'outside' : 'inside');

/** The screen of one block says what its data says. */
async function agrees(cell: Locator, d: Data) {
  const note = cell.getByTestId('chart-usual-note');
  await expect(note).toBeVisible();
  await expect(note).toHaveAttribute('data-kind', kindOf(d));
  await expect(cell.getByTestId('chart-usual-band')).toHaveCount(d.usual && !d.usual_missing ? stretches(d.usual) : 0);
}

test('a curve with its usual range says what its data says, at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 'us', block)).ok()).toBe(true);
  const d = await served(page, 'us');
  console.log('usual:', d.usual_missing ? 'missing' : `lo/hi on ${d.usual?.lo.length} points, ${d.usual ? stretches(d.usual) : 0} stretch(es), worst ${JSON.stringify(d.usual?.worst)}`);
  await sweep(page, 'line', 'demo', 'us', block, path, {
    each: async (cell) => {
      await agrees(cell, await served(page, 'us'));
    },
  });
});

test('the bubble of the curve says a value, and the arrow leads to the page it points at', async ({ page }) => {
  const [, def] = await sizesOf(page, 'line');
  expect((await put(page, 'demo', 'us2', { ...block, ...def })).ok()).toBe(true);
  const d = await served(page, 'us2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await agrees(cell, d);
  const plot = cell.getByTestId('chart-plot');
  await expect(plot).toBeVisible();
  const pb = (await plot.boundingBox())!;
  await page.mouse.move(pb.x + pb.width / 2, pb.y + pb.height / 2);
  await page.mouse.move(pb.x + pb.width / 2 + 1, pb.y + pb.height / 2);
  const bubble = page.locator('#tip-bubble');
  await expect(bubble).toBeVisible();
  await expect(bubble).toContainText(/\d/);
  await cell.hover();
  const open = cell.getByTestId('dashboard-open');
  await expect(open).toHaveAttribute('href', /^\/c\/demo/);
  const href = (await open.getAttribute('href')) as string;
  await open.click();
  await expect.poll(() => new URL(page.url()).pathname).toBe(href);
});
