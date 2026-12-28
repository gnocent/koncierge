import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// E4 review web, points 1 and 4: the instances on the page of an application. The real answer of the preset streams33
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

test('members refused (known false, items null): the page draws, says unknown, no stopped application', async ({ page }) => {
  await login(page);
  await route(page, (b) => {
    b.members = 0;
    b.instances = { known: false, items: null, before: { state: 'unknown', now: 0, count: 0, drop_from: 0, drop_to: 0, red: false } };
    b.presence = null;
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  await expect(page.getByTestId('stream-presence')).toContainText('Membres pas lus', { timeout: 120000 });
  await expect(page.getByTestId('stream-ind-instances')).toContainText('—');
  await expect(page.getByTestId('stream-ind-instances')).not.toContainText('0 instance');
});

test('the count of before is said when there was a drop, and nothing when count is 0', async ({ page }) => {
  await login(page);
  let before: object = { state: 'dropped', count: 3, drop_from: 1700000000000, drop_to: 1700000060000 };
  // The count of before is the one of the mock: a departure that the preset really had would speak for itself, so it is left out.
  await route(page, (b) => {
    instances(before)(b);
    b.findings = (b.findings ?? []).filter((f: { code: string }) => f.code !== 'instances_left');
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  const figure = page.getByTestId('stream-ind-instances');
  await expect(figure).toContainText('3 avant', { timeout: 120000 });
  before = { state: 'absent', count: 0 };
  await page.reload();
  await expect(figure).toBeVisible({ timeout: 120000 });
  await expect(figure).not.toContainText('avant');
});

// Points 3, 21, 22. Refused is not stopped; a stopped application says it has no instance; a history too short judges no departure.
test('refused says unknown, stopped says no instance, a short history leaves the departures unjudged', async ({ page }) => {
  await login(page);
  let change: (b: any) => void = () => {};
  await route(page, (b) => change(b));
  const figure = page.getByTestId('stream-ind-instances');
  const open = async () => {
    await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
    await expect(figure).toBeVisible({ timeout: 120000 });
  };
  change = (b) => {
    b.instances = { known: false, items: null, before: { state: 'unknown', now: 0, count: 0, drop_from: 0, drop_to: 0, red: false } };
    b.presence = null;
  };
  await open();
  await expect(figure).toContainText('—');
  await expect(figure).not.toContainText('aucune instance');

  change = (b) => {
    b.instances = { known: true, items: [], carried: null, before: { state: 'absent', now: 0, count: 2, drop_from: 0, drop_to: 0, red: true } };
    b.presence = null;
  };
  await open();
  await expect(figure).toContainText('aucune instance');
  await expect(page.getByTestId('stream-presence')).toContainText('Aucune instance');

  change = (b) => {
    b.findings = [];
    b.instances = { ...b.instances, known: true, items: b.instances.items.slice(0, 1), before: { state: 'unknown', now: 1, count: 0, drop_from: 0, drop_to: 0, red: false, why: 'short_history' } };
  };
  await open();
  await expect(page.getByTestId('stream-indicators')).toContainText('les départs');
});
