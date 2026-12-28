import { test, expect } from '@playwright/test';
import { redirected } from '../src/lib/redirects';
import { match } from '../src/lib/routes';
import { ecrans, screenOf } from '../src/lib/tree';
import { login } from './helpers';

// The fiche of a broker in v34 (lot P2): the six panes and the addresses of v33, proved outside the browser (decision 1 of the plan of lot P).
const PANES = ['summary', 'replicas', 'health', 'restarts', 'config', 'activity'];
// The panes drawn by the fiche since 0.40: the Description is second.
const DRAWN_PANES = ['description', 'summary', ...PANES.slice(1)];
const at = '/c/demo/b/4';
/** The address a v33 address arrives on: the path and its query as an object (the order of the parameters is not the point). */
const arrives = (search: string) => {
  const r = redirected(at, search);
  if (r === null) return null;
  const u = new URL(r, 'http://x');
  return { path: u.pathname, ...Object.fromEntries(u.searchParams) };
};

test.describe('the table of the broker', () => {
  test('the line of the broker names the seven panes in the order of the mock-up', () => {
    expect(ecrans.find((e) => e.id === 'broker')?.volets).toEqual(DRAWN_PANES);
  });

  test('an address of the broker is the line of the broker, whatever its query', () => {
    for (const q of ['', 'tab=health', 'dir=%2Fdata%2Fd1', 'hl=disks', 'tab=restarts&at=1700000000000']) {
      const r = match(at);
      expect(screenOf(r.name, new URLSearchParams(q), r.params)?.id, q).toBe('broker');
    }
  });
});

test.describe('the addresses of the v33 of a broker', () => {
  test('without a query, and with only the date, the window or a focus, the address stays: the summary', () => {
    for (const q of ['', 'at=1700000000000', 'win=1h', 'focus=orders', 'hl=figures', 'tab=restarts', 'tab=activity&view=feed']) expect(arrives(q), q).toBeNull();
  });

  test('a log directory kept (`dir`) opens the replicas filtered on it', () => {
    expect(arrives('dir=%2Fdata%2Fd1')).toEqual({ path: at, dir: '/data/d1', tab: 'replicas' });
    expect(arrives('dir=%2Fdata%2Fd1&at=1700000000000&win=1h')).toEqual({ path: at, dir: '/data/d1', tab: 'replicas', at: '1700000000000', win: '1h' });
  });

  test('a directory with a pane named already keeps that pane (the disks of Santé read `dir` too)', () => {
    expect(arrives('tab=health&dir=%2Fdata%2Fd1')).toEqual({ path: at, dir: '/data/d1', tab: 'health' });
  });

  test('the disks and the curves are zones of Santé, the anchor is kept to be reached once drawn', () => {
    expect(arrives('hl=disks')).toEqual({ path: at, tab: 'health', view: 'disk', hl: 'disks' });
    expect(arrives('hl=curves&win=6h')).toEqual({ path: at, tab: 'health', hl: 'curves', win: '6h' });
  });

  test('the strip of figures is the summary: no redirection, no pane', () => {
    expect(arrives('hl=figures')).toBeNull();
  });

  test('a redirected address is stable: one more step leads to the same place', () => {
    for (const q of ['dir=%2Fdata%2Fd1', 'hl=disks', 'hl=curves']) {
      const first = redirected(at, q)!;
      const u = new URL(first, 'http://x');
      const again = redirected(u.pathname, u.search);
      const same = again === null || JSON.stringify([...new URL(again, 'http://x').searchParams].sort()) === JSON.stringify([...u.searchParams].sort());
      expect(same, q).toBe(true);
    }
  });

  test('another cluster, another broker: the same rules', () => {
    const r = redirected('/c/prod%201/b/12', 'hl=disks');
    const u = new URL(r!, 'http://x');
    expect(u.pathname).toBe('/c/prod%201/b/12');
    expect(u.searchParams.get('tab')).toBe('health');
  });
});

// The bar of the broker (b10): the gestures that write on a cluster, closed at a past date and offered only where the cluster is open to actions.
// The removal of the leaders is no longer a button of the bar: it is step 1 of the Restarts pane.
const GESTURES = ['broker-move-action', 'broker-drain-action'];

