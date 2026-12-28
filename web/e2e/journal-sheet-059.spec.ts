import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { view } from './frame-helpers';
import type { AuditEntry } from '../src/lib/api';

// The gesture chosen on the drawing of the journal of a cluster, told in the column on the right, and what it becomes on the table.
// The answers that matter are posed at fixed dates; nothing here depends on the hour.
const FROM = 1_700_000_000_000;
const TO = FROM + 3_600_000;
const FIXED = `period=other&from=${FROM}&to=${TO}`;
const entry = (id: number, o: Partial<AuditEntry> = {}): AuditEntry => ({ id, ts: FROM + id * 1000, actor: 'alice', action: 'action.topic.create', target: `atelier/topic-${id}`, nature: 'gesture', ...o });

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** One journal for every reading of it: the lines of the table, the rows of the drawing and the entry chosen. As the server does, the
 *  drawing draws no change that a gesture or a job explains. `list` may be a function, for a journal that changes. */
async function pose(page: Page, list: AuditEntry[] | (() => AuditEntry[])) {
  const items = () => (typeof list === 'function' ? list() : list);
  const bare = (target = '') => target.replace(/^atelier\//, '');
  await page.route(/\/api\/v1\/audit(\?|$)/, (route) => route.fulfill({ json: items() }));
  await page.route(/\/chronicle\/gestures(\?|$)/, (route) => {
    const drawn = items().filter((e) => !e.change_id || (!e.gesture && !e.job));
    const marks = drawn.map((e) => e.change_id
      ? { id: 0, change_id: e.change_id, ts: e.ts, actor: '', action: e.action.replace(/^change\./, ''), target: bare(e.target), nature: 'change' }
      : { id: e.id, ts: e.ts, actor: e.actor, action: e.action, target: bare(e.target), nature: e.action.startsWith('action.failed.') ? 'failed' : 'gesture' });
    const rows = [...new Set(marks.map((m) => m.actor))].map((actor) => {
      const own = marks.filter((m) => m.actor === actor);
      return { key: actor || 'outside', kind: actor ? 'person' : 'outside', total: own.length, denied: 0, failed: 0, cells: [], items: own };
    });
    const count = (nature: string) => marks.filter((m) => m.nature === nature).length;
    return route.fulfill({ json: { from: FROM, to: TO, step_ms: 15_000, total: marks.length, natures: { gesture: count('gesture'), failed: count('failed'), change: count('change') }, people: rows.filter((r) => r.kind === 'person').length, rows } });
  });
  const one = (url: string) => items().find((e) => !e.change_id && e.id === Number(new URL(url).pathname.split('/').pop()));
  const result = (e?: AuditEntry) => (e?.action.startsWith('action.failed.') ? 'failed' : 'done');
  await page.route(/\/chronicle\/gestures\/\d+/, (route) => {
    const e = one(route.request().url());
    const seen = items().filter((c) => c.change_id && c.gesture === e?.id);
    return e ? route.fulfill({ json: { entry: e, result: result(e), effects: seen.map((c) => ({ ts: c.ts, type: c.action.replace(/^change\./, ''), severity: 'info', subject: 'orders' })) } }) : route.fulfill({ status: 404, json: {} });
  });
  await page.route(/\/api\/v1\/audit\/gestures\/\d+/, (route) => {
    const e = one(route.request().url());
    return e ? route.fulfill({ json: { entry: e, result: result(e) } }) : route.fulfill({ status: 404, json: {} });
  });
}

const DRAWN = `/c/atelier/journal?${FIXED}`;
const TABLE = `/c/atelier/journal?as=table&${FIXED}`;
const marks = (page: Page) => page.getByTestId('lane-mark');
const mark = (page: Page, id: number | string) => page.locator(`[data-testid="lane-mark"][data-id="gesture:${id}"]`);
const pressed = (page: Page) => page.locator('[data-testid="lane-mark"][aria-pressed="true"]');
/** The column of the drawing, its gesture chosen. */
const sheetOf = (page: Page) => page.getByTestId('object-detail').filter({ has: page.getByTestId('journal-picked') }).locator('xpath=..');
const picked = (page: Page) => page.getByTestId('journal-picked');
const row = (page: Page, id: number) => page.locator(`[data-testid="journal-entry"][data-id="${id}"]`);
const selected = (page: Page) => page.locator('[data-testid="journal-entry"][aria-selected="true"]');
const clipboard = (page: Page) =>
  page.addInitScript(() => {
    const copied: string[] = [];
    (window as unknown as { __copied: string[] }).__copied = copied;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (text: string) => void copied.push(text) }, configurable: true });
  });
