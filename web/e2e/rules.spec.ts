import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { problems } from './physique-helpers';
import { rulesFor, ruleMetric, relativeOf, type RuleLine } from '../src/lib/ruleLines';
import type { ClusterRule } from '../src/lib/api';

// The cluster `thresholds` is `agents` without the replay, with two thresholds of the operators
// (alerts.rules of serve.sh): cpu-hot, broker.process_cpu > 40 % (the threads of broker 4 are
// saturated, and so is its CPU), and fs-90, host.fs_used_ratio > 90 % (a file system of kafka-b is
// nearly full). Neither has a duration: they hold at the first reading of the agents.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const issue = (page: import('@playwright/test').Page, name: string) => page.locator(`[data-testid="issue-rule_crossed"][data-issue="rule_crossed:${name}"]`);

/** The problem of a rule in the list of the problems of the map, the lesser ones unfolded when it is among them. */
async function listed(page: import('@playwright/test').Page, name: string) {
  await problems(page);
  const one = issue(page, name);
  await expect(one).toBeAttached({ timeout: 90_000 });
  if (!(await one.isVisible())) await page.getByTestId('issues-lesser').click();
  return one;
}

test('a threshold of the file is a problem of the cluster, with its rule and its readings', async ({ page }) => {
  test.setTimeout(120_000);
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/thresholds/issues');
        if (!r.ok()) return 0;
        const items = ((await r.json()).items ?? []) as { kind: string; subject: string }[];
        // The three thresholds that Koncierge brings (D2b) are rules too, and sound on this cluster: only the rules of serve.sh are counted.
        return items.filter((i) => i.kind === 'rule_crossed' && !['produce_failures', 'fetch_failures', 'file_descriptors'].includes(i.subject)).length;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBe(2);
  const answer = await (await page.request.get('/api/v1/clusters/thresholds/issues')).json();
  const cpu = answer.items.find((i: { id: string }) => i.id === 'rule_crossed:cpu-hot');
  expect(cpu).toMatchObject({ subject: 'cpu-hot', severity: 'severe', total: 1, rule: { metric: 'broker.process_cpu', op: '>', value: 0.4, unit: 'ratio', for: 0 } });
  expect(cpu.items[0].name).toBe('4');
  expect(cpu.items[0].reading).toBeGreaterThan(0.4);
  const fs = answer.items.find((i: { id: string }) => i.id === 'rule_crossed:fs-90');
  expect(fs).toMatchObject({ severity: 'warn', total: 1 });
  expect(fs.items[0].name).toBe('kafka-b:/data/broker-5');
  // A cluster that no rule names has none of it.
  const other = await (await page.request.get('/api/v1/clusters/banc/issues')).json();
  expect(other.items.some((i: { kind: string }) => i.kind === 'rule_crossed')).toBe(false);
});

test('the home says the rule, then its objects with their reading, and each leads to its screen', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/c/thresholds');
  const cpu = await listed(page, 'cpu-hot');
  await expect(cpu).toBeVisible();
  await expect(cpu).toContainText('« cpu-hot »');
  await cpu.click();
  await expect(page.getByTestId('issue-rule')).toContainText('cpu-hot · broker.process_cpu > 40 %');
  const reading = page.getByTestId('issue-reading');
  await expect(reading).toHaveText(/^5\d(,\d)? %$/);
  await page.getByTestId('issues-panel').getByRole('link', { name: 'Broker 4' }).click();
  await expect(page).toHaveURL(/\/c\/thresholds\/b\/4/);

  // The objects of a rule on file systems are "<host>:<mount point>", and lead to the machine.
  await page.goto('/c/thresholds');
  await (await listed(page, 'fs-90')).click();
  await expect(page.getByTestId('issue-reading')).toHaveText(/^9\d(,\d)? %$/);
  await page.getByTestId('issues-panel').getByRole('link', { name: 'kafka-b:/data/broker-5' }).click();
  await expect(page).toHaveURL(/\/c\/thresholds\/m\/kafka-b/);
});

test('the rule is an alert at once, its own duration being the only wait', async ({ page }) => {
  test.setTimeout(120_000);
  const followed = async () => {
    const list = await (await page.request.get('/api/v1/alerts?cluster=thresholds')).json();
    return (list.items as { id: string; episode?: { id: number } }[]).find((a) => a.id === 'rule_crossed:cpu-hot')?.episode?.id ?? 0;
  };
  await expect.poll(followed, { timeout: 90_000, intervals: [1000] }).toBeGreaterThan(0);
  await page.goto(`/c/thresholds/alerts?a=${await followed()}`);
  // The line of the drawing, alone or in the packet of its kind, and the alert itself in the column.
  await expect(page.locator('[data-testid="alert"][data-ids~="rule_crossed:cpu-hot"]')).toBeVisible();
  const head = page.locator('[data-testid="alert-head"][data-id="rule_crossed:cpu-hot"]');
  await expect(head).toHaveAttribute('data-state', 'notified');
  await expect(page.getByTestId('alert-title')).toContainText('Seuil franchi · cpu-hot');
});

