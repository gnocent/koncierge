import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openMenu, view } from './frame-helpers';
import type { AuditEntry } from '../src/lib/api';

// The journal has a switch of views, the drawing (the one opened) and the table (`as=table`). The drawing of a cluster reads
// `/chronicle/gestures`, the table reads `/audit`: each is posed where it is read.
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

// The drawing of the journal of a cluster, posed: a row by account, or by family of object when it is asked so.
type Item = { id: number; ts: number; actor: string; action: string; target?: string; nature: 'gesture' | 'denied' | 'failed' | 'change'; change_id?: string; unsure?: boolean };
const item = (id: number, o: Partial<Item> = {}): Item => ({ id, ts: FROM + 1_400_000, actor: 'alice', action: 'action.topic.create', target: `atelier/topic-${id}`, nature: 'gesture', ...o });
// One cell a minute: its count, its failures, its refusals.
const minutes = (list: Item[]) => [...new Set(list.map((x) => Math.floor(x.ts / 60_000) * 60_000))].map((at) => {
  const of = list.filter((x) => Math.floor(x.ts / 60_000) * 60_000 === at);
  return [at, of.length, of.filter((x) => x.nature === 'failed' && !x.unsure).length, of.filter((x) => x.nature === 'denied').length];
});
const gestures = (page: Page, items: Item[], more: { partial?: boolean; total?: number } = {}) =>
  page.route(/\/chronicle\/gestures\?/, (route) => {
    const by = new URL(route.request().url()).searchParams.get('by');
    const of = (x: Item) => (by === 'object' ? (x.action.startsWith('action.topic') ? 'topics' : 'groups') : x.nature === 'change' ? 'outside' : x.actor);
    const count = (list: Item[], n: Item['nature']) => list.filter((x) => x.nature === n && !x.unsure).length;
    const unsure = (list: Item[]) => list.filter((x) => x.unsure).length;
    const rows = [...new Set(items.map(of))].map((key) => {
      const mine = items.filter((x) => of(x) === key);
      const total = more.total ?? mine.length;
      return { key, kind: key === 'outside' ? 'outside' : 'person', total, denied: count(mine, 'denied'), failed: count(mine, 'failed'), ...(unsure(mine) ? { unsure: unsure(mine) } : {}), cells: minutes(mine), items: mine };
    });
    const natures = Object.fromEntries([...(['gesture', 'denied', 'failed', 'change'] as const).map((n) => [n, count(items, n)]), ['unsure', unsure(items)]].filter(([, n]) => n));
    return route.fulfill({ json: { total: more.total ?? items.length, natures, people: new Set(items.map((x) => x.actor)).size, rows, from: FROM, to: TO, step_ms: 60_000, partial: more.partial } });
  });
const marks = (page: Page) => page.getByTestId('lane-mark');
const rows = (page: Page) => page.getByTestId('lane-row');
const signOut = async (page: Page) => {
  await page.locator('header details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
};

test('the drawing is the view opened, the table is as=table with its lines, and the switch is on both pages', async ({ page }) => {
  await page.goto('/c/atelier/journal');
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('lanes')).toBeVisible();
  await expect(page.getByTestId('audit-table')).toHaveCount(0);
  await page.goto('/c/atelier/journal?as=table');
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('audit-table')).toBeVisible();
  await expect(page.getByTestId('journal-entry').first()).toBeVisible();
  await expect(page.getByTestId('lanes')).toHaveCount(0);
  await page.goto('/audit');
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('lanes')).toBeVisible();
  await expect(page.getByTestId('audit-table')).toHaveCount(0);
  await view(page, 'audit-view-table');
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('audit-table')).toBeVisible();
  await expect(page.getByTestId('lanes')).toHaveCount(0);
});

test('the drawing has its lines and its marks, a filter chosen keeps the drawing, and the bar leads to all the clusters', async ({ page }) => {
  await page.goto('/c/atelier/journal');
  await expect(rows(page).first()).toBeVisible();
  await expect(marks(page).first()).toBeVisible();
  await page.getByTestId('journal-show-reads').click();
  await expect(page).toHaveURL(/show=reads/);
  await expect(page).not.toHaveURL(/as=table/);
  await expect(page.getByTestId('lanes')).toBeVisible();
  await page.getByTestId('journal-all').click();
  await expect(page).toHaveURL(/\/audit$/);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
});

