import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The v32, lot D3b: the alerts linked to their root. `racine` loses its rack dc-b 60 s after the start (serve.sh); `banc`-like minimal
// duration of 1 ns, so the alerts are alerts at the first reading that sees them.

type Page = import('@playwright/test').Page;

// Since the screen of the 0.59 an alert is a line of the drawing, and what is linked to it is read in the column on the right.
const rootLine = (page: Page) => page.locator('[data-testid="alert"][data-kind="rack_lost"]');
const line = (page: Page, id: string) => page.locator(`[data-testid="alert"][data-ids="${id}"]`);
const fold = (page: Page, name: 'why' | 'course' | 'linked') => page.getByTestId(`alert-more-${name}`).locator('summary').click();
/** Opens the root in the column, once it is linked to other alerts, and unfolds those. */
async function openRoot(page: Page) {
  await expect(rootLine(page)).toBeVisible({ timeout: 180_000 });
  await rootLine(page).click();
  await expect(page.getByTestId('alert-title')).toContainText('Rack perdu');
  await expect(page.getByTestId('alert-more-linked')).toBeVisible({ timeout: 60_000 });
  await fold(page, 'linked');
}
/** A running alert linked to the root, as the API gives it: the drawing does not mark its line. */
async function linkedAlert(page: Page): Promise<{ id: string; episode: { id: number } }> {
  const list = await (await page.request.get('/api/v1/alerts?cluster=racine')).json();
  return (list.items as { id: string; link?: object; episode?: { id: number } }[]).find((a) => a.link && a.episode) as { id: string; episode: { id: number } };
}

