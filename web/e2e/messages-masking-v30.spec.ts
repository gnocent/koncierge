import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';

// The proof of the whole lot: on a topic that a rule of the masking aims at, an account that is not
// exempted reads the clear text on NO output of the lot: the page, the bare reading of the jump, the export of the server, the live tail, the file of a selection,
// the bytes, the forced decoding, the format of the key, the statistics. The exempted account (`dpo`) reads them in the clear.
const stamp = Date.now().toString(36);
const topic = `masked.c1bm${stamp}`;
const PAN = '4242424242424242';
const EMAIL = 'jane.doe@example.com';
const KEY = 'auth-7f3c9e21';
const USER = '48214821';
const CLEAR = [PAN, EMAIL, KEY, USER];
const card = JSON.stringify({ authId: 'a-1', card: { pan: PAN, expiry: '11/28' }, customer: { email: EMAIL, name: 'Jane Doe' }, merchant: { id: 'm-1042' } });
const base = `/api/v1/clusters/atelier/topics/${topic}`;

let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: KEY, value: card, headers: { 'x-user-id': USER } });
}

test.beforeEach(async ({ page }) => {
  await login(page, test.info().title.startsWith('an exempted') ? 'dpo' : 'admin');
  seeded ??= seed(page);
  await seeded;
});

const body = async (page: Page, path: string) => (await page.request.get(`${base}${path}`)).text();

test('the masked account reads no clear text on the page, the bare reading, the export of the server and the statistics', async ({ page }) => {
  for (const path of ['/messages?partition=0&offset=0', '/messages?partition=0&around=0&bare=true', '/messages/export?partition=0&offset=0', '/messages?partition=0&offset=0&key_as=hex', '/messages?from=0&limit=10']) {
    const text = await body(page, path);
    expect(text.length, path).toBeGreaterThan(40);
    for (const clear of CLEAR) expect(text, `${path} holds ${clear}`).not.toContain(clear);
  }
  // The bare reading is an allowlist: the place, the key and the size of the value, and nothing else.
  const bare = JSON.parse(await body(page, '/messages?partition=0&around=0&bare=true')).items[0];
  expect(Object.keys(bare).sort()).toEqual(['key', 'offset', 'partition', 'timestamp', 'value']);
  expect(Object.keys(bare.value).sort()).toEqual(['format', 'size', 'text']);
  expect(bare.value.text).toBe('');
  // The count of the schemas is not given, the sizes are.
  const full = JSON.parse(await body(page, '/messages?partition=0&offset=0'));
  expect(full.stats.schemas).toBeUndefined();
  expect(full.stats.schemas_masked).toBe(true);
  expect(full.stats.sizes.count).toBe(1);
  expect(full.items[0].schema_id).toBeUndefined();
  expect(JSON.stringify(full.items[0].invalid_json ?? '')).not.toContain(PAN);
});

test('the masked account has neither the bytes, nor the forced decoding, nor the format of the key', async ({ page }) => {
  for (const part of ['key', 'value']) expect((await page.request.get(`${base}/messages/raw?partition=0&offset=0&part=${part}`)).status()).toBe(403);
  expect((await page.request.get(`${base}/messages/raw?partition=0&offset=0&part=header&name=x-user-id`)).status()).toBe(403);
  const forced = await page.request.get(`${base}/messages?partition=0&offset=0&value_as=text`);
  expect(forced.status()).toBe(403);
  expect(await forced.text()).not.toContain(PAN);
  // The format of the key is ignored where a rule hides the key: it reads the mask, as without the format.
  const item = JSON.parse(await body(page, '/messages?partition=0&offset=0&key_as=long')).items[0];
  expect(item.key.as_failed).toBeUndefined();
  expect(item.key.text).not.toContain(KEY);
});

test('the live tail gives the masked text, with no clear one', async ({ page }) => {
  await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
  const got = page.evaluate(
    (url) =>
      new Promise<string>((resolve) => {
        const es = new EventSource(url);
        es.onmessage = (e) => {
          resolve(e.data);
          es.close();
        };
      }),
    `${base}/tail`,
  );
  await page.waitForTimeout(1500);
  await act(page, { kind: 'message.produce', topic, partition: 0, key: KEY, value: card, headers: { 'x-user-id': USER } });
  const text = await got;
  expect(text).toContain('"masked"');
  for (const clear of CLEAR) expect(text, `the tail holds ${clear}`).not.toContain(clear);
  expect(text).toContain('"size"');
});

test('the file of a selection holds the masked text, and the screen shows no clear one', async ({ page }) => {
  await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
  await expect(page.locator('li.message').first()).toBeVisible();
  await page.getByTestId('message-select').first().check();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('selection-export').click()]);
  const file = readFileSync(await download.path(), 'utf8');
  for (const clear of CLEAR) expect(file, `the file holds ${clear}`).not.toContain(clear);
  // The screen, unfolded, searched and copied.
  await page.locator('li.message').first().getByRole('button').first().click();
  const text = await page.locator('main').innerText();
  for (const clear of CLEAR) expect(text, `the screen holds ${clear}`).not.toContain(clear);
  await expect(page.getByTestId('raw-download')).toBeDisabled();
  await expect(page.getByTestId('messages-keyas-long')).toBeDisabled();
  await expect(page.getByTestId('schema-counts-masked')).toBeVisible();
});

test('an exempted account reads the clear text on the same outputs', async ({ page }) => {
  const text = await body(page, '/messages?partition=0&offset=0');
  for (const clear of [PAN, EMAIL, KEY, USER]) expect(text).toContain(clear);
  expect(JSON.parse(text).stats.schemas).toBeDefined();
  expect((await page.request.get(`${base}/messages/raw?partition=0&offset=0&part=value`)).status()).toBe(200);
  expect((await page.request.get(`${base}/messages?partition=0&offset=0&value_as=text`)).status()).toBe(200);
  expect(await body(page, '/messages/export?partition=0&offset=0')).toContain(PAN);
});