test('a second click on an account narrows to it, and the drawing stays by account', async ({ page }) => {
  await gestures(page, [item(1), item(2, { actor: 'bob' })]);
  await page.goto('/c/atelier/journal');
  const alice = rows(page).filter({ hasText: 'alice' }).getByTestId('lane-row-pick');
  await alice.click();
  await alice.click();
  await expect(page).toHaveURL(/actor=alice&by=actor/);
  await expect(alice).toHaveAttribute('aria-pressed', 'true');
});

test('a name of 50 characters is cut in its middle, the whole of it in the title', async ({ page }) => {
  expect(SERVICE).toHaveLength(50);
  await gestures(page, [item(1, { actor: SERVICE }), item(2, { actor: 'bob' })]);
  await page.goto(`/c/atelier/journal?${FIXED}`);
  const label = rows(page).locator('text').filter({ has: page.locator('title') });
  await expect(label.locator('title')).toHaveText(SERVICE);
  const shown = await label.evaluate((el) => [...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim());
  expect(shown).toContain('…');
  expect(shown.length).toBeLessThan(SERVICE.length);
});

test('an empty journal has the switch, and the drawing says the emptiness', async ({ page }) => {
  await gestures(page, []);
  await page.goto(`/c/atelier/journal?${FIXED}`);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-table')).toBeVisible();
  await expect(page.getByTestId('journal-empty')).toContainText('Aucun geste');
  await expect(page.getByTestId('lanes')).toHaveCount(0);
});

test('the older entries are offered page by page in the table; the drawing counts the whole window', async ({ page }) => {
  await pose(page, Array.from({ length: 50 }, (_, i) => entry(i + 1)));
  await gestures(page, [item(1)], { total: 80 });
  await page.goto(`/c/atelier/journal?${FIXED}`);
  await expect(rows(page)).toContainText('80');
  await expect(page.getByTestId('journal-more')).toHaveCount(0);
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('journal-entry')).toHaveCount(50);
  await expect(page.getByTestId('journal-more')).toBeVisible();
});

test('an entry in the address alone opens the drawing with its gesture told, and a link leads to its line of the table', async ({ page }) => {
  await pose(page, [entry(7), entry(8)]);
  await gestures(page, [item(7), item(8)]);
  await page.goto(`/c/atelier/journal?entry=7&${FIXED}`);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('journal-picked')).toBeVisible();
  await expect(page.locator('[data-testid="lane-mark"][data-id="gesture:7"]')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('journal-picked-line').click();
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('[data-testid="journal-entry"][data-id="7"]')).toBeVisible();
  await expect(page.getByTestId('lanes')).toHaveCount(0);
});

// E4a.19: `entry=` opens the gesture in the column and marks its mark; an entry not found says so.
test('an entry read by the API, opened by ?entry=, is told in the column and marks its mark', async ({ page }) => {
  const list = (await (await page.request.get('/api/v1/audit?cluster=atelier&show=reads&limit=50')).json()) as AuditEntry[];
  const gesture = list.find((x) => !x.change_id);
  expect(gesture).toBeTruthy();
  await page.goto(`/c/atelier/journal?entry=${gesture!.id}&show=reads`);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('journal-picked')).toBeVisible();
  await expect(page.locator(`[data-testid="lane-mark"][data-id="gesture:${gesture!.id}"]`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('journal-entry-missing')).toHaveCount(0);
});

test('an entry that is not there, in the frieze, says so and opens no sheet', async ({ page }) => {
  await page.goto(`/c/atelier/journal?as=frieze&period=all&entry=999999999`);
  await expect(page.getByTestId('journal-entry-missing')).toBeVisible();
  await expect(page.getByTestId('audit-sheet')).toHaveCount(0);
});

// E4a.4: series, changes not read, reading cut.
const change = (id: number, o: Partial<AuditEntry> = {}): AuditEntry =>
  entry(id, { actor: '', action: 'change.replicas_changed', target: `atelier/orders/${id}`, nature: 'change', change_id: `atelier/w/${id}`, job: 48, ...o });