test.describe('racine', () => {
  test.beforeEach(() => test.setTimeout(240_000));

  test('a root lists the alerts linked to it in bars, says a coincidence and never a cause, and is taken with them', async ({ page }) => {
    await login(page);
    await page.goto('/c/racine/alerts');
    await openRoot(page);
    // The linked alerts are in the column on the right, not in the drawing.
    await expect(page.getByTestId('alerts').getByTestId('alert-linked')).toHaveCount(0);
    const items = page.getByTestId('alert-linked-item');
    await expect(items.first()).toBeVisible();
    expect(await items.count()).toBeGreaterThan(0);
    const corr = page.getByTestId('alert-linked-corr');
    await expect(corr).toContainText('coïncident avec');
    await expect(corr).not.toContainText('causée par');
    await expect(page.getByTestId('alert-linked-msgs')).toContainText('Messages');

    // Nothing is taken yet: the button says the root and the alerts linked to it.
    const n = await items.count();
    await expect(page.getByTestId('alert-take')).toContainText(n === 1 ? 'la racine et l’alerte liée' : `la racine et les ${n}`);
    await page.getByTestId('alert-take').click();
    await page.getByTestId('alert-claim-word').fill('Rack dc-b : on y va');
    await page.getByTestId('alert-claim-go').click();
    await expect(page.getByTestId('alert-head')).toHaveAttribute('data-status', 'taken');
    // The linked alerts show that they are taken as well (9h).
    await expect(page.locator('[data-testid="alert-linked-item"][data-taken="true"]')).toHaveCount(n);
  });

  test('a linked alert says what it is linked to, with the way to the root; a root without linked alert shows no bars', async ({ page }) => {
    await login(page);
    await page.goto('/c/racine/alerts');
    await expect(rootLine(page)).toBeVisible({ timeout: 180_000 });
    await rootLine(page).click();
    await expect(page.getByTestId('alert-title')).toContainText('Rack perdu');
    const rootTitle = (await page.getByTestId('alert-title').innerText()).trim();
    const rootEpisode = (await page.getByTestId('alert-ref').innerText()).trim().replace(/^a-/, '');
    await expect.poll(async () => !!(await linkedAlert(page)), { timeout: 60_000 }).toBe(true);
    const child = await linkedAlert(page);
    await page.goto(`/c/racine/alerts?a=${child.episode.id}`);
    const mark = page.getByTestId('alert-link-mark');
    await expect(mark).toContainText('liée à');
    await expect(mark).toContainText(rootTitle.split(' · ')[0]);
    await expect(mark).not.toContainText('causée par');
    // A linked alert is not a root: it has no list of alerts linked to it (9h shows the same card, without bars, for a root alone).
    await expect(page.getByTestId('alert-more-linked')).toHaveCount(0);
    // The detail says how many of its objects touch the root.
    await fold(page, 'why');
    await expect(page.getByTestId('alert-detail-link')).toContainText('touche');
    // The way to the root leads to the root.
    await page.getByTestId('alert-link-root').click();
    // The root itself is the episode in the address, not any episode.
    await expect(page).toHaveURL(new RegExp(`alerts\\?a=${rootEpisode}$`));
  });

  test('the panel of the problems marks a linked problem and lists the problems that coincide with a root', async ({ page }) => {
    await login(page);
    await page.goto('/c/racine');
    // The column shows the broker to deal with; the list of the problems is one click away.
    // The lesser problems, the linked ones among them here, are folded under the severe ones.
    const list = async () => {
      await page.getByTestId('board-elsewhere').click();
      await page.getByTestId('issues-lesser').click();
    };
    await expect(page.getByTestId('board-elsewhere')).toBeVisible({ timeout: 180_000 });
    await list();
    await expect(page.getByTestId('issue-linked-list').first()).toBeVisible({ timeout: 180_000 });
    await expect(page.getByTestId('issue-linked-list').first()).toContainText('coïncide');
    const mark = page.getByTestId('issue-linked-mark').first();
    await expect(mark).toBeVisible();
    await expect(mark).toContainText('liée à');
    // The way to the problem of the root keeps the window and says which problem it is.
    const rootId = await mark.getAttribute('data-root');
    expect(rootId).toBeTruthy();
    await page.goto('/c/racine?win=1h');
    await list();
    await page.getByTestId('issue-linked-root').first().click();
    await expect(page).toHaveURL(/win=1h/);
    await expect(page).toHaveURL(new RegExp(`focus=${encodeURIComponent(rootId ?? '')}(&|$)`));
  });

  test('the sentence of the root gives its window and its brokers, each line says its unit, and no channel is claimed to have received what none did', async ({ page }) => {
    await login(page);
    await page.goto('/c/racine/alerts');
    await openRoot(page);
    const corr = page.getByTestId('alert-linked-corr');
    // Two instants of the window (from 2 minutes before the root to 30 after), not "since": and the brokers of the root.
    await expect(corr).toHaveText(/entre \d\d:\d\d et \d\d:\d\d/);
    await expect(corr).toContainText(/les brokers \d|le broker \d/);
    await expect(corr).not.toContainText('depuis');
    // "9 groups of 12 touch the root": the unit is said.
    await expect(page.getByTestId('alert-linked-item').first()).toContainText(/(consumer groups?|topics?|brokers?|machines?|connecteurs?|objets?) sur \d+ touchent? la racine/);
    // No channel is set on this cluster: the root went to none, nothing is held, and nothing says that a channel received anything.
    const msgs = page.getByTestId('alert-linked-msgs');
    await expect(msgs).toContainText('aucune alerte liée n’est retenue');
    await expect(msgs).not.toContainText('tous les canaux');
    await expect(msgs).not.toContainText('la racine est partie');
  });
});