// The thresholds on the curves. Besides the two above, `thresholds` follows six that never come to
// hold (a duration of a day or more), so that they are only drawn: threads-b4 (severe) on the idle time
// of the threads of broker 4 only, queue-b1 on the queue of broker 1 only, late-click (severe) on the
// delay of the groups that begin with click, backlog-bill on the lag of billing, rate-orders and
// size-orders (info) on the rate and the size of the topic orders.

const rule = (r: Partial<ClusterRule> & { metric: string }): ClusterRule => ({ name: 'r', op: '>', value: 1, unit: 'ratio', for: 0, severity: 'warn', ...r });

test('a rule is drawn on the curves of the metric and of the objects it is about, and on no other', () => {
  const rules = [
    rule({ name: 'cpu', metric: 'broker.process_cpu', value: 0.4 }),
    rule({ name: 'b4', metric: 'broker.process_cpu', value: 0.9, brokers: [4] }),
    rule({ name: 'fs', metric: 'host.fs_used_ratio', value: 0.9, match: '^kafka-b:/data' }),
    rule({ name: 'host-b2', metric: 'host.cpu_busy', value: 0.8, brokers: [2, 3] }),
    rule({ name: 'net', metric: 'host.net_receive_bytes', value: 1e6 }),
    rule({ name: 'late', metric: 'group.lag_seconds', value: 60, match: '(?i)^CLICK' }),
    rule({ name: 'broken', metric: 'group.lag_seconds', value: 61, match: '(' }),
    rule({ name: 'size', metric: 'topic.bytes', value: 5, match: 'orders$' }),
    rule({ name: 'neg', metric: 'topic.bytes', value: -1 }),
  ];
  const names = (s: Parameters<typeof rulesFor>[1]) => rulesFor(rules, s).map((l) => l.name);
  // A broker: the metric of its series, and its id against the brokers of the rule.
  expect(names({ kind: 'broker_metric', metric: 'process_cpu', object: '1', brokers: [1] })).toEqual(['cpu']);
  expect(names({ kind: 'broker_metric', metric: 'process_cpu', object: '4', brokers: [4] })).toEqual(['cpu', 'b4']);
  expect(names({ kind: 'broker_metric', metric: 'bytes_in', object: '4', brokers: [4] })).toEqual([]);
  // A host: its name or "<host>:<item>", and the brokers it runs; unknown brokers cannot be in a list.
  expect(names({ kind: 'host_metric', metric: 'fs_used_ratio', object: 'kafka-b:/data/broker-5' })).toEqual(['fs']);
  expect(names({ kind: 'host_metric', metric: 'fs_used_ratio', object: 'kafka-a:/data/broker-1' })).toEqual([]);
  expect(names({ kind: 'host_metric', metric: 'cpu_busy', object: 'kafka-a', brokers: [3] })).toEqual(['host-b2']);
  expect(names({ kind: 'host_metric', metric: 'cpu_busy', object: 'kafka-a', brokers: [1] })).toEqual([]);
  expect(names({ kind: 'host_metric', metric: 'cpu_busy', object: 'kafka-a' })).toEqual([]);
  // The network is the sum of the interfaces for a rule, and the curves are those of each one.
  expect(ruleMetric('host_metric', 'net_receive_bytes')).toBeNull();
  expect(names({ kind: 'host_metric', metric: 'net_receive_bytes', object: 'kafka-a:eth0' })).toEqual([]);
  // A group or a topic: the match finds the name; a match that JavaScript cannot read finds nothing.
  expect(names({ kind: 'group_behind', object: 'clickstream-agg' })).toEqual(['late']);
  expect(names({ kind: 'group_behind', object: 'billing' })).toEqual([]);
  expect(names({ kind: 'group_total', object: 'clickstream-agg' })).toEqual([]);
  expect(names({ kind: 'topic_bytes', object: 'orders' })).toEqual(['size']);
  expect(names({ kind: 'topic_end', object: 'orders' })).toEqual([]);
  // A curve that no metric of the rules is about.
  expect(ruleMetric('broker_leaders')).toBeNull();
  expect(names({ kind: 'broker_replicas', object: '1' })).toEqual([]);
});

type Page = import('@playwright/test').Page;
type Curve = import('@playwright/test').Locator;

