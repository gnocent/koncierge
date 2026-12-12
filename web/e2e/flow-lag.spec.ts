import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';
import { zoomOn } from './flow-panel';

// The lag of the group nodes of the flow (v25, « Retard dans les flux »): a curve without axes on the period of the band (v28) and the
// lag now beside it, in messages, volume or time, chosen by blocks written in the address. `kafka4-replay` has 72 hours of
// readings (its groups lag, one of them for good), `banc` only the readings since its start, and `kafka4` has 14 group nodes
// at the level of the topics, one of them with a name of 87 characters.
const lagOf = (page: Page, id: string) => page.getByTestId(`flow-lag-${id}`);
const valueOf = (page: Page, id: string) => page.getByTestId(`flow-lag-value-${id}`);
const unit = (page: Page, u: string) => page.getByTestId(`flow-lag-unit-${u}`);
const flat = (s: string | null) => (s ?? '').replace(/[\s ]/g, '');
const AGG = 'g:clickstream-agg';
// A lag drawn as a curve: on the node when it is at least 64 px high, in its card (at the hover) when it is not. The curve of the card is
// the first of the card, the lag's own.
const lagCurve = async (page: Page, id: string) => {
  const own = page.getByTestId(`flow-lag-curve-${id}`);
  if ((await own.count()) > 0) return own;
  await page.getByTestId(`flow-node-${id}`).locator('.name').first().hover();
  const spark = page.getByTestId('flow-node-tip').getByTestId('flow-node-tip-spark').first();
  await expect(spark).toBeVisible();
  return spark;
};
const curveNodes = (page: Page) => page.locator('[data-testid^="flow-lag-"][data-kind="curve"]');

// kafka4-replay replays its 72 hours in the first seconds of the server: the curves are whole when its series has them all.
async function replayed(page: Page) {
  await expect
    .poll(
      async () => {
        const to = Date.now();
        const f = await (await page.request.get(`/api/v1/clusters/kafka4-replay/flow?level=topics&series=1&cols=72&from=${to - 6 * 3600_000}&to=${to}`)).json();
        return (f.lag_series?.[AGG]?.cells ?? []).filter((v: number | null) => v !== null).length;
      },
      { timeout: 200_000, intervals: [1000] },
    )
    .toBeGreaterThanOrEqual(70);
}

test.beforeEach(async ({ page }) => {
  // Run first, the file waits for the replay of the 72 hours of kafka4-replay.
  test.setTimeout(260_000);
  await login(page);
});

test('a group node draws the curve of its lag of the last 6 hours and the lag now beside it', async ({ page }) => {
  await replayed(page);
  await page.goto('/c/kafka4-replay/flow?topic=clickstream');
  await expect(lagOf(page, AGG)).toHaveAttribute('data-kind', 'curve');
  const curve = page.getByTestId(`flow-lag-curve-${AGG}`);
  // The 24 hours of the band in 96 columns of 15 minutes; no axis, a line and an area.
  expect(Number(await curve.getAttribute('data-points'))).toBeGreaterThanOrEqual(90);
  await expect(curve.locator('path.ln')).toHaveAttribute('d', /^M[\d.]+ [\d.]+L[\d.]+ [\d.]+/);
  await expect(curve.locator('path.ar')).toHaveAttribute('d', /Z$/);
  await expect(curve.locator('text, line.axis')).toHaveCount(0);
  // Messages first: the figure is the lag of the node, which each reading of the server moves a little (a reading is 15 s).
  await expect(unit(page, 'msg')).toHaveAttribute('aria-pressed', 'true');
  await expect
    .poll(
      async () => {
        const shown = Number(flat(await valueOf(page, AGG).textContent()));
        const f = await (await page.request.get('/api/v1/clusters/kafka4-replay/flow?topic=clickstream')).json();
        return shown > 0 && Math.abs(shown - f.groups[0].lag) / f.groups[0].lag < 0.01;
      },
      { timeout: 30_000 },
    )
    .toBe(true);
  // The curve is the micro-curve of the band: 14 px high.
  expect((await curve.boundingBox())!.height).toBeGreaterThanOrEqual(14);
  await page.screenshot({ path: 'test-results/flow-lag/curve-full.png' });
});

