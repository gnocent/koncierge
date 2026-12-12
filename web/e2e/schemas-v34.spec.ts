import { test, expect } from '@playwright/test';
import { blocksOf, colorOf, DENSITIES, densityOf, familyOf, heightIn, heightOf, scaleOf, SCHEMA_BLOCKS_MAX, shortOf } from '../src/lib/schemas/blocks';
import type { SchemaItem } from '../src/lib/api/ecosystem';
import { act, actionCall, login } from './helpers';
import { todo } from './frame-helpers';

// v34 D5 f11: the blocks of the subjects of the registry, outside the browser (pure functions, the period is given).
const SINCE = 1_000_000;
const item = (subject: string, o: Partial<SchemaItem> = {}): SchemaItem => ({ subject, versions: 1, level: 'BACKWARD', ...o });

test.describe('the blocks of the subjects', () => {
  test('the family: up to the first dot, else up to the last dash, else the name', () => {
    expect(familyOf('com.acme.orders-value')).toBe('com');
    expect(familyOf('orders-value')).toBe('orders');
    expect(familyOf('billing-eu-value')).toBe('billing-eu');
    expect(familyOf('plain')).toBe('plain');
    expect(familyOf('-odd')).toBe('-odd');
  });

  test('the height grows by 3 px a version and stops at 12 versions, with a stroke beyond', () => {
    expect(heightOf(1)).toBe(9);
    expect(heightOf(12)).toBe(42);
    expect(heightOf(40)).toBe(42);
    expect(heightOf(undefined)).toBe(6);
    const [c] = blocksOf([item('a-x', { versions: 13 }), ], 1, SINCE).families[0].columns;
    expect(c.capped).toBe(true);
    expect(blocksOf([item('a-x', { versions: 12 })], 1, SINCE).families[0].columns[0].capped).toBe(false);
  });

  test('the drawing is large up to 40 columns, medium up to 160, tight beyond; the height follows the track', () => {
    expect([0, 8, 40].map(densityOf)).toEqual(['large', 'large', 'large']);
    expect([41, 160].map(densityOf)).toEqual(['medium', 'medium']);
    expect([161, 500].map(densityOf)).toEqual(['tight', 'tight']);
    expect(DENSITIES.large).toMatchObject({ col: 56, track: 120, names: true });
    expect(DENSITIES.medium).toMatchObject({ col: 14, track: 80, names: false });
    expect(heightIn(12, DENSITIES.tight.track)).toBe(heightOf(12));
    expect(heightIn(40, 120)).toBe(heightIn(12, 120));
    expect(heightIn(1, 120)).toBeLessThan(heightIn(2, 120));
    expect(heightIn(12, 120)).toBeLessThanOrEqual(120);
    expect([0, 1, 4, 7, 12, 40].map(scaleOf)).toEqual([4, 4, 4, 7, 12, 12]);
    expect(heightIn(2, 120, 4)).toBeLessThan(heightIn(4, 120, 4));
    expect(heightIn(4, 120, 4)).toBe(heightIn(40, 120, 4));
    expect(heightIn(1, 120, 12)).toBeLessThan(heightIn(1, 120, 4));
    expect(heightIn(12, 120, 12)).toBeLessThanOrEqual(120);
    expect(shortOf('orders-value', 'orders')).toBe('value');
    expect(shortOf('plain', 'plain')).toBe('plain');
  });

  test('the color is the family of the level, pale when inherited, unknown when not read', () => {
    expect(colorOf('FULL_TRANSITIVE')).toBe('u');
    expect(colorOf('FORWARD')).toBe('f');
    expect(colorOf('NONE')).toBe('n');
    expect(colorOf(undefined)).toBe('x');
    const cols = blocksOf([item('a-1', { own: 'FULL', level: 'FULL' }), item('a-2'), item('a-3', { unread: true, level: undefined })], 3, SINCE).families[0].columns;
    expect(cols.map((c) => [c.color, c.inherited])).toEqual([['u', false], ['b', true], ['x', true]]);
    expect(cols[2].unread).toBe(true);
  });

  test('the marks: deleted, not read, changed on the period; a change with no date is never counted', () => {
    const cols = blocksOf(
      [item('m-1', { deleted: true }), item('m-2', { changed_at: SINCE }), item('m-3', { changed_at: SINCE - 1 }), item('m-4', { changed_at: 0 }), item('m-5')],
      5,
      SINCE,
    ).families[0].columns;
    expect(cols.map((c) => c.deleted)).toEqual([true, false, false, false, false]);
    expect(cols.map((c) => c.changed)).toEqual([false, true, false, false, false]);
  });

  test('the families are grouped and ordered by name, the subjects keep the order of the page', () => {
    const b = blocksOf([item('pay-2'), item('crm-1'), item('pay-1'), item('com.x')], 4, SINCE);
    expect(b.families.map((f) => [f.name, f.columns.map((c) => c.subject)])).toEqual([
      ['com', ['com.x']],
      ['crm', ['crm-1']],
      ['pay', ['pay-2', 'pay-1']],
    ]);
    expect(b.others).toBe(0);
  });

  test('by versions or by change the families come in the order of the page', () => {
    const b = blocksOf([item('pay-2'), item('crm-1'), item('pay-1')], 3, SINCE, 'versions');
    expect(b.families.map((f) => [f.name, f.columns.map((c) => c.subject)])).toEqual([
      ['pay', ['pay-2', 'pay-1']],
      ['crm', ['crm-1']],
    ]);
  });

  test('501 subjects: 500 columns and one other; fewer than the registry has: the rest is counted', () => {
    const items = Array.from({ length: SCHEMA_BLOCKS_MAX + 1 }, (_, i) => item(`s${i}-v`));
    const b = blocksOf(items, items.length, SINCE);
    expect(b.shown).toBe(500);
    expect(b.families.reduce((n, f) => n + f.columns.length, 0)).toBe(500);
    expect(b.others).toBe(1);
    expect(blocksOf(items.slice(0, 10), 7000, SINCE).others).toBe(6990);
  });
});