/** The colour the page gives a token, as a computed style writes it. */
const colour = (page: Page, token: string) =>
  page.evaluate((v) => {
    const probe = document.createElement('i');
    probe.style.color = `var(${v})`;
    document.body.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  }, token);

/** The stroke of the line of a rule. */
const stroke = (curve: Curve, name: string) => curve.getByTestId(`curve-rule-${name}`).evaluate((e) => getComputedStyle(e).stroke);

/** The curve with at least one point (the cluster has no past: its curves fill as it is read), waited for `wait` ms. */
async function curveWith(page: Page, id: string, wait = 150_000): Promise<Curve> {
  const curve = page.getByTestId(id);
  await curve.scrollIntoViewIfNeeded({ timeout: 90_000 });
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: wait, intervals: [1000] }).toBeGreaterThan(0);
  return curve;
}

/** The names of the rules drawn on a curve. */
const drawnRules = (curve: Curve) => curve.locator('[data-testid^="curve-rule-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.slice('curve-rule-'.length)));

/** The rules drawn on a curve become the expected ones (they come from a call of their own, after the page loads). */
async function rulesOn(page: Page, id: string, names: string[]) {
  const curve = await curveWith(page, id);
  await expect.poll(() => drawnRules(curve), { timeout: 15_000 }).toEqual(names);
}

/** Opens a page of the cluster thresholds, once the rules of the cluster have been given: a curve without any line is then one without a rule. */
async function open(page: Page, path: string) {
  const loaded = page.waitForResponse((r) => r.url().endsWith('/api/v1/clusters/thresholds/rules'));
  await page.goto(path);
  await loaded;
}

/** The line of a rule is at its value on the scale of the curve: its height on the drawing is that of the scale. */
async function expectAt(curve: Curve, name: string, value: number) {
  const line = curve.getByTestId(`curve-rule-${name}`);
  const [svg, box] = [await curve.locator('svg[role="img"]').boundingBox(), await line.boundingBox()];
  const top = Number(await curve.locator('.plot').getAttribute('data-top'));
  expect(svg && box).toBeTruthy();
  expect(Number(await line.getAttribute('data-value'))).toBeCloseTo(value, 6);
  expect(top).toBeGreaterThanOrEqual(value);
  const seen = (box!.y + box!.height / 2 - svg!.y) / svg!.height;
  // The drawing is 170 units high, with two units of margin at its foot and its top.
  const want = (170 - (value / top) * 166 - 2) / 170;
  expect(Math.abs(seen - want)).toBeLessThan(0.02);
  return seen;
}

test('the rules of a broker are drawn on its own curves, at their value and in the colour of their severity', async ({ page }) => {
  test.setTimeout(240_000);
  // Broker 4 has the saturated threads: the CPU rule (all brokers) and the one of its threads (it only).
  await open(page, '/c/thresholds/b/4?tab=health&win=1h&view=curves');
  const cpu = await curveWith(page, 'curve-broker_metric-process_cpu');
  await expect.poll(() => drawnRules(cpu), { timeout: 15_000 }).toEqual(['cpu-hot']);
  const hot = await expectAt(cpu, 'cpu-hot', 0.4);
  expect(hot).toBeGreaterThan(0.3); // 40 % on a scale of 100 %: a bit under the middle, not at the foot
  expect(hot).toBeLessThan(0.7);
  await expect(cpu.getByTestId('curve-rule-cpu-hot')).toHaveAttribute('data-severity', 'severe');
  expect(await stroke(cpu, 'cpu-hot')).toBe(await colour(page, '--bad'));
  await expect(cpu.getByTestId('curve-rules')).toContainText('cpu-hot > 40 %');

  const idle = await curveWith(page, 'curve-broker_metric-request_handler_idle');
  await expect.poll(() => drawnRules(idle), { timeout: 15_000 }).toEqual(['threads-b4']);
  await expectAt(idle, 'threads-b4', 0.05);
  await expect(idle.getByTestId('curve-rules')).toContainText('threads-b4 < 5 % · pendant 1 j');

  // Neither on the curve of another metric, nor on the one of a rule that names another broker.
  const bytesIn = await curveWith(page, 'curve-broker_metric-bytes_in');
  await expect.poll(() => drawnRules(bytesIn), { timeout: 15_000 }).toEqual([]);
  await expect(bytesIn.getByTestId('curve-rules')).toHaveCount(0);
  await rulesOn(page, 'curve-broker_metric-request_queue_size', []);

  // Broker 1 is the one of queue-b1, and has the CPU rule but not the one of the threads of broker 4. A queue has no
  // ceiling: the scale reaches the rule, whatever the readings are.
  await open(page, '/c/thresholds/b/1?tab=health&win=1h&view=curves');
  const queue = await curveWith(page, 'curve-broker_metric-request_queue_size');
  await expect.poll(() => drawnRules(queue), { timeout: 15_000 }).toEqual(['queue-b1']);
  await expectAt(queue, 'queue-b1', 40);
  await expect(queue.getByTestId('curve-rule-queue-b1')).toHaveAttribute('data-severity', 'warn');
  expect(await stroke(queue, 'queue-b1')).toBe(await colour(page, '--warn'));
  await rulesOn(page, 'curve-broker_metric-request_handler_idle', []);
  await rulesOn(page, 'curve-broker_metric-process_cpu', ['cpu-hot']);
  // The disk ratio is in the block of the rate (Débit), the default one.
  await page.goto('/c/thresholds/b/1?tab=health&win=1h&view=curves');
  await rulesOn(page, 'curve-broker_disk_ratio', []);

  // A cluster whose file has no rule draws no line.
  await page.goto('/c/agents/b/4?tab=health&win=1h&view=curves');
  await curveWith(page, 'curve-broker_metric-process_cpu');
  await expect(page.locator('[data-testid^="curve-rule-"]')).toHaveCount(0);
  await expect(page.getByTestId('curve-rules')).toHaveCount(0);
});

test('the route of the rules gives those of the cluster', async ({ page }) => {
  const answer = await (await page.request.get('/api/v1/clusters/thresholds/rules')).json();
  expect(answer.items.map((r: { name: string }) => r.name)).toEqual(['cpu-hot', 'fs-90', 'threads-b4', 'queue-b1', 'late-click', 'backlog-bill', 'rate-orders', 'size-orders']);
  expect(answer.items[2]).toMatchObject({ metric: 'broker.request_handler_idle', op: '<', value: 0.05, unit: 'ratio', for: 86_400_000, severity: 'severe', brokers: [4] });
  expect(answer.items[4]).toMatchObject({ metric: 'group.lag_seconds', match: '^click', unit: 'seconds' });
  const none = await (await page.request.get('/api/v1/clusters/agents/rules')).json();
  expect(none.items).toEqual([]);
});

test('the rules of a machine and of a topic are drawn where their match finds them', async ({ page }) => {
  test.setTimeout(480_000);
  // The file system of kafka-b: fs-90, 90 % on a ratio, warn.
  await open(page, '/c/thresholds/m/kafka-b?win=1h&pane=health&view=curves');
  const fs = await curveWith(page, 'curve-host_metric-fs_used_ratio@/data/broker-5');
  await expect.poll(() => drawnRules(fs), { timeout: 15_000 }).toEqual(['fs-90']);
  expect(await expectAt(fs, 'fs-90', 0.9)).toBeLessThan(0.2);
  expect(await stroke(fs, 'fs-90')).toBe(await colour(page, '--warn'));
  await rulesOn(page, 'curve-host_metric-cpu_busy', []);

  // The rate and the size of the topic orders (the size, info, in the plain colour); clickstream has none.
  await open(page, '/c/thresholds/t/orders?tab=curves&win=1h');
  // The rate of a topic is counted by slices of five minutes of the clock: on a server started just after one began (this test
  // alone, or its file), the first point is drawn when the slice ends, up to five minutes later.
  const rate = await curveWith(page, 'curve-topic_end', 330_000);
  await expect.poll(() => drawnRules(rate), { timeout: 15_000 }).toEqual(['rate-orders']);
  await expectAt(rate, 'rate-orders', 5000);
  await expect(rate.getByTestId('curve-rules')).toContainText('pendant 1 h 30');
  const size = await curveWith(page, 'curve-topic_bytes');
  await expect.poll(() => drawnRules(size), { timeout: 15_000 }).toEqual(['size-orders']);
  await expectAt(size, 'size-orders', 2e9);
  await expect(size.getByTestId('curve-rule-size-orders')).toHaveAttribute('data-severity', 'info');
  await open(page, '/c/thresholds/t/clickstream?tab=curves&win=1h');
  await rulesOn(page, 'curve-topic_end', []);
  await rulesOn(page, 'curve-topic_bytes', []);
});

test('the rules of a group are said on its settings where their match finds them', async ({ page }) => {
  // The delay of the groups whose name begins with click, not of billing; the lag of billing, not of clickstream-agg. A delay is no
  // count of messages: it is read on its rule, calm or not; the lag is also a line on the curve of the unread messages, at its height.
  const own = page.getByTestId('group-rule');
  const lines = page.getByTestId('group-settings-threshold');
  await open(page, '/c/thresholds/g/clickstream-agg?view=access');
  await expect(own).toHaveCount(1, { timeout: 30_000 });
  await expect(own).toHaveAttribute('data-name', 'late-click');
  await expect(own).toContainText('10 min');
  await expect(lines).toHaveCount(0);
  await open(page, '/c/thresholds/g/billing?view=access');
  await expect(own).toHaveCount(1, { timeout: 30_000 });
  await expect(own).toHaveAttribute('data-name', 'backlog-bill');
  await expect(own).toContainText(/100\s000/);
  // billing reads all it is sent: 100 000 does not hold in the scale of its curve, which it does not stretch. The rule is read once more
  // with a threshold the scale holds, only that field set: the line is then on billing, and still not on clickstream-agg.
  await expect(lines).toHaveCount(0);
  await page.route('**/clusters/thresholds/rules', async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    for (const rule of j.items) if (rule.name === 'backlog-bill') rule.value = 500;
    await route.fulfill({ response: r, json: j });
  });
  await open(page, '/c/thresholds/g/billing?view=access');
  await expect(lines).toHaveCount(1, { timeout: 15_000 });
  await expect(lines).toHaveAttribute('data-name', 'backlog-bill');
  await expect(lines).toHaveText(/seuil 500/);
  // At its height: as far above the floor as its value is, on the scale of the first graduation.
  const off = await lines.evaluate((g) => {
    const svg = g.closest('svg')!;
    const y = (e: Element) => (e as SVGPathElement).getBBox().y;
    const floor = y(svg.querySelector('path.floor')!), grid = svg.querySelector('path.grid')!;
    return y(g.querySelector('path')!) - (floor - ((floor - y(grid)) * Number(g.getAttribute('data-value'))) / Number(grid.getAttribute('data-v')));
  });
  expect(Math.abs(off)).toBeLessThan(1);
  await open(page, '/c/thresholds/g/clickstream-agg?view=access');
  await expect(own).toHaveAttribute('data-name', 'late-click', { timeout: 30_000 });
  await expect(page.getByTestId('group-alerts').locator('path.floor')).toHaveCount(1);
  await expect(lines).toHaveCount(0);
});

