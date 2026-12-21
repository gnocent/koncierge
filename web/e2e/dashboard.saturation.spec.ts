import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep, rect, inside, noTextCut } from './dashboard-fit';

// The form `saturation` of the dashboard ("full in how long"): drawn without overflow at its three sizes for the brokers, the racks and the
// machines; what the screen says agrees with what the server answers for the block; a row leads to the page of its object; the selection `top` is refused.
// Nothing is assumed of the state of the bench: the spec reads the answer of the real route of the block and compares it with the screen.
const path = '/c/demo/dashboard';
const objects = ['broker', 'rack', 'host'] as const;
const page_of: Record<(typeof objects)[number], RegExp> = { broker: /^\/c\/demo\/b\/.+/, rack: /^\/c\/demo\/rack\/.+/, host: /^\/c\/demo\/m\/.+/ };
const block = (object: string) => ({ form: 'saturation', object, selection: { mode: 'all' }, clusters: ['demo'], window: 'now' });

type Served = { saturation?: { state: string; followed: number; calm: number }; objects?: { name: string }[] };
async function served(page: Page, id: string): Promise<Served> {
  return (await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json()) as Served;
}
/** The state the screen must show for an answer (the rule of the page: off, none, empty, else rows). */
function stateOf(d: Served): string {
  const s = d.saturation;
  if (!s) return 'none';
  if (s.state === 'off') return 'off';
  if (s.followed <= 0) return 'none';
  return (d.objects ?? []).length === 0 ? 'empty' : 'ok';
}

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** The checks of the host, which the bench follows no disk for (state `none`, no row, no drawing the shared guard could measure): no overflow, no text cut. */
async function fitsWithoutDrawing(cell: Locator, size: string) {
  const body = cell.getByTestId('dashboard-body');
  const over = await body.evaluate((e) => ({ h: e.scrollHeight - e.clientHeight, w: e.scrollWidth - e.clientWidth }));
  expect(over.h, `${size}: the body does not overflow in height`).toBeLessThanOrEqual(1);
  expect(over.w, `${size}: the body does not overflow in width`).toBeLessThanOrEqual(1);
  const cellBox = await rect(cell);
  expect(inside(await rect(cell.getByTestId('dashboard-saturation')), cellBox), `${size}: the drawing stays in the cell`).toBe(true);
  await noTextCut(cell, 'saturation', size);
  await cell.hover();
  const bar = cell.getByRole('toolbar');
  await expect(bar).toBeVisible();
  expect(inside(await rect(bar), cellBox), `${size}: the gestures bar stays in the cell`).toBe(true);
}

/** What the screen says at one size agrees with what the server answers for the block (rows, smallest size, foot, trajectories). */
async function agrees(page: Page, cell: Locator, id: string, object: string, s: { w: number; h: number }) {
  const draw = cell.getByTestId('dashboard-saturation');
  await expect(draw).toBeVisible({ timeout: 60_000 });
  const size = `${object} ${s.w}x${s.h}`;
  // The screen and the answer agree on the state; a tick of the collection between the two reads is absorbed by the poll.
  let d: Served = {};
  await expect
    .poll(async () => {
      d = await served(page, id);
      return `${stateOf(d)}/${await draw.getAttribute('data-state')}`;
    }, { timeout: 60_000 })
    .toMatch(/^(\w+)\/\1$/);
  const state = stateOf(d);
  const listed = (d.objects ?? []).length;
  console.log(`saturation ${size}: state=${d.saturation?.state} followed=${d.saturation?.followed} calm=${d.saturation?.calm} objects=${listed} screen=${state}`);
  const rows = cell.getByTestId('dashboard-saturation-row');
  if (state === 'ok') {
    const n = await rows.count();
    expect(n, `${size}: at least one row, at most the listed disks`).toBeGreaterThanOrEqual(1);
    expect(n).toBeLessThanOrEqual(listed);
    if (s.w === 3 && s.h === 2) expect(n, `${size}: the smallest size shows the nearest disk alone`).toBe(1);
    await expect(rows.first()).toHaveAttribute('data-object', d.objects![0].name);
    if ((d.saturation?.calm ?? 0) > 0) await expect(cell.getByTestId('dashboard-saturation-foot')).toBeVisible();
    // Trajectories sit beside the rows of the brokers at the biggest size only.
    if (object !== 'broker' || s.w < 12) await expect(cell.getByTestId('dashboard-saturation-trajectory')).toHaveCount(0);
  } else {
    await expect(rows).toHaveCount(0);
    await expect(cell.getByTestId(`dashboard-saturation-${state}`)).toBeVisible();
  }
}

