import { test, expect, type Browser, type Page } from '@playwright/test';
import { act, actionCall, after, during, login, scenario } from './helpers';
import { baseURL } from './ports';
import { topicAct } from './donnees-helpers';
import { view } from './frame-helpers';

// The screens as a person sees them, in both themes and both sizes of
// reference, left in test-results/home/ by every run.
const sizes = [
  { width: 1440, height: 900 },
  { width: 1280, height: 800 },
];
const themes = ['light', 'dark'] as const;

async function open(browser: Browser, width: number, height: number, theme: string, user = 'admin'): Promise<Page> {
  const context = await browser.newContext({ viewport: { width, height }, locale: 'fr-FR', baseURL });
  await context.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
  const page = await context.newPage();
  await login(page, user);
  return page;
}

test('captures of the actions', async ({ browser }) => {
  test.setTimeout(120_000);
  for (const theme of themes) {
    const page = await open(browser, 1440, 900, theme);
    const shot = async (name: string, full = false) => {
      await page.waitForTimeout(900);
      await page.screenshot({ path: `test-results/actions/${name}-1440-${theme}.png`, fullPage: full });
    };
    const stamp = `${theme}-${Date.now().toString(36)}`;
    const [group, topic] = [`relecture-${stamp}`, `factures-${stamp}`];
    await act(page, { kind: 'offsets.align', group, source: 'analytics' });
    await act(page, { kind: 'offsets.reset', group, to: '300', only: [2], force: true });
    await act(page, { kind: 'topic.create', topic, partitions: 6, replication: 3, config: { 'retention.ms': '86400000' } });
    await act(page, { kind: 'message.produce', topic, key: 'F-2041', value: '{"amount": 12}' });
    await act(page, { kind: 'topic.partitions', topic, partitions: 12 });

    // The signature: the marker of the group moves on the strip of the log.
    await page.goto(`/c/atelier/g/${group}?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-latest').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('move-new-0')).toBeVisible();
    await shot('reset-sur-la-frise');
    await page.getByTestId('action-cancel').click();

    // Moving back, blocked until it is allowed.
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-earliest').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-blocker-offsets_backward')).toBeVisible();
    await shot('recul-bloque');
    await page.getByTestId('action-cancel').click();

    // An active group.
    await page.goto('/c/atelier/g/billing?view=messages');
    await page.getByTestId('group-action-align').click();
    await page.getByTestId('offsets-source').fill('analytics');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-blocker-group_active')).toBeVisible();
    await shot('groupe-actif');

    // A deletion, the name being typed.
    await page.goto(`/c/atelier/t/orders`);
    await topicAct(page, 'topic-delete-action');
    await page.getByTestId('action-typed').fill('ord');
    await shot('suppression-ressaisie');

    await page.goto(`/c/atelier/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
    await page.getByTestId('config-pen-retention.ms').click();
    await page.getByTestId('config-value-0').fill('3600000');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-warning-retention_shorter')).toBeVisible();
    await shot('configuration');

    await page.goto('/c/banc/t/orders?tab=config&form=table');
    await expect(page.getByTestId('cluster-readonly')).toBeVisible();
    await expect(page.getByTestId('config-list')).toBeVisible();
    await shot('cluster-ferme');

    // A failure and a restoration, in the journal.
    const bad = { kind: 'topic.config', topic, config: { 'min.insync.replicas': 'deux' } };
    const plan = await (await actionCall(page, 'plan', bad)).json();
    await actionCall(page, 'execute', { ...bad, fingerprint: plan.fingerprint });
    await page.goto('/c/atelier/journal');
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('journal-entry').first()).toBeVisible();
    await shot('journal');
    await page.locator(`[data-testid="journal-entry"][data-target="${group}"]`).first().getByRole('button', { name: 'Restaurer' }).click();
    await expect(page.getByTestId('move-preview')).toBeVisible();
    await shot('journal-restauration');
    await page.context().close();

    const reader = await open(browser, 1440, 900, theme, 'lecteur');
    await reader.goto('/c/atelier/g/analytics?view=messages');
    await expect(reader.getByRole('group', { name: 'Verdict' })).toBeVisible();
    await reader.waitForTimeout(500);
    await reader.screenshot({ path: `test-results/actions/lecteur-groupe-1440-${theme}.png` });
    await reader.goto('/c/atelier/t/orders?tab=messages');
    await expect(reader.getByTestId('messages-denied')).toBeVisible();
    await reader.waitForTimeout(500);
    await reader.screenshot({ path: `test-results/actions/lecteur-topic-1440-${theme}.png` });
    await reader.context().close();
  }
});

