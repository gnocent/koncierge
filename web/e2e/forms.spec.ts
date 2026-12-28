import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { msgSide, topicAct } from './donnees-helpers';
import { crossingUrl, openRemoval } from './conso-helpers';
import { view } from './frame-helpers';

// Choosing without typing (v4, criterion 2): a finite set is picked in
// blocks, a value on notches, never in a dropdown nor a number field with
// arrows; the exact entry behind a slider is the one field allowed, and says so
// with data-exact. On `atelier`, the cluster open to actions.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';
const stamp = Date.now().toString(36);

const panel = (page: Page) => page.getByTestId('action-panel');

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The fields of the panel that the cadre refuses, once it has loaded what it shows. */
async function refused(page: Page, scope = panel(page)): Promise<string[]> {
  await expect(scope).toBeVisible();
  await expect(scope.locator('.loading')).toHaveCount(0);
  return scope
    .locator('select, input[type="number"]:not([data-exact])')
    .evaluateAll((els) => els.map((e) => e.outerHTML.slice(0, 120)));
}

/** Opens the exact entries too: they are fields, and the allowed ones. */
async function openExact(page: Page) {
  const opener = panel(page).locator('[data-testid$="-exact-open"]');
  while (await opener.count()) await opener.first().click();
  await expect(panel(page).locator('[data-exact]').first()).toBeVisible();
}

test('no action panel holds a dropdown or a number field with arrows', async ({ page }) => {
  test.setTimeout(120_000);
  // Each panel the screens of the simulator reach, and what opens more fields in it.
  const panels: { path: string; open: string; then?: string[]; exact?: boolean; removal?: boolean }[] = [
    { path: `${base}/t/orders`, open: 'topic-reassign-action', exact: true },
    { path: `${base}/t/orders`, open: 'topic-replication-action', exact: true },
    { path: `${base}/t/orders`, open: 'topic-leaders-action' },
    { path: `${base}/t/orders`, open: 'topic-partitions-action', exact: true },
    { path: `${base}/t/orders`, open: 'topic-delete-action' },
    { path: `${base}/t/orders`, open: 'topic-align-action', then: ['align-mode-keep', 'align-mode-transfer'] },
    { path: `${base}/t/orders?tab=config`, open: 'config-edit' },
    // Producing is no panel of an action: a sentence whose pieces each open their choices, read on the whole screen.
    { path: `${base}/t/orders?tab=messages`, open: 'produce-action', then: ['messages', 'topic', 'partition', 'format'].map((id) => `messages-say-${id}`) },
    { path: `${base}/org?tab=topics`, open: 'topic-create-action', exact: true },
    { path: `${base}/b/1`, open: 'broker-move-action', exact: true },
    { path: `${base}/b/1`, open: 'broker-drain-action', exact: true },
    { path: base, open: 'cluster-rebalance-action', exact: true },
    { path: base, open: 'cluster-leaders-action' },
    { path: `${base}/g/analytics`, open: 'group-action-reset', then: ['offsets-to-offset', 'offsets-to-date'] },
    { path: `${base}/g/analytics`, open: 'group-action-align' },
    { path: `${base}/g/analytics`, open: 'group-action-delete', removal: true },
    { path: `${base}/g/analytics`, open: 'group-action-clean', removal: true },
    // The former crossing is the group filtered on the topic: its two gestures are those of the group.
    { path: crossingUrl('atelier', 'analytics', 'orders'), open: 'group-action-transfer' },
    { path: crossingUrl('atelier', 'analytics', 'orders'), open: 'group-action-delete', removal: true },
  ];
  for (const p of panels) {
    await page.goto(p.path);
    if (/^topic-.*-action$/.test(p.open)) await topicAct(page, p.open);
    else if (p.open === 'produce-action') await msgSide(page, 'produce');
    else {
      if (p.removal) await openRemoval(page);
      await page.getByTestId(p.open).click();
    }
    const scope = p.open === 'produce-action' ? page.getByTestId('screen') : panel(page);
    if (p.open === 'produce-action') await expect(page.getByTestId('produce-steps')).toBeVisible();
    expect(await refused(page, scope), p.open).toEqual([]);
    if (p.exact) {
      await openExact(page);
      expect(await refused(page), `${p.open}, exact entries open`).toEqual([]);
    }
    for (const step of p.then ?? []) {
      await page.getByTestId(step).click();
      if (p.open === 'produce-action') await expect(page.getByTestId(step.replace('-say-', '-panel-'))).toBeVisible();
      expect(await refused(page, scope), `${p.open}, ${step}`).toEqual([]);
    }
  }

  // The restore of an entry of the journal.
  const group = `formes-${stamp}`;
  await act(page, { kind: 'offsets.align', group, source: 'analytics' });
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  const entry = page.locator(`[data-testid="journal-entry"][data-target="${group}"]`).first();
  await entry.locator('[data-testid^="journal-restore-"]').click();
  expect(await refused(page), 'restore').toEqual([]);
});

