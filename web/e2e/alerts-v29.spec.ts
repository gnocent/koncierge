import { readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { rulesTable } from './exploitation-helpers';

// The page of the alerts of v29 (lot D1), a describe for each step of the interface. `banc` has no channel and a minimal duration of
// 1 ns (serve.sh): its problems are alerts at the first reading that sees them, within 30 s.

test.describe('en cours', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
  });

  test('the panes say where the history, the rules and the channels are, the band where the events are, and the counters count the alerts that lasted', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    const band = page.getByTestId('alerts-band');
    await expect(page.getByTestId('alerts-back')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('alerts-tab-history')).toHaveAttribute('href', '/c/banc/alerts?view=history');
    await expect(page.getByTestId('alerts-rules-link')).toHaveAttribute('href', '/c/banc/alerts?view=rules');
    await expect(page.getByTestId('alerts-tab-channels')).toHaveAttribute('href', '/c/banc/alerts?view=channels');
    await expect(page.getByTestId('alerts-set')).toHaveAttribute('href', '/c/banc/alerts?view=channels');
    await expect(band.getByTestId('alerts-events-link')).toHaveAttribute('href', '/c/banc/events');
    const running = page.getByTestId('summary-alerts-running');
    await expect(running).toContainText('En cours');
    const total = await page.getByTestId('alert').count();
    await expect(running.locator('.fig')).toHaveText(String(total));
    // Nobody has opened a detail yet: all are not seen, none is taken.
    await expect(page.getByTestId('summary-alerts-not-seen').locator('.fig')).toHaveText(String(total));
    await expect(page.getByTestId('summary-alerts-taken').locator('.fig')).toHaveText('0');
    // Each indicator leads to what it counts: the alerts at its status, the history, the rules (the silences), the channels.
    await expect(page.getByTestId('summary-alerts-not-seen').locator('a.go')).toHaveAttribute('href', '/c/banc/alerts?status=not_seen');
    await expect(page.getByTestId('summary-alerts-taken').locator('a.go')).toHaveAttribute('href', '/c/banc/alerts?status=taken');
    await expect(page.getByTestId('summary-alerts-alone').locator('a.go')).toHaveAttribute('href', '/c/banc/alerts?view=history');
    await expect(page.getByTestId('summary-alerts-silenced').locator('a.go')).toHaveAttribute('href', '/c/banc/alerts?view=rules');
    await expect(page.getByTestId('summary-alerts-failing').locator('a.go')).toHaveAttribute('href', '/c/banc/alerts?view=channels');
    await page.getByTestId('summary-alerts-taken').locator('a.go').click();
    // The filter is in the drawer of the line « Filtrer »: opened, its block is pressed.
    await page.getByTestId('filter-drawer-open').click();
    await expect(page.getByTestId('alerts-filter-taken')).toHaveAttribute('aria-pressed', 'true');
  });

  test('the filters keep the alerts at one status, one severity, one kind of object', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    const total = await page.getByTestId('alert').count();
    // The filter lives in the drawer of the line « Filtrer »; no token while nothing is filtered.
    await page.getByTestId('filter-drawer-open').click();
    await expect(page.getByTestId('alerts-filter-all')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('alerts-filter-taken').click();
    await expect(page.getByTestId('alert')).toHaveCount(0);
    await expect(page.getByTestId('alerts-filter-empty')).toBeVisible();
    await expect(page.getByTestId('alerts-filter-all')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('alerts-filter-taken-retirer')).toBeVisible();
    await page.getByTestId('alerts-filter-not_seen').click();
    await expect(page.getByTestId('alert').first()).toBeVisible();
    await expect(page.getByTestId('alerts-filter-taken')).toHaveAttribute('aria-pressed', 'false');
    // Severity and object: one option at a time in each group, the three groups together.
    await page.getByTestId('alerts-filter-sev-severe').click();
    await expect(page).toHaveURL(/status=not_seen/);
    await expect(page).toHaveURL(/sev=severe/);
    for (const card of await page.getByTestId('alert').all()) await expect(card.locator('.severity').first()).toHaveClass(/severe/);
    await page.getByTestId('alerts-filter-sev-watch').click();
    await expect(page).toHaveURL(/sev=watch/);
    await page.getByTestId('alerts-filter-obj-broker').click();
    await expect(page).toHaveURL(/obj=broker/);
    await page.getByTestId('filter-clear').click();
    await expect(page).not.toHaveURL(/sev=|obj=|status=/);
    await expect(page.getByTestId('alert')).toHaveCount(total);
  });

  test('the rules are a view of their own, and the way back leads to the alerts', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-rules-link').click();
    await expect(page).toHaveURL(/\/c\/banc\/alerts\?view=rules/);
    await rulesTable(page);
    await expect(page.getByTestId('rules-empty')).toBeVisible();
    await expect(page.getByTestId('alerts-rules-head')).toContainText('Règles');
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
    const card = page.getByTestId('alert').first();
    await expect(card).toBeVisible({ timeout: 45_000 });
    await expect(card).toHaveAttribute('data-status', 'not_seen');
    await expect(card.getByTestId('alert-title')).not.toBeEmpty();
    await expect(card.getByTestId('alert-ref')).toHaveText(/^a-\d+$/);
    await expect(card.getByTestId('alert-focus')).toHaveAttribute('href', /^\/c\/banc\?focus=/);
    // The card is short: the rest is in the sheet on the right.
    await expect(card.getByTestId('alert-steps')).toHaveCount(0);
    await card.getByTestId('alert-detail-toggle').click();
    const sheet = page.getByTestId('side-detail');
    // Opening the sheet notes the view, and the sheet is read again at once (v34): the step says who saw it. The card said that nobody had.
    await expect(sheet.locator('[data-step="seen"]')).toContainText('admin', { timeout: 15_000 });
    await expect(sheet.locator('[data-step="taken"]')).toContainText('personne ne s’en occupe');
    await expect(sheet.locator('[data-step="closed"]')).toContainText('à la fin du problème');
    await expect(sheet.getByTestId('alert-trend')).toHaveAttribute('data-trend', /worse|stable|easing/);
    // `banc` has no channel: said, not hidden.
    await expect(sheet.getByTestId('alert-channels')).toContainText('aucun canal configuré');
    await expect(sheet.getByTestId('alert-next')).toContainText('aucun');
    await expect(sheet.getByTestId('alert-address')).toHaveText(/\/c\/banc\/alerts\?a=\d+$/);
  });

  test('the link is copied', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    const card = page.getByTestId('alert').first();
    await expect(card).toBeVisible({ timeout: 45_000 });
    await card.getByTestId('alert-detail-toggle').click();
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
    const first = page.getByTestId('alert').first();
    await expect(first).toBeVisible({ timeout: 45_000 });
    const id = await first.getAttribute('data-id');
    const card = page.locator(`[data-testid="alert"][data-id="${id}"]`);
    await card.getByTestId('alert-detail-toggle').click();
    // The detail is the sheet in the column on the right, not under the card.
    await expect(card.getByTestId('alert-detail')).toHaveCount(0);
    const sheet = page.getByTestId('side-detail');
    await expect(sheet.getByTestId('alert-detail')).toBeVisible();
    await expect(sheet.getByTestId('alert-course')).toContainText('vue par admin');
    await expect(card).toHaveAttribute('data-status', 'seen');
    await expect(sheet.locator('[data-step="seen"]')).toContainText('admin');
    await expect(sheet.getByTestId('alert-events')).toHaveAttribute('href', /\/c\/banc\/events\?at=\d+&win=1h/);

    // Taking asks for a word, and does not close the alert.
    await card.getByTestId('alert-take').click();
    await expect(card.getByTestId('alert-claim')).toHaveCount(0);
    await sheet.getByTestId('alert-claim-go').click();
    await expect(sheet.getByTestId('alert-claim')).toContainText('Un mot est demandé');
    await sheet.getByTestId('alert-claim-word').fill('Broker redémarré, ça rattrape');
    await sheet.getByTestId('alert-claim-go').click();
    await expect(card).toHaveAttribute('data-status', 'taken', { timeout: 15_000 });
    await expect(sheet.locator('[data-step="taken"]')).toContainText('admin · « Broker redémarré, ça rattrape »');
    await expect(sheet.getByTestId('alert-next')).toContainText('arrêtés : prise en charge par admin');
    await expect(page.getByTestId('summary-alerts-taken').locator('.fig')).not.toHaveText('0');
  });

  test('a reader opens a detail, which notes the view, and has no button to take', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/banc/alerts');
    // Any alert: another spec of the same server may have seen the first one already, and the view of the reader is noted all the same.
    const card = page.getByTestId('alert').first();
    await expect(card).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('alert-take')).toHaveCount(0);
    const id = await card.getAttribute('data-id');
    const same = page.locator(`[data-testid="alert"][data-id="${id}"]`);
    await same.getByTestId('alert-detail-toggle').click();
    await expect(page.getByTestId('side-detail').getByTestId('alert-course')).toContainText('vue par lecteur');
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
    await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
    const episode = (await (await page.request.get('/api/v1/alerts?cluster=banc')).json()).items.find((a: { episode?: object }) => a.episode).episode.id;
    const fresh = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
    await fresh.goto(`/c/banc/alerts?a=${episode}`);
    await fresh.getByLabel('Utilisateur').fill('admin');
    await fresh.getByLabel('Mot de passe').fill(process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '');
    await fresh.getByRole('button', { name: 'Se connecter' }).click();
    await expect(fresh.locator(`[data-testid="alert-detail"][data-id="${episode}"]`)).toBeVisible({ timeout: 30_000 });
    expect(fresh.url()).toContain(`a=${episode}`);
  });
});

