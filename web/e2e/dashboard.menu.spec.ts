import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { apart, put, rect } from './dashboard-fit';

// The menu « Add a block » of the dashboard: the button of the bar opens the sheet; the writes of the sheet come in the next steps.
const BOARD = 'demo';

const headers = async (page: Page) => {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
};
const base = `/api/v1/clusters/${BOARD}/dashboard`;
type View = { blocks: { id: string; title?: string }[]; layout: { col: number; row: number; w?: number; h?: number }[] };
const viewOf = async (page: Page): Promise<View> => (await page.request.get(base)).json();
async function empty(page: Page) {
  for (const b of (await viewOf(page)).blocks ?? []) await page.request.delete(`${base}/blocks/${b.id}`, { headers: await headers(page) });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page);
  await page.setViewportSize({ width: 1280, height: 900 });
});
test.afterEach(async ({ page }) => {
  await empty(page);
});

test('the add button opens the sheet, Escape closes it and the focus comes back to the button', async ({ page }) => {
  await page.goto(`/c/${BOARD}/dashboard`);
  const add = page.getByTestId('dashboard-add-block');
  await expect(add).toBeVisible();
  await add.click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await expect(sheet).toHaveAttribute('role', 'dialog');
  await page.keyboard.press('Escape');
  await expect(sheet).toHaveCount(0);
  await expect(add).toBeFocused();
});

test('adding a line of brokers over 24 h by the menu: a greyed form says why, the mini-map shows the new block, the block shows what the data route says', async ({ page }) => {
  // One block already on the board, so that the mini-map has an other block beside the new one.
  const r = await page.request.put(`${base}/blocks/p0`, {
    data: { form: 'indicator', object: 'cluster', selection: { mode: 'names', names: [BOARD] }, measure: 'cluster_partitions', clusters: [BOARD], reduce: 'each', window: 'now' },
    headers: await headers(page),
  });
  expect(r.ok()).toBe(true);
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(page.getByTestId('dashboard-block')).toHaveCount(1);

  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await sheet.getByTestId('editor-object-pick-broker').click();
  await sheet.getByTestId('editor-selection-pick-top').click();
  await sheet.getByTestId('editor-measure-pick-broker_disk').click();
  await sheet.getByTestId('editor-window-pick-24h').click();
  await sheet.getByTestId('editor-form-line').click();

  // A form the choices do not admit is greyed and its reason is written under its name and tied to it.
  const greyed = sheet.getByTestId('editor-form').locator('[role=radio][aria-disabled=true]').first();
  await expect(greyed).toBeVisible();
  const why = await greyed.getAttribute('aria-describedby');
  expect(why).toBeTruthy();
  await expect(page.locator(`[id="${why}"]`)).not.toHaveText('');

  // The mini-map: the new block (current) beside the one already there.
  const map = sheet.getByTestId('editor-place-map');
  await expect(map.locator('rect[data-kind=current]')).toHaveCount(1);
  await expect(map.locator('rect[data-kind=other]')).toHaveCount(1);

  const save = sheet.getByTestId('editor-save');
  await expect(save).toBeEnabled();
  await save.click();
  await expect(sheet).toHaveCount(0);

  // The block is in the grid.
  await expect(page.getByTestId('dashboard-block')).toHaveCount(2);
  const view = await viewOf(page);
  const added = view.blocks.find((b) => b.id !== 'p0')!;
  expect(added).toBeTruthy();
  const cell = page.locator(`[data-block="${added.id}"]`);
  await expect(cell.getByTestId('chart-plot')).toBeVisible();

  // Its names and its unit are the ones of the route of the data and of the catalogue.
  const data = await (await page.request.get(`${base}/blocks/${added.id}/data`)).json();
  const cat = await (await page.request.get(`${base}/catalogue`)).json();
  expect(data.form).toBe('line');
  expect(data.unit).toBe(cat.measures.find((m: { name: string }) => m.name === 'broker_disk').unit);
  const names: string[] = data.objects.map((o: { name: string }) => o.name);
  expect(names.length).toBeGreaterThan(0);
  const label = (await cell.getByTestId('chart-plot').getAttribute('aria-label')) ?? '';
  for (const n of names) expect(label).toContain(n);
});

