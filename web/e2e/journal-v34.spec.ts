import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openMenu, view } from './frame-helpers';
import type { AuditEntry } from '../src/lib/api';

// v34, lot E4a: the journal of audit has a switch of views, the frieze (the one opened) and the table (`as=table`, the screen of v33).
// The answers that matter are posed at fixed dates (`period=other`) or rewritten from the real one; nothing here depends on the hour.
const FROM = 1_700_000_000_000;
const TO = FROM + 3_600_000;
const FIXED = `period=other&from=${FROM}&to=${TO}`;
const SERVICE = 'svc-reconciliation-bancaire-europe-ouest@plateform';
const entry = (id: number, o: Partial<AuditEntry> = {}): AuditEntry => ({ id, ts: FROM + id * 1000, actor: 'alice', action: 'action.topic.create', target: `atelier/topic-${id}`, nature: 'gesture', ...o });

test.beforeEach(async ({ page }) => {
  await login(page);
  // One reading at least in the journal of the cluster, whatever the suite did before.
  expect((await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=0&offset=10&limit=2')).ok()).toBe(true);
});

const pose = (page: Page, items: AuditEntry[]) => page.route('**/api/v1/audit*', (route) => route.fulfill({ json: items }));

test('the frieze is the view opened, the table is as=table with the whole screen of v33, and the switch is on both pages', async ({ page }) => {
  await page.goto('/c/atelier/journal');
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('audit-lanes')).toBeVisible();
  await expect(page.getByTestId('journal')).toHaveCount(0);
  await page.goto('/c/atelier/journal?as=table');
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('journal')).toBeVisible();
  await expect(page.getByTestId('journal-entry').first()).toBeVisible();
  await expect(page.getByTestId('audit-lanes')).toHaveCount(0);
  await page.goto('/audit');
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-lanes')).toBeVisible();
  await expect(page.getByTestId('audit')).toHaveCount(0);
  await view(page, 'audit-view-table');
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('audit')).toBeVisible();
  await expect(page.getByTestId('audit-lanes')).toHaveCount(0);
});

test('the frieze has its lines and its marks, and a filter chosen keeps the view in the address', async ({ page }) => {
  await page.goto('/c/atelier/journal?as=frieze&period=all');
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-lanes')).toBeVisible();
  await expect(page.getByTestId('audit-lane').first()).toBeVisible();
  await expect(page.getByTestId('audit-mark').first()).toBeVisible();
  await page.getByTestId('journal-show-reads').click();
  await expect(page).toHaveURL(/show=reads/);
  await expect(page).toHaveURL(/as=frieze/);
  await expect(page.getByTestId('audit-lanes')).toBeVisible();
  // The chip of the cluster lifted goes to the page of all the clusters, in the same view.
  await page.getByTestId('audit-filter-clear').click();
  await expect(page).toHaveURL(/\/audit\?.*as=frieze/);
});

test('a name of 50 characters is cut in its middle, the whole of it in the title', async ({ page }) => {
  expect(SERVICE).toHaveLength(50);
  await page.route('**/api/v1/audit*', async (route) => {
    const res = await route.fetch();
    const body = ((await res.json()) ?? []) as AuditEntry[];
    await route.fulfill({ response: res, json: body.map((e) => (e.actor ? { ...e, actor: SERVICE } : e)) });
  });
  await page.goto('/c/atelier/journal?as=frieze&period=all');
  const label = page.getByTestId('audit-lane-label').first();
  await expect(label).toHaveAttribute('title', SERVICE);
  await expect(label).toContainText('…');
  expect(((await label.textContent()) ?? '').length).toBeLessThan(SERVICE.length);
});

test('an empty journal has the switch, and the frieze says the emptiness', async ({ page }) => {
  await pose(page, []);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-table')).toBeVisible();
  await expect(page.getByTestId('journal-none-shown')).toBeVisible();
  await expect(page.getByTestId('audit-lanes')).toHaveCount(0);
});

test('the older entries, the next page of the journal, are offered in the frieze too', async ({ page }) => {
  await pose(page, Array.from({ length: 50 }, (_, i) => entry(i + 1)));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-lanes')).toBeVisible();
  await expect(page.getByTestId('audit-mark')).toHaveCount(50);
  await expect(page.getByTestId('journal-more')).toBeVisible();
});

test('an entry in the address alone shows the table, its line marked, and no sheet', async ({ page }) => {
  await pose(page, [entry(7), entry(8)]);
  await page.goto(`/c/atelier/journal?entry=7`);
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('[data-testid="journal-entry"][data-id="7"]')).toBeVisible();
  await expect(page.getByTestId('audit-lanes')).toHaveCount(0);
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
});

// E4a.19: `entry=` with `as=frieze` opens the sheet of the entry and marks its mark; an entry not found says so, with no sheet.
test('an entry read by the API, opened by ?as=frieze&entry=, opens its sheet and marks its mark', async ({ page }) => {
  const list = (await (await page.request.get('/api/v1/audit?cluster=atelier&limit=50')).json()) as AuditEntry[];
  const gesture = list.find((x) => !x.change_id);
  expect(gesture).toBeTruthy();
  await page.goto(`/c/atelier/journal?as=frieze&period=all&entry=${gesture!.id}`);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-sheet')).toBeVisible();
  await expect(page.getByTestId('audit-sheet')).toHaveAttribute('data-key', `g${gesture!.id}`);
  await expect(page.locator('[data-testid="audit-mark"][aria-pressed="true"]')).toHaveCount(1);
  await expect(page.getByTestId('journal-entry-missing')).toHaveCount(0);
});

test('an entry that is not there, in the frieze, says so and opens no sheet', async ({ page }) => {
  await page.goto(`/c/atelier/journal?as=frieze&period=all&entry=999999999`);
  await expect(page.getByTestId('journal-entry-missing')).toBeVisible();
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
});

