import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { rulesTable } from './exploitation-helpers';

// The page of the alerts of v29 (lot D1), a describe for each step of the interface. `banc` has no channel and a minimal duration of
// 1 ns (serve.sh): its problems are alerts at the first reading that sees them, within 30 s.

/** The alerts drawn, one line or box each. */
async function firstRows(page: Page) {
  await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
  return page.getByTestId('alert');
}

/** Chooses the first line of one alert: its address is taken, so it is noted as seen. Returns its id. */
async function firstChoose(page: Page): Promise<string> {
  await firstRows(page);
  const id = (await page.locator('[data-testid="alert"][data-count="1"]').first().getAttribute('data-ids')) as string;
  await page.locator(`[data-testid="alert"][data-ids="${id}"]`).click();
  await expect(page).toHaveURL(/[?&]a=\d+/);
  await expect(page.getByTestId('side-detail').getByTestId('alert-head')).toHaveAttribute('data-id', id);
  return id;
}

/** Unfolds one section under the alert chosen: the diagnosis (`why`), its objects, or its steps and sendings (`course`). */
async function firstUnfold(page: Page, part: 'why' | 'objects' | 'course') {
  await page.getByTestId(`alert-more-${part}`).locator('summary').click();
}

test.describe('en cours', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
  });

  test('the panes say where the history, the rules and the channels are, the band where the events are, and the counters count the alerts that lasted', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    const rows = await firstRows(page);
    const band = page.getByTestId('alerts-band');
    await expect(page.getByTestId('alerts-back')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('alerts-tab-history')).toHaveAttribute('href', '/c/banc/alerts?view=history');
    await expect(page.getByTestId('alerts-rules-link')).toHaveAttribute('href', '/c/banc/alerts?view=rules');
    await expect(page.getByTestId('alerts-tab-channels')).toHaveAttribute('href', '/c/banc/alerts?view=channels');
    await expect(page.getByTestId('alerts-channel-set')).toHaveAttribute('href', '/c/banc/alerts?view=channels');
    await expect(page.getByTestId('alerts-events-link')).toHaveAttribute('href', /^\/c\/banc\/events\?at=\d+&win=1h/);
    // A packet counts for the alerts it holds.
    const total = (await rows.evaluateAll((all) => all.map((e) => Number(e.getAttribute('data-count'))))).reduce((a, b) => a + b, 0);
    await expect(band.getByTestId('alerts-top-severe')).toContainText(`sur ${total} alerte`);
    // Those not seen, those nobody has and those taken. On a server of its own, all are the first two and none the last; another
    // spec of the same server may have opened, taken or silenced one, so the counts are those of what the server holds.
    type Held = { silenced?: boolean; gone?: number; expected?: object; episode?: { taken?: object; seen: { user: string }[] } };
    const held: Held[] = (await (await page.request.get('/api/v1/alerts?cluster=banc')).json()).items;
    const unseen = held.filter((a) => a.episode && !a.episode.seen.some((v) => v.user === 'admin')).length;
    const taken = held.filter((a) => a.episode?.taken).length;
    const silenced = held.filter((a) => a.silenced).length;
    const untaken = held.filter((a) => a.episode && !a.gone && !a.episode.taken && !a.silenced && !a.expected).length;
    await expect(page.getByTestId('alerts-seen-all')).toHaveText(unseen ? `Tout vu (${unseen})` : 'Tout vu');
    await expect(band.getByTestId('alerts-top-untaken')).toContainText(`${untaken} sans personne`);
    await expect(page.getByTestId('alerts-filter-untaken').locator('b')).toHaveText(String(untaken));
    await expect(page.getByTestId('alerts-filter-taken')).toHaveCount(taken ? 1 : 0);
    if (taken) await expect(page.getByTestId('alerts-filter-taken').locator('b')).toHaveText(String(taken));
    // Each figure leads to what it counts: the severe ones, the first that nobody has, the channels.
    await expect(band.getByTestId('alerts-top-severe')).toHaveAttribute('href', '/c/banc/alerts?sev=severe');
    await expect(band.getByTestId('alerts-top-untaken')).toHaveAttribute('href', /^\/c\/banc\/alerts\?a=\d+$/);
    await expect(band.getByTestId('alerts-top-channel')).toHaveAttribute('href', '/c/banc/alerts?view=channels');
    await expect(band.getByTestId('alerts-top-silenced')).toHaveCount(silenced ? 1 : 0);
    if (silenced) await expect(band.getByTestId('alerts-top-silenced')).toHaveAttribute('href', '/c/banc/alerts?silences=1');
    await band.getByTestId('alerts-top-severe').click();
    await expect(page.getByTestId('alerts-filter-sev-severe')).toHaveAttribute('aria-pressed', 'true');
  });

  test('the filters keep the alerts at one status, one severity, one kind of object', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    const rows = await firstRows(page);
    const total = await rows.count();
    const pressed = page.locator('[data-testid^="alerts-filter-"][aria-pressed="true"]');
    // No filter is on; one that counts nothing is left out of the pills.
    await expect(pressed).toHaveCount(0);
    await expect(page.getByTestId('alerts-filter-taken')).toHaveCount(0);
    // By its address, the pill of the status is there, pressed, over an empty list.
    await page.goto('/c/banc/alerts?status=taken');
    await expect(page.getByTestId('alerts-filter-empty')).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('alert')).toHaveCount(0);
    await expect(page.getByTestId('alerts-filter-taken')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('alerts-filter-not_seen').click();
    await expect(page.getByTestId('alert').first()).toBeVisible();
    await expect(pressed).toHaveCount(1);
    // Severity and object: one option at a time in each group, the three groups together. A pill that counts nothing is
    // reached by the address alone: `banc` has no severe alert, and none about a broker.
    await page.getByTestId('alerts-filter-sev-watch').click();
    await expect(page).toHaveURL(/status=not_seen/);
    await expect(page).toHaveURL(/sev=watch/);
    await expect(page.locator('[data-testid="alert"][data-severity="severe"]')).toHaveCount(0);
    await page.goto('/c/banc/alerts?status=not_seen&sev=severe');
    await expect(page.getByTestId('alerts-filter-sev-severe')).toHaveAttribute('aria-pressed', 'true', { timeout: 45_000 });
    await expect(page.locator('[data-testid="alert"]:not([data-severity="severe"])')).toHaveCount(0);
    await page.getByTestId('alerts-filter-sev-watch').click();
    await expect(page).toHaveURL(/sev=watch/);
    await expect(page).not.toHaveURL(/sev=severe/);
    await expect(pressed).toHaveCount(2);
    await page.getByTestId('alerts-filter-obj-group').click();
    await expect(page).toHaveURL(/obj=group/);
    await page.getByTestId('alerts-filter-obj-topic').click();
    await expect(page).toHaveURL(/obj=topic/);
    await expect(pressed).toHaveCount(3);
    // A pill pressed again is taken off.
    for (const id of ['obj-topic', 'sev-watch', 'not_seen']) await page.getByTestId(`alerts-filter-${id}`).click();
    await expect(page).not.toHaveURL(/sev=|obj=|status=/);
    await expect(rows).toHaveCount(total);
    await page.goto('/c/banc/alerts?obj=broker');
    await expect(page.getByTestId('alerts-filter-obj-broker')).toHaveAttribute('aria-pressed', 'true', { timeout: 45_000 });
    await expect(page.getByTestId('alert')).toHaveCount(0);
    await page.getByTestId('alerts-filter-clear').click();
    await expect(page).not.toHaveURL(/obj=/);
    await expect(rows).toHaveCount(total);
  });

  test('the rules are a view of their own, and the way back leads to the alerts', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-rules-link').click();
    await expect(page).toHaveURL(/\/c\/banc\/alerts\?view=rules/);
    await expect(page.getByTestId('rules-board')).toBeVisible();
    await expect(page.getByTestId('rules-empty')).toBeVisible();
    await expect(page.getByTestId('alerts-rules-link')).toHaveText('Règles');
    await expect(page.getByTestId('alerts-rules-link')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('alerts')).toHaveCount(0);
    await page.getByTestId('alerts-back').click();
    await expect(page).toHaveURL(/\/c\/banc\/alerts$/);
    await expect(page.getByTestId('alerts-band')).toBeVisible();
  });
});