test('captures of the messages, the configuration and the group', async ({ browser }) => {
  test.setTimeout(120_000);
  for (const theme of themes) {
    const page = await open(browser, 1440, 900, theme);
    const shot = async (name: string, full = false) => {
      await page.waitForTimeout(500);
      await page.screenshot({ path: `test-results/messages/${name}-1440-${theme}.png`, fullPage: full });
    };
    await page.goto('/c/banc/t/orders?tab=messages&group=analytics');
    // The address holds the question, nothing is read before « Lire ».
    await page.getByTestId('messages-read').click();
    const row = page.locator('[data-testid^="message-row-"]').first();
    await expect(row).toBeVisible({ timeout: 15_000 });
    await shot('frise-liste');
    await row.click();
    await expect(page.getByTestId('message-json')).toBeVisible();
    await shot('message-deplie');
    await page.goto('/c/banc/t/audit-log?tab=config&form=table');
    await expect(page.getByTestId('config-list')).toBeVisible();
    await shot('configuration');
    await page.goto('/c/banc/g/billing?view=messages');
    await expect(page.getByTestId('balance-member').first()).toBeVisible();
    await shot('groupe');
    await page.goto('/c/banc/g/analytics?view=topics');
    await expect(page.getByRole('group', { name: 'Verdict' })).toBeVisible();
    await shot('groupe-arrete');
    await page.context().close();
    const reader = await open(browser, 1440, 900, theme, 'lecteur');
    await reader.goto('/c/banc/t/orders?tab=messages');
    await expect(reader.getByTestId('messages-denied')).toBeVisible({ timeout: 15_000 });
    await reader.waitForTimeout(500);
    await reader.screenshot({ path: `test-results/messages/vue-lecteur-1440-${theme}.png` });
    await reader.context().close();
  }
});

test('captures of the flow and the organization', async ({ browser }) => {
  test.setTimeout(180_000);
  for (const theme of themes) {
    const page = await open(browser, 1440, 900, theme);
    const s = await scenario(page);
    const family = 'sales.orders';
    const views: [string, string, string][] = [
      ['flux-demo', `/c/demo/flow?at=${after(s)}`, 'flow'],
      ['flux-large', '/c/large/flow', 'flow'],
      ['flux-famille', `/c/large/flow?family=${family}`, 'flow'],
      ['organisation-large', '/c/large/org', 'family-map'],
      ['topic', '/c/demo/t/hot-events', 'topic-live'],
      ['groupe', `/c/demo/g/clickstream-agg?at=${after(s)}&view=messages`, 'balance-member'],
    ];
    for (const [name, url, ready] of views) {
      await page.goto(url);
      await expect(page.getByTestId(ready).first()).toBeVisible({ timeout: 15_000 });
      await page.waitForTimeout(800);
      await page.screenshot({ path: `test-results/flow/${name}-1440-${theme}.png`, fullPage: name === 'flux-famille' });
    }
    await page.goto('/c/demo');
    await expect(page.getByTestId('board-plan')).toBeVisible();
    await page.keyboard.press('/');
    await page.keyboard.type('a');
    await expect(page.getByTestId('search-results')).toBeVisible();
    await page.waitForTimeout(300);
    await page.screenshot({ path: `test-results/flow/recherche-1440-${theme}.png` });
    await page.context().close();
  }
});

test('captures of the home', async ({ browser }) => {
  test.setTimeout(240_000);
  for (const { width, height } of sizes) {
    for (const theme of themes) {
      const page = await open(browser, width, height, theme);
      const s = await scenario(page);
      const views: [string, string, string][] = [
        ['sain', `/c/demo?at=${after(s)}`, 'board-plan'],
        ['incident', `/c/demo?at=${during(s)}`, 'board-plan'],
        ['incident-focus', `/c/demo?at=${during(s)}&focus=machine_lost:kafka-b`, 'board-plan'],
        ['simulation', `/c/demo?sim=machine:kafka-a`, 'sim-verdict'],
        ['broker', `/c/demo/b/9?tab=replicas`, 'broker-replicas-detail'],
        ['large', `/c/large`, 'board-plan'],
        ['large-simulation', `/c/large?sim=rack:dc-b`, 'sim-verdict'],
        ['large-broker', `/c/large/b/1?tab=replicas`, 'broker-replicas-detail'],
      ];
      if (width === 1440) views.push(['bandeau-1h', `/c/demo?at=${during(s)}&win=1h`, 'board-plan']);
      for (const [name, url, ready] of views) {
        await page.goto(url);
        await expect(page.getByTestId(ready)).toBeVisible({ timeout: 15_000 });
        // Past the arrival of the reading and its transitions.
        await page.waitForTimeout(1000);
        await page.screenshot({ path: `test-results/home/${name}-${width}-${theme}.png` });
      }
      await page.context().close();
    }
  }
});
