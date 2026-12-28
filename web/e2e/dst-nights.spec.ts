import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { timeline } from './frame-helpers';
import { topicAct } from './donnees-helpers';

// The date fields of the purge, the replay, the comparison and the band of time, the night the clock of the
// browser skips an hour (Paris, 2026: forward on 29 March at 02:00). The hour typed does not exist: it is
// refused, not moved to the next hour as `new Date()` does. The reset of the offsets does the same
// (reset-axis.spec.ts). Nothing is run: only the previews are asked.
test.use({ timezoneId: 'Europe/Paris' });

const base = '/c/atelier';
const stamp = Date.now().toString(36);
let serial = 0;

test.beforeEach(async ({ page }) => {
  await login(page);
});

const GAP = '2026-03-29T02:30';
const AFTER = '2026-03-29T03:30';
const afterMs = Date.UTC(2026, 2, 29, 1, 30);

async function topicOf(page: Page, prefix: string) {
  const topic = `${prefix}-${stamp}-${serial++}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  return topic;
}

test('the purge refuses a missing hour and sends the others on the clock of the browser', async ({ page }) => {
  const asked: Record<string, unknown>[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) asked.push(r.postDataJSON());
  });
  const topic = await topicOf(page, 'nuit-purge');
  await page.goto(`${base}/t/${topic}`);
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-by-date').click();
  const field = page.getByTestId('purge-date');
  const see = page.getByTestId('action-preview-button');

  await field.fill(GAP);
  await expect(field).toHaveAttribute('aria-invalid', 'true');
  await expect(see).toBeDisabled();
  // Said in the page, not in a tooltip alone: nothing hovers on a phone.
  await expect(page.getByTestId('purge-gap')).toBeVisible();
  expect(asked.length).toBe(0);

  await field.fill(AFTER);
  await expect(field).not.toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByTestId('purge-gap')).toHaveCount(0);
  await see.click();
  await expect.poll(() => asked.at(-1)).toMatchObject({ to: `date:${afterMs}` });
});

test('the replay refuses a missing hour on either date', async ({ page }) => {
  const topic = await topicOf(page, 'nuit-rejeu');
  const target = await topicOf(page, 'nuit-cible');
  await page.goto(`${base}/t/${topic}`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId(`replay-target-${target}`).click();
  await page.getByTestId('replay-by-dates').click();
  const from = page.getByTestId('replay-from-date');
  const until = page.getByTestId('replay-until-date');
  const see = page.getByTestId('action-preview-button');

  await from.fill(AFTER);
  await expect(see).toBeEnabled();
  await until.fill(GAP);
  await expect(until).toHaveAttribute('aria-invalid', 'true');
  await expect(from).not.toHaveAttribute('aria-invalid', 'true');
  await expect(see).toBeDisabled();
  await expect(page.getByTestId('replay-gap')).toBeVisible();
  await until.fill('2026-03-29T04:30');
  await expect(see).toBeEnabled();
  await expect(page.getByTestId('replay-gap')).toHaveCount(0);
  await from.fill(GAP);
  await expect(from).toHaveAttribute('aria-invalid', 'true');
  await expect(see).toBeDisabled();
  await expect(page.getByTestId('replay-gap')).toBeVisible();
});

test('the comparison keeps its date when a missing hour is typed', async ({ page }) => {
  const [from, to] = [Date.UTC(2026, 2, 28, 12), Date.UTC(2026, 2, 30, 12)];
  await page.goto(`/c/demo/compare?from=${from}&to=${to}`);
  await page.getByTestId('compare-dates-open').click();
  const field = page.getByTestId('compare-from');

  await field.fill(GAP);
  await expect(field).toHaveAttribute('aria-invalid', 'true');
  await expect(page).toHaveURL(new RegExp(`from=${from}(&|$)`));

  await field.fill(AFTER);
  await expect(field).not.toHaveAttribute('aria-invalid', 'true');
  await expect(page).toHaveURL(new RegExp(`from=${afterMs}(&|$)`));
});

test('the band of time keeps its date when a missing hour is typed', async ({ page }) => {
  const at = Date.UTC(2026, 2, 28, 12);
  await page.goto(`${base}/org?at=${at}`);
  await timeline(page);
  const field = page.getByTestId('time-band').locator('input[type="datetime-local"]');

  await field.fill(GAP);
  await expect(field).toHaveAttribute('aria-invalid', 'true');
  await expect(page).toHaveURL(new RegExp(`at=${at}(&|$)`));

  await field.fill(AFTER);
  await expect(field).not.toHaveAttribute('aria-invalid', 'true');
  await expect(page).toHaveURL(new RegExp(`at=${afterMs}(&|$)`));
});