for (const object of objects) {
  test(`a saturation block of ${object}s is drawn without overflow at its three sizes and agrees with the server`, async ({ page }) => {
    test.setTimeout(300_000);
    const id = `s-${object}`;
    const sizes = await sizesOf(page, 'saturation');
    if (object === 'host') {
      // The bench follows no disk of the machines (state `none`, no row): the shared sweep measures a drawing of rows, so this object keeps
      // the checks that need none (no overflow, nothing cut, the gestures in the cell).
      for (const s of sizes) {
        expect((await put(page, 'demo', id, { ...block(object), ...s })).ok()).toBe(true);
        await openNarrow(page, path);
        const cell = cells(page).first();
        await expect(cell).toHaveCount(1);
        await agrees(page, cell, id, object, s);
        await fitsWithoutDrawing(cell, `${object} ${s.w}x${s.h}`);
      }
      return;
    }
    // The bench has three racks: at 12x4 their three rows leave the body 74 % empty (fill measured 0.26 at 12x4, 0.54 at 6x3, 0.29 at 3x2),
    // a legitimately thin drawing, so the racks are dispensed from the 70 % threshold (`drawn: false`); the drawing is still checked in the cell here.
    await sweep(page, 'saturation', 'demo', id, block(object), path, {
      drawn: object !== 'rack',
      each: async (cell, i) => {
        await agrees(page, cell, id, object, sizes[i]);
        if (object === 'rack') expect(inside(await rect(cell.getByTestId('dashboard-saturation')), await rect(cell)), 'the drawing stays in the cell').toBe(true);
      },
    });
  });

  test(`a row of ${object}s leads to the page of its object`, async ({ page }) => {
    // The smallest size shows the first row alone; the default size is used so that the row has a surface to click.
    const [, def] = await sizesOf(page, 'saturation');
    expect((await put(page, 'demo', `l-${object}`, { ...block(object), ...def })).ok()).toBe(true);
    await openNarrow(page, path);
    const cell = cells(page).first();
    const draw = cell.getByTestId('dashboard-saturation');
    await expect(draw).toBeVisible({ timeout: 60_000 });
    const d = await served(page, `l-${object}`);
    const rows = cell.getByTestId('dashboard-saturation-row');
    if (stateOf(d) !== 'ok') {
      // The bench has no disk that fills for this object (or the projection is off): the empty or off state is what the screen must say.
      await expect(rows).toHaveCount(0);
      await expect(cell.getByTestId(`dashboard-saturation-${await draw.getAttribute('data-state')}`)).toBeVisible();
      return;
    }
    const row = rows.first();
    await expect(row).toHaveAttribute('href', page_of[object]);
    expect(((await row.getAttribute('aria-label')) ?? '').trim()).not.toBe('');
    const href = (await row.getAttribute('href')) as string;
    await row.click();
    await expect(page).toHaveURL(new RegExp(`${href.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`));
  });
}

// A 12x4 block of brokers at the widths of a narrow page (single column), of a wall and of a wide grid: no text of the drawing leaves the body of its block.
for (const vw of [420, 760, 1900]) {
  test(`a maxi block of brokers keeps every text of its drawing in its body at a viewport of ${vw} px`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: vw, height: 900 });
    const sizes = await sizesOf(page, 'saturation');
    expect((await put(page, 'demo', 'fit-w', { ...block('broker'), ...sizes[sizes.length - 1] })).ok()).toBe(true);
    await page.goto(path);
    const cell = cells(page).first();
    await expect(cell.getByTestId('dashboard-saturation')).toBeVisible({ timeout: 60_000 });
    const body = await rect(cell.getByTestId('dashboard-body'));
    const out = await cell.locator('svg text').evaluateAll(
      (ts, b) => ts.map((t) => t.getBoundingClientRect()).filter((r) => r.width > 0 && (r.left < b.x - 1 || r.top < b.y - 1 || r.right > b.x + b.width + 1 || r.bottom > b.y + b.height + 1)).length,
      body,
    );
    expect(out, `${vw}: texts outside the body (block ${Math.round(body.width)} px wide)`).toBe(0);
  });
}

test('a saturation block with a selection top is refused by the server', async ({ page }) => {
  const r = await put(page, 'demo', 'refused', { ...block('broker'), selection: { mode: 'top', n: 5, by: 'broker_disk' } });
  expect(r.status()).toBeGreaterThanOrEqual(400);
  expect(r.status()).toBeLessThan(500);
});