const missing = (clusters: string[]): AuditEntry => entry(900, { actor: '', action: 'scan.missing', target: undefined, nature: undefined, details: { clusters } });

test('a series of 34 changes is counted 34 on its line of the drawing, and is one line of the table that counts them', async ({ page }) => {
  await pose(page, Array.from({ length: 34 }, (_, i) => change(i + 1)));
  await gestures(page, Array.from({ length: 34 }, (_, i) => item(i + 1, { actor: '', nature: 'change', action: 'change.replicas_changed', change_id: `atelier/w/${i + 1}` })));
  await page.goto(`/c/atelier/journal?by=actor&${FIXED}`);
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page)).toContainText('hors de Koncierge');
  await expect(rows(page)).toContainText('34');
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('audit-fold')).toHaveCount(1);
  await expect(page.getByTestId('audit-fold')).toHaveAttribute('data-count', '34');
});

test('a cluster whose changes cannot be read is named, under the drawing and above the table', async ({ page }) => {
  await page.route('**/api/v1/audit/around*', async (route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), away: ['ghost-cluster'] } });
  });
  await page.goto('/audit');
  await expect(page.getByTestId('audit-away')).toContainText('ghost-cluster');
  await pose(page, [entry(1), missing(['ghost-cluster'])]);
  await page.goto('/audit?as=table');
  await expect(page.getByTestId('audit-history-unreadable')).toContainText('ghost-cluster');
  await page.unrouteAll({ behavior: 'ignoreErrors' });
});

test('a reading that was cut says so on the drawing, and the table offers the pages left', async ({ page }) => {
  await pose(page, Array.from({ length: 50 }, (_, i) => entry(i + 1, { ts: FROM + 1_800_000 + i * 1000 })));
  await gestures(page, [item(1)], { partial: true });
  await page.goto(`/c/atelier/journal?${FIXED}`);
  await expect(page.getByTestId('journal-partial')).toBeVisible();
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('journal-more')).toBeVisible();
});

// E4a.5: the axis and the choice of a mark.
test('by object, the lines are the objects; the axis by cluster is offered outside a cluster only', async ({ page }) => {
  await gestures(page, [item(1), item(2, { actor: 'bob' }), item(3, { action: 'action.group.delete' })]);
  await page.goto(`/c/atelier/journal?${FIXED}`);
  await expect(page.getByTestId('journal-choice-actor')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('journal-choice-cluster')).toHaveCount(0);
  await expect(rows(page)).toHaveCount(2);
  await page.getByTestId('journal-choice-object').click();
  await expect(page.getByTestId('journal-choice-object')).toHaveAttribute('aria-pressed', 'true');
  await expect(page).toHaveURL(/by=object/);
  await expect(rows(page)).toHaveCount(2);
  await expect(rows(page).filter({ hasText: /topic/i })).toContainText('2');
});

test('by cluster, on the page of all the clusters, the lines are the clusters', async ({ page }) => {
  await page.goto('/audit');
  const asked = page.waitForResponse((r) => r.url().includes('/audit/gestures?') && r.url().includes('by=cluster'));
  await page.getByTestId('audit-by-cluster').click();
  const answer = (await (await asked).json()) as { rows: { key: string }[] };
  await expect(page.getByTestId('audit-by-cluster')).toHaveAttribute('aria-pressed', 'true');
  expect(answer.rows.map((r) => r.key)).toContain('atelier');
  await expect(rows(page).filter({ hasText: /atelier/i }).first()).toBeVisible();
});

test('a mark is a button: click, Enter and Space choose it, and the address says the gesture chosen', async ({ page }) => {
  await gestures(page, [item(1, { ts: FROM + 600_000 }), item(2, { ts: FROM + 2_400_000 })]);
  await page.goto(`/c/atelier/journal?${FIXED}`);
  await expect(marks(page)).toHaveCount(2);
  const first = page.locator('[data-testid="lane-mark"][data-id="gesture:1"]');
  const second = page.locator('[data-testid="lane-mark"][data-id="gesture:2"]');
  await expect(first).toHaveAttribute('aria-pressed', 'false');
  await first.click();
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  await expect(page).toHaveURL(/entry=1(&|$)/);
  await second.focus();
  await page.keyboard.press('Enter');
  await expect(second).toHaveAttribute('aria-pressed', 'true');
  await expect(first).toHaveAttribute('aria-pressed', 'false');
  await expect(page).toHaveURL(/entry=2(&|$)/);
  await first.focus();
  await page.keyboard.press('Space');
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  await expect(second).toHaveAttribute('aria-pressed', 'false');
});

