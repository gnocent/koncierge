import { test, expect } from '@playwright/test';
import { familyOf, shortOf } from '../src/lib/schemas/blocks';
import { act, actionCall, login } from './helpers';
import { openMenu, todo, wholeInColumn } from './frame-helpers';
import { openPiece } from './messages-ask';

// Outside the browser: how a subject is named.
test.describe('the name of a subject', () => {
  test('the family: up to the first dot, else up to the last dash, else the name', () => {
    expect(familyOf('com.acme.orders-value')).toBe('com');
    expect(familyOf('orders-value')).toBe('orders');
    expect(familyOf('billing-eu-value')).toBe('billing-eu');
    expect(familyOf('plain')).toBe('plain');
    expect(familyOf('-odd')).toBe('-odd');
    expect(shortOf('orders-value', 'orders')).toBe('value');
    expect(shortOf('plain', 'plain')).toBe('plain');
  });
});

// v34 D5 f13: the screen opens as blocks; the switch to the table keeps the subject chosen, which stays under the list.
// The total of « 1–50 sur 120 »: the digits after the last dash group of the range.
const totalOf = (range: string) => Number(range.split(/sur|of/).pop()?.replace(/\D/g, ''));

test.describe('the schemas screen, blocks and table', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the drawing by default, then the table keeps the subject chosen', async ({ page }) => {
    await page.goto('/c/atelier/schemas');
    const row = page.locator('[data-testid="schema-row"][data-subject="orders-value"]');
    await expect(row).toBeVisible();
    await expect(page.getByTestId('schemas-table')).toHaveCount(0);
    await row.click();
    const open = page.getByTestId('side-panel').getByTestId('schema-open');
    await expect(open).toHaveAttribute('href', /subject=orders-value/);
    await page.getByTestId('schemas-as-table').click();
    await expect(page.getByTestId('schemas-table')).toBeVisible();
    await expect(page).toHaveURL(/as=table/);
    await expect(page).toHaveURL(/lu=subject(%3A|:)orders-value/);
    await expect(open).toHaveAttribute('href', /subject=orders-value/);
    await page.getByTestId('schemas-as-blocks').click();
    await expect(page.getByTestId('schemas-table')).toHaveCount(0);
    await expect(page).not.toHaveURL(/as=table/);
  });

  test('the sort is in the address and in the request, the last change being the default', async ({ page }) => {
    await page.goto('/c/atelier/schemas');
    await expect(page.getByTestId('schema-row').first()).toBeVisible();
    const asked = page.waitForRequest((r) => r.url().includes('/schemas?') && r.url().includes('sort=versions'));
    await page.getByTestId('schemas-sort-versions').click();
    await asked;
    await expect(page).toHaveURL(/sort=versions/);
    await page.getByTestId('schemas-sort-name').click();
    await expect(page).toHaveURL(/sort=name/);
    await page.getByTestId('schemas-sort-changed').click();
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
    await expect(page.getByTestId('schemas-empty-of')).toHaveAttribute('data-state', 'filtered');
    await expect(page.getByTestId('schemas-empty')).toContainText('Aucun sujet ne correspond');
    await page.goto('/c/atelier/schemas?as=table&type=PROTOBUF&level=NONE&only=own');
    // In the table view the state takes the place of the table, and says the same.
    await expect(page.getByTestId('schemas-empty')).toHaveAttribute('data-state', 'filtered');
    await expect(page.getByTestId('schemas-empty')).toContainText('Aucun sujet ne correspond');
    await expect(page.getByTestId('schemas-as-blocks')).toHaveAttribute('aria-pressed', 'true');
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

  test('a subject chosen in the list leads to it; opened, four shortcuts with their addresses; the advice stays', async ({ page }) => {
    await page.goto('/c/atelier/schemas');
    await page.locator('[data-testid="schema-row"][data-subject="orders-value"]').click();
    await expect(page.getByTestId('side-panel').getByTestId('schema-open')).toHaveAttribute('href', /subject=orders-value/);
    await expect(await todo(page)).toBeVisible();
    await page.goto('/c/atelier/schemas?subject=orders-value');
    const card = page.getByTestId('side-panel');
    await expect(page.getByTestId('schema-version-2')).toBeVisible();
    await expect(card.getByTestId('schema-card-topic')).toBeVisible();
    await expect(card.getByTestId('schema-card-topic')).toHaveAttribute('href', /\/c\/atelier\/t\/orders$/);
    await expect(card.getByTestId('schema-card-messages')).toBeVisible();
    await expect(card.getByTestId('schema-card-messages')).toHaveAttribute('href', /\/c\/atelier\/t\/orders\?.*tab=messages/);
    await openMenu(card);
    await expect(card.getByTestId('schema-card-events')).toBeVisible();
    await expect(card.getByTestId('schema-card-events')).toHaveAttribute('href', /\/c\/atelier\/events\?.*kind=schema/);
    await expect(card.getByTestId('schema-card-journal')).toBeVisible();
    await expect(card.getByTestId('schema-card-journal')).toHaveAttribute('href', /\/c\/atelier\/journal/);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
  });
});