test('a throttle is a notch, the arrows move it, and past the guardrail the preview warns', async ({ page }) => {
  await page.goto(base);
  await page.getByTestId('cluster-rebalance-action').click();
  const rate = page.getByTestId('action-rate');
  // The notches of the guardrails by default, 10 to 500 MiB/s, at 50.
  for (const v of [10, 25, 50, 100, 200, 500]) await expect(page.getByTestId(`action-rate-mark-${v}`)).toBeVisible();
  await expect(rate).toHaveAttribute('role', 'slider');
  await expect(rate).toHaveAttribute('aria-valuenow', '50');
  await expect(page.getByTestId('action-rate-words')).toHaveText('50 Mio/s');
  await rate.focus();
  await page.keyboard.press('ArrowRight');
  await expect(rate).toHaveAttribute('aria-valuenow', '100');
  await page.keyboard.press('End');
  await expect(rate).toHaveAttribute('aria-valuenow', '500');
  await page.getByTestId('action-rate-mark-25').click();
  await expect(rate).toHaveAttribute('aria-valuenow', '25');
  await expect(rate).toHaveAttribute('aria-valuetext', '25 Mio/s');

  // An exact value under the guardrail: said beside, then in the preview, not refused.
  await page.getByTestId('action-rate-exact-open').click();
  await page.getByTestId('action-rate-exact').fill('abc');
  await expect(page.getByTestId('action-rate-why')).toContainText('nombre positif');
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId('action-rate-exact').fill('0,5');
  await expect(page.getByTestId('action-rate-words')).toHaveText('0,5 Mio/s · au-delà du garde-fou');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-guard_throttle_low')).toContainText('10 Mio/s');
  await expect(page.getByTestId('placement-summary')).toContainText('0,5 Mio/s');
  await page.getByTestId('action-cancel').click();
});

test('the factor is a row of blocks: today and min.insync.replicas marked, below the minimum off', async ({ page }) => {
  await page.goto(`${base}/t/orders`);
  await topicAct(page, 'topic-replication-action');
  // Twelve brokers alive, a guardrail at 5: six blocks, the sixth past it.
  await expect(page.getByTestId('action-replication').locator('button')).toHaveCount(6);
  await expect(page.getByTestId('action-replication-3')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('action-replication-3')).toContainText('actuel');
  await expect(page.getByTestId('action-replication-2')).toContainText('Min ISR');
  await expect(page.getByTestId('action-replication-1')).toBeDisabled();
  await expect(page.getByTestId('action-replication-note')).toContainText('Sous min.insync.replicas (2)');
  await expect(page.getByTestId('action-replication-6')).toHaveClass(/beyond/);
  await page.getByTestId('action-replication-6').click();
  await expect(page.getByTestId('action-replication-words')).toHaveText('6 copies de chaque partition');
  await panel(page).screenshot({ path: 'test-results/forms/factor.png' });
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-guard_replication')).toContainText('5');
  await page.getByTestId('action-cancel').click();
});