test.describe('cartes', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  });

  test('a card says its status; its sheet says the steps, the trend, the channels and the address', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await firstRows(page);
    const sheet = page.getByTestId('side-detail');
    // The alert shown by default is not noted as seen: it says that nobody has.
    await expect(sheet.getByTestId('alert-head')).toHaveAttribute('data-status', 'not_seen');
    await expect(sheet.getByTestId('alert-title')).not.toBeEmpty();
    await expect(sheet.getByTestId('alert-ref')).toHaveText(/^a-\d+$/);
    await expect(page.getByTestId('alert-focus')).toHaveAttribute('href', /^\/c\/banc(\?focus=|\/(t|g|b|connect)\b)/);
    await firstChoose(page);
    // The sheet is short: the rest is folded under it.
    await expect(sheet.getByTestId('alert-steps')).toHaveCount(0);
    await firstUnfold(page, 'course');
    // Choosing the line notes the view, and the list is read again at once (v34): the step says who saw it.
    await expect(sheet.locator('[data-step="seen"]')).toContainText('admin', { timeout: 15_000 });
    await expect(sheet.locator('[data-step="taken"]')).toContainText('personne ne s’en occupe');
    await expect(sheet.locator('[data-step="closed"]')).toContainText('à la fin du problème');
    // `banc` has no channel: said, not hidden.
    await expect(sheet.getByTestId('alert-channels')).toContainText('aucun canal configuré');
    await expect(sheet.getByTestId('alert-next')).toContainText('aucun');
    await expect(sheet.getByTestId('alert-address')).toHaveText(/\/c\/banc\/alerts\?a=\d+$/);
    await firstUnfold(page, 'objects');
    await expect(sheet.getByTestId('alert-trend')).toHaveAttribute('data-trend', /worse|stable|easing/);
  });

  test('the link is copied', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await firstChoose(page);
    await firstUnfold(page, 'course');
    const sheet = page.getByTestId('side-detail');
    const address = await sheet.getByTestId('alert-address').innerText();
    await sheet.getByTestId('alert-copy').click();
    await expect(sheet.getByTestId('alert-copy')).toHaveText('Lien copié');
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(address);
  });
});