test.describe('the title block of the subject', () => {
  test('the level of the title block says whether it is own or inherited', async ({ page }) => {
    await login(page);
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await expect(page.getByTestId('schema-level')).toContainText('niveau, hérité du global');
    await page.goto('/c/atelier/schemas?subject=audit-log-value');
    await expect(page.getByTestId('schema-level')).toContainText('niveau posé sur ce sujet');
  });
});

test.describe('the criteria of the schemas list', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the indicators are the summary of the answer the page read, whatever the filters; a subject is drawn for each one listed', async ({ page }) => {
    const read = listOf(page, 'type=AVRO');
    await page.goto('/c/atelier/schemas?type=AVRO');
    const body = await (await read).json();
    expect(body.summary).toBeTruthy();
    const listed = body.listed ?? body.total;
    const subjects = page.getByTestId('schemas-ind-subjects');
    await expect(subjects.locator('b')).toHaveText(/\d/);
    expect(digits(await subjects.locator('b').textContent())).toBe(listed);
    // the versions are said under the count of subjects, the changes by the verdict
    expect(digits(await subjects.locator('span:not(.mot)').first().textContent())).toBe(body.summary.versions);
    await expect(page.getByTestId('schemas-indicators-verdict')).toContainText(body.summary.changed ? String(body.summary.changed) : 'Aucun changement');
    // the subjects drawn are those of the filtered answer
    await expect(page.getByTestId('schema-row')).toHaveCount(body.total);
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
  test('a subject name of 80 characters fits its head, the drawing and the table', async ({ page }) => {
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
      // Cut in the middle on the screen, whole in the bubble.
      await expect(page.getByTestId('schema-subject')).toHaveAttribute('title', subject);
      await fits('schema-subject');
      await page.goto('/c/atelier/schemas');
      await expect(page.locator(`[data-testid="schema-row"][data-subject="${subject}"]`)).toHaveCount(1);
      await fits('schemas-card');
      await page.goto(`/c/atelier/schemas?as=table&q=${subject}`);
      await expect(page.locator(`[data-testid="schema-row"][data-subject="${subject}"]`)).toHaveCount(1);
      await fits('schemas-table');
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
  const GESTURES = ['schema-register-open', 'schema-test-open', 'schema-level-action', 'schema-delete-open'];
  const OF_THE_LIST = ['schemas-new', 'schemas-global-action'];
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
    await page.goto('/c/atelier/schemas');
    for (const id of OF_THE_LIST) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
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
    await page.goto('/c/atelier/schemas');
    for (const id of OF_THE_LIST) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
  });

  test('a form open goes when the list read again gives the reason', async ({ page }) => {
    const state = { edit: (b: Record<string, any>) => b };
    await page.clock.install();
    await patchList(page, state);
    await page.goto('/c/atelier/schemas?subject=orders-value');
    await page.getByTestId('schema-level-action').click();
    await expect(page.getByTestId('action-panel')).toBeVisible();
    await page.getByTestId('schema-test-open').click();
    await expect(page.getByTestId('schema-test')).toBeVisible();
    state.edit = (b) => ({ ...b, mode: 'READONLY' });
    // A subject open has no tool of the list: the list is read again by itself.
    await page.clock.runFor(31_000);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('schema-test')).toBeVisible(); // the test stays under READONLY
    state.edit = (b) => ({ ...b, stale_since: Date.now() - 60_000, stale_reason: 'unreachable' });
    await page.clock.runFor(31_000);
    await expect(page.getByTestId('schema-test')).toHaveCount(0);
  });
});