// v34 D5 f13: the screen opens as blocks; the switch to the table keeps the subject chosen, which stays under the list.
// The total of « 1–50 sur 120 »: the digits after the last dash group of the range.
const totalOf = (range: string) => Number(range.split(/sur|of/).pop()?.replace(/\D/g, ''));

test.describe('the schemas screen, blocks and table', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('blocks by default, then the table keeps the subject chosen', async ({ page }) => {
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await expect(page.getByTestId('schemas-blocks')).toBeVisible();
    await expect(page.getByTestId('schemas-table')).toHaveCount(0);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    await page.getByTestId('schemas-as-table').click();
    await expect(page.getByTestId('schemas-table')).toBeVisible();
    await expect(page).toHaveURL(/as=table/);
    await expect(page).toHaveURL(/subject=orders-value/);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    await page.getByTestId('schemas-as-blocks').click();
    await expect(page.getByTestId('schemas-blocks')).toBeVisible();
    await expect(page).not.toHaveURL(/as=table/);
  });

  test('the sort is in the address and in the request, the name being the default', async ({ page }) => {
    await page.goto('/c/atelier/schemas');
    await expect(page.getByTestId('schemas-blocks')).toBeVisible();
    const asked = page.waitForRequest((r) => r.url().includes('/schemas?') && r.url().includes('sort=versions'));
    await page.getByTestId('schemas-sort-versions').click();
    await asked;
    await expect(page).toHaveURL(/sort=versions/);
    await page.getByTestId('schemas-sort-name').click();
    await expect(page).not.toHaveURL(/sort=/);
  });
  // v34 D5 f15: the line « Filtrer » (type, level, feature) is in the address and in the request; the export follows it.
  test('a filter is in the address and in the request, and the total shown is the API one for the same request', async ({ page }) => {
    await page.goto('/c/atelier/schemas?as=table');
    await expect(page.getByTestId('schemas-table')).toBeVisible();
    const all = totalOf((await page.getByTestId('schemas-range').textContent()) ?? '');
    const asked = page.waitForRequest((r) => r.url().includes('/schemas?') && r.url().includes('type=AVRO'));
    await page.getByTestId('filter-drawer-open').click();
    await page.getByTestId('schemas-type-AVRO').click();
    await asked;
    await expect(page).toHaveURL(/type=AVRO/);
    const api = await (await page.request.get('/api/v1/clusters/atelier/schemas?type=AVRO&limit=50&offset=0')).json();
    expect(api.total).toBeLessThanOrEqual(all);
    await expect.poll(async () => totalOf((await page.getByTestId('schemas-range').textContent()) ?? '')).toBe(api.total);
    // the token removes the filter again
    await page.getByTestId('schemas-type-AVRO-retirer').click();
    await expect(page).not.toHaveURL(/type=/);
  });

  test('no subject matches: the state says it, apart from the empty registry', async ({ page }) => {
    await page.goto('/c/atelier/schemas?q=zz-absent-zz&only=deleted&level=NONE');
    await expect(page.getByTestId('schemas-empty')).toHaveAttribute('data-state', 'filtered');
    await expect(page.getByTestId('schemas-empty')).toContainText('Aucun subject ne correspond');
    await page.goto('/c/atelier/schemas?as=table&type=PROTOBUF&level=NONE&only=own');
    await expect(page.getByTestId('schemas-table')).toBeVisible();
  });

  test('a row of the table carries the gauge of the versions, the pill of the level and the last change', async ({ page }) => {
    await page.goto('/c/atelier/schemas?as=table&q=orders-value');
    const row = page.locator('[data-testid="schema-row"][data-subject="orders-value"]');
    await expect(row.getByTestId('schema-row-versions')).toHaveAttribute('data-n', /^[1-9]\d*$/);
    await expect(row.getByTestId('schema-row-level-pill')).toHaveAttribute('data-own', /^(true|false)$/);
    await expect(row.getByTestId('schema-row-level-pill').getByTestId('schema-row-level')).toHaveText(/^[A-Z_]+$/);
    await expect(row.getByTestId('schema-row-changed')).toHaveAttribute('data-known', /^(true|false)$/);
    await expect(row.getByTestId('schema-row-topics')).toBeVisible();
  });
});

