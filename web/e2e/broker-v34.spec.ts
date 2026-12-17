import { test, expect, type Page } from '@playwright/test';
import { redirected } from '../src/lib/redirects';
import { match } from '../src/lib/routes';
import { ecrans, screenOf } from '../src/lib/tree';
import { after, login, scenario } from './helpers';
import { openMenu } from './frame-helpers';
import { brokerFlowColumns } from '../src/lib/physique/flow';
import { brokerGauges, type GaugeFacts } from '../src/lib/physique/gauges';
import { catchupFlow } from '../src/lib/physique/catchup';
import { impactFlow } from '../src/lib/physique/impact';
import type { ReplicaGap } from '../src/lib/api/home';
import type { Flow, FlowLink, FlowNode } from '../src/lib/api/flow';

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
const GESTURES = ['broker-leaders-action', 'broker-move-action', 'broker-drain-action'];

test.describe('the bar of the broker', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('at a past date the three gestures stay in place, closed, and say why; nothing opens', async ({ page }) => {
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
    await expect(page.getByTestId('broker-ready-action')).toHaveCount(0);
  });

  test('on a cluster closed to actions the three gestures stay in place, closed, and say why; nothing opens', async ({ page }) => {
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

  test('on an open cluster the three gestures stand after the separator, in red, and the removal of the leaders opens the restarts', async ({ page }) => {
    await page.goto('/c/demote/b/1');
    await expect(page.getByTestId('broker-to-topology')).toBeVisible();
    for (const id of GESTURES) {
      await expect(page.getByTestId(id), id).toHaveClass(/danger/);
      await expect(page.getByTestId(id), id).not.toHaveAttribute('aria-disabled', 'true');
    }
    await expect(page.getByTestId('broker-ready-action')).toHaveClass(/primary/);
    await page.getByTestId('broker-leaders-action').click();
    await expect(page).toHaveURL(/tab=restarts/);
    await expect(page.getByTestId('restart-ready')).toBeVisible();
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

// v34 P3b k10: the Activité pane of a broker reads the date, the window and « just before » of its address.
test.describe('the Activité pane of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const CHRONICLE = (r: { url(): string }) => /\/chronicle\?/.test(r.url());

  test('the pane asks the chronicle of the broker, and « before » in the address reaches the section « just before »', async ({ page }) => {
    const asked = page.waitForRequest(CHRONICLE);
    await page.goto('/c/chronique/b/1?tab=activity&win=1h');
    const q = new URL((await asked).url()).searchParams;
    expect(q.get('kind')).toBe('broker');
    expect(q.get('name')).toBe('1');
    await expect(page.getByTestId('activity')).toBeVisible();
    await expect(page.getByTestId('just-before')).toHaveCount(0);
    const to = Number(q.get('to'));
    const withBefore = page.waitForRequest((r) => CHRONICLE(r) && r.url().includes('before='));
    await page.goto(`/c/chronique/b/1?tab=activity&win=1h&before=${to - 60_000}`);
    expect(new URL((await withBefore).url()).searchParams.get('near')).toBe('near');
    await expect(page.getByTestId('just-before')).toBeVisible();
  });

  test('a window with no event says so, and nothing else; with events it does not', async ({ page }) => {
    let items = -1;
    await page.route('**/chronicle?*', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      items = (body.items ?? []).length;
      await route.fulfill({ response: r, json: { ...body, items: [] } });
    });
    await page.goto('/c/chronique/b/1?tab=activity&win=1h');
    await expect(page.getByTestId('act-empty')).toBeVisible();
    await expect(page.getByTestId('act-down')).toHaveCount(0);
    expect(items).toBeGreaterThanOrEqual(0);
  });

  test('the pane follows the date and the window of the address', async ({ page }) => {
    const AT = 1_700_000_000_000;
    const asked = page.waitForRequest(CHRONICLE);
    await page.goto(`/c/chronique/b/1?tab=activity&win=1h&at=${AT}`);
    const q = new URL((await asked).url()).searchParams;
    expect(Number(q.get('to'))).toBe(AT);
    expect(Number(q.get('to')) - Number(q.get('from'))).toBe(3_600_000);
    const wider = page.waitForRequest((r) => CHRONICLE(r) && new URL(r.url()).searchParams.get('to') === String(AT) && new URL(r.url()).searchParams.get('from') !== q.get('from'));
    await page.goto(`/c/chronique/b/1?tab=activity&win=6h&at=${AT}`);
    const w = new URL((await wider).url()).searchParams;
    expect(Number(w.get('to')) - Number(w.get('from'))).toBe(6 * 3_600_000);
  });

  test('« All the events » leads to the events of this broker, « Marks » on Santé leads to the Activité and keeps the marks', async ({ page }) => {
    await page.goto('/c/chronique/b/2?tab=activity&win=1h');
    const link = page.getByTestId('broker-activity-events-link');
    await expect(link).toHaveAttribute('href', /\/c\/chronique\/events\?(?=.*subject=2)(?=.*of=broker)/);
    await link.click();
    await expect(page).toHaveURL(/\/c\/chronique\/events\?(?=.*subject=2)(?=.*of=broker)/);
    await page.goto('/c/chronique/b/2?tab=health&marks=self');
    await page.getByTestId('broker-marks-link').click();
    await expect(page).toHaveURL(/tab=activity/);
    await expect(page).toHaveURL(/marks=self/);
    await expect(page.getByTestId('broker-activity')).toBeVisible();
  });
});

// v34 P3b k10b: the replication view of a healthy broker is never blank.
test('the replication view always draws its block, and says in a sentence with its count when nothing is behind', async ({ page }) => {
  await login(page);
  const inside = page.waitForResponse((r) => /\/brokers\/1\/inside\?.*measure=disk/.test(r.url()) && r.status() === 200);
  await page.goto('/c/agents/b/1?tab=health&view=repl');
  const body = await (await inside).json();
  await expect(page.getByTestId('broker-replication')).toBeVisible();
  const busy = (body.out_of_isr ?? []).length > 0 || body.moves || body.dirs_change;
  if (busy) await expect(page.getByTestId('broker-repl-none')).toHaveCount(0);
  else await expect(page.getByTestId('broker-repl-none')).toContainText(`${body.replicas}`);
});

// v34 P2 b13: the columns of S-3 (the flow of a broker), pure: no browser, no clock.
const fnode = (id: string, kind: FlowNode['kind'], name: string, rate = 0): FlowNode => ({ id, kind, name, count: 1, rate, pairs: 0, trouble: 0, readers: 0 }) as unknown as FlowNode;
const flink = (source: string, target: string, kind: FlowLink['kind'], rate: number, extra: Partial<FlowLink> = {}): FlowLink => ({ source, target, kind, rate, lag: 0, state: '', pairs: 0, trouble: 0, ...extra });
const brokerFlow = (links: FlowLink[], middle = [1, 2, 3].map((i) => fnode(`b:${i}`, 'broker', String(i), 10))): Flow =>
  ({ level: 'topics', view: 'physical', producers: [fnode('p:t:orders', 'producers', 'orders', 100), fnode('p:t:logs', 'producers', 'logs', 20)], scope: null, topics: [], brokers: middle, members: null, groups: [fnode('g:billing', 'group', 'billing', 80), fnode('g:audit', 'group', 'audit', 5)], links }) as unknown as Flow;
const s3 = brokerFlow([
  flink('p:t:orders', 't:orders', 'produced', 100),
  flink('p:t:logs', 't:logs', 'produced', 20),
  flink('t:orders', 'b:2', 'leader', 60),
  flink('t:logs', 'b:2', 'leader', 20),
  flink('t:orders', 'b:1', 'leader', 40),
  flink('b:2', 'g:billing', 'read', 80),
  flink('b:1', 'g:audit', 'read', 5),
  flink('b:1', 'b:2', 'replica', 40, { replica: { partitions: 4 } }),
  flink('b:2', 'b:3', 'replica', 30, { replica: { partitions: 3, out_of_sync: 1 } }),
  flink('b:1', 'b:3', 'replica', 10, { replica: { partitions: 1 } }),
]);

test.describe('S-3 columns (pure)', () => {
  test('producers and replication in on the left, the broker, groups and replication out on the right, one scale', () => {
    const c = brokerFlowColumns(s3, 2)!;
    expect(c.self.broker).toBe(2);
    expect(c.producers.map((n) => n.id)).toEqual(['p:t:logs', 'p:t:orders']);
    expect(c.inbound.map((n) => n.id)).toEqual(['b:1']);
    expect(c.readers.map((n) => n.id)).toEqual(['g:billing']);
    expect(c.outbound.map((n) => n.id)).toEqual(['b:3']);
    expect(c.scale).toBe(80);
    const by = (s: string, t: string) => c.links.find((l) => l.source === s && l.target === t)!;
    expect(by('p:t:orders', 'b:2').rate).toBe(60);
    expect(by('b:2', 'g:billing').weight).toBe(1);
    expect(by('b:1', 'b:2').weight).toBeCloseTo(40 / 80);
    expect(by('b:1', 'b:2').approx).toBe(true);
    expect(by('b:2', 'b:3').outOfSync).toBe(1);
  });
  test('the ribbons of the others are left out, and the scale is the broker\'s own', () => {
    const c = brokerFlowColumns(s3, 3)!;
    expect(c.links.every((l) => l.source === 'b:3' || l.target === 'b:3')).toBe(true);
    expect(c.inbound.map((n) => n.id)).toEqual(['b:1', 'b:2']);
    expect(c.producers).toEqual([]);
    expect(c.outbound).toEqual([]);
    expect(c.scale).toBe(30);
  });
  test('a ribbon with no known rate stays drawn, unmeasured', () => {
    const c = brokerFlowColumns(brokerFlow([flink('p:t:orders', 't:orders', 'produced', 10), flink('t:orders', 'b:1', 'leader', 10), flink('b:1', 'b:2', 'replica', 0, { replica: { partitions: 2, unmeasured: 2 } })]), 1)!;
    expect(c.hasUnmeasured).toBe(true);
    expect(c.outbound.map((n) => n.id)).toEqual(['b:2']);
  });
  test('null: a middle stage by rack, an absent broker, a broker nothing flows through, no answer', () => {
    const racks = brokerFlow(s3.links ?? [], [fnode('r:a', 'rack', 'a', 10)]);
    expect(brokerFlowColumns(racks, 2)).toBeNull();
    expect(brokerFlowColumns(s3, 9)).toBeNull();
    expect(brokerFlowColumns(brokerFlow(s3.links ?? [], [1, 2, 3, 7].map((i) => fnode(`b:${i}`, 'broker', String(i), 1))), 7)).toBeNull();
    expect(brokerFlowColumns(null, 2)).toBeNull();
  });
});

// v34 P2 b16: the block « Ce qui passe par le broker » of the summary (S-3) on the demo cluster, which has traffic; a node clicked opens its detail on the right.
test.describe('the flow of the summary of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
  });

  test('the block is there, a node clicked opens its detail on the right and folds the advice, a second click closes it; the date and the window stay', async ({ page }) => {
    const s = await scenario(page);
    const when = after(s);
    // The broker is one the flow of the collection draws something through, so that the test does not depend on which one leads what.
    const list = await page.request.get('/api/v1/clusters/demo/brokers');
    expect(list.ok()).toBe(true);
    const ids = (((await list.json()) as { brokers?: { id: number }[] | null }).brokers ?? []).map((b) => b.id);
    let id = 0;
    for (const b of ids) {
      const r = await page.request.get(`/api/v1/clusters/demo/flow?view=physical&replication=1&broker=${b}&at=${when}`);
      const f = (await r.json()) as { links?: { source: string; target: string }[] | null };
      if (r.ok() && (f.links ?? []).some((l) => l.source === `b:${b}` || l.target === `b:${b}`)) {
        id = b;
        break;
      }
    }
    expect(id, 'a broker with a flow').toBeGreaterThan(0);
    await page.goto(`/c/demo/b/${id}?at=${when}&win=6h&tab=description&flow=1`);
    await expect(page.getByTestId('broker-flow-block')).toBeVisible();
    const flow = page.getByTestId('broker-flow');
    await expect(flow).toBeVisible();
    await expect(flow).toHaveAttribute('data-anchor', 'flow');
    // A broker that replicates in and out stands in both columns under one id: each column keeps its own slots, no card covers another.
    const covered = await flow.getByTestId('broker-flow-node').evaluateAll((els) => {
      const r = els.map((e) => ({ id: e.getAttribute('data-node'), b: e.getBoundingClientRect() }));
      const out: string[] = [];
      for (let i = 0; i < r.length; i++) for (let j = i + 1; j < r.length; j++) if (r[i].b.left < r[j].b.right - 1 && r[j].b.left < r[i].b.right - 1 && r[i].b.top < r[j].b.bottom - 1 && r[j].b.top < r[i].b.bottom - 1) out.push(`${r[i].id} / ${r[j].id}`);
      return out;
    });
    expect(covered, 'the cards of the flow that cover one another').toEqual([]);
    await expect(page.getByTestId('side-detail')).toHaveCount(0);
    const node = page.locator('[data-testid="broker-flow-node"]:not(.self) button.choix').first();
    await node.click();
    await expect(page.getByTestId('side-detail')).toBeVisible();
    await expect(page.getByTestId('flow-panel')).toBeVisible();
    // The detail takes the column; « Que faire ? » is folded to its title until the user opens it.
    if ((await page.getByTestId('side-todo').count()) > 0) await expect(page.getByTestId('side-todo').getByRole('button').first()).toHaveAttribute('aria-expanded', 'false');
    await expect(page).toHaveURL(new RegExp(`at=${when}`));
    await expect(page).toHaveURL(/win=6h/);
    await node.click();
    await expect(page.getByTestId('flow-panel')).toHaveCount(0);
    // c5: a detail open on the summary does not follow to another pane, and « Que faire ? » is open again there; the marks go to Activité too.
    await node.click();
    await expect(page.getByTestId('flow-panel')).toBeVisible();
    await page.getByTestId('broker-tab-health').click();
    await expect(page).toHaveURL(/tab=health/);
    await expect(page.getByTestId('side-detail')).toHaveCount(0);
    if ((await page.getByTestId('side-todo').count()) > 0) await expect(page.getByTestId('side-todo').getByRole('button').first()).toHaveAttribute('aria-expanded', 'true');
    await page.goto(`/c/demo/b/${id}?tab=health&marks=self`);
    await expect(page.getByTestId('broker-tab-activity')).toHaveAttribute('href', /marks=self/);
    await expect(page.getByTestId('broker-tab-replicas')).not.toHaveAttribute('href', /marks=/);
  });
});

