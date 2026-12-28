import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty } from './dashboard-fit';

// The bytes beside the messages per second in the bubbles of the flow and of the dashboard blocks (0.60).
test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

test('a block of the rate of a topic is served with the mean size of its messages, a block of another measure is not', async ({ page }) => {
  const thread = { form: 'thread', object: 'topic', selection: { mode: 'names', names: ['orders'] }, window: '1h', clusters: ['demo'] };
  expect((await put(page, 'demo', 'by-thread', thread)).ok()).toBe(true);
  expect((await put(page, 'demo', 'by-lag', { ...thread, form: 'calendar', measure: 'topic_size', window: '7d' })).ok()).toBe(true);
  await expect
    .poll(async () => (await (await page.request.get(`${base('demo')}/blocks/by-thread/data`)).json()).thread?.mean_size, { timeout: 90_000, intervals: [2000] })
    .toBeGreaterThan(0);
  const other = await (await page.request.get(`${base('demo')}/blocks/by-lag/data`)).json();
  expect(other.calendar?.mean_size).toBeUndefined();
});

test('the ribbon of a block of the flow says the bytes after the messages', async ({ page }) => {
  expect((await put(page, 'demo', 'by-flow', { form: 'flow', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: '' })).ok()).toBe(true);
  await page.goto('/c/demo/dashboard');
  // `clickstream` is the topic of this cluster that is written all the time.
  const link = page.locator('[data-testid="flow-link"][data-source="t:clickstream"] title').first();
  await expect(link).toHaveText(/msg\/s,\s[≈≥]\s.+\/s/, { timeout: 60_000 });
});