// The relative rules. The cluster `kafka4-replay` replays 72 hours of the preset kafka4 (internal/sim/relative.go) with two rules of
// serve.sh: chute-production, a fall of more than 50 % of a topic of prod against the day before (a reference under
// 10 msg/s is ignored, the rule holds for a minute), and pic-trafic, a rise of more than 100 % of a topic of web against
// an hour earlier. prod.stocks falls to a fifth from 66 h on for half a day: it is crossing when the replay ends.
// prod.referentiel was made again at 44 h, so that its series has a hole a day later; prod.audit is always under the floor.

const line = (r: Partial<RuleLine>): RuleLine => ({ name: 'chute', metric: 'topic.produced', unit: 'messages/s', op: '<', value: -50, for: 0, severity: 'severe', vs: '1d', floor: 10, ...r });

/** A series of slices of 5 minutes: `at(i)` for i from 0, the slice i being at `start + 300 i`. */
const series = (start: number, n: number, at: (i: number) => number | null) =>
  Array.from({ length: n }, (_, i) => ({ t: start + 300 * i, v: at(i) })).filter((p): p is { t: number; v: number } => p.v !== null);

test('a relative rule is drawn on its curve with a reference, a limit, a crossing, a hole and a floor', () => {
  const rules = [rule({ name: 'abs-neg', metric: 'topic.produced', value: -1 }), rule({ name: 'chute', metric: 'topic.produced', value: -50, vs: '1d', floor: 10 })];
  // A fall of 50 % is -50, a threshold under zero that an absolute rule never has: only the relative rule is on the curve.
  expect(rulesFor(rules, { kind: 'topic_end', object: 'prod.a' }).map((l) => [l.name, l.vs, l.floor])).toEqual([['chute', '1d', 10]]);

  const day = 86400;
  const base = 1_800_000_000;
  const r = line({});
  // The reference is 100 msg/s; the value falls to 30 from the slice 6 to the slice 9 (included), and is under the limit (50).
  const ref = series(base - day, 13, () => 100);
  const points = series(base, 13, (i) => (i >= 6 && i <= 9 ? 30 : 100));
  const d = relativeOf(r, points, ref);
  expect(d.slice).toBe(300);
  expect(d.reference).toHaveLength(1);
  expect(d.reference[0][0]).toEqual({ t: base, v: 100 }); // the reference is on the dates of the window
  expect(d.limit[0].every((p) => p.v === 50)).toBe(true);
  expect(d.crossing).toEqual([[base + 300 * 5, base + 300 * 9]]); // from the slice that begins it to its last point
  expect(d.absent).toEqual([]);
  expect(d.ignored).toEqual([]);
  expect(d.now).toEqual({ reference: 100, ignored: false });

  // A hole in the reference (slices 3 to 8): no limit on it, the rule says nothing, though the value is low there.
  const holed = relativeOf(r, points, series(base - day, 13, (i) => (i >= 3 && i <= 8 ? null : 100)));
  expect(holed.absent).toEqual([[base + 300 * 3, base + 300 * 8]]);
  expect(holed.reference).toHaveLength(2);
  expect(holed.limit).toHaveLength(2);
  expect(holed.crossing).toEqual([[base + 300 * 8, base + 300 * 9]]); // only the slice 9, where the reference is back

  // A window that goes past the history: the reference lacks at the start, which is no hole.
  const early = relativeOf(r, points, series(base - day + 300 * 4, 9, () => 100));
  expect(early.absent).toEqual([]);
  expect(early.crossing).toEqual([[base + 300 * 5, base + 300 * 9]]);

  // A reference under the floor: no limit, nothing crossed, the stretch is ignored, and the curve says so now.
  const low = relativeOf(r, series(base, 13, () => 2), series(base - day, 13, () => 5));
  expect(low.limit).toEqual([]);
  expect(low.crossing).toEqual([]);
  expect(low.ignored).toEqual([[base, base + 300 * 12]]);
  expect(low.now).toEqual({ reference: 5, ignored: true });
  // Without a floor the same reference is read: 2 against 5 is a fall of 60 %.
  expect(relativeOf(line({ floor: undefined }), series(base, 13, () => 2), series(base - day, 13, () => 5)).crossing).toHaveLength(1);

  // The last slice is not over: a point whose slice ends after `until` is not read, as the rule reads the last slice that is over.
  const partial = relativeOf(r, points, ref, base + 300 * 9);
  expect(partial.crossing).toEqual([[base + 300 * 5, base + 300 * 8]]);

  // A rise of more than 100 % against an hour earlier: the limit is twice the reference, the reference is an hour back.
  const rise = relativeOf(line({ op: '>', value: 100, vs: '1h', floor: undefined }), series(base, 4, (i) => (i === 3 ? 250 : 100)), series(base - 3600, 4, () => 100));
  expect(rise.limit[0].every((p) => p.v === 200)).toBe(true);
  expect(rise.reference[0][0].t).toBe(base);
  expect(rise.crossing).toEqual([[base + 300 * 2, base + 300 * 3]]);
});

