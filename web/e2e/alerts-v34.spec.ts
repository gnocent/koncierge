import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { view } from './frame-helpers';

// The v34, lot E1: the alerts that go on, as a frieze (the cards) or as a table. `banc` has a minimal duration of 1 ns (serve.sh): its
// problems are alerts at the first reading that sees them, within 30 s.

test.describe('en cours, tableau', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
  });

  test('the frieze is the view of office, the table has one line for each alert and sorts, and the filters hold in both', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('alerts-as-frieze')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('alerts-table')).toHaveCount(0);
    const total = await page.getByTestId('alert').count();

    await view(page, 'alerts-as-table');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('alert')).toHaveCount(0);
    await expect(page.getByTestId('alerts-row')).toHaveCount(total);
    // Each line says its object, its taking and its channels (`banc` has none: nothing was sent).
    const first = page.getByTestId('alerts-row').first();
    await expect(first.getByTestId('alerts-row-taken')).not.toBeEmpty();
    await expect(first.getByTestId('alerts-row-channels')).not.toBeEmpty();

    // A click on a heading sorts on it, a second click turns it round.
    await page.getByTestId('alerts-sort-object').click();
    await expect(page.getByTestId('alerts-sort-object')).toContainText('▲');
    await page.getByTestId('alerts-sort-object').click();
    await expect(page.getByTestId('alerts-sort-object')).toContainText('▼');

    // The filters of the line hold in the table, and the indicators still lead there.
    await page.getByTestId('filter-drawer-open').click();
    // Another spec of the same server may have taken an alert: the filter keeps exactly the lines that say who took them.
    const taken = await page.getByTestId('alerts-row-taken').filter({ hasNotText: /^personne$/ }).count();
    await page.getByTestId('alerts-filter-taken').click();
    await expect(page.getByTestId('alerts-row')).toHaveCount(taken);
    if (taken === 0) await expect(page.getByTestId('alerts-filter-empty')).toBeVisible();
    await page.getByTestId('alerts-filter-all').click();
    await expect(page.getByTestId('alerts-row')).toHaveCount(total);

    // A line leads to its alert in the frieze, whose detail opens.
    await page.getByTestId('alerts-row-open').first().click();
    await expect(page).not.toHaveURL(/as=table/);
    await expect(page.getByTestId('alert').first()).toBeVisible();
    await expect(page.getByTestId('alerts-as-frieze')).toHaveAttribute('aria-pressed', 'true');
  });
  test('the frieze has one line for each alert, with the card in it and a segment that opens the alert', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('alerts-frieze').first()).toBeVisible();
    // Every card is carried by a line of the frieze, and every line has its segment.
    const cards = await page.getByTestId('alert').count();
    await expect(page.getByTestId('alerts-frieze-row')).toHaveCount(cards);
    await expect(page.getByTestId('alerts-frieze-row').first().getByTestId('alert')).toHaveCount(1);
    await expect(page.getByTestId('alerts-frieze-seg')).toHaveCount(cards);
    // A click on a segment puts the alert in the address, and its detail opens.
    // The alert is noted as seen when it opens, and the list puts the alerts nobody has seen first: the first button « Détail » is no longer
    // the one of the clicked line, which is found by the identifier of its alert.
    const line = page.getByTestId('alerts-frieze-row').first();
    const id = await line.getAttribute('data-id');
    await line.getByTestId('alerts-frieze-seg').click();
    await expect(page).toHaveURL(/[?&]a=\d+/);
    await expect(page.locator(`[data-testid="alerts-frieze-row"][data-id="${id}"]`).getByTestId('alert-detail-toggle')).toHaveAttribute('aria-expanded', 'true');
  });
  test('the foot of the frieze says its colours, its hatching, its arrow and its link, and the table has none', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    const legend = page.getByTestId('alerts-legend');
    await expect(legend).toHaveCount(1);
    await expect(legend).toContainText('à traiter');
    await expect(legend).toContainText('à surveiller');
    await expect(legend).toContainText('sans mesure');
    await expect(legend).toContainText('Flèche : encore ouverte');
    await view(page, 'alerts-as-table');
    await expect(page.getByTestId('alerts-legend')).toHaveCount(0);
  });
  test('the segment of the open alert is the selected one, and the arrows go from one segment to the next', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    const segs = page.getByTestId('alerts-frieze-seg');
    const total = await segs.count();
    await expect(page.locator('[data-testid="alerts-frieze-row"][data-selected="true"]')).toHaveCount(0);
    // Enter on the focused segment opens its alert: it alone is selected.
    await segs.first().focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/[?&]a=\d+/);
    await expect(page.locator('[data-testid="alerts-frieze-row"][data-selected="true"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="alerts-frieze-seg"][aria-pressed="true"]')).toHaveCount(1);
    // ArrowDown goes to the next line (or stays on the last), ArrowUp comes back, End goes to the last.
    const index = () => page.evaluate(() => [...document.querySelectorAll('[data-testid="alerts-frieze-seg"]')].indexOf(document.activeElement as Element));
    await segs.first().focus();
    await page.keyboard.press('ArrowDown');
    expect(await index()).toBe(Math.min(1, total - 1));
    await page.keyboard.press('ArrowUp');
    expect(await index()).toBe(0);
    await page.keyboard.press('End');
    expect(await index()).toBe(total - 1);
    await page.keyboard.press('Home');
    expect(await index()).toBe(0);
  });
  test('the detail of an alert is the sheet in the column on the right, opened by the address and by the button, and closed by its own', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    const card = page.getByTestId('alert').first();
    await expect(card).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('alert-sheet')).toHaveCount(0);
    const id = await card.getAttribute('data-id');
    const same = page.locator(`[data-testid="alert"][data-id="${id}"]`);
    await same.getByTestId('alert-detail-toggle').click();
    await expect(page).toHaveURL(/[?&]a=\d+/);
    await expect(same.getByTestId('alert-detail-toggle')).toHaveAttribute('aria-expanded', 'true');
    // Not under the card: in the column, which also holds the sheet's own close button.
    await expect(same.getByTestId('alert-detail')).toHaveCount(0);
    await expect(page.getByTestId('side-detail').getByTestId('alert-sheet')).toBeVisible();
    await expect(page.getByTestId('side-detail').getByTestId('alert-detail')).toBeVisible();
    // The button turns round: a second click closes the sheet and takes `a` out of the address.
    await same.getByTestId('alert-detail-toggle').click();
    await expect(page).not.toHaveURL(/[?&]a=/);
    await expect(page.getByTestId('alert-sheet')).toHaveCount(0);
    // The address opens it again, and the sheet's close button closes it.
    await page.getByTestId('alerts-frieze-seg').first().click();
    await expect(page).toHaveURL(/[?&]a=\d+/);
    const episode = new URL(page.url()).searchParams.get('a');
    await expect(page.getByTestId('alert-sheet')).toHaveAttribute('data-id', episode ?? '');
    await page.getByTestId('alert-sheet-close').click();
    await expect(page).not.toHaveURL(/[?&]a=/);
    await expect(page.getByTestId('alert-sheet')).toHaveCount(0);
  });
  test('an alert that does not exist is said in the column, with the way to close it', async ({ page }) => {
    await page.goto('/c/banc/alerts?a=999999999');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('side-detail').getByTestId('alert-pinned-gone')).toBeVisible();
    await page.getByTestId('alert-sheet-close').click();
    await expect(page).not.toHaveURL(/[?&]a=/);
  });
});

