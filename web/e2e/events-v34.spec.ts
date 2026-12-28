import { test, expect } from '@playwright/test';
import { after, login, scenario } from './helpers';

// v34, lot E2, then v59, lot E1: the events open as a frieze of lanes (the events counted by kind, the gravest told on their row); the table is the other view of the switch.
const API = '/api/v1/clusters';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the events open as a frieze, and the table is the other view of the switch, kept in the address', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await expect(page.getByTestId('lanes')).toBeVisible();
  await expect(page.getByTestId('events-view-frieze')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('events-view-list')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('events')).toHaveCount(0);
  await expect(page.getByTestId('lane-row').first()).toBeVisible();
  await expect(page.getByTestId('events-card').locator('ul.legende li').first()).toBeVisible();

  await page.getByTestId('events-view-list').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('events')).toBeVisible();
  await expect(page.getByTestId('lanes')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('events')).toBeVisible();
  await expect(page.getByTestId('events-view-list')).toHaveAttribute('aria-pressed', 'true');

  await page.getByTestId('events-view-frieze').click();
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('lanes')).toBeVisible();
});

test('a long name is cut in its label, which keeps its width, and read whole in its bubble', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  const long = `reconciliation-bancaire.europe-ouest.quotidienne.v33.reprise-incident-2026-11-27.${'x'.repeat(60)}`;
  await lanes(page, { told: [told(long, to - 1_800_000)] });
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  const label = page.getByTestId('events-told');
  await expect(label.locator('text')).toContainText('…');
  await expect(label.locator('title')).toContainText(long);
  expect((await label.locator('rect').boundingBox())!.width).toBeLessThanOrEqual(220 + 24 + 1);
});

test('no event after the filters: the frieze counts none, the table says so with the empty message, the switch stays', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await expect(page.getByTestId('lanes')).toContainText(/Événements\s*[1-9]/);
  const search = page.getByTestId('events-search');
  await search.fill('no-object-has-this-name');
  await search.press('Enter');
  await expect(page).toHaveURL(/q=no-object-has-this-name/);
  // The other lanes are not filtered: the frieze stays, with no event in it.
  await expect(page.getByTestId('lanes')).toContainText(/Événements\s*0/);
  await expect(page.getByTestId('events-told')).toHaveCount(0);
  await expect(page.getByTestId('events-view-frieze')).toBeVisible();
  await expect(page.getByTestId('events-view-list')).toBeVisible();
  await page.getByTestId('events-view-list').click();
  await expect(page.getByTestId('events-empty')).toBeVisible();
  await expect(page.getByTestId('events')).toHaveCount(0);
  // Nothing matches: no moment is told beside the empty message.
  await expect(page.getByTestId('side-detail')).toHaveCount(0);
  // Taking the filter off brings the lines back.
  await search.fill('');
  await search.press('Enter');
  await expect(page.getByTestId('events')).toBeVisible();
});

// The gaps, the annotations and the keyboard of the frieze. What the frieze reads is the answer of the lanes, with what the test needs put in the place
// of its events, dated from the end of the period, so that it reads the same whatever the hour it runs.
type Page = import('@playwright/test').Page;
const told = (subject: string, ts: number, level = 'warn') => ({ ts, type: 'isr_shrunk', level, subject, count: 1 });
async function lanes(page: Page, o: { told?: ReturnType<typeof told>[]; gaps?: { from: number; to: number; ongoing: boolean }[]; notes?: unknown[] }) {
  await page.route(
    (u) => u.pathname === `${API}/demo/chronicle/lanes`,
    async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const n = o.told?.length ?? 0;
      delete body.moment;
      delete body.focus;
      const kinds = [...new Set((o.told ?? []).map((x) => (x.type.startsWith('connector') ? 'connect' : 'partitions')))];
      body.events = { total: n, severities: n ? { warn: n } : {}, kinds: kinds.map((kind) => ({ kind, total: n, cells: [] })), told: o.told ?? [] };
      Object.assign(body, { gaps: o.gaps ?? [], notes: o.notes ?? [], alerts: [], operations: [], partial: false });
      if (body.gestures) body.gestures = { total: 0, items: [] };
      await route.fulfill({ response: res, json: body });
    },
  );
}
async function inject(page: Page, extra: Record<string, unknown>[]) {
  await page.route(
    (u) => u.pathname === `${API}/demo/events/groups`,
    async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = extra;
      await route.fulfill({ response: res, json: body });
    },
  );
}
const group = (subject: string, type: string, ts_hi: number, o: Record<string, unknown> = {}) => ({ subject, type, severity: 'info', count: 1, ts_lo: 0, ts_hi, ...o });