test('the route of the rules gives the reference and the floor of a relative rule', async ({ page }) => {
  const answer = await (await page.request.get('/api/v1/clusters/kafka4-replay/rules')).json();
  // The two relative rules come first, in the order of the file; rules-section.spec.ts has the others.
  expect(answer.items.map((r: { name: string }) => r.name).slice(0, 2)).toEqual(['chute-production', 'pic-trafic']);
  expect(answer.items[0]).toMatchObject({ metric: 'topic.produced', op: '<', value: -50, unit: 'messages/s', for: 60_000, severity: 'severe', vs: '1d', floor: 10, match: '^prod\\.' });
  expect(answer.items[1]).toMatchObject({ op: '>', value: 100, vs: '1h', match: '^web\\.' });
  expect(answer.items[1].floor).toBeUndefined();
  // The rules of the cluster `thresholds` have none of it.
  const abs = await (await page.request.get('/api/v1/clusters/thresholds/rules')).json();
  expect(abs.items.every((r: { vs?: string }) => r.vs === undefined)).toBe(true);
});

test('the home says, for a fall against the day before, the reading, the reference and the change', async ({ page }) => {
  test.setTimeout(300_000);
  await page.goto('/c/kafka4-replay');
  // The replay ends 72 hours in, in the long fall of prod.stocks; the rule holds a minute of the clock of the cluster.
  await expect
    .poll(async () => ((await (await page.request.get('/api/v1/clusters/kafka4-replay/issues')).json()).items as { id: string }[]).some((i) => i.id === 'rule_crossed:chute-production'), { timeout: 240_000, intervals: [2000] })
    .toBe(true);
  const card = await listed(page, 'chute-production');
  await expect(card).toContainText('« chute-production »');
  await card.click();
  // The title and the help are those of every threshold.
  await expect(card).toHaveAttribute('aria-description', /Une règle de seuil \(créée dans Alertes › Règles\)/);
  await expect(page.getByTestId('issue-rule')).toHaveText('chute-production · topic.produced a chuté de plus de 50 % par rapport à hier · pendant 1 min');
  // The replay reads the series at a pace that the machine sets (a slice of 5 minutes is the rise of the total between
  // the last two readings of its own and of the previous slice): other topics may fall by chance, prod.stocks is the one that does.
  const reading = page.locator('li', { has: page.getByRole('link', { name: 'prod.stocks' }) }).getByTestId('issue-reading');
  // The reading says what it is, the mean of the last slice of 5 minutes, which is not the speed that the topic shows.
  await expect(reading).toHaveText(/^[\d\s,]+ msg\/s sur 5 min contre [\d\s,]+ msg\/s hier à la même heure \(−\d+ %\)$/);
  await expect(reading.locator('strong')).toHaveText(/ msg\/s$/);
  // The link of a topic opens its curves, where the rule is drawn with its reference and its limit, not its placement.
  await expect(page.getByTestId('issues-panel').getByRole('link', { name: 'prod.stocks' })).toHaveAttribute('href', /\/t\/prod\.stocks\?tab=activity&view=curves/);
  await page.getByTestId('issues-panel').getByRole('link', { name: 'prod.stocks' }).click();
  await expect(page).toHaveURL(/\/c\/kafka4-replay\/t\/prod\.stocks\?tab=activity&view=curves/);
});