// ---- The awkward states of the sheet (A10b) ----
const LINE = { form: 'line', object: 'broker', selection: { mode: 'top', n: 1, by: 'broker_disk' }, measure: 'broker_disk', window: '24h' };
const INDICATOR = { form: 'indicator', object: 'cluster', selection: { mode: 'names', names: [BOARD] }, measure: 'cluster_partitions' };

/** A board of `n` blocks of one form, each at the size given (put one after the other, the server places them). */
async function fill(page: Page, n: number, block: Record<string, unknown>, tag: string) {
  for (let i = 0; i < n; i++) expect((await put(page, BOARD, `${tag}${i}`, block)).ok(), `block ${tag}${i} is written`).toBe(true);
}
/** The sheet opened and a line of brokers over 24 h chosen (the block of the first test). */
async function openLine(page: Page) {
  await page.goto(`/c/${BOARD}/dashboard`);
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await sheet.getByTestId('editor-object-pick-broker').click();
  await sheet.getByTestId('editor-selection-pick-top').click();
  await sheet.getByTestId('editor-measure-pick-broker_disk').click();
  await sheet.getByTestId('editor-window-pick-24h').click();
  await sheet.getByTestId('editor-form-line').click();
  return sheet;
}

test('a full board (12 blocks): the add button is greyed and says why', async ({ page }) => {
  await fill(page, 12, INDICATOR, 'f');
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(page.getByTestId('dashboard-block')).toHaveCount(12);
  const add = page.getByTestId('dashboard-add-block');
  await expect(add).toBeDisabled();
  const why = page.getByTestId('dashboard-add-why');
  await expect(why).toBeVisible();
  await expect(why).toContainText('12');
  expect(await add.getAttribute('aria-describedby')).toBe(await why.getAttribute('id'));
});

test('a board at 16 rows where the room is made by shortening: the shortened blocks are dotted on the mini-map and the line says it', async ({ page }) => {
  await fill(page, 4, { ...LINE, w: 12, h: 4 }, 'tall');
  const sheet = await openLine(page);
  const map = sheet.getByTestId('editor-place-map');
  await expect(map.locator('rect[data-kind=shortened]').first()).toBeVisible();
  await expect(map.locator('rect[data-kind=current]')).toHaveCount(1);
  await expect(sheet.getByTestId('editor-place')).toHaveText(/perd(ent)? une ligne|loses? a row|lose a row/);
  await expect(sheet.getByTestId('editor-save')).toBeEnabled();
});

test('a board at 16 rows where no block can be shortened: the send button is greyed and the reason is written', async ({ page }) => {
  await fill(page, 8, { ...LINE, w: 12, h: 2 }, 'flat');
  const sheet = await openLine(page);
  await expect(sheet.getByTestId('editor-place')).toHaveText(/16/);
  await expect(sheet.getByTestId('editor-save')).toBeDisabled();
  await expect(sheet.getByTestId('editor-place-map').locator('rect[data-kind=shortened]')).toHaveCount(0);
});

test('an empty selection (prefix zzz*): the count says none and the send button is greyed', async ({ page }) => {
  await page.goto(`/c/${BOARD}/dashboard`);
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await sheet.getByTestId('editor-object-pick-topic').click();
  await sheet.getByTestId('editor-selection-pick-pattern').click();
  await sheet.getByTestId('editor-selection-pattern').fill('zzz*');
  await expect(sheet.getByTestId('editor-selection-count')).toHaveText(/aucun|no match/i);
  await expect(sheet.getByTestId('editor-empty')).toBeVisible();
  await expect(sheet.getByTestId('editor-save')).toBeDisabled();
});