test('a gap of the log is a hatched stretch across the lane of the events, with its tip', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await lanes(page, { told: [told('zz-gap', to - 600_000)], gaps: [{ from: to - 1_800_000, to: to - 1_200_000, ongoing: false }] });
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  const hatch = page.getByTestId('lanes').locator('rect.hatch');
  await expect(hatch).toHaveCount(1);
  const [gap, lane] = [(await hatch.boundingBox())!, (await page.getByTestId('lane-events').boundingBox())!];
  expect(gap.width).toBeGreaterThan(20);
  expect(gap.height).toBeGreaterThan(lane.height - 40);
  expect(await hatch.evaluate((el) => getComputedStyle(el).fill)).toContain('gd-missing');
  await expect(page.getByTestId('lanes').locator('g:has(> rect.hatch) > title')).toContainText('10');
  await expect(page.getByTestId('lane-gap')).toContainText('10');
});

test('a source that says nothing: only a gap in the period, no row, no mark, and the hatched stretch is a hole, not a calm', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await lanes(page, { gaps: [{ from: to - 2_400_000, to: to - 1_200_000, ongoing: false }] });
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  await expect(page.getByTestId('lanes')).toBeVisible();
  await expect(page.getByTestId('lane-row')).toHaveCount(0);
  await expect(page.getByTestId('events-told')).toHaveCount(0);
  await expect(page.getByTestId('lanes').locator('rect.hatch')).toHaveCount(1);
  await expect(page.getByTestId('lane-gap')).toHaveCount(1);
  // Nothing counted over a hole is not a 0, and the screen does not say it was calm.
  await expect(page.getByTestId('events-figure-events')).toContainText('–');
  await expect(page.getByTestId('events-figure-gaps')).toContainText('20');
  await expect(page.getByTestId('events-indicators')).toContainText('Collecte coupée 20 min');
  await expect(page.getByTestId('events-indicators')).not.toContainText('Rien d’inquiétant');
});

test('the marks are buttons, reached and moved along by the arrows', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await lanes(page, { told: [told('zz-a', to - 3_000_000), told('zz-b', to - 1_800_000), told('zz-c', to - 600_000)] });
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  const marks = page.getByTestId('events-told');
  await expect(marks).toHaveCount(3);
  await expect(marks.first()).toHaveAttribute('role', 'button');
  await marks.first().focus();
  await page.keyboard.press('ArrowRight');
  await expect(marks.nth(1)).toBeFocused();
  await page.keyboard.press('End');
  await expect(marks.nth(2)).toBeFocused();
  await page.keyboard.press('Home');
  await expect(marks.first()).toBeFocused();
});

test('the annotations of the period are pins of the frieze, read whole in the column, and lines of their own above the table', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  const text = `note of the frieze ${to}`;
  const mine = { id: 9001, cluster: 'demo', nature: 'note', scope: 'cluster', name: '', from: to - 1_200_000, to: 0, text, ref: '', author: 'admin', created: to, updated: to };
  await page.route((u) => u.pathname === `${API}/demo/annotations`, (route) => route.fulfill({ json: { items: [mine] } }));
  await lanes(page, { told: [told('zz-note', to - 600_000)], notes: [mine] });
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  await page.getByTestId('lanes').getByRole('button', { name: text }).click();
  await expect(page.getByTestId('side-detail').getByTestId('events-note-text')).toHaveText(text);

  await page.getByTestId('events-view-list').click();
  const note = page.getByTestId('events-notes').getByTestId('events-note-text');
  await expect(note).toHaveText(text);
  expect((await note.boundingBox())!.y).toBeLessThan((await page.getByTestId('events').boundingBox())!.y);
});