// E4a.4: the frieze complete (series, unread zone, hatched line, counts, legend).
const change = (id: number, o: Partial<AuditEntry> = {}): AuditEntry =>
  entry(id, { actor: '', action: 'change.replicas_changed', target: `atelier/orders/${id}`, nature: 'change', change_id: `atelier/w/${id}`, job: 48, ...o });
const missing = (clusters: string[]): AuditEntry => entry(900, { actor: '', action: 'scan.missing', target: undefined, nature: undefined, details: { clusters } });

test('a series of 34 changes is one mark that says ×34, and the line counts the 34 entries read', async ({ page }) => {
  await pose(page, Array.from({ length: 34 }, (_, i) => change(i + 1)));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-mark')).toHaveCount(1);
  await expect(page.getByTestId('audit-mark')).toHaveAttribute('data-count', '34');
  await expect(page.getByTestId('audit-mark-count')).toHaveText('×34');
  await expect(page.getByTestId('audit-lane')).toHaveAttribute('data-total', '34');
  await expect(page.getByTestId('audit-lane-tally')).toContainText('34');
  await expect(page.getByTestId('audit-legend')).toBeVisible();
});

test('a cluster whose changes cannot be read has its hatched line, first, and no unread zone without a next page', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-1' }), entry(2, { target: 'atelier/topic-2' }), missing(['ghost-cluster'])]);
  await page.goto(`/audit?as=frieze&${FIXED}`);
  await page.getByTestId('audit-axis-cluster').click();
  const ghost = page.getByTestId('audit-lane').first();
  await expect(ghost).toHaveAttribute('data-key', 'ghost-cluster');
  await expect(ghost).toHaveAttribute('data-hatched', 'true');
  await expect(ghost.getByTestId('audit-lane-blind')).toBeVisible();
  await expect(page.getByTestId('audit-lane')).toHaveCount(2);
  await expect(page.getByTestId('audit-lane').nth(1)).toHaveAttribute('data-hatched', 'false');
  await expect(page.getByTestId('audit-lanes-unread')).toHaveCount(0);
});

test('with pages remaining, the zone before the oldest entry read is hatched as not read yet', async ({ page }) => {
  await pose(page, Array.from({ length: 50 }, (_, i) => entry(i + 1, { ts: FROM + 1_800_000 + i * 1000 })));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-lanes-unread')).toBeVisible();
});

// E4a.5: the axis and the opening of a mark.
test('by object, the lines are the objects; the axis by cluster is offered outside a cluster only', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a' }), entry(2, { target: 'atelier/topic-a' }), entry(3, { target: 'atelier/topic-b' })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-axis-actor')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-axis-cluster')).toHaveCount(0);
  await page.getByTestId('audit-axis-object').click();
  await expect(page.getByTestId('audit-axis-object')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-lane')).toHaveCount(2);
  await expect(page.getByTestId('audit-lane').first()).toHaveAttribute('data-key', /topic-a$/);
  await expect(page.getByTestId('audit-lane').first()).toHaveAttribute('data-total', '2');
  await expect(page).not.toHaveURL(/axis/);
});

test('by cluster, on the page of all the clusters, the lines are the clusters', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a' }), entry(2, { target: 'atelier/topic-b' })]);
  await page.goto(`/audit?as=frieze&${FIXED}`);
  await page.getByTestId('audit-axis-cluster').click();
  await expect(page.getByTestId('audit-lane')).toHaveCount(1);
  await expect(page.getByTestId('audit-lane')).toHaveAttribute('data-key', 'atelier');
  await expect(page.getByTestId('audit-lane')).toHaveAttribute('data-total', '2');
});

test('a mark is a button: click, Enter and Space mark it and leave the address alone', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a' }), entry(2, { target: 'atelier/topic-b', ts: FROM + 1_800_000 })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  const marks = page.getByTestId('audit-mark');
  await expect(marks).toHaveCount(2);
  const url = page.url();
  const first = marks.nth(0);
  const second = marks.nth(1);
  await expect(first).toHaveAttribute('aria-pressed', 'false');
  await first.click();
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  await second.focus();
  await page.keyboard.press('Enter');
  await expect(second).toHaveAttribute('aria-pressed', 'true');
  await expect(first).toHaveAttribute('aria-pressed', 'false');
  await first.focus();
  await page.keyboard.press('Space');
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  await expect(second).toHaveAttribute('aria-pressed', 'false');
  expect(page.url()).toBe(url);
  expect(page.url()).not.toContain('entry=');
});

// E4a.15: the sheet of a mark, in the column on the right, in the frieze only.
const LONG = `orders-${'x'.repeat(193)}`;

test('a mark opens its sheet, the cross closes it, and without a mark opened there is no column', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a', family: 'topics' }), entry(2, { target: 'atelier/topic-b', family: 'topics', ts: FROM + 1_800_000 })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-mark')).toHaveCount(2);
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
  await page.getByTestId('audit-mark').first().click();
  const sheet = page.getByTestId('audit-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet.getByTestId('audit-sheet-nature')).toHaveText('geste');
  await expect(sheet.getByTestId('audit-sheet-who')).toHaveText('alice');
  await expect(sheet.getByTestId('audit-sheet-object')).toContainText('topic-a');
  await expect(sheet.getByTestId('audit-sheet-count')).toHaveCount(0);
  await page.getByTestId('audit-sheet-close').click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByTestId('audit-mark').first()).toHaveAttribute('aria-pressed', 'false');
});