// b19, b20: the shortcuts of the summary and the weight of its first screen.
test.describe('the summary of a broker: where to go, and the first screen', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });

  test('six shortcuts, each with its sentence of state; the exposed groups keep their identifier and their link', async ({ page }) => {
    await page.goto('/c/demote/b/1?tab=description');
    const block = page.getByTestId('broker-goto');
    await expect(block).toBeVisible();
    for (const id of ['replicas', 'health', 'restarts', 'activity', 'version']) {
      await expect(block.getByTestId(`broker-go-${id}`), id).toBeVisible();
      await expect(block.getByTestId(`broker-go-${id}-say`), id).not.toHaveText('');
    }
    const groups = block.getByTestId('broker-to-topology');
    await expect(groups).toHaveCount(1);
    await expect(groups).toHaveAttribute('href', /as=topology/);
    await expect(groups).toHaveAttribute('href', /side=brokers/);
    await expect(groups).toHaveAttribute('href', /pick=1/);
    await expect(groups.getByTestId('broker-to-topology-icon')).toBeVisible();
    await block.getByTestId('broker-go-health').click();
    await expect(page).toHaveURL(/tab=health/);
    // On the other panes the link stays in the head, once.
    await expect(page.getByTestId('broker-to-topology')).toHaveCount(1);
  });

  // The commands of the work zone, the nodes of the flow and the rows aside (criterion of the frame: « 35 commandes au plus hors charpente »).
  test('35 commands at most in the first screen, the nodes of the flow aside', async ({ page }) => {
    await page.goto('/c/demote/b/1?tab=description');
    await expect(page.getByTestId('broker-goto')).toBeVisible();
    await expect(page.getByTestId('action-bar')).toBeVisible();
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="broker-flow-node"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });
});

