import { test, expect } from '@playwright/test';
import { after, login, scenario } from './helpers';

// v34, lot E2: the events open as a frieze (one line for each object, a mark for each group); the list is the other view of the switch.
const API = '/api/v1/clusters';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the events open as a frieze, and the list is the other view of the switch, kept in the address', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await expect(page.getByTestId('events-frieze')).toBeVisible();
  await expect(page.getByTestId('events-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('events-view-list')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('events')).toHaveCount(0);
  await expect(page.getByTestId('events-frieze-row').first()).toBeVisible();
  await expect(page.getByTestId('events-frieze-legend')).toBeVisible();

  await page.getByTestId('events-view-list').click();
  await expect(page).toHaveURL(/as=list/);
  await expect(page.getByTestId('events')).toBeVisible();
  await expect(page.getByTestId('events-frieze')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('events')).toBeVisible();
  await expect(page.getByTestId('events-view-list')).toHaveAttribute('aria-pressed', 'true');

  await page.getByTestId('events-view-frieze').click();
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('events-frieze')).toBeVisible();
});

test('a mark has the shape of its genre and the count of its group', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  const left = page.locator('[data-testid="events-frieze-mark"][data-type="broker_left"]');
  await expect(left).toHaveCount(1);
  await expect(left).toHaveAttribute('data-genre', 'operation');
  await expect(left).toHaveAttribute('data-count', '4');
  await expect(left).toHaveAttribute('data-severity', 'warn');
  // The count is told next to the mark, in the same line.
  const row = page.getByTestId('events-frieze-row').filter({ has: left });
  await expect(row.getByTestId('events-frieze-count').first()).toHaveText('×4');
  const leaders = page.locator('[data-testid="events-frieze-mark"][data-type="leader_changed"]').first();
  await expect(leaders).toHaveAttribute('data-genre', 'leader');
  expect(Number(await leaders.getAttribute('data-count'))).toBeGreaterThan(10);
});

test('a long name is cut in its label, which keeps its width', async ({ page }) => {
  const s = await scenario(page);
  const long = `reconciliation-bancaire.europe-ouest.quotidienne.v33.reprise-incident-2026-11-27.${'x'.repeat(60)}`;
  await page.route(
    (u) => u.pathname === `${API}/demo/events/groups`,
    async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (body.items?.length) body.items[0].subject = long;
      await route.fulfill({ response: res, json: body });
    },
  );
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  const label = page.getByTestId('events-frieze-label').first();
  await expect(label).toHaveText(long);
  const cut = await label.evaluate((el) => el.scrollWidth > el.clientWidth);
  expect(cut).toBe(true);
  const box = await label.boundingBox();
  expect(box!.width).toBeLessThanOrEqual(13 * 16 + 1);
  await expect(page.getByTestId('events-frieze-mark').first()).toBeVisible();
});

test('no event after the filters: the empty message reads in the frieze view, the switch stays', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await expect(page.getByTestId('events-frieze')).toBeVisible();
  const search = page.getByTestId('events-search');
  await search.fill('no-object-has-this-name');
  await search.press('Enter');
  await expect(page).toHaveURL(/q=no-object-has-this-name/);
  await expect(page.getByTestId('events-empty')).toBeVisible();
  await expect(page.getByTestId('events-frieze')).toHaveCount(0);
  await expect(page.getByTestId('events-view-frieze')).toBeVisible();
  await expect(page.getByTestId('events-view-list')).toBeVisible();
  // Taking the filter off brings the frieze back.
  await search.fill('');
  await search.press('Enter');
  await expect(page.getByTestId('events-frieze')).toBeVisible();
});

// E2.7: the gaps, the landmarks, the annotations line and the keyboard of the frieze. The groups are those of the scenario with a few added to the answer,
// dated from the end of the period, so that the test reads the same whatever the hour it runs.
const HOUR = 3_600_000;
async function inject(page: import('@playwright/test').Page, to: number, extra: (to: number) => Record<string, unknown>[], only = false) {
  await page.route(
    (u) => u.pathname === `${API}/demo/events/groups`,
    async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = only ? extra(to) : [...(body.items ?? []), ...extra(to)];
      await route.fulfill({ response: res, json: body });
    },
  );
}
const group = (subject: string, type: string, ts_hi: number, o: Record<string, unknown> = {}) => ({ subject, type, severity: 'info', count: 1, ts_lo: 0, ts_hi, ...o });