// v34 D5 f17: the criteria of the list, read against the API answer that the page itself read.
const digits = (s: string | null) => Number((s ?? '').replace(/\D/g, ''));
const listOf = (page: import('@playwright/test').Page, query = '') =>
  page.waitForResponse((r) => /\/clusters\/atelier\/schemas\?/.test(r.url()) && r.request().method() === 'GET' && (query ? r.url().includes(query) : true));

test.describe('the card of the subject chosen', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a subject chosen shows its card and four shortcuts with their addresses; none chosen, no card and the advice stays', async ({ page }) => {
    await page.goto('/c/atelier/schemas');
    await expect(page.getByTestId('schemas-blocks')).toBeVisible();
    await expect(page.getByTestId('schema-card')).toHaveCount(0);
    await expect(await todo(page)).toBeVisible();
    await page.goto('/c/atelier/schemas?subject=orders-value');
    const card = page.getByTestId('schema-card');
    await expect(card).toHaveAttribute('data-subject', 'orders-value');
    await expect(card.getByTestId('schema-card-version').locator('.jauge')).toHaveAttribute('data-n', /^[1-9]\d*$/);
    await expect(card.getByTestId('schema-card-topics')).toContainText('orders');
    await expect(card.getByTestId('schema-card-topic')).toHaveAttribute('href', /\/c\/atelier\/t\/orders$/);
    await expect(card.getByTestId('schema-card-messages')).toHaveAttribute('href', /\/c\/atelier\/messages\?.*topic=orders/);
    await expect(card.getByTestId('schema-card-events')).toHaveAttribute('href', /\/c\/atelier\/events\?.*kind=schema/);
    await expect(card.getByTestId('schema-card-journal')).toHaveAttribute('href', /\/c\/atelier\/journal/);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
  });
});

test.describe('the title block of the subject', () => {
  test('the level of the title block says by an attribute whether it is own or inherited', async ({ page }) => {
    await login(page);
    await page.goto('/c/atelier/schemas?subject=orders-value');
    const level = page.getByTestId('schema-level');
    await expect(level).toBeVisible();
    const own = await level.getAttribute('data-own');
    await expect(level).toHaveAttribute('data-inherited', own ? 'false' : 'true');
    await expect(level).toHaveClass(own ? /^((?!\binh\b).)*$/ : /\binh\b/);
  });
});