test.describe('statuts', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  test('opening the detail notes the view in the name of the account, and an operator takes the alert with a word', async ({ page }) => {
    await login(page);
    await page.goto('/c/banc/alerts');
    await firstChoose(page);
    const drawing = page.getByTestId('alerts-card');
    const sheet = page.getByTestId('side-detail');
    const head = sheet.getByTestId('alert-head');
    // The detail is the sheet in the column on the right, not in the drawing.
    await expect(drawing.getByTestId('alert-detail')).toHaveCount(0);
    await firstUnfold(page, 'why');
    await expect(sheet.getByTestId('alert-detail')).toBeVisible();
    await expect(sheet.getByTestId('alert-course')).toContainText('vue par admin', { timeout: 15_000 });
    await expect(head).toHaveAttribute('data-status', 'seen');
    await firstUnfold(page, 'course');
    await expect(sheet.locator('[data-step="seen"]')).toContainText('admin');
    await expect(sheet.getByTestId('alert-events')).toHaveAttribute('href', /\/c\/banc\/events\?at=\d+&win=1h/);

    // Taking asks for a word, and does not close the alert.
    await sheet.getByTestId('alert-take').click();
    await expect(drawing.getByTestId('alert-claim')).toHaveCount(0);
    await sheet.getByTestId('alert-claim-go').click();
    await expect(sheet.getByTestId('alert-claim')).toContainText('Un mot est demandé');
    await sheet.getByTestId('alert-claim-word').fill('Broker redémarré, ça rattrape');
    await sheet.getByTestId('alert-claim-go').click();
    await expect(head).toHaveAttribute('data-status', 'taken', { timeout: 15_000 });
    await expect(sheet.locator('[data-step="taken"]')).toContainText('admin · « Broker redémarré, ça rattrape »');
    await expect(sheet.getByTestId('alert-next')).toContainText('arrêtés : prise en charge par admin');
    await expect(page.getByTestId('alerts-filter-taken').locator('b')).toHaveText(/^[1-9]\d*$/);
  });

  test('a reader opens a detail, which notes the view, and has no button to take', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/banc/alerts');
    // Any alert: another spec of the same server may have seen the first one already, and the view of the reader is noted all the same.
    await firstRows(page);
    await expect(page.getByTestId('alert-take')).toHaveCount(0);
    const id = await firstChoose(page);
    await expect(page.getByTestId('alert-take')).toHaveCount(0);
    await firstUnfold(page, 'why');
    await expect(page.getByTestId('side-detail').getByTestId('alert-course')).toContainText('vue par lecteur', { timeout: 15_000 });
    // The server refuses the taking to a reader.
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const episode = (await (await page.request.get('/api/v1/alerts?cluster=banc')).json()).items.find((a: { id: string }) => a.id === id).episode.id;
    const r = await page.request.post('/api/v1/alerts/take', {
      data: { cluster: 'banc', ids: [episode], note: 'x' },
      headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
    });
    expect(r.status()).toBe(403);
  });

  test('the address of an alert opens it, also after a login', async ({ page, browser }) => {
    await login(page);
    await page.goto('/c/banc/alerts');
    await firstRows(page);
    const episode = (await (await page.request.get('/api/v1/alerts?cluster=banc')).json()).items.find((a: { episode?: object }) => a.episode).episode.id;
    const fresh = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
    await fresh.goto(`/c/banc/alerts?a=${episode}`);
    await fresh.getByLabel('Utilisateur').fill('admin');
    await fresh.getByLabel('Mot de passe').fill(process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '');
    await fresh.getByRole('button', { name: 'Se connecter' }).click();
    await expect(fresh.getByTestId('alert-ref')).toHaveText(`a-${episode}`, { timeout: 30_000 });
    await firstUnfold(fresh, 'why');
    await expect(fresh.locator(`[data-testid="alert-detail"][data-id="${episode}"]`)).toBeVisible();
    expect(fresh.url()).toContain(`a=${episode}`);
  });
});

