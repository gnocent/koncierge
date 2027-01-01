import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, after, appearsIn, login, scenario } from './helpers';
import { listLevel } from './frame-helpers';
import { msgSide, topicAct, topicTab } from './donnees-helpers';

// The page of a topic (v4, criterion 3): the open partition is always in
// the path, Historique chooses it in a grid and draws its chronology, Courbes
// compares the partitions, each in its own colour, Consommateurs lists the
// groups that read it, and « Aligner les groupes » aligns them on one of them
// (written on `atelier`).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const crumbs = (page: Page) => page.locator('nav.crumbs');
// A1: a topic with no parent has no way up to draw, so « no partition in the path » is read on the line of the object, which holds the path.
const line = (page: Page) => page.locator('[data-testid="screen"] .entete');
const partitionOf = (page: Page) => new URL(page.url()).searchParams.get('partition');
const stamp = Date.now().toString(36);

/** The committed offsets of a group on a topic, by partition. */
async function commits(page: Page, group: string, topic: string): Promise<Record<number, number>> {
  const r = await page.request.get(`/api/v1/clusters/atelier/groups/${group}`);
  if (!r.ok()) return {};
  const positions: { topic: string; partition: number; commit?: number }[] = (await r.json()).positions ?? [];
  return Object.fromEntries(positions.filter((p) => p.topic === topic && p.commit !== undefined).map((p) => [p.partition, p.commit as number]));
}

test('every tab names in the path the partition it shows, and none is shown without', async ({ page }) => {
  // Without a partition, nothing is chosen for the reader.
  await page.goto('/c/demo/t/orders?tab=history');
  const lines = page.getByTestId('topic-past-part');
  const chosen = page.locator('[data-testid="topic-past-part"][aria-pressed="true"]');
  await expect(lines.first()).toBeVisible();
  await expect(chosen).toHaveCount(0);
  await expect(page.locator('[data-testid^="chrono-broker-"]')).toHaveCount(0);
  await expect(line(page)).not.toContainText('partition');

  await topicTab(page, 'messages');
  // « Toutes » is the one taken, and « Les derniers » reads it.
  await page.getByTestId('messages-say-partitions').click();
  await expect(page.getByTestId('messages-parts-all')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('messages-status')).toHaveCount(0);
  expect(partitionOf(page)).toBeNull();
  await expect(line(page)).not.toContainText('partition');

  await topicTab(page, 'curves');
  await expect(page.getByTestId('partition-heat')).toBeVisible();
  await expect(page.getByTestId('curve-end')).toHaveCount(0);
  await expect(line(page)).not.toContainText('partition');

  // Chosen once, the partition follows from tab to tab.
  await topicTab(page, 'messages');
  await page.getByTestId('messages-say-partitions').click();
  await page.getByTestId('messages-parts-none').click();
  await page.getByTestId('messages-part-3').click();
  await expect(page).toHaveURL(/partition=3/);
  await expect(page.getByTestId('messages-part-3')).toHaveAttribute('aria-pressed', 'true');
  // Choosing a partition reads nothing: « Lire » does.
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('messages-status')).toHaveCount(0);
  await expect(crumbs(page)).toContainText('partition 3');

  // In the History the partition is the line chosen and what the column says.
  await topicTab(page, 'history');
  await expect(page).toHaveURL(/(?=.*tab=activity)(?=.*parts=1)(?=.*lu=partition(%3A|:)3)/);
  await expect(chosen).toHaveAttribute('aria-label', 'partition 3');
  await expect(page.getByTestId('topic-past-detail')).toContainText('partition 3');

  await topicTab(page, 'curves');
  await expect(page).toHaveURL(/(?=.*tab=activity)(?=.*view=curves)(?=.*partition=3)/);
  await expect(page.getByTestId('curve-end')).toContainText('partition 3');
  await expect(page.getByTestId('partition-heat')).toHaveCount(0);
  await expect(crumbs(page)).toContainText('partition 3');

  // A tab that shows no partition leaves it out of the path.
  for (const tab of ['placement', 'partitions', 'config', 'consumers']) {
    await topicTab(page, tab);
    await expect.poll(() => partitionOf(page)).toBeNull();
    await expect(line(page)).not.toContainText('partition');
  }

  // Up from a partition, the same tab for the whole topic.
  await page.goto('/c/demo/t/orders?tab=activity&view=curves&partition=2');
  await crumbs(page).getByRole('link', { name: /Zoom arrière\s: topic orders/ }).click();
  await expect(page).toHaveURL(/\/t\/orders\?tab=activity&view=curves$/);
  await expect(page.getByTestId('partition-heat')).toBeVisible();
});

