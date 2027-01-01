import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, headers, cells, openNarrow, sizesOf, sweep, rect, inside, noTextCut } from './dashboard-fit';

// The form `saturation` of the dashboard ("full in how long"): drawn without overflow at its three sizes for the brokers, the racks and the
// machines; what the screen says agrees with what the server answers for the block; a row leads to the page of its object; the selection `top` is refused.
// Nothing is assumed of the state of the bench: the spec reads the answer of the real route of the block and compares it with the screen.
const path = '/c/demo/dashboard';
const objects = ['broker', 'rack', 'host'] as const;
const page_of: Record<(typeof objects)[number], RegExp> = { broker: /^\/c\/demo\/b\/.+/, rack: /^\/c\/demo\/rack\/.+/, host: /^\/c\/demo\/m\/.+/ };
const block = (object: string) => ({ form: 'saturation', object, selection: { mode: 'all' }, clusters: ['demo'], window: 'now' });

type Served = { saturation?: { state: string; followed: number; calm: number; steady?: { name: string }[] }; objects?: { name: string }[] };
async function served(page: Page, id: string): Promise<Served> {
  return (await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json()) as Served;
}
/** The state the screen must show for an answer (the rule of the page: off, none, empty, else rows). */
function stateOf(d: Served, mini = false): string {
  const s = d.saturation;
  if (!s) return 'none';
  if (s.state === 'off') return 'off';
  if (s.followed <= 0) return 'none';
  if ((d.objects ?? []).length > 0) return 'ok';
  // Nothing fills: the smallest size keeps its sentence; else the calm ones the server names are drawn when they all fit, or the sentence stays (the screen decides by the room).
  return (s.steady ?? []).length > 0 && !mini ? 'ok-or-empty' : 'empty';
}
const sameState = (served: string, screen: string) => served === screen || (served === 'ok-or-empty' && (screen === 'ok' || screen === 'empty'));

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
      const screen = (await draw.getAttribute('data-state')) ?? '';
      const want = stateOf(d, s.w === 3 && s.h === 2);
      return sameState(want, screen) ? 'agree' : `${want}/${screen}`;
    }, { timeout: 60_000 })
    .toBe('agree');
  const listed = (d.objects ?? []).length + (d.saturation?.steady ?? []).length;
  const mini = s.w === 3 && s.h === 2;
  const state = stateOf(d, mini) === 'ok-or-empty' ? (await draw.getAttribute('data-state')) : stateOf(d, mini);
  console.log(`saturation ${size}: state=${d.saturation?.state} followed=${d.saturation?.followed} calm=${d.saturation?.calm} objects=${listed} screen=${state}`);
  const rows = cell.getByTestId('dashboard-saturation-row');
  if (state === 'ok') {
    const n = await rows.count();
    expect(n, `${size}: at least one row, at most the listed disks`).toBeGreaterThanOrEqual(1);
    expect(n).toBeLessThanOrEqual(listed);
    if (s.w === 3 && s.h === 2) expect(n, `${size}: the smallest size shows the nearest disk alone`).toBe(1);
    await expect(rows.first()).toHaveAttribute('data-object', (d.objects ?? [])[0]?.name ?? (d.saturation?.steady ?? [])[0].name);
    // The foot: in the smallest block, only when some rows are left out (the calm ones are not counted there); else it counts the calm ones that are not drawn:
    // when the server names none, or when some of the lines are left out.
    const foot = cell.getByTestId('dashboard-saturation-foot');
    if (mini) {
      if ((d.objects ?? []).length > 1) await expect(foot).toBeVisible();
      else await expect(foot).toHaveCount(0);
    } else if ((d.saturation?.calm ?? 0) > 0 && (n < listed || (d.saturation?.steady ?? []).length === 0)) await expect(foot).toBeVisible();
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
    if (!['ok', 'ok-or-empty'].includes(stateOf(d)) || (await draw.getAttribute('data-state')) !== 'ok') {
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

// Nothing for the retention to take: a block with room draws the calm groups the server names (one line each, "no loss expected", no sentence); the smallest keeps its sentence.
test('a retention block of groups with no lag draws its calm lines when there is room, and keeps its sentence at 3x2', async ({ page }) => {
  test.setTimeout(120_000);
  const [mini, def] = await sizesOf(page, 'saturation');
  const id = 'calm-lines';
  const items = ((await (await page.request.get('/api/v1/clusters/retard/groups?limit=100')).json()).items ?? []) as { name: string; lag?: number }[];
  const names = items.filter((g) => g.lag === 0).map((g) => g.name).slice(0, 3); // a group with no lag has nothing for the retention to take: calm with no history
  expect(names.length, 'the bench has groups with no lag').toBeGreaterThanOrEqual(2);
  const sel = { mode: 'names', names };
  const body = { form: 'saturation', object: 'group', selection: sel, clusters: ['retard'], window: 'now' };
  try {
    expect((await put(page, 'retard', id, { ...body, ...def })).ok()).toBe(true);
    await openNarrow(page, '/c/retard/dashboard');
    const cell = cells(page).first();
    const draw = cell.getByTestId('dashboard-saturation');
    await expect(draw).toBeVisible({ timeout: 60_000 });
    const d = await limitsOf(page, 'retard', id);
    expect((d.objects ?? []).length, 'the retention reaches none of them').toBe(0);
    expect(((d.saturation as { steady?: Listed[] }).steady ?? []).map((o) => o.name).sort()).toEqual([...names].sort());
    await expect(draw).toHaveAttribute('data-state', 'ok');
    const rows = cell.getByTestId('dashboard-saturation-row');
    await expect(rows).toHaveCount(names.length);
    for (let i = 0; i < names.length; i++) {
      await expect(rows.nth(i)).toHaveAttribute('data-kind', 'stable');
      await expect(rows.nth(i)).toContainText('aucune perte prévue');
    }
    await expect(cell.getByTestId('dashboard-saturation-foot')).toHaveCount(0);
    // the smallest block: as before, the sentence and no row
    expect((await put(page, 'retard', id, { ...body, ...mini })).ok()).toBe(true);
    await openNarrow(page, '/c/retard/dashboard');
    const small = cells(page).first();
    await expect(small.getByTestId('dashboard-saturation')).toHaveAttribute('data-state', 'empty', { timeout: 60_000 });
    await expect(small.getByTestId('dashboard-saturation-row')).toHaveCount(0);
  } finally {
    await clear(page, 'retard', id);
  }
});

// The other limits of the form: what the screen says agrees with the route of the block, on the clusters whose state the bench fixes.
type Listed = { name: string; of?: string; status?: string; share?: number | null };
type Limits = { saturation?: { state: string; limit: string; followed: number; steady?: Listed[] }; objects?: Listed[] };
async function limitsOf(page: Page, cluster: string, id: string): Promise<Limits> {
  return (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Limits;
}
async function clear(page: Page, cluster: string, id: string) {
  await page.request.delete(`${base(cluster)}/blocks/${id}`, { headers: await headers(page) });
}

test('a saturation block of the file descriptors of the brokers lists one row per object of the route, names its limit and speaks in %', async ({ page }) => {
  test.setTimeout(120_000);
  const [, , big] = await sizesOf(page, 'saturation');
  const id = 'fd-agents';
  try {
    expect((await put(page, 'agents', id, { form: 'saturation', object: 'broker', measure: 'broker_fd_used_ratio', selection: { mode: 'all' }, clusters: ['agents'], window: 'now', ...big })).ok()).toBe(true);
    await openNarrow(page, '/c/agents/dashboard');
    const cell = cells(page).first();
    const draw = cell.getByTestId('dashboard-saturation');
    await expect(draw).toBeVisible({ timeout: 60_000 });
    let d: Limits = {};
    await expect
      .poll(async () => {
        d = await limitsOf(page, 'agents', id);
        const n = await cell.getByTestId('dashboard-saturation-row').count();
        return `${(d.objects ?? []).length}/${n}`;
      }, { timeout: 60_000 })
      .toMatch(/^([1-9]\d*)\/\1$/);
    expect(d.saturation?.limit).toBe('fd');
    await expect(cell.getByTestId('dashboard-saturation-limit')).toHaveText('Descripteurs de fichiers');
    for (const o of d.objects ?? []) {
      const row = cell.locator(`[data-testid="dashboard-saturation-row"][data-object="${o.name}"]`);
      await expect(row).toHaveCount(1);
      if (o.share !== undefined && o.share !== null) expect((await row.getAttribute('aria-label')) ?? '', `broker ${o.name}: the level is in %`).toContain('%');
    }
  } finally {
    await clear(page, 'agents', id);
  }
});

test('a saturation block of the retention of groups shows the same rows as the route, each group to its topic', async ({ page }) => {
  test.setTimeout(120_000);
  const [, , big] = await sizesOf(page, 'saturation');
  const id = 'ret-retard';
  try {
    const groups = ((await (await page.request.get('/api/v1/clusters/retard/groups?limit=100')).json()).items as { name: string }[]).map((g) => g.name).slice(0, 12); // a names selection takes 12 names at most
    expect(groups.length).toBeGreaterThan(0);
    expect((await put(page, 'retard', id, { form: 'saturation', object: 'group', selection: { mode: 'names', names: groups }, clusters: ['retard'], window: 'now', ...big })).ok()).toBe(true);
    await openNarrow(page, '/c/retard/dashboard');
    const cell = cells(page).first();
    const draw = cell.getByTestId('dashboard-saturation');
    await expect(draw).toBeVisible({ timeout: 60_000 });
    let d: Limits = {};
    // The screen and the route agree on the state, whatever the bench holds of late groups.
    await expect
      .poll(async () => {
        d = await limitsOf(page, 'retard', id);
        const want = stateOf(d as Served);
        const screen = (await draw.getAttribute('data-state')) ?? '';
        return sameState(want, screen) ? 'agree' : `${want}/${screen}`;
      }, { timeout: 60_000 })
      .toBe('agree');
    expect(d.saturation?.limit).toBe('retention');
    const listed = d.objects ?? [];
    console.log(`retention retard: groups=${groups.length} rows of the route=${listed.length}`);
    const steady = (d.saturation?.steady ?? []).map((o) => ({ ...o, status: 'stable' }));
    if (listed.length === 0 && (await draw.getAttribute('data-state')) === 'empty') {
      await expect(cell.getByTestId('dashboard-saturation-empty')).toBeVisible();
      return;
    }
    expect(listed.length + steady.length, 'rows are drawn: the route names some').toBeGreaterThan(0);
    await expect(cell.getByTestId('dashboard-saturation-limit')).toHaveText('Rétention');
    const rows = cell.getByTestId('dashboard-saturation-row');
    expect(await rows.count()).toBeLessThanOrEqual(listed.length + steady.length);
    await expect(rows.first()).toHaveAttribute('data-object', (listed[0] ?? steady[0]).name);
    const kind = (st?: string) => (st === 'lost' ? 'lost' : st === 'stable' ? 'stable' : st === 'insufficient_history' || st === 'unread' ? 'short' : 'full');
    for (let i = 0; i < (await rows.count()); i++) {
      const row = rows.nth(i);
      const name = (await row.getAttribute('data-object')) as string;
      const o = [...listed, ...steady].find((x) => x.name === name);
      expect(o, `the row ${name} is an object of the route`).toBeTruthy();
      await expect(row).toHaveAttribute('data-kind', kind(o!.status));
      if (o!.of) expect((await row.getAttribute('aria-label')) ?? '').toContain(`→ ${o!.of}`);
    }
  } finally {
    await clear(page, 'retard', id);
  }
});