// The bars of the episodes in the frieze of the history: the thin lanes of the card have their marks too.
const secondBars = (page: import('@playwright/test').Page) => page.getByTestId('alerts-past-card').locator('[data-testid="lane-mark"][data-id^="alert:"]');

test.describe('historique, graphique', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  test('the history draws a band for each episode, and a click on one opens the alert', async ({ page }) => {
    await login(page);
    await page.goto('/c/banc/alerts?view=history');
    const band = secondBars(page).first();
    await expect(band).toBeVisible({ timeout: 30_000 });
    const id = (await band.getAttribute('data-id'))!.replace('alert:', '');
    await band.click();
    await expect(page).toHaveURL(new RegExp(`[?&]a=${id}(&|$)`));
    const chosen = page.locator(`[data-testid="alert-pinned"][data-id="${id}"]`);
    await expect(chosen).toBeVisible();
    await chosen.getByTestId('alert-more').locator('summary').click();
    await expect(chosen.locator(`[data-testid="alert-detail"][data-id="${id}"]`)).toBeVisible();
  });

  test('two visits move the period: since my last visit starts at the one before', async ({ page }) => {
    await login(page);
    const earlier = Date.now() - 3 * 3_600_000;
    // A first visit three hours ago: this one becomes the second, and the period starts at the first.
    await page.addInitScript((at) => localStorage.setItem('koncierge.alerts.visit.banc', JSON.stringify({ visit: at, previous: 0 })), earlier);
    await page.goto('/c/banc/alerts?view=history');
    const hist = page.getByTestId('alert-history');
    await page.getByTestId('alerts-period-visit').click();
    await expect(hist).toHaveAttribute('data-period', 'visit');
    await expect.poll(async () => Math.abs(Number(await hist.getAttribute('data-from')) - earlier)).toBeLessThan(120_000);
    // Reloaded at once, it is the same visit: the period does not move.
    await page.goto('/c/banc/alerts?view=history&since=visit');
    await expect.poll(async () => Math.abs(Number(await hist.getAttribute('data-from')) - earlier)).toBeLessThan(120_000);
    // The pill taken back, the period is the 24 h window of the frieze again: the start is a day back.
    await page.getByTestId('alerts-period-visit').click();
    await expect(hist).toHaveAttribute('data-period', 'window');
    await expect.poll(async () => Math.abs(Number(await hist.getAttribute('data-from')) - (Date.now() - 86_400_000))).toBeLessThan(120_000);
  });
});