// v34 D5 f35: the gestures of the bar keep two guards of the v33: no write while the list of the registry is not read, none on a subject that is gone.
test.describe('the gestures without the list, and on a subject that is gone', () => {
  const WRITES = ['schema-register-open', 'schema-level-action', 'schema-delete-open'];
  const OF_THE_LIST = ['schemas-new', 'schemas-global-action'];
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
    await expect(page.getByTestId('side-panel')).toContainText('orders-value');
    await expect(page.getByTestId('schemas-error')).toBeVisible();
    for (const id of [...WRITES, 'schema-test-open']) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('schema-register-open').hover();
    await expect(page.getByRole('tooltip')).toContainText('n’est pas lue');
    for (const id of [...WRITES, 'schema-test-open']) await page.getByTestId(id).click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('schema-test')).toHaveCount(0);
    await page.goto('/c/atelier/schemas');
    for (const id of OF_THE_LIST) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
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
    await expect(page.getByTestId('schema-detail').getByTestId('action-panel')).toBeVisible();
    state.gone = true;
    await page.clock.runFor(31_000);
    await expect(page.getByTestId('schema-gone')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    for (const id of ['schema-register-open', 'schema-level-action', 'schema-delete-open', 'schema-test-open']) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId('schema-register-open').hover();
    await expect(page.getByRole('tooltip')).toContainText('n’est plus au registre');
    // What does not depend on the subject stays open.
    await page.getByTestId('schemas-back').click();
    for (const id of OF_THE_LIST) await expect(page.getByTestId(id), id).not.toHaveAttribute('aria-disabled', 'true');
  });
});

// v34 D5 f26, changed with the 0.59: the forms that write stand in the content, as on every other screen; the column is narrower and holds the
// links of the object at its foot, a schema could not be pasted there. The test of a schema stays in the column, beside the drawing that shows
// its answer, and takes the place of the links. Nothing is submitted.
const CONTENT = ['register a version', 'create a subject', 'level of the subject', 'global level', 'delete'];
test.describe('one form stands in the right column, five in the content', () => {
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
          const plan = f.name === 'delete' ? 'plan-schema-delete' : f.name.includes('level') ? 'plan-compat' : 'schema-register-text';
          await expect(page.getByTestId(plan)).toBeVisible();
          if (plan === 'schema-register-text') expect((await page.getByTestId(plan).boundingBox())!.width, 'the width where a schema is pasted').toBeGreaterThan(500);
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
        await wholeInColumn(form.getByTestId('schema-test-text'));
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

  test('the speed of a reader that nobody measured yet is not said to be 0', async ({ page }) => {
    await login(page);
    await page.route('**/schemas/orders-value/usage*', async (route) => {
      const answer = await (await route.fetch()).json();
      for (const r of answer.topics[0].readers) if (r.group === 'billing') Object.assign(r, { rate: 0, rate_unknown: true });
      await route.fulfill({ json: answer });
    });
    await page.goto('/c/schemas30/schemas?subject=orders-value&view=usage');
    const said = (group: string) => page.locator(`[data-testid="schema-flux-flow-link"][data-target="g:${group}"] title`);
    await expect(said('billing')).toHaveText('débit pas mesuré');
    await expect(said('analytics')).toHaveText(/msg\/s lus/);
  });
});