// The cases that the bench does not reach on its own (an ended root, a channel held, a reader, a take refused) are read on a list
// written here: the page and its words are the real ones, the answer of the list is not.
const MIN = 60_000;
type Taken = { by: string; at: number } | undefined;
function fakeRacine(page: import('@playwright/test').Page, o: { ended?: number | 'unknown'; held?: boolean; rootTaken?: boolean; linkedTaken?: boolean } = {}) {
  const now = Date.now();
  const ep = (id: number, alert: string, kind: string, taken: Taken) => ({
    id, ref: `a-${id}`, cluster: 'racine', alert, kind, severity: 'warn', total: 1, total_peak: 1, opened: now - 10 * MIN, notified: now - 9 * MIN, closed: 0,
    status: taken ? 'taken' : 'not_seen', resolved_alone: false, taken, seen: [], diagnosis: undefined,
    deliveries: [{ channel: 'webhook', first: now - 9 * MIN, last: now - 9 * MIN, sent: 1, reminders: 0 }],
  });
  const taken = (v?: boolean): Taken => (v ? { by: 'admin', at: now - MIN } : undefined);
  const root = { cluster: 'racine', id: 'rack_lost:dc-b', kind: 'rack_lost', severity: 'severe', subject: 'dc-b', items: ['dc-b'], total: 1, since: now - 10 * MIN, notified: now - 9 * MIN,
    episode: ep(901, 'rack_lost:dc-b', 'rack_lost', taken(o.rootTaken)),
    linked: [{ alert: 'growing_lag', episode: 902, kind: 'growing_lag', touch: 2, of: 3, held: o.held ? ['webhook'] : [], taken: !!o.linkedTaken }],
    root_info: { brokers: [5, 6], from: now - 12 * MIN, to: now + 20 * MIN, channels: ['webhook'] } };
  const ended = o.ended !== undefined;
  const child = { cluster: 'racine', id: 'growing_lag', kind: 'growing_lag', severity: 'warn', total: 3, since: now - 8 * MIN, notified: now - 7 * MIN,
    episode: ep(902, 'growing_lag', 'growing_lag', taken(o.linkedTaken)),
    link: { root: 'rack_lost:dc-b', root_episode: 901, root_kind: 'rack_lost', root_subject: 'dc-b', touch: 2, of: 3, held: o.held ? ['webhook'] : [], held_more: o.held ? ['webhook'] : [], ended, root_ended: typeof o.ended === 'number' ? o.ended : undefined } };
  const items = ended ? [child] : [root, child];
  return page.route(/\/api\/v1\/alerts\?cluster=racine/, (route) =>
    route.fulfill({ json: { items, silences: [], channels: ['webhook'], min_duration_ms: 1, public_url: '', channel_settings: [{ channel: 'webhook', kind: 'webhook', destination: 'x', min_severity: 'info', reminder_ms: 0 }] } }));
}