test.describe('historique, graphique', () => {
  test.beforeEach(() => test.setTimeout(120_000));

  test('the history draws a band for each episode, and a click on one opens the alert', async ({ page }) => {
    await login(page);
    await page.goto('/c/banc/alerts?view=history');
    await expect(page.getByTestId('alert-band').first()).toBeVisible({ timeout: 30_000 });
    const band = page.getByTestId('alert-band').first();
    const id = await band.getAttribute('data-id');
    await band.click();
    await expect(page).toHaveURL(new RegExp(`[?&]a=${id}`));
    await expect(page.locator(`[data-testid="alert-detail"][data-id="${id}"]`)).toBeVisible();
  });

  test('two visits move the period: since my last visit starts at the one before', async ({ page }) => {
    await login(page);
    const earlier = Date.now() - 3 * 3_600_000;
    // A first visit three hours ago: this one becomes the second, and the period starts at the first.
    await page.addInitScript((at) => localStorage.setItem('koncierge.alerts.visit.banc', JSON.stringify({ visit: at, previous: 0 })), earlier);
    await page.goto('/c/banc/alerts?view=history');
    const hist = page.getByTestId('alert-history');
    await expect(hist).toHaveAttribute('data-period', 'visit');
    await expect.poll(async () => Math.abs(Number(await hist.getAttribute('data-from')) - earlier)).toBeLessThan(120_000);
    // Reloaded at once, it is the same visit: the period does not move.
    await page.goto('/c/banc/alerts?view=history');
    await expect.poll(async () => Math.abs(Number(await hist.getAttribute('data-from')) - earlier)).toBeLessThan(120_000);
    // The 24 h block puts the start a day back.
    await page.getByTestId('alerts-period-24h').click();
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
          episodes: [
            episode(9001, {}),
            episode(9002, { resolved_alone: false, subject: 'billing', items: ['billing'], taken: { by: 'ann', at: now - 9_000_000, note: 'on it' }, seen: [{ user: 'bob', at: now - 9_500_000 }] }),
          ],
        },
      });
    });
    await page.goto('/c/banc/alerts?view=history');
    await page.getByTestId('alerts-period-24h').click();
    await expect(page.getByTestId('alert-band')).toHaveCount(2);
    await page.getByTestId('alerts-view-table').click();
    const rows = page.getByTestId('alert-history-row');
    await expect(rows).toHaveCount(2);
    await expect(rows.filter({ hasText: 'orders-9001' }).getByTestId('alert-outcome')).toHaveText('résorbée seule');
    await expect(rows.filter({ hasText: 'billing' }).getByTestId('alert-outcome')).toHaveText('prise en charge par ann');
    await expect(rows.filter({ hasText: 'billing' })).toContainText('bob');
    // Sorted on the outcome, then back.
    await page.getByTestId('alert-sort-outcome').click();
    await expect(rows.first()).toHaveAttribute('data-outcome', 'taken');
    await page.getByTestId('alert-sort-outcome').click();
    await expect(rows.first()).toHaveAttribute('data-outcome', 'alone');
    // The export of the history has its own columns. Since the v34 it is in the bar of actions of the pane, as every gesture.
    await expect(page.getByTestId('alert-history').getByTestId('export-button')).toHaveCount(0);
    await page.getByTestId('action-bar').getByTestId('export-button').click();
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    expect(download.suggestedFilename()).toMatch(/^koncierge-banc-alerts-history-.*\.csv$/);
    const text = readFileSync(await download.path(), 'utf8');
    expect(text).toContain('id,cluster,kind,severity,subject,objects,opened,closed,outcome,seen_by,taken_by,note,link');
    expect(text).toContain('a-9001,banc,under_min_isr,warn,orders-9001');
    expect(text).toContain('cleared_by_itself');
    // The summary of the alerts that go on counts what closed alone since the visit.
    await page.getByTestId('alerts-back').click();
    await expect(page.getByTestId('summary-alerts-alone')).toBeVisible();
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
      await route.fulfill({ json: { items: [], silences: [], channels: ['webhook', 'mail'], min_duration_ms: 120_000, public_url: 'https://k.exemple.local', channel_settings: settings } });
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
    await page.getByTestId('alerts-set').click();
    const panel = page.getByTestId('alert-channels-panel');
    await expect(panel.getByTestId('alert-channel')).toHaveCount(2);
    // The worst delay before the first message: minimal duration + a cycle + a round of sending.
    await expect(panel.getByTestId('alert-channels-delay')).toContainText('2 min');
    const hook = panel.locator('[data-channel="webhook"]');
    await hook.getByTestId('channel-try').click();
    await expect(hook.getByTestId('channel-result')).toContainText('délai dépassé');
    await expect(hook.getByTestId('channel-result')).toHaveAttribute('data-ok', 'false');
    const mail = panel.locator('[data-channel="mail"]');
    await mail.getByTestId('channel-try').click();
    await expect(mail.getByTestId('channel-result')).toContainText('Essai réussi');
    // An administrator who is not a super one reads the settings and does not write them.
    await expect(panel.getByTestId('alert-channels-readonly')).toBeVisible();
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
      await route.fulfill({ json: { section: { key: 'alerts' }, text: '', base_version: 7, value: {} } });
    });
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alerts-set').click();
    const hook = page.locator('[data-testid="alert-channel"][data-channel="webhook"]');
    await hook.getByTestId('channel-every-webhook-3600000').click();
    await expect(page.getByTestId('alert-channels-saved')).toBeVisible();
    expect(saved?.base_version).toBe(7);
    expect(saved?.value.notify.channels).toEqual([{ channel: 'webhook', min_severity: 'severe', reminder: '1h' }]);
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

  test('forty alerts are grouped by type, expand all lays them flat, and one word takes a whole type', async ({ page }) => {
    await login(page);
    const kinds = ['under_min_isr', 'broker_lost', 'growing_lag', 'partitions_offline'];
    await pose(page, Array.from({ length: 40 }, (_, i) => fake(i, kinds[i % 4], i % 4 === 1 ? 'severe' : 'warn', `topic-${i}`)));
    let taken: { ids: number[]; note: string } | undefined;
    await page.route('**/api/v1/alerts/take', async (route) => {
      taken = JSON.parse(route.request().postData() ?? '{}');
      await route.fulfill({ json: { taken: taken?.ids.length } });
    });
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alerts-compressed')).toBeVisible();
    await expect(page.getByTestId('alert-group')).toHaveCount(4);
    await expect(page.locator('[data-testid="alert-group"]').first()).toHaveAttribute('data-kind', 'broker_lost'); // the worst first
    await expect(page.locator('[data-testid="alert-group"][data-kind="broker_lost"]').getByTestId('alert-group-count')).toHaveText('10 alertes');
    await expect(page.getByTestId('alert').first()).toBeHidden();
    await page.getByTestId('alerts-expand-all').click();
    await expect(page.getByTestId('alert').first()).toBeVisible();
    await expect(page.getByTestId('alert')).toHaveCount(40);
    const group = page.locator('[data-testid="alert-group"][data-kind="growing_lag"]');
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
      opened: now - 8 * 3_600_000, notified: now - 8 * 3_600_000, closed: now - 7 * 3_600_000, status: 'closed', resolved_alone: true, seen: [], deliveries: [], ...extra,
    });
    await page.route('**/api/v1/alerts/history*', async (route) => {
      await route.fulfill({ json: { from: now - 86_400_000, to: now, truncated: false, episodes: [closed(8001, {}), closed(8002, { seen: [{ user: 's.benali', at: now - 7.5 * 3_600_000 }] })] } });
    });
    await page.goto('/c/banc/alerts');
    await expect(page.getByTestId('alerts-empty')).toContainText('Rien en cours.');
    await expect(page.getByTestId('alerts-empty')).toContainText('2 closes depuis ma dernière visite');
    await expect(page.getByTestId('alerts-night').locator('li')).toHaveCount(2);
    await expect(page.getByTestId('alerts-night')).toContainText('résorbée seule');
  });

  test('a name of ninety characters is cut in its middle and stays whole in the bubble', async ({ page }) => {
    await login(page);
    const name = `orders.${'very-long-segment.'.repeat(5)}final.v2`;
    await pose(page, [fake(1, 'under_min_isr', 'warn', name)]);
    await page.goto('/c/banc/alerts');
    const objects = page.getByTestId('alert-objects').first();
    await expect(objects).toContainText('…');
    await expect(objects).toContainText('final.v2');
    await expect(objects.locator('span').first()).toHaveAttribute('title', name);
  });

  test('a write that is refused is said, and the taking is off', async ({ page }) => {
    await login(page);
    await pose(page, [fake(1, 'under_min_isr', 'warn', 'orders')]);
    await page.route('**/api/v1/alerts/episodes/*/seen', async (route) => {
      await route.fulfill({ status: 503, json: { error: 'Koncierge cannot write to its database: the disk is full', code: 'storage_full' } });
    });
    await page.goto('/c/banc/alerts');
    await page.getByTestId('alert-detail-toggle').first().click();
    await expect(page.getByTestId('alert-detail')).toBeVisible();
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
