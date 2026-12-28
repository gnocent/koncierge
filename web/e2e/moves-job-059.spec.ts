import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// Reassignments (0.59): the screen of a job (answer and figures, the drawing of the flows, the job in the column), the past jobs, the bilan
// and the next plan, what moves outside Koncierge, the awkward cases and the entry. The jobs are posed on the reads only (the simulator has no
// job that lasts); no hour is asserted, no threshold in ms, no order.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const url = '/api/v1/clusters/atelier';
const ID = 9001;

const posed = (extra: Record<string, unknown>) => ({
  id: ID,
  cluster: 'atelier',
  kind: 'placement.move',
  target: 'orders',
  actor: 'admin',
  state: 'running',
  rate: 1048576,
  brokers: [],
  created: 1,
  updated: 1,
  counts: { pending: 3 },
  bytes: { pending: 1024 },
  ...extra,
});

/** A partition of a job as the server lists it in full; its short line (`rows=short`) is what the figures and the drawing are counted from. */
interface Item {
  topic: string;
  partition: number;
  before: number[];
  after: number[];
  bytes: number;
  state: string;
  copied?: number;
  error?: string;
}
const short = (i: Item) => ({ t: i.topic, p: i.partition, before: i.before, after: i.after, bytes: i.bytes, state: i.state, copied: i.copied, error: i.error });

interface Case {
  id: number;
  extra?: Record<string, unknown>;
  progress?: Record<string, unknown>;
  items?: Item[];
  summary?: Record<string, unknown> | null;
  failures?: { error: string; n: number }[];
}

/** The list of the jobs holds only the posed ones; the sheet of each answers its own progress and partitions. */
async function pose(page: Page, cluster: string, jobs: Case[]) {
  const base = `/api/v1/clusters/${cluster}`;
  const made = jobs.map((j) => ({ ...posed(j.extra ?? {}), id: j.id, cluster }));
  await page.route(new RegExp(`${base}/moves(\\?|$)`), async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const res = await route.fetch();
    return route.fulfill({ response: res, json: { ...(await res.json()), items: made } });
  });
  for (const [n, j] of jobs.entries()) {
    const progress = { copied: 0, to_copy: 0, bytes_known: false, throttle: 0, samples: [], ...j.progress };
    await page.route(new RegExp(`${base}/moves/${j.id}(\\?|$)`), (r) => {
      const rows = new URL(r.request().url()).searchParams.get('rows') === 'short';
      const items = rows ? (j.items ?? []).map(short) : (j.items ?? []);
      return r.fulfill({ json: { job: made[n], items, progress, summary: j.summary ?? undefined, failures: j.failures ?? [] } });
    });
  }
}

async function show(page: Page, cluster: string, jobs: Case[], query = '') {
  await pose(page, cluster, jobs);
  await page.goto(`/c/${cluster}/moves${query}`);
  await expect(page.getByTestId('move-sheet')).toBeVisible({ timeout: 20_000 }); // the first drawing of a page under load
}

const eta = (more: object = {}) => ({ state: 'running', rate: 1048576, rate_per_receiver: 1048576, receivers: 2, window_s: 600, ...more });
const live = () => {
  const now = Date.now();
  const samples = Array.from({ length: 6 }, (_, i) => ({ at: now - (5 - i) * 30_000, copied: i * 1024 ** 3, running: true, receivers: 2, rate: 1048576 }));
  return { copied: 5 * 1024 ** 3, to_copy: 10 * 1024 ** 3, bytes_known: true, capture_at: now - 1000, sizes_at: now - 1000, samples, eta: eta({ end_ms: now + 3_600_000 }) };
};

/** A running job with all the screen draws: one partition per pair of brokers, what each receiver and giver holds, the speed and the end. */
function flows(pairs: [number, number][], opts: { size?: number; copied?: number; topic?: string } = {}) {
  const size = opts.size ?? 100;
  const copied = opts.copied ?? 60;
  const items: Item[] = pairs.map(([from, to], n) => ({ topic: opts.topic ?? 'orders', partition: n, before: [from, 3000], after: [to, 3000], bytes: size, copied, state: 'moving' }));
  const receivers = [...new Set(pairs.map((p) => p[1]))].map((broker) => {
    const mine = pairs.filter((p) => p[1] === broker).length;
    return { broker, host: `h${broker}`, rack: 'r2', partitions: mine, moving: mine, pending: 0, done: 0, failed: 0, total_bytes: mine * size, copied_bytes: mine * copied, fresh: false, lost: false, rate: 1048576, state: 'running', end_ms: Date.now() + 3_600_000 };
  });
  const givers = [...new Set(pairs.map((p) => p[0]))].map((broker) => {
    const mine = pairs.filter((p) => p[0] === broker).length;
    return { broker, host: `h${broker}`, rack: 'r1', partitions: mine, done: 0, bytes: mine * size, serve_bytes: 4 * 1024 ** 3 };
  });
  return {
    items,
    extra: { counts: { moving: pairs.length }, bytes: { moving: pairs.length * size } },
    progress: { ...live(), copied: pairs.length * copied, to_copy: pairs.length * size, receivers, givers },
  };
}
const running = (pairs: [number, number][] = [[1, 2]], opts: Parameters<typeof flows>[1] = {}, more: Record<string, unknown> = {}) => {
  const f = flows(pairs, opts);
  return { id: ID, items: f.items, extra: { ...f.extra, ...more }, progress: f.progress };
};

