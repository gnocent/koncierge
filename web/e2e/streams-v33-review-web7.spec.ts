import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Review of the lot E4, web point 24: the cases that broke the page and that no test had: members refused (`known` false, `items` null),
// a drop with no date (`drop_to` 0), a stopped application (known, no instance). The real answer of streams33 is completed by `page.route`.

const API = '/api/v1/clusters/streams33/streams';

async function open(page: import('@playwright/test').Page, change: (instances: any) => void) {
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await login(page);
  const list = await (await page.request.get(API)).json();
  const name = list.items.find((i: any) => i.instances?.known && (i.instances.items ?? []).length > 0).name;
  await page.route(new RegExp(`${API}/${encodeURIComponent(name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const b = await res.json();
    change(b.instances);
    await route.fulfill({ response: res, json: b });
  });
  await page.goto(`/c/streams33/streams/${encodeURIComponent(name)}?view=members`);
  await expect(page.getByTestId('stream-band-toggle')).toBeVisible({ timeout: 120000 });
  return errors;
}

test('members refused: the page does not break and never says no member or 0 instance', async ({ page }) => {
  test.setTimeout(240_000);
  const errors = await open(page, (i) => {
    i.known = false;
    i.items = null;
    i.why = 'describe_denied';
    i.before = { state: 'unknown', now: 0, count: 0, drop_from: 0, drop_to: 0, red: false };
  });
  await page.getByTestId('stream-band-toggle').click();
  await expect(page.getByTestId('stream-instances-unknown')).toBeVisible();
  await expect(page.locator('body')).not.toContainText('Aucun membre');
  await expect(page.locator('body')).not.toContainText('0 instance');
  expect(errors).toEqual([]);
});

test('a drop with no date does not write a date made of a dash', async ({ page }) => {
  test.setTimeout(240_000);
  const errors = await open(page, (i) => {
    i.before = { state: 'dropped', now: i.items.length, count: i.items.length + 1, drop_from: 0, drop_to: 0, red: true };
  });
  await expect(page.locator('body')).not.toContainText('avant le —');
  await expect(page.locator('body')).not.toContainText('le —');
  expect(errors).toEqual([]);
});

test('a stopped application (known, no instance) is not said unknown', async ({ page }) => {
  test.setTimeout(240_000);
  const errors = await open(page, (i) => {
    i.items = [];
    i.before = { state: 'absent', now: 0, count: 2, drop_from: 0, drop_to: 0, red: true };
  });
  await page.getByTestId('stream-band-toggle').click();
  await expect(page.getByTestId('stream-instances')).toBeVisible();
  await expect(page.getByTestId('stream-instances-unknown')).toHaveCount(0);
  expect(errors).toEqual([]);
});
