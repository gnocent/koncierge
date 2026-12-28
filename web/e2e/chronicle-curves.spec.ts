import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openCompare, pickAtFoot } from './foot-helpers';

// The marks of the curves of a topic (v33, lot D4a). The cluster `chronique` (see serve.sh, the seed `-chronicle`) holds, in the history of
// payments.orders, a change of its retention with the gesture of alice that made it, and a change declared by a person; a curve carries
// nothing unless the address asks for it (`marks=self` or `marks=near`), and then every curve of the page carries the same marks.
// The curves of a topic are the view Courbes of its Historique.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const TOPIC = '/c/chronique/t/payments.orders?tab=curves&win=1h';

/** The addresses of the chronicle that the page asks for. */
function chronicleCalls(page: Page): URL[] {
  const calls: URL[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname.endsWith('/chronicle')) calls.push(u);
  });
  return calls;
}

/**
 * Those of them that are read for the marks of the curves: their window ends on a whole minute. The Historique of the topic reads the
 * chronicle for its own drawing too, over its own period, whatever `marks` says.
 */
const forMarks = (calls: URL[]) => calls.filter((u) => Number(u.searchParams.get('to')) % 60_000 === 0);

/** The two curves of the topic have their readings (the replay of the cluster gives them a few minutes of them). */
async function drawn(page: Page) {
  for (const kind of ['topic_end', 'topic_bytes']) {
    const curve = page.getByTestId(`curve-${kind}`);
    await expect(curve).toBeVisible();
    await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 60_000 }).toBeGreaterThan(1);
  }
}

test('a curve opens on the object and its neighbours (the choice validated for v33), and the chronicle is read for them', async ({ page }) => {
  const calls = chronicleCalls(page);
  await page.goto(TOPIC);
  await drawn(page);
  await openCompare(page);
  await expect(page.getByTestId('foot-marks-near')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('foot-marks-none')).toHaveAttribute('aria-pressed', 'false');
  await expect.poll(() => forMarks(calls).length).toBeGreaterThan(0);
  expect(forMarks(calls)[0].searchParams.get('near')).toBe('near');
});

test('none is chosen and kept: nothing is drawn and the chronicle is not read for the curves', async ({ page }) => {
  const calls = chronicleCalls(page);
  await page.goto(`${TOPIC}&marks=none`);
  await drawn(page);
  await openCompare(page);
  await expect(page.getByTestId('foot-marks-none')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('curve-mark')).toHaveCount(0);
  expect(forMarks(calls)).toHaveLength(0);
});

test('this object: its change, its gesture and its declared change are drawn solid on every curve of the page, and the choice is in the address', async ({ page }) => {
  const calls = chronicleCalls(page);
  await page.goto(TOPIC);
  await drawn(page);
  await openCompare(page);
  await page.getByTestId('foot-marks-self').click();
  await expect(page).toHaveURL(/marks=self/);
  await expect(page.getByTestId('foot-marks-self')).toHaveAttribute('aria-pressed', 'true');
  for (const id of ['curve-topic_end', 'curve-topic_bytes']) {
    const curve = page.getByTestId(id);
    await expect(curve.locator('[data-testid="curve-mark"][data-kind="change"]')).not.toHaveCount(0);
    await expect(curve.locator('[data-testid="curve-mark"][data-kind="declared"]')).not.toHaveCount(0);
    await expect(curve.locator('[data-testid="curve-mark"][data-near="true"]')).toHaveCount(0);
    await expect(curve.getByTestId('curve-mark-icon').first()).toBeVisible();
  }
  // The gesture that made the change is on the same line as the change (one mark): the answer says whose it is.
  const answer = await (await page.request.get(`/api/v1/clusters/chronique/chronicle?${forMarks(calls).at(-1)!.searchParams}`)).json();
  const change = answer.items.find((it: { source: string; type: string }) => it.source === 'event' && it.type === 'topic_config_changed');
  expect(change.gesture_id).toBeGreaterThan(0);
  expect(change.actor).toBe('alice');
  expect(forMarks(calls).at(-1)!.searchParams.get('near')).toBe('self');
  expect(forMarks(calls).at(-1)!.searchParams.get('name')).toBe('payments.orders');
  // A page loaded on the address shows the same, and going back to none takes the marks off and puts `none` in the address (the default is the neighbours).
  await page.reload();
  await openCompare(page);
  await expect(page.getByTestId('foot-marks-self')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('curve-topic_end').getByTestId('curve-mark').first()).toBeVisible();
  await page.getByTestId('foot-marks-none').click();
  await expect(page).toHaveURL(/marks=none/);
  await expect(page.getByTestId('curve-mark')).toHaveCount(0);
});