/** A job over, beside the running one: with it the line of choice has its two axes. */
const OVER: Case = { id: ID + 1, extra: { state: 'done', ended: 2, updated: 2, counts: { done: 3 }, bytes: { done: 1024 } } };

const sheet = (page: Page) => page.getByTestId('move-sheet');
const noSideScroll = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
const asReader = async (page: Page) => {
  await page.context().clearCookies();
  await login(page, 'lecteur');
};
const FIGURES = ['parts', 'left', 'rate', 'end'];
const boxOf = async (page: Page, id: string) => (await page.getByTestId(id).boundingBox())!;

/** The texts of the drawing that run past the box of the drawing (or of the given node). */
const outOfBox = (page: Page, id: string) =>
  page.getByTestId(id).evaluate((el) => {
    const frame = (el.tagName === 'DIV' ? el.querySelector('text')!.closest('svg')! : el.querySelector('rect.node')!).getBoundingClientRect();
    return [...el.querySelectorAll('text')]
      .filter((t) => {
        const r = t.getBoundingClientRect();
        return r.width > 0 && (r.left < frame.left - 1 || r.right > frame.right + 1);
      })
      .map((t) => t.textContent);
  });

test('band: the figures of a running job are on one line', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await show(page, 'atelier', [running()]);
  const tops: number[] = [];
  for (const id of FIGURES) tops.push(Math.round((await boxOf(page, `moves-${id}`)).y));
  expect(new Set(tops).size).toBe(1);
});

test('1440 x 900: the drawing and the head of the job are both in the first screen', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await show(page, 'atelier', [running()]);
  for (const id of ['move-flow', 'move-sheet']) {
    const b = await boxOf(page, id);
    expect(b.y, id).toBeGreaterThanOrEqual(0);
    expect(b.y + Math.min(b.height, 60), id).toBeLessThanOrEqual(900);
  }
  const state = await boxOf(page, 'move-state');
  expect(state.y + state.height).toBeLessThanOrEqual(900);
});

test('zones: the past jobs, the job, its figures, its curve and its settings are each at their place', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await show(page, 'atelier', [running(), OVER]);
  await expect(page.getByTestId('moves-axis-past')).toBeVisible(); // RE-1: the jobs are an axis of the line of choice
  await expect(page.getByTestId('moves-axis-running')).toBeVisible();
  await expect(sheet(page).getByTestId('move-state')).toBeVisible(); // RE-3: state and gestures in the sheet
  await expect(sheet(page).getByTestId('move-pause')).toBeVisible();
  await expect(page.getByTestId('moves-indicators')).toBeVisible(); // RE-4: the figures head the drawing
  await expect(sheet(page).getByTestId('move-curve')).toBeVisible(); // RE-5: the curve is in the column
  const [band, flow, col] = await Promise.all([boxOf(page, 'moves-indicators'), boxOf(page, 'move-flow'), boxOf(page, 'move-sheet')]);
  expect(band.y + band.height).toBeLessThanOrEqual(flow.y + 1);
  expect(flow.x + flow.width).toBeLessThanOrEqual(col.x + 1);
  await expect(sheet(page).getByTestId('move-rate-apply')).toBeVisible(); // RE-7: rate and concurrency in the sheet
  await expect(sheet(page).locator('[data-testid^="move-conc-"]').first()).toBeVisible();
  await expect(page.getByTestId('move-rate')).toHaveCount(1);
  await expect(sheet(page).getByTestId('move-rate')).toHaveCount(1);
  await page.getByTestId('moves-axis-past').click();
  await expect(page.getByTestId('moves-jobs').getByTestId('moves-timeline')).toBeVisible();
});

test('flow at the arrival: a node opens its broker in the column, which leads to it, and a ribbon carries its bubble', async ({ page }) => {
  await show(page, 'atelier', [running([[1, 2]], { size: 100, copied: 60 })]);
  await expect(page.getByTestId('move-flow')).toBeVisible();
  await expect(page.getByTestId('move-items')).toHaveCount(0);
  await expect(page.getByTestId('move-flow-ribbon-1-2')).toHaveAttribute('aria-label', /40.*60 %/s);
  await page.getByTestId('move-flow-node-1').click();
  await expect(page).toHaveURL(/lu=broker(:|%3A)1/);
  await page.getByTestId('move-broker-open').click();
  await expect(page).toHaveURL(/\/c\/atelier\/b\/1/);
});

test('asked at a date, the links of the box of a broker leave it: the job is shown as it is now', async ({ page }) => {
  // The sheet of the chosen broker stands in place of that of the job.
  await pose(page, 'atelier', [running([[1, 2]], { size: 100, copied: 60 })]);
  await page.goto(`/c/atelier/moves?lu=broker:1&at=${Date.now() - 60_000}&as=draw`);
  await expect(page.getByTestId('move-broker-open')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('move-broker-open')).not.toHaveAttribute('href', /at=/);
});

