import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The guidance: the screens that open_screen builds open, with what they
// point at outlined.

async function token(page: Page): Promise<string> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/me/tokens', {
    data: { name: `guidance ${Date.now()}` },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
  });
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()).token;
}

async function openScreen(page: Page, bearer: string, args: Record<string, unknown>): Promise<string> {
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'open_screen', arguments: { cluster: 'demo', ...args } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const body = await r.json();
  const text: string = body.result.content[0].text;
  expect(body.result.isError ?? false, text).toBe(false);
  return JSON.parse(text).link;
}

test('every screen that open_screen builds opens, its zone outlined', async ({ page }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page);
  const bearer = await token(page);
  const map = await (await page.request.get('/api/v1/clusters/demo/map')).json();
  const rack = map.racks[0].name;
  const machine = map.racks[0].machines[0].name;
  const issues = await (await page.request.get('/api/v1/clusters/demo/issues')).json();
  const cases: [Record<string, unknown>, string | null][] = [
    [{ screen: 'overview', highlight: 'problems' }, 'problems'],
    [{ screen: 'overview', disk: true, highlight: 'map' }, 'map'],
    [{ screen: 'topic', topic: 'orders', tab: 'partitions' }, null],
    [{ screen: 'topic', topic: 'clickstream', tab: 'curves', partition: 2 }, null],
    [{ screen: 'group', group: 'billing', view: 'time' }, null],
    [{ screen: 'group', group: 'billing', topic: 'orders' }, null],
    [{ screen: 'topic', topic: 'orders', highlight: 'flow' }, 'flow'],
    [{ screen: 'group', group: 'billing', topic: 'orders', highlight: 'flow' }, 'flow'],
    [{ screen: 'group', group: 'billing', highlight: 'flow' }, 'flow'],
    [{ screen: 'broker', broker: 3, highlight: 'disks' }, 'disks'],
    [{ screen: 'broker', broker: 3, highlight: 'curves' }, 'curves'],
    [{ screen: 'rack', rack, highlight: 'map' }, 'map'],
    [{ screen: 'machine', machine }, null],
    [{ screen: 'flow', topic: 'orders', physical: true }, null],
    [{ screen: 'events' }, null],
    [{ screen: 'moves' }, null],
    [{ screen: 'alerts' }, null],
  ];
  if (issues.items.length) cases.push([{ screen: 'overview', problem: issues.items[0].id }, null]);
  for (const [args, anchor] of cases) {
    const link = await openScreen(page, bearer, args);
    const url = new URL(link);
    expect(url.origin).toBe(new URL(page.url()).origin);
    await page.goto(url.pathname + url.search);
    await expect(page.locator('main')).not.toContainText('Page introuvable');
    await expect(page.locator('main')).not.toContainText('n’existe pas');
    if (anchor) await expect(page.locator(`[data-anchor="${anchor}"].anchor-hl`), JSON.stringify(args)).toBeVisible();
  }
});

test('the panel opens the screen the assistant chose', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill('Montre-moi les disques du broker 1');
  await page.getByTestId('assistant-input').press('Enter');
  await expect(page.getByTestId('assistant-assistant')).toContainText('Voici les disques du broker 1.');
  await expect(page.locator('[data-anchor="disks"].anchor-hl')).toBeVisible();
  // Outlined once: the parameter leaves the address.
  await expect(page).toHaveURL(/\/c\/demo\/b\/1\?tab=health&lu=disk&view=disk$/);
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
});