test('a gap of the log is a hatched stretch across every line, with its tip', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await inject(page, to, (t) => [group('cluster', 'metadata_log_gap', t - 1_200_000, { severity: 'warn', ts_lo: t - 1_800_000 })]);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  const rows = page.getByTestId('events-frieze-row');
  await expect(rows.first()).toBeVisible();
  const n = await rows.count();
  await expect(page.getByTestId('events-frieze-gap')).toHaveCount(n);
  const gap = page.getByTestId('events-frieze-gap').first();
  expect((await gap.boundingBox())!.width).toBeGreaterThan(20);
  expect(await gap.evaluate((el) => getComputedStyle(el).backgroundImage)).toContain('gradient');
});

test('a source that says nothing: only a gap in the period, one line for the cluster, no mark, and the hatched stretch is a hole, not a calm', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await inject(page, to, (t) => [group('cluster', 'metadata_log_gap', t - 1_200_000, { severity: 'warn', ts_lo: t - 2_400_000 })], true);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  await expect(page.getByTestId('events-frieze')).toBeVisible();
  await expect(page.getByTestId('events-frieze-row')).toHaveCount(1);
  await expect(page.getByTestId('events-frieze-mark')).toHaveCount(0);
  await expect(page.getByTestId('events-frieze-gap')).toHaveCount(1);
  await expect(page.getByTestId('events-frieze-legend')).toBeVisible();
});

test('two dashed landmarks: the first severe event and the first reassignment, in the order of the time', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await inject(page, to, (t) => [group('t/0', 'reassignment_started', t - 3_000_000), group('9', 'isr_shrunk', t - 2_400_000, { severity: 'severe' }), group('9', 'isr_shrunk', t - 600_000, { severity: 'severe' })]);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  const refs = page.getByTestId('events-frieze-ref');
  await expect(refs).toHaveCount(2);
  await expect(refs.nth(0)).toHaveAttribute('data-kind', 'reassign');
  await expect(refs.nth(1)).toHaveAttribute('data-kind', 'incident');
  const [a, b] = [await refs.nth(0).boundingBox(), await refs.nth(1).boundingBox()];
  expect(a!.x).toBeLessThan(b!.x);
  expect(a!.height).toBeGreaterThan(40);
});

test('the marks are buttons, reached and moved along by the arrows', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await inject(page, to, (t) => [group('zz-keys', 'isr_shrunk', t - 2_400_000, { severity: 'warn' }), group('zz-keys', 'isr_shrunk', t - 1_800_000, { severity: 'warn' }), group('zz-keys', 'isr_shrunk', t - 900_000, { severity: 'warn' })]);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  const marks = page.locator(`[data-testid="events-frieze-row"][data-subject="zz-keys"]`).getByTestId('events-frieze-mark');
  await expect(marks).toHaveCount(3);
  expect(await marks.first().evaluate((el) => el.tagName)).toBe('BUTTON');
  await marks.first().focus();
  await page.keyboard.press('ArrowRight');
  await expect(marks.nth(1)).toBeFocused();
  await page.keyboard.press('End');
  await expect(marks.nth(2)).toBeFocused();
  await page.keyboard.press('Home');
  await expect(marks.first()).toBeFocused();
});

test('the annotations of the period have a line of their own above the objects', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  const text = `note of the frieze ${to}`;
  const mine = { id: 9001, cluster: 'demo', nature: 'note', scope: 'cluster', name: '', from: to - 1_200_000, to: 0, text, ref: '', author: 'admin', created: to, updated: to };
  await page.route((u) => u.pathname === `${API}/demo/annotations`, (route) => route.fulfill({ json: { items: [mine] } }));
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  await expect(page.getByTestId('events-frieze-note').filter({ hasText: text })).toBeVisible();
  const [row, first] = [await page.getByTestId('events-frieze-notes').boundingBox(), await page.getByTestId('events-frieze-row').first().boundingBox()];
  expect(row!.y).toBeLessThan(first!.y);
});

// E2.8: the sheet of a mark in the column on the right, and the comparison as a shortcut of that column while no mark is open.
const SHEET = (t: number) => [group('zz-sheet', 'isr_shrunk', t - 2_400_000, { severity: 'severe', ts_lo: t - 2_500_000, notified: [{ rule: 'rule-sheet', channels: [{ kind: 'webhook' }] }] })];
const sheetMark = (page: import('@playwright/test').Page) => page.locator('[data-testid="events-frieze-row"][data-subject="zz-sheet"]').getByTestId('events-frieze-mark');

