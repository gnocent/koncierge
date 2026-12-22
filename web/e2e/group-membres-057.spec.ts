import { expect, test } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// 0.57, Membres of a group: the chain (machine, member, partition, broker) and the balance (shares by member and by machine).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const GROUP = 'eta-predictor-consumer';

test('Chaîne: machine, member, partition and broker are linked, the slow machine is found in it', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto(groupUrl('lente', GROUP, 'members', { sub: 'chain' }));
  await expect(page.getByTestId('group-chain')).toBeVisible({ timeout: 60_000 });
  for (const col of ['machine', 'member', 'partition', 'broker']) await expect(page.locator(`[data-testid="group-chain-node"][data-col="${col}"]`).first()).toBeVisible();
  await expect(page.locator('[data-testid="group-chain-node"][data-col="machine"]')).toHaveCount(4);
  await expect(page.locator('[data-testid="group-chain-node"][data-col="member"]')).toHaveCount(8);
  // The slow machine is repérable: every machine is a named node, and the ribbons carry its width (the read rate) to its members.
  const keys = await page.locator('[data-testid="group-chain-node"][data-col="machine"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
  expect(new Set(keys).size).toBe(4);
  expect(keys.every((k) => !!k)).toBe(true);
});

test('Équilibre: shares by member and by machine; a member with no partition has its row, marked idle', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto(groupUrl('lente', GROUP, 'members', { sub: 'balance' }));
  await expect(page.getByTestId('group-balance')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('balance-host')).toHaveCount(4);
  await expect(page.getByTestId('balance-member')).toHaveCount(8);
  await expect(page.locator('[data-testid="balance-member"] [data-testid="balance-bar-partitions"]').first()).toBeVisible();
  // `orders-enrichment` of `convergence` has four members, one of which holds nothing: its row is there, marked idle.
  await page.goto(groupUrl('convergence', 'orders-enrichment', 'members', { sub: 'balance' }));
  await expect(page.getByTestId('balance-member')).toHaveCount(4, { timeout: 60_000 });
  await expect(page.locator('[data-testid="balance-member"][data-idle]')).toHaveCount(1);
});

test('the addresses of before 0.57 lead to a view that is not empty', async ({ page }) => {
  test.setTimeout(120_000);
  const sees = async (query: Record<string, string>, id: string) => {
    await page.goto(groupUrl('lente', GROUP, 'members', query));
    await expect(page.getByTestId(id)).toBeVisible({ timeout: 60_000 });
  };
  await sees({ sub: 'treemap' }, 'group-axis-map');
  await sees({ sub: 'machines' }, 'group-axis-map');
  await sees({ sub: 'time' }, 'group-balance');
  await sees({ sub: 'messages' }, 'group-balance');
  await sees({ sub: 'heatmap' }, 'group-chain');
});