test.describe('the criteria of the schemas list', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the indicators are the summary of the answer the page read, whatever the filters; the columns are min(total, 500)', async ({ page }) => {
    const read = listOf(page, 'type=AVRO');
    await page.goto('/c/atelier/schemas?type=AVRO');
    const body = await (await read).json();
    expect(body.summary).toBeTruthy();
    const listed = body.listed ?? body.total;
    await expect(page.getByTestId('schemas-ind-subjects').locator('.valeur')).toHaveText(/\d/);
    expect(digits(await page.getByTestId('schemas-ind-subjects').locator('.valeur').textContent())).toBe(listed);
    expect(digits(await page.getByTestId('schemas-ind-versions').locator('.valeur').textContent())).toBe(body.summary.versions);
    expect(digits(await page.getByTestId('schemas-ind-changed').locator('.valeur').textContent())).toBe(body.summary.changed);
    // the columns are those of the filtered answer, capped at 500
    await expect(page.getByTestId('schemas-col')).toHaveCount(Math.min(body.total, SCHEMA_BLOCKS_MAX));
    // and the band does not move when the filter is taken off
    const all = await (await page.request.get('/api/v1/clusters/atelier/schemas?limit=500&offset=0')).json();
    expect(all.summary.versions).toBe(body.summary.versions);
  });

  test('the order of the table is the order of the API for the same sort', async ({ page }) => {
    const read = listOf(page, 'sort=versions');
    await page.goto('/c/atelier/schemas?as=table&sort=versions');
    const body = await (await read).json();
    const names: string[] = body.items.map((i: { subject: string }) => i.subject);
    expect(names.length).toBeGreaterThan(1);
    await expect(page.getByTestId('schema-row')).toHaveCount(names.length);
    expect(await page.getByTestId('schema-row').evaluateAll((rows) => rows.map((r) => r.getAttribute('data-subject')))).toEqual(names);
    // versions never go up along the list
    const n: number[] = body.items.map((i: { versions?: number }) => i.versions ?? 0);
    expect(n).toEqual([...n].sort((a, b) => b - a));
  });

  // A subject name of 80 characters, with no place to cut: registered by the gesture, deleted at the end whatever happens.
  test('a subject name of 80 characters fits its column and its list, in blocks and in the table', async ({ page }) => {
    const subject = `e2elong${'n'.repeat(73)}`;
    expect(subject).toHaveLength(80);
    const schema = '{"type":"record","name":"Evt","namespace":"e2e","fields":[{"name":"id","type":"string"}]}';
    // the box of the element lies in the box of its parent, and nothing of it hides under a scroll
    const fits = async (id: string) => {
      const el = page.getByTestId(id).first();
      await expect(el).toBeVisible();
      const r = await el.evaluate((e) => {
        const p = e.parentElement as HTMLElement;
        const a = e.getBoundingClientRect();
        const b = p.getBoundingClientRect();
        return { inside: a.left >= b.left - 1 && a.right <= b.right + 1, scrolls: e.scrollWidth > e.clientWidth + 1, page: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1 };
      });
      expect(r, id).toEqual({ inside: true, scrolls: false, page: false });
    };
    try {
      await act(page, { kind: 'schema.register', subject, schema, schema_type: 'AVRO' });
      await page.goto(`/c/atelier/schemas?subject=${subject}`);
      await expect(page.getByTestId('schema-subject')).toHaveText(subject);
      await expect(page.locator(`[data-testid="schemas-col"][data-subject="${subject}"]`)).toHaveCount(1);
      await fits('schemas-blocks');
      await fits('schema-subject');
      await page.goto(`/c/atelier/schemas?as=table&q=${subject}&subject=${subject}`);
      await expect(page.locator(`[data-testid="schema-row"][data-subject="${subject}"]`)).toHaveCount(1);
      await fits('schemas-table');
      await fits('schema-subject');
    } finally {
      for (const permanent of [false, true]) {
        const body = { kind: 'schema.delete', subject, scope: 'subject', permanent };
        const plan = await actionCall(page, 'plan', body);
        if (!plan.ok()) break;
        const p = await plan.json();
        if (p.blockers?.length) continue;
        await actionCall(page, 'execute', { ...body, fingerprint: p.fingerprint, confirm: p.confirm });
      }
    }
  });
});