test('view=list is the table with its filters and its page, and the switch goes back to the drawing', async ({ page }) => {
  const many = running(Array.from({ length: 60 }, () => [1, 2] as [number, number]));
  await show(page, 'atelier', [many], '?view=list');
  await expect(page).toHaveURL(/view=table/);
  await expect(page.getByTestId('move-items')).toBeVisible();
  await expect(page.getByTestId('move-filter-all')).toBeVisible();
  await expect(page.getByTestId('move-range')).toBeVisible();
  await expect(page.getByTestId('move-flow')).toHaveCount(0);
  await page.getByTestId('moves-view-draw').click();
  await expect(page.getByTestId('move-flow')).toBeVisible();
  await expect(page).not.toHaveURL(/view=/);
});

test('the view in time: a layer for each broker that receives, what is estimated, a broker chosen, and a job that kept no line by broker', async ({ page }) => {
  const job = running([[1, 2], [1, 4]], { size: 3 * 1024 ** 3, copied: 1024 ** 3 });
  const at = (job.progress.samples as { at: number }[]).map((s) => s.at);
  const layer = at.map((_, i) => (i * 1024 ** 3) / 5);
  await show(page, 'atelier', [{ ...job, progress: { ...job.progress, series: { at, brokers: { 2: layer, 4: layer } } } }]);
  await page.getByTestId('moves-view-time').click();
  await expect(page).toHaveURL(/as=time/);
  await expect(page.getByTestId('move-time')).toHaveAttribute('data-unit', 'broker');
  await expect(page.getByTestId('move-time-layer-broker:2')).toHaveCount(1);
  await expect(page.getByTestId('move-time-proj')).toHaveCount(2);
  await expect(page.getByTestId('move-time-end')).toContainText('fini vers');
  await page.getByTestId('move-time-name-broker:4').click();
  await expect(page.getByTestId('move-broker')).toContainText('broker 4');
  await page.getByTestId('moves-view-draw').click();
  await expect(page.getByTestId('move-flow')).toBeVisible();
  await expect(page).not.toHaveURL(/as=/);

  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [job], '?as=time');
  await expect(page.getByTestId('move-time')).toHaveAttribute('data-series', 'none');
  await expect(page.getByTestId('move-time-total')).toContainText('Détail par broker pas gardé');
  await expect(page.getByTestId('move-time-layer-total')).toHaveCount(1);
});

test('a balance of the leaders arrives on the list of its partitions, with no drawing of flows', async ({ page }) => {
  const items: Item[] = [{ topic: 'orders', partition: 0, before: [1, 3], after: [3, 1], bytes: 100, state: 'pending' }];
  await show(page, 'atelier', [{ id: ID, extra: { kind: 'placement.leaders', counts: { pending: 1 } }, items }]);
  await expect(page.getByTestId('move-items')).toBeVisible();
  await expect(page.getByTestId('move-flow')).toHaveCount(0);
  await expect(page.getByTestId('move-curve')).toHaveCount(0);
});

// The brokers of a job are the boxes of the drawing; what each one still receives, gives and copies is read by choosing it.
test('brokers: each side of the drawing names its brokers, the one that receives says what remains, the one chosen says its figures', async ({ page }) => {
  await show(page, 'atelier', [running([[1, 2]], { size: 3 * 1024 ** 3, copied: 1024 ** 3 })]);
  await expect(page.getByTestId('move-flow-node-2-to')).toContainText('broker 2');
  await expect(page.getByTestId('move-flow-node-2-to')).toContainText(/2.*Gio/);
  await expect(page.getByTestId('move-flow-node-1')).toContainText('broker 1');
  await page.getByTestId('move-flow-node-2-to').click();
  const detail = page.getByTestId('move-broker');
  await expect(detail).toContainText('Reste');
  await expect(detail).toContainText('Copies en route');
  await expect(detail).toContainText('1 sur 5');
  await page.getByTestId('move-flow-node-1').click();
  await expect(detail).toContainText('Il lui reste à céder');
  await expect(detail).toContainText('Sert comme leader');
  await expect(detail).toContainText('4 Gio');
});

test('brokers: brokers=table is the table, its count by broker, and the switch goes back to the drawing', async ({ page }) => {
  await show(page, 'atelier', [running()], '?brokers=table');
  await expect(page).not.toHaveURL(/brokers=/);
  await page.getByTestId('move-by-broker').click();
  await expect(page.getByTestId('move-broker-row')).toHaveCount(2);
  await page.getByTestId('moves-view-draw').click();
  await expect(page.getByTestId('move-flow')).toBeVisible();
});

test('brokers: a silent source says the date of its last reading, on the drawing as beside the table', async ({ page }) => {
  const job = running();
  await show(page, 'atelier', [{ ...job, progress: { ...job.progress, capture_at: 1 } }]);
  await expect(page.getByTestId('move-flow-silent')).toBeVisible();
  await expect(sheet(page).getByTestId('move-silent')).toBeVisible();
  await page.getByTestId('moves-view-table').click();
  await expect(sheet(page).getByTestId('move-silent')).toBeVisible();
});

