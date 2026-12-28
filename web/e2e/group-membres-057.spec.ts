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
  const chain = page.getByTestId('group-chain');
  const d = await (await page.request.get(`/api/v1/clusters/lente/groups/${GROUP}`)).json();
  const hosts = [...new Set<string>(d.group.members.map((m: { client_host: string }) => m.client_host.replace(/^\//, '')))];
  expect(hosts).toHaveLength(4);
  // Every machine is a named object of the drawing, then every member, then every partition, and the brokers are links.
  for (const h of hosts) await expect(chain.getByRole('button', { name: h, exact: true })).toHaveCount(1);
  await expect(chain.locator('g[role="button"]:not([aria-label^="Choisir la partition"])')).toHaveCount(4 + 8);
  await expect(chain.getByRole('button', { name: /^Choisir la partition \d+ de / }).first()).toBeAttached();
  expect(await chain.locator('a[href*="/b/"]').count()).toBeGreaterThan(1);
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
    await expect(page.getByTestId(id).first()).toBeVisible({ timeout: 60_000 });
  };
  await sees({ sub: 'treemap' }, 'group-lag-line');
  await sees({ sub: 'machines' }, 'group-lag-line');
  await sees({ sub: 'time' }, 'group-balance');
  await sees({ sub: 'messages' }, 'group-balance');
  await sees({ sub: 'heatmap' }, 'group-chain');
});