const copiedOf = (page: Page) => page.evaluate(() => (window as unknown as { __copied: string[] }).__copied);

const change = (id: number, o: Partial<AuditEntry> = {}): AuditEntry =>
  entry(id, { actor: '', action: 'change.replicas_changed', target: `atelier/orders/${id}`, nature: 'change', change_id: `atelier/w/${id}`, job: 48, ...o });

const LONG = `orders-${'x'.repeat(193)}`;
const two = () => [entry(1, { target: 'atelier/topic-a', family: 'topics' }), entry(2, { target: 'atelier/topic-b', family: 'topics', ts: FROM + 1_800_000 })];

test('a mark opens its sheet, a second click keeps it, Escape closes it, and without a mark opened there is no column', async ({ page }) => {
  await pose(page, two());
  await page.goto(DRAWN);
  await expect(marks(page)).toHaveCount(2);
  await expect(page.getByTestId('object-detail')).toHaveCount(0);
  await expect(mark(page, 1)).toHaveAttribute('data-tone', 'person');
  await mark(page, 1).click();
  await expect(picked(page)).toBeVisible();
  const sheet = page.getByTestId('object-detail');
  await expect(sheet).toContainText('alice');
  await expect(sheet).toContainText('topic-a');
  await expect(sheet).toContainText('réussi');
  // As everywhere: a second click never takes the choice back.
  await mark(page, 1).click();
  await expect(picked(page)).toBeVisible();
  await expect(mark(page, 1)).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await expect(picked(page)).toHaveCount(0);
  await expect(mark(page, 1)).toHaveAttribute('aria-pressed', 'false');
});

test('the sheet copies the address of its entry, the object keeps its lines, and the sheet has no write gesture', async ({ page }) => {
  await clipboard(page);
  await pose(page, [entry(7, { target: 'atelier/topic-a', family: 'topics' })]);
  await page.goto(DRAWN);
  await mark(page, 7).click();
  await page.getByTestId('journal-picked-copy').click();
  await expect(sheetOf(page).getByRole('status')).toHaveText('Lien copié');
  const copied = await copiedOf(page);
  expect(copied).toHaveLength(1);
  const url = new URL(copied[0]);
  expect(url.pathname).toBe('/c/atelier/journal');
  expect(url.searchParams.get('entry')).toBe('7');
  expect(url.searchParams.get('at')).toBe(String(TO));
  await expect(page.locator('[data-testid^="journal-restore-"]')).toHaveCount(0);
  await page.getByTestId('journal-picked-object').click();
  await expect(page).toHaveURL(/object=topic-a/);
});

test('a name of 200 characters stays in the column of the sheet, and its identifiers are single', async ({ page }) => {
  await pose(page, [entry(1, { target: `atelier/${LONG}`, family: 'topics' })]);
  await page.goto(DRAWN);
  await mark(page, 1).click();
  const sheet = page.getByTestId('object-detail');
  await expect(sheet).toBeVisible();
  for (const id of ['journal-picked', 'journal-picked-object', 'journal-picked-line', 'journal-picked-copy', 'audit-sheet-entry']) {
    await expect(page.getByTestId(id)).toHaveCount(1);
  }
  const box = (await sheet.boundingBox())!;
  const name = (await page.getByTestId('journal-picked-object').boundingBox())!;
  expect(name.x + name.width).toBeLessThanOrEqual(box.x + box.width + 1);
  expect(await sheet.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
});

// A series of changes is one line of the table (the drawing leaves it to its job): its number, its job, its link, its changes unfolded.
test('a series folded says its number, its job and its link, and unfolds its changes under its line', async ({ page }) => {
  await pose(page, Array.from({ length: 34 }, (_, i) => change(i + 1)));
  await page.goto(TABLE);
  const fold = page.getByTestId('audit-fold');
  await expect(fold).toHaveCount(1);
  await expect(fold).toHaveAttribute('data-count', '34');
  await expect(fold).toContainText('34');
  await expect(fold).toContainText('48');
  await expect(fold.getByTestId('audit-fold-link')).toHaveAttribute('href', /\/c\/atelier\/moves\?job=48/);
  await expect(page.getByTestId('journal-entry')).toHaveCount(0);
  await fold.getByTestId('audit-fold-toggle').click();
  await expect(page.getByTestId('journal-entry')).toHaveCount(34);
  await fold.getByTestId('audit-fold-toggle').click();
  await expect(page.getByTestId('journal-entry')).toHaveCount(0);
});

test('the table has no sheet of the drawing: a mark opened then the table tells the same line in the column', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a', family: 'topics' })]);
  await page.goto(DRAWN);
  await mark(page, 1).click();
  await expect(picked(page)).toBeVisible();
  await view(page, 'audit-view-table');
  await expect(picked(page)).toHaveCount(0);
  await expect(page.getByTestId('journal-entry')).toHaveCount(1);
  await expect(selected(page)).toHaveCount(1);
  await expect(page.getByTestId('audit-picked')).toBeVisible();
});