test.describe('historique, tableau', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  // The criterion of the frame (an alert cleared by itself is found in the history) is proved in Go, on the engine
  // (internal/alerts/episode_test.go): here the screen draws what the route says, forced for an episode that closed alone.
  test('an alert cleared by itself is in the table with its outcome, and the history exports apart', async ({ page }) => {
    await login(page);
    const now = Date.now();
    const episode = (id: number, extra: object) => ({
      id, ref: `a-${id}`, cluster: 'banc', alert: `x${id}`, kind: 'under_min_isr', severity: 'warn', subject: `orders-${id}`, items: [`orders-${id}`],
      total: 1, total_peak: 1, opened: now - 3 * 3_600_000, notified: now - 3 * 3_600_000, closed: now - 2 * 3_600_000, status: 'closed', resolved_alone: true,
      seen: [], deliveries: [], ...extra,
    });
    await page.route('**/api/v1/alerts/history*', async (route) => {
      await route.fulfill({
        json: {
          from: now - 86_400_000, to: now, truncated: false,
          // The column of the screen, where the episode chosen is detailed, speaks from the summary.
          summary: { total: 2, open: 0, open_severe: 0, alone: 1, silenced: 0, closed_unseen: 1 },
          episodes: [
            episode(9001, { object: { kind: 'topic', name: 'orders-9001', n: 1 } }),
            episode(9002, { object: { kind: 'topic', name: 'billing', n: 1 }, resolved_alone: false, subject: 'billing', items: ['billing'], taken: { by: 'ann', at: now - 9_000_000, note: 'on it' }, seen: [{ user: 'bob', at: now - 9_500_000 }] }),
          ],
        },
      });
    });
    await page.goto('/c/banc/alerts?view=history');
    await expect(secondBars(page)).toHaveCount(2);
    await page.getByTestId('alerts-view-table').click();
    const rows = page.getByTestId('alert-history-row');
    await expect(rows).toHaveCount(2);
    await expect(rows.filter({ hasText: 'orders-9001' }).getByTestId('alert-outcome')).toHaveText('résorbée seule, jamais vue');
    // Who took it has its column, beside how it ended; who saw it is said by the detail of the episode.
    const billing = rows.filter({ hasText: 'billing' });
    await expect(billing.getByTestId('alert-outcome')).toContainText('close à');
    await expect(billing.locator('[data-col="taken"]')).toHaveText('ann');
    await billing.getByTestId('alert-history-link').click();
    await expect(page.locator('[data-testid="alert-pinned"][data-id="9002"]')).toContainText('bob');
    // Sorted on who took it, then back.
    await page.getByTestId('alert-sort-taken').click();
    await expect(rows.first()).toHaveAttribute('data-outcome', 'alone');
    await page.getByTestId('alert-sort-taken').click();
    await expect(rows.first()).toHaveAttribute('data-outcome', 'taken');
    // The export of the history has its own columns. Since the v34 it is in the bar of actions of the pane, as every gesture.
    await expect(page.getByTestId('alert-history').getByTestId('export-button')).toHaveCount(0);
    await page.getByTestId('export-button').click();
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    expect(download.suggestedFilename()).toMatch(/^koncierge-banc-alerts-history-.*\.csv$/);
    const text = readFileSync(await download.path(), 'utf8');
    expect(text).toContain('id,cluster,kind,severity,subject,objects,opened,closed,outcome,seen_by,taken_by,note,link');
    expect(text).toContain('a-9001,banc,under_min_isr,warn,orders-9001');
    expect(text).toContain('cleared_by_itself');
    // The alerts that go on say what closed since the visit, and what of it nobody saw.
    await page.getByTestId('alerts-back').click();
    await expect(page.getByTestId('alerts-night')).toContainText('2 closes depuis votre visite, dont 1 que personne n’a vue');
  });
});