test('the sheet copies the address of its entry, the object keeps its lines, and the sheet has no write gesture', async ({ page }) => {
  await page.addInitScript(() => {
    const copied: string[] = [];
    (window as unknown as { __copied: string[] }).__copied = copied;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (text: string) => void copied.push(text) }, configurable: true });
  });
  await pose(page, [entry(7, { target: 'atelier/topic-a', family: 'topics' })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').first().click();
  await page.getByTestId('audit-sheet-link').click();
  await expect(page.getByTestId('audit-sheet-copied')).toBeVisible();
  const copied = await page.evaluate(() => (window as unknown as { __copied: string[] }).__copied);
  expect(copied).toHaveLength(1);
  const url = new URL(copied[0]);
  expect(url.pathname).toBe('/c/atelier/journal');
  expect(url.searchParams.get('entry')).toBe('7');
  expect(url.searchParams.get('as')).toBe('frieze');
  await expect(page.locator('[data-testid^="journal-restore-"]')).toHaveCount(0);
  await page.getByTestId('audit-sheet').getByTestId('audit-object-filter').click();
  await expect(page).toHaveURL(/object=topic-a/);
});

test('a name of 200 characters stays in the column of the sheet, and its identifiers are single', async ({ page }) => {
  // The real answer, one gesture of it renamed on a topic of 200 characters.
  let key = '';
  await page.route('**/api/v1/audit*', async (route) => {
    const res = await route.fetch();
    const body = ((await res.json()) ?? []) as AuditEntry[];
    const one = body.find((e) => !e.change_id);
    if (one) key = `g${one.id}`;
    await route.fulfill({ response: res, json: body.map((e) => (e === one ? { ...e, nature: 'gesture', family: 'topics', target: `atelier/${LONG}`, action: 'action.topic.create' } : e)) });
  });
  await page.goto('/c/atelier/journal?as=frieze&period=all');
  await expect.poll(() => key).not.toBe('');
  await page.locator(`[data-testid="audit-mark"][data-key="${key}"]`).click();
  const sheet = page.getByTestId('audit-sheet');
  await expect(sheet).toBeVisible();
  // Strict mode: each identifier of the sheet is alone on the page (a second one would fail these locators).
  for (const id of ['audit-sheet-object', 'audit-object-filter', 'audit-object-go', 'audit-sheet-link', 'audit-sheet-close']) {
    await expect(page.getByTestId(id)).toHaveCount(1);
  }
  const box = (await sheet.boundingBox())!;
  const name = (await page.getByTestId('audit-object-filter').boundingBox())!;
  expect(name.x + name.width).toBeLessThanOrEqual(box.x + box.width + 1);
  expect(await sheet.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
});

// E4a.18: a series folded by the server takes the sheet mode of the fold (no line); the 20 first changes unfold in the sheet.
test('a series folded says its number, its job and its link, and unfolds its first 20 changes in the sheet, with no line', async ({ page }) => {
  await pose(page, Array.from({ length: 34 }, (_, i) => change(i + 1)));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').click();
  const fold = page.getByTestId('audit-sheet').getByTestId('audit-sheet-fold');
  await expect(fold).toBeVisible();
  await expect(fold).toHaveAttribute('data-count', '34');
  await expect(fold.getByTestId('audit-fold-count')).toContainText('34');
  await expect(fold.getByTestId('audit-fold-job')).toContainText('48');
  await expect(fold.getByTestId('audit-fold-link')).toHaveAttribute('href', /\/c\/atelier\/moves\?job=48/);
  // Strict mode: nothing of the line of the table, each identifier of the fold alone.
  for (const id of ['audit-fold', 'audit-sheet-item', 'audit-change']) await expect(page.getByTestId(id)).toHaveCount(0);
  await expect(page.locator('tr')).toHaveCount(0);
  for (const id of ['audit-sheet-fold', 'audit-fold-toggle', 'audit-fold-job']) await expect(page.getByTestId(id)).toHaveCount(1);
  await expect(page.getByTestId('audit-sheet-change')).toHaveCount(0);
  await fold.getByTestId('audit-fold-toggle').click();
  await expect(page.getByTestId('audit-sheet-change')).toHaveCount(20);
  await expect(page.getByTestId('audit-fold-more')).toContainText('14');
  await fold.getByTestId('audit-fold-toggle').click();
  await expect(page.getByTestId('audit-sheet-change')).toHaveCount(0);
});

test('the table has no sheet: a mark opened then the table leaves no column', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a', family: 'topics' })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').first().click();
  await expect(page.getByTestId('audit-sheet')).toBeVisible();
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
  await expect(page.getByTestId('journal-entry')).toHaveCount(1);
});

// E4a.16: the entry of a gesture in the sheet (no line, no tools): before and after, refusal, "seen at".
const changes = [{ group: 'g', topic: 'orders', partition: 0, old: 5, new: 9 }];
const reset = (id: number, o: Partial<AuditEntry> = {}) =>
  entry(id, { action: 'action.offsets.reset', target: 'atelier/g', family: 'offsets', details: { changes }, ...o });