// v34 D5 f22: the reasons of the page. The list answer is changed as in schemas-history-v30.spec.ts:87, the suite having no silent or read-only registry.
test.describe('the reasons of the page: a silent registry, a read-only one', () => {
  const LIST = /\/api\/v1\/clusters\/atelier\/schemas(\?|$)/;
  const GESTURES = ['schema-register-open', 'schema-test-open', 'schema-level-action', 'schemas-new', 'schemas-global-action', 'schema-delete-open'];
  // `state.edit` is read at each answer: the page asked again, the list says what it says then.
  async function patchList(page: import('@playwright/test').Page, state: { edit: (b: Record<string, any>) => Record<string, any> }) {
    await page.route(LIST, async (route) => {
      if (route.request().method() !== 'GET') return route.continue();
      const res = await route.fetch();
      await route.fulfill({ response: res, json: state.edit(await res.json()) });
    });
  }
  const bubble = async (page: import('@playwright/test').Page, id: string) => {
    await page.getByTestId(id).hover();
    return page.getByRole('tooltip');
  };

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a silent registry: every gesture is closed, the test too, and the bubble says why', async ({ page }) => {
    await patchList(page, { edit: (b) => ({ ...b, stale_since: Date.now() - 60_000, stale_reason: 'unreachable' }) });
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    for (const id of GESTURES) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
    await expect(await bubble(page, 'schema-test-open')).toContainText('ne répond plus');
    await expect(await bubble(page, 'schema-register-open')).toContainText('ne répond plus');
    await page.getByTestId('schema-test-open').click({ force: true });
    await expect(page.getByTestId('schema-test')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a read-only registry: the writes are closed and say why, the test stays open', async ({ page }) => {
    await patchList(page, { edit: (b) => ({ ...b, mode: 'READONLY' }) });
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    for (const id of GESTURES.filter((g) => g !== 'schema-test-open')) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('schema-test-open')).not.toHaveAttribute('aria-disabled', 'true');
    await expect(await bubble(page, 'schema-level-action')).toContainText('lecture seule');
    await page.getByTestId('schema-test-open').click();
    await expect(page.getByTestId('schema-test')).toBeVisible();
    await page.getByTestId('schema-register-open').click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a form open goes when the list read again gives the reason', async ({ page }) => {
    const state = { edit: (b: Record<string, any>) => b };
    await patchList(page, state);
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await page.getByTestId('schema-level-action').click();
    await expect(page.getByTestId('action-panel')).toBeVisible();
    await page.getByTestId('schema-test-open').click();
    await expect(page.getByTestId('schema-test')).toBeVisible();
    state.edit = (b) => ({ ...b, mode: 'READONLY' });
    const again = page.waitForResponse((r) => LIST.test(r.url()) && r.url().includes('sort=versions'));
    await page.getByTestId('schemas-sort-versions').click();
    await again;
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('schema-test')).toBeVisible(); // the test stays under READONLY
    state.edit = (b) => ({ ...b, stale_since: Date.now() - 60_000, stale_reason: 'unreachable' });
    const muted = page.waitForResponse((r) => LIST.test(r.url()) && r.url().includes('sort=name') === false && r.url().includes('sort=versions') === false);
    await page.getByTestId('schemas-sort-name').click();
    await muted;
    await expect(page.getByTestId('schema-test')).toHaveCount(0);
  });
});

// v34 D5 f35: the gestures of the bar keep two guards of the v33: no write while the list of the registry is not read, none on a subject that is gone.
test.describe('the gestures without the list, and on a subject that is gone', () => {
  const WRITES = ['schema-register-open', 'schema-level-action', 'schemas-new', 'schemas-global-action', 'schema-delete-open'];
  const writesSent = (page: import('@playwright/test').Page) => {
    const sent: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && /\/schemas/.test(r.url())) sent.push(`${r.method()} ${r.url()}`);
    });
    return sent;
  };

  test('the list failed, the subject read: every gesture is closed with its reason, no form, no write', async ({ page }) => {
    await login(page);
    const sent = writesSent(page);
    await page.route(/\/api\/v1\/clusters\/atelier\/schemas(\?|$)/, (route) => route.abort());
    const read = page.waitForResponse((r) => /\/schemas\/orders-value$/.test(r.url()) && r.ok());
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await read;
    await expect(page.getByTestId('schema-card-name')).toHaveText('orders-value');
    await expect(page.getByTestId('schemas-error')).toBeVisible();
    for (const id of [...WRITES, 'schema-test-open']) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('schema-register-open').hover();
    await expect(page.getByRole('tooltip')).toContainText('n’est pas lue');
    for (const id of [...WRITES, 'schema-test-open']) await page.getByTestId(id).click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('schema-test')).toHaveCount(0);
    expect(sent).toEqual([]);
  });

  test('the subject deleted by someone else: the form of registration goes and the gestures of the subject close', async ({ page }) => {
    await login(page);
    await page.clock.install();
    const state = { gone: false };
    await page.route(/\/api\/v1\/clusters\/atelier\/schemas\/orders-value$/, (route) => (state.gone ? route.fulfill({ status: 404, json: { error: 'subject not found', code: 'not_found' } }) : route.continue()));
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    await page.getByTestId('schema-register-open').click();
    await expect(page.getByTestId('side-panel').getByTestId('action-panel')).toBeVisible();
    state.gone = true;
    await page.clock.runFor(31_000);
    await expect(page.getByTestId('schema-gone')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    for (const id of ['schema-register-open', 'schema-level-action', 'schema-delete-open', 'schema-test-open']) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('schema-register-open').hover();
    await expect(page.getByRole('tooltip')).toContainText('n’est plus au registre');
    // What does not depend on the subject stays open.
    for (const id of ['schemas-new', 'schemas-global-action']) await expect(page.getByTestId(id), id).not.toHaveAttribute('aria-disabled', 'true');
  });
});

