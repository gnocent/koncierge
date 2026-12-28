import { test, expect, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
const at = '/c/demo/b/4';

// The bar of the broker (b10): the gestures that write on a cluster, closed at a past date and offered only where the cluster is open to actions.
// The removal of the leaders left the bar: it is the first step of Redémarrages.
const GESTURES = ['broker-move-action', 'broker-drain-action'];

// c13, rule 16: the date and the window of the address fix the depth of every time view of Santé, or the view says it cannot follow and greys.
test.describe('the time views of Santé follow the date or say they cannot', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });

  test('a date in the past, one block at a time: the curves, the disks and the grid follow it, the saturations too (or say there is no agent), the catch-up says it is live only and greys', async ({ page }) => {
    const s = await scenario(page);
    const when = after(s);
    // The requests of the broker, its series and its grid carry the date of the address, whichever block is open.
    const dated: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/api/v1/') && r.url().includes(`at=${when}`)) dated.push(r.url());
    });
    const base = `/c/demo/b/1?tab=health&at=${when}&win=6h`;

    await page.goto(base);
    await expect(page.getByTestId('broker-health-top-verdict')).toBeVisible();
    expect(dated.some((u) => /\/brokers\/1\?/.test(u) || /\/brokers\/1$/.test(u)), 'the broker is read at the date').toBe(true);
    expect(dated.length, 'the series are read at the date').toBeGreaterThan(1);

    await page.goto(`${base}&view=curves`);
    await expect(page.getByTestId('broker-curves')).toBeVisible();
    await expect(page.getByTestId('broker-heat')).toBeVisible();
    await expect(page.getByTestId('agent-curves').or(page.getByTestId('health-noagent'))).toBeVisible();

    await page.goto(`${base}&lu=disk`);
    await expect(page.getByTestId('broker-health-disk').first()).toBeVisible();
    await expect(page.getByTestId('broker-health-side')).toContainText('Libre');

    await page.goto(`${base}&view=repl`);
    await expect(page.getByTestId('broker-repl-past')).toBeVisible();
    await expect(page.getByTestId('catchup-flow')).toHaveCount(0);
    await expect(page.getByTestId('broker-replication')).toHaveCount(0);

    // Live: the catch-up is not dimmed away.
    await page.goto('/c/demo/b/1?tab=health&view=repl');
    await expect(page.getByTestId('broker-repl-past')).toHaveCount(0);
  });
});

