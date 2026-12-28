import { test, expect } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { catchupFlow } from '../src/lib/physique/catchup';
import type { ReplicaGap } from '../src/lib/api/home';
const at = '/c/demo/b/4';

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
    await expect(page.getByTestId('broker-activity')).toBeVisible();
    await expect(page.getByTestId('just-before')).toHaveCount(0);
    const to = Number(q.get('to'));
    const withBefore = page.waitForRequest((r) => CHRONICLE(r) && r.url().includes('before='));
    await page.goto(`/c/chronique/b/1?tab=activity&win=1h&before=${to - 60_000}`);
    expect(new URL((await withBefore).url()).searchParams.get('near')).toBe('near');
    await expect(page.getByTestId('just-before')).toBeVisible();
  });

  test('a window with no change says so, and offers no change to read', async ({ page }) => {
    await page.route(/\/brokers\/1\/changes/, async (route) => {
      const r = await route.fetch();
      await route.fulfill({ response: r, json: { ...(await r.json()), changes: [] } });
    });
    await page.goto('/c/chronique/b/1?tab=activity&win=1h');
    await expect(page.getByTestId('broker-past').getByText('aucun changement')).toBeVisible();
    await expect(page.getByTestId('broker-past-before')).toHaveCount(0);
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
    await page.goto('/c/chronique/b/2?tab=health&view=curves&marks=self');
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
test.describe('the flow of the summary of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
  });

  test('a topic clicked in the drawing is told on the right, a second click keeps it and Escape lets it go; the date and the window stay, the pane left forgets it', async ({ page }) => {
    const s = await scenario(page);
    const when = after(s);
    await page.goto(`/c/demo/b/1?at=${when}&win=6h&tab=description`);
    const row = page.getByTestId('broker-description-first');
    await expect(row).toBeVisible();
    const side = page.getByTestId('broker-description-side');
    await row.click();
    await expect(page).toHaveURL(/lu=topic/);
    const name = new URL(page.url()).searchParams.get('lu')!.replace(/^topic:/, '');
    await expect(side).toContainText(name);
    await expect(row).toHaveAttribute('aria-pressed', 'true');
    await expect(page).toHaveURL(new RegExp(`at=${when}`));
    await expect(page).toHaveURL(/win=6h/);
    await row.click();
    await expect(row).toHaveAttribute('aria-pressed', 'true');
    await expect(page).toHaveURL(/lu=topic/);
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/lu=/);
    await expect(row).toHaveAttribute('aria-pressed', 'false');
    await row.click();
    await expect(page).toHaveURL(/lu=topic/);
    await page.getByTestId('broker-tab-health').click();
    await expect(page).toHaveURL(/tab=health/);
    // Santé has a column of its own: what was chosen in the Description does not follow into it.
    await expect(page.getByTestId('broker-health-side')).toBeVisible();
    await expect(side).toHaveCount(0);
    // « Que faire ? » heads the column on Santé: a title, not a button that folds.
    await expect(page.getByTestId('side-todo')).toBeVisible();
    await expect(page.getByTestId('side-todo').locator('[aria-expanded="false"]')).toHaveCount(0);
    await page.goto('/c/demo/b/1?tab=health&marks=self');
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

  test('the ways of the Description: the panes, the figures that lead somewhere; the groups keep their identifier and their link', async ({ page }) => {
    await page.goto('/c/demote/b/1?tab=description');
    for (const id of ['summary', 'replicas', 'health', 'restarts', 'activity']) await expect(page.getByTestId(`broker-tab-${id}`), id).toHaveAttribute('href', new RegExp(`tab=${id}`));
    await expect(page.getByTestId('broker-description-version')).toHaveAttribute('href', /\/c\/demote\/versions/);
    await expect(page.getByTestId('broker-description-disk')).toHaveAttribute('href', /tab=replicas/);
    const groups = page.getByTestId('broker-to-topology');
    await expect(groups).toHaveCount(1);
    // The list of the groups, narrowed to those that read this broker, as from every object.
    await expect(groups).toHaveAttribute('href', /\/c\/demote\/org\?/);
    await expect(groups).toHaveAttribute('href', /tab=groups/);
    await expect(groups).toHaveAttribute('href', /[?&]broker=1(&|$)/);
    await expect(groups.locator('svg')).toBeVisible();
    await page.getByTestId('broker-tab-health').click();
    await expect(page).toHaveURL(/tab=health/);
    // On the other panes the link stays, once.
    await expect(page.getByTestId('broker-to-topology')).toHaveCount(1);
  });

  // The commands of the work zone, the nodes of the flow and the rows aside (criterion of the frame: « 35 commandes au plus hors charpente »).
  test('35 commands at most in the first screen, the drawing aside', async ({ page }) => {
    await page.goto('/c/demote/b/1?tab=description');
    await expect(page.getByTestId('broker-description-body')).toBeVisible();
    await expect(page.getByTestId('action-bar')).toBeVisible();
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="broker-description-drawing"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });
});

// The four gauges of Santé (step c7), as a pure function: the level, the value and the reason of a gauge that knows nothing.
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

test.describe('what a stop of the broker would touch', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the drawing is read at once, the table is the other view and in the address, and it leads to the groups', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=restarts');
    await expect(page.getByTestId('broker-restarts-card')).toBeVisible();
    await expect(page.getByTestId('broker-restarts-table')).toHaveCount(0);
    expect(page.url()).not.toContain('as=table');
    await page.getByTestId('broker-restarts-view-table').click();
    await expect(page.getByTestId('broker-restarts-table')).toBeVisible();
    expect(page.url()).toContain('as=table');
    await expect(page.getByTestId('broker-restarts-card')).toHaveCount(0);
    await expect(page.getByTestId('broker-restarts-table').locator('a[href^="/c/agents/g/"]').first()).toBeVisible();
    await page.getByTestId('broker-restarts-view-draw').click();
    await expect(page.getByTestId('broker-restarts-card')).toBeVisible();
    expect(page.url()).not.toContain('as=table');
  });

  test('after a return, the way to the reassignments stands in the column in both views', async ({ page }) => {
    // The link starts a gesture: it is offered on a cluster open to actions only.
    await page.route(/\/clusters\/demote\/brokers\/1\/impact/, async (r) => {
      const real = await r.fetch();
      const body = await real.json();
      // A return gives the way to the reassignments, whatever the broker of the suite is doing.
      await r.fulfill({ json: { ...body, mode: 'real', before_missing: true, state: 'returned', returned: { left_at: body.at - 600_000, joined_at: body.at - 300_000, out_of_isr: 1, leaders_lost: 1, preferred: 1 } } });
    });
    await page.goto('/c/demote/b/1?tab=restarts');
    await expect(page.getByTestId('impact-elect')).toBeVisible();
    await page.getByTestId('broker-restarts-view-table').click();
    await expect(page.getByTestId('impact-elect')).toBeVisible();
  });
});