test('the sheet of a gesture says its before and after and when the collection saw it, with no line and no restoring', async ({ page }) => {
  await pose(page, [reset(5), change(6, { gesture: 5, ts: FROM + 5_500 })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').first().click();
  const sheet = page.getByTestId('audit-sheet');
  await expect(sheet.getByTestId('audit-sheet-entry')).toBeVisible();
  await expect(sheet.getByTestId('audit-sheet-entry')).toContainText('Repositionnement d’offsets');
  await expect(sheet.getByTestId('audit-sheet-entry').getByTestId('plan-changes')).toBeVisible();
  await expect(sheet.getByTestId('audit-seen')).toContainText('constaté à');
  // Strict mode, the sheet open: none of the identifiers of a line of the table, and each of the sheet alone.
  for (const id of ['journal-entry', 'audit-entry']) await expect(page.getByTestId(id)).toHaveCount(0);
  await expect(page.locator('[data-testid^="journal-restore-"]')).toHaveCount(0);
  for (const id of ['audit-sheet-entry', 'audit-seen', 'audit-sheet-who']) await expect(page.getByTestId(id)).toHaveCount(1);
});

test('the sheet of a refused gesture says the refusal in the column', async ({ page }) => {
  await pose(page, [reset(8, { action: 'action.failed.offsets.reset', details: { changes, error: 'boom' } })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').first().click();
  const sheet = page.getByTestId('audit-sheet');
  await expect(sheet.getByTestId('journal-failed')).toHaveText('Échec');
  await expect(sheet.getByTestId('journal-error')).toContainText('boom');
  await expect(page.getByTestId('journal-entry')).toHaveCount(0);
  await expect(page.locator('[data-testid^="journal-restore-"]')).toHaveCount(0);
});

// E4a.17: a change seen by the collection, in the sheet: no line, the author said as in the table.
test('the sheet of a change with no known author says so, and of one that Kafka made says "by Kafka"', async ({ page }) => {
  await pose(page, [change(1, { action: 'change.partitions_changed', job: undefined }), change(2, { action: 'change.partitions_changed', job: undefined, ts: FROM + 1_800_000, details: { by: 'kafka' } })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-mark')).toHaveCount(2);
  await page.locator('[data-testid="audit-mark"][data-key="atelier/w/1"]').click();
  const sheet = page.getByTestId('audit-sheet');
  await expect(sheet.getByTestId('audit-sheet-change')).toBeVisible();
  await expect(sheet.getByTestId('audit-change-unknown')).toBeVisible();
  await expect(page.getByTestId('audit-change')).toHaveCount(0);
  await page.locator('[data-testid="audit-mark"][data-key="atelier/w/2"]').click();
  await expect(sheet.getByTestId('audit-change-kafka')).toBeVisible();
  await expect(sheet.getByTestId('audit-change-unknown')).toHaveCount(0);
  await expect(page.getByTestId('audit-sheet-change')).toHaveCount(1);
});

// E4a.20: the shortcuts of the sheet of a gesture, in its menu (« In this screen » for "Restaurer…", « Open » for the others). "Restaurer…" is a link to the marked line of the table, never a button that writes.
const writes = (page: Page) => {
  const sent: string[] = [];
  page.on('request', (r) => {
    if (!['GET', 'HEAD', 'OPTIONS'].includes(r.method())) sent.push(`${r.method()} ${r.url()}`);
  });
  return sent;
};

test('the sheet of a restorable gesture leads to its line of the table by a link: no panel, no write', async ({ page }) => {
  await pose(page, [reset(5), entry(6)]);
  const sent = writes(page);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.locator('[data-testid="audit-mark"][data-key="g5"]').click();
  const sheet = page.getByTestId('audit-sheet');
  await openMenu(sheet);
  await expect(sheet.getByTestId('audit-sheet-events')).toHaveAttribute('href', `/c/atelier/events?at=${FROM + 5000}`);
  await expect(sheet.getByTestId('audit-sheet-approvals')).toHaveCount(0);
  const link = sheet.getByTestId('audit-sheet-restore');
  expect(await link.evaluate((el) => el.tagName)).toBe('A');
  await link.click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page).toHaveURL(/entry=5/);
  await expect(page).toHaveURL(/period=other/);
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('[data-testid="journal-entry"][data-id="5"]')).toBeVisible();
  await expect(page.getByTestId('journal-restore-5')).toHaveCount(1);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
  expect(sent).toEqual([]);
});

test('no link to restoring for a gesture that cannot be restored', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a', family: 'topics' })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').first().click();
  await openMenu(page.getByTestId('audit-sheet'));
  await expect(page.getByTestId('audit-sheet-events')).toBeVisible();
  await expect(page.getByTestId('audit-sheet-restore')).toHaveCount(0);
});

test('the approvals shortcut is there for an approval.* entry only', async ({ page }) => {
  await pose(page, [entry(3, { action: 'approval.request', target: 'atelier/g', family: 'approvals', details: { kind: 'offsets.reset', id: 42 } }), reset(5)]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.locator('[data-testid="audit-mark"][data-key="g3"]').click();
  await openMenu(page.getByTestId('audit-sheet'));
  await expect(page.getByTestId('audit-sheet-approvals')).toHaveAttribute('href', '/c/atelier/approvals?approval=42');
  await expect(page.getByTestId('audit-sheet-restore')).toHaveCount(0);
  await page.locator('[data-testid="audit-mark"][data-key="g5"]').click();
  await expect(page.getByTestId('audit-sheet-restore')).toHaveCount(1);
  await expect(page.getByTestId('audit-sheet-approvals')).toHaveCount(0);
});

// E4a.21: the view opened is the frieze; an unknown `as` is the frieze; changing the view neither closes nor runs anything.
test('an unknown value of as shows the frieze', async ({ page }) => {
  await pose(page, [reset(5)]);
  await page.goto(`/c/atelier/journal?as=zzz&${FIXED}`);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('audit-lanes')).toBeVisible();
  await expect(page.getByTestId('journal-entry')).toHaveCount(0);
});

test('the panel of restoring exists in the table only: the frieze shows none, the table asks the reading again, and nothing is written', async ({ page }) => {
  const started = entry(7002, { action: 'action.started.group.delete', target: 'atelier/old-g', family: 'groups', details: { state: 'started', changes: [{ group: 'old-g', topic: 'orders', partition: 0, old: 12, new: -1 }], after: { group: 'old-g', state: 'Empty', topics: [], positions: 1 } } });
  await pose(page, [started]);
  const sent: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && /\/actions(\/|$|\?)/.test(r.url()) && !r.url().includes('/actions/plan')) sent.push(r.url());
  });
  await page.goto(`/c/atelier/journal?as=table&${FIXED}`);
  await page.getByTestId('journal-restore-7002').click();
  await expect(page.getByTestId('journal-started-confirm')).toBeVisible();
  await page.getByTestId('journal-started-ack').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await view(page, 'audit-view-frieze');
  await expect(page.getByTestId('audit-lanes')).toBeVisible();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('journal-started-confirm')).toHaveCount(0);
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('journal-entry')).toHaveCount(1);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  // E4a.23: the panel did not survive the round trip: the line offers its button again, nothing is armed (the ack is asked again by a click).
  await expect(page.getByTestId('journal-started-confirm')).toHaveCount(0);
  await expect(page.getByTestId('journal-restore-7002')).toBeVisible();
  await page.getByTestId('journal-restore-7002').click();
  await expect(page.getByTestId('journal-started-confirm')).toBeVisible();
  expect(sent).toEqual([]);
});