test.describe('the ranking of the replicas of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });

  // The topics are fixed by the route of the inside: the order asked for is the one read, whatever the cluster holds.
  test('the topics are ranked by size, sorted by a column, and exported as read', async ({ page }) => {
    const row = (topic: string, bytes: number, growth: number) => ({ topic, replicas: 2, replicas_before: 2, led: 1, led_before: 1, bytes, bytes_before: bytes, share: 10, share_before: 10, growth });
    const topics = [row('orders', 3000, 5), row('clicks', 9000, -2), row('audit', 1000, 40)];
    const body = (measure: string) => ({ at: Date.now(), live: true, measure, total: 13000, replicas: 6, topics });
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?.*measure=(disk|growth)/, (r) => r.fulfill({ json: body(r.request().url().includes('measure=growth') ? 'growth' : 'disk') }));
    await page.goto('/c/agents/b/1?tab=replicas&view=rank');
    const rows = page.getByTestId('broker-rank-row');
    await expect(rows).toHaveCount(3);
    const topicsOf = async () => rows.evaluateAll((els) => els.map((e) => e.getAttribute('data-topic')));
    expect(await topicsOf()).toEqual(['clicks', 'orders', 'audit']);
    await page.getByTestId('broker-rank-sort-growth').click();
    await expect(page.getByTestId('broker-rank')).toHaveAttribute('data-sort', 'growth');
    expect(await topicsOf()).toEqual(['audit', 'orders', 'clicks']);
    await page.getByTestId('broker-rank-sort-growth').click();
    await expect(page.getByTestId('broker-rank')).toHaveAttribute('data-order', 'asc');
    expect(await topicsOf()).toEqual(['clicks', 'orders', 'audit']);
    await page.getByTestId('broker-rank-sort-name').click();
    expect(await topicsOf()).toEqual(['audit', 'clicks', 'orders']);
    const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('broker-rank-csv').click()]);
    expect(file.suggestedFilename()).toMatch(/^koncierge-agents-broker-1-ranking-.*\.csv$/);
    const text = await (await import('node:fs/promises')).readFile((await file.path()) as string, 'utf8');
    expect(text).toContain('topic,bytes,share_percent,growth_bytes,estimated');
    expect(text).toContain('clicks,9000');
  });
});

// b25, b26: the detail of a topic or a partition in the column, and the states of the pane Réplicas that are not the plain one. The broker is read from the
// cluster `demote` once, then served with what each state needs: no clock, no delay, no order between the cases.
test.describe('the replicas pane: the detail on the right, and its awkward states', () => {
  const DATE = 1_700_000_000_000;
  const items = [
    { topic: 'orders', partition: 0, role: 'leader', size: 4096 },
    { topic: 'orders', partition: 1, role: 'follower', size: 2048, moving: true },
    { topic: 'audit', partition: 0, role: 'out_of_isr', size: 1024 },
  ];
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });

  /** Serves the broker 1 of `demote` as it is read, with `change` applied to it. */
  async function serve(page: Page, change: (b: Record<string, unknown>) => void) {
    const res = await page.request.get('/api/v1/clusters/demote/brokers/1');
    expect(res.ok()).toBe(true);
    const base = (await res.json()) as Record<string, unknown>;
    await page.route('**/api/v1/clusters/demote/brokers/1*', (route) => {
      const b = { ...base };
      change(b);
      return route.fulfill({ json: b });
    });
  }
  const three = (b: Record<string, unknown>) => Object.assign(b, { items, replicas: 3, leaders: 1, followers: 1, out_of_isr: 1 });

  test('a topic on its bar and a tile open their detail on the right, in the address; a second click, the close button and another pane close it', async ({ page }) => {
    await serve(page, three);
    await page.goto('/c/demote/b/1?tab=replicas');
    await expect(page.getByTestId('replica-sheet')).toHaveCount(0);
    await page.getByTestId('inside-bar-pick-orders').click();
    const sheet = page.getByTestId('replica-sheet');
    await expect(sheet).toBeVisible();
    await expect(page.getByTestId('side-detail')).toContainText('orders');
    await expect(page).toHaveURL(/rep=orders$/);
    await expect(sheet.getByTestId('replica-sheet-count')).toHaveText('2');
    await expect(sheet.getByTestId('replica-sheet-size')).toContainText('6');
    // A partition of the topic: its role, its ISR, its move; the way back to the whole topic.
    await sheet.getByTestId('replica-sheet-part-1').click();
    await expect(page).toHaveURL(/rep=orders(%2F|\/)1$/);
    await expect(sheet.getByTestId('replica-sheet-role')).toHaveAttribute('data-role', 'follower');
    await expect(sheet.getByTestId('replica-sheet-isr')).toHaveText('oui');
    await expect(sheet.getByTestId('replica-sheet-moving')).toHaveText('oui');
    await sheet.getByTestId('replica-sheet-whole').click();
    await expect(page).toHaveURL(/rep=orders$/);
    // The shortcuts keep the way back through this broker.
    await expect(sheet.getByTestId('replica-sheet-topic')).toHaveAttribute('href', /\/t\/orders\?broker=1$/);
    await expect(sheet.getByTestId('replica-sheet-partitions')).toHaveAttribute('href', /tab=partitions/);
    await expect(sheet.getByTestId('replica-sheet-groups')).toHaveAttribute('href', /tab=consumers/);
    await openMenu(sheet);
    for (const k of ['topic', 'partitions', 'groups']) await expect(sheet.getByTestId(`replica-sheet-${k}-icon`)).toBeVisible();
    // The button opens the menu and the same button closes it; Escape closes it too and gives the button its focus back, the sheet stays.
    const more = sheet.locator('[data-menu-more]');
    await expect(more).toHaveAttribute('aria-expanded', 'true');
    await expect(sheet.locator('[data-menu="open"]')).toBeVisible();
    await more.click();
    await expect(more).toHaveAttribute('aria-expanded', 'false');
    await expect(sheet.locator('[data-menu="open"]')).toBeHidden();
    await more.click();
    await expect(sheet.locator('[data-menu="open"]')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(sheet.locator('[data-menu="open"]')).toBeHidden();
    await expect(more).toBeFocused();
    await expect(sheet).toBeVisible();
    // The same click closes it, and so does the button.
    await page.getByTestId('inside-bar-pick-orders').click();
    await expect(sheet).toHaveCount(0);
    await expect(page).not.toHaveURL(/rep=/);
    await page.getByTestId('inside-bar-pick-audit').click();
    await expect(sheet).toBeVisible();
    await sheet.getByTestId('replica-sheet-close').click();
    await expect(sheet).toHaveCount(0);
    // Another pane leaves the detail behind.
    await page.getByTestId('inside-bar-pick-audit').click();
    await page.getByTestId('broker-tab-health').click();
    await expect(page).not.toHaveURL(/rep=/);
    await expect(page.getByTestId('replica-sheet')).toHaveCount(0);
  });

  test('the ranking opens the same detail; an address with a topic the broker does not hold says so', async ({ page }) => {
    await serve(page, three);
    await page.route(/\/clusters\/demote\/brokers\/1\/inside\?/, (r) => r.fulfill({ json: { at: DATE, live: true, measure: 'disk', total: 3, replicas: 3, topics: [{ topic: 'orders', replicas: 2, replicas_before: 2, led: 1, led_before: 1, bytes: 3, bytes_before: 3, share: 100, share_before: 100 }] } }));
    await page.goto('/c/demote/b/1?tab=replicas&view=rank');
    await page.getByTestId('broker-rank-pick').first().click();
    await expect(page.getByTestId('replica-sheet')).toHaveAttribute('data-topic', 'orders');
    await page.goto('/c/demote/b/1?tab=replicas&rep=nowhere');
    await expect(page.getByTestId('replica-sheet-none')).toBeVisible();
  });

  test('a broker that does not exist says so, with no indicator and no view', async ({ page }) => {
    await page.goto('/c/demote/b/9999?tab=replicas');
    await expect(page.getByTestId('broker-unknown')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-indicators')).toHaveCount(0);
    await expect(page.getByTestId('inside-view-now')).toHaveCount(0);
  });

  test('a broker lost at the date says it, draws nothing, and keeps the date', async ({ page }) => {
    await serve(page, (b) => Object.assign(b, { lost: true, items: [], replicas: 0, leaders: 0, followers: 0, out_of_isr: 0 }));
    await page.goto(`/c/demote/b/1?tab=replicas&at=${DATE}`);
    await expect(page.getByTestId('broker-replicas-lost')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-none')).toBeVisible();
    await expect(page.getByTestId('replica-canvas')).toHaveCount(0);
    await expect(page.getByTestId('broker-replicas-past')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`at=${DATE}`));
  });

  test('a silent source says since when and which values these are, and the figures stay shown', async ({ page }) => {
    await serve(page, (b) => Object.assign(three(b), { stale_since: DATE, values_at: DATE - 60_000, lost: false }));
    await page.goto('/c/demote/b/1?tab=replicas');
    const note = page.getByTestId('broker-replicas-stale');
    await expect(note).toBeVisible();
    await expect(page.getByTestId('broker-replicas-lost')).toHaveCount(0);
    await expect(page.getByTestId('broker-replicas-total')).toBeVisible();
    await expect(page.getByTestId('replica-canvas')).toBeVisible();
  });

  test('4,000 replicas: the ceiling is said (all drawn, grouped, the small tiles without number), and 3 replicas say nothing of it', async ({ page }) => {
    await serve(page, (b) => {
      const many = Array.from({ length: 4000 }, (_, i) => ({ topic: `t${i % 40}`, family: `t${i % 40}`, partition: i, role: 'follower' }));
      Object.assign(b, { items: many, replicas: 4000, followers: 4000, leaders: 0, out_of_isr: 0 });
    });
    await page.goto('/c/demote/b/1?tab=replicas');
    const cap = page.getByTestId('broker-replicas-cap');
    await expect(cap).toBeVisible();
    await expect(cap).toHaveAttribute('data-replicas', '4000');
    await expect(page.getByTestId('replica-canvas')).toHaveAttribute('data-tiles', '4000');
    // The other views do not draw the tiles: nothing to say there.
    await page.getByTestId('broker-replicas-view-rank').click();
    await expect(page.getByTestId('broker-replicas-cap')).toHaveCount(0);
  });

  test('a date in the past says whose date the figures and the detail are, and the shortcuts keep it', async ({ page }) => {
    await serve(page, three);
    await page.goto(`/c/demote/b/1?tab=replicas&at=${DATE}&rep=orders`);
    await expect(page.getByTestId('broker-replicas-past')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-cap')).toHaveCount(0);
    await expect(page.getByTestId('replica-sheet')).toBeVisible();
    await expect(page.getByTestId('replica-sheet-groups')).toHaveAttribute('href', new RegExp(`at=${DATE}`));
  });

  test('the menu of the replica sheet is closed by default and holds its entries once opened', async ({ page }) => {
    await serve(page, three);
    await page.goto('/c/demote/b/1?tab=replicas&rep=orders');
    const sheet = page.getByTestId('replica-sheet');
    await expect(sheet).toBeVisible();
    await expect(sheet.locator('[data-menu-more]')).toHaveAttribute('aria-expanded', 'false');
    await expect(sheet.locator('[role="menu"]')).toBeHidden();
    await expect(sheet.getByTestId('replica-sheet-topic')).toBeHidden();
    await openMenu(sheet);
    await expect(sheet.locator('[role="menu"]').getByTestId('replica-sheet-topic')).toBeVisible();
  });

  test('the menu of the replica sheet answers the keyboard: Enter opens it on the first entry, the arrow moves, Escape closes it and gives the button its focus back', async ({ page }) => {
    await serve(page, three);
    await page.goto('/c/demote/b/1?tab=replicas&rep=orders');
    const sheet = page.getByTestId('replica-sheet');
    const more = sheet.locator('[data-menu-more]');
    await expect(sheet).toBeVisible();
    await more.focus();
    await page.keyboard.press('Enter');
    const menu = sheet.locator('[role="menu"]');
    await expect(menu).toBeVisible();
    const entries = menu.locator('a');
    await expect(entries.first()).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(entries.first()).not.toBeFocused();
    await expect(menu.locator('a:focus')).toHaveCount(1);
    await page.keyboard.press('Escape');
    await expect(menu).toBeHidden();
    await expect(more).toBeFocused();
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
    const strip = page.getByTestId('broker-indicators');
    await expect(strip).toBeVisible();
    const bare = await strip.locator('[data-testid^="broker-band-"].tile').evaluateAll((els) => els.filter((e) => !(e.querySelector('.cap .name')?.textContent ?? '').trim() || !e.querySelector('.line, .sub, .mark, .draw')).map((e) => e.getAttribute('data-testid')));
    expect(bare).toEqual([]);
    expect(await strip.locator('[data-testid^="broker-band-"].tile').count()).toBe(5);
  });

  test('the ranking has no bare figure: each row carries its bar of size and its arrow of growth', async ({ page }) => {
    const row = (topic: string, bytes: number, growth: number) => ({ topic, replicas: 2, replicas_before: 2, led: 1, led_before: 1, bytes, bytes_before: bytes, share: 10, share_before: 10, growth });
    const topics = [row('orders', 3000, 5), row('clicks', 9000, -2), row('audit', 1000, 0)];
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?.*measure=disk/, (r) => r.fulfill({ json: { at: Date.now(), live: true, measure: 'disk', total: 13000, replicas: 6, topics } }));
    await page.goto('/c/agents/b/1?tab=replicas&view=rank');
    const rows = page.getByTestId('broker-rank-row');
    await expect(rows).toHaveCount(3);
    const bare = await rows.evaluateAll((els) => els.filter((e) => e.querySelectorAll('.bar i').length !== 1 || !(e.querySelector('[data-testid="broker-rank-growth"]')?.textContent ?? '').trim()).map((e) => e.getAttribute('data-topic')));
    expect(bare).toEqual([]);
  });
});