for (const width of [1280, 1500]) {
  test(`brokers: at ${width} px the drawing cuts no text and stays beside the column`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await show(page, 'atelier', [running([[1, 2], [4, 5]])]);
    await expect(page.getByTestId('move-flow-node-1')).toBeVisible();
    expect(await outOfBox(page, 'move-flow')).toEqual([]);
    const [flow, col] = await Promise.all([boxOf(page, 'move-flow'), boxOf(page, 'move-sheet')]);
    expect(flow.x + flow.width).toBeLessThanOrEqual(col.x + 1);
    expect(await noSideScroll(page)).toBeLessThanOrEqual(0);
  });
}

test('strip: beside the sheet at 1280 px, each figure reads its lines whole', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await show(page, 'atelier', [running()]);
  const over = await page.getByTestId('moves-indicators').evaluate((nav) =>
    [...nav.querySelectorAll('.figure, .figure *')].filter((e) => (e as HTMLElement).clientWidth > 0 && (e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 1)).map((e) => e.textContent),
  );
  expect(over).toEqual([]);
  await expect(page.getByTestId('moves-parts')).toContainText('partition');
});

// The bilan and the next plan. `summary` is what the server gives for a job that is over.
const REQUEST = { within: { family: 'orders' }, criteria: ['bytes'] };
const SUMMARY = { duration_ms: 3_600_000, running_ms: 3_600_000, rate_per_receiver: 2 * 1048576, criteria: [], no_next: false };
const PARTIAL = { state: 'done', ended: 2, partial: true, kind: 'placement.rebalance', request: REQUEST, counts: { done: 8, failed: 2 }, bytes: { done: 8 * 1024 ** 3, failed: 2 * 1024 ** 3 }, estimate_low_s: 1800, estimate_high_s: 1800 };

async function showOver(page: Page, cluster: string, extra: Record<string, unknown>, summary: Record<string, unknown> | null = SUMMARY, failures: { error: string; n: number }[] = [], query = '') {
  await show(page, cluster, [{ id: ID, extra, summary, failures }], query);
}

test('bilan: the bars say planned and real, a gap of 10 % or more is marked, the summary is in the column, once', async ({ page }) => {
  await showOver(page, 'atelier', PARTIAL);
  const bilan = sheet(page).getByTestId('move-bilan');
  await expect(bilan).toBeVisible();
  await expect(bilan.getByTestId('move-summary')).toBeVisible();
  await expect(bilan.getByTestId('move-bilan-duration')).toHaveAttribute('data-gap', 'true'); // 1 h for 30 min planned
  await expect(bilan.getByTestId('move-bilan-partitions')).toHaveAttribute('data-gap', 'true'); // 8 of 10
  await expect(bilan.getByTestId('move-bilan-rate')).toHaveAttribute('data-gap', 'true'); // 2 MiB/s for 1
  await expect(page.getByTestId('move-summary')).toHaveCount(1);
});