// E4a.20: the sheet of a gesture of a reader has the events shortcut and no link to restoring.
test('a reader has the events shortcut in the sheet of their own gesture, and no link to restoring', async ({ page }) => {
  await page.locator('header details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await login(page, 'lecteur');
  await page.route('**/api/v1/audit/mine*', (route) => route.fulfill({ json: [reset(5, { actor: 'lecteur' })] }));
  await page.goto(`/audit?mine=1&as=frieze&${FIXED}`);
  await page.locator('[data-testid="audit-mark"][data-key="g5"]').click();
  await openMenu(page.getByTestId('audit-sheet'));
  await expect(page.getByTestId('audit-sheet-events')).toBeVisible();
  await expect(page.getByTestId('audit-sheet-restore')).toHaveCount(0);
});

// E4a.23a: the address and the state that survives a change of view.
const actionWrites = (page: Page) => {
  const sent: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && /\/actions(\/|$|\?)/.test(r.url()) && !r.url().includes('/actions/plan')) sent.push(r.url());
  });
  return sent;
};

test('a filter chosen on the implicit table (entry= alone) keeps the table in the address', async ({ page }) => {
  await pose(page, [entry(7), entry(8)]);
  await page.goto(`/c/atelier/journal?entry=7&${FIXED}`);
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('journal-show-reads').click();
  await expect(page).toHaveURL(/show=reads/);
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-lanes')).toHaveCount(0);
});

test('a panel of restoring does not survive a round trip by the frieze, and the link of a sheet arrives on its line with no panel armed', async ({ page }) => {
  await pose(page, [reset(5), reset(6)]);
  const sent = actionWrites(page);
  await page.goto(`/c/atelier/journal?as=table&${FIXED}`);
  await page.getByTestId('journal-restore-6').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await view(page, 'audit-view-frieze');
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('journal-restore-6')).toBeVisible();
  await expect(page.getByTestId('journal-restore-5')).toBeVisible();
  // Panel on 6, the frieze, the sheet of 5, the link "Restaurer": the line 5 is marked and no panel is armed (6 neither).
  await page.getByTestId('journal-restore-6').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await view(page, 'audit-view-frieze');
  await page.locator('[data-testid="audit-mark"][data-key="g5"]').click();
  await openMenu(page.getByTestId('audit-sheet'));
  await page.getByTestId('audit-sheet-restore').click();
  await expect(page).toHaveURL(/entry=5/);
  await expect(page.locator('tr.wanted[data-id="5"]')).toBeVisible();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  expect(sent).toEqual([]);
});

test('from the table with entry=5, the switch to the frieze opens the sheet of 5', async ({ page }) => {
  await pose(page, [entry(5), entry(6)]);
  await page.goto(`/c/atelier/journal?as=table&entry=5&${FIXED}`);
  await expect(page.locator('tr.wanted[data-id="5"]')).toBeVisible();
  await view(page, 'audit-view-frieze');
  await expect(page.getByTestId('audit-sheet')).toHaveAttribute('data-key', 'g5');
  await expect(page.locator('[data-testid="audit-mark"][aria-pressed="true"]')).toHaveCount(1);
});

test('from the frieze with the sheet of 9 opened, the switch to the table marks the line 9, not an older entry', async ({ page }) => {
  await pose(page, [entry(8), entry(9)]);
  await page.goto(`/c/atelier/journal?as=frieze&entry=8&${FIXED}`);
  await expect(page.getByTestId('audit-sheet')).toHaveAttribute('data-key', 'g8');
  await page.locator('[data-testid="audit-mark"][data-key="g9"]').click();
  await expect(page.getByTestId('audit-sheet')).toHaveAttribute('data-key', 'g9');
  await view(page, 'audit-view-table');
  await expect(page).toHaveURL(/entry=9/);
  await expect(page).not.toHaveURL(/entry=8/);
  await expect(page.locator('tr.wanted[data-id="9"]')).toBeVisible();
  await expect(page.locator('tr.wanted')).toHaveCount(1);
});

test('a sheet whose entry leaves the reading is closed for good: it does not come back with the entry', async ({ page }) => {
  let list = [entry(1), entry(2)];
  await page.route('**/api/v1/audit*', (route) => route.fulfill({ json: list }));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.locator('[data-testid="audit-mark"][data-key="g1"]').click();
  await expect(page.getByTestId('audit-sheet')).toBeVisible();
  list = [entry(2)];
  await page.getByTestId('journal-show-reads').click();
  await expect(page.getByTestId('audit-mark')).toHaveCount(1);
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
  list = [entry(1), entry(2)];
  await page.getByTestId('journal-show-all').click();
  await expect(page.getByTestId('audit-mark')).toHaveCount(2);
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
  await expect(page.locator('[data-testid="audit-mark"][aria-pressed="true"]')).toHaveCount(0);
});