// The entry of a gesture in the sheet (no line, no tools): before and after, refusal, "seen at".
const changes = [{ group: 'g', topic: 'orders', partition: 0, old: 5, new: 9 }];
const reset = (id: number, o: Partial<AuditEntry> = {}) =>
  entry(id, { action: 'action.offsets.reset', target: 'atelier/g', family: 'offsets', details: { changes }, ...o });

test('the sheet of a gesture says its before and after and when the collection saw it, with no line and no restoring asked', async ({ page }) => {
  await pose(page, [reset(5), change(6, { gesture: 5, ts: FROM + 5_500 })]);
  await page.goto(DRAWN);
  await expect(marks(page)).toHaveCount(1);
  await mark(page, 5).click();
  const sheet = page.getByTestId('audit-sheet-entry');
  // A title of several words too long for the column goes on a second line: nothing of it is cut.
  await expect(picked(page)).toHaveText('Repositionnement d’offsets');
  await expect(sheet.getByTestId('plan-changes')).toBeVisible();
  // The day is that of the zone of the suite, which follows the hour of the run.
  const day = new Date(FROM + 5_500).toLocaleDateString('fr-FR', { day: '2-digit', month: '2-digit' });
  await expect(sheet.getByTestId('audit-seen')).toContainText(`constaté le ${day} à`);
  for (const id of ['journal-entry', 'audit-entry', 'action-panel']) await expect(page.getByTestId(id)).toHaveCount(0);
  for (const id of ['audit-sheet-entry', 'audit-seen', 'journal-picked']) await expect(page.getByTestId(id)).toHaveCount(1);
});

test('the sheet of a refused gesture says the refusal in the column', async ({ page }) => {
  await pose(page, [reset(8, { action: 'action.failed.offsets.reset', details: { changes, error: 'boom' } })]);
  await page.goto(DRAWN);
  await mark(page, 8).click();
  const sheet = page.getByTestId('audit-sheet-entry');
  await expect(sheet.getByTestId('journal-failed')).toHaveText('Échec');
  await expect(sheet.getByTestId('journal-error')).toContainText('boom');
  await expect(page.getByTestId('journal-entry')).toHaveCount(0);
  // What failed half-way may have written a part: restoring is offered, and nothing is armed.
  await expect(page.getByTestId('journal-restore-8')).toHaveCount(1);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
});

// A change seen by the collection, in the sheet: no line, the author said as in the table.
test('the sheet of a change with no known author says so, and of one that Kafka made says "by Kafka"', async ({ page }) => {
  await pose(page, [change(1, { action: 'change.partitions_changed', job: undefined }), change(2, { action: 'change.partitions_changed', job: undefined, ts: FROM + 1_800_000, details: { by: 'kafka' } })]);
  await page.goto(DRAWN);
  await expect(marks(page)).toHaveCount(2);
  await mark(page, 'atelier/w/1').click();
  const sheet = page.getByTestId('audit-sheet-change');
  await expect(sheet.getByTestId('audit-change-unknown')).toBeVisible();
  await expect(page.getByTestId('audit-change')).toHaveCount(0);
  await mark(page, 'atelier/w/2').click();
  await expect(sheet.getByTestId('audit-change-kafka')).toBeVisible();
  await expect(sheet.getByTestId('audit-change-unknown')).toHaveCount(0);
  await expect(page.getByTestId('audit-sheet-change')).toHaveCount(1);
});