test('bilan: a job that is not over has no bilan, a job with no estimate has no duration bar', async ({ page }) => {
  await show(page, 'atelier', [running()]);
  await expect(page.getByTestId('move-bilan')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await showOver(page, 'atelier', { ...PARTIAL, estimate_low_s: undefined, estimate_high_s: undefined });
  await expect(page.getByTestId('move-bilan')).toBeVisible();
  await expect(page.getByTestId('move-bilan-duration')).toHaveCount(0);
});

test('bilan: a gap under 10 % is not marked', async ({ page }) => {
  await showOver(page, 'atelier', { ...PARTIAL, counts: { done: 10 }, bytes: { done: 1024 ** 3 } }, { ...SUMMARY, running_ms: 1_900_000 });
  await expect(page.getByTestId('move-bilan-duration')).toHaveAttribute('data-gap', 'false');
  await expect(page.getByTestId('move-bilan-partitions')).toHaveAttribute('data-gap', 'false');
});

test('bilan: the failures by reason are in the column, a pick keeps them in the table', async ({ page }) => {
  await showOver(page, 'atelier', PARTIAL, SUMMARY, [{ error: 'kafka:REQUEST_TIMED_OUT: délai', n: 2 }]);
  const bilan = page.getByTestId('move-bilan');
  await expect(bilan.getByTestId('move-failures')).toBeVisible();
  await bilan.getByTestId('move-failure-pick').click();
  await expect(page).toHaveURL(/view=table/);
  await expect(page).toHaveURL(/state=failed/);
  await expect(page.getByTestId('move-items')).toBeVisible();
});

test('next plan: offered once on a partial rebalance that is over, and the click opens the form filled by the request, in the card of the job', async ({ page }) => {
  await showOver(page, 'atelier', PARTIAL);
  await expect(page.getByTestId('move-next-plan')).toHaveCount(1);
  await expect(page.getByTestId('move-bilan').getByTestId('move-next-plan')).toBeVisible();
  await page.getByTestId('move-next-plan').click();
  const form = page.getByTestId('move-job').getByTestId('action-preview-button');
  await expect(form).toBeVisible();
  await expect(page.getByTestId('move-job')).toHaveAttribute('data-job', String(ID));
  await expect(page.getByTestId('scope-family-chosen')).toContainText('orders');
});

test('next plan: absent for a reader, on a closed cluster, with no_next, without a request, and on a job that is not partial', async ({ page }) => {
  await showOver(page, 'atelier', PARTIAL, { ...SUMMARY, no_next: true });
  await expect(page.getByTestId('move-summary')).toBeVisible();
  await expect(page.getByTestId('move-next-plan')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await showOver(page, 'atelier', { ...PARTIAL, request: undefined });
  await expect(page.getByTestId('move-summary')).toBeVisible();
  await expect(page.getByTestId('move-next-plan')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await showOver(page, 'atelier', { ...PARTIAL, partial: false });
  await expect(page.getByTestId('move-summary')).toBeVisible();
  await expect(page.getByTestId('move-next-plan')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await showOver(page, 'demo', PARTIAL);
  await expect(page.getByTestId('move-summary')).toBeVisible();
  await expect(page.getByTestId('move-next-plan')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await asReader(page);
  await showOver(page, 'atelier', PARTIAL);
  await expect(page.getByTestId('move-summary')).toBeVisible();
  await expect(page.getByTestId('move-next-plan')).toHaveCount(0);
});

test('next plan: the form falls at the change of job', async ({ page }) => {
  await showOver(page, 'atelier', PARTIAL);
  await page.getByTestId('move-next-plan').click();
  await expect(page.getByTestId('move-job').getByTestId('action-preview-button')).toBeVisible();
  await page.goto(`/c/atelier/moves?job=${ID + 1}`);
  await expect(page.getByTestId('action-preview-button')).toHaveCount(0);
});

// What moves outside Koncierge is chosen in a panel at the foot, mounted once, with a job shown or without one; a plan of the assistant opens its form in both cases.
const OUTSIDE_PLANS: Record<string, unknown> = {
  c1: { cluster: 'atelier', kind: 'placement.cancel', body: { kind: 'placement.cancel', reassigned: [{ topic: 'orders', parts: [{ partition: 0, to: [1, 2, 3] }] }] } },
  u1: { cluster: 'atelier', kind: 'placement.unthrottle', body: { kind: 'placement.unthrottle', topics: ['orders'], brokers: [1] } },
};
const OUTSIDE = { moves: [], move_partitions: 0, move_topics: 0, throttle_topics: 0, topics: [], brokers: [] };

for (const withJob of [true, false]) {
  test(`outside: at the foot, once, and the plans of the assistant open their form, ${withJob ? 'with' : 'without'} a job shown`, async ({ page }) => {
    await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ json: { ...OUTSIDE, moves_at: Date.now() } }));
    await page.route('**/assistant/plans/*', (r) => r.fulfill({ json: OUTSIDE_PLANS[r.request().url().split('/').pop() ?? ''] }));
    await pose(page, 'atelier', withJob ? [running()] : []);
    await page.goto('/c/atelier/moves?plan=c1');
    await expect(page.getByTestId('outside-cancel-form')).toBeVisible({ timeout: 20_000 });
    await expect(page).not.toHaveURL(/plan=/);
    await expect(page.locator('#moves-outside')).toHaveCount(1);
    await page.goto('/c/atelier/moves?plan=u1');
    await expect(page.getByTestId('outside-unthrottle-form')).toBeVisible({ timeout: 20_000 });
    const under = await page.locator('#moves-outside').evaluate((e) => {
      const top = e.getBoundingClientRect().top;
      return [...e.parentElement!.children].filter((c) => c !== e && c.getBoundingClientRect().height > 0 && c.getBoundingClientRect().bottom > top + 1).map((c) => c.outerHTML.slice(0, 80));
    });
    expect(under).toEqual([]);
    await expect(page.getByTestId('move-job')).toHaveCount(withJob ? 1 : 0);
  });
}

// Awkward states and the height of the page: what is asserted is a count, a box, never a time.
const many = (n: number) => Array.from({ length: n }, (_, i) => [i + 1, 101 + i] as [number, number]);

test('awkward: one pair draws one ribbon between two nodes', async ({ page }) => {
  await show(page, 'atelier', [running()]);
  await expect(page.getByTestId('move-flow-ribbon-1-2')).toHaveCount(1);
  await expect(page.locator('[data-testid^="move-flow-ribbon-"]')).toHaveCount(1);
  await expect(page.locator('[data-testid^="move-flow-node-"]')).toHaveCount(2);
});

test('awkward: 24 brokers on each side are all drawn, and the page does not scroll sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await show(page, 'atelier', [running(many(24))]);
  await expect(page.locator('[data-testid^="move-flow-ribbon-"]')).toHaveCount(24, { timeout: 20_000 });
  await expect(page.locator('[data-testid^="move-flow-node-"]')).toHaveCount(48);
  await page.getByTestId('move-flow-node-124-to').scrollIntoViewIfNeeded();
  await expect(page.getByTestId('move-flow-node-124-to')).toBeInViewport();
  expect(await noSideScroll(page)).toBeLessThanOrEqual(0);
});

test('awkward: a topic of 80 characters in the table stays whole on its row, with no sideways scroll', async ({ page }) => {
  const topic = `${'metrics-'.repeat(5)}${'x'.repeat(30)}.${'y'.repeat(9)}`.slice(0, 80);
  expect(topic).toHaveLength(80);
  await page.setViewportSize({ width: 1280, height: 900 });
  await show(page, 'atelier', [running([[1, 2]], { topic })], '?view=table');
  const items = page.getByTestId('move-items');
  await expect(items).toBeVisible({ timeout: 20_000 });
  await expect(items.locator('a.who', { hasText: topic })).toHaveCount(1);
  expect(await noSideScroll(page)).toBeLessThanOrEqual(0);
});

test('awkward: a job that is over with no reading says the bilan has no speed', async ({ page }) => {
  await showOver(page, 'atelier', { state: 'done', ended: 2, counts: { done: 10 }, bytes: { done: 1024 ** 3 }, estimate_low_s: 1800, estimate_high_s: 1800 }, { ...SUMMARY, rate_per_receiver: 0 });
  await expect(page.getByTestId('move-bilan')).toBeVisible();
  await expect(page.getByTestId('move-bilan-rate')).toHaveCount(0);
  await expect(page.getByTestId('move-bilan-rate-none')).toBeVisible();
  await expect(page.getByTestId('move-bilan-partitions')).toBeVisible();
});

test('awkward: a job of elections has neither curve, nor flow: the list and the bilan', async ({ page }) => {
  const extra = { kind: 'placement.leaders', state: 'done', ended: 2, counts: { done: 10 }, elections: { done: 10 }, estimate_low_s: 60, estimate_high_s: 60 };
  const items: Item[] = [{ topic: 'orders', partition: 0, before: [1, 3], after: [3, 1], bytes: 100, state: 'done' }];
  await show(page, 'atelier', [{ id: ID, extra, items, summary: SUMMARY }], `?job=${ID}`);
  await expect(page.getByTestId('move-items')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('move-bilan')).toBeVisible();
  for (const id of ['move-curve', 'move-flow']) await expect(page.getByTestId(id)).toHaveCount(0);
});

test('height: a job running and a job over, each within 1 350 px at 1440 of width', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const high = () => page.evaluate(() => document.documentElement.scrollHeight);
  await show(page, 'atelier', [running()]);
  expect(await high()).toBeLessThanOrEqual(1350);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await showOver(page, 'atelier', PARTIAL, SUMMARY, [{ error: 'kafka:REQUEST_TIMED_OUT: délai', n: 2 }]);
  await expect(page.getByTestId('move-bilan')).toBeVisible();
  expect(await high()).toBeLessThanOrEqual(1350);
});