// `serve.sh` has no channel and gains none (roles.spec.ts and events.spec.ts depend on that): the answers of the list and of the try
// are posed by the page, as events.spec.ts does. The real sending is proved in Go (internal/alerts: reminders, trial, classes).
test.describe('canaux', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  const settings = [
    { channel: 'webhook', kind: 'webhook', destination: 'hooks.exemple.local', min_severity: 'severe', reminder_ms: 900_000, failing: { since: Date.now() - 600_000, reason: 'timeout', not_reached: 2 } },
    { channel: 'mail', kind: 'mail', destination: 'exploitation@exemple.local', min_severity: 'info', reminder_ms: 0 },
  ];
  const poseList = async (page: import('@playwright/test').Page) =>
    page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      const delay = { hold_ms: 120_000, watch_ms: 30_000, send_ms: 10_000 };
      await route.fulfill({ json: { items: [], silences: [], channels: ['webhook', 'mail'], min_duration_ms: 120_000, delay, public_url: 'https://k.exemple.local', channel_settings: settings } });
    });

  test('a channel that fails is said in the band, with its class; the panel tries each channel and says why one fails', async ({ page }) => {
    await login(page);
    await poseList(page);
    await page.route('**/api/v1/alerts/channels/test', async (route) => {
      const channel = JSON.parse(route.request().postData() ?? '{}').channel;
      await route.fulfill({ json: channel === 'webhook' ? { ok: false, duration_ms: 15000, reason: 'timeout' } : { ok: true, duration_ms: 400, detail: '250' } });
    });
    await page.goto('/c/banc/alerts');
    // Said in « Que faire ? », at the right of the screen.
    const failing = page.getByTestId('side-todo').getByTestId('alerts-channel-failing');
    await expect(failing).toContainText('délai dépassé');
    await expect(failing).toContainText('2 alertes en cours');
    await page.getByTestId('alerts-channel-failing-link').click();
    const panel = page.getByTestId('alert-channels-panel');
    await expect(panel.getByTestId('alert-channel')).toHaveCount(2);
    // The worst delay before the first message: minimal duration + a cycle + a round of sending.
    await expect(panel.getByTestId('alert-channels-delay')).toContainText('2 min 40');
    const hook = page.getByTestId('object-detail');
    await panel.locator('[data-testid="alert-channel"][data-channel="webhook"]').click();
    await hook.getByTestId('channel-try').click();
    await expect(hook.getByTestId('channel-result')).toContainText('délai dépassé');
    await expect(hook.getByTestId('channel-result')).toHaveAttribute('data-ok', 'false');
    await panel.locator('[data-testid="alert-channel"][data-channel="mail"]').click();
    const mail = page.getByTestId('object-detail');
    await expect(mail.getByTestId('channel-dest')).toContainText('exploitation@exemple.local');
    await mail.getByTestId('channel-try').click();
    await expect(mail.getByTestId('channel-result')).toContainText('Essai réussi');
    // An administrator who is not a super one reads the settings and does not write them.
    await expect(panel.getByTestId('alert-channels-readonly')).toBeVisible();
    await panel.locator('[data-testid="alert-channel"][data-channel="webhook"]').click();
    await expect(hook.getByTestId('channel-min-read')).toHaveText('à traiter');
    await expect(hook.getByTestId('channel-every-read')).toHaveText('15 min');
  });

  test('a super administrator writes the least severity and the interval in the section alerts', async ({ page }) => {
    await login(page, 'supa');
    await poseList(page);
    let saved: { value: { notify: { channels: { channel: string; min_severity: string; reminder: string }[] } }; base_version: number } | undefined;
    await page.route('**/api/v1/settings/sections/alerts', async (route) => {
      if (route.request().method() === 'PUT') {
        saved = JSON.parse(route.request().postData() ?? '{}');
        return route.fulfill({ json: { status: 'saved' } });
      }
      await route.fulfill({ json: { section: { key: 'alerts' }, text: '', base_version: 7, value: { notify: { channels: [{ channel: 'webhook', min_severity: 'severe', reminder: '15m' }] } } } });
    });
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-tab-channels').click();
    await page.getByTestId('channel-every-webhook-3600000').click();
    await expect(page.getByTestId('alert-channels-saved')).toBeVisible();
    expect(saved?.base_version).toBe(7);
    expect(saved?.value.notify.channels).toEqual([{ channel: 'webhook', min_severity: 'severe', reminder: '1h' }]);
    await page.getByTestId('channels-public-set').click();
    await page.getByTestId('channels-public-url').fill('https://k.exemple.local');
    await page.getByTestId('channels-public-save').click();
    await expect.poll(() => (saved?.value.notify as { public_url?: string }).public_url).toBe('https://k.exemple.local');
  });
});