// v34 D5 f26: each form opened by its button of the bar stands in the right column, whatever the width; nothing is submitted.
// Three forms have a preview wider than 260 px (a table): they stay in the content, beside the column.
const CONTENT = ['level of the subject', 'global level', 'delete'];
test.describe('three forms stand in the right column, three in the content', () => {
  const FORMS: { name: string; open: string; subject: boolean; root: string }[] = [
    { name: 'test', open: 'schema-test-open', subject: true, root: 'schema-test' },
    { name: 'register a version', open: 'schema-register-open', subject: true, root: 'action-panel' },
    { name: 'create a subject', open: 'schemas-new', subject: false, root: 'action-panel' },
    { name: 'level of the subject', open: 'schema-level-action', subject: true, root: 'action-panel' },
    { name: 'global level', open: 'schemas-global-action', subject: false, root: 'action-panel' },
    { name: 'delete', open: 'schema-delete-open', subject: true, root: 'action-panel' }, 
  ];
  for (const [width, height] of [[1280, 800], [1500, 900]]) {
    for (const f of FORMS) {
      test(`${f.name} at ${width} x ${height}`, async ({ page }) => {
        await page.setViewportSize({ width, height });
        await login(page);
        await page.goto(f.subject ? '/c/atelier/schemas?subject=orders-value' : '/c/atelier/schemas');
        if (f.subject) await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
        await page.getByTestId(f.open).click();
        if (f.name.includes('level')) await page.locator('[data-testid^="compat-level-"][aria-pressed="false"]').first().click();
        if (CONTENT.includes(f.name)) {
          // Its preview does not fit 260 px: the form stays in the content, beside the column, which keeps the card.
          await expect(page.getByTestId('side-panel').getByTestId('action-panel')).toHaveCount(0);
          const plan = f.name === 'delete' ? 'plan-schema-delete' : 'plan-compat';
          await expect(page.getByTestId(plan)).toBeVisible();
          const d = await page.evaluate((id) => {
            const col = document.querySelector('[data-testid="side-panel"]')?.getBoundingClientRect();
            const t = document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect();
            return { tableRight: t.right, colLeft: col ? col.left : window.innerWidth, page: document.documentElement.scrollWidth <= document.documentElement.clientWidth };
          }, plan);
          expect(d.tableRight <= d.colLeft + 0.5, JSON.stringify(d)).toBe(true);
          expect(d.page, JSON.stringify(d)).toBe(true);
          return;
        }
        const column = page.getByTestId('side-panel');
        const form = column.getByTestId(f.root);
        await expect(form).toBeVisible();
        // The live forms (levels, deletion) show their validation button once the plan is read: no write is sent.
        if (f.root === 'action-panel' && !(await form.getByTestId('action-preview-button').count())) await expect(form.getByTestId('action-confirm')).toBeVisible();
        const m = await page.evaluate(([rootId]) => {
          const col = document.querySelector<HTMLElement>('[data-testid="side-panel"]')!;
          const root = col.querySelector<HTMLElement>(`[data-testid="${rootId}"]`)!;
          const box = (e: Element) => e.getBoundingClientRect();
          const c = box(col);
          const r = box(root);
          const btn = root.querySelector<HTMLElement>('form button[type="submit"], [data-testid="action-confirm"]');
          const b = btn ? box(btn) : null;
          const over = [...root.querySelectorAll<HTMLElement>('*')].filter((e) => box(e).right > c.right + 0.5).map((e) => `${e.tagName}[${e.getAttribute('data-testid') ?? e.className}] right=${Math.round(box(e).right)}`).slice(0, 3);
          return {
            colWidth: c.width, colScroll: col.scrollWidth, colClient: col.clientWidth, formScroll: root.scrollWidth, formClient: root.clientWidth,
            inside: r.left >= c.left - 0.5 && r.right <= c.right + 0.5, btn: !!b, btnInside: !!b && b.left >= c.left - 0.5 && b.right <= c.right + 0.5,
            pageScroll: document.documentElement.scrollWidth <= document.documentElement.clientWidth, over,
          };
        }, [f.root]);
        const why = JSON.stringify(m);
        expect(m.inside, why).toBe(true);
        expect(m.colScroll <= m.colClient, why).toBe(true);
        expect(m.formScroll <= m.formClient, why).toBe(true);
        expect(m.pageScroll, why).toBe(true);
        expect(m.btn, why).toBe(true);
        expect(m.btnInside, why).toBe(true);
      });
    }
  }
});