test('a click on a mark opens its sheet at the right, the keyboard too, and the sheet closes back to the shortcut', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await inject(page, to, SHEET);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  await expect(sheetMark(page)).toHaveCount(1);
  await expect(page.getByTestId('event-sheet')).toHaveCount(0);
  await sheetMark(page).click();
  await expect(page).toHaveURL(/ev=/);
  const sheet = page.getByTestId('side-detail').getByTestId('event-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheetMark(page)).toHaveAttribute('aria-pressed', 'true');
  await expect(sheet.getByTestId('event-sheet-object')).toContainText('zz-sheet');
  await expect(sheet.getByTestId('event-sheet-severity')).toHaveClass(/severe/);
  await expect(sheet.getByTestId('event-sheet-notified')).toContainText('rule-sheet');
  await expect(sheet.getByTestId('event-sheet-compare')).toHaveAttribute('href', /\/c\/demo\/compare\?.*from=/);
  await expect(sheet.getByTestId('event-sheet-see')).toBeVisible();
  await expect(sheet.getByTestId('event-sheet-before')).toBeVisible();
  // The shortcut gives its place to the sheet while a mark is open.
  await expect(page.getByTestId('events-compare')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('event-sheet')).toBeVisible();
  await page.getByTestId('event-sheet-close').click();
  await expect(page).not.toHaveURL(/ev=/);
  await expect(page.getByTestId('event-sheet')).toHaveCount(0);
  await expect(page.getByTestId('events-compare')).toBeVisible();
  // The same by the keyboard.
  await sheetMark(page).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('event-sheet')).toBeVisible();
});

test('EV-6: the comparison of two dates is an advice of « Que faire ? » while no mark is open, in both views', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  const link = page.getByTestId('side-todo').getByTestId('events-compare');
  await expect(link).toBeVisible();
  await expect(link).toHaveAttribute('href', /\/c\/demo\/compare/);
  await page.getByTestId('events-view-list').click();
  await expect(page.getByTestId('events')).toBeVisible();
  await expect(page.getByTestId('events-compare')).toBeVisible();
  await page.getByTestId('events-compare').click();
  await expect(page).toHaveURL(/\/c\/demo\/compare/);
});

test('« Just before » from the sheet opens the minutes before the mark, and the sheet is left', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await inject(page, to, SHEET);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  await sheetMark(page).click();
  await page.getByTestId('event-sheet-before').click();
  await expect(page).toHaveURL(new RegExp(`before=${to - 2_400_000}`));
  await expect(page).not.toHaveURL(/ev=/);
  await expect(page.getByTestId('event-sheet')).toHaveCount(0);
});

test('a mark that left the period read is told so in the column, with a way out', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h&ev=1:no_such_type`);
  await expect(page.getByTestId('event-sheet-gone')).toBeVisible();
  await page.getByTestId('event-sheet-gone').getByRole('button').click();
  await expect(page).not.toHaveURL(/ev=/);
  await expect(page.getByTestId('events-compare')).toBeVisible();
});

// EV-3 and the export are in the bar of actions; the form of the annotation opens under the bar. A past date is read as it is: the bar stays.
test('the bar holds « Annoter le cluster… » and the export, on a past date too, and the form opens under the bar', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  const bar = page.getByTestId('action-bar');
  await expect(bar.getByTestId('events-annotate')).toBeVisible();
  await expect(bar.getByTestId('object-annotate')).toContainText('Annoter le cluster…');
  await expect(bar.getByTestId('export-button')).toBeVisible();
  await bar.getByTestId('object-annotate').click();
  const panel = page.getByTestId('note-panel');
  await expect(panel).toBeVisible();
  const [b, p] = [(await bar.boundingBox())!, (await panel.boundingBox())!];
  expect(p.y, 'the form is under the bar').toBeGreaterThanOrEqual(b.y + b.height - 1);
  await page.getByTestId('note-cancel').click();
  await expect(panel).toHaveCount(0);
});

test.describe('critères de l’écran', () => {
  const open = async (page: import('@playwright/test').Page) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
    await expect(page.getByTestId('action-bar')).toBeVisible();
    await expect(page.getByTestId('events-frieze')).toBeVisible();
  };

  test('1440 x 900: the bar is wholly in the first screen and the frieze starts in it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const bar = (await page.getByTestId('action-bar').boundingBox())!;
    const frieze = (await page.getByTestId('events-frieze').boundingBox())!;
    expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(900);
    expect(frieze.y, 'top of the frieze').toBeLessThan(900);
  });

  test('1440 x 900: 35 commands at most in the first screen, the content aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    // The commands of the work zone, not those of the content (the frieze: its marks).
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="events-frieze"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1280 px: the bar of actions is on one line', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await open(page);
    const spread = await page.getByTestId('action-bar').evaluate((bar) => {
      const c = [...bar.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
      return c.length ? Math.max(...c) - Math.min(...c) : 0;
    });
    expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
  });
});