// The troublesome states, drawn from answers that the page poses: a night of closed alerts, forty alerts of four types, a name of
// ninety characters, a refused write and a read that fails. The real behaviours are proved in Go; here, what the screen says.
test.describe('états', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  const now = Date.now();
  const fake = (i: number, kind: string, severity: string, name: string) => ({
    cluster: 'banc', id: `${kind}:${i}`, kind, severity, subject: '', items: [name], total: 1, since: now - 3_600_000, notified: now - 3_600_000,
    episode: { id: 7000 + i, ref: `a-${7000 + i}`, cluster: 'banc', alert: `${kind}:${i}`, kind, severity, total: 1, total_peak: 1, opened: now - 3_600_000, notified: now - 3_600_000, closed: 0, status: 'not_seen', resolved_alone: false, seen: [], deliveries: [] },
  });
  const pose = async (page: import('@playwright/test').Page, items: object[]) =>
    page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await route.fulfill({ json: { items, silences: [], channels: [], min_duration_ms: 120_000, public_url: '', channel_settings: [] } });
    });

  test('forty alerts are packed by type, the table lays them flat, and one word takes a whole type', async ({ page }) => {
    await login(page);
    const kinds = ['under_min_isr', 'broker_lost', 'growing_lag', 'partitions_offline'];
    await pose(page, Array.from({ length: 40 }, (_, i) => fake(i, kinds[i % 4], i % 4 === 1 ? 'severe' : 'warn', `topic-${i}`)));
    let taken: { ids: number[]; note: string } | undefined;
    await page.route('**/api/v1/alerts/take', async (route) => {
      taken = JSON.parse(route.request().postData() ?? '{}');
      await route.fulfill({ json: { taken: taken?.ids.length } });
    });
    await page.goto('/c/banc/alerts');
    const packets = page.getByTestId('alert');
    await expect(packets).toHaveCount(4);
    await expect(packets.first()).toHaveAttribute('data-kind', 'broker_lost'); // the worst first
    const lost = page.locator('[data-testid="alert"][data-kind="broker_lost"]');
    await expect(lost).toHaveAttribute('data-count', '10');
    await expect(lost).toContainText('10 alertes');
    await page.getByTestId('alerts-as-table').click();
    await expect(page.getByTestId('alerts-row')).toHaveCount(40);
    await page.getByTestId('alerts-as-frieze').click();
    await page.locator('[data-testid="alert"][data-kind="growing_lag"]').click();
    const group = page.getByTestId('side-detail');
    await expect(group.getByTestId('alert-pack').locator('li')).toHaveCount(10);
    await group.getByTestId('group-take').click();
    await group.getByTestId('group-claim-go').click();
    await expect(group.getByTestId('group-claim')).toContainText('Un mot est demandé');
    await group.getByTestId('group-claim-word').fill('Retard connu, on regarde');
    await group.getByTestId('group-claim-go').click();
    await expect.poll(() => taken?.ids.length).toBe(10);
    expect(taken?.note).toBe('Retard connu, on regarde');
    expect(taken?.ids.every((id) => id >= 7000)).toBe(true);
  });

  test('with nothing going on the page says what closed since the last visit', async ({ page }) => {
    await login(page);
    await pose(page, []);
    const closed = (id: number, extra: object) => ({
      id, ref: `a-${id}`, cluster: 'banc', alert: `z${id}`, kind: 'broker_mute', severity: 'warn', subject: `kfk-b0${id - 8000}`, items: [`kfk-b0${id - 8000}`], total: 1, total_peak: 1,
      object: { kind: 'broker', name: `kfk-b0${id - 8000}`, n: 1 },
      opened: now - 8 * 3_600_000, notified: now - 8 * 3_600_000, closed: now - 7 * 3_600_000, status: 'closed', resolved_alone: true, seen: [], deliveries: [], ...extra,
    });
    await page.route('**/api/v1/alerts/history*', async (route) => {
      await route.fulfill({ json: { from: now - 86_400_000, to: now, truncated: false, episodes: [closed(8001, {}), closed(8002, { seen: [{ user: 's.benali', at: now - 7.5 * 3_600_000 }] })] } });
    });
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alerts-empty')).toContainText('Rien ne sonne : tout est sous ses seuils.');
    await expect(page.getByTestId('alerts-night')).toContainText('2 closes depuis votre visite, dont 1 que personne n’a vue');
    // Which ones they are is one click away, in the history.
    await page.getByTestId('alerts-empty-history').click();
    await page.getByTestId('alerts-view-table').click();
    const rows = page.getByTestId('alert-history-row');
    await expect(rows).toHaveCount(2);
    await expect(rows.filter({ hasText: 'kfk-b01' }).getByTestId('alert-outcome')).toContainText('résorbée seule');
    await expect(rows.filter({ hasText: 'kfk-b02' }).getByTestId('alert-outcome')).toContainText('résorbée seule');
  });

  test('a name of ninety characters is cut in its middle and stays whole in the bubble', async ({ page }) => {
    await login(page);
    const name = `orders.${'very-long-segment.'.repeat(5)}final.v2`;
    await pose(page, [fake(1, 'under_min_isr', 'warn', name)]);
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').locator('.name title')).toHaveText(name);
    const objects = page.getByTestId('alert-objects');
    await expect(objects).toContainText('…');
    await expect(objects).toContainText('final.v2');
    await objects.hover();
    await expect(page.getByRole('tooltip')).toHaveText(name);
  });

  test('a write that is refused is said, and the taking is off', async ({ page }) => {
    await login(page);
    await pose(page, [fake(1, 'under_min_isr', 'warn', 'orders')]);
    await page.route('**/api/v1/alerts/episodes/*/seen', async (route) => {
      await route.fulfill({ status: 503, json: { error: 'Koncierge cannot write to its database: the disk is full', code: 'storage_full' } });
    });
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alert').click();
    await expect(page.getByTestId('alert-head')).toBeVisible();
    // The detail takes the column on the right (rule 20): the sheet says the refusal itself, with the words of « Que faire ? ».
    await expect(page.getByTestId('side-detail').getByTestId('alert-sheet-write-blocked')).toContainText('Koncierge n’enregistre plus');
    await expect(page.getByTestId('alert-take').first()).toBeDisabled();
  });

  test('a read of the history that fails says its reason for its zone alone, and tries again', async ({ page }) => {
    await login(page);
    let answer = 500;
    await page.route('**/api/v1/alerts/history*', async (route) => {
      if (answer === 500) return route.fulfill({ status: 500, json: { error: 'boom', code: 'internal' } });
      await route.fulfill({ json: { from: now - 86_400_000, to: now, truncated: false, episodes: [] } });
    });
    await page.goto('/c/banc/alerts?view=history');
    await expect(page.getByTestId('alert-history-failed')).toBeVisible();
    await expect(page.getByTestId('alerts-back')).toBeVisible(); // the rest of the page reads
    answer = 200;
    await page.getByTestId('alert-history-retry').click();
    await expect(page.getByTestId('alert-history-empty')).toBeVisible();
  });
});