// The troublesome states of the alerts that go on: forty of them, grouped in folded frieze groups, and none, with the night that closed.
test.describe('en cours, groupes et état vide', () => {
  test.beforeEach(({}) => test.setTimeout(120_000));

  const now = Date.now();
  const fake = (i: number, kind: string, severity: string) => ({
    cluster: 'banc', id: `${kind}:${i}`, kind, severity, subject: '', items: [`topic-${i}`], total: 1, since: now - 3_600_000, notified: now - 3_600_000,
    episode: { id: 7000 + i, ref: `a-${7000 + i}`, cluster: 'banc', alert: `${kind}:${i}`, kind, severity, total: 1, total_peak: 1, opened: now - 3_600_000, notified: now - 3_600_000, closed: 0, status: 'not_seen', resolved_alone: false, seen: [], deliveries: [] },
  });
  const pose = async (page: Page, items: object[]) =>
    page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await route.fulfill({ json: { items, silences: [], channels: [], min_duration_ms: 120_000, public_url: '', channel_settings: [] } });
    });
  const forty = () => Array.from({ length: 40 }, (_, i) => fake(i, ['under_min_isr', 'broker_lost', 'growing_lag', 'partitions_offline'][i % 4], i % 4 === 1 ? 'severe' : 'warn'));
  const closed = (id: number) => ({
    id, ref: `a-${id}`, cluster: 'banc', alert: `z${id}`, kind: 'broker_mute', severity: 'warn', subject: `kfk-b0${id - 8000}`, items: [`kfk-b0${id - 8000}`], total: 1, total_peak: 1,
    opened: now - 8 * 3_600_000, notified: now - 8 * 3_600_000, closed: now - 7 * 3_600_000, status: 'closed', resolved_alone: true, seen: [], deliveries: [],
  });

  test('past forty alerts, each type is a folded group of lines of the frieze, and a click on a group lays its lines', async ({ page }) => {
    await login(page);
    await pose(page, forty());
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alerts-compressed')).toBeVisible();
    await expect(page.getByTestId('alert-group')).toHaveCount(4);
    await expect(page.getByTestId('alerts-frieze-row').first()).toBeHidden();
    const group = page.locator('[data-testid="alert-group"][data-kind="growing_lag"]');
    await group.locator('summary').click();
    await expect(group.getByTestId('alerts-frieze-row')).toHaveCount(10);
    await expect(group.getByTestId('alerts-frieze-seg').first()).toBeVisible();
    await page.getByTestId('alerts-expand-all').click();
    await expect(page.getByTestId('alerts-frieze-row')).toHaveCount(40);
  });

  test('the groups and the claim of a whole type are the same at a past date (at= in the address)', async ({ page }) => {
    await login(page);
    await pose(page, forty());
    await page.goto(`/c/banc/alerts?at=${now - 3_600_000}`);
    await expect(page.getByTestId('alert-group')).toHaveCount(4);
    await page.getByTestId('alerts-expand-all').click();
    await expect(page.getByTestId('alerts-frieze-row')).toHaveCount(40);
  });

  test('a reader sees the groups and no claim of a type', async ({ page }) => {
    await login(page, 'lecteur');
    await pose(page, forty());
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert-group')).toHaveCount(4);
    await expect(page.getByTestId('group-take')).toHaveCount(0);
  });

  test('with nothing going on, the empty state says what closed since the last visit and leads to the history', async ({ page }) => {
    await login(page);
    await pose(page, []);
    await page.route('**/api/v1/alerts/history*', (route) => route.fulfill({ json: { from: now - 86_400_000, to: now, truncated: false, episodes: [closed(8001), closed(8002)] } }));
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alerts-empty')).toContainText('2 closes depuis ma dernière visite');
    await expect(page.getByTestId('alerts-night').locator('li')).toHaveCount(2);
    await page.getByTestId('alerts-empty-history').click();
    await expect(page).toHaveURL(/alerts\?view=history/);
    await expect(page.getByTestId('alert-history')).toBeVisible();
  });

  test('a reader has the same empty state, with the same way to the history', async ({ page }) => {
    await login(page, 'lecteur');
    await pose(page, []);
    await page.route('**/api/v1/alerts/history*', (route) => route.fulfill({ json: { from: now - 86_400_000, to: now, truncated: false, episodes: [closed(8001)] } }));
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alerts-empty')).toContainText('1 closes depuis ma dernière visite');
    await expect(page.getByTestId('alerts-empty-history')).toBeVisible();
  });
});