/**
 * The replay reads its history at dates of its own, up to 5 min 38 s apart: by the minute at which the server started, a slice of
 * 5 minutes may hold no reading, and the page rightly says so. Where the hole is not the subject, such a slice takes the value of the one before it.
 * On a machine under load a slice is also read late: what it lacks, the next one has, and a topic of 8 msg/s passes 10 for a slice, then
 * falls by half. With `even`, each point is the mean of five, which gives the topic its rate back.
 */
async function withoutHolesOfOneSlice(page: Page, even = false) {
  await page.route(/\/api\/v1\/clusters\/kafka4-replay\/curve\?/, async (route) => {
    const answer = await route.fetch();
    const body = await answer.json();
    const points = (body.points ?? []) as { t: number; v: number }[];
    const slice = Math.min(...points.slice(1).map((p, i) => p.t - points[i].t));
    const full = points.flatMap((p, i) => (i && p.t - points[i - 1].t === 2 * slice ? [{ ...points[i - 1], t: p.t - slice }, p] : [p]));
    const mean = (near: { v: number }[]) => near.reduce((sum, q) => sum + q.v, 0) / near.length;
    body.points = even ? full.map((p, i) => ({ ...p, v: mean(full.slice(Math.max(0, i - 2), i + 3)) })) : full;
    await route.fulfill({ response: answer, json: body });
  });
}