// E4a.23b: the sheet.
test('the link copied keeps the access of the address (mine), and a change seen or a series has none', async ({ page }) => {
  await page.addInitScript(() => {
    const copied: string[] = [];
    (window as unknown as { __copied: string[] }).__copied = copied;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (text: string) => void copied.push(text) }, configurable: true });
  });
  await page.route('**/api/v1/audit/mine*', (route) => route.fulfill({ json: [reset(5)] }));
  await page.goto(`/audit?mine=1&as=frieze&${FIXED}`);
  await page.locator('[data-testid="audit-mark"][data-key="g5"]').click();
  await page.getByTestId('audit-sheet-link').click();
  await expect(page.getByTestId('audit-sheet-copied')).toBeVisible();
  const copied = await page.evaluate(() => (window as unknown as { __copied: string[] }).__copied);
  const url = new URL(copied[0]);
  expect(url.pathname).toBe('/audit');
  expect(url.searchParams.get('mine')).toBe('1');
  expect(url.searchParams.get('entry')).toBe('5');
  await page.unroute('**/api/v1/audit/mine*');
  await pose(page, [change(1, { action: 'change.partitions_changed', job: undefined })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').click();
  await expect(page.getByTestId('audit-sheet')).toBeVisible();
  await expect(page.getByTestId('audit-sheet-link')).toHaveCount(0);
  await pose(page, Array.from({ length: 34 }, (_, i) => change(i + 1)));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.getByTestId('audit-mark').click();
  await expect(page.getByTestId('audit-sheet-fold')).toBeVisible();
  await expect(page.getByTestId('audit-sheet-link')).toHaveCount(0);
});

test('"Lien copié" does not pass from a sheet to the next', async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(navigator, 'clipboard', { value: { writeText: async () => undefined }, configurable: true }));
  await pose(page, [entry(1, { target: 'atelier/topic-a', family: 'topics' }), entry(2, { target: 'atelier/topic-b', family: 'topics', ts: FROM + 1_800_000 })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.locator('[data-testid="audit-mark"][data-key="g1"]').click();
  await page.getByTestId('audit-sheet-link').click();
  await expect(page.getByTestId('audit-sheet-copied')).toBeVisible();
  await page.locator('[data-testid="audit-mark"][data-key="g2"]').click();
  await expect(page.getByTestId('audit-sheet')).toHaveAttribute('data-key', 'g2');
  await expect(page.getByTestId('audit-sheet-copied')).toHaveCount(0);
});

test('the sheet takes the focus when it opens, Escape and the cross close it, and the focus goes back to its mark', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a', family: 'topics' }), entry(2, { target: 'atelier/topic-b', family: 'topics', ts: FROM + 1_800_000 })]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  const mark = page.locator('[data-testid="audit-mark"][data-key="g1"]');
  await mark.click();
  const sheet = page.getByTestId('audit-sheet');
  await expect(sheet).toBeFocused();
  await expect(sheet).toHaveAttribute('tabindex', '-1');
  await page.keyboard.press('Escape');
  await expect(sheet).toHaveCount(0);
  await expect(mark).toBeFocused();
  await mark.click();
  await expect(sheet).toBeFocused();
  await page.getByTestId('audit-sheet-close').click();
  await expect(sheet).toHaveCount(0);
  await expect(mark).toBeFocused();
});

test('the nature is one choice of the line « Filtrer »: its token says it, removing it lifts it, and two natures do not add up', async ({ page }) => {
  await pose(page, [entry(7), entry(8)]);
  await page.goto(`/c/atelier/journal?${FIXED}`);
  await expect(page.getByTestId('audit-nature-reads-retirer')).toHaveCount(0);
  await page.getByTestId('filter-drawer-open').click();
  await page.getByTestId('audit-nature-reads').click();
  await expect(page).toHaveURL(/show=reads/);
  await expect(page.getByTestId('audit-nature-reads-retirer')).toBeVisible();
  await page.getByTestId('audit-nature-denied').click();
  await expect(page).toHaveURL(/show=denied/);
  await expect(page).not.toHaveURL(/show=reads/);
  await expect(page.getByTestId('audit-nature-denied-retirer')).toBeVisible();
  await expect(page.getByTestId('audit-nature-reads-retirer')).toHaveCount(0);
  await page.getByTestId('audit-nature-denied-retirer').click();
  await expect(page).not.toHaveURL(/show=/);
  await expect(page.getByTestId('audit-nature-denied-retirer')).toHaveCount(0);
});

// The summary of the journal, shared out (E4b.6, E4b.7). The counts are posed at fixed dates: nothing here depends on the hour.
const WIDTH = 600_000;
const COLUMN = Math.floor((FROM + 1_800_000) / WIDTH) * WIDTH;
const summary = {
  from: FROM,
  to: TO,
  days: 365,
  clamped: false,
  counts: true,
  total: 2,
  natures: { gesture: 2 },
  families: {},
  actors: [{ name: 'alice', count: 2 }],
  clusters: [{ name: 'atelier', count: 2 }],
  width: WIDTH,
  offset: 0,
  columns: [{ start: COLUMN, total: 2, natures: { gesture: 2 } }],
  retention: { gestures: { days: 365 }, changes: [] },
};
const poseSummary = (page: Page) => page.route('**/api/v1/audit/summary*', (route) => route.fulfill({ json: summary }));