test('the blocks tell the lag in messages, volume or time; the choice is in the address and the curve stays', async ({ page }) => {
  await replayed(page);
  await page.goto('/c/kafka4-replay/flow?topic=clickstream');
  await expect(unit(page, 'msg')).toHaveAttribute('aria-pressed', 'true');
  const points = await page.getByTestId(`flow-lag-curve-${AGG}`).getAttribute('data-points');

  await unit(page, 'vol').click();
  await expect(page).toHaveURL(/lag=vol/);
  await expect(unit(page, 'vol')).toHaveAttribute('aria-pressed', 'true');
  // An estimate: ≈, and the bytes of the messages not read.
  await expect(valueOf(page, AGG)).toHaveText(/^≈\s[\d,.\s ]+\s(KiB|MiB|GiB|TiB)$/);
  await expect(page.getByTestId(`flow-lag-curve-${AGG}`)).toHaveAttribute('data-points', points!);

  await unit(page, 'time').click();
  await expect(page).toHaveURL(/lag=time/);
  // The lag over the reference read rate: a duration, said ≈.
  await expect(valueOf(page, AGG)).toHaveText(/^≈\s.*\d.*(s|min|h|j)/);
  await expect(page.getByTestId(`flow-lag-curve-${AGG}`)).toHaveAttribute('data-points', points!);

  // The address is the memory of the choice: a reload, and a zoom, keep it.
  await page.reload();
  await expect(unit(page, 'time')).toHaveAttribute('aria-pressed', 'true');
  await expect(valueOf(page, AGG)).toHaveAttribute('data-unit', 'time');
  await page.goto('/c/kafka4-replay/flow?lag=time');
  await zoomOn(page, page.getByTestId('flow-node-f:clickstream'));
  await expect(page).toHaveURL(/family=clickstream.*lag=time|lag=time.*family=clickstream/);

  await unit(page, 'msg').click();
  await expect(page).not.toHaveURL(/lag=/);
});

test('a volume is not invented: a pair without mean size is a floor, a lag with no age known has no duration', async ({ page }) => {
  // kafka4, by topics: 14 group nodes. paiements-relances-batch is a share group: no mark of the log gives its age.
  await page.goto('/c/kafka4/flow?level=topics&lag=time');
  const share = 'g:paiements-relances-batch';
  await expect(valueOf(page, share)).toHaveText('—');
  await valueOf(page, share).hover();
  await expect(page.locator('.tip-bubble:visible')).toContainText('rien n’est lu');
  // A group that reads nothing has no reference read rate to divide its lag by: no duration either.
  await expect(valueOf(page, 'g:analytics')).toHaveText('—');
});