test('the server refuses at the send (the board filled after the preview): the message is shown and the choices are kept', async ({ page }) => {
  const sheet = await openLine(page);
  const save = sheet.getByTestId('editor-save');
  await expect(save).toBeEnabled();
  await expect(sheet.getByTestId('editor-place-map').locator('rect[data-kind=current]')).toHaveCount(1);
  await fill(page, 12, INDICATOR, 'late');
  await save.click();
  await expect(sheet.getByTestId('editor-error')).toBeVisible();
  await expect(sheet).toBeVisible();
  await expect(sheet.getByTestId('editor-window-pick-24h')).toHaveAttribute('aria-pressed', 'true');
  await expect(sheet.getByTestId('editor-selection-pick-top')).toHaveAttribute('aria-pressed', 'true');
  await expect(sheet.getByTestId('editor-form-line')).toBeVisible();
  expect((await viewOf(page)).blocks.length).toBe(12);
});

// ---- The edges of the sheet (A11) ----
test('Tab and Shift+Tab cycle inside the sheet: the focus never leaves the dialog', async ({ page }) => {
  const sheet = await openLine(page);
  const inside = () => page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]'));
  for (let i = 0; i < 80; i++) {
    await page.keyboard.press('Tab');
    expect(await inside(), `Tab ${i}`).toBe(true);
  }
  for (let i = 0; i < 80; i++) {
    await page.keyboard.press('Shift+Tab');
    expect(await inside(), `Shift+Tab ${i}`).toBe(true);
  }
  await expect(sheet).toBeVisible();
});

test('Escape in a text field belongs to the field: the sheet stays open and the focus stays in it; Escape outside a field closes the sheet and the focus comes back to the button', async ({ page }) => {
  const sheet = await openLine(page);
  const title = sheet.getByTestId('editor-title');
  await title.focus();
  await page.keyboard.press('Escape');
  await expect(sheet).toBeVisible();
  await expect(title).toBeFocused();
  await page.keyboard.press('Escape'); // a second one does not close either: the field keeps every Escape
  await expect(sheet).toBeVisible();
  await expect(title).toBeFocused();
  await sheet.getByTestId('editor-cancel').focus(); // out of the field
  await page.keyboard.press('Escape');
  await expect(sheet).toHaveCount(0);
  await expect(page.getByTestId('dashboard-add-block')).toBeFocused();
  // The pattern field of the selection behaves the same.
  await page.getByTestId('dashboard-add-block').click();
  await sheet.getByTestId('editor-selection-pick-pattern').click();
  const pattern = sheet.getByTestId('editor-selection-pattern');
  await pattern.focus();
  await page.keyboard.press('Escape');
  await expect(sheet).toBeVisible();
  await expect(pattern).toBeFocused();
});

test('the global board: the sheet asks on which cluster', async ({ page }) => {
  await page.goto('/dashboard');
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  const cluster = sheet.getByTestId('editor-cluster');
  await expect(cluster).toBeVisible();
  const demo = cluster.getByTestId(`editor-cluster-pick-${BOARD}`);
  await expect(demo).toBeVisible();
  await demo.click();
  await expect(demo).toHaveAttribute('aria-pressed', 'true');
  expect(await cluster.getByRole('button').count()).toBeGreaterThanOrEqual(1);
});

test('the global board: the form cluster state is offered and its cluster choice admits several', async ({ page }) => {
  const globalBase = '/api/v1/dashboard';
  const clear = async () => {
    for (const b of (await (await page.request.get(globalBase)).json()).blocks ?? []) await page.request.delete(`${globalBase}/blocks/${b.id}`, { headers: await headers(page) });
  };
  await clear();
  try {
    await page.goto('/dashboard');
    await page.getByTestId('dashboard-add-block').click();
    const sheet = page.getByTestId('block-editor');
    await expect(sheet).toBeVisible();
    await sheet.getByTestId('editor-object-pick-cluster').click();
    const form = sheet.getByTestId('editor-form-cluster_state');
    await expect(form).not.toHaveAttribute('aria-disabled', 'true');
    await form.click();
    await expect(form).toHaveAttribute('aria-checked', 'true');
    // The choice of the clusters is now multiple: two real clusters of the e2e server.
    await sheet.getByTestId(`editor-cluster-pick-${BOARD}`).click();
    await sheet.getByTestId('editor-cluster-pick-atelier').click();
    await expect(sheet.getByTestId(`editor-cluster-pick-${BOARD}`)).toHaveAttribute('aria-pressed', 'true');
    await expect(sheet.getByTestId('editor-cluster-pick-atelier')).toHaveAttribute('aria-pressed', 'true');
    const save = sheet.getByTestId('editor-save');
    await expect(save).toBeEnabled();
    await save.click();
    await expect(sheet).toHaveCount(0);
    const blocks: { form: string; clusters: string[] }[] = (await (await page.request.get(globalBase)).json()).blocks;
    expect(blocks.length).toBe(1);
    expect(blocks[0].form).toBe('cluster_state');
    // The cluster the sheet starts on stays chosen: the two picked are added to it.
    expect(blocks[0].clusters).toEqual(expect.arrayContaining(['atelier', BOARD]));
    expect(blocks[0].clusters.length).toBeGreaterThanOrEqual(2);
  } finally {
    await clear();
  }
});