test('the bars « Qui » and « Où » are in the column on the right while no sheet is opened, and give it back to the sheet', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a' }), entry(2, { target: 'atelier/topic-b', ts: FROM + 1_800_000 })]);
  await poseSummary(page);
  await page.goto(`/audit?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-mark')).toHaveCount(2);
  // One carrier each: the strip and the counts are in the frieze, the bars and the retention on the right.
  await expect(page.getByTestId('audit-summary')).toHaveCount(1);
  await expect(page.getByTestId('audit-frise')).toHaveCount(1);
  await expect(page.getByTestId('audit-bars-who')).toHaveCount(1);
  await expect(page.getByTestId('audit-bars-where')).toHaveCount(1);
  await expect(page.getByTestId('audit-retention')).toHaveCount(1);
  await expect(page.getByTestId('side-detail').getByTestId('audit-bar-who')).toHaveCount(1);
  await page.getByTestId('audit-mark').first().click();
  await expect(page.getByTestId('audit-sheet')).toBeVisible();
  await expect(page.getByTestId('audit-bars-who')).toHaveCount(0);
  await expect(page.getByTestId('audit-bars-where')).toHaveCount(0);
  await expect(page.getByTestId('audit-retention')).toHaveCount(0);
  await expect(page.getByTestId('audit-summary')).toHaveCount(1);
  await page.getByTestId('audit-sheet-close').click();
  await expect(page.getByTestId('audit-bars-who')).toHaveCount(1);
  await expect(page.getByTestId('audit-bars-where')).toHaveCount(1);
  await expect(page.getByTestId('audit-retention')).toHaveCount(1);
});

test('the name of an author and « vous » are two words in the bar « Qui »', async ({ page }) => {
  const me = await (await page.request.get('/api/v1/session')).json();
  const name: string = me.user;
  await pose(page, [entry(1, { actor: name })]);
  await page.route('**/api/v1/audit/summary*', (route) => route.fulfill({ json: { ...summary, actors: [{ name, count: 2 }] } }));
  await page.goto(`/audit?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-bar-who').first().locator('button.pick')).toHaveText(`${name} vous`);
});

test('the strip of time is the head of the frieze, on its abscissa: the column of an hour and a mark of that hour overlap', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a' }), entry(2, { target: 'atelier/topic-b', ts: FROM + 1_800_000 })]);
  await poseSummary(page);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  const mark = page.locator('[data-testid="audit-mark"][data-key="g2"]');
  const col = page.locator(`[data-testid="audit-col"][data-start="${COLUMN}"]`);
  await expect(mark).toBeVisible();
  await expect(col).toBeVisible();
  await expect(page.getByTestId('audit-histo').getByTestId('audit-frise')).toHaveCount(1);
  const m = (await mark.boundingBox())!;
  const c = (await col.boundingBox())!;
  const centre = m.x + m.width / 2;
  expect(centre).toBeGreaterThanOrEqual(c.x - 1);
  expect(centre).toBeLessThanOrEqual(c.x + c.width + 1);
  // In the table the strip stays above it, in the page.
  await page.goto(`/c/atelier/journal?as=table&${FIXED}`);
  await expect(page.getByTestId('audit-frise')).toHaveCount(1);
  await expect(page.getByTestId('audit-histo')).toHaveCount(0);
});