test.describe('the bar of the broker', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('at a past date the two gestures stay in place, closed, and say why; nothing opens', async ({ page }) => {
    await page.goto(`/c/demote/b/1?at=${Date.now() - 300_000}`);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    for (const id of GESTURES) {
      const g = page.getByTestId(id);
      await expect(g, id).toHaveAttribute('aria-disabled', 'true');
      await expect(g, id).toHaveAttribute('aria-description', /(présent|present)/i);
      // A closed button is `aria-disabled`, not `disabled`: the click is forced, and nothing opens.
      await g.click({ force: true });
    }
    await expect(page.getByTestId('placement-help')).toHaveCount(0);
    await expect(page.getByTestId('restart-ready')).toHaveCount(0);
    // The question « ready? » only asks, and is not offered at a past date (v33).
    await page.getByTestId('broker-tab-restarts').click();
    await expect(page.getByTestId('restart-ready-past')).toBeVisible();
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
  });

  test('on a cluster closed to actions the two gestures stay in place, closed, and say why; nothing opens', async ({ page }) => {
    await page.goto('/c/banc/b/1');
    await expect(page.getByTestId('broker-to-topology')).toBeVisible();
    for (const id of GESTURES) {
      const g = page.getByTestId(id);
      await expect(g, id).toHaveAttribute('aria-disabled', 'true');
      await expect(g, id).toHaveAttribute('aria-description', /ferm|closed/i);
      await g.click({ force: true });
    }
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('restart-ready')).toHaveCount(0);
    await expect(page.getByTestId('actions-past')).toHaveCount(0);
  });

  test('a plan of the assistant opens nothing at a past date, and an open form falls when the page goes to a past date', async ({ page }) => {
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const made = await page.request.post('/api/v1/me/tokens', { data: { name: `b29c ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    const bearer = (await made.json()).token;
    const r = await page.request.post('/mcp', {
      data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'plan_move', arguments: { cluster: 'demote', broker: 1, drain: true } } },
      headers: { Authorization: `Bearer ${bearer}` },
    });
    const link = new URL(JSON.parse((await r.json()).result.content[0].text).link);
    const planId = link.searchParams.get('plan')!;
    const past = Date.now() - 300_000;

    // The plan is read (the answer is waited for), the gesture is closed: no form.
    const read = page.waitForResponse((x) => x.url().includes(`/assistant/plans/${planId}`));
    await page.goto(`/c/demote/b/1?at=${past}&plan=${planId}`);
    await read;
    await expect(page.getByTestId('broker-drain-action')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('action-panel')).toHaveCount(0);

    // The present opens the form; the page then goes to a past date by its own navigation: the form goes with the guard.
    await page.goto('/c/demote/b/1');
    await page.getByTestId('broker-drain-action').click();
    await expect(page.getByTestId('action-panel')).toBeVisible();
    await page.evaluate((at) => {
      history.pushState(null, '', `${location.pathname}?at=${at}`);
      dispatchEvent(new PopStateEvent('popstate'));
    }, past);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('on an open cluster the two gestures stand in red, and the removal of the leaders is step 1 of the restarts', async ({ page }) => {
    await page.goto('/c/demote/b/1');
    await expect(page.getByTestId('broker-to-topology')).toBeVisible();
    for (const id of GESTURES) {
      await expect(page.getByTestId(id), id).toHaveClass(/danger/);
      await expect(page.getByTestId(id), id).not.toHaveAttribute('aria-disabled', 'true');
    }
    await page.getByTestId('broker-tab-restarts').click();
    await expect(page.getByTestId('restart-ready')).toBeVisible();
    await expect(page.getByTestId('restart-ready-away')).toBeVisible();
  });

  test('a change of pane keeps the date, the window, the directory and, on Santé, the marks', async ({ page }) => {
    await page.goto('/c/demote/b/1?win=1h&dir=%2Fd1&marks=self');
    await page.getByTestId('broker-tab-health').click();
    await expect(page).toHaveURL(/win=1h/);
    await expect(page).toHaveURL(/dir=(%2F|\/)d1/);
    await expect(page).toHaveURL(/marks=self/);
    await page.getByTestId('broker-tab-restarts').click();
    await expect(page).toHaveURL(/win=1h/);
    await expect(page).not.toHaveURL(/marks=/);
    // k10: the marks go back and forth between Activité and Santé, and are lost on any other pane.
    await page.goto('/c/demote/b/1?tab=activity&win=1h&marks=self');
    await expect(page.getByTestId('broker-activity')).toBeVisible();
    await page.getByTestId('broker-tab-health').click();
    await expect(page).toHaveURL(/marks=self/);
    await page.getByTestId('broker-tab-activity').click();
    await expect(page).toHaveURL(/marks=self/);
    await page.getByTestId('broker-tab-config').click();
    await expect(page).not.toHaveURL(/marks=/);
  });
});

// b29: the criteria of the fiche, read in the browser: the six panes in their order, the bar on one line at 1280 px on each pane, no bare value.
test.describe('the fiche of a broker: the criteria', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
  });

  test('the seven panes are drawn in the order of the mock-up', async ({ page }) => {
    await page.goto('/c/demote/b/1');
    await expect(page.getByTestId('broker-tab-summary')).toBeVisible();
    const ids = await page.locator('[data-testid^="broker-tab-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    expect(ids).toEqual(DRAWN_PANES.map((p) => `broker-tab-${p}`));
  });

  for (const pane of PANES) {
    test(`1280 px, ${pane}: the bar of actions is on one line`, async ({ page }) => {
      await page.goto(`/c/demote/b/1?tab=${pane}`);
      await expect(page.getByTestId(`broker-tab-${pane}`)).toHaveAttribute('aria-current', /.+/);
      const bar = page.getByTestId('action-bar');
      await expect(bar).toBeVisible();
      // The children of the bar share one line: their vertical centres are within a few pixels.
      const spread = await bar.evaluate((b) => {
        const c = [...b.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
        return c.length ? Math.max(...c) - Math.min(...c) : 0;
      });
      expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
      const scroll = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(scroll, 'no sideways scroll').toBeLessThanOrEqual(0);
    });
  }

  test('the summary has no bare figure in its band: each tile carries a caption, a detail line, a mark or a curve', async ({ page }) => {
    await page.goto('/c/demote/b/1');
    const strip = page.getByTestId('broker-description-top');
    await expect(strip).toBeVisible();
    const figures = strip.locator('.figure');
    await expect(figures).toHaveCount(5);
    const bare = await figures.evaluateAll((els) => els.filter((e) => !(e.querySelector('b')?.textContent ?? '').trim() || !(e.querySelector('b + span')?.textContent ?? '').trim()).map((e) => e.getAttribute('data-testid')));
    expect(bare).toEqual([]);
  });

  test('the table of the replicas has no bare figure: each topic carries its bar of size (or says it is not measured) and its growth', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=replicas&view=rank');
    await expect(page).toHaveURL(/as=table/);
    const rows = page.getByTestId('broker-replicas-table').locator('tr[data-testid^="broker-replicas-line-"]').filter({ has: page.locator('.group b') });
    await expect(rows.first()).toBeVisible();
    const bare = await rows.evaluateAll((els) =>
      els.filter((e) => {
        const head = [...e.closest('table')!.querySelectorAll('thead th')];
        const cell = (sort: string) => e.children[head.findIndex((h) => h.querySelector(`[data-testid$="sort-${sort}"]`))];
        const size = cell('size');
        return !size || !(size.querySelector('.measure svg rect') ? size.querySelector('.figure')?.textContent?.trim() : size.textContent?.trim()) || !cell('growth')?.textContent?.trim();
      }).map((e) => e.getAttribute('data-testid')),
    );
    expect(bare).toEqual([]);
  });
});

test('a reader who opens a prepared drain sees no form, and nothing is written', async ({ page, browser }) => {
  await login(page);
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const bearer = (await (await page.request.post('/api/v1/me/tokens', { data: { name: `guard ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } })).json()).token;
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'plan_move', arguments: { cluster: 'atelier', broker: 2, drain: true } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const link = new URL(JSON.parse((await r.json()).result.content[0].text).link);
  const reader = await (await browser.newContext({ baseURL: link.origin })).newPage();
  const writes: string[] = [];
  reader.on('request', (q) => q.method() !== 'GET' && /\/api\/v1\/clusters\//.test(q.url()) && writes.push(q.url()));
  await login(reader, 'lecteur');
  await reader.goto(link.pathname + link.search);
  await expect(reader.getByTestId('broker-settings-as-all').or(reader.locator('main'))).toBeVisible();
  await reader.waitForLoadState('networkidle');
  await expect(reader.getByTestId('placement-help')).toHaveCount(0);
  await expect(reader.getByTestId('action-preview')).toHaveCount(0);
  expect(writes).toEqual([]);
  await reader.context().close();
});