// The sheet of a mark, in the column on the right; the comparison stays an advice above it.
async function sheetOf(page: Page, to: number) {
  const ts = to - 2_400_000;
  await lanes(page, { told: [told('zz-sheet', ts, 'severe')] });
  await inject(page, [group('zz-sheet', 'isr_shrunk', ts, { severity: 'severe', ts_lo: ts - 100_000, notified: [{ rule: 'rule-sheet', channels: [{ kind: 'webhook' }] }] })]);
}
const sheetMark = (page: Page) => page.getByTestId('events-told');

test('a click on a mark opens its sheet at the right, the keyboard too, and the sheet closes back', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  await sheetOf(page, to);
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
  await expect(page.getByTestId('event-sheet-see')).toBeVisible();
  await expect(sheet.getByTestId('event-sheet-before')).toBeVisible();
  await expect(page.getByTestId('side-todo').getByTestId('events-compare')).toBeVisible();
  await page.reload();
  await expect(page.getByTestId('event-sheet')).toBeVisible();
  await page.getByTestId('event-sheet-close').click();
  await expect(page).not.toHaveURL(/ev=/);
  await expect(page.getByTestId('event-sheet')).toHaveCount(0);
  // The same by the keyboard.
  await sheetMark(page).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('event-sheet')).toBeVisible();
});

test('a second click on an event of a connector narrows to it, and the event stays', async ({ page }) => {
  const s = await scenario(page);
  const to = after(s);
  const ts = to - 2_400_000;
  await lanes(page, { told: [{ ...told('main/sink', ts, 'severe'), type: 'connector.failed' }] });
  await inject(page, [group('main/sink', 'connector.failed', ts, { severity: 'severe', ts_lo: ts - 100_000 })]);
  await page.goto(`/c/demo/events?at=${to}&win=1h`);
  await sheetMark(page).click();
  await expect(page).toHaveURL(/ev=/);
  await sheetMark(page).click();
  await expect(page).toHaveURL(/subject=main%2Fsink&of=connector/);
  await expect(sheetMark(page)).toHaveCount(1);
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
  await sheetOf(page, to);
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

// EV-3 and the export are at the foot of the column; the form of the annotation opens above the drawing. A past date is read as it is: they stay.
test('the foot of the column holds « Annoter » and the export, on a past date too, and the form opens above the drawing', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  const foot = page.getByTestId('side-foot');
  await expect(foot.getByTestId('events-annotate')).toBeVisible();
  await expect(foot.getByTestId('object-annotate')).toHaveText('Annoter');
  await expect(foot.getByTestId('export-button')).toBeVisible();
  await foot.getByTestId('object-annotate').click();
  const panel = page.getByTestId('note-panel');
  await expect(panel).toBeVisible();
  const [p, card] = [(await panel.boundingBox())!, (await page.getByTestId('events-card').boundingBox())!];
  expect(p.y + p.height, 'the form is above the drawing').toBeLessThanOrEqual(card.y + 1);
  await page.getByTestId('note-cancel').click();
  await expect(panel).toHaveCount(0);
});

test.describe('critères de l’écran', () => {
  const open = async (page: Page) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
    await expect(page.getByTestId('side-foot')).toBeVisible();
    await expect(page.getByTestId('lanes')).toBeVisible();
  };

  test('1440 x 900: the foot of the column is wholly in the first screen and the frieze starts in it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const foot = (await page.getByTestId('side-foot').boundingBox())!;
    const frieze = (await page.getByTestId('lanes').boundingBox())!;
    expect(foot.y + foot.height, 'bottom of the foot').toBeLessThanOrEqual(900);
    expect(frieze.y, 'top of the frieze').toBeLessThan(900);
  });

  test('1440 x 900: 35 commands at most in the first screen, the content aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    // The commands of the work zone, not those of the content (the frieze: its marks).
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="lanes"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1280 px: the actions of the column hold in it, none cut', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await open(page);
    const cut = await page.getByTestId('side-foot').evaluate((foot) => {
      const box = foot.getBoundingClientRect();
      return [...foot.querySelectorAll<HTMLElement>('button, a[href]')]
        .filter((el) => el.getClientRects().length)
        .filter((el) => el.scrollWidth > el.clientWidth + 1 || el.getBoundingClientRect().left < box.left - 1 || el.getBoundingClientRect().right > box.right + 1)
        .map((el) => el.textContent);
    });
    expect(cut, 'actions cut').toEqual([]);
  });
});