test('and its neighbours: the same marks at least, read with near=near', async ({ page }) => {
  const calls = chronicleCalls(page);
  await page.goto(`${TOPIC}&marks=self`);
  const mine = page.getByTestId('curve-topic_end').getByTestId('curve-mark');
  await expect(mine.first()).toBeVisible();
  const own = await mine.count();
  await openCompare(page);
  await page.getByTestId('foot-marks-near').click();
  await expect(page).toHaveURL(/marks=near/);
  await expect.poll(() => forMarks(calls).at(-1)?.searchParams.get('near')).toBe('near');
  await expect.poll(() => mine.count()).toBeGreaterThanOrEqual(own);
});

test('over seven and fifteen days the window of the chronicle is the one of the band, and the server answers it', async ({ page }) => {
  for (const [win, days] of [['7d', 7], ['15d', 15]] as const) {
    const answered = page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/chronicle') && forMarks([new URL(r.url())]).length === 1);
    await page.goto(`/c/chronique/t/payments.orders?tab=curves&win=${win}&marks=self`);
    const r = await answered;
    expect(r.status()).toBe(200);
    const u = new URL(r.url());
    expect(Number(u.searchParams.get('to')) - Number(u.searchParams.get('from'))).toBe(days * 24 * 3600 * 1000);
    expect((await r.json()).items.length).toBeGreaterThan(0);
  }
});

/** The answer of the server for the page, changed by `edit` (a real answer, completed: the page reads what the route gave it). */
async function changed(page: Page, edit: (a: any) => void) {
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const a = await r.json();
    edit(a);
    await route.fulfill({ response: r, json: a });
  });
}

test('a mark opens on a click: the old and the new value first, then the key, the gesture and its author, the shortcuts', async ({ page }) => {
  await page.goto(`${TOPIC}&marks=self`);
  const curve = page.getByTestId('curve-topic_end');
  const foot = curve.locator('[data-testid="curve-mark"][data-kind="change"]').first();
  await expect(foot).toBeVisible();
  await curve.locator('[data-testid="curve-mark-foot"]').filter({ has: page.getByTestId('curve-mark-icon') }).first().waitFor();
  // The foot that stands under the change line is the first one whose bubble tells a change: open them one by one.
  const feet = curve.getByTestId('curve-mark-foot');
  let found = false;
  for (let i = 0; i < (await feet.count()) && !found; i++) {
    await feet.nth(i).click();
    found = (await curve.getByTestId('mark-old').count()) > 0;
    if (!found) await feet.nth(i).click();
  }
  expect(found).toBe(true);
  const bubble = curve.getByTestId('mark-bubble');
  await expect(curve.getByTestId('mark-old')).toHaveText(/^7 [jd]/);
  await expect(curve.getByTestId('mark-new')).toHaveText(/^1 [jd]/);
  await expect(curve.getByTestId('mark-key')).toHaveText('retention.ms');
  await expect(curve.getByTestId('mark-gesture-by')).toContainText('alice');
  for (const id of ['gesture', 'configuration']) await expect(bubble.getByTestId(`mark-link-${id}`)).toBeVisible();
  await expect(bubble.getByTestId('mark-link-configuration')).toHaveAttribute('href', /\/t\/payments\.orders\?tab=config/);
  // The gesture leads to the journal of the cluster, on its entry (the parameter that the journal reads: `entry`).
  await expect(bubble.getByTestId('mark-link-gesture')).toHaveAttribute('href', /\/c\/chronique\/journal\?entry=[1-9]\d*$/);
  // The Activity tab exists: the shortcut to Just before leads to it.
  await expect(bubble.getByTestId('mark-link-justBefore')).toHaveCount(1);
  // Escape closes it.
  await page.keyboard.press('Escape');
  await expect(bubble).toHaveCount(0);
});

test('close marks make a pile: five lines at most, then the others are counted', async ({ page }) => {
  await changed(page, (a) => {
    const base = a.items.find((it: { source: string; type: string }) => it.source === 'event' && it.type === 'topic_config_changed');
    for (let i = 1; i <= 6; i++) a.items.push({ ...base, ref: 9000 + i, key: `event:${9000 + i}`, count: 1, ts: base.ts + i * 1000, ts_lo: 0, gesture_id: 0, actor: '' });
  });
  await page.goto(`${TOPIC}&marks=self`);
  const pile = page.getByTestId('curve-topic_end').locator('[data-testid="curve-mark-foot"][data-count]').filter({ hasText: /^\s*[2-9]/ }).first();
  await expect(pile).toBeVisible();
  await pile.click();
  await expect(page.getByTestId('mark-pile-line')).toHaveCount(5);
  await expect(page.getByTestId('mark-pile-more')).toContainText('2');
  await expect(page.getByTestId('mark-pile-activity')).toHaveCount(1); // the others are one click away, in the Activity tab
});