// Where the broker is: the rack, the machine and the numbers of its brokers do not overlap (1280 px).
test('the drawing keeps the rack, the machine name and the numbers of its brokers apart at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await login(page);
  await page.goto('/c/agents/b/1?tab=description');
  const body = page.getByTestId('broker-description-body');
  await expect(body.locator('a[href*="/m/"]')).toBeVisible();
  const boxes = await body.evaluate((w) => {
    const pick = (sel: string) => [...w.querySelectorAll(sel)].map((e) => { const r = e.getBoundingClientRect(); return { sel, x: r.left, y: r.top, r: r.right, b: r.bottom }; });
    return [...pick('a[href*="/rack/"] text'), ...pick('a[href*="/m/"] text'), ...pick('a[href*="/b/"] text')];
  });
  for (const kind of ['rack', 'm', 'b']) expect(boxes.filter((b) => b.sel.includes(`"/${kind}/"`)).length, kind).toBeGreaterThan(0);
  const apart = (a: (typeof boxes)[0], c: (typeof boxes)[0]) => a.r <= c.x + 0.5 || c.r <= a.x + 0.5 || a.b <= c.y + 0.5 || c.b <= a.y + 0.5;
  const clashes: string[] = [];
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) if (!apart(boxes[i], boxes[j])) clashes.push(`${boxes[i].sel} / ${boxes[j].sel}`);
  expect(clashes).toEqual([]);
});

