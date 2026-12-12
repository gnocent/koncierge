import { test, expect } from '@playwright/test';
import { act, login } from './helpers';

test('a topic is read as it is written, then stopped', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/t/clickstream?tab=messages');
  await page.getByTestId('tail-toggle').click();
  await expect(page.getByTestId('tail').locator('li').first()).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('tail-stats')).toContainText('lus');

  await page.getByTestId('tail-toggle').click();
  await expect(page.getByTestId('tail-toggle')).toContainText('En continu');
  const shown = await page.getByTestId('tail').locator('li').count();
  await page.waitForTimeout(1500);
  expect(await page.getByTestId('tail').locator('li').count()).toBe(shown);

  // Like any reading, it is in the journal.
  // The journal opens on the frieze since the v34 (E4b); the lines are those of the table.
  await page.goto('/c/banc/journal?as=table');
  await expect(page.locator('[data-action="messages.tail"]').first()).toContainText('Lecture en continu');
});

test('a tail keeps to what the filters ask', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/t/clickstream?tab=messages&key=no-such-key-anywhere');
  await page.getByTestId('tail-toggle').click();
  await expect(page.getByTestId('tail-stats')).toContainText(/[1-9]\d* lus/, { timeout: 10_000 });
  await expect(page.getByTestId('tail')).toHaveCount(0);
});

test('a reader without the right has no tail, and a past date neither', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto('/c/banc/t/clickstream?tab=messages');
  await expect(page.getByTestId('messages-denied')).toBeVisible();
  await expect(page.getByTestId('tail-toggle')).toHaveCount(0);
  const r = await page.request.get('/api/v1/clusters/banc/topics/clickstream/tail');
  expect(r.status()).toBe(403);
});

test('at a date there is nothing to follow', async ({ page }) => {
  await login(page);
  const { at } = await (await page.request.get('/api/v1/clusters/banc/summary')).json();
  await page.goto(`/c/banc/t/clickstream?tab=messages&at=${at}`);
  await expect(page.getByTestId('messages-form')).toBeVisible();
  await expect(page.getByTestId('tail-toggle')).toHaveCount(0);
});

test('a tail lets through the messages that carry the header and the field asked, and no other', async ({ page }) => {
  await login(page);
  const topic = `tail.${Date.now().toString(36)}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  const url = `/c/atelier/t/${topic}?tab=messages&header=x-trace-id&field=${encodeURIComponent('card.kind=debit')}`;
  await page.goto(url);
  await expect(page.getByTestId('messages-header-name')).toHaveValue('x-trace-id');
  await page.getByTestId('tail-toggle').click();
  await expect(page.getByTestId('tail-toggle')).toContainText('Arrêter');
  // The tail reads from the moment its stream is open: its first count says that it is, before anything is written.
  await expect(page.getByTestId('tail-stats')).toContainText('0 lus', { timeout: 10_000 });
  const json = (kind: string) => JSON.stringify({ card: { kind } });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'no-header', value: json('debit') });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'other-field', value: json('credit'), headers: { 'x-trace-id': 't-2' } });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'passes', value: json('debit'), headers: { 'x-trace-id': 't-3' } });
  const rows = page.getByTestId('tail').locator('li');
  await expect(rows).toHaveCount(1, { timeout: 10_000 });
  await expect(rows.first()).toContainText('passes');
  // The three were read: the tail counted them, and kept one.
  await expect(page.getByTestId('tail-stats')).toContainText(/[3-9]\d* lus/, { timeout: 10_000 });
  await expect(rows).toHaveCount(1);
  await page.getByTestId('tail-toggle').click();
});