test('the states without marks are said once, with their reason: none, not read, in part, a reader without gestures', async ({ page }) => {
  const states: [string, (a: any) => void][] = [
    ['empty', (a) => { a.items = []; }],
    ['partial', (a) => { a.partial = true; }],
    ['no-gestures', (a) => { a.gestures = false; a.items.forEach((it: any) => { delete it.gesture_id; }); }],
  ];
  for (const [id, edit] of states) {
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await changed(page, edit);
    await page.goto(`${TOPIC}&marks=self`);
    await expect(page.getByTestId(`marks-state-${id}`)).toBeVisible();
  }
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await page.route('**/chronicle?*', (r) => r.abort());
  await page.goto(`${TOPIC}&marks=self`);
  await expect(page.getByTestId('marks-state-error')).toBeVisible();
  await drawn(page);
});

test('a window that ends now is pending: it is said next to the empty state, never in its place', async ({ page }) => {
  await changed(page, (a) => { a.pending = true; a.items = []; });
  await page.goto(`${TOPIC}&marks=self`);
  await expect(page.getByTestId('marks-state-empty')).toBeVisible();
  await expect(page.getByTestId('marks-pending')).toBeVisible();
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await changed(page, (a) => { a.pending = true; a.partial = true; });
  await page.goto(`${TOPIC}&marks=self`);
  await expect(page.getByTestId('marks-state-partial')).toBeVisible();
  await expect(page.getByTestId('marks-pending')).toBeVisible();
});

// The curves of a broker and of a source connector carry the same marks as the ones of a topic: the page reads the chronicle of
// its own object (`kind`, `name`), and the answer of the server is completed with one change of this object, dated from the window that it was asked.
const OTHERS: [string, string, string, string, string, string][] = [
  ['broker', `/c/jbod/b/2?tab=health&view=curves&win=1h`, 'broker_leaders', 'broker', '2', 'jbod'],
  // A source writes into topics and has their rate as its curve; a sink has none, its lag is in the drawing of its Activity.
  ['connector', `/c/histoire/connect/main/orders-source?win=1h`, 'topic_end', 'connector', 'main/orders-source', 'histoire'],
];
test('group: the History tab asks the chronicle of the consumer group, and draws its change', async ({ page }) => {
  const calls = chronicleCalls(page);
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    const a = await r.json();
    const to = Number(new URL(route.request().url()).searchParams.get('to'));
    a.items = [{ source: 'event', type: 'topic_config_changed', ts: to - 600_000, ts_lo: 0, count: 1, ref: 7001, relation: 'self', object: { kind: 'group', name: 'clickstream-agg' }, details: { key: 'retention.ms', old: '1', new: '2' } }];
    await route.fulfill({ response: r, json: a });
  });
  await page.goto('/c/kafka4-replay/g/clickstream-agg?view=activity&win=1h');
  const marks = page.getByTestId('history-rung');
  await expect(marks).toHaveCount(1, { timeout: 60_000 });
  expect(calls.at(-1)!.searchParams.get('kind')).toBe('group');
  expect(calls.at(-1)!.searchParams.get('name')).toBe('clickstream-agg');
  // « Montrer » takes them away.
  await page.getByTestId('filter-drawer-open').click();
  await page.getByTestId('group-history-show-done').click();
  await expect(marks).toHaveCount(0);
});

for (const [label, url, curveKind, kind, name] of OTHERS) {
  test(`${label}: the curves ask the chronicle of their object, and draw its change`, async ({ page }) => {
    const calls = chronicleCalls(page);
    await page.route('**/chronicle?*', async (route) => {
      const r = await route.fetch();
      const a = await r.json();
      const to = Number(new URL(route.request().url()).searchParams.get('to'));
      a.items = [{ source: 'event', type: kind === 'broker' ? 'broker_lost' : 'topic_config_changed', ts: to - 600_000, ts_lo: 0, count: 1, ref: 7001, object: { kind, name }, details: { key: 'retention.ms', old: '1', new: '2' } }];
      await route.fulfill({ response: r, json: a });
    });
    await page.goto(`${url}&marks=self`);
    await openCompare(page);
    await expect(page.getByTestId('foot-marks-self')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId(`curve-${curveKind}`).getByTestId('curve-mark').first()).toBeVisible({ timeout: 60_000 });
    expect(forMarks(calls).at(-1)!.searchParams.get('kind')).toBe(kind);
    expect(forMarks(calls).at(-1)!.searchParams.get('name')).toBe(name);
    await pickAtFoot(page, 'foot-marks-none');
    if (kind === 'broker') {
      // The choice is kept from a pane of the broker to the other.
      await page.getByTestId('broker-tab-activity').click();
      await page.getByTestId('broker-tab-health').click();
      await expect(page).toHaveURL(/marks=none/);
      await page.locator('a[href*="view=curves"]').first().click();
      await expect(page.getByTestId(`curve-${curveKind}`)).toBeVisible();
      await expect(page).toHaveURL(/marks=none/);
    }
    await expect(page.getByTestId('curve-mark')).toHaveCount(0);
  });
}