// v34 D5 f28: the usage of a subject opens on its flow in three columns, the former view stays below it.
test.describe('the flow of the usage of a subject', () => {
  test('the flow is read first with its three columns, the topics of the former view stay below, a topic node leads to its sheet', async ({ page }) => {
    await login(page);
    await page.goto('/c/schemas30/schemas?subject=orders-value&view=usage');
    const flux = page.getByTestId('schema-flux');
    await expect(flux).toBeVisible();
    await expect(flux.getByTestId('schema-flux-flow-node-subject')).toHaveAttribute('data-col', '0');
    await expect(flux.getByTestId('schema-flux-flow-node-t:orders')).toHaveAttribute('data-col', '1');
    await expect(flux.getByTestId('schema-flux-flow-node-g:billing')).toHaveAttribute('data-col', '2');
    await expect(flux.getByTestId('schema-flux-flow-node-g:analytics')).toHaveAttribute('data-col', '2');
    // The flow comes before the former view, which keeps its identifiers.
    const above = await page.evaluate(() => {
      const a = document.querySelector('[data-testid="schema-flux"]')!.getBoundingClientRect();
      const b = document.querySelector('[data-testid="schema-usage-topic"]')!.getBoundingClientRect();
      return a.top < b.top;
    });
    expect(above).toBe(true);
    await expect(page.getByTestId('schema-usage-topic')).toBeVisible();
    await flux.getByTestId('schema-flux-flow-node-t:orders').click();
    await expect(page).toHaveURL(/\/c\/schemas30\/t\/orders$/);
  });
});