// Defects seen on the captures of /moves, one test each (texts and boxes).
for (const width of [1280, 1500]) {
  test(`fix ${width}: the button of the header reads whole, inside its bar`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await show(page, 'atelier', [running()]);
    const button = page.getByTestId('move-new-button');
    await expect(button).toHaveText('Rééquilibrer…');
    const [b, bar, over] = await Promise.all([button.boundingBox(), page.getByTestId('action-bar').boundingBox(), button.evaluate((e) => e.scrollWidth - e.clientWidth)]);
    expect(over).toBeLessThanOrEqual(0);
    expect(b!.x).toBeGreaterThanOrEqual(bar!.x);
    expect(b!.x + b!.width).toBeLessThanOrEqual(bar!.x + bar!.width + 0.5);
  });
}

test('fix: the sheet says each fact apart: the author, the date, the concurrency and, for a reader, the throttle', async ({ page }) => {
  await show(page, 'atelier', [running()]);
  await expect(sheet(page)).toContainText('admin');
  await expect(sheet(page).getByTestId('move-conc-5')).toHaveAttribute('aria-pressed', 'true');
  await asReader(page);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [running()]);
  await expect(sheet(page).getByTestId('move-throttle')).toHaveText('Throttle : 1 Mio/s');
  await expect(sheet(page).getByTestId('move-conc-value')).toHaveText('5 simultanés par broker');
});

test('fix: the pause for the health agrees its count in number', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, extra: { state: 'paused', reason: 'under_min_isr:1' } }]);
  await expect(page.getByTestId('move-reason')).toContainText('1 partition passée sous min.insync.replicas');
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID, extra: { state: 'paused', reason: 'under_min_isr:3' } }]);
  await expect(page.getByTestId('move-reason')).toContainText('3 partitions passées sous min.insync.replicas');
});

test('fix: the curve of the column stays inside the column', async ({ page }) => {
  await show(page, 'atelier', [running()]);
  await expect(page.getByTestId('move-curve-spark')).toBeVisible();
  const [spark, col] = await Promise.all([boxOf(page, 'move-curve-spark'), boxOf(page, 'move-sheet')]);
  expect(spark.x).toBeGreaterThanOrEqual(col.x - 0.5);
  expect(spark.x + spark.width).toBeLessThanOrEqual(col.x + col.width + 0.5);
});

test('fix: « 0 sur 1 » says one partition in the singular, and plural from two', async ({ page }) => {
  await show(page, 'atelier', [running()]);
  await expect(page.getByTestId('moves-parts')).toContainText('0 sur 1');
  await expect(page.getByTestId('moves-parts')).toContainText('partition arrivée');
  await expect(page.getByTestId('moves-parts')).not.toContainText('partitions arrivées');
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [running([[1, 2], [4, 5]])]);
  await expect(page.getByTestId('moves-parts')).toContainText('0 sur 2');
  await expect(page.getByTestId('moves-parts')).toContainText('partitions arrivées');
});