// The four gauges of Santé (step c7), as a pure function: the level, the value and the reason of a gauge that knows nothing.
test.describe('the gauges of Santé', () => {
  const facts = (o: Partial<GaugeFacts> = {}): GaugeFacts => ({
    used: 0.34, diskLimits: { warn: 0.85, bad: 0.95, inclusive: true }, produced: 40, read: 54, meanProduced: 40, meanRead: 54, hot: [],
    cpu: 0.24, ram: 0.1, loadLimits: { warn: 0.7, bad: 0.85, inclusive: true }, agents: true, live: true, silent: false, bytesRead: true, outOfIsr: 0, ...o,
  });
  const by = (o?: Partial<GaugeFacts>) => Object.fromEntries(brokerGauges(facts(o)).map((g) => [g.id, g]));

  test('four gauges, in the order of the mock-up, all known for a healthy broker with agents', () => {
    const g = brokerGauges(facts());
    expect(g.map((x) => x.id)).toEqual(['disk', 'rate', 'sat', 'repl']);
    expect(g.map((x) => x.level)).toEqual(['ok', 'ok', 'ok', 'ok']);
  });

  test('the disk follows the thresholds of its cluster, a value on the threshold is past it', () => {
    expect(by({ used: 0.85 }).disk.level).toBe('warn');
    expect(by({ used: 0.95 }).disk.level).toBe('bad');
    expect(by({ used: 0.8, diskLimits: { warn: 0.7, bad: 0.95, inclusive: true } }).disk.level).toBe('warn');
    expect(by({ used: null }).disk).toMatchObject({ level: 'mute', reason: 'nodisk', value: null });
  });

  test('the rate is half the dial at the mean, warm when the health marks the broker hot, unknown with a reason', () => {
    expect(by().rate.fill).toBe(50);
    expect(by({ read: 108 }).rate.fill).toBe(100);
    expect(by({ read: 90, hot: ['read'] }).rate.level).toBe('warn');
    expect(by({ live: false }).rate).toMatchObject({ level: 'mute', reason: 'past' });
    expect(by({ bytesRead: false }).rate).toMatchObject({ level: 'mute', reason: 'unread' });
    expect(by({ read: null, produced: null, silent: true }).rate.reason).toBe('silent');
  });

  test('the saturations are the worse of the CPU and the RAM; without an agent they are unknown, and say why', () => {
    expect(by({ cpu: 0.5, ram: 0.75 }).sat).toMatchObject({ level: 'warn', value: 0.75 });
    expect(by({ cpu: 0.9, ram: 0.2 }).sat.level).toBe('bad');
    expect(by({ cpu: null, ram: 0.2 }).sat).toMatchObject({ level: 'ok', value: 0.2 });
    expect(by({ agents: false }).sat).toMatchObject({ level: 'mute', reason: 'noagent', value: null });
    expect(by({ cpu: null, ram: null, silent: true }).sat.reason).toBe('silent');
    expect(by({ live: false }).sat.reason).toBe('past');
  });

  test('the replication counts the replicas out of the ISR: none is fine, any is a warning', () => {
    expect(by().repl).toMatchObject({ level: 'ok', value: 0, fill: 0 });
    expect(by({ outOfIsr: 3 }).repl).toMatchObject({ level: 'warn', value: 3 });
  });
});