// The ways out of the sheet of a gesture. "Restaurer" opens its preview on a click only; the line of the table is a link.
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
  await page.goto(DRAWN);
  await mark(page, 5).click();
  await expect(sheetOf(page).getByRole('link', { name: 'Événements à ce moment-là' })).toHaveAttribute('href', new RegExp(`^/c/atelier/events\\?.*at=${FROM + 5000}`));
  await expect(page.getByTestId('audit-sheet-approvals')).toHaveCount(0);
  await expect(page.getByTestId('journal-restore-5')).toHaveCount(1);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  const link = page.getByTestId('journal-picked-line');
  expect(await link.evaluate((el) => el.tagName)).toBe('A');
  await link.click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page).toHaveURL(/entry=5/);
  await expect(page).toHaveURL(new RegExp(`at=${TO}`));
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(row(page, 5)).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByTestId('journal-restore-5')).toHaveCount(1);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(picked(page)).toHaveCount(0);
  expect(sent).toEqual([]);
});

test('no link to restoring for a gesture that cannot be restored', async ({ page }) => {
  await pose(page, [entry(1, { target: 'atelier/topic-a', family: 'topics' })]);
  await page.goto(DRAWN);
  await mark(page, 1).click();
  await expect(page.getByTestId('audit-sheet-entry')).toBeVisible();
  await expect(page.getByTestId('journal-picked-line')).toBeVisible();
  await expect(page.locator('[data-testid^="journal-restore-"]')).toHaveCount(0);
});

test('the approvals shortcut is there for an approval.* entry only', async ({ page }) => {
  await pose(page, [entry(3, { action: 'approval.request', target: 'atelier/g', family: 'approvals', details: { kind: 'offsets.reset', id: 42 } }), reset(5)]);
  await page.goto(DRAWN);
  await mark(page, 3).click();
  await expect(page.getByTestId('audit-sheet-approvals')).toHaveAttribute('href', '/c/atelier/approvals?approval=42');
  await expect(page.locator('[data-testid^="journal-restore-"]')).toHaveCount(0);
  await mark(page, 5).click();
  await expect(page.getByTestId('journal-restore-5')).toHaveCount(1);
  await expect(page.getByTestId('audit-sheet-approvals')).toHaveCount(0);
});

// The address and the state that survives a change of view.
const actionWrites = (page: Page) => {
  const sent: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && /\/actions(\/|$|\?)/.test(r.url()) && !r.url().includes('/actions/plan')) sent.push(r.url());
  });
  return sent;
};

test('a panel of restoring does not survive a round trip by the drawing, and the link of a sheet arrives on its line with no panel armed', async ({ page }) => {
  await pose(page, [reset(5), reset(6)]);
  const sent = actionWrites(page);
  await page.goto(TABLE);
  await page.getByTestId('journal-restore-6').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await view(page, 'audit-view-frieze');
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('journal-restore-6')).toBeVisible();
  await expect(page.getByTestId('journal-restore-5')).toBeVisible();
  // Panel on 6, the drawing, the sheet of 5, the link to its line: the line 5 is chosen and no panel is armed (6 neither).
  await page.getByTestId('journal-restore-6').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await view(page, 'audit-view-frieze');
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await mark(page, 5).click();
  await page.getByTestId('journal-picked-line').click();
  await expect(page).toHaveURL(/entry=5/);
  await expect(row(page, 5)).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  expect(sent).toEqual([]);
});

test('from the table with entry=5, the switch to the drawing opens the sheet of 5', async ({ page }) => {
  await pose(page, [entry(5), entry(6)]);
  await page.goto(`${TABLE}&entry=5`);
  await expect(row(page, 5)).toHaveAttribute('aria-selected', 'true');
  await view(page, 'audit-view-frieze');
  await expect(picked(page)).toBeVisible();
  await expect(pressed(page)).toHaveCount(1);
  await expect(mark(page, 5)).toHaveAttribute('aria-pressed', 'true');
});