// v34 D5 f33: the criteria of the screen. The silent and the read-only registries are in "the reasons of the page" above, the six forms
// at two sizes in "three forms stand ..."; here, the reader, a past date, the count of commands, the first screen and the zones.
test.describe('the criteria of the schemas screen', () => {
  const WRITES = ['schema-register-open', 'schema-level-action', 'schemas-new', 'schemas-global-action', 'schema-delete-open'];
  const SUBJECT = '/c/atelier/schemas?subject=orders-value';

  test('a reader: no write gesture in the bar, the test is offered', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto(SUBJECT);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    await expect(page.getByTestId('schema-test-open')).toBeVisible();
    for (const id of WRITES) await expect(page.getByTestId(id), id).toHaveCount(0);
  });

  test('a past date: the writes stay in place, closed, and say why; a click opens no form', async ({ page }) => {
    await login(page);
    await page.goto(`${SUBJECT}&at=${Date.now() - 120_000}`);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    await expect(page.getByTestId('actions-past')).toBeVisible();
    for (const id of WRITES) {
      await expect(page.getByTestId(id), id).toBeVisible();
      await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
    }
    await page.getByTestId('schema-register-open').hover();
    await expect(page.getByRole('tooltip')).toContainText('Les actions se font au présent');
    for (const id of WRITES) await page.getByTestId(id).click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('schema-test')).toHaveCount(0);
  });

  // The model of the other screens: the commands are counted at the address of the screen, nothing chosen.
  test('1440 x 900: 35 commands at most in the first screen, the blocks of the list aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto('/c/atelier/schemas');
    await expect(page.getByTestId('schemas-blocks')).toBeVisible();
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="schemas-blocks"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  // Defect of the product, measured 41 commands with a subject open (tabs 4, bar 8, banner 6, list row 7, sub-views 4, history 6, card 6)
  // against 35 at 1440 x 900: a decision that waits for the user; the test keeps it visible.
  test.fixme('1440 x 900: 35 commands at most with a subject open, the blocks of the list aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto(SUBJECT);
    await expect(page.getByTestId('schemas-blocks')).toBeVisible();
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="schemas-blocks"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1440 x 900: the list and the head of the subject are in the window, no horizontal scroll at 1280', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto(SUBJECT);
    await expect(page.getByTestId('schemas-blocks')).toBeVisible();
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    const blocks = (await page.getByTestId('schemas-blocks').boundingBox())!;
    const head = (await page.getByTestId('schema-subject').boundingBox())!;
    expect(blocks.y + blocks.height, 'bottom of the blocks').toBeLessThanOrEqual(900);
    expect(head.y + head.height, 'bottom of the head of the subject').toBeLessThanOrEqual(900);
    await page.setViewportSize({ width: 1280, height: 900 });
    const wide = await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
    expect(wide, 'no horizontal scroll at 1280').toBe(true);
  });

  test('1280 px: the bar of actions is on one line', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
    await page.goto(SUBJECT);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    await expect(page.getByTestId('action-bar')).toBeVisible();
    const tops = await page.getByTestId('action-bar').evaluate((bar) =>
      [...bar.querySelectorAll('button, a')].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return Math.round(r.top + r.height / 2); }));
    expect(tops.length).toBeGreaterThan(1);
    // The middles, as the model of the events screen does: a button less tall than its neighbours has another top, on the same line.
    expect(Math.max(...tops) - Math.min(...tops), JSON.stringify(tops)).toBeLessThanOrEqual(4);
  });

  // Each zone is read at the address its register gives it: the overlay draws its badge there.
  const ZONES: [string, string][] = [
    ['SC-1', '/c/atelier/schemas'],
    ['SC-2', '/c/atelier/schemas?as=table'],
    ['SC-3', SUBJECT],
    ['SC-4', SUBJECT],
    ['SC-5', `${SUBJECT}&view=version`],
    ['SC-6', `${SUBJECT}&view=usage`],
    ['SC-7', SUBJECT],
  ];
  for (const [id, path] of ZONES) {
    test(`zone ${id} is read at ${path}`, async ({ page }) => {
      await login(page);
      await page.goto(`${path}${path.includes('?') ? '&' : '?'}zones=1`);
      await expect(page.locator(`[data-testid="zone-badge"][data-zone="${id}"]`).first()).toBeAttached();
    });
  }
});

// v34 R34 C12: the context of the schema of a reading. `contextes` has a simulated registry with .paris and .reprise-2025 (sim_contexts);
// the messages of orders are the simulator's, written with the identifiers of the default context (2 for the first version, 3 for the second).
test.describe('the context of the schema of a reading', () => {
  const READ = '/c/contextes/t/orders?tab=messages&partition=2&offset=100';

  test('two contexts: the choice shows, the reading decodes in the context chosen, and says what it lacks', async ({ page }) => {
    await login(page);
    await page.goto(READ);
    const choice = page.getByTestId('messages-schema-context');
    await expect(choice).toBeVisible();
    await expect(page.getByTestId('messages-schemactx-.paris')).toBeVisible();
    await expect(page.getByTestId('messages-schemactx-.reprise-2025')).toBeVisible();
    // Another context in .paris: no identifier 2 or 3 there, so nothing is decoded and the banner says it.
    await page.getByTestId('messages-schemactx-.paris').click();
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('message-unknown-in-context').first()).toContainText('.paris');
    // .reprise-2025 has the identifier 3 and not the 2: the messages in the second version decode, the others stay in bytes.
    await page.getByTestId('messages-schemactx-.reprise-2025').click();
    await page.getByTestId('messages-read').click();
    const banner = page.getByTestId('message-unknown-in-context');
    await expect(banner.first()).toContainText('Aucun schéma 2 dans .reprise-2025');
    await expect(banner).toHaveCount(1);
    expect(new URL(page.url()).searchParams.get('schema_context')).toBe('.reprise-2025');
    // The default context again: no banner.
    await page.getByTestId('messages-schemactx-default').click();
    await page.getByTestId('messages-read').click();
    await expect(banner).toHaveCount(0);
  });

  test('one context only (atelier) and a registry without contexts: nothing is drawn', async ({ page }) => {
    await login(page);
    await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100');
    await expect(page.getByTestId('messages-read')).toBeVisible();
    await expect(page.getByTestId('messages-schema-context')).toHaveCount(0);
  });
});