test('fix: the nodes of the flow read their whole value at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await show(page, 'atelier', [running([[12, 11]], { size: 229638144, copied: 0 })]);
  await expect(page.getByTestId('move-flow')).toBeVisible();
  for (const id of ['move-flow-node-12', 'move-flow-node-11-to']) {
    await expect(page.getByTestId(id)).toContainText('219');
    expect(await outOfBox(page, id), id).toEqual([]);
  }
});

// The five gestures of the bar, in every state.
const FIVE = [
  ['move-new-button', 'rebalance'],
  ['move-start-drain', 'drain'],
  ['move-start-move', 'move'],
  ['move-start-replication', 'replication'],
  ['move-start-leaders', 'leaders'],
] as const;

test('entry: a reader has none of the five buttons and is told why', async ({ page }) => {
  await asReader(page);
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('moves-empty').or(page.getByTestId('moves-timeline')).or(page.getByTestId('move-sheet')).first()).toBeVisible();
  for (const [id] of FIVE) await expect(page.getByTestId(id)).toHaveCount(0);
  await expect(page.getByTestId('move-new')).toHaveCount(0);
  await pose(page, 'atelier', []);
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('moves-empty')).toContainText('Aucune partition ne se déplace');
  await expect(page.getByTestId('move-new-reader')).toBeVisible();
  for (const [id] of FIVE) await expect(page.getByTestId(id)).toHaveCount(0);
});

test('entry: a cluster closed to actions shows five closed buttons, the reason in the bubble, and a click opens nothing', async ({ page }) => {
  await page.goto('/c/demo/moves');
  for (const [id] of FIVE) {
    const b = page.getByTestId(id);
    await expect(b).toHaveAttribute('aria-disabled', 'true');
    await b.hover();
    await expect(page.getByRole('tooltip')).toContainText('fermé aux actions');
    await b.click({ force: true });
  }
  await expect(page.getByTestId('move-new')).toHaveCount(0);
});

test('entry: each of the five buttons opens the form on its gesture, still changeable, never two forms', async ({ page }) => {
  await pose(page, 'atelier', []);
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('moves-empty')).toBeVisible();
  await expect(page.getByTestId('move-new')).toHaveCount(0);
  for (const [id, gesture] of FIVE) {
    await page.getByTestId(id).click();
    await expect(page.getByTestId('move-new')).toHaveCount(1);
    await expect(page.getByTestId(id)).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId(`new-move-${gesture}`)).toHaveAttribute('aria-pressed', 'true');
  }
  await page.getByTestId('new-move-leaders').click();
  await expect(page.getByTestId('new-move-leaders')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('move-new')).toHaveCount(1);
});

// The criteria of the screen, on a running job with everything it can draw.
async function showWhole(page: Page, width: number, height: number, others: Case[] = []) {
  await page.setViewportSize({ width, height });
  await page.route(`**${url}/moves/outside*`, (r) => r.fulfill({ json: { moves: [], move_partitions: 0, move_topics: 0, throttle_topics: 0, topics: [], brokers: [], moves_at: Date.now() } }));
  await show(page, 'atelier', [running(), ...others]);
  await expect(page.getByTestId('move-flow')).toBeVisible();
}

test('criteria 1440 x 900: the figures, the drawing and the head of the job are in the first screen, 35 commands at most beside the frame', async ({ page }) => {
  await showWhole(page, 1440, 900);
  for (const id of ['moves-indicators', 'move-flow', 'move-sheet']) {
    const b = await boxOf(page, id);
    expect(b.y, id).toBeGreaterThanOrEqual(0);
    expect(b.y + Math.min(b.height, 60), id).toBeLessThanOrEqual(900);
  }
  const n = await page
    .getByTestId('screen')
    .locator('button:visible, a:visible, input:visible, select:visible')
    .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="move-flow"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).map((e) => e.getAttribute('data-testid') ?? e.tagName));
  expect(n.length, 'visible commands').toBeGreaterThan(0);
  expect(n.length, `visible commands: ${n.join(' ')}`).toBeLessThanOrEqual(35);
});

test('criteria 1440 x 900: the flow starts in the first screen', async ({ page }) => {
  await showWhole(page, 1440, 900);
  expect((await boxOf(page, 'move-flow')).y, 'the flow starts in the first screen').toBeLessThan(900);
});

test('criteria 1280: the bar holds its five gestures on one line, the export is at the foot of the column', async ({ page }) => {
  await showWhole(page, 1280, 800);
  const bar = page.getByTestId('action-bar');
  for (const [id] of FIVE) {
    await expect(bar.getByTestId(id)).toBeVisible();
    expect(((await bar.getByTestId(id).textContent()) ?? '').trim().length, id).toBeGreaterThan(0);
  }
  await expect(page.getByTestId('side-foot').locator('[data-testid^="export"]').first()).toBeVisible();
  const spread = await bar.evaluate((el) => {
    const c = [...el.querySelectorAll('button, a')].filter((x) => x.getClientRects().length && !x.closest('[role="menu"]')).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
    return c.length ? Math.max(...c) - Math.min(...c) : 0;
  });
  expect(spread, 'vertical spread of the bar').toBeLessThanOrEqual(4);
  const b = (await bar.boundingBox())!;
  expect(b.y + b.height).toBeLessThanOrEqual(800);
  expect(await noSideScroll(page)).toBeLessThanOrEqual(0);
});