test('from the drawing with the sheet of 9 opened, the switch to the table marks the line 9, not an older entry', async ({ page }) => {
  await pose(page, [entry(8), entry(9)]);
  await page.goto(`${DRAWN}&entry=8`);
  await expect(mark(page, 8)).toHaveAttribute('aria-pressed', 'true');
  await mark(page, 9).click();
  await expect(mark(page, 9)).toHaveAttribute('aria-pressed', 'true');
  await view(page, 'audit-view-table');
  await expect(page).toHaveURL(/entry=9/);
  await expect(page).not.toHaveURL(/entry=8/);
  await expect(row(page, 9)).toHaveAttribute('aria-selected', 'true');
  await expect(selected(page)).toHaveCount(1);
});

test('a sheet whose entry leaves the reading stays on its entry, which the address names, and no other mark is pressed', async ({ page }) => {
  let list = [entry(1), entry(2)];
  await pose(page, () => list);
  await page.goto(DRAWN);
  await mark(page, 1).click();
  await expect(picked(page)).toBeVisible();
  list = [entry(2)];
  await page.getByTestId('journal-show-actions').click();
  await expect(marks(page)).toHaveCount(1);
  await expect(pressed(page)).toHaveCount(0);
  await expect(page).toHaveURL(/entry=1/);
  await expect(picked(page)).toBeVisible();
  list = [entry(1), entry(2)];
  await page.getByTestId('journal-show-actions').click();
  await expect(marks(page)).toHaveCount(2);
  await expect(pressed(page)).toHaveCount(1);
  await expect(mark(page, 1)).toHaveAttribute('aria-pressed', 'true');
});

test('the link copied keeps the access of the address (mine), and a change seen or a series has none', async ({ page }) => {
  await clipboard(page);
  await page.route('**/api/v1/audit/mine*', (route) => route.fulfill({ json: [reset(5)] }));
  await page.goto(`/audit?mine=1&as=table&${FIXED}`);
  await page.locator('[data-testid="audit-entry"][data-id="5"]').click();
  await page.getByTestId('audit-picked-copy').click();
  await expect(page.getByTestId('audit-picked-copy').locator('xpath=..').getByRole('status')).toHaveText('Lien copié');
  const url = new URL((await copiedOf(page))[0]);
  expect(url.pathname).toBe('/audit');
  expect(url.searchParams.get('mine')).toBe('1');
  expect(url.searchParams.get('entry')).toBe('5');
  await page.unroute('**/api/v1/audit/mine*');
  let list = [change(1, { action: 'change.partitions_changed', job: undefined })];
  await pose(page, () => list);
  await page.goto(DRAWN);
  await mark(page, 'atelier/w/1').click();
  await expect(picked(page)).toBeVisible();
  await expect(page.getByTestId('journal-picked-copy')).toHaveCount(0);
  list = Array.from({ length: 34 }, (_, i) => change(i + 1));
  await page.goto(TABLE);
  await page.getByTestId('audit-fold').click();
  await expect(page.getByTestId('audit-picked')).toBeVisible();
  await expect(page.getByTestId('audit-picked-copy')).toHaveCount(0);
});

test('"Lien copié" does not pass from a sheet to the next', async ({ page }) => {
  await clipboard(page);
  await pose(page, two());
  await page.goto(DRAWN);
  await mark(page, 1).click();
  await page.getByTestId('journal-picked-copy').click();
  await expect(sheetOf(page).getByRole('status')).toBeVisible();
  await mark(page, 2).click();
  await expect(mark(page, 2)).toHaveAttribute('aria-pressed', 'true');
  await expect(sheetOf(page).getByRole('status')).toHaveCount(0);
});

test('the mark keeps the focus when its sheet opens, and Escape closes it, the focus left on its mark', async ({ page }) => {
  await pose(page, two());
  await page.goto(DRAWN);
  await mark(page, 1).click();
  await expect(picked(page)).toBeVisible();
  await expect(mark(page, 1)).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(picked(page)).toHaveCount(0);
  await expect(mark(page, 1)).toBeFocused();
  await expect(mark(page, 1)).toHaveAttribute('aria-pressed', 'false');
});

// Escape takes the choice back from anywhere but a field, a menu or a dialog: the same on every screen.
test('Escape on a button of the sheet closes the sheet, as on a mark', async ({ page }) => {
  await pose(page, [reset(5), entry(6)]);
  await page.goto(DRAWN);
  await mark(page, 5).click();
  await page.getByTestId('journal-picked-copy').focus();
  await page.keyboard.press('Escape');
  await expect(picked(page)).toHaveCount(0);
  await expect(mark(page, 5)).toHaveAttribute('aria-pressed', 'false');
});
