import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// E4 review web, points 1 and 4: the band of the instances on the page of an application. The real answer of the preset streams33
// is completed (same shape as Go: `items` null when `known` is false, `drop_to` 0 when the drop is undated).

const route = (page: Page, change: (body: any) => void) =>
  page.route(/\/api\/v1\/clusters\/streams33\/streams\/orders-enricher(\?.*)?$/, async (r) => {
    const res = await r.fetch();
    const body = await res.json();
    change(body);
    await r.fulfill({ response: res, json: body });
  });

const instances = (before: object) => (b: any) => {
  b.instances = { known: true, items: b.instances?.items ?? [], before: { state: 'unknown', now: 2, count: 0, drop_from: 0, drop_to: 0, red: false, ...before } };
};

test('members refused (known false, items null): the page draws, says unknown, no stop banner', async ({ page }) => {
  await login(page);
  await route(page, (b) => {
    b.members = 0;
    b.instances = { known: false, items: null, before: { state: 'unknown', now: 0, count: 0, drop_from: 0, drop_to: 0, red: false } };
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  await expect(page.getByTestId('stream-band-count')).toContainText('Instances inconnues', { timeout: 120000 });
  await expect(page.getByTestId('stream-stopped')).toHaveCount(0);
  await expect(page.getByTestId('stream-band-count')).not.toContainText('0 instance');
});

test('the count of before: dated, undated (drop_to 0), and nothing when count is 0', async ({ page }) => {
  await login(page);
  let before: object = { state: 'dropped', count: 3, drop_from: 1700000000000, drop_to: 1700000060000 };
  await route(page, (b) => instances(before)(b));
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  const band = page.getByTestId('stream-band-count');
  await expect(band).toContainText(/ depuis le \d\d\/\d\d(\/\d{4})?, 3 avant\.$/, { timeout: 120000 });
  before = { state: 'dropped', count: 3 };
  await page.reload();
  await expect(band).toContainText(/, 3 avant\.$/, { timeout: 120000 });
  await expect(band).not.toContainText('—');
  before = { state: 'absent', count: 0 };
  await page.reload();
  await expect(band).toBeVisible({ timeout: 120000 });
  await expect(band).not.toContainText('avant');
});

// Points 3, 21, 22: the machines. Refused is not stopped; a stopped application draws its absent machines; the habit is not
// judged for a short history said by the server (known and state unknown) and not for a refused group.
test('machines: refused says unknown, stopped draws the absent, short history says no habit, at least is one', async ({ page }) => {
  await login(page);
  let change: (b: any) => void = () => {};
  await route(page, (b) => change(b));
  const open = async () => {
    await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
    await page.getByTestId('stream-band-toggle').click({ timeout: 120000 });
    await expect(page.getByTestId('stream-instances')).toBeVisible();
  };
  change = (b) => {
    b.instances = { known: false, items: null, before: { state: 'unknown', now: 0, count: 0, drop_from: 0, drop_to: 0, red: false } };
  };
  await open();
  await expect(page.getByTestId('stream-instances-unknown')).toBeVisible();
  await expect(page.getByTestId('stream-no-habit')).toHaveCount(0);

  change = (b) => {
    b.instances = { known: true, items: [], carried: null, before: { state: 'absent', now: 0, count: 2, drop_from: 0, drop_to: 0, red: true } };
  };
  await open();
  await expect(page.getByTestId('stream-instances-unknown')).toHaveCount(0);
  await expect(page.getByTestId('stream-instances-none')).toBeVisible();
  await expect(page.getByTestId('stream-instance-absent')).toHaveCount(1);
  await expect(page.getByTestId('stream-instance-absent')).toContainText('2 instances absentes');

  change = (b) => {
    const items = b.instances.items.slice(0, 1);
    items[0].at_least = true;
    b.instances = { ...b.instances, known: true, items, before: { state: 'unknown', now: 1, count: 0, drop_from: 0, drop_to: 0, red: false, why: 'short_history' } };
  };
  await open();
  await expect(page.getByTestId('stream-no-habit')).toContainText(/^1 instance\. Moins de 24 h/);
  await expect(page.getByTestId('stream-instance').first()).toContainText('au moins 1 instance,');
});

// Point 5 (W1/W2 of the second review): the label of the curve says what the points cover; the rise is the server's, never rejudged by the screen.
test('the curve says the real span of its points and takes the rise from the server', async ({ page }) => {
  await login(page);
  await route(page, (b) => {
    for (const l of b.lags) {
      l.known = true;
      l.rising = true;
      l.first = 1900;
      l.now = 18420;
      l.points = [
        { at: b.at - 25 * 60_000, lag: 1900 },
        { at: b.at, lag: 18420 },
      ];
    }
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'summary'));
  const curve = page.getByTestId('stream-curve').first();
  await expect(curve).toContainText(/1\D900 → 18\D420 en 25 min/, { timeout: 120000 });
  await expect(curve).toHaveAttribute('data-rising', 'true');
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  await expect(page.getByTestId('stream-band-rising').first()).toBeVisible();
});