// E4b.8: title and bar. « Mes actions » and « Tous mes clusters » are links of the bar; none of them writes.
const overflowOf = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test('a reader refused has « Mes actions » in the bar, and the way to it leads to their own gestures', async ({ page }) => {
  await page.locator('header details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await login(page, 'lecteur');
  await page.goto('/c/atelier/journal');
  await expect(page.getByTestId('journal-denied')).toBeVisible();
  const bar = page.getByTestId('action-bar');
  await expect(bar.getByTestId('audit-to-mine')).toHaveAttribute('href', '/audit?mine=1');
  await expect(bar.getByTestId('audit-all-clusters')).toHaveCount(0);
  await expect(page.getByTestId('audit-back')).toHaveCount(0);
  await expect(bar.getByTestId('export-button')).toHaveCount(0);
  await bar.getByTestId('audit-to-mine').click();
  await expect(page).toHaveURL(/\/audit\?mine=1$/);
  await expect(page.getByTestId('audit-mine-chip')).toBeVisible();
  // « Mes actions » is not offered from itself; the page of all the clusters is, for whoever operates one: a reader operates none.
  await expect(page.getByTestId('audit-to-mine')).toHaveCount(0);
  await expect(page.getByTestId('audit-all-clusters')).toHaveCount(0);
});

test('the journal of an access has « Retour » and « Tous mes clusters » in the bar, not « Mes actions »; the page of a cluster has both links of the bar', async ({ page }) => {
  await pose(page, []);
  await poseSummary(page);
  await page.goto(`/audit?platform=agent-entreprise&${FIXED}`);
  const bar = page.getByTestId('action-bar');
  await expect(bar.getByTestId('audit-back')).toBeVisible();
  await expect(bar.getByTestId('audit-all-clusters')).toBeVisible();
  await expect(page.getByTestId('audit-to-mine')).toHaveCount(0);
  await page.goto(`/c/atelier/journal?${FIXED}&as=table`);
  await expect(page.getByTestId('audit-to-mine')).toHaveAttribute('href', '/audit?mine=1');
  const all = page.getByTestId('audit-all-clusters');
  await expect(all).toHaveAttribute('href', new RegExp(`^/audit\\?.*as=table`));
  await expect(page.getByTestId('audit-back')).toHaveCount(0);
  await page.goto('/audit?mine=1');
  await expect(page.getByTestId('audit-all-clusters')).toHaveAttribute('href', '/audit');
  await expect(page.getByTestId('audit-to-mine')).toHaveCount(0);
  await page.goto('/audit');
  await expect(page.getByTestId('audit-to-mine')).toBeVisible();
  await expect(page.getByTestId('audit-all-clusters')).toHaveCount(0);
});

test('a name of 90 characters in the chip of an access pushes nothing: the page does not overflow and the bar stays in the window', async ({ page }) => {
  const long = 'agent-reconciliation-bancaire-europe-ouest-'.repeat(2) + 'x'.repeat(4);
  await pose(page, []);
  await poseSummary(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`/audit?platform=${long}&${FIXED}`);
  await expect(page.getByTestId('audit-filter-platform')).toContainText(long);
  expect(await overflowOf(page), 'the chip pushes the page').toBeLessThanOrEqual(0);
  const back = (await page.getByTestId('audit-all-clusters').boundingBox())!;
  expect(back.x + back.width, 'right edge of the bar').toBeLessThanOrEqual(1280);
});

// E4b.9: the state of the screen and « Que faire ? ». Fixed dates, fixed counts, nothing of the hour.
const pill = (page: Page) => page.getByTestId('state-pill');
const advice = async (page: Page) => {
  await page.getByTestId('side-todo').getByRole('button').first().click();
};
const refused = { ...summary, total: 7, natures: { gesture: 2, denied: 3, change: 2 }, columns: [{ start: COLUMN, total: 7, natures: { gesture: 2, denied: 3, change: 2 } }] };

test('refusals and changes with no author: the pill is red, « Que faire ? » says both and each link poses its filter', async ({ page }) => {
  await pose(page, [entry(1), change(2, { action: 'change.partitions_changed', job: undefined, ts: FROM + 1_800_000 }), change(3, { action: 'change.partitions_changed', job: undefined, ts: FROM + 1_900_000 })]);
  await page.route('**/api/v1/audit/summary*', (route) => route.fulfill({ json: refused }));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(pill(page)).toHaveAttribute('data-niveau', 'bad');
  await expect(pill(page)).toContainText('3 refus');
  await advice(page);
  await expect(page.getByTestId('audit-advice-denied')).toContainText('3 refus');
  await expect(page.getByTestId('audit-advice-noauthor')).toContainText('2 changements sans auteur parmi les lignes lues');
  await expect(page.getByTestId('audit-advice-denied-link')).toHaveAttribute('href', /show=denied/);
  await expect(page.getByTestId('audit-advice-noauthor-link')).toHaveAttribute('href', /(?=.*show=changes)(?=.*actor=unknown)/);
  await page.getByTestId('audit-advice-noauthor-link').click();
  await expect(page).toHaveURL(/show=changes/);
  await expect(page).toHaveURL(/actor=unknown/);
  await expect(page).toHaveURL(/as=frieze/);
});

test('nothing unusual, and an empty journal: the pill is green and « Que faire ? » has nothing to say', async ({ page }) => {
  await pose(page, [entry(1)]);
  await poseSummary(page);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(pill(page)).toHaveAttribute('data-niveau', 'ok');
  await expect(pill(page)).toContainText('Rien d’inhabituel');
  await expect(page.getByTestId('side-todo')).toHaveCount(0);
  await pose(page, []);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('journal-none-shown')).toBeVisible();
  await expect(pill(page)).toHaveAttribute('data-niveau', 'ok');
  await expect(page.getByTestId('side-todo')).toHaveCount(0);
});

test('a reading that fails says so in the pill and keeps the way to try again; a refused page says it too', async ({ page }) => {
  await page.route('**/api/v1/audit*', (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await expect(page.getByTestId('audit-failed')).toBeVisible();
  await expect(pill(page)).toHaveAttribute('data-niveau', 'bad');
  await expect(pill(page)).toContainText('Lecture en échec');
  await expect(page.getByTestId('audit-retry')).toBeVisible();
  await page.unroute('**/api/v1/audit*');
  await page.locator('header details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await login(page, 'lecteur');
  await page.goto('/c/atelier/journal');
  await expect(page.getByTestId('journal-denied')).toBeVisible();
  await expect(pill(page)).toHaveAttribute('data-niveau', 'warn');
  await expect(pill(page)).toContainText('Réservé aux opérateurs');
});

for (const [w, h] of [[1440, 900], [1280, 900]]) {
  test(`${w} x ${h}: at most 35 commands in the screen, the bar and the band in the first screen, the bar on one line, nothing overflows`, async ({ page }) => {
    await pose(page, [entry(1), entry(2, { ts: FROM + 1_800_000 })]);
    await poseSummary(page);
    await page.setViewportSize({ width: w, height: h });
    await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
    await expect(page.getByTestId('audit-mark')).toHaveCount(2);
    const n = await page.getByTestId('screen').locator('button:visible, a:visible, input:visible, select:visible').count();
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
    const bar = (await page.getByTestId('action-bar').boundingBox())!;
    expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(h);
    const band = (await page.getByTestId('audit-indicators').boundingBox())!;
    expect(band.y, 'top of the band').toBeLessThan(h);
    const spread = await page.getByTestId('action-bar').evaluate((el) => {
      const c = [...el.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
      return c.length ? Math.max(...c) - Math.min(...c) : 0;
    });
    expect(spread, 'vertical spread of the bar').toBeLessThanOrEqual(4);
    expect(await overflowOf(page), 'overflow').toBeLessThanOrEqual(0);
  });
}

// Escape in the menu of the sheet of a gesture closes the menu only: the sheet stays.
test('Escape in the open menu of the sheet closes the menu and leaves the sheet in place', async ({ page }) => {
  await pose(page, [reset(5), entry(6)]);
  await page.goto(`/c/atelier/journal?as=frieze&${FIXED}`);
  await page.locator('[data-testid="audit-mark"][data-key="g5"]').click();
  const sheet = page.getByTestId('audit-sheet');
  await openMenu(sheet);
  await page.keyboard.press('Escape');
  await expect(sheet.locator('[role="menu"]:popover-open')).toHaveCount(0);
  await expect(sheet).toBeVisible();
  await expect(sheet).toHaveAttribute('data-key', 'g5');
});