test('history without a partition has a line each, the changed ones marked; a click says it, and its chronology is drawn', async ({ page }) => {
  const s = await scenario(page);
  // A partition led by the lost machine: its leader moved.
  const moved = await (await page.request.get(`/api/v1/clusters/demo/events?from=${s.lost - 1}&to=${s.lost}&types=leader_changed&limit=1`)).json();
  const [topic, partition] = moved.items[0].subject.split('/');

  await page.goto(`/c/demo/t/${topic}?tab=history&at=${after(s)}&win=1h`);
  const cell = page.locator(`[data-testid="topic-past-part"][aria-label="partition ${partition}"]`);
  await expect(cell).toHaveAttribute('data-marked', 'true');
  await expect(page.getByTestId('topic-past-show-leaders')).toContainText(/[1-9]/);

  await cell.click();
  await expect(page).toHaveURL(new RegExp(`tab=activity.*lu=partition(%3A|:)${partition}`));
  const detail = page.getByTestId('topic-past-detail');
  await expect(detail).toContainText(`partition ${partition}`);
  await expect(detail).toContainText(/broker \d+ → \d+|aucun leader/);
  await page.getByTestId('topic-past-chrono').click();
  // One row per broker that held a replica, a leader marked, the changes above.
  const rows = page.locator('[data-testid^="chrono-broker-"]');
  await expect(rows.first()).toBeVisible();
  expect(await rows.count()).toBeGreaterThanOrEqual(3);
  await expect(page.locator('[data-testid^="chrono-broker-"] [data-role="leader"]').first()).toBeAttached();
  const changes = page.getByTestId('chrono-event');
  expect(await changes.count()).toBeGreaterThan(0);
  await expect(changes.and(page.locator('[data-state="warn"]')).first()).toBeAttached();
  await changes.and(page.locator('[data-state="warn"]')).first().hover();
  await expect(page.locator('#tip-bubble')).toContainText(/Leader|ISR/);
  // The list of the states stays, under the drawing.
  await expect(page.getByTestId('chrono-list')).toBeVisible();

  // Another partition: back to the lines, nothing chosen.
  await page.getByTestId('chrono-other').click();
  await expect(page).not.toHaveURL(/lu=partition/);
  await expect(page.getByTestId('topic-past-part').first()).toBeVisible();
  await expect(page.locator('[data-testid="topic-past-part"][aria-pressed="true"]')).toHaveCount(0);
});

test('curves without a partition draw them all in a heatmap, say how many, and a click on a row opens one', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
  const heat = page.getByTestId('partition-heat');
  await expect(heat).toBeVisible();
  await expect(heat).toHaveAttribute('data-rows', '12', { timeout: 15_000 });
  await expect(heat.getByTestId('heat-row')).toHaveCount(12);
  await expect(page.getByTestId('partition-heat-said')).toContainText('Les 12 partitions');
  await expect(page.getByTestId('curve-topic_end')).toBeVisible();

  // The name of a row leads to its partition.
  await heat.getByRole('link', { name: 'Partition 4' }).click();
  await expect(page).toHaveURL(/tab=activity.*view=curves.*partition=4/);
  await expect(crumbs(page)).toContainText('partition 4');
  const one = page.getByTestId('curve-end');
  await expect(one).toContainText('Débit produit de la partition 4');
  await expect.poll(async () => Number(await one.getAttribute('data-points')), { timeout: 15_000 }).toBeGreaterThan(1);

  // Back returns to the heatmap; the button of the partition goes back to all of them.
  await page.goBack();
  await expect(heat).toBeVisible();
  await heat.getByRole('link', { name: 'Partition 7' }).click();
  await expect(page).toHaveURL(/partition=7/);
  await page.getByTestId('curves-all').click();
  await expect.poll(() => partitionOf(page)).toBeNull();
});