test('a topic is created from a family, its settings as controls', async ({ page }) => {
  const rest = `formes-${stamp}`;
  // The largest family whose name can start a topic, and the separator its names take.
  const families: { name: string }[] = (await (await page.request.get(`${url}/families?sort=topics&desc=true&limit=12`)).json()).items;
  const family = families.map((f) => f.name).find((n) => /^[a-zA-Z0-9._-]+$/.test(n) && !n.startsWith('_')) as string;
  const prefix = family + (family.match(/[._-]/g)?.pop() ?? '.');
  let sent: Record<string, unknown> = {};
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) sent = r.postDataJSON();
  });
  await page.goto(`${base}/org?tab=topics`);
  await topicAct(page, 'topic-create-action');
  await expect(page.getByTestId('create-family-free')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId(`create-family-${family}`).click();
  await expect(page.getByTestId('create-prefix')).toHaveText(prefix);
  await page.getByTestId('create-name').fill(rest);
  await expect(page.getByTestId('create-partitions')).toHaveAttribute('aria-valuenow', '6');
  await page.getByTestId('create-partitions-mark-12').click();
  await page.getByTestId('create-replication-2').click();
  await page.getByTestId('create-retention-mark-168').click();
  await expect(page.getByTestId('create-retention-words')).toContainText('7 jours');
  await page.getByTestId('create-cleanup-both').click();
  // A minimum above the factor cannot be taken.
  await expect(page.getByTestId('create-min-isr-3')).toBeDisabled();
  await page.getByTestId('create-min-isr-2').click();
  await page.getByTestId('create-config').fill('max.message.bytes=2097152');
  await panel(page).screenshot({ path: 'test-results/forms/create.png' });
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-create')).toContainText('cleanup.policy');
  expect(sent).toEqual({
    kind: 'topic.create',
    topic: prefix + rest,
    partitions: 12,
    replication: 2,
    config: { 'retention.ms': '604800000', 'cleanup.policy': 'compact,delete', 'min.insync.replicas': '2', 'max.message.bytes': '2097152' },
  });
  // A factor that falls under the minimum takes the minimum back to the default.
  await page.getByTestId('create-replication-1').click();
  await expect(page.getByTestId('create-min-isr-default')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('action-cancel').click();
});