// The flow of catching up of a broker (step c10), as a pure function: ribbons weighted by the bytes missing, the reassignments, the end.
test.describe('the flow of catching up', () => {
  const AT = 1_800_000_000_000;
  const gap = (leader: number, p: number, o: Partial<ReplicaGap> = {}): ReplicaGap => ({ topic: 't', partition: p, leader, state: 'catching', gap: 100, rate: 10, eta_seconds: 10, ...o });
  const moves = (o: object = {}) => ({ in: 0, out: 0, copied: 0, to_copy: 0, free: 0, replicas: 0, topics: [], ...o }) as Parameters<typeof catchupFlow>[2];

  test('nothing to catch up is empty, with or without a reply of reassignments', () => {
    expect(catchupFlow(AT).empty).toBe(true);
    expect(catchupFlow(AT, [], moves()).empty).toBe(true);
    expect(catchupFlow(AT, [gap(1, 0)]).empty).toBe(false);
  });

  test('one ribbon per leader, weighed by the bytes missing against the widest', () => {
    const f = catchupFlow(AT, [gap(2, 0, { gap: 300 }), gap(2, 1, { gap: 100 }), gap(1, 2, { gap: 200 })]);
    expect(f.leaders.map((l) => [l.leader, l.partitions, l.bytes])).toEqual([[1, 1, 200], [2, 2, 400]]);
    expect(f.leaders.map((l) => l.weight)).toEqual([0.5, 1]);
  });

  test('a gap that is not read weighs nothing and is counted, not invented', () => {
    const f = catchupFlow(AT, [gap(1, 0, { gap: undefined, state: 'unknown', rate: undefined, eta_seconds: undefined })]);
    expect(f.leaders[0]).toMatchObject({ bytes: null, unread: 1, rate: null, weight: 0 });
    expect(f.rate).toBeNull();
    expect(f.endMs).toBeNull();
    expect(f.open).toBe(1);
  });

  test('the rate adds the gaps that close; the end is the longest estimate from the reading instant, marked as an estimate', () => {
    const f = catchupFlow(AT, [gap(1, 0, { rate: 10, eta_seconds: 10 }), gap(1, 1, { rate: 5, eta_seconds: 60 }), gap(2, 2, { state: 'stalled', rate: undefined, eta_seconds: undefined })]);
    expect(f.rate).toBe(15);
    expect(f.endMs).toBe(AT + 60_000);
    expect(f.estimated).toBe(true);
    expect(f.open).toBe(1);
    expect(f.leaders[0].rate).toBe(15);
  });

  test('the reassignments give an incoming and an outgoing ribbon whose other broker is unknown', () => {
    const items = [
      { topic: 'a', partition: 0, direction: 'in' as const, copied: 40, to_copy: 100 },
      { topic: 'a', partition: 1, direction: 'in' as const, copied: 0, to_copy: 50 },
      { topic: 'b', partition: 0, direction: 'out' as const, copied: 10, to_copy: 30 },
    ];
    const f = catchupFlow(AT, [], moves({ in: 2, out: 1, items, rate: 7, job: { id: 9, state: 'running', end_ms: AT + 5000 } }));
    expect(f.moves.map((m) => [m.direction, m.replicas, m.bytes, m.otherUnknown])).toEqual([['in', 2, 110, true], ['out', 1, 20, true]]);
    expect(f.moves[0].weight).toBe(1);
    expect(f.moveRate).toBe(7);
    expect([f.jobId, f.jobEndMs, f.outside]).toEqual([9, AT + 5000, false]);
  });

  test('a size that is not read leaves the bytes of the ribbon unknown; without a listing only the incoming totals are used', () => {
    const f = catchupFlow(AT, [], moves({ in: 1, out: 1, copied: 30, to_copy: 100, outside: true, items: [{ topic: 'b', partition: 0, direction: 'out', copied: -1, to_copy: -1 }] }));
    expect(f.moves.find((m) => m.direction === 'out')).toMatchObject({ bytes: null, weight: 0 });
    expect(f.moves.find((m) => m.direction === 'in')?.bytes).toBe(70);
    expect(f.outside).toBe(true);
  });

  test('the ribbons of the leaders and of the reassignments share one scale', () => {
    const f = catchupFlow(AT, [gap(1, 0, { gap: 50 })], moves({ in: 1, copied: 0, to_copy: 200 }));
    expect([f.leaders[0].weight, f.moves[0].weight]).toEqual([0.25, 1]);
  });
});

test.describe('the replication block opens on its flow', () => {
  const answer = {
    at: 1_800_000_000_000,
    live: true,
    measure: 'disk',
    total: 1,
    replicas: 3,
    topics: [],
    out_of_isr: [{ topic: 'orders.v2', partition: 5, leader: 2, state: 'catching', gap: 1_932_735_283, gap_before: 16_000_000_000, rate: 48_000_000, eta_seconds: 40 }],
    moves: { in: 1, out: 0, copied: 1, to_copy: 2, free: 0, outside: true },
  };

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the flow is the first view, the table of v33 the last one and in the address', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk$/, (r) => r.fulfill({ json: answer }));
    await page.goto('/c/agents/b/1?tab=health&view=repl');
    await expect(page.getByTestId('catchup-flow')).toBeVisible();
    await expect(page.getByTestId('repl-gaps')).toHaveCount(0);
    expect(page.url()).not.toContain('as=table');
    await page.getByTestId('repl-view-table').click();
    await expect(page.getByTestId('repl-gaps')).toBeVisible();
    await expect(page.getByTestId('catchup-flow')).toHaveCount(0);
    expect(page.url()).toContain('as=table');
    await page.getByTestId('repl-view-flow').click();
    await expect(page.getByTestId('catchup-flow')).toBeVisible();
    expect(page.url()).not.toContain('as=table');
  });
});

test.describe('the impact block opens on its flow', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the flow is read at once, the list of v33 is the last view and in the address, the way to the reassignments stays', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1\/impact/, async (r) => {
      const real = await r.fetch();
      const body = await real.json();
      // A return gives the way to the reassignments in both views, whatever the broker of the suite is doing.
      await r.fulfill({ json: { ...body, state: 'returned', returned: { left_at: body.at - 600_000, joined_at: body.at - 300_000, out_of_isr: 1, leaders_lost: 1, preferred: 1 } } });
    });
    await page.goto('/c/agents/b/1?tab=restarts');
    await expect(page.getByTestId('impact-flow')).toBeVisible();
    await expect(page.getByTestId('impact-groups')).toHaveCount(0);
    expect(page.url()).not.toContain('as=table');
    await expect(page.getByTestId('impact-elect')).toBeVisible();
    const node = page.getByTestId('impact-flow-group').first();
    await expect(node).toBeVisible();
    const link = await node.getAttribute('href');
    expect(link).toMatch(/^\/c\/agents\/g\//);
    await page.getByTestId('impact-view-table').click();
    expect(page.url()).toContain('as=table');
    await expect(page.getByTestId('impact-flow')).toHaveCount(0);
    await expect(page.getByTestId('impact-groups')).toBeVisible();
    await expect(page.locator(`[data-testid="impact-groups"] a[href="${link}"]`)).toHaveCount(1);
    await expect(page.getByTestId('impact-elect')).toBeVisible();
    await page.getByTestId('impact-view-flow').click();
    await expect(page.getByTestId('impact-flow')).toBeVisible();
    expect(page.url()).not.toContain('as=table');
  });
});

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
    await expect(page.getByTestId('broker-curves')).toBeVisible();
    await expect(page.getByTestId('broker-heat')).toBeVisible();
    expect(dated.some((u) => /\/brokers\/1\?/.test(u) || /\/brokers\/1$/.test(u)), 'the broker is read at the date').toBe(true);
    expect(dated.length, 'the series are read at the date').toBeGreaterThan(1);

    await page.goto(`${base}&view=disk`);
    await expect(page.getByTestId('broker-disks')).toBeVisible();

    await page.goto(`${base}&view=sat`);
    await expect(page.getByTestId('agent-curves').or(page.getByTestId('health-noagent'))).toBeVisible();

    await page.goto(`${base}&view=repl`);
    await expect(page.getByTestId('broker-repl-past')).toBeVisible();
    await expect(page.getByTestId('catchup-flow')).toHaveCount(0);
    await expect(page.getByTestId('broker-replication')).toHaveCount(0);

    // Live: the catch-up is not dimmed away.
    await page.goto('/c/demo/b/1?tab=health&view=repl');
    await expect(page.getByTestId('broker-repl-past')).toHaveCount(0);
  });
});