// The awkward states of Santé and of Redémarrages, and their height (lot P3a, c24). The cluster `demote` reads no agent; `agents` reads them.
test.describe('Santé and Redémarrages: the awkward states, the height, the broker of the sankey', () => {
  const pastAt = () => Date.now() - 300_000;

  test('without agents, Santé says the processor and the memory are not collected (no zero), and Redémarrages stays readable', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto('/c/demote/b/1?tab=health&lu=cpu');
    const side = page.getByTestId('broker-health-side');
    await expect(side).toContainText(/Processeur du broker\s*inconnu/);
    await expect(side).toContainText(/Mémoire de la machine\s*inconnu/);
    await expect(page.getByTestId('broker-health')).toContainText('pas collectés sans agent');
    await page.goto('/c/demote/b/1?tab=health&view=curves');
    await expect(page.getByTestId('health-noagent')).toContainText(/Sans agent/);
    await page.goto('/c/demote/b/1?tab=restarts');
    await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|wait|no|unknown)/);
    await expect(page.getByTestId('broker-three-steps')).toBeVisible();
    await expect(page.getByTestId('broker-restarts-groups')).toContainText('consumer groups touchés');
  });

  test('« Prêt ? » unknown under a silent source says it does not know, and the banner is read with it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    // The same means as the silent source of c16: the real answers, with the fields added.
    await page.route(/\/clusters\/demote\/brokers\/1(\?|$)/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const since = Date.now() - 600_000;
      await route.fulfill({ response: res, json: { ...body, stale_since: since, values_at: since - 60_000, lost: false } });
    });
    await page.route(/\/clusters\/[^/]+\/restart-ready/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (body.ready) Object.assign(body.ready, { verdict: 'unknown', reasons: [] });
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/demote/b/1?tab=restarts');
    await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', 'unknown');
    await expect(page.getByTestId('broker-restarts-indicators-verdict')).toContainText('Koncierge ne peut pas le dire');
    // The gesture stays in its place, closed.
    await expect(page.getByTestId('restart-ready-away')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('broker-mute-banner')).toBeVisible();
  });

  // The bar's gestures at a past date are those of « the bar of the broker » (c10) and the pane's block those of c16 (« at a past date the block is there, says the present only »): only the two panes are read here.
  test('at a past date both panes are read and no gesture is open', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    const at = pastAt();
    await page.goto(`/c/demote/b/1?tab=health&at=${at}`);
    await expect(page.getByTestId('broker-health-top-verdict')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await page.goto(`/c/demote/b/1?tab=restarts&at=${at}`);
    await expect(page.getByTestId('restart-ready-past')).toBeVisible();
    await expect(page.getByTestId('broker-away-past')).toBeVisible();
    // At a past date nothing is judged: the history alone, no step to take.
    await expect(page.getByTestId('broker-restarts-past')).toBeVisible();
    await expect(page.getByTestId('broker-three-steps')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('placement-help')).toHaveCount(0);
  });

  const settle = async (page: Page, tab: 'health' | 'restarts') => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto(`/c/agents/b/1?tab=${tab}`);
    if (tab === 'health') {
      await expect(page.getByTestId('broker-health-top-verdict')).toBeVisible();
      await expect(page.getByTestId('broker-health-disk').first()).toBeVisible();
      await expect(page.getByTestId('broker-health-side')).toBeVisible();
    } else {
      await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|wait|no|unknown)/);
      await expect(page.getByTestId('broker-restarts-past')).toBeVisible();
      await expect(page.getByTestId('broker-three-steps')).toBeVisible();
    }
    return page.evaluate(() => document.documentElement.scrollHeight);
  };

  // Measured at 1338 px after the three steps on one line and the four figures of the impact on one row (c24b); 1419 px since 0.41, the identity and the band standing above every pane (+81 px).
  test('Redémarrages holds in 1,430 px at 1440 x 900 (the broker 1 of the cluster with agents)', async ({ page }) => {
    const h = await settle(page, 'restarts');
    expect(h, `Redémarrages: ${h} px`).toBeLessThanOrEqual(1430);
  });

  // Measured at 1557 px (c24b), at 1191 px after the three curves on one line, the helps in a bubble, the empty banner on one line and the legend of the heat under its grid (c24c).
  test('Santé holds in 1,350 px at 1440 x 900 (the broker 1 of the cluster with agents)', async ({ page }) => {
    const h = await settle(page, 'health');
    expect(h, `Santé: ${h} px`).toBeLessThanOrEqual(1350);
  });

  test('the broker that stops, in the drawing of Redémarrages, carries its figures and their labels', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto('/c/agents/b/1?tab=restarts');
    const safe = page.getByTestId('restart-ready');
    await expect(safe).toContainText('Broker 1');
    await expect(safe).toContainText(/\d\s*partitions?/);
    await expect(safe).toContainText(/mène \d/);
  });
});

// BR-16: the Réglages pane of a broker draws what sets it apart first; « Tout » is the other view. Both come from the collection, never the cluster.
type Setting = { key: string; domain: string; state: string; value?: string; default?: string; hot?: boolean; held?: { value: string; absent?: boolean; brokers: number[] }[] };
type Answer = { read_at?: number; right?: string; failed?: { reason: string; at: number }; settings: Setting[] };
const SETTINGS = /\/clusters\/demo\/brokers\/\d+\/settings(\?|$)/;
const rewrite = (page: Page, how: (body: Answer) => Answer) =>
  page.route(SETTINGS, async (route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: how(await res.json()) });
  });