test.describe('historique, bandes et tableau', () => {
  test('the history has two views, bands and table, the period is in the head of the block, and a click on a band opens the sheet', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
    const now = Date.now();
    const ep = { id: 902, ref: 'a-902', cluster: 'banc', alert: 'growing_lag', kind: 'growing_lag', severity: 'warn', subject: 'g', items: ['g'], total: 1, total_peak: 1, opened: now - 600_000, notified: 0, closed: 0, status: 'not_seen', resolved_alone: false, seen: [], deliveries: [] };
    await page.route(/\/api\/v1\/alerts\/history\?/, (route) => route.fulfill({ json: { episodes: [ep], truncated: false, from: now - 86_400_000, to: now } }));
    await page.route(/\/api\/v1\/alerts\/episodes?\/902/, (route) => route.fulfill({ json: ep }));
    await page.goto('/c/banc/alerts?view=history');
    const hist = page.getByTestId('alert-history');
    await expect(hist.getByTestId('alerts-view-graph')).toHaveAttribute('aria-pressed', 'true');
    await expect(hist.getByTestId('alerts-period-24h')).toBeVisible();
    await expect(hist.getByTestId('alert-band')).toHaveCount(1);
    await hist.getByTestId('alerts-view-table').click();
    await expect(hist.getByTestId('alerts-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(hist.getByTestId('alert-history-row')).toHaveCount(1);
    await hist.getByTestId('alerts-view-graph').click();
    await expect(hist.getByTestId('alert-history-row')).toHaveCount(0);
    await hist.getByTestId('alert-band').first().click();
    await expect(page).toHaveURL(/alerts\?a=902$/);
  });
});

// E1.20: the bar of each pane, its commands in the first screen, and on one line at 1280 px. The panes of the lines of line 2 by `view`.
// The rules are written by a super administrator (`supa`, a reader of the clusters: no silence for her) and a silence is put by who operates the
// cluster (`admin`, who does not write the rules): the pane of the rules is read by each. The channels have no gesture of their own: no bar.
const PANES: { name: string; query: string; ready: string; gestures: string[]; cluster?: string; user?: string; bar?: false }[] = [
  { name: 'en cours', query: '', ready: 'alert', gestures: ['alerts-set'] },
  { name: 'historique', query: '?view=history', ready: 'alert-history', gestures: [] },
  { name: 'règles, qui les écrit', cluster: 'thresholds', user: 'supa', query: '?view=rules', ready: 'rules-new', gestures: ['rules-new'] },
  { name: 'règles, qui opère', query: '?view=rules', ready: 'rules-section', gestures: ['silence-open'] },
  { name: 'canaux', query: '?view=channels', ready: 'alert-channels-panel', gestures: [], bar: false },
];

test.describe('barre d’actions de chaque volet', () => {
  for (const p of PANES) {
    test.describe(p.name, () => {
      test.beforeEach(async ({ page }) => {
        test.setTimeout(90_000);
        await login(page, p.user);
      });
      async function open(page: Page, width: number) {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(`/c/${p.cluster ?? 'banc'}/alerts${p.query}`);
        await expect(page.getByTestId(p.ready).first()).toBeVisible({ timeout: 45_000 });
        if (p.bar === false) await expect(page.getByTestId('action-bar')).toBeHidden();
        else await expect(page.getByTestId('action-bar')).toBeVisible();
      }

      test('1440 x 900: the bar is in the first screen, carries the gestures of the pane, and the screen has 35 commands at most', async ({ page }) => {
        await open(page, 1440);
        if (p.bar !== false) {
          const bar = (await page.getByTestId('action-bar').boundingBox())!;
          expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(900);
        }
        for (const g of p.gestures) await expect(page.getByTestId('action-bar').getByTestId(g)).toBeVisible();
        // The commands of the work zone, not those of the content (the blocks of the screen, which carry their own).
        const n = await page
          .getByTestId('screen')
          .locator('button:visible, a:visible, input:visible, select:visible')
          .evaluateAll((els) => els.filter((e) => !e.closest('section.zone')).length);
        expect(n, 'visible commands').toBeLessThanOrEqual(35);
        expect(n).toBeGreaterThan(0);
      });

      test('1280 px: the bar of actions is on one line', async ({ page }) => {
        await open(page, 1280);
        const spread = await page.getByTestId('action-bar').evaluate((bar) => {
          const c = [...bar.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
          return c.length ? Math.max(...c) - Math.min(...c) : 0;
        });
        expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
      });
    });
  }

  test('the gestures of the rules and the history are in the bar only, and « Ajouter un silence » leads to the form', async ({ page }) => {
    test.setTimeout(90_000);
    // Who writes the rules (`supa`), on a cluster that has some (`thresholds`): the new rule and the export are in the bar, and nowhere else.
    await login(page, 'supa');
    await page.goto('/c/thresholds/alerts?view=rules');
    await expect(page.getByTestId('rules-section')).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('rules-new')).toHaveCount(1);
    await expect(page.getByTestId('action-bar').getByTestId('rules-new')).toBeVisible();
    await expect(page.getByTestId('rules-section').getByTestId('export-button')).toHaveCount(0);
    await expect(page.getByTestId('action-bar').getByTestId('export-button')).toHaveCount(1);
    // Who operates the cluster (`admin`) does not write the rules, and puts a silence.
    await page.context().clearCookies();
    await login(page);
    await page.goto('/c/banc/alerts?view=rules');
    await expect(page.getByTestId('rules-section')).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('rules-new')).toHaveCount(0);
    await page.getByTestId('silence-open').click();
    await expect(page.getByTestId('silence-object')).toBeFocused();
  });
  test('« Tout marquer comme vu » marks every alert going on as seen by the caller, and is closed when there is nothing left to mark', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
    // One alert going on that nobody has opened, for certain: the list is given, and it turns seen once the gesture was posted.
    const at = Date.now();
    let marked = false;
    const episode = () => ({ id: 7900, ref: 'a-7900', cluster: 'banc', alert: 'growing_lag:1', kind: 'growing_lag', severity: 'warn', total: 1, total_peak: 1, opened: at - 3_600_000, notified: at - 3_600_000, closed: 0, status: marked ? 'seen' : 'not_seen', resolved_alone: false, seen: marked ? [{ user: 'admin', at }] : [], deliveries: [] });
    await page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      const item = { cluster: 'banc', id: 'growing_lag:1', kind: 'growing_lag', severity: 'warn', subject: '', items: ['topic-1'], total: 1, since: at - 3_600_000, notified: at - 3_600_000, episode: episode() };
      await route.fulfill({ json: { items: [item], silences: [], channels: [], min_duration_ms: 120_000, public_url: '', channel_settings: [] } });
    });
    await page.route('**/api/v1/alerts/seen', async (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      marked = true;
      await route.fulfill({ json: { marked: 1 } });
    });
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    const button = page.getByTestId('action-bar').getByTestId('alerts-seen-all');
    await expect(button).toHaveCount(1);
    await expect(button).not.toHaveAttribute('aria-disabled', 'true');
    const done = page.waitForRequest((r) => r.url().includes('/api/v1/alerts/seen') && r.method() === 'POST');
    await button.click();
    await done;
    await expect(button).toHaveAttribute('aria-disabled', 'true');
  });

  test('« Mettre en sourdine 1 h » in the alerts going on: it asks first, then says until when, with « Lever », and a refusal shows', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alerts-band')).toBeVisible({ timeout: 45_000 });
    const bar = page.getByTestId('action-bar');
    // Asked first: nothing is written before the confirmation, and « Annuler » leaves it so.
    await bar.getByTestId('alerts-mute-hour').click();
    await expect(page.getByTestId('mute-ask')).toBeVisible();
    await page.getByTestId('mute-no').click();
    await expect(page.getByTestId('mute-ask')).toHaveCount(0);
    await expect(page.getByTestId('mute-done')).toHaveCount(0);
    await bar.getByTestId('alerts-mute-hour').click();
    await page.getByTestId('mute-yes').click();
    await expect(page.getByTestId('mute-done')).toContainText(/Sourdine sur tout le cluster jusqu|Whole cluster muted until/i, { timeout: 15_000 });
    await page.getByTestId('mute-lift').click();
    await expect(page.getByTestId('mute-done')).toHaveCount(0);
    // A refusal is said in this pane too.
    await page.route('**/api/v1/alerts/silences', (route) => (route.request().method() === 'POST' ? route.fulfill({ status: 500, json: { error: 'refused' } }) : route.fallback()));
    await bar.getByTestId('alerts-mute-hour').click();
    await page.getByTestId('mute-yes').click();
    await expect(page.getByTestId('alerts-failure')).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId('mute-done')).toHaveCount(0);
  });
});
