import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';

// The masking method hash (serve.sh: the rule pii-email-hash on the topics `hashed.*`, with its key file): `admin` reads a
// fingerprint of the e-mail, the same one for the same address in two topics, `dpo` (exempted) the address. The topics are made
// here, on `atelier`, so that no other spec sees them.
const stamp = Date.now().toString(36);
const first = `hashed.${stamp}.a`;
const second = `hashed.${stamp}.b`;
const api = (topic: string, query = '') => `/api/v1/clusters/atelier/topics/${topic}/messages?partition=0&offset=0&limit=10${query}`;
const fingerprint = /^h:[0-9a-f]{16}$/;

const EMAIL = 'jean.dupont@exemple.fr';
const order = (id: string, email: string) => JSON.stringify({ id, customer: { email, name: 'Jean Dupont' } });

let seeded: Promise<void> | undefined;

async function seed(page: Page) {
  for (const topic of [first, second]) await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: first, partition: 0, key: 'o-1', value: order('o-1', EMAIL) });
  await act(page, { kind: 'message.produce', topic: first, partition: 0, key: 'o-2', value: order('o-2', 'm.smith@example.org') });
  await act(page, { kind: 'message.produce', topic: first, partition: 0, key: 'o-3', value: order('o-3', EMAIL) });
  await act(page, { kind: 'message.produce', topic: second, partition: 0, key: 'i-9', value: order('i-9', EMAIL) });
}

test.beforeEach(async ({ page }) => {
  await login(page, test.info().title.startsWith('an exempted') ? 'dpo' : 'admin');
  seeded ??= seed(page);
  await seeded;
});

const emailOf = async (page: Page, topic: string, i: number) => {
  const item = (await (await page.request.get(api(topic))).json()).items[i];
  return { item, email: JSON.parse(item.value.text).customer.email as string };
};

test('the same address gives the same fingerprint in two messages and in two topics, and the clear text is nowhere', async ({ page }) => {
  const body = await (await page.request.get(api(first))).text();
  expect(body).not.toContain(EMAIL);
  expect(body).not.toContain('m.smith');
  const a = await emailOf(page, first, 0);
  const b = await emailOf(page, first, 1);
  const c = await emailOf(page, first, 2);
  const other = await emailOf(page, second, 0);
  expect(a.email).toMatch(fingerprint);
  expect(c.email).toBe(a.email);
  expect(other.email).toBe(a.email);
  expect(b.email).toMatch(fingerprint);
  expect(b.email).not.toBe(a.email);
  expect(a.item.masked).toEqual([expect.objectContaining({ path: 'value.customer.email', method: 'hash', rule: 'pii-email-hash', category: 'PII' })]);

  // The filter on the value finds the messages by their fingerprint, not by the address.
  const found = await (await page.request.get(api(first, `&value=${encodeURIComponent(a.email)}`))).json();
  expect(found.items.map((m: { offset: number }) => m.offset)).toEqual([0, 2]);
  const clear = await (await page.request.get(api(first, `&value=${encodeURIComponent(EMAIL)}`))).json();
  expect(clear.items).toHaveLength(0);

  // On the screen: the fingerprint is the marked field, the tooltip names the method.
  await page.goto(`/c/atelier/t/${first}?tab=messages&partition=0&offset=0`);
  const line = (offset: number) => page.getByTestId(`message-row-0-${offset}`);
  await expect(line(2)).toBeVisible();
  await expect(line(0).getByTestId('masked-field')).toHaveText(a.email);
  await expect(line(2).getByTestId('masked-field')).toHaveText(a.email);
  await line(0).click();
  const detail = page.getByTestId('message-detail');
  await expect(detail.getByTestId('message-partition')).toHaveText('offset 0');
  await detail.getByTestId('message-json').getByTestId('masked-field').hover();
  await expect(page.locator('#tip-bubble')).toHaveText('masqué : hash, règle pii-email-hash, catégorie PII');
  await page.screenshot({ path: 'test-results/masking-hash/messages.png' });
});

test('the Masking tab lists the rule with the method hash', async ({ page }) => {
  await page.goto(`/c/atelier/t/${first}?tab=masking`);
  await page.getByTestId('masking-view-table').click();
  await expect(page.getByTestId('masking-rule')).toHaveCount(1);
  const row = page.getByTestId('masking-rule');
  await expect(row).toContainText('value.customer.email');
  await expect(row).toContainText('hash');
  await expect(row).toContainText('PII');
  await expect(row).toContainText('pii-email-hash');
  await expect(row).toContainText('hashed.*');
  await expect(page.getByTestId('topic-tab-masking').getByTestId('masking-count')).toHaveText('1');
  await page.screenshot({ path: 'test-results/masking-hash/tab.png' });
});

test('an exempted account reads the address, not the fingerprint', async ({ page }) => {
  const a = await emailOf(page, first, 0);
  expect(a.email).toBe(EMAIL);
  expect(a.item.masked).toBeUndefined();
  await page.goto(`/c/atelier/t/${first}?tab=messages&partition=0&offset=0`);
  await expect(page.getByTestId('message-row-0-2')).toBeVisible();
  await expect(page.getByTestId('masked-field')).toHaveCount(0);
});