/** Opens the curves of a topic of kafka4-replay over 24 hours, once the rules of the cluster have been given. */
async function openReplay(page: Page, topic: string): Promise<Curve> {
  const loaded = page.waitForResponse((r) => r.url().endsWith('/api/v1/clusters/kafka4-replay/rules'));
  await page.goto(`/c/kafka4-replay/t/${topic}?tab=curves&win=24h`);
  await loaded;
  return curveWith(page, 'curve-topic_end');
}

test('a fall is drawn with its reference and its limit, and the stretch where the value is under it', async ({ page }) => {
  test.setTimeout(400_000);
  await withoutHolesOfOneSlice(page);
  const curve = await openReplay(page, 'prod.stocks');
  const block = curve.getByTestId('curve-rel-chute-production');
  await expect(block).toBeVisible({ timeout: 30_000 });
  // The reference, then the limit (dashed, in the colour of the severity), and the zone where the value is under it.
  await expect(curve.getByTestId('curve-ref-chute-production').first()).toBeVisible({ timeout: 60_000 });
  await expect(curve.getByTestId('curve-lim-chute-production').first()).toBeVisible();
  expect(await curve.getByTestId('curve-lim-chute-production').first().evaluate((e) => getComputedStyle(e).stroke)).toBe(await colour(page, '--bad'));
  await expect.poll(() => curve.getByTestId('curve-cross-chute-production').count(), { timeout: 30_000 }).toBeGreaterThan(0);
  // The reference of one day before is whole once the replay of the 72 hours is.
  await expect(block).toHaveAttribute('data-state', 'ok', { timeout: 60_000 });
  // The zone says from when the value has been under the limit, beside it, as the mock-up does; the time at which the rule rings is
  // the server's (the one of its card, `state_now.since`), added to the zone in progress only when the rules that the page loaded say it
  // rings, with « avant » when the server says it began before. The browser computes none.
  const crossat = curve.getByTestId('curve-crossat-chute-production');
  await expect(crossat).toHaveText(/^franchi dès \d\d:\d\d( · sonne depuis (avant )?\d\d:\d\d)?$/);
  await expect(crossat).not.toContainText('sonne dès');
  // The limit is the reference times 0,5: on the scale of the drawing (170 high, 2 at the foot), half its height. The limit stops as soon as
  // the reference is under its floor, so its last point is not the reference's: each point of the limit is held to the reference at the same x.
  const drawn = await curve.evaluate((root) => {
    const ds = (id: string) => [...root.querySelectorAll(`[data-testid="${id}"]`)].map((e) => e.getAttribute('d') ?? '');
    return { ref: ds('curve-ref-chute-production'), lim: ds('curve-lim-chute-production') };
  });
  const points = (ds: string[]) => ds.flatMap((d) => d.trim().split(/[ML]/).filter(Boolean).map((p) => p.trim().split(' ').map(Number)));
  const refAt = new Map(points(drawn.ref).map(([x, y]) => [x.toFixed(1), 168 - y]));
  const lims = points(drawn.lim);
  expect(lims.length).toBeGreaterThan(0);
  for (const [x, y] of lims) {
    const r = refAt.get(x.toFixed(1));
    expect(r, `no reference at x=${x}`).toBeDefined();
    expect(Math.abs(168 - y - r! / 2)).toBeLessThan(0.3);
  }
  expect(Math.max(...refAt.values())).toBeGreaterThan(10);
  // The legend, the rule and its condition in words.
  await expect(block).toContainText('valeur');
  await expect(block).toContainText('référence : hier, décalée de 24 h');
  await expect(block).toContainText('limite : référence × 0,5');
  await expect(block).toContainText('franchissement');
  await expect(block.getByTestId('curve-rel-condition-chute-production')).toHaveText('topic.produced a chuté de plus de 50 % par rapport à hier · pendant 1 min');
  // The rule is not drawn as a line at a value, and the topic of another family has no such rule.
  await expect(curve.getByTestId('curve-rules')).toHaveCount(0);
  await expect(curve.locator('[data-testid^="curve-rule-"]')).toHaveCount(0);
});