test('criteria: the flow (S-5) is clickable, a node opens its broker', async ({ page }) => {
  await showWhole(page, 1440, 900);
  await expect(page.getByTestId('move-flow-ribbon-1-2')).toHaveAttribute('aria-label', /60 %/); // a flat path has no box: it is read by its label
  await page.getByTestId('move-flow-node-1').click();
  await expect(page.getByTestId('move-broker-open')).toHaveAttribute('href', /\/b\/1/);
});

test('criteria: no bare value in the figures, the past jobs in time and their table', async ({ page }) => {
  const over = { state: 'done', ended: 2, updated: 2, counts: { done: 3 }, bytes: { done: 1024 } };
  await show(page, 'atelier', [running()]);
  const bare = await page.getByTestId('moves-indicators').locator('.figure').evaluateAll((els) => els.filter((e) => !(e.querySelector('b')?.textContent ?? '').trim() || (e.textContent ?? '').trim() === (e.querySelector('b')?.textContent ?? '').trim()).map((e) => e.getAttribute('data-testid')));
  expect(bare).toEqual([]);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID, extra: over }]);
  const bareLine = await page.getByTestId('moves-timeline-rows').locator('li').evaluateAll((els) =>
    els.filter((e) => !e.querySelector('.plot .bar') || !(e.querySelector('.moved')?.textContent ?? '').trim()).map((e) => e.getAttribute('data-testid')),
  );
  expect(bareLine).toEqual([]);
  await expect(page.getByTestId(`moves-timeline-row-${ID}`)).toContainText('3 partitions');
  await page.getByTestId('moves-view-table').click();
  await expect(page.getByTestId(`move-row-${ID}`)).toContainText('3 sur 3');
  await expect(page.getByTestId(`move-row-${ID}`)).toContainText('Fini');
});

test('criteria: no bare value in the table of the partitions and in the bilan', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const items: Item[] = [
    { topic: 'orders', partition: 0, before: [1, 3], after: [2, 3], bytes: 100, state: 'done' },
    { topic: 'orders', partition: 1, before: [1, 3], after: [2, 3], bytes: 100, state: 'failed', error: 'x' },
  ];
  const extra = { state: 'done', ended: 2, counts: { done: 1, failed: 1 }, bytes: { done: 1024, failed: 1024 }, estimate_low_s: 1800, estimate_high_s: 1800 };
  await show(page, 'atelier', [{ id: ID, extra, items, summary: SUMMARY }], `?job=${ID}&view=table`);
  await expect(page.getByTestId('move-items')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('move-item')).toHaveCount(2);
  await expect(page.locator('[data-testid="move-item"][data-state="done"]')).toContainText('Déplacée');
  await expect(page.locator('[data-testid="move-item"][data-state="failed"]')).toContainText('En échec');
  await expect(page.getByTestId('move-item-error')).toHaveCount(1);
  const bars = await page.getByTestId('move-bilan').locator('ul.bars li').evaluateAll((els) => els.filter((e) => e.querySelectorAll('.track i').length !== 2 || !(e.querySelector('.l')?.textContent ?? '').trim()).length);
  expect(bars).toBe(0);
  await expect(page.getByTestId('move-bilan').locator('ul.bars li').first()).toBeVisible();
});

test('zones: each zone of the screen and the drawing of the flows are at their place', async ({ page }) => {
  await showWhole(page, 1440, 900, [OVER]);
  const bar = page.getByTestId('action-bar');
  await expect(page.getByTestId('moves-axis-past')).toBeVisible(); // RE-1
  for (const [id] of FIVE) await expect(bar.getByTestId(id)).toBeVisible(); // RE-2: the launch is in the bar
  await expect(page.getByTestId('move-new')).toHaveCount(0);
  await expect(sheet(page).getByTestId('move-state')).toBeVisible(); // RE-3
  await expect(page.getByTestId('moves-indicators')).toBeVisible(); // RE-4
  await expect(sheet(page).getByTestId('move-curve')).toBeVisible(); // RE-5
  await expect(page.getByTestId('move-parts').getByTestId('move-flow-node-2-to')).toBeVisible(); // RE-6: the brokers are the boxes of the drawing
  await expect(sheet(page).getByTestId('move-rate-apply')).toBeVisible(); // RE-7
  await expect(page.getByTestId('move-parts').getByTestId('move-flow')).toBeVisible(); // RE-8 and S-5
  await page.getByTestId('moves-view-table').click();
  await expect(page.getByTestId('move-items')).toBeVisible();
  await expect(page.getByTestId('move-new-button')).toHaveAttribute('aria-disabled', 'true'); // RE-11: no second launch while a job runs
});

test('zones: the bilan is in the column of a job that is over', async ({ page }) => {
  await showOver(page, 'atelier', PARTIAL);
  await expect(sheet(page).getByTestId('move-bilan')).toBeVisible();
});