test('with the curves in the group nodes, the nodes of the topics, the families and the groups still answer to the pointer', async ({ page }) => {
  await replayed(page);
  // Two shapes of the group nodes (three lines, then two when dense) over the same topic nodes: the pointer on the words of a
  // node, where a reader aims, reads the node and not the ribbon or the drawing under it.
  for (const url of ['/c/kafka4-replay/flow?topic=clickstream', '/c/kafka4-replay/flow?level=topics']) {
    await page.goto(url);
    await expect(curveNodes(page).first()).toBeAttached();
    const topic = page.locator('[data-testid^="flow-node-t:"]').first();
    // A node of the middle lets the ribbons through but for its bar and its words (.node.mid): the pointer is put on the line of the
    // facts. The centre of the box is not a place of the node: with a line more or
    // less in the label (the curve) it falls in the blank beside the name, over the ribbon, whose click is not the node's.
    await topic.locator('.facts').first().hover();
    await expect(page.locator('[data-testid="flow-link"].lit').first()).toBeAttached();
    const group = page.getByTestId(`flow-node-${AGG}`);
    await group.hover();
    await expect(page.locator('[data-testid="flow-link"].lit').first()).toBeAttached();
    // The curve (on the node, or in the card when the node is too low for it) and the value beside it have a tooltip of their own.
    // The card never takes the pointer: its curve says its figures to the readers of the screen (aria-label), the curve of the node has its bubble.
    const curve = await lagCurve(page, AGG);
    await expect(curve).toHaveAttribute('aria-label', /\d/);
    if ((await page.getByTestId(`flow-lag-curve-${AGG}`).count()) > 0) {
      await curve.hover();
      await expect(page.locator('.tip-bubble:visible')).toContainText(/\d/);
    }
    await valueOf(page, AGG).hover();
    await expect(page.locator('.tip-bubble:visible')).not.toBeEmpty();
    // A ribbon between two nodes says its figures, and a click on a node opens it.
    const ribbon = page.locator('[data-testid="flow-link"]').first();
    await ribbon.scrollIntoViewIfNeeded(); // the flow is taller than the window
    const box = (await ribbon.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await expect(page.getByTestId('flow-tip')).toBeVisible();
  }
  await page.goto('/c/kafka4-replay/flow');
  const family = page.locator('[data-testid^="flow-node-f:"]').first();
  await family.locator('.facts').first().hover(); // a middle node too: its words answer, the blank beside them is the ribbon's
  await expect(page.locator('[data-testid="flow-link"].lit').first()).toBeAttached();
  await page.goto('/c/kafka4-replay/flow?topic=clickstream');
  await zoomOn(page, page.getByTestId(`flow-node-${AGG}`));
  await expect(page).toHaveURL(/group=clickstream-agg/);
});

test('a short history draws a dotted line before its first measure; a node with no lag draws nothing', async ({ page }) => {
  // banc has been read since its start only: a few minutes of the lag of its groups, none before.
  await page.goto('/c/banc/flow?topic=clickstream');
  await expect(lagOf(page, AGG)).toHaveAttribute('data-kind', 'curve');
  const curve = await lagCurve(page, AGG);
  await expect(curve.locator('line.pre')).toBeAttached();
  expect(Number(await curve.getAttribute('data-points'))).toBeLessThan(40);
  // The lag now stays, in the unit asked.
  await expect(valueOf(page, AGG)).toHaveText(/\d/);
  await unit(page, 'vol').click();
  await expect(valueOf(page, AGG)).toHaveText(/^≈\s/);

  // billing is up to date: same height as the others, no line.
  await page.goto('/c/kafka4/flow?level=topics');
  await expect(valueOf(page, AGG)).toBeVisible();
  await expect(page.getByTestId('flow-node-g:billing')).toBeVisible();
  await expect(lagOf(page, 'g:billing')).toHaveCount(0);
});

test('with many group nodes the curve takes a line of its own and the facts fold away; nothing overlaps, the long name is cut', async ({ page }) => {
  await replayed(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/c/kafka4-replay/flow?level=topics');
  const groups = page.locator('[data-testid^="flow-node-g:"]');
  await expect.poll(() => groups.count()).toBeGreaterThanOrEqual(13);
  await expect.poll(() => curveNodes(page).count()).toBeGreaterThanOrEqual(10);
  // Dense: the nodes are too low to draw the curve, the card gives it at the hover; the facts folded away (kept for the readers of the
  // screen), the value beside the name.
  await expect(page.locator('[data-testid^="flow-lag-curve-"]')).toHaveCount(0);
  await expect(await lagCurve(page, AGG)).toBeVisible();
  const agg = page.getByTestId(`flow-node-${AGG}`);
  expect((await agg.locator('.facts').boundingBox())!.width).toBeLessThanOrEqual(1);
  await expect(agg.locator('.facts')).toContainText('msg/s');
  const name = (await agg.locator('.name').boundingBox())!;
  const value = (await valueOf(page, AGG).boundingBox())!;
  expect(Math.abs(value.y - name.y)).toBeLessThan(10);
  expect(value.x).toBeGreaterThanOrEqual(name.x + name.width - 1);

  // The labels of the nodes do not overlap.
  const boxes = await page.locator('[data-testid^="flow-node-g:"] .label').evaluateAll((els) =>
    els
      .map((e) => e.getBoundingClientRect())
      .sort((a, b) => a.top - b.top)
      .map((r) => [r.top, r.bottom]),
  );
  for (let i = 1; i < boxes.length; i++) expect(boxes[i][0]).toBeGreaterThanOrEqual(boxes[i - 1][1] - 1);

  // The name of 87 characters is whole in the card (the node cuts it only as a last resort, checked in flux-noeuds-v34), the value stays inside the label.
  const longId = 'g:logistics-parcel-tracking-enrichment-carrier-customs-status-projector-eu-west-prod-03';
  const long = page.getByTestId(`flow-node-${longId}`);
  const label = (await long.locator('.label').boundingBox())!;
  await long.locator('.name').first().hover();
  await expect(page.getByTestId('flow-node-tip-name')).toHaveText(longId.slice(2));
  const tail = (await valueOf(page, longId).boundingBox())!;
  expect(tail.x + tail.width).toBeLessThanOrEqual(label.x + label.width + 1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({ path: 'test-results/flow-lag/curve-dense.png' });

  // A few nodes: three lines, the facts in sight.
  await page.setViewportSize({ width: 1500, height: 950 });
  await page.goto('/c/kafka4-replay/flow?topic=clickstream');
  const few = page.getByTestId(`flow-node-${AGG}`);
  await expect(lagOf(page, AGG)).toBeVisible();
  expect((await few.locator('.facts').boundingBox())!.width).toBeGreaterThan(20);
});

test('the lag of a past date, the physical view and the families of groups draw their curve and offer the blocks', async ({ page }) => {
  await replayed(page);
  const s = await (await page.request.get('/api/v1/clusters/kafka4-replay/summary')).json();
  for (const url of [
    `/c/kafka4-replay/flow?topic=clickstream&at=${s.at - 3600_000}`,
    '/c/kafka4-replay/flow?topic=clickstream&view=physical',
    '/c/kafka4-replay/flow',
  ]) {
    await page.goto(url);
    await expect(page.getByTestId('flow')).toBeVisible();
    await expect(page.locator('[data-testid^="flow-node-g"], [data-testid^="flow-node-m:"]').first()).toBeVisible();
    await expect(curveNodes(page).first(), url).toBeAttached();
    // A curve is drawn (on the node or in its card), not only served: the series of the first node that has one.
    const id = ((await curveNodes(page).first().getAttribute('data-testid')) ?? '').replace(/^flow-lag-/, '');
    await expect(await lagCurve(page, id), url).toBeVisible();
    await expect(page.getByTestId('flow-lag-unit'), url).toBeVisible();
  }
});

test('the words of the lag come in both languages', async ({ page }) => {
  await page.goto('/c/banc/flow?topic=clickstream');
  await expect(page.getByTestId('flow-lag-unit')).toContainText('Retard en');
  await expect(unit(page, 'time')).toContainText('retard ÷ débit lu de référence');
  await prefs(page).lang('en');
  await expect(page.getByTestId('flow-lag-unit')).toContainText('Lag in');
  await expect(unit(page, 'time')).toContainText('Time');
  await expect(unit(page, 'time')).toContainText('lag ÷ reference read rate');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('flow-lag-unit')).toContainText('Retard en');
});

test('a flow served without its curves (the series cannot be read) says so in the bubble of each group node, and keeps the lag beside it', async ({ page }) => {
  // The answer of the server, as it gives it when the store of the series does not answer: no curve, the flag.
  await page.route('**/api/v1/clusters/banc/flow?*', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const k of ['produced_series', 'read_series', 'lag_series', 'series_from', 'series_step']) delete body[k];
    body.series_unavailable = true;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/banc/flow?topic=clickstream');
  await expect(lagOf(page, AGG)).toHaveAttribute('data-kind', 'off');
  // The explanations are in bubbles, not on the screen: the hatched line stays, without a word.
  await expect(lagOf(page, AGG)).not.toContainText('courbes indisponibles');
  await expect(page.getByTestId(`flow-lag-curve-${AGG}`)).toHaveCount(0);
  await expect(valueOf(page, AGG)).toHaveText(/\d/);
  // The corner of the node, not its centre: with the column on the right the node is narrower, and its centre is on the amount in bytes, which has its own bubble.
  await page.getByTestId(`flow-node-${AGG}`).hover({ position: { x: 4, y: 4 } });
  await expect(page.getByTestId('flow-node-tip')).toContainText('courbes indisponibles');
  await prefs(page).lang('en');
  await page.getByTestId(`flow-node-${AGG}`).hover({ position: { x: 4, y: 4 } });
  await expect(page.getByTestId('flow-node-tip')).toContainText('curves unavailable');
  await prefs(page).lang('fr');
});

test('a group that reads too many topics has the curve of its busiest, and says so', async ({ page }) => {
  // `wide`: the group audit reads 1,000 topics, its lag growing, past the 200 series that a curve adds up.
  await page.goto('/c/wide/flow?group=audit');
  await expect(page.getByTestId('flow-node-g:audit')).toBeVisible();
  await expect(lagOf(page, 'g:audit')).toHaveAttribute('data-kind', 'curve');
  await expect(page.getByTestId('flow-lag-curve-g:audit')).toBeVisible();
  const partial = page.getByTestId('flow-partial-lag-g:audit');
  await expect(partial).toContainText(/^200\/1[\s\u00a0\u202f]?000$/);
  await partial.hover();
  await expect(page.locator('.tip-bubble:visible')).toContainText('plus actifs');
  // Its read rate is that of the busiest too.
  await expect(page.getByTestId('flow-partial-read-g:audit')).toBeVisible();
  await prefs(page).lang('en');
  await partial.hover();
  await expect(page.locator('.tip-bubble:visible')).toContainText('busiest');
  await prefs(page).lang('fr');
});