test('a rise against an hour earlier has its own reference and a limit at twice it', async ({ page }) => {
  test.setTimeout(400_000);
  const curve = await openReplay(page, 'web.pages');
  const block = curve.getByTestId('curve-rel-pic-trafic');
  await expect(block).toBeVisible({ timeout: 30_000 });
  await expect(block).toContainText('référence : une heure plus tôt, décalée de 1 h');
  await expect(block).toContainText('limite : référence × 2');
  await expect(block.getByTestId('curve-rel-condition-pic-trafic')).toHaveText('topic.produced a augmenté de plus de 100 % par rapport à une heure plus tôt · pendant 5 min');
  await expect(curve.getByTestId('curve-lim-pic-trafic').first()).toBeVisible({ timeout: 60_000 });
  // Not a rule of prod: the fall of the day is not on this curve.
  await expect(curve.getByTestId('curve-rel-chute-production')).toHaveCount(0);
});

test('a hole in the reference leaves no limit and grays the stretch, and says when', async ({ page }) => {
  test.setTimeout(400_000);
  // prod.referentiel was away from 44 h to 44 h 30 (the hole of its series): a day later, the limit is missing.
  const curve = await openReplay(page, 'prod.referentiel');
  const block = curve.getByTestId('curve-rel-chute-production');
  await expect(block).toHaveAttribute('data-state', 'absent', { timeout: 60_000 });
  // The hole is a range of half an hour; a machine under load may lose a reading of its own in the replay, which adds a range.
  await expect(block.getByTestId('curve-rel-absent-chute-production')).toHaveText(/^référence absente (à \d\d:\d\d, )*de \d\d:\d\d à \d\d:\d\d(, (de \d\d:\d\d )?à \d\d:\d\d)*$/);
  await expect(block).toContainText('la règle se tait sur ce créneau');
  expect(await curve.getByTestId('curve-absent-chute-production').count()).toBeGreaterThanOrEqual(1);
  // The limit is in two pieces, one on each side of the hole.
  expect(await curve.getByTestId('curve-lim-chute-production').count()).toBeGreaterThanOrEqual(2);
});

test('a reference under the floor says that the rule ignores it, and draws the floor', async ({ page }) => {
  test.setTimeout(400_000);
  await withoutHolesOfOneSlice(page, true);
  // prod.audit never goes over 8 msg/s: its drop at 52 h is under the floor of 10, and ignored.
  const curve = await openReplay(page, 'prod.audit');
  const block = curve.getByTestId('curve-rel-chute-production');
  await expect(block).toHaveAttribute('data-state', 'ignored', { timeout: 60_000 });
  await expect(block.getByTestId('curve-rel-ignored-chute-production')).toHaveText(/^ignorée \(référence [\d,]+ msg\/s\)$/);
  await expect(block).toContainText('sous le plancher de 10 msg/s');
  await expect(curve.getByTestId('curve-floor-chute-production')).toHaveAttribute('data-value', '10');
  await expect(curve.getByTestId('curve-ignored-chute-production').first()).toBeVisible();
  // The drop of the topic is no crossing.
  await expect(curve.getByTestId('curve-cross-chute-production')).toHaveCount(0);
});