test('on opening, the focus is inside the sheet; the window comes before the form', async ({ page }) => {
  await page.goto(`/c/${BOARD}/dashboard`);
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  expect(await page.evaluate(() => !!document.activeElement?.closest('[data-testid="block-editor"]'))).toBe(true);
  await expect(sheet.getByTestId('editor-form')).toBeVisible();
  const order = await sheet.locator('section[data-testid]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
  expect(order.indexOf('editor-window')).toBeGreaterThan(-1);
  expect(order.indexOf('editor-window')).toBeLessThan(order.indexOf('editor-form'));
});

for (const width of [1440, 900]) {
  test(`the preview stays beside the forms at ${width} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`/c/${BOARD}/dashboard`);
    await page.getByTestId('dashboard-add-block').click();
    const sheet = page.getByTestId('block-editor');
    await expect(sheet).toBeVisible();
    const form = sheet.getByTestId('editor-form');
    await form.scrollIntoViewIfNeeded();
    await sheet.getByTestId('editor-placing').scrollIntoViewIfNeeded();
    const preview = sheet.getByTestId('editor-preview');
    await expect(preview).toBeInViewport();
    const f = (await form.boundingBox())!;
    const p = (await preview.boundingBox())!;
    expect(p.x).toBeGreaterThanOrEqual(f.x + f.width - 1);
  });
}

test('the preview draws the block as the board will: at its size, then made smaller', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const sheet = await openLine(page);
  const size = sheet.getByTestId('editor-size-value');
  await expect(size).toHaveText(/^\d+×\d+$/);
  // One step at a time, each one drawn before the next: at the largest size the button takes no more clicks.
  const largest = (await sheet.getByTestId('editor-size').locator('.note').textContent())!.match(/\d+×\d+\s*$/)![0].trim();
  for (let was = await size.textContent(); was !== largest; was = await size.textContent()) {
    await sheet.getByTestId('editor-size-plus').click();
    await expect(size).not.toHaveText(was!);
  }
  const columns = Number(largest.split('×')[0]);
  const board = await page.locator('.dash-wrap').evaluate((e) => e.clientWidth);
  const block = sheet.getByTestId('editor-preview').getByTestId('dashboard-block').first();
  // Laid out on the width it will have on the board, and drawn inside the column of the preview.
  await expect.poll(() => block.evaluate((e) => (e as HTMLElement).offsetWidth)).toBeGreaterThan(((board - 88) / 12) * columns);
  const drawn = (await block.boundingBox())!;
  const pane = (await sheet.getByTestId('editor-preview').boundingBox())!;
  expect(drawn.x + drawn.width).toBeLessThanOrEqual(pane.x + pane.width + 1);
});

test('a narrow screen (under 900 px) has no add button', async ({ page }) => {
  await page.setViewportSize({ width: 800, height: 900 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(page.getByTestId('dashboard-title')).toBeVisible();
  await expect(page.getByTestId('dashboard-add-block')).toHaveCount(0);
});

for (const theme of ['light', 'dark'] as const) {
  for (const width of [1280, 1440]) {
    test(`the sheet at ${width} px in the ${theme} theme: nothing overflows and no text is cut`, async ({ page }) => {
      await page.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
      await page.setViewportSize({ width, height: 900 });
      const sheet = await openLine(page);
      await expect(sheet.getByTestId('editor-preview')).toBeVisible();
      const bad = await page.evaluate(() => {
        const out: string[] = [];
        const sheetEl = document.querySelector('[role="dialog"]') as HTMLElement;
        const check = (el: Element, what: string) => {
          const e = el as HTMLElement;
          if (e.scrollWidth > e.clientWidth) out.push(`${what}: ${e.scrollWidth} > ${e.clientWidth}`);
        };
        check(sheetEl, 'sheet');
        sheetEl.querySelectorAll('section, .choice, .block, .block .text, .tag, input, button, p, h3').forEach((el) => {
          const e = el as HTMLElement;
          check(el, `${e.tagName.toLowerCase()}[${e.dataset.testid ?? e.className}]`);
        });
        return out;
      });
      expect(bad, bad.join('\n')).toEqual([]);
    });
  }
}

// Long names: not written. The `demo` cluster of the e2e server has no topic or broker with a long name; the case is covered by the unit test of A2b.

// ---- Modifying a block by the sheet (E3) ----
type Placed = { id: string; form: string; measure?: string; w: number; h: number };
type FullView = { blocks: Placed[]; layout: { col: number; row: number }[]; forms: { name: string; min: { w: number; h: number }; max: { w: number; h: number } }[] };
const fullView = async (page: Page): Promise<FullView> => (await page.request.get(base)).json();
/** What a block is on the board: its identity, form, measure, size and place. */
const stateOf = (v: FullView, id: string) => {
  const i = v.blocks.findIndex((b) => b.id === id);
  expect(i, `block ${id} is on the board`).toBeGreaterThanOrEqual(0);
  const b = v.blocks[i];
  return { id: b.id, form: b.form, measure: b.measure, w: b.w, h: b.h, col: v.layout[i].col, row: v.layout[i].row };
};
const TOP3 = { object: 'broker', selection: { mode: 'top', n: 3, by: 'broker_disk' }, window: '24h' };
/** The sheet of the block `id` opened by its « Modify » button. */
async function openEdit(page: Page, id: string) {
  await page.goto(`/c/${BOARD}/dashboard`);
  const cell = page.locator(`[data-testid="dashboard-cell"][data-block="${id}"]`);
  await expect(cell).toBeVisible();
  await cell.hover();
  await cell.getByTestId('dashboard-edit').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  return sheet;
}
/** A first block to give the board another place than the corner, then the block to modify. */
async function seed(page: Page, mine: Record<string, unknown>) {
  expect((await put(page, BOARD, 'o1', { ...INDICATOR, w: 3, h: 1 })).ok()).toBe(true);
  expect((await put(page, BOARD, 'm1', { ...TOP3, measure: 'broker_disk', ...mine })).ok()).toBe(true);
}

test('modifying a block (its measure, then its form): it keeps its identifier, its place and its size', async ({ page }) => {
  await seed(page, { form: 'line', w: 8, h: 3 });
  const before = stateOf(await fullView(page), 'm1');
  const sheet = await openEdit(page, 'm1');
  await expect(sheet.getByTestId('editor-save')).toBeEnabled();
  await sheet.getByTestId('editor-measure-pick-broker_leaders').click();
  await sheet.getByTestId('editor-form-multiples').click();
  await expect(sheet.getByTestId('editor-form-multiples')).toHaveAttribute('aria-checked', 'true');
  await expect(sheet.getByTestId('editor-place')).toContainText(/garde sa place|keeps its place/);
  await sheet.getByTestId('editor-save').click();
  await expect(sheet).toHaveCount(0);
  const v = await fullView(page);
  expect(v.blocks.length).toBe(2);
  const after = stateOf(v, 'm1');
  expect(after.form).toBe('multiples');
  expect(after.measure).toBe('broker_leaders');
  expect({ id: after.id, w: after.w, h: after.h, col: after.col, row: after.row }).toEqual({ id: before.id, w: before.w, h: before.h, col: before.col, row: before.row });
});

for (const how of ['the Cancel button', 'Escape'] as const) {
  test(`${how} after changes leaves the block as it was`, async ({ page }) => {
    await seed(page, { form: 'line', w: 8, h: 3 });
    const before = await fullView(page);
    const sheet = await openEdit(page, 'm1');
    await sheet.getByTestId('editor-measure-pick-broker_leaders').click();
    await sheet.getByTestId('editor-form-multiples').click();
    await expect(sheet.getByTestId('editor-form-multiples')).toHaveAttribute('aria-checked', 'true');
    if (how === 'Escape') {
      await sheet.getByTestId('editor-cancel').focus(); // out of a field, where Escape closes
      await page.keyboard.press('Escape');
    } else await sheet.getByTestId('editor-cancel').click();
    await expect(sheet).toHaveCount(0);
    const after = await fullView(page);
    expect(after.blocks.map((b) => stateOf(after, b.id))).toEqual(before.blocks.map((b) => stateOf(before, b.id)));
    await expect(page.locator('[data-testid="dashboard-cell"][data-block="m1"]').getByTestId('dashboard-edit')).toBeVisible();
  });
}

test('a form whose bounds do not admit the size of the block: the Place line says the size is brought back and the saved size is within the bounds', async ({ page }) => {
  const bars = (await fullView(page)).forms.find((f) => f.name === 'bars')!;
  await seed(page, { form: 'line', w: 12, h: 4 });
  expect(bars.max.w).toBeLessThan(12);
  const sheet = await openEdit(page, 'm1');
  await sheet.getByTestId('editor-form-bars').click();
  await expect(sheet.getByTestId('editor-form-bars')).toHaveAttribute('aria-checked', 'true');
  await expect(sheet.getByTestId('editor-place')).toContainText(/12×4/);
  await expect(sheet.getByTestId('editor-place')).toContainText(/ramenée|brought/);
  await sheet.getByTestId('editor-save').click();
  await expect(sheet).toHaveCount(0);
  const after = stateOf(await fullView(page), 'm1');
  expect(after.form).toBe('bars');
  expect(after.w).toBeGreaterThanOrEqual(bars.min.w);
  expect(after.w).toBeLessThanOrEqual(bars.max.w);
  expect(after.h).toBeGreaterThanOrEqual(bars.min.h);
  expect(after.h).toBeLessThanOrEqual(bars.max.h);
});

test('the head of a block of 3 columns: the title does not overlap the buttons', async ({ page }) => {
  const title = 'A rather long title for a block of three columns only';
  expect((await put(page, BOARD, 'h3', { ...INDICATOR, title, w: 3, h: 1 })).ok()).toBe(true);
  await page.goto(`/c/${BOARD}/dashboard`);
  const cell = page.locator('[data-testid="dashboard-cell"][data-block="h3"]');
  await expect(cell).toBeVisible();
  await cell.hover();
  const t = await rect(cell.getByTestId('dashboard-block-title'));
  const buttons = [cell.getByTestId('dashboard-edit'), cell.getByTestId('dashboard-remove'), cell.getByTestId('dashboard-open')];
  let seen = 0;
  for (const b of buttons) {
    if ((await b.count()) === 0) continue;
    seen++;
    expect(apart(t, await rect(b)), 'the title and the button have disjoint rectangles').toBe(true);
  }
  expect(seen).toBeGreaterThanOrEqual(2);
  await expect(cell.getByTestId('dashboard-edit')).toBeVisible();
});

test('groups with a measure chosen: the form matrix is offered (not greyed) and is saved as a block of that form', async ({ page }) => {
  await page.goto(`/c/${BOARD}/dashboard`);
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await sheet.getByTestId('editor-object-pick-group').click();
  await sheet.getByTestId('editor-window-pick-now').click(); // the matrix shows the present only
  await sheet.getByTestId('editor-selection-pick-top').click(); // the matrix takes top, names or pattern, not all
  const matrix = sheet.getByTestId('editor-form-matrix');
  await expect(matrix).toBeEnabled();
  await matrix.click();
  const save = sheet.getByTestId('editor-save');
  await expect(save).toBeEnabled();
  await save.click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByTestId('dashboard-block')).toHaveCount(1);
  await expect(page.getByTestId('dashboard-block')).toHaveAttribute('data-form', 'matrix');
});

test('the gallery is shown in its four families; the quadrant opens its two lines (vertical axis, size) and a greyed form says why', async ({ page }) => {
  await page.goto(`/c/${BOARD}/dashboard`);
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await sheet.getByTestId('editor-object-pick-topic').click();
  await sheet.getByTestId('editor-selection-pick-top').click();
  await sheet.getByTestId('editor-measure-pick-topic_rate').click();
  await sheet.getByTestId('editor-window-pick-now').click();

  const gallery = sheet.getByTestId('editor-form');
  for (const g of ['now', 'time', 'compare', 'structure']) await expect(gallery.getByTestId(`editor-form-group-${g}`)).toBeVisible();

  const greyed = gallery.locator('[role=radio][aria-disabled=true]').first();
  await expect(greyed).toBeVisible();
  const why = await greyed.getAttribute('aria-describedby');
  expect(why).toBeTruthy();
  await expect(page.locator(`[id="${why}"]`)).not.toHaveText('');

  await gallery.getByTestId('editor-form-quadrant').click();
  const options = sheet.getByTestId('editor-quadrant');
  await expect(options).toBeVisible();
  await expect(options.locator('h4')).toHaveCount(2);
  await expect(options.locator('[data-testid^=editor-measure-y-pick-]').first()).toBeVisible();
  await expect(options.getByTestId('editor-measure-size-none')).toBeVisible();
});

// ---- The five new forms in the sheet (parallel and its axes) ----
type Saved = { id: string; form: string; object: string; measure: string; measures?: string[]; measure_y?: string };
const savedBlocks = async (page: Page) => ((await (await page.request.get(base)).json()) as { blocks: Saved[] }).blocks;

/** The sheet of a new block with the top brokers at the present, in the form `parallel`. */
async function openParallel(page: Page) {
  await page.goto(`/c/${BOARD}/dashboard`);
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await sheet.getByTestId('editor-object-pick-broker').click();
  await sheet.getByTestId('editor-selection-pick-top').click();
  await sheet.getByTestId('editor-window-pick-now').click();
  await sheet.getByTestId('editor-form-parallel').click();
  await expect(sheet.getByTestId('editor-form-parallel')).toHaveAttribute('aria-checked', 'true');
  return sheet;
}
const axisBlocks = (sheet: Locator) => sheet.getByTestId('editor-measure').locator('[data-testid^=editor-measure-pick-]');
/** The measures of the axis blocks matched, as their test identifiers name them, in the order of the screen. */
const axisNames = (blocks: Locator) => blocks.evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.testid!.replace('editor-measure-pick-', '')));

test('the gallery ranges the five new forms in their families, a refused one included with its reason', async ({ page }) => {
  await page.goto(`/c/${BOARD}/dashboard`);
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  // Brokers at the present: cumulative and marimekko take neither, so they are refused.
  await sheet.getByTestId('editor-object-pick-broker').click();
  await sheet.getByTestId('editor-selection-pick-top').click();
  await sheet.getByTestId('editor-window-pick-now').click();

  const families = { cumulative: 'time', candles: 'time', ridges: 'time', parallel: 'compare', marimekko: 'structure' };
  for (const [form, family] of Object.entries(families)) {
    const row = sheet.locator(`h4[data-testid="editor-form-group-${family}"] + .row`);
    await expect(row.getByTestId(`editor-form-${form}`), `${form} is under ${family}`).toBeVisible();
  }
  for (const form of ['cumulative', 'marimekko']) {
    const thumb = sheet.getByTestId(`editor-form-${form}`);
    await expect(thumb).toHaveAttribute('aria-disabled', 'true');
    const why = await thumb.getAttribute('aria-describedby');
    expect(why).toBeTruthy();
    await expect(page.locator(`[id="${why}"]`)).not.toHaveText('');
  }
});

test('parallel: 3 to 6 axes ticked, saved in the order they were ticked, and a fourth one added reads the block again', async ({ page }) => {
  const sheet = await openParallel(page);
  const pressed = axisBlocks(sheet).and(sheet.locator('[aria-pressed=true]'));
  const tick = (m: string) => sheet.getByTestId(`editor-measure-pick-${m}`).click();
  const save = sheet.getByTestId('editor-save');
  await expect(pressed).toHaveCount(4);
  await expect(save).toBeEnabled();

  const proposed = await axisNames(pressed);
  const others = (await axisNames(axisBlocks(sheet))).filter((m) => !proposed.includes(m));
  const [a, b, c, d] = proposed;
  const e = others[0];
  expect(e, 'a measure is left to tick as a fifth axis').toBeTruthy();
  await tick(e);
  await expect(pressed).toHaveCount(5);
  // Unticked then ticked again, `a` goes last: the order left (d, e, a) is that of the ticks, whatever the screen shows.
  await tick(a);
  await tick(a);
  await tick(b);
  await tick(c);
  await expect(pressed).toHaveCount(3);
  for (const m of [d, e, a]) await expect(sheet.getByTestId(`editor-measure-pick-${m}`)).toBeDisabled();
  await sheet.getByTestId('editor-measure').locator('span[tabindex="0"]').filter({ has: page.getByTestId(`editor-measure-pick-${d}`) }).hover();
  await expect(page.locator('#tip-bubble')).toContainText(/3 axes au moins|At least 3 axes/);

  await expect(save).toBeEnabled();
  await save.click();
  await expect(sheet).toHaveCount(0);
  const [saved] = await savedBlocks(page);
  expect(saved.form).toBe('parallel');
  expect([saved.measure, ...(saved.measures ?? [])]).toEqual([d, e, a]);

  // Reopened, a fourth axis: the data is read again, with four axes.
  const dataOf = () => page.waitForResponse((r) => r.url().includes(`/blocks/${saved.id}/data`) && r.ok());
  const first = dataOf();
  const again = await openEdit(page, saved.id);
  await first;
  await again.getByTestId(`editor-measure-pick-${b}`).click();
  await expect(again.getByTestId('editor-save')).toBeEnabled();
  const second = dataOf();
  await again.getByTestId('editor-save').click();
  const data = (await (await second).json()) as { parallel: { axes: { measure: string }[] } };
  expect(data.parallel.axes.map((x) => x.measure)).toEqual([d, e, a, b]);
});

test('changing the object in parallel, then in quadrant, leaves a block that can be sent, with the measures of the new object', async ({ page }) => {
  const sheet = await openParallel(page);
  const save = sheet.getByTestId('editor-save');
  await expect(save).toBeEnabled();
  // The verdict of the server on the new object is awaited: before it, the button still speaks of the old one.
  const change = async (object: string) => {
    const judged = page.waitForResponse((r) => r.url().endsWith('/draft') && r.request().postDataJSON().object === object && r.ok());
    await sheet.getByTestId(`editor-object-pick-${object}`).click();
    await judged;
    await expect(save).toBeEnabled();
  };
  await change('topic');
  await expect(sheet.getByTestId('editor-form-parallel')).toHaveAttribute('aria-checked', 'true');
  await sheet.getByTestId('editor-form-quadrant').click();
  await expect(sheet.getByTestId('editor-form-quadrant')).toHaveAttribute('aria-checked', 'true');
  await expect(save).toBeEnabled();
  await change('broker');
  await save.click();
  await expect(sheet).toHaveCount(0);

  const [saved] = await savedBlocks(page);
  expect(saved).toMatchObject({ form: 'quadrant', object: 'broker' });
  const cat = (await (await page.request.get(`${base}/catalogue`)).json()) as { measures: { name: string; object: string }[] };
  const brokers = cat.measures.filter((m) => m.object === 'broker').map((m) => m.name);
  expect(brokers).toContain(saved.measure_y);
});