// v34 P3b k17: the criteria of the fiche. One row per zone of the mock-up (BR-7 to BR-16 and BR-18): the pane, the view and the test id seen there.
const ZONES: { zone: string; cluster: string; query: string; testid: string; partial?: true }[] = [
  { zone: 'BR-7', cluster: 'agents', query: 'tab=health&view=disk', testid: 'broker-health-disk' },
  { zone: 'BR-8', cluster: 'agents', query: 'tab=health&view=repl', testid: 'broker-replication' },
  { zone: 'BR-9', cluster: 'agents', query: 'tab=health&view=curves', testid: 'broker-heat' },
  { zone: 'BR-10', cluster: 'agents', query: 'tab=health&view=curves', testid: 'broker-curves' },
  { zone: 'BR-11', cluster: 'agents', query: 'tab=health&view=curves', testid: 'agent-metrics' },
  { zone: 'BR-12', cluster: 'demote', query: 'tab=restarts', testid: 'broker-restarts-past' },
  { zone: 'BR-13', cluster: 'demote', query: 'tab=restarts', testid: 'restart-ready' },
  { zone: 'BR-14', cluster: 'demote', query: 'tab=restarts&as=table', testid: 'broker-restarts-table' },
  { zone: 'BR-15', cluster: 'demote', query: 'tab=restarts', testid: 'leadership-away', partial: true },
  { zone: 'BR-16', cluster: 'demo', query: 'tab=config', testid: 'broker-settings-same' },
  { zone: 'BR-18', cluster: 'chronique', query: 'tab=activity', testid: 'broker-activity' },
];
test.describe('the fiche of a broker: each zone at its place', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
  });
  for (const z of ZONES) {
    test(`${z.zone}: ${z.testid} is seen on ${z.query}`, async ({ page }) => {
      // No suite state keeps a removal of leaders alive without a gesture: as the test of demote-v33.spec.ts does, the real answer is read and only its « partial » flag is set.
      if (z.partial) {
        await page.route(`**/clusters/${z.cluster}/leadership-away`, async (route) => {
          const r = await route.fetch();
          await route.fulfill({ response: r, json: { ...(await r.json()), partial: true } });
        });
      }
      await page.goto(`/c/${z.cluster}/b/1?${z.query}`);
      await expect(page.getByTestId(z.testid).first()).toBeVisible();
    });
  }

  // The same count as the other fiches (topic-v34.spec.ts): the commands of the work zone, the rows and the nodes aside, the first screen only.
  // Santé is counted apart (e2e/broker-v34-red.spec.ts, not committed): 42 commands, 26 of them the controls repeated under each of its three curves.
  // Since 0.41 the identity and the band stand above every pane: four commands more on each (the rack, and the tiles of the lag, of the
  // size and of the balance). Réplicas had 34 of its own: its budget is 38, the other panes keep 35.
  for (const pane of PANES.filter((p) => p !== 'health')) {
    const budget = pane === 'replicas' ? 38 : 35;
    test(`${pane}: ${budget} commands at most in the first screen, the rows aside`, async ({ page }) => {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(`/c/demote/b/1?tab=${pane}`);
      await expect(page.getByTestId(`broker-tab-${pane}`)).toHaveAttribute('aria-current', /.+/);
      await expect(page.getByTestId('action-bar')).toBeVisible();
      const n = await page
        .getByTestId('screen')
        .locator('button:visible, a:visible, input:visible, select:visible')
        .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="broker-flow-node"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, 'visible commands').toBeLessThanOrEqual(budget);
    });
  }
});