// v34 D5 f33: the criteria of the screen. The silent and the read-only registries are in "the reasons of the page" above, the six forms
// at two sizes in "three forms stand ..."; here, the reader, a past date, the count of commands, the first screen and the zones.
test.describe('the criteria of the schemas screen', () => {
  const WRITES = ['schema-register-open', 'schema-level-action', 'schema-delete-open'];
  const OF_THE_LIST = ['schemas-new', 'schemas-global-action'];
  const SUBJECT = '/c/atelier/schemas?subject=orders-value';

  test('a reader: no write gesture in the bar, the test is offered', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto(SUBJECT);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    await expect(page.getByTestId('schema-test-open')).toBeVisible();
    for (const id of [...WRITES, ...OF_THE_LIST]) await expect(page.getByTestId(id), id).toHaveCount(0);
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
    await page.goto(`/c/atelier/schemas?at=${Date.now() - 120_000}`);
    for (const id of OF_THE_LIST) await expect(page.getByTestId(id), id).toHaveAttribute('aria-disabled', 'true');
  });

  // The model of the other screens: the commands are counted at the address of the screen, nothing chosen.
  test('1440 x 900: 35 commands at most in the first screen, the subjects of the list aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto('/c/atelier/schemas');
    await expect(page.getByTestId('schema-row').first()).toBeVisible();
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      // The lines of the consumer groups that read the topic are data, as those of the list: one more reader is not one more command.
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="schema-row"]') && !e.matches('[data-testid="around"] a.line')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  // Defect of the product, measured 41 commands with a subject open (tabs 4, bar 8, banner 6, list row 7, sub-views 4, history 6, card 6)
  // against 35 at 1440 x 900: a decision that waits for the user; the test keeps it visible.
  test.fixme('1440 x 900: 35 commands at most with a subject open, the subjects of the list aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto(SUBJECT);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="schema-row"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1440 x 900: the head of the subject is in the window, no horizontal scroll at 1280', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto(SUBJECT);
    await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
    const head = (await page.getByTestId('schema-subject').boundingBox())!;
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
    ['SC-4', `${SUBJECT}&view=history`],
    ['SC-5', `${SUBJECT}&view=text&v=2`],
    ['SC-6', `${SUBJECT}&view=full`],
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
    await openPiece(page, 'what');
    const choice = page.getByTestId('messages-schema-context');
    await expect(choice).toBeVisible();
    await expect(page.getByTestId('messages-schemactx-.paris')).toBeVisible();
    await expect(page.getByTestId('messages-schemactx-.reprise-2025')).toBeVisible();
    // Another context in .paris: no identifier 2 or 3 there, so nothing is decoded and the banner says it.
    await openPiece(page, 'what');
    await page.getByTestId('messages-schemactx-.paris').click();
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('message-unknown-in-context').first()).toContainText('.paris');
    // .reprise-2025 has the identifier 3 and not the 2: the messages in the second version decode, the others stay in bytes.
    await openPiece(page, 'what');
    await page.getByTestId('messages-schemactx-.reprise-2025').click();
    await page.getByTestId('messages-read').click();
    const banner = page.getByTestId('message-unknown-in-context');
    await expect(banner.first()).toContainText('Aucun schéma 2 dans .reprise-2025');
    await expect(banner).toHaveCount(1);
    expect(new URL(page.url()).searchParams.get('schema_context')).toBe('.reprise-2025');
    // The default context again: no banner.
    await openPiece(page, 'what');
    await page.getByTestId('messages-schemactx-default').click();
    await page.getByTestId('messages-read').click();
    await expect(banner).toHaveCount(0);
  });

  test('one context only (atelier) and a registry without contexts: nothing is drawn', async ({ page }) => {
    await login(page);
    await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100');
    await openPiece(page, 'what');
    // The panel is drawn with its decoding line: the absence of the choice is that of a panel in the page.
    await expect(page.getByTestId('messages-day')).toBeVisible();
    await expect(page.getByTestId('messages-schema-context')).toHaveCount(0);
  });
});