test('a topic of 1,200 partitions is reassigned by picking 3 partitions in blocks, and the preview is the plan of the API', async ({ page }) => {
  test.setTimeout(150_000);
  const topic = `mille-${stamp}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1200, replication: 3 });
  try {
    const parts: { id: number; replicas: number[] }[] = (await (await page.request.get(`${url}/topics/${topic}`)).json()).partitions;
    expect(parts).toHaveLength(1200);
    // A broker, and three partitions it holds, far apart in the grid.
    const holder = parts[0].replicas[0];
    const on = parts.filter((p) => p.replicas.includes(holder)).map((p) => p.id);
    const chosen = [on[0], on[Math.floor(on.length / 2)], on[on.length - 1]];

    let sent: Record<string, unknown> = {};
    page.on('request', (r) => {
      if (r.url().endsWith('/actions/plan')) sent = r.postDataJSON();
    });
    await page.goto(`${base}/t/${topic}?tab=placement`);
    await topicAct(page, 'topic-reassign-action');
    await expect(panel(page)).toContainText('1. Ce qui part');
    await expect(panel(page)).toContainText('2. Depuis où');
    await expect(panel(page)).toContainText('3. Vers où');
    // The whole topic at first; numbers typed in runs pick as well.
    await expect(page.getByTestId('action-parts-picked')).toHaveText('1 200 choisies sur 1 200');
    await page.getByTestId('action-parts-entry').fill('10-14, 20');
    await page.getByTestId('action-parts-entry').press('Enter');
    await expect(page.getByTestId('action-parts-picked')).toHaveText('6 choisies sur 1 200');
    await expect(page.getByTestId('action-parts-20')).toHaveAttribute('aria-pressed', 'true');

    // Then three blocks, by hand.
    await page.getByTestId('action-parts-none').click();
    for (const id of chosen) await page.getByTestId(`action-parts-${id}`).click();
    await expect(page.getByTestId('action-parts-picked')).toHaveText('3 choisies sur 1 200');
    await expect(page.getByTestId('action-parts-entry')).toHaveValue(chosen.join(', '));
    // From where: the copies on that broker; to where: any other broker.
    await page.getByTestId(`from-broker-${holder}`).click();
    await expect(page.getByTestId('source-picked')).toHaveText('1 choisi');
    await panel(page).screenshot({ path: 'test-results/forms/reassign-1200.png' });
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('placement-summary')).toContainText('3 partitions à déplacer');
    expect(sent.only).toEqual(chosen);
    expect(sent.from).toEqual([holder]);

    // The oracle: the plan of the API for those three partitions.
    const plan = await (await actionCall(page, 'plan', sent)).json();
    expect(plan.blockers).toEqual([]);
    expect(plan.target).toBe(`${topic}/${chosen.join(',')}`);
    expect(plan.after.partitions).toBe(3);
    for (const b of plan.after.brokers) {
      const tile = page.getByTestId(`preview-broker-${b.id}`);
      await expect(tile).toHaveAttribute('data-replicas', String(b.replicas));
      await expect(tile).toHaveAttribute('data-after', String(b.replicas_after));
      await expect(tile).toHaveAttribute('data-in', String(b.in));
      await expect(tile).toHaveAttribute('data-out', String(b.out));
    }
    await page.getByTestId('placement-moves').locator('summary').click();
    await expect(page.getByTestId('placement-move')).toHaveCount(3);
    const shown = await page.getByTestId('placement-move').evaluateAll((els) => els.map((e) => [Number(e.getAttribute('data-partition')), e.getAttribute('data-to')]));
    expect(shown).toEqual(plan.after.moves.map((m: { partition: number; to: number[] }) => [m.partition, m.to.join(',')]));
    await page.getByTestId('action-cancel').click();
  } finally {
    // Its replicas would weigh on the drains and rebalances of the next specs.
    await act(page, { kind: 'topic.delete', topic });
  }
});

test('partitions are added on notches: the range of today greyed, past the guardrail said', async ({ page }) => {
  await page.goto(`${base}/t/orders`);
  await topicAct(page, 'topic-partitions-action');
  await expect(page.getByTestId('action-help')).toContainText('sans retour possible');
  // Six today: 1 to 6 greyed, then up to four times as many.
  await expect(page.getByTestId('action-total-mark-6')).toHaveClass(/off/);
  await expect(page.getByTestId('action-total-mark-24')).toBeVisible();
  await expect(page.getByTestId('action-total-mark-25')).toHaveCount(0);
  await page.getByTestId('action-total-mark-12').click();
  await expect(page.getByTestId('action-total-words')).toHaveText('12 partitions : +6, ×2');
  await panel(page).screenshot({ path: 'test-results/forms/partitions.png' });
  // More, typed: past the guardrail of 1,000, said beside and in the preview.
  await page.getByTestId('action-total-exact-open').click();
  await expect(page.getByTestId('action-total-exact-open')).toHaveCount(0);
  await page.getByTestId('action-total-exact').fill('1500');
  await expect(page.getByTestId('action-total-words')).toContainText('au-delà du garde-fou');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-guard_partitions')).toContainText('1000');
  await expect(page.getByTestId('action-warning-keys_move')).toContainText('Sans retour');
  await expect(page.getByTestId('action-warning-keys_move')).toContainText('l’ordre des messages d’une clé n’est plus garanti');
  await page.getByTestId('action-cancel').click();
});