test('the path writes the kind before each name: group, topic, partition', async ({ page }) => {
  // The crossing of a group and a topic is the page of the group with the topic chosen: the group is the title, the column names the topic.
  await page.goto('/c/banc/g/billing/t/orders');
  await expect(page).toHaveURL(/\/c\/banc\/g\/billing\?.*lu=topic(%3A|:)orders/);
  await expect(page.locator('[data-testid="screen"] h1')).toContainText('billing');
  await expect(page.getByRole('complementary', { name: 'Colonne de droite' })).toContainText('orders');

  await page.goto('/c/banc/t/orders?tab=messages&partition=2');
  await expect(crumbs(page).locator('.type')).toHaveText(['partition']);
  // The topic is named by the title of the page: the link up says « Zoom arrière » alone, its name stays in the accessible name (checked below).
  await expect(crumbs(page)).toContainText('partition 2');
  await expect(crumbs(page).getByRole('link', { name: /Zoom arrière\s: topic orders/ })).toBeVisible();
  await expect(crumbs(page).locator('a.up')).toHaveText('Zoom arrière');
  await page.screenshot({ path: 'test-results/passe2/chemin-partition.png', clip: { x: 0, y: 0, width: 1500, height: 300 } });
});

test('the groups of a topic align on one of them: keep it alone, align the others, or transfer its reading', async ({ page }) => {
  test.setTimeout(120_000);
  let sent: Record<string, unknown> = {};
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) sent = r.postDataJSON();
  });
  const panel = page.getByTestId('action-panel');
  const preview = page.getByTestId('action-preview-button');

  // An active group among the others: Kafka would refuse, the preview says so.
  // How far apart the groups read depends on the age of the server: the gap the
  // panel reads is set here, under a minute then over it. The rest is true.
  let gap = 1_000;
  await page.route('**/clusters/atelier/topics/*/groups*', async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), spread_ms: gap, undated_readers: 0 } });
  });
  await page.goto('/c/atelier/t/orders');
  await topicAct(page, 'topic-align-action');
  await expect(page.getByTestId('align-ref-billing')).toHaveAttribute('data-active', 'true');
  await page.getByTestId('align-ref-analytics').click();
  await expect(page.getByTestId('align-ref-analytics')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('align-mode-keep').click();
  await preview.click();
  await expect(page.getByTestId('action-blocker-group_active')).toContainText('billing');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  // Under a minute apart: aligning is off, and the block says why.
  await expect(page.getByTestId('align-mode-align')).toBeDisabled();
  await expect(page.getByTestId('align-mode-align')).toHaveAttribute('aria-label', /moins d’une minute d’écart/);
  await page.getByTestId('action-cancel').click();
  // Further apart it is offered, and refused for the same group.
  gap = 120_000;
  await topicAct(page, 'topic-align-action');
  await page.getByTestId('align-ref-analytics').click();
  await page.getByTestId('align-mode-align').click();
  await preview.click();
  await expect(page.getByTestId('action-blocker-group_active')).toContainText('billing');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('action-cancel').click();

  // A topic of its own, 4 messages on each of its 3 partitions, and three stopped
  // groups: at the end, one message in, at the start.
  const topic = `aligne-${stamp}`;
  const [ref, late, start] = [`tete-${stamp}`, `retard-${stamp}`, `debut-${stamp}`];
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  for (const partition of [0, 1, 2]) for (let i = 0; i < 4; i++) await act(page, { kind: 'message.produce', topic, partition, value: `m${i}` });
  await act(page, { kind: 'offsets.reset', group: ref, to: 'latest', topics: [topic] });
  await act(page, { kind: 'offsets.reset', group: late, to: '1', topics: [topic] });
  await act(page, { kind: 'offsets.reset', group: start, to: 'earliest', topics: [topic] });
  const lagOf = async () => Object.fromEntries((await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/groups`)).json()).items.map((g: { group: string; lag?: number }) => [g.group, g.lag]));
  await expect.poll(lagOf, { timeout: 30_000 }).toEqual({ [ref]: 0, [late]: 9, [start]: 12 });
  const want = await commits(page, ref, topic);
  expect(want).toEqual({ 0: 4, 1: 4, 2: 4 });

  // The messages were just written: the gap stays widened, aligning would be off.

  await page.goto(`/c/atelier/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-align-action');
  // Every group with how far behind it is; the least behind is the reference at first.
  await expect(page.getByTestId(`align-ref-${ref}`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId(`align-ref-${late}`)).toContainText('9 messages de retard');
  await expect(page.getByTestId(`align-ref-${start}`)).toContainText('12 messages de retard');
  await expect(page.getByTestId(`align-ref-${start}`)).toContainText('arrêté');
  await expect(page.getByTestId('align-mode-keep')).toContainText(`Ne garder que ${ref}`);

  /** The preview, change by change, is the plan of the API. */
  async function samePlan() {
    const plan = await (await actionCall(page, 'plan', sent)).json();
    expect(plan.blockers).toEqual([]);
    for (const c of plan.changes as { group: string; topic: string; partition: number; old: number; new: number }[]) {
      const block = page.getByTestId(`move-block-${c.group}-${c.topic}`);
      if (c.old !== -1) await expect(block.getByTestId(`move-old-${c.partition}`)).toHaveAttribute('data-offset', String(c.old));
      if (c.new !== -1) await expect(block.getByTestId(`move-new-${c.partition}`)).toHaveAttribute('data-offset', String(c.new));
      else await expect(block.getByTestId(`move-new-${c.partition}`)).toHaveCount(0);
    }
    await expect(page.locator('[data-testid^="move-block-"]')).toHaveCount(new Set(plan.changes.map((c: { group: string }) => c.group)).size);
    return plan;
  }

  // a. Keep only the reference: the others erased, the topic typed again.
  await page.getByTestId('align-mode-keep').click();
  await expect(page.getByTestId('action-help')).toContainText(`${ref}, le topic, ses messages et les autres topics de ces consumer groups ne changent pas`);
  await preview.click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  expect(sent).toEqual({ kind: 'offsets.delete', groups: [late, start], topics: [topic] });
  const erase = await samePlan();
  expect(erase.changes).toHaveLength(6);
  await expect(page.getByTestId('action-retype')).toContainText(topic);

  // c. Transfer to a new group, typed: the copy of the reference, partition by partition.
  await page.getByTestId('align-mode-transfer').click();
  await page.getByTestId('align-target-filter').fill(`copie-${stamp}`);
  await page.getByTestId('align-target-new').click();
  await expect(page.getByTestId('align-erase')).not.toBeChecked();
  await preview.click();
  await expect(page.getByTestId('plan-transfer-said')).toContainText(`copie-${stamp} reprendra la lecture de ${topic} là où ${ref} en est.`);
  expect(sent).toEqual({ kind: 'offsets.transfer', group: `copie-${stamp}`, source: ref, topic });
  const transfer = await (await actionCall(page, 'plan', sent)).json();
  expect(transfer.blockers).toEqual([]);
  const rows = await page.getByTestId('plan-transfer-row').evaluateAll((els) => els.map((e) => [e.getAttribute('data-partition'), e.getAttribute('data-source'), e.getAttribute('data-after')]));
  expect(rows).toEqual(transfer.after.partitions.map((r: { partition: number; source: number; after: number }) => [String(r.partition), String(r.source), String(r.after)]));

  // b. Align the others on the reference, run: their positions are those of the reference.
  await page.getByTestId('align-mode-align').click();
  await expect(page.getByTestId('action-help')).toContainText(`là où ${ref} en est`);
  await preview.click();
  await expect(page.getByTestId('action-preview')).toBeVisible();
  expect(sent).toEqual({ kind: 'offsets.align', groups: [late, start], source: ref, topics: [topic] });
  const aligned = await samePlan();
  expect(aligned.changes).toHaveLength(6);
  await panel.screenshot({ path: 'test-results/passe2/aligner-les-groupes.png' });
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toContainText(topic);
  await expect.poll(() => commits(page, late, topic)).toEqual(want);
  await expect.poll(() => commits(page, start, topic)).toEqual(want);
  expect(await commits(page, ref, topic)).toEqual(want);

  // a, run: the reference alone keeps its positions.
  await expect.poll(lagOf, { timeout: 30_000 }).toEqual({ [ref]: 0, [late]: 0, [start]: 0 });
  await topicAct(page, 'topic-align-action');
  await page.getByTestId(`align-ref-${ref}`).click();
  await page.getByTestId('align-mode-keep').click();
  await preview.click();
  await page.getByTestId('action-typed').fill(topic);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toContainText(topic);
  await expect.poll(() => commits(page, late, topic)).toEqual({});
  expect(await commits(page, start, topic)).toEqual({});
  expect(await commits(page, ref, topic)).toEqual(want);
});

test('the consumers of a topic, what is wrong first, each leading to the crossing', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=consumers&form=table');
  const rows = page.getByTestId('consumers').locator('tbody tr');
  await expect(rows).toHaveCount(2);
  // analytics stopped comes before billing up to date.
  await expect(rows.nth(0)).toHaveAttribute('data-testid', 'consumer-analytics');
  await expect(rows.nth(0).locator('td').nth(1).locator('span').first()).toHaveClass(/\bbad\b/);
  await expect(rows.nth(0)).toContainText(/arrêté/i);
  await expect(rows.nth(1)).toHaveAttribute('data-testid', 'consumer-billing');
  await expect(rows.nth(1).locator('td').nth(1).locator('span').first()).toHaveClass(/\bok\b/);
  // The unit of the rate is in the bubble of its cell.
  await rows.nth(1).locator('td').nth(3).hover();
  await expect(page.locator('#tip-bubble')).toContainText('msg/s lus');
  await expect(rows.nth(1).locator('td').nth(2)).toHaveText('2');
  await expect(page.getByTestId('consumers-count')).toHaveText('2 consumer groups');

  // The crossing is the page of the group, its lag, the topic chosen.
  await page.getByTestId('consumer-link-billing').click();
  await expect(page).toHaveURL(/\/c\/banc\/g\/billing\?(?=.*view=topics)(?=.*lu=topic(%3A|:)orders)/);
  await expect(listLevel(page, 'Consumer groups')).toBeVisible();
  await expect(page.locator('[data-testid="screen"] h1')).toContainText('billing');
  await expect(page.getByRole('complementary', { name: 'Colonne de droite' }).getByRole('heading', { name: 'orders' })).toBeVisible();
  await expect(page.locator('[data-testid="group-lag-line"][data-topic="orders"]')).toHaveCount(6);
  // At 1280 px the table of the partitions stays in its card (v28, lot 7): it scrolls in its wrapper, and the page does not overflow.
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.getByRole('group', { name: 'Vues' }).getByRole('button', { name: 'Tableau' }).click();
  await expect(page.getByTestId('group-lag-table')).toBeVisible();
  const [panel, table] = await Promise.all([page.getByTestId('group-lag-card').boundingBox(), page.locator('[data-testid="group-lag-card"] .scroll').first().boundingBox()]);
  expect((table?.x ?? 0) + (table?.width ?? 0)).toBeLessThanOrEqual((panel?.x ?? 0) + (panel?.width ?? 0));
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
});

test('many consumers are filtered by name', async ({ page }) => {
  const items = Array.from({ length: 30 }, (_, i) => ({ group: `team-${i % 3 === 0 ? 'pay' : 'web'}-${String(i).padStart(2, '0')}`, state: 'Stable', health: 'ok', members: 1, rate: 1, lag: 0, delay: 0 }));
  await page.route('**/topics/orders/groups*', (r) => r.fulfill({ json: { at: Date.now(), live: true, items } }));
  await page.goto('/c/banc/t/orders?tab=consumers&view=table');
  const rows = page.getByTestId('consumers').locator('tbody tr');
  await expect(rows).toHaveCount(30);
  await page.getByTestId('consumers-filter').fill('PAY');
  await expect(rows).toHaveCount(10);
  await expect(page.getByTestId('consumers-count')).toHaveText('10 sur 30');
  await page.getByTestId('consumers-filter').fill('nobody');
  await expect(rows).toHaveCount(0);
  await expect(page.getByTestId('consumers-nothing')).toContainText('Aucun consumer group');
});

test('a topic of 1,200 partitions opens its history and its heatmap in under 2 s', async ({ page }) => {
  test.setTimeout(180_000);
  const topic = `wide-${Date.now()}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1200, replication: 3 });
  // An hour: within the fine retention, every sample counts, a new topic has rates at once.
  await page.goto(`/c/atelier/t/${topic}?win=1h&tab=placement`);
  await expect(page.locator('[data-testid^="partition-row-"]').first()).toBeVisible();

  // From a click on the tab to the lines by partition. The times are taken in the page, polled on every
  // frame (see readyIn), and the expects only say what the page shows.
  let t0 = Date.now();
  await topicTab(page, 'history');
  const history = await appearsIn(page, '[data-testid="topic-past-part"]', t0, { visible: false });
  await expect(page.getByTestId('topic-past-part').first()).toBeAttached();
  // A partition among the 1,200 is chosen on the grid of the Partitions tab.
  await topicTab(page, 'placement');
  await page.getByTestId('partition-row-1150').click();
  await expect(page).toHaveURL(/lu=partition(%3A|:)1150/);

  // The tab keeps the partition: from there to all of them in the heatmap.
  await topicTab(page, 'curves');
  await expect(page.getByTestId('curve-end')).toBeVisible();
  t0 = Date.now();
  await page.getByTestId('curves-all').click();
  const curves = await appearsIn(page, '[data-testid="partition-heat-said"], [data-testid="partition-heat-none"]', t0);
  await expect(page.locator('[data-testid="partition-heat-said"], [data-testid="partition-heat-none"]').first()).toBeVisible();
  console.log(`1,200 partitions: history ${history} ms, heatmap ${curves} ms`);
  expect(history).toBeLessThan(2000);
  expect(curves).toBeLessThan(2000);

  // Once measured, the 48 busiest drawn and the 1,152 others in one row.
  await expect
    .poll(
      async () => {
        await page.reload();
        await expect(page.locator('[data-testid="partition-heat-said"], [data-testid="partition-heat-none"]').first()).toBeVisible();
        return page.getByTestId('partition-heat-said').count();
      },
      { timeout: 90_000, intervals: [5_000] },
    )
    .toBe(1);
  await expect(page.getByTestId('partition-heat')).toHaveAttribute('data-others', '1152');
  await expect(page.getByTestId('partition-heat')).toHaveAttribute('data-rows', '48');
  await expect(page.getByTestId('partition-heat-said')).toContainText(/48 partitions tracées sur 1\s?200/);
  // Measured, the heatmap still opens at once.
  await topicTab(page, 'placement');
  t0 = Date.now();
  await topicTab(page, 'curves');
  const measured = await appearsIn(page, '[data-testid="partition-heat"][data-others="1152"]', t0);
  await expect(page.locator('[data-testid="partition-heat"][data-others="1152"]')).toBeVisible();
  console.log(`1,200 partitions measured: heatmap ${measured} ms`);
  expect(measured).toBeLessThan(2000);
});

// v16, piste C : « Producteurs » et « Dernière écriture » de la table des partitions, après « Taille ».
test('the detail of a partition says its producers and its last write, and not at a past date', async ({ page }) => {
  test.setTimeout(90_000);
  type P = { id: number; producers?: number; last_write?: number };
  const parts = async (): Promise<P[]> => (await (await page.request.get('/api/v1/clusters/streams/topics/orders.v2.events')).json()).partitions ?? [];
  // `streams` replays 15 minutes in 30 s: `orders.v2.events` is written, its producers are spread over its partitions by the simulator.
  await expect.poll(async () => (await parts()).some((p) => (p.producers ?? 0) >= 1), { timeout: 60_000, intervals: [1000] }).toBe(true);
  const busy = (await parts()).find((p) => (p.producers ?? 0) >= 1) as P;

  await page.goto(`/c/streams/t/orders.v2.events?tab=partitions&lu=partition:${busy.id}`);
  await expect(page.getByTestId(`partition-producers-${busy.id}`)).toHaveText(new RegExp(`^\\s*${busy.producers}\\b`));
  await expect(page.getByTestId(`partition-lastwrite-${busy.id}`)).toHaveText(/^(il y a|plus de) /);
  // No transaction is open in the simulator.
  await expect(page.locator('[data-testid^="partition-txn-"]')).toHaveCount(0);
  // Kafka knows only the idempotent and transactional producers: the screen says so.
  await expect(page.getByTestId(`partition-detail-${busy.id}`)).toContainText('Producteurs (15 min)');
  const producers = page.getByTestId(`partition-producers-${busy.id}`);
  await expect(producers).toHaveAttribute('aria-description', /Producteurs actifs dans les 15 dernières minutes \(idempotents/);
  await expect(producers).toHaveAttribute('aria-description', /un producteur non idempotent n’est pas compté/);

  // A past date has neither.
  const past = Date.now() - 600_000;
  await page.goto(`/c/streams/t/orders.v2.events?tab=partitions&at=${past}&lu=partition:${busy.id}`);
  await expect(page.getByTestId(`partition-detail-${busy.id}`)).toBeVisible();
  await expect(page.getByTestId(`partition-producers-${busy.id}`)).toHaveCount(0);
  await expect(page.getByTestId(`partition-lastwrite-${busy.id}`)).toHaveCount(0);
});

test('the button « Produire » of the topic follows the writing of messages, not the actions alone', async ({ page }) => {
  // `partial` is open to actions and not to the writing of messages (the default): the preview would answer 403.
  await page.goto('/c/partial/t/orders?tab=messages');
  const button = page.getByTestId('produce-action');
  await expect(button).toBeVisible();
  await expect(button).toBeDisabled();
  await expect(button).toHaveAttribute('aria-description', /actions\.produce/);
  await page.goto('/c/partial/t/orders?tab=messages&mode=produce');
  await expect(page.getByTestId('messages-produce-closed')).toContainText('actions.produce');
  // Where it is open, the button works and the form of a batch is in the pane.
  await page.goto('/c/atelier/t/orders?tab=messages');
  await msgSide(page, 'produce');
  await expect(page).toHaveURL(/\/t\/orders\?.*mode=produce/);
  await expect(page.getByTestId('messages-produce-closed')).toHaveCount(0);
  await expect(page.getByTestId('messages-produce')).toBeVisible();
});

// v34 L1a rest: the header of an object that is not found (a partition of a missing topic, a crossing of a missing group) is the header of an object: the name once, the way up in two words.
test('a missing topic or group keeps the header of an object: the name once, « Zoom arrière » alone', async ({ page }) => {
  for (const [url, id] of [['/c/demo/t/nope?tab=messages&partition=2', 'topic-unknown'], ['/c/demo/g/nope/t/orders', 'group-unknown']] as const) {
    await page.goto(url);
    await expect(page.getByTestId(id)).toBeVisible();
    // The crossing of a missing group is the page of the group: it is the object itself, and the screens of the domain lead back to the list.
    if (id === 'topic-unknown') await expect(crumbs(page).locator('a.up')).toHaveText('Zoom arrière');
    else await expect(page.getByTestId('org-tab-groups')).toHaveText('Consumer groups');
    await expect(page.getByTestId('object-tabs')).toHaveCount(0);
    const words = (await line(page).innerText()).match(/nope/g) ?? [];
    expect(words).toHaveLength(1);
  }
});

// v34 L1a rest: a topic whose Describe is lost shows its error banner without the tabs of an object it cannot open.
test('a topic that is undescribable has no tabs above its banner', async ({ page }) => {
  await page.goto('/c/topics32/t/compta.restreint');
  await expect(page.getByTestId('topic-undescribable')).toBeVisible();
  await expect(page.getByTestId('object-tabs')).toHaveCount(0);
});

// v34 L1a rest: an action of danger that is open keeps the red of danger.
test('an open danger action keeps its danger colour', async ({ page }) => {
  await page.goto('/c/atelier/t/orders');
  const del = await topicAct(page, 'topic-delete-action');
  await expect(del).toBeVisible();
  const accent = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--accent').trim());
  await expect(del).toHaveAttribute('aria-pressed', 'true');
  const color = await del.evaluate((el) => getComputedStyle(el).color);
  const probe = await page.evaluate((c) => { const e = document.createElement('i'); e.style.color = c; document.body.append(e); const r = getComputedStyle(e).color; e.remove(); return r; }, accent);
  expect(color).not.toBe(probe);
});