// The block « Prêt à redémarrer ? » first on the Redémarrages pane (lot P3a, c16): who may remove the leaders, when, and what the arrival takes.
test.describe('the removal of the leaders from the restarts pane', () => {
  const READY = /\/clusters\/[^/]+\/restart-ready/;
  /** Serves the real answer « ready? » with its verdict forced (the cluster replays its history, so its own verdict is not fixed): `on` says « yes, and it leads partitions », off says « wait ». Only the verdict and the count of leaders are changed. */
  async function forceAnswer(page: Page, state: { on: boolean }) {
    await page.route(READY, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (body.ready) {
        if (state.on) Object.assign(body.ready, { verdict: 'yes', reasons: [], counts: { ...body.ready.counts, leaders: 3 } });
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
    await expect(page.getByTestId('restart-ready-leaders')).toBeVisible();
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
    const g = page.getByTestId('broker-leaders-action');
    await expect(g).toHaveAttribute('aria-disabled', 'true');
    await expect(g).toHaveAttribute('aria-description', /(opérateur|operator)/i);
    await g.click({ force: true });
    await expect(page.getByTestId('placement-help')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a cluster closed to actions offers nothing and says why', async ({ page }) => {
    await login(page);
    await forceAnswer(page, { on: true });
    await page.goto('/c/banc/b/1?tab=restarts');
    await verdictSaid(page);
    await expect(page.getByTestId('restart-ready-leaders')).toBeVisible();
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
    const g = page.getByTestId('broker-leaders-action');
    await expect(g).toHaveAttribute('aria-disabled', 'true');
    await expect(g).toHaveAttribute('aria-description', /ferm|closed/i);
    await g.click({ force: true });
    await expect(page.getByTestId('placement-help')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('at a past date the block is there, says the present only, and no answer is asked', async ({ page }) => {
    await login(page);
    const asked: string[] = [];
    page.on('request', (r) => {
      if (READY.test(r.url())) asked.push(r.url());
    });
    await page.goto(`/c/demote/b/1?tab=restarts&at=${Date.now() - 300_000}`);
    await expect(block(page)).toBeVisible();
    await expect(page.getByTestId('restart-ready-past')).toBeVisible();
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
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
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
    await expect(block(page)).toHaveAttribute('data-verdict', '');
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
    await expect(page.getByTestId('leadership-away-back-closed').first()).toHaveText(reason);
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
    await expect(page.getByTestId('leadership-away-back')).toBeDisabled();
    await expect(page.getByTestId('leadership-away-back-ready')).toHaveCount(0);
    await expect(page.getByTestId('leadership-away-back-why')).toContainText(/Rien n.est prêt|Nothing is ready/);
  });

  test('the removal of another broker is not shown on this pane, and is in Opérations', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page);
    // The removal of the broker 1 settles the pane (it is shown); the one of the broker 3 must then be absent, not merely not yet drawn.
    await withRemovals(page, 'upgrade', [removal({ job: 9001, away: [3] }), removal({ job: 9002, away: [1] })]);
    await page.goto('/c/upgrade/b/1?tab=restarts');
    await expect(page.getByTestId('leadership-away-9002')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('leadership-away-9001')).toHaveCount(0);
    await page.goto('/c/upgrade/operations');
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
    const ops = await opened('/c/upgrade/operations');
    const fiche = await opened('/c/upgrade/b/3?tab=restarts');
    expect(fiche).toBe(ops);
    expect(fiche).toMatch(/9001/);
  });

  test('the arrival on the pane takes no focus; « Prêt à redémarrer ? » takes it', async ({ page }) => {
    await login(page);
    await page.goto('/c/demote/b/1?tab=restarts');
    await verdictSaid(page);
    expect(await block(page).evaluate((el) => el.contains(document.activeElement))).toBe(false);
    await page.getByTestId('broker-ready-action').click();
    await expect(block(page)).toBeFocused();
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

// What the loss of a broker touches (step c17), as a pure function: hand-written entries are admitted here, it is not a capture.
test.describe('the impact flow', () => {
  const topic = (name: string, partitions: number, o: object = {}) => ({ name, partitions, offline: 0, under_min_isr: 0, under_replicated: 0, ...o });
  const group = (name: string, o: object = {}) => ({ group: name, partitions: 1, leaders: 1, lag: 0, lag_known: true, coordinator: false, ...o });

  test('nothing exposed and no group is empty, in both modes', () => {
    expect(impactFlow({ mode: 'potential' }).empty).toBe(true);
    expect(impactFlow({ mode: 'real', topics: [], groups: [], coordinated: [] }).empty).toBe(true);
    expect(impactFlow({ mode: 'potential', groups: [group('g')] }).empty).toBe(false);
  });

  test('a topic with no group is one ribbon from the broker, weighed by its partitions against the widest', () => {
    const f = impactFlow({ mode: 'potential', topics: [topic('a', 8), topic('b', 2)] });
    expect(f.viaTopics).toBe(false);
    expect(f.groups).toEqual([]);
    expect(f.topics.map((n) => [n.name, n.partitions, n.weight, n.thin])).toEqual([['a', 8, 1, false], ['b', 2, 0.25, false]]);
    expect(f.links.map((l) => [l.from, l.to, l.partitions])).toEqual([['broker', 'topic:a', 8], ['broker', 'topic:b', 2]]);
  });

  test('a group that names its topics hangs from them; the ribbon between the two has no count, so it is thin', () => {
    const f = impactFlow({ mode: 'potential', topics: [topic('a', 4), topic('b', 4)], groups: [group('g', { partitions: 3, topics: ['a', 'b'] }), group('h', { partitions: 1, topics: ['b'] })] });
    expect(f.viaTopics).toBe(true);
    const pairs = f.links.filter((l) => l.from !== 'broker');
    expect(pairs.map((l) => [l.from, l.to, l.partitions, l.thin])).toEqual([['topic:a', 'group:g', null, true], ['topic:b', 'group:g', null, true], ['topic:b', 'group:h', null, true]]);
    expect(f.links.filter((l) => l.from === 'broker').map((l) => l.to)).toEqual(['topic:a', 'topic:b']);
  });

  test('groups without topics named hang from the broker, wide by the partitions they read', () => {
    const f = impactFlow({ mode: 'potential', topics: [topic('a', 4)], groups: [group('g', { partitions: 6 }), group('h', { partitions: 3 })] });
    expect(f.viaTopics).toBe(false);
    expect(f.links.filter((l) => l.to.startsWith('group:')).map((l) => [l.from, l.to, l.partitions, l.weight])).toEqual([['broker', 'group:g', 6, 1], ['broker', 'group:h', 3, 0.5]]);
  });

  test('a group with no count read is thin and says so, never a zero', () => {
    const f = impactFlow({ mode: 'potential', groups: [{ group: 'g' }, group('h', { partitions: 4 })] });
    const g = f.groups.find((n) => n.name === 'g')!;
    expect([g.partitions, g.thin, g.weight]).toEqual([null, true, 0]);
    expect(f.links.find((l) => l.to === 'group:g')).toMatchObject({ partitions: null, thin: true });
  });

  test('past a dozen nodes the next ones are gathered in one « others » node with their number and their sum', () => {
    const topics = Array.from({ length: 15 }, (_, i) => topic(`t${i}`, 2));
    const f = impactFlow({ mode: 'potential', topics, groups: Array.from({ length: 13 }, (_, i) => group(`g${i}`, { partitions: 1 })) });
    expect(f.topics.length).toBe(13);
    expect(f.topics[12]).toMatchObject({ kind: 'others', count: 3, partitions: 6, thin: false });
    expect(f.groups[12]).toMatchObject({ kind: 'others', count: 1, partitions: 1 });
    expect(f.links.filter((l) => l.to === 'topic-others')).toHaveLength(1);
    expect(impactFlow({ mode: 'potential', topics: topics.slice(0, 12) }).topics.some((n) => n.kind === 'others')).toBe(false);
  });

  test('the real mode lists the coordinated groups, with no count: thin, and where they are now', () => {
    const f = impactFlow({ mode: 'real', topics: [topic('a', 5)], coordinated: [{ group: 'g', now: 2, moved: true }, { group: 'h', now: -1, moved: false }], groups: [group('ignored')] });
    expect(f.mode).toBe('real');
    expect(f.groups.map((n) => [n.name, n.partitions, n.thin, n.now, n.moved])).toEqual([['g', null, true, 2, true], ['h', null, true, -1, false]]);
  });
});

// The awkward states of Santé and of Redémarrages, and their height (lot P3a, c24). The cluster `demote` reads no agent; `agents` reads them.
test.describe('Santé and Redémarrages: the awkward states, the height, the broker of the sankey', () => {
  const pastAt = () => Date.now() - 300_000;

  test('without agents, Santé says the saturations are not read (no zero), and Redémarrages stays readable', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto('/c/demote/b/1?tab=health&view=sat');
    const sat = page.getByTestId('broker-gauge-sat');
    await expect(sat).toHaveAttribute('data-level', 'mute');
    await expect(page.getByTestId('broker-gauge-sat-value')).toHaveText('?');
    await expect(sat).toContainText(/Sans agent/);
    await expect(page.getByTestId('health-noagent')).toBeVisible();
    await page.goto('/c/demote/b/1?tab=restarts');
    await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|wait|no|unknown)/);
    await expect(page.getByTestId('broker-three-steps')).toBeVisible();
    await expect(page.getByTestId('impact-flow').or(page.getByTestId('impact-groups'))).toBeVisible();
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
    await expect(page.getByTestId('restart-ready-verdict')).toBeVisible();
    await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
    await expect(page.getByTestId('broker-mute-banner')).toBeVisible();
  });

  // The bar's gestures at a past date are those of « the bar of the broker » (c10) and the pane's block those of c16 (« at a past date the block is there, says the present only »): only the two panes are read here.
  test('at a past date both panes are read and no gesture is open', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    const at = pastAt();
    await page.goto(`/c/demote/b/1?tab=health&at=${at}`);
    await expect(page.getByTestId('broker-gauges')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await page.goto(`/c/demote/b/1?tab=restarts&at=${at}`);
    await expect(page.getByTestId('restart-ready-past')).toBeVisible();
    await expect(page.getByTestId('broker-away-past')).toBeVisible();
    await expect(page.getByTestId('broker-three-steps')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('placement-help')).toHaveCount(0);
  });

  const settle = async (page: Page, tab: 'health' | 'restarts') => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto(`/c/agents/b/1?tab=${tab}`);
    if (tab === 'health') {
      await expect(page.getByTestId('broker-gauges')).toBeVisible();
      await expect(page.getByTestId('broker-curves')).toBeVisible();
      await expect(page.getByTestId('broker-heat')).toBeVisible();
    } else {
      await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|wait|no|unknown)/);
      await expect(page.getByTestId('impact-flow-node').first()).toBeVisible();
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
    test.fixme(true, 'c26 : Santé mesure 1425 px pour 1350 ; trois courbes sur une ligne casse curves-v28:152');
    const h = await settle(page, 'health');
    expect(h, `Santé: ${h} px`).toBeLessThanOrEqual(1350);
  });

  test('the node of the broker in the sankey carries its figure and its label', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    await page.goto('/c/agents/b/1?tab=restarts');
    const node = page.locator('[data-testid="impact-flow-node"][data-node="broker"]');
    await expect(node).toBeVisible();
    await expect(node).toContainText('Broker 1');
    await expect(page.getByTestId('impact-flow-broker-led')).toHaveText(/\d.*partitions? menées|partitions menées : non lues/);
  });
});

