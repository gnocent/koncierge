import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// « Prêt à redémarrer ? » on the Redémarrages pane (lot P3a, c16; 0.59: the verdict at the head, the step 1 and the drawing): who may remove the leaders, when, and what the arrival takes.
test.describe('the removal of the leaders from the restarts pane', () => {
  const READY = /\/clusters\/[^/]+\/restart-ready/;
  /** Serves the real answer « ready? » with its verdict forced (the cluster replays its history, so its own verdict is not fixed): `on` says « yes, and it leads partitions », off says « wait ». Only the verdict and the count of leaders are changed. */
  async function forceAnswer(page: Page, state: { on: boolean }) {
    await page.route(READY, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (body.ready) {
        if (state.on) Object.assign(body.ready, { verdict: 'yes', reasons: [], counts: { ...body.ready.counts, leaders: 3, leaders_stuck: 0 } });
        else Object.assign(body.ready, { verdict: 'wait', reasons: [] });
      }
      await route.fulfill({ response: res, json: body });
    });
  }
  const block = (page: Page) => page.getByTestId('restart-ready');
  const verdictSaid = async (page: Page) => {
    await expect(block(page)).toBeVisible();
    await expect(block(page)).toHaveAttribute('data-verdict', /^(yes|wait|no|unknown)/);
  };

  test('a reader reads the answer, is offered nothing, and the reason is said', async ({ page }) => {
    await login(page, 'lecteur');
    await forceAnswer(page, { on: true });
    await page.goto('/c/demote/b/1?tab=restarts');
    await verdictSaid(page);
    await expect(page.getByTestId('broker-restarts-leaders')).toContainText('3');
    const g = page.getByTestId('restart-ready-away');
    await expect(g).toHaveAttribute('aria-disabled', 'true');
    await expect(g).toHaveAttribute('title', /(opérateur|operator)/i);
    await g.click({ force: true });
    await expect(page.getByTestId('placement-help')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a cluster closed to actions offers nothing and says why', async ({ page }) => {
    await login(page);
    await forceAnswer(page, { on: true });
    await page.goto('/c/banc/b/1?tab=restarts');
    await verdictSaid(page);
    await expect(page.getByTestId('broker-restarts-leaders')).toContainText('3');
    const g = page.getByTestId('restart-ready-away');
    await expect(g).toHaveAttribute('aria-disabled', 'true');
    await expect(g).toHaveAttribute('title', /ferm|closed/i);
    await g.click({ force: true });
    await expect(page.getByTestId('placement-help')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('at a past date the pane says the answer is for today, and no answer is asked', async ({ page }) => {
    await login(page);
    const asked: string[] = [];
    page.on('request', (r) => {
      if (READY.test(r.url())) asked.push(r.url());
    });
    await page.goto(`/c/demote/b/1?tab=restarts&at=${Date.now() - 300_000}`);
    await expect(page.getByTestId('restart-ready-past')).toBeVisible();
    await expect(block(page)).toHaveCount(0);
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
    // The page has settled when its other blocks have read; the count is of requests seen, not of time waited.
    await page.waitForLoadState('networkidle');
    expect(asked).toEqual([]);
  });

  test('the form opens on the brokers the answer proposes, and closes when the answer no longer offers it', async ({ page }) => {
    await login(page);
    // A TEST rewrite: the real answer is fetched and only its verdict and its count of leaders change; the second state is the same route answering « wait ».
    const state = { on: true };
    await forceAnswer(page, state);
    await page.goto('/c/demote/b/1?tab=restarts');
    await verdictSaid(page);
    await page.getByTestId('restart-ready-away').click();
    await expect(page.getByTestId('leaders-mode-away')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('away-broker-1')).toHaveAttribute('aria-pressed', 'true');
    // Another scope is another answer, which no longer offers the removal: the form goes with it.
    state.on = false;
    await page.getByTestId('ready-scope-machine').click();
    await expect(block(page)).toHaveAttribute('data-verdict', 'wait');
    await expect(page.getByTestId('restart-ready-away')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('leaders-mode-away')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('the form opened from the answer is brought into the window and holds the focus, never on a button that writes', async ({ page }) => {
    await login(page);
    await forceAnswer(page, { on: true });
    await page.setViewportSize({ width: 1280, height: 520 });
    await page.goto('/c/demote/b/1?tab=restarts');
    await verdictSaid(page);
    await page.getByTestId('restart-ready-away').click();
    const form = page.getByTestId('broker-write-form');
    await expect(form.getByTestId('leaders-mode-away')).toBeVisible();
    await expect(form).toBeFocused();
    const where = await form.evaluate((el) => {
      const r = el.getBoundingClientRect();
      return { inside: r.top >= -1 && r.top < innerHeight && r.bottom > 0, active: el.contains(document.activeElement) && !(document.activeElement as HTMLElement).matches('[data-testid="action-confirm"]') };
    });
    expect(where).toEqual({ inside: true, active: true });
  });

  test('a form opened from the answer closes when the pane is left, and does not reopen alone at the return', async ({ page }) => {
    await login(page);
    await forceAnswer(page, { on: true });
    await page.goto('/c/demote/b/1?tab=restarts');
    await verdictSaid(page);
    await page.getByTestId('restart-ready-away').click();
    await expect(page.getByTestId('leaders-mode-away')).toBeVisible();
    // The answer that justified the form is no longer followed on another pane: the form goes.
    await page.getByTestId('broker-tab-summary').click();
    await expect(page).not.toHaveURL(/tab=restarts/);
    await expect(page.getByTestId('leaders-mode-away')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await page.getByTestId('broker-tab-restarts').click();
    await verdictSaid(page);
    await expect(page.getByTestId('restart-ready-away')).toBeVisible();
    await expect(page.getByTestId('leaders-mode-away')).toHaveCount(0);
  });

  test('the last answer of the present is not kept through a past date: no verdict, no button before the fresh one', async ({ page }) => {
    await login(page);
    await forceAnswer(page, { on: true });
    await page.goto('/c/demote/b/1?tab=restarts');
    await verdictSaid(page);
    await expect(page.getByTestId('restart-ready-away')).toBeVisible();
    // From now on the answer of the present is held until the test lets it go: the state between the return and the fresh reading is observed without waiting.
    let release: () => void = () => {};
    const gate = new Promise<void>((r) => (release = r));
    await page.unroute(READY);
    await page.route(READY, async (route) => {
      await gate;
      const res = await route.fetch();
      const body = await res.json();
      if (body.ready) Object.assign(body.ready, { verdict: 'yes', reasons: [], counts: { ...body.ready.counts, leaders: 3 } });
      await route.fulfill({ response: res, json: body });
    });
    const go = (q: string) =>
      page.evaluate((search) => {
        history.pushState(null, '', `${location.pathname}?${search}`);
        dispatchEvent(new PopStateEvent('popstate'));
      }, q);
    await go(`tab=restarts&at=${Date.now() - 300_000}`);
    await expect(page.getByTestId('restart-ready-past')).toBeVisible();
    await expect(block(page)).toHaveCount(0);
    await expect(page.getByTestId('broker-restarts-indicators')).toHaveCount(0);
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
    await go('tab=restarts');
    await expect(page.getByTestId('restart-ready-past')).toHaveCount(0);
    // The fresh reading is held: neither the old verdict nor its button are drawn.
    await expect(block(page)).toHaveAttribute('data-verdict', '');
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
    release();
    await expect(block(page)).toHaveAttribute('data-verdict', 'yes');
    await expect(page.getByTestId('restart-ready-away')).toBeVisible();
  });

  test('a removal in progress is read on the pane of the broker it takes away; at a past date the line says the present only', async ({ page }) => {
    await login(page);
    // A TEST rewrite: the real answer is fetched and one removal of the broker 3 is added to it (the same way as demote-away-v33).
    await page.route('**/api/v1/clusters/upgrade/leadership-away*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.demotions = [...(body.demotions ?? []), { job: 9001, away: [3], open: 3, ready: 3, not_ready: 0, held: 0, failed: 0, state: 'done', created: Date.now() }];
      body.leaders = { ...body.leaders, '3': 2 };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/upgrade/b/3?tab=restarts');
    await expect(page.getByTestId('leadership-away-9001')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('broker-away-past')).toHaveCount(0);
    await page.goto(`/c/upgrade/b/3?tab=restarts&at=${Date.now() - 300_000}`);
    await expect(page.getByTestId('broker-away-past')).toBeVisible();
    await expect(page.getByTestId('leadership-away')).toHaveCount(0);
    await expect(page.getByTestId('leadership-away-9001')).toHaveCount(0);
  });

  // « Rendre » on the pane of the broker (lot P3a, c22): the band of Opérations, the same guards. A TEST rewrite throughout: the real answer
  // `leadership-away` of the cluster is fetched and only the removals (and the leaders their brokers hold) are added to it, as in demote-away-v33.
  // The date in the past is proved above (c21): `broker-away-past` and no band.
  type Removal = { job: number; away: number[]; open: number; ready: number; not_ready: number; held: number; failed: number; state: string; created: number };
  const removal = (o: Partial<Removal>): Removal => ({ job: 9001, away: [3], open: 3, ready: 3, not_ready: 0, held: 0, failed: 0, state: 'done', created: Date.now(), ...o });
  async function withRemovals(page: Page, cluster: string, list: Removal[]) {
    await page.route(`**/api/v1/clusters/${cluster}/leadership-away*`, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.demotions = [...(body.demotions ?? []), ...list];
      body.leaders = { ...body.leaders, ...Object.fromEntries(list.flatMap((d) => d.away.map((b) => [String(b), 2]))) };
      await route.fulfill({ response: res, json: body });
    });
  }
  /** The gestures of the band are in place, closed, and the reason is said: for a done work and for a paused one. */
  async function gesturesClosed(page: Page, reason: RegExp) {
    await expect(page.getByTestId('leadership-away-9001')).toBeVisible({ timeout: 90_000 });
    for (const tid of ['leadership-away-back', 'leadership-away-back-ready', 'leadership-away-resume']) {
      const g = page.getByTestId(tid);
      await expect(g.first(), tid).toBeVisible();
      for (const one of await g.all()) {
        await expect(one).toHaveAttribute('aria-disabled', 'true');
        await expect(one).toHaveAttribute('title', reason);
      }
    }
    await page.getByTestId('leadership-away-back').first().click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  }

  test('a cluster closed to actions keeps the gestures of « Rendre » in place, closed, with the reason', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page);
    await withRemovals(page, 'banc', [removal({ away: [1] }), removal({ job: 9002, away: [1], state: 'paused' })]);
    await page.goto('/c/banc/b/1?tab=restarts');
    await gesturesClosed(page, /ferm|closed/i);
  });

  test('a reader keeps the gestures of « Rendre » in place, closed, with the reason', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'lecteur');
    await withRemovals(page, 'upgrade', [removal({}), removal({ job: 9002, state: 'paused' })]);
    await page.goto('/c/upgrade/b/3?tab=restarts');
    await gesturesClosed(page, /(opérateur|operator)/i);
  });

  test('« Rendre » is closed while a partition waits, and says how many', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page);
    await withRemovals(page, 'upgrade', [removal({ ready: 0, not_ready: 2, held: 2 })]);
    await page.goto('/c/upgrade/b/3?tab=restarts');
    await expect(page.getByTestId('leadership-away-9001')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('leadership-away-back')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('leadership-away-back-ready')).toHaveCount(0);
    await expect(page.getByTestId('leadership-away-back')).toHaveAttribute('title', /(Rien n.est prêt|Nothing is ready).*2/);
  });

  /** The band of Opérations is in the column of the work of leaders chosen: the forged removal gets its work in the real answer of the progress. */
  async function withLeadersWork(page: Page, cluster: string, job: number) {
    await page.route(`**/api/v1/clusters/${cluster}/operations/live*`, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.work = [...(body.work ?? []), { kind: 'placement.leaders', job, brokers: [3], done: 3, of: 3 }];
      await route.fulfill({ response: res, json: body });
    });
  }

  test('the removal of another broker is not shown on this pane, and is in Opérations', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page);
    // The removal of the broker 1 settles the pane (it is shown); the one of the broker 3 must then be absent, not merely not yet drawn.
    await withRemovals(page, 'upgrade', [removal({ job: 9001, away: [3] }), removal({ job: 9002, away: [1] })]);
    await page.goto('/c/upgrade/b/1?tab=restarts');
    await expect(page.getByTestId('leadership-away-9002')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('leadership-away-9001')).toHaveCount(0);
    await withLeadersWork(page, 'upgrade', 9001);
    await page.goto('/c/upgrade/operations?lu=job:9001');
    await expect(page.getByTestId('leadership-away-9001')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('leadership-away-9002')).toBeVisible();
  });

  test('« Rendre » opens the confirmation of Opérations, on the same removal; nothing is confirmed', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page);
    await withRemovals(page, 'upgrade', [removal({})]);
    const opened = async (url: string) => {
      await page.goto(url);
      await expect(page.getByTestId('leadership-away-9001')).toBeVisible({ timeout: 90_000 });
      await page.getByTestId('leadership-away-back').click();
      const panel = page.getByTestId('action-panel');
      await expect(panel).toBeVisible();
      await expect(panel).toContainText('9001');
      return (await panel.getByRole('heading').first().textContent())?.trim();
    };
    await withLeadersWork(page, 'upgrade', 9001);
    const ops = await opened('/c/upgrade/operations?lu=job:9001');
    const fiche = await opened('/c/upgrade/b/3?tab=restarts');
    expect(fiche).toBe(ops);
    expect(fiche).toMatch(/9001/);
  });

  test('the arrival on the pane takes no focus', async ({ page }) => {
    await login(page);
    await page.goto('/c/demote/b/1?tab=restarts');
    await verdictSaid(page);
    expect(await block(page).evaluate((el) => el.contains(document.activeElement))).toBe(false);
  });

  test('under a silent source the banner is read with the block', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.route(/\/clusters\/demote\/brokers\/1(\?|$)/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const since = Date.now() - 600_000;
      await route.fulfill({ response: res, json: { ...body, stale_since: since, values_at: since - 60_000, lost: false } });
    });
    await page.goto('/c/demote/b/1?tab=restarts');
    await expect(block(page)).toBeVisible();
    await expect(page.getByTestId('broker-mute-banner')).toBeVisible();
    await expect(page.getByTestId('broker-mute-banner')).toBeInViewport();
    await expect(block(page)).toBeInViewport();
  });
});
// One write form at a time on the fiche (k20; the panel is counted: `action-confirm` only stands after a preview): the form of the bar and the one of « Rendre » (Redémarrages) never stand together, and opening one writes nothing.
// A removal still open is not in the suite: the real answer is read and one is added to it, so the band and its « Rendre » are the product's.
test.describe('one write form at a time', () => {
  const seen = async (page: Page) => {
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.url().includes('/api/v1/')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.route('**/clusters/demote/leadership-away', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      await route.fulfill({
        response: r,
        json: { ...j, partial: true, demotions: [{ job: 9001, state: 'done', away: [1], open: 2, ready: 2, not_ready: 0, held: 0, failed: 0, created: 2 }] },
      });
    });
    return writes;
  };

  test('a drain open, then « Rendre »: only the form of « Rendre » stands, nothing is written', async ({ page }) => {
    await login(page);
    const writes = await seen(page);
    await page.goto('/c/demote/b/1');
    await page.getByTestId('broker-drain-action').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await page.getByTestId('broker-tab-restarts').click();
    await page.getByTestId('leadership-away-back').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await expect(page.getByTestId('broker-drain-action')).toHaveAttribute('aria-pressed', 'false');
    // The form of « Rendre » is the one of the card of the pane, not the one the bar opens above it.
    await expect(page.getByTestId('broker-restarts-card').getByTestId('action-panel')).toHaveCount(1);
    await expect(page.getByTestId('broker-write-form')).toHaveCount(0);
    expect(writes).toEqual([]);
  });

  test('« Rendre » open, then a gesture of the bar: only the form of the bar stands, nothing is written', async ({ page }) => {
    await login(page);
    const writes = await seen(page);
    await page.goto('/c/demote/b/1?tab=restarts');
    await page.getByTestId('leadership-away-back').click();
    await expect(page.getByTestId('broker-restarts-card').getByTestId('action-panel')).toHaveCount(1);
    await page.getByTestId('broker-drain-action').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await expect(page.getByTestId('broker-restarts-card').getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('broker-write-form').getByTestId('action-panel')).toHaveCount(1);
    expect(writes).toEqual([]);
  });
});