test.describe('racine, cas lus sur une liste écrite', () => {
  test('a linked alert whose root is over says when it ended, or only that it was linked', async ({ page }) => {
    await login(page);
    await fakeRacine(page, { ended: new Date().setHours(14, 5, 0, 0) });
    await page.goto('/c/racine/alerts');
    const mark = page.getByTestId('alert-link-mark');
    await expect(mark).toBeVisible();
    await expect(mark).toContainText(/était liée à\s: Rack perdu · dc-b, terminée à \d\d:\d\d/);
    await expect(mark).not.toContainText('retenue sur');
    await page.unroute(/\/api\/v1\/alerts\?cluster=racine/);
    await fakeRacine(page, { ended: 'unknown' });
    await page.reload();
    await expect(page.getByTestId('alert-link-mark')).toHaveText(/^était liée à\s: Rack perdu · dc-b$/);
    await expect(page.getByTestId('alert-link-root')).toContainText('↗');
  });

  test('a root that goes on holds the channel of a linked alert, and its additions are held with it', async ({ page }) => {
    await login(page);
    await fakeRacine(page, { held: true });
    await page.goto('/c/racine/alerts');
    await line(page, 'growing_lag').click();
    await expect(page.getByTestId('alert-link-mark')).toContainText(/liée à\s: .*retenue sur/);
    // What each channel did with the alert is folded under it, in the column on the right.
    await fold(page, 'course');
    await expect(page.getByTestId('alert-channels').locator('[data-channel=webhook]')).toContainText('ses ajouts sont retenus avec la racine');
  });

  test('a reader sees the roots and their bars and has no button to take them', async ({ page }) => {
    await login(page, 'lecteur');
    await fakeRacine(page);
    await page.goto('/c/racine/alerts');
    await line(page, 'rack_lost:dc-b').click();
    await fold(page, 'linked');
    await expect(page.getByTestId('alert-linked-item')).toHaveCount(1);
    await expect(page.getByTestId('alert-take')).toHaveCount(0);
    await line(page, 'growing_lag').click();
    await expect(page.getByTestId('alert-link-mark')).toBeVisible();
    await expect(page.getByTestId('alert-take')).toHaveCount(0);
  });

  test('a root already taken says Reprendre, and a linked alert closed since the list was read leaves the root alone taken, said', async ({ page }) => {
    await login(page);
    await fakeRacine(page, { rootTaken: true, linkedTaken: true });
    await page.goto('/c/racine/alerts');
    await line(page, 'rack_lost:dc-b').click();
    await expect(page.getByTestId('alert-take')).toHaveText('Reprendre');
    await page.unroute(/\/api\/v1\/alerts\?cluster=racine/);
    await fakeRacine(page);
    const bodies: { ids: number[] }[] = [];
    await page.route('**/api/v1/alerts/take', (route) => {
      const body = route.request().postDataJSON() as { ids: number[] };
      bodies.push(body);
      if (body.ids.length > 1) return route.fulfill({ status: 409, json: { error: 'closed' } });
      return route.fulfill({ json: { taken: 1 } });
    });
    await page.reload();
    await line(page, 'rack_lost:dc-b').click();
    await expect(page.getByTestId('alert-take')).toContainText('la racine et l’alerte liée');
    await page.getByTestId('alert-take').click();
    await page.getByTestId('alert-claim-word').fill('on y va');
    await page.getByTestId('alert-claim-go').click();
    await expect(page.getByTestId('alert-take-fallback')).toContainText('seule la racine a été prise en charge');
    expect(bodies.map((b) => b.ids)).toEqual([[901, 902], [901]]);
  });

  test('the report of an operation that ended lists the alerts it expected, on the cluster racine', async ({ page }) => {
    await login(page);
    const t0 = Date.now();
    const HOUR = 3_600_000;
    const op = { id: 92, cluster: 'racine', kind: 'system_patches', scope: { brokers: [1, 2] }, unit: 'machine', parallel: 1, start: t0 - 3 * HOUR, end: t0 + HOUR, started: t0 - 3 * HOUR, ended: t0 - HOUR, ended_by: 'person', closer: 'admin', author: 'admin', created: t0 - 4 * HOUR, state: 'ended', units: { checked: 1 }, reported: true };
    const state = { brokers: 12, offline: 0, under_min_isr: 0, under_replicated: 0 };
    const report = { start: op.started, end: op.ended, duration: 2 * HOUR, ended_by: 'person', sequence: [], restarts: 1, forgotten: [], unseen: [], risks: [], expected: [{ id: 6, alert: 'growing_lag', kind: 'growing_lag', subject: 'g', from: t0 - 2 * HOUR }], silenced: [], sent: [], before: state, after: state, leaders_before: {}, leaders_after: {}, not_preferred: 0, units: [{ operation: 92, unit: 'kafka-a1', state: 'checked' }] };
    await page.route('**/api/v1/clusters/racine/operations?*', (route) => route.fulfill({ json: { operations: [op], jobs: null, outside: null } }));
    await page.route('**/api/v1/clusters/racine/operations/92', (route) => route.fulfill({ json: { operation: op, state: 'ended', defs: [{ id: 'kafka-a1', kind: 'machine', brokers: [1, 2], rack: 'dc-a' }], units: report.units, report } }));
    await page.goto('/c/racine/operations?op=92');
    // The operation is summed up in the column; its report is one click away.
    await page.getByRole('button', { name: 'Bilan complet' }).click();
    await expect(page.getByTestId('operation-report')).toBeVisible();
    await expect(page.getByTestId('operation-alerts-expected')).toHaveAttribute('data-count', '1');
  });

  test('Ctrl and click on the address of an episode of the history opens it in a new tab, the page stays where it is', async ({ page, context }) => {
    await login(page);
    await fakeRacine(page);
    await page.route(/\/api\/v1\/alerts\/history\?/, (route) => route.fulfill({ json: { episodes: [{ ...{ id: 902, ref: 'a-902', cluster: 'racine', alert: 'growing_lag', kind: 'growing_lag', severity: 'warn', total: 1, total_peak: 1, opened: Date.now() - 600_000, notified: 0, closed: 0, status: 'not_seen', resolved_alone: false, seen: [], deliveries: [] } }], truncated: false, from: Date.now() - 86_400_000, to: Date.now() } }));
    await page.goto('/c/racine/alerts?view=history');
    await page.getByTestId('alerts-view-table').click();
    const link = page.getByTestId('alert-history-link').first();
    await expect(link).toBeVisible();
    const before = page.url();
    const [popup] = await Promise.all([context.waitForEvent('page'), link.click({ modifiers: ['Control'] })]);
    await expect(popup).toHaveURL(/\/c\/racine\/alerts\?view=history&a=902$/);
    expect(page.url()).toBe(before);
    await link.click();
    await expect(page).toHaveURL(/alerts\?view=history.*&a=902/);
  });
});