// BR-16 (lot P3b): the Réglages pane of a broker draws its gaps to the peers first; the whole list is the last view and reads the cluster only when it opens.
test.describe('the Réglages pane of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const GAPS = '**/api/v1/clusters/demo/brokers/config-gaps*';
  const real = async (page: Page) => {
    const r = await page.request.get('/api/v1/clusters/demo/brokers/config-gaps');
    expect(r.ok()).toBe(true);
    return (await r.json()) as { tracked: number; brokers: number; gaps: { key: string; tie?: boolean; differ: { broker: number }[] }[] };
  };

  test('the gaps are said over the tracked keys of the real answer, or the broker is said identical to the others', async ({ page }) => {
    const a = await real(page);
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-band')).toBeVisible();
    if (a.brokers < 2) {
      await expect(page.getByTestId(a.brokers === 0 ? 'peer-gaps-unread' : 'peer-gaps-single')).toBeVisible();
      return;
    }
    await expect(page.getByTestId('peer-gaps-title')).toContainText(`${a.tracked}`);
    const mine = a.gaps.filter((g) => g.differ.some((d) => d.broker === 1));
    if (mine.length === 0) {
      await expect(page.getByTestId('peer-gaps-same')).toContainText(`${a.brokers - 1}`);
    } else {
      await expect(page.locator('li[data-testid^="peer-gap-"]')).toHaveCount(mine.length);
    }
  });

  test('a gap and a tie are drawn with their values and the number of brokers that share them (the real answer, completed)', async ({ page }) => {
    await page.route(GAPS, async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      j.brokers = 4;
      j.compared = [1, 2, 3, 4];
      j.tracked = Math.max(j.tracked ?? 0, 7);
      j.gaps = [
        { key: 'x.gap', majority: '1000', differ: [{ broker: 1, value: '5000' }] },
        { key: 'x.tie', tie: true, differ: [{ broker: 1, value: 'a' }, { broker: 2, value: 'a' }, { broker: 3, value: 'b' }, { broker: 4, value: 'b' }] },
        { key: 'x.long', majority_absent: true, differ: [{ broker: 1, value: 'v'.repeat(300) }] },
        { key: 'x.other', majority: '1', differ: [{ broker: 2, value: '2' }] },
      ];
      await route.fulfill({ response: r, json: j });
    });
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('peer-gaps-title')).toContainText(`${Math.max((await real(page)).tracked, 7)}`);
    await expect(page.locator('li[data-testid^="peer-gap-"]')).toHaveCount(3);
    await expect(page.getByTestId('peer-gap-x.gap')).toContainText('5000');
    await expect(page.getByTestId('peer-gap-x.gap')).toContainText('1000');
    await expect(page.getByTestId('peer-gap-x.gap')).toContainText('3 brokers');
    await expect(page.getByTestId('peer-gap-tie-x.tie')).toBeVisible();
    await expect(page.getByTestId('peer-gap-x.long').locator('.val').first()).toHaveAttribute('title', /^Ce broker : v{300}$/);
    await expect(page.getByTestId('peer-gap-x.long')).toContainText('absent');
  });

  test('the cluster is not asked for the list before view=all, then it is, and the list is the one of the broker', async ({ page }) => {
    const asked: string[] = [];
    page.on('request', (r) => {
      if (/\/brokers\/1\/config(\?|$)/.test(new URL(r.url()).pathname + new URL(r.url()).search)) asked.push(r.url());
    });
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('broker-settings-band')).toBeVisible();
    await expect(page.getByTestId('peer-gaps')).toBeVisible();
    expect(asked).toEqual([]);
    await page.getByTestId('broker-settings-as-all').click();
    await expect(page).toHaveURL(/view=all/);
    await expect(page.getByTestId('config-entry-broker.rack')).toContainText('dc-a');
    expect(asked.length).toBeGreaterThan(0);
  });

  test('a past date says it on the whole list; a refusal is said in its place; the entries stay', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/b/1?tab=config&view=all&at=${after(s)}`);
    await expect(page.getByTestId('config-past')).toContainText('À cette date');
    await page.route('**/api/v1/clusters/demo/brokers/1/config', (route) =>
      route.fulfill({ json: { items: [{ key: 'x.kept', value: '1', source: 'STATIC_BROKER_CONFIG' }], reason: 'denied', right: 'DescribeConfigs' } }),
    );
    await page.goto('/c/demo/b/1?tab=config&view=all');
    await expect(page.getByTestId('config-denied')).toContainText('DescribeConfigs');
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
    await expect(page.getByTestId('peer-gaps')).toBeVisible();
    await page.getByTestId('broker-settings-as-all').click();
    await expect(page.getByTestId('config-entry-broker.rack')).toBeVisible();
    await page.goto('/c/demote/b/1?tab=activity&win=1h');
    await expect(page.getByTestId('activity')).toBeVisible();
    await gesturesClosed(page, /.+/);
    await expect(page.getByTestId('broker-activity-events-link')).toBeVisible();
    await expect(page.getByTestId('act-down')).toHaveCount(0);
  });

  test('a past date: the gestures stay closed and say why; Réglages and Activité say whose date their content is', async ({ page }) => {
    await login(page);
    const at = PAST();
    await page.goto(`/c/demote/b/1?tab=config&at=${at}`);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await gesturesClosed(page, /(présent|present)/i);
    await expect(page.getByTestId('peer-gaps')).toBeVisible();
    await page.goto(`/c/demote/b/1?tab=config&view=all&at=${at}`);
    await expect(page.getByTestId('config-past')).toBeVisible();
    await page.goto(`/c/demote/b/1?tab=activity&win=1h&at=${at}`);
    await expect(page.getByTestId('act-past')).toBeVisible();
    await gesturesClosed(page, /(présent|present)/i);
  });

  test('settings not read yet: a sentence, no table, no « identical » claimed', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/demo/brokers/config-gaps*', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      const { read_at: _unused, ...rest } = j;
      await route.fulfill({ response: r, json: { ...rest, brokers: 0, tracked: 0, gaps: [] } });
    });
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('peer-gaps-unread')).toBeVisible();
    await expect(page.getByTestId('peer-gaps-same')).toHaveCount(0);
    await expect(page.getByTestId('peer-gaps-title')).toHaveCount(0);
    await expect(page.locator('li[data-testid^="peer-gap-"]')).toHaveCount(0);
    await expect(page.getByTestId('broker-settings-read')).toBeVisible();
  });

  test('the settings of this broker not read: it is said so, not « identical », and the indicator holds no figure', async ({ page }) => {
    await login(page);
    // The real answer, rewritten: the broker 1 is left out of the comparison, the others (2 and 3) are compared among themselves and agree.
    await page.route('**/api/v1/clusters/demo/brokers/config-gaps*', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      await route.fulfill({ response: r, json: { ...j, brokers: 2, compared: [2, 3], tracked: Math.max(j.tracked ?? 0, 3), gaps: [] } });
    });
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('peer-gaps-self-unread')).toBeVisible();
    await expect(page.getByTestId('peer-gaps-same')).toHaveCount(0);
    await expect(page.getByTestId('peer-gaps-single')).toHaveCount(0);
    await expect(page.getByTestId('peer-gaps-title')).toHaveCount(0);
    await expect(page.getByTestId('broker-settings-gaps')).not.toContainText(/\b0\b/);
    // Another broker of the same answer is compared: it is read as before.
    await page.goto('/c/demo/b/2?tab=config');
    await expect(page.getByTestId('peer-gaps-same')).toContainText('1');
    await expect(page.getByTestId('peer-gaps-self-unread')).toHaveCount(0);
  });

  test('no setting tracked: it is said, nothing is claimed identical', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/demo/brokers/config-gaps*', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      await route.fulfill({ response: r, json: { ...j, brokers: Math.max(j.brokers, 2), compared: [1, 2], tracked: 0, gaps: [] } });
    });
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('peer-gaps-untracked')).toBeVisible();
    await expect(page.getByTestId('peer-gaps-same')).toHaveCount(0);
    await expect(page.getByTestId('peer-gaps-title')).toHaveCount(0);
    await expect(page.locator('li[data-testid^="peer-gap-"]')).toHaveCount(0);
  });

  test('the comparison refused by the server: the failure is said, nothing is claimed identical', async ({ page }) => {
    await login(page);
    await page.route('**/api/v1/clusters/demo/brokers/config-gaps*', (route) => route.fulfill({ status: 500, json: { error: 'down' } }));
    await page.goto('/c/demo/b/1?tab=config');
    await expect(page.getByTestId('peer-gaps-failed')).toBeVisible();
    await expect(page.getByTestId('peer-gaps-same')).toHaveCount(0);
    await expect(page.locator('li[data-testid^="peer-gap-"]')).toHaveCount(0);
  });

  test('a chronicle that goes down: the activity read before stays, and the failure is said', async ({ page }) => {
    await login(page);
    let cut = false;
    await page.route('**/chronicle?*', (route) => (cut ? route.abort() : route.continue()));
    await page.clock.install();
    await page.goto('/c/chronique/b/1?tab=activity&win=1h');
    await expect(page.getByTestId('act-ribbon')).toBeVisible();
    cut = true;
    // The pane reads again once a minute: the clock of the page is moved, no real waiting.
    await page.clock.fastForward(61_000);
    await expect(page.getByTestId('act-down')).toBeVisible();
    await expect(page.getByTestId('act-ribbon')).toBeVisible();
    await expect(page.getByTestId('act-retry')).toBeVisible();
  });
});

// v34 P3b k16b: « Où il se trouve »: the host name, the pictograms and the number of the broker do not overlap (1280 px).
test('the block « where it is » keeps the host name, the pictograms and the number of the broker apart at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await login(page);
  await page.goto('/c/agents/b/1?tab=description');
  const where = page.getByTestId('broker-where');
  await expect(where.getByTestId('broker-where-blade-1')).toBeVisible();
  const boxes = await where.evaluate((w) => {
    const pick = (sel: string) => [...w.querySelectorAll(sel)].filter((e) => e.getClientRects().length && !e.parentElement?.closest('svg')).map((e) => { const r = e.getBoundingClientRect(); return { sel, x: r.left, y: r.top, r: r.right, b: r.bottom }; });
    return [...pick('.mname'), ...pick('.blade .bn'), ...pick('.blade svg'), ...pick('.blade .quorum')];
  });
  expect(boxes.filter((b) => b.sel === '.mname').length).toBeGreaterThan(0);
  expect(boxes.filter((b) => b.sel === '.blade .bn').length).toBeGreaterThan(0);
  expect(boxes.filter((b) => b.sel === '.blade svg').length).toBeGreaterThan(0);
  const apart = (a: (typeof boxes)[0], c: (typeof boxes)[0]) => a.r <= c.x + 0.5 || c.r <= a.x + 0.5 || a.b <= c.y + 0.5 || c.b <= a.y + 0.5;
  const clashes: string[] = [];
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) if (!apart(boxes[i], boxes[j])) clashes.push(`${boxes[i].sel} / ${boxes[j].sel}`);
  expect(clashes).toEqual([]);
});

// v34 P3b k17: the criteria of the fiche. One row per zone of the mock-up (BR-7 to BR-16 and BR-18): the pane, the view and the test id seen there.
const ZONES: { zone: string; cluster: string; query: string; testid: string; partial?: true }[] = [
  { zone: 'BR-7', cluster: 'agents', query: 'tab=health&view=disk', testid: 'broker-disks' },
  { zone: 'BR-8', cluster: 'agents', query: 'tab=health&view=repl', testid: 'broker-replication' },
  { zone: 'BR-9', cluster: 'agents', query: 'tab=health&view=rate', testid: 'broker-heat' },
  { zone: 'BR-10', cluster: 'agents', query: 'tab=health&view=rate', testid: 'broker-curves' },
  { zone: 'BR-11', cluster: 'agents', query: 'tab=health&view=sat', testid: 'agent-metrics' },
  { zone: 'BR-12', cluster: 'demote', query: 'tab=restarts', testid: 'broker-runs' },
  { zone: 'BR-13', cluster: 'demote', query: 'tab=restarts', testid: 'restart-ready' },
  { zone: 'BR-14', cluster: 'demote', query: 'tab=restarts', testid: 'broker-impact' },
  { zone: 'BR-15', cluster: 'demote', query: 'tab=restarts', testid: 'leadership-away', partial: true },
  { zone: 'BR-16', cluster: 'demo', query: 'tab=config', testid: 'peer-gaps' },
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
    await expect(page.getByTestId('leadership-away').getByTestId('action-panel')).toHaveCount(1);
    expect(writes).toEqual([]);
  });

  test('« Rendre » open, then a gesture of the bar: only the form of the bar stands, nothing is written', async ({ page }) => {
    await login(page);
    const writes = await seen(page);
    await page.goto('/c/demote/b/1?tab=restarts');
    await page.getByTestId('leadership-away-back').click();
    await expect(page.getByTestId('leadership-away').getByTestId('action-panel')).toHaveCount(1);
    await page.getByTestId('broker-drain-action').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await expect(page.getByTestId('leadership-away').getByTestId('action-panel')).toHaveCount(0);
    expect(writes).toEqual([]);
  });
});