const isApart = (x: Setting) => x.state === 'apart' || x.state === 'waiting';
// The settings of the broker with nothing apart: what the comparison says is then the only thing that decides.
const allSame = (body: Answer): Answer => ({ ...body, settings: body.settings.map((x) => (isApart(x) ? { ...x, state: 'same', held: undefined } : x)) });

test.describe('the Réglages pane of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const verdict = (page: Page) => page.getByTestId('broker-settings-band-verdict');
  const rows = (page: Page) => page.locator('li[data-testid^="broker-setting-apart-"]');

  test('the gaps are said over the settings of the real answer, or the broker is said set like the others', async ({ page }) => {
    const get = async (path: string) => {
      const r = await page.request.get(`/api/v1/clusters/demo/brokers/${path}`);
      expect(r.ok()).toBe(true);
      return r.json();
    };
    const mine = (await get('1/settings')) as Answer;
    const gaps = (await get('config-gaps')) as { brokers: number };
    await page.goto('/c/demo/b/1?tab=config');
    await expect(verdict(page)).toBeVisible();
    await expect(page.getByTestId('broker-settings-as-all')).toContainText(`${mine.settings.length}`);
    const apart = mine.settings.filter(isApart);
    if (apart.length) await expect(rows(page)).toHaveCount(apart.length);
    else if (gaps.brokers > 1) await expect(verdict(page)).toContainText(gaps.brokers === 2 ? 'Réglé comme l’autre' : `Réglé comme les ${gaps.brokers - 1} autres`);
    else await expect(verdict(page)).toContainText('Rien à comparer');
  });

  test('a gap and a tie are drawn with their values and the brokers that share them (the real answer, completed)', async ({ page }) => {
    const tie: Setting = { key: 'x.tie', domain: 'broker', state: 'apart', value: 'a', held: [{ value: 'a', brokers: [1, 2] }, { value: 'b', brokers: [3, 4] }] };
    let only = false;
    await rewrite(page, (body) => ({
      ...body,
      settings: [
        ...allSame(body).settings,
        tie,
        ...(only
          ? []
          : [
              { key: 'x.gap', domain: 'broker', state: 'apart', value: '5000', held: [{ value: '5000', brokers: [1] }, { value: '1000', brokers: [2, 3, 4] }] },
              { key: 'x.long', domain: 'broker', state: 'apart', value: 'v'.repeat(300), held: [{ value: 'v'.repeat(300), brokers: [1] }, { value: '', absent: true, brokers: [2, 3, 4] }] },
              { key: 'x.other', domain: 'broker', state: 'same', value: '1' },
            ]),
      ],
    }));
    await page.goto('/c/demo/b/1?tab=config');
    await expect(rows(page)).toHaveCount(3);
    const gap = page.getByTestId('broker-setting-apart-x.gap');
    await expect(gap).toContainText('5000');
    await expect(gap).toContainText('1000');
    await expect(gap.locator('ol > li').filter({ hasText: '1000' }).locator('.chip')).toHaveCount(3);
    for (const value of ['a', 'b']) await expect(page.getByTestId('broker-setting-apart-x.tie').locator('ol > li').filter({ has: page.getByTitle(value, { exact: true }) }).locator('.chip')).toHaveCount(2);
    const long = page.getByTestId('broker-setting-apart-x.long');
    await expect(long.getByTitle('v'.repeat(300), { exact: true })).toBeAttached();
    await expect(long).toContainText('absent');
    only = true;
    await page.reload();
    await expect(rows(page)).toHaveCount(1);
    await expect(verdict(page)).toContainText(/majorité/);
  });

  test('« Tout » shows the settings of the broker from the collection; the cluster is never asked for them', async ({ page }) => {
    const asked: string[] = [];
    page.on('request', (r) => {
      if (/\/brokers\/1\/config$/.test(new URL(r.url()).pathname)) asked.push(r.url());
    });
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-band')).toBeVisible();
    await page.getByTestId('broker-settings-as-all').click();
    await expect(page).toHaveURL(/view=all/);
    await page.getByTestId('broker-settings-search').fill('broker.rack');
    await expect(page.getByTestId('broker-setting-broker.rack')).toContainText('dc-a');
    expect(asked).toEqual([]);
  });

  test('a past date says it; a refusal is said in its place; the entries stay', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/b/1?tab=config&view=all&at=${after(s)}`);
    await expect(page.getByTestId('broker-settings-past')).toContainText('À cette date');
    let kept = true;
    await rewrite(page, (body) => ({ ...body, right: 'DescribeConfigs', failed: { reason: 'denied', at: Date.now() }, read_at: kept ? body.read_at : undefined }));
    await page.goto('/c/demo/b/1?tab=config&view=all');
    await expect(page.getByTestId('broker-settings-read')).toHaveAttribute('data-niveau', 'warn');
    await expect(page.getByTestId('broker-settings-all')).toBeVisible();
    kept = false;
    await page.reload();
    await expect(page.getByTestId('broker-settings-refused')).toContainText('DescribeConfigs');
  });
});

// v34 P3b k16: the awkward states of Réglages and Activité. The reply is the real one, rewritten (`route.fetch()`) or cut.
const PAST = () => Date.now() - 300_000;
const gesturesClosed = async (page: Page, why: RegExp) => {
  for (const id of GESTURES) {
    const g = page.getByTestId(id);
    await expect(g, id).toHaveAttribute('aria-disabled', 'true');
    await expect(g, id).toHaveAttribute('aria-description', why);
    await g.click({ force: true });
  }
  await expect(page.getByTestId('placement-help')).toHaveCount(0);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
};

test.describe('the awkward states of Réglages and Activité', () => {
  test('a reader: the gestures stay closed with their reason on both panes, and the reading is intact', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/demote/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-band')).toBeVisible();
    await gesturesClosed(page, /.+/);
    await expect(page.getByTestId('broker-settings-band-verdict')).toBeVisible();
    await page.getByTestId('broker-settings-as-all').click();
    await page.getByTestId('broker-settings-search').fill('broker.rack');
    await expect(page.getByTestId('broker-setting-broker.rack')).toBeVisible();
    await page.goto('/c/demote/b/1?tab=activity&win=1h');
    await expect(page.getByTestId('broker-past')).toBeVisible();
    await gesturesClosed(page, /.+/);
    await expect(page.getByTestId('broker-activity-events-link')).toBeVisible();
    await expect(page.getByTestId('broker-past-reread')).toHaveCount(0);
  });

  test('a past date: the gestures stay closed and say why; Réglages and Activité say whose date their content is', async ({ page }) => {
    await login(page);
    const at = PAST();
    await page.goto(`/c/demote/b/1?tab=config&at=${at}`);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await gesturesClosed(page, /(présent|present)/i);
    await expect(page.getByTestId('broker-settings-past')).toBeVisible();
    await page.goto(`/c/demote/b/1?tab=config&view=all&at=${at}`);
    await expect(page.getByTestId('broker-settings-past')).toBeVisible();
    // The history is that of the date: it is asked for at that date.
    const dated = page.waitForRequest((r) => r.url().includes('/brokers/1/changes') && r.url().includes(`at=${at}`));
    await page.goto(`/c/demote/b/1?tab=activity&win=1h&at=${at}`);
    await dated;
    await expect(page.getByTestId('broker-past')).toBeVisible();
    await gesturesClosed(page, /(présent|present)/i);
  });

  // No difference is claimed: neither the row of the brokers with their ticks, nor the verdict « set like the others ».
  const notClaimed = async (page: Page) => {
    await expect(page.getByTestId('broker-settings-alike')).toHaveCount(0);
    await expect(page.getByTestId('broker-settings-band-verdict')).not.toContainText('Réglé comme');
    await expect(page.locator('li[data-testid^="broker-setting-apart-"]')).toHaveCount(0);
  };
  const GAPS = '**/api/v1/clusters/demo/brokers/config-gaps*';
  const gapsAs = (page: Page, how: (j: { brokers: number; tracked: number; read_at?: number; compared?: number[]; gaps: unknown[] }) => object) =>
    page.route(GAPS, async (route) => {
      const r = await route.fetch();
      await route.fulfill({ response: r, json: how(await r.json()) });
    });

  test('settings not read yet: a sentence, no table, no « identical » claimed', async ({ page }) => {
    await login(page);
    await rewrite(page, ({ read_at: _unused, ...rest }) => ({ ...rest, settings: [] }));
    await gapsAs(page, ({ read_at: _unused, ...rest }) => ({ ...rest, brokers: 0, tracked: 0, compared: [], gaps: [] }));
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-unread')).toBeVisible();
    await expect(page.getByTestId('broker-settings-band-verdict')).toContainText('Réglages non lus');
    await expect(page.getByTestId('broker-settings-bar')).toHaveCount(0);
    await notClaimed(page);
  });

  test('the settings of this broker not read: it is said so, not « identical », and the indicator holds no figure', async ({ page }) => {
    await login(page);
    await rewrite(page, allSame);
    // The real answer, rewritten: the broker 1 is left out of the comparison, the others (2 and 3) are compared among themselves and agree.
    await gapsAs(page, (j) => ({ ...j, brokers: 2, compared: [2, 3], tracked: Math.max(j.tracked ?? 0, 3), gaps: [] }));
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-missing')).toContainText('ne sont pas lus');
    await expect(page.getByTestId('broker-settings-as-gaps')).toContainText('—');
    await expect(page.getByTestId('broker-settings-as-gaps')).not.toContainText(/\b0\b|rien/);
    await notClaimed(page);
    // Another broker of the same answer is compared: it is read as before.
    await page.goto('/c/demo/b/2?tab=config');
    await expect(page.getByTestId('broker-settings-band-verdict')).toContainText('Réglé comme l’autre');
    await expect(page.getByTestId('broker-settings-missing')).toHaveCount(0);
  });

  test('no setting tracked: it is said, nothing is claimed identical', async ({ page }) => {
    await login(page);
    await rewrite(page, allSame);
    await gapsAs(page, (j) => ({ ...j, brokers: Math.max(j.brokers, 2), compared: [1, 2], tracked: 0, gaps: [] }));
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-missing')).toContainText('Aucun réglage n’est suivi');
    await notClaimed(page);
  });

  test('the comparison refused by the server: the failure is said, nothing is claimed identical', async ({ page }) => {
    await login(page);
    await rewrite(page, allSame);
    await page.route(GAPS, (route) => route.fulfill({ status: 500, json: { error: 'down' } }));
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-missing')).toContainText('n’a pas pu être lue');
    await notClaimed(page);
  });

  test('a chronicle that goes down: the activity read before stays, and the failure is said', async ({ page }) => {
    await login(page);
    let cut = false;
    await page.route('**/chronicle?*', (route) => (cut ? route.abort() : route.continue()));
    await page.clock.install();
    await page.goto('/c/chronique/b/1?tab=activity&win=1h');
    await expect(page.getByTestId('broker-past')).toBeVisible();
    await expect(page.getByTestId('broker-past-type-note')).toBeVisible();
    cut = true;
    // The pane reads again once a minute: the clock of the page is moved, no real waiting.
    await page.clock.fastForward(61_000);
    await expect(page.getByTestId('broker-past-reread')).toBeVisible();
    await expect(page.getByTestId('broker-activity')).toContainText('Lecture de');
    await expect(page.getByTestId('broker-past-type-note')).toBeVisible();
  });
});
