import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { chooseHow, openPiece } from './messages-ask';

const read = (page: Page) => page.getByTestId('messages-read');
const rowsOf = (page: Page) => page.getByTestId('tail').locator('[data-testid^="message-row-"]');

/** Follows the topic: « en continu » is said in the sentence, « Lire » starts it and « Arrêter » ends it. */
async function follow(page: Page) {
  await chooseHow(page, 'tail');
  await read(page).click();
}

test('a topic is read as it is written, then stopped', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/t/clickstream?tab=messages');
  await follow(page);
  await expect(rowsOf(page).first()).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId('tail-stats')).toContainText('lus');

  await read(page).click();
  await expect(read(page)).toHaveText('Lire');
  const shown = await rowsOf(page).count();
  await page.waitForTimeout(1500);
  expect(await rowsOf(page).count()).toBe(shown);

  // Like any reading, it is in the journal.
  // The journal opens on the frieze since the v34 (E4b); the lines are those of the table.
  await page.goto('/c/banc/journal?as=table');
  await expect(page.locator('[data-action="messages.tail"]').first()).toContainText('Lecture en continu');
});

test('a tail keeps to what the filters ask', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/t/clickstream?tab=messages&key=no-such-key-anywhere');
  await follow(page);
  await expect(page.getByTestId('tail-stats')).toContainText(/[1-9]\d*\s*messages lus/, { timeout: 10_000 });
  await expect(page.getByTestId('tail')).toHaveCount(0);
});

test('a reader without the right has no tail, and a past date neither', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto('/c/banc/t/clickstream?tab=messages');
  await expect(page.getByTestId('messages-denied')).toBeVisible();
  await expect(read(page)).toBeDisabled();
  await expect(page.getByTestId('tail')).toHaveCount(0);
  const r = await page.request.get('/api/v1/clusters/banc/topics/clickstream/tail');
  expect(r.status()).toBe(403);
});

test('at a date there is nothing to follow', async ({ page }) => {
  await login(page);
  const { at } = await (await page.request.get('/api/v1/clusters/banc/summary')).json();
  await page.goto(`/c/banc/t/clickstream?tab=messages&at=${at}`);
  const what = await openPiece(page, 'what');
  await expect(what.getByTestId('messages-how-last')).toBeVisible();
  // « En continu » at a date: shut with its reason, and « Lire » with the same one when the address asks for it anyway.
  await expect(what.getByTestId('messages-how-tail')).toBeDisabled();
  await expect(what.getByTestId('messages-how-tail-why')).toContainText('rien à suivre');
  await page.goto(`/c/banc/t/clickstream?tab=messages&at=${at}&tail=1`);
  await expect(read(page)).toBeDisabled();
  await expect(read(page)).toHaveAttribute('title', /rien à suivre/);
  await expect(page.getByTestId('tail')).toHaveCount(0);
});

test('a tail lets through the messages that carry the header and the field asked, and no other', async ({ page }) => {
  await login(page);
  const topic = `tail.${Date.now().toString(36)}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  const url = `/c/atelier/t/${topic}?tab=messages&header=x-trace-id&field=${encodeURIComponent('card.kind=debit')}`;
  await page.goto(url);
  const where = await openPiece(page, 'where');
  await expect(where.getByRole('listitem')).toContainText(['x-trace-id existe', 'card.kind contient debit']);
  await follow(page);
  await expect(read(page)).toHaveText('Arrêter');
  // The tail reads from the moment its stream is open: its first count says that it is, before anything is written.
  await expect(page.getByTestId('tail-stats')).toContainText(/^\s*0\s*messages lus/, { timeout: 10_000 });
  const json = (kind: string) => JSON.stringify({ card: { kind } });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'no-header', value: json('debit') });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'other-field', value: json('credit'), headers: { 'x-trace-id': 't-2' } });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'passes', value: json('debit'), headers: { 'x-trace-id': 't-3' } });
  const rows = rowsOf(page);
  await expect(rows).toHaveCount(1, { timeout: 10_000 });
  await expect(rows.first()).toContainText('passes');
  // The three were read: the tail counted them, and kept one.
  await expect(page.getByTestId('tail-stats')).toContainText(/[3-9]\d*\s*messages lus/, { timeout: 10_000 });
  await expect(rows).toHaveCount(1);
  await read(page).click();
});