// E4a.16: the entry of a gesture in the sheet (no line, no tools): before and after, refusal, "seen at".
const changes = [{ group: 'g', topic: 'orders', partition: 0, old: 5, new: 9 }];
const reset = (id: number, o: Partial<AuditEntry> = {}) =>
  entry(id, { action: 'action.offsets.reset', target: 'atelier/g', family: 'offsets', details: { changes }, ...o });

// E4a.21: the view opened is the frieze; an unknown `as` is the frieze; changing the view neither closes nor runs anything.
test('an unknown value of as shows the frieze', async ({ page }) => {
  await pose(page, [reset(5)]);
  await gestures(page, [item(5)]);
  await page.goto(`/c/atelier/journal?as=zzz&${FIXED}`);
  await expect(page.getByTestId('audit-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('lanes')).toBeVisible();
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
  await expect(page.getByTestId('lanes')).toBeVisible();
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
test('a reader has the events shortcut on their own gesture, and no link to restoring', async ({ page }) => {
  await signOut(page);
  await login(page, 'lecteur');
  await page.route('**/api/v1/audit/mine*', (route) => route.fulfill({ json: [reset(5, { actor: 'lecteur' })] }));
  await page.goto(`/audit?mine=1&as=table&${FIXED}`);
  await page.locator('[data-testid="audit-entry"][data-id="5"]').click();
  const detail = page.getByTestId('object-detail');
  await expect(detail.locator(`a[href="/c/atelier/events?at=${FROM + 5000}"]`)).toBeVisible();
  await expect(page.getByTestId('audit-picked-restore')).toHaveCount(0);
  await expect(page.getByTestId('journal-restore-5')).toHaveCount(0);
});

test('a filter chosen on the implicit table (entry= alone) keeps the table in the address', async ({ page }) => {
  await pose(page, [entry(7), entry(8)]);
  await page.goto(`/audit?entry=7&${FIXED}`);
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('filter-drawer-open').click();
  await page.getByTestId('audit-nature-reads').click();
  await expect(page).toHaveURL(/show=reads/);
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('lanes')).toHaveCount(0);
});

test('the nature is one choice of the line « Filtrer »: its token says it, removing it lifts it, and two natures do not add up', async ({ page }) => {
  await pose(page, [entry(7), entry(8)]);
  await page.goto(`/c/atelier/journal?as=table&${FIXED}`);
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

// The Audit drawn, posed: one gesture for each account, and the sheet of the first.
const board = async (page: Page, actors: string[]) => {
  const items = actors.map((actor, i) => ({ id: i + 1, ts: FROM + (i + 1) * 900_000, actor, action: 'action.topic.create', target: `topic-${i}`, cluster: 'atelier', nature: 'gesture' }));
  await page.route(/\/audit\/gestures\?/, (route) => route.fulfill({ json: {
    from: FROM, to: TO, step_ms: 60_000, total: items.length, natures: { gesture: items.length }, people: items.length, scope: 'all', own_logins: 0, logins: null, rights: null, known_days: 30, off: null,
    rows: items.map((x) => ({ key: x.actor, kind: 'person', total: 1, denied: 0, failed: 0, cells: [], items: [x] })),
  } }));
  await page.route(/\/audit\/gestures\/1(\?|$)/, (route) => route.fulfill({ json: { entry: entry(1, { actor: actors[0], cluster: 'atelier' }), result: 'done' } }));
};
const myName = async (page: Page) => ((await (await page.request.get('/api/v1/session')).json()) as { user: string }).user;

test('who did what is the lines of the drawing, a chosen gesture takes the column and gives it back, and the retention is under the table', async ({ page }) => {
  await board(page, ['alice', 'bob']);
  await page.goto(`/audit?${FIXED}`);
  await expect(rows(page)).toHaveCount(2);
  for (const who of ['alice', 'bob']) await expect(rows(page).filter({ hasText: who })).toContainText('1');
  await expect(page.getByTestId('object-detail')).toHaveCount(0);
  const mark = page.locator('[data-testid="lane-mark"][data-id="gesture:1"]');
  await mark.click();
  await expect(page.getByTestId('object-detail')).toContainText('alice');
  // A second click no longer gives the column back: Escape does.
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('object-detail')).toHaveCount(0);
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('audit-retention')).toBeVisible();
});

test('the object filtered by a second click leaves its gesture in the column', async ({ page }) => {
  await board(page, ['alice', 'bob']);
  await page.goto(`/audit?${FIXED}`);
  const mark = page.locator('[data-testid="lane-mark"][data-id="gesture:1"]');
  await mark.click();
  await expect(page.getByTestId('object-detail')).toContainText('alice');
  await mark.click();
  await expect(page).toHaveURL(/object=topic-0/);
  await expect(page.getByTestId('object-detail')).toContainText('alice');
});

test('the line of the account signed in says « vous », in the drawings and the tables of the audit and of the journal', async ({ page }) => {
  const me = await myName(page);
  const mine = `${me} (vous)`;
  await board(page, [me, 'bob']);
  await pose(page, [entry(1, { actor: me }), entry(2, { actor: 'bob' })]);
  await gestures(page, [item(1, { actor: me }), item(2, { actor: 'bob' })]);
  for (const [path, line] of [['/audit', 'audit-entry'], ['/c/atelier/journal', 'journal-entry']]) {
    await page.goto(`${path}?${FIXED}`);
    await expect(rows(page).filter({ hasText: mine })).toHaveCount(1);
    await expect(rows(page).filter({ hasText: 'bob' })).not.toContainText('(vous)');
    await view(page, 'audit-view-table');
    await expect(page.locator(`[data-testid="${line}"][data-id="1"]`)).toContainText(mine);
    await expect(page.locator(`[data-testid="${line}"][data-id="2"]`)).not.toContainText('(vous)');
  }
});

test('the history of the gestures is on the abscissa of the drawing: the column of an hour and a mark of that hour overlap', async ({ page }) => {
  await gestures(page, [item(2)]);
  await page.goto(`/c/atelier/journal?${FIXED}`);
  const mark = page.locator('[data-testid="lane-mark"][data-id="gesture:2"]');
  const col = page.locator('[data-testid="lane-history"], [data-testid="lane-stack"]').first();
  await expect(mark).toBeVisible();
  await expect(col).toBeVisible();
  // The sign of the gesture, not the words written beside it.
  const m = (await mark.locator('path, circle').first().boundingBox())!;
  const c = (await col.locator('rect').first().boundingBox())!;
  const centre = m.x + m.width / 2;
  expect(centre).toBeGreaterThanOrEqual(c.x - 1);
  expect(centre).toBeLessThanOrEqual(c.x + c.width + 1);
  await view(page, 'audit-view-table');
  await expect(page.locator('[data-testid="lane-history"], [data-testid="lane-stack"]')).toHaveCount(0);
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
  await expect(page.getByTestId('journal-mine')).toHaveAttribute('href', '/audit?mine=1');
  const all = page.getByTestId('journal-all');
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

test('refusals and changes outside Koncierge: the verdict says them, « Que faire ? » names who was refused and each figure leads to its lines', async ({ page }) => {
  await gestures(page, [item(1), item(2, { nature: 'denied', actor: 'bob' }), item(3, { nature: 'denied', actor: 'bob' }), item(4, { nature: 'denied', actor: 'bob' }), item(5, { actor: '', nature: 'change', change_id: 'atelier/w/5' }), item(6, { actor: '', nature: 'change', change_id: 'atelier/w/6' })]);
  await page.goto('/c/atelier/journal');
  await expect(pill(page)).toHaveAttribute('data-niveau', 'warn');
  await expect(pill(page)).toContainText('3 à revoir');
  await expect(page.getByTestId('side-todo')).toContainText('Voir avec bob : 3 gestes refusés.');
  await expect(page.getByTestId('journal-figure-denied')).toContainText('3 refusés');
  await expect(page.getByTestId('journal-figure-denied')).toHaveAttribute('href', /(?=.*as=table)(?=.*show=denied)/);
  await expect(page.getByTestId('journal-figure-outside')).toContainText('2 changements');
  await expect(page.getByTestId('journal-figure-outside')).toHaveAttribute('href', /(?=.*as=table)(?=.*show=changes)/);
  await page.getByTestId('journal-figure-outside').click();
  await expect(page).toHaveURL(/show=changes/);
  await expect(page.getByTestId('audit-view-table')).toHaveAttribute('aria-pressed', 'true');
});

test('a gesture that Kafka did not answer is counted apart from the failures: the figure, the pill and « Que faire ? » say to check on the cluster', async ({ page }) => {
  await gestures(page, [item(1), item(2, { nature: 'failed', unsure: true, action: 'action.failed.topic.create', target: 'orders' })]);
  await page.goto('/c/atelier/journal');
  await expect(pill(page)).toHaveAttribute('data-niveau', 'warn');
  await expect(pill(page)).toContainText('1 à revoir');
  await expect(page.getByTestId('journal-figure-unsure')).toContainText('1 sans réponse');
  await expect(page.getByTestId('journal-figure-failed')).toHaveCount(0);
  await expect(page.getByTestId('side-todo')).toContainText('Vérifier sur le cluster le geste sans réponse, sur orders, avant de le refaire.');
  await expect(page.getByTestId('side-todo')).not.toContainText('Reprendre');
});

test('nothing unusual: the pill is green and « Que faire ? » has nothing to review; an empty journal says the same, unmeasured', async ({ page }) => {
  await gestures(page, [item(1)]);
  await page.goto('/c/atelier/journal');
  await expect(pill(page)).toHaveAttribute('data-niveau', 'ok');
  await expect(pill(page)).toContainText('rien à revoir');
  await expect(page.getByTestId('side-todo')).toContainText('Rien à revoir.');
  await gestures(page, []);
  await page.goto('/c/atelier/journal');
  await expect(page.getByTestId('journal-empty')).toBeVisible();
  await expect(pill(page)).toHaveAttribute('data-niveau', 'mute');
  await expect(pill(page)).toContainText('Rien à revoir');
});

test('a reading that fails says so and keeps the way to try again; a refused page says it in the pill', async ({ page }) => {
  await page.route(/\/chronicle\/gestures\?/, (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
  await page.goto(`/c/atelier/journal?${FIXED}`);
  await expect(page.getByTestId('screen').getByText('boom')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Réessayer' })).toBeVisible();
  await signOut(page);
  await login(page, 'lecteur');
  await page.goto('/c/atelier/journal');
  await expect(page.getByTestId('journal-denied')).toBeVisible();
  await expect(pill(page)).toHaveAttribute('data-niveau', 'warn');
  await expect(pill(page)).toContainText('Réservé aux opérateurs');
});

for (const [w, h] of [[1440, 900], [1280, 900]]) {
  test(`${w} x ${h}: at most 35 commands in the screen, the bar and the band in the first screen, the bar on one line, nothing overflows`, async ({ page }) => {
    await gestures(page, [item(1, { ts: FROM + 600_000 }), item(2, { ts: FROM + 2_400_000 })]);
    await page.setViewportSize({ width: w, height: h });
    await page.goto(`/c/atelier/journal?${FIXED}`);
    await expect(marks(page)).toHaveCount(2);
    const n = await page.getByTestId('screen').locator('button:visible, a:visible, input:visible, select:visible').count();
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
    const first = page.getByTestId('action-bar').first();
    const bar = (await first.boundingBox())!;
    expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(h);
    const band = (await page.getByTestId('journal-indicators').boundingBox())!;
    expect(band.y, 'top of the band').toBeLessThan(h);
    const spread = await first.evaluate((el) => {
      const c = [...el.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
      return c.length ? Math.max(...c) - Math.min(...c) : 0;
    });
    expect(spread, 'vertical spread of the bar').toBeLessThanOrEqual(4);
    expect(await overflowOf(page), 'overflow').toBeLessThanOrEqual(0);
  });
}
