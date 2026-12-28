import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { chooseHow, openPiece } from './messages-ask';

// The cost of a reading that asks for an exact key says which partition the key is on,
// with its reserve, and offers to read that partition only. `atelier` is `small`: its topic `clickstream` has 12 partitions.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const OPEN = '/c/atelier/t/clickstream?tab=messages';

/** Adds a condition « clé est » with the text (a new one each call), in the panel of « under which condition ». */
async function exactKey(page: Page, text: string) {
  const panel = await openPiece(page, 'where');
  if (await panel.getByTestId('messages-where-clear').isEnabled()) await panel.getByTestId('messages-where-and').click();
  await panel.getByTestId('messages-where-on-key').click();
  await panel.getByTestId('messages-where-op-eq').click();
  await panel.getByTestId('messages-where-value').fill(text);
}

/** The last 50, asked in the sentence. */
async function last50(page: Page) {
  const panel = await chooseHow(page, 'last');
  await panel.getByTestId('messages-count-50').click();
}

test('an exact key says its partition for a Java client and for librdkafka, with its reserve, and offers to read either partition only', async ({ page }) => {
  await page.goto(OPEN);
  await last50(page);
  await exactKey(page, 'client-004812'); // murmur2: 4, CRC32: 9, on 12 partitions
  const box = page.getByTestId('messages-where-key');
  await expect(box).toContainText('Cette clé est sur la partition 4 pour un client Java, 9 pour librdkafka (CRC32, à vérifier).');
  const asked = await (await page.request.get('/api/v1/clusters/atelier/topics/clickstream/messages/estimate?mode=last&last=50&partition=all&where=' + encodeURIComponent(JSON.stringify({ and: [{ on: 'key', op: 'eq', value: 'client-004812' }] })))).json();
  expect(asked.key_partition).toBe(4);
  expect(asked.key_partition_crc32).toBe(9);
  // The reserve is written with it, every time.
  await expect(page.getByTestId('messages-keypart-reserve')).toContainText('partitionneur par défaut');
  await expect(page.getByTestId('messages-keypart-reserve')).toContainText('un seul bloc « clé égale à »');
  await expect(page.getByTestId('messages-keypart-reserve')).toContainText('des partitions ajoutées depuis');
  await expect(page.getByTestId('messages-keypart-reserve')).toContainText('CRC32');
  // The cost speaks of brokers for every partition.
  await expect(page.getByTestId('messages-say-partitions')).toContainText('brokers');
  // A click chooses the partition, and the cost is then that of one partition (one broker).
  await page.getByTestId('messages-keypart-go-lib').click();
  await expect(page).toHaveURL(/partition=9(&|$)/);
  await expect(page.getByTestId('messages-keypart-go-lib')).toHaveCount(0);
  await expect(page.getByTestId('messages-cost')).toHaveAttribute('title', /1 broker/);
});

test('a key that both partitioners put on the same partition says one partition', async ({ page }) => {
  await page.goto(OPEN);
  await last50(page);
  await exactKey(page, 'client-000006'); // 6 and 6
  const box = page.getByTestId('messages-where-key');
  await expect(box).toContainText('Cette clé va en p6');
  await expect(box).not.toContainText('librdkafka (CRC32');
  await expect(page.getByTestId('messages-keypart-go-lib')).toHaveCount(0);
  await page.getByTestId('messages-where-key-only').click();
  await expect(page).toHaveURL(/partition=6(&|$)/);
  await expect(page.getByTestId('messages-cost')).toHaveAttribute('title', /1 broker/);
});

test('another block beside it, or a key read as something else, gives no partition', async ({ page }) => {
  await page.goto(OPEN);
  await last50(page);
  await exactKey(page, 'client-004812');
  await expect(page.getByTestId('messages-where-key')).toBeVisible();
  await exactKey(page, 'client-000001');
  await expect(page.getByTestId('messages-cost')).toBeVisible();
  await expect(page.getByTestId('messages-where-key')).toHaveCount(0);
  // The key read as a Long: the text typed is no longer what the partitioner hashes.
  await page.goto(`${OPEN}&key_as=long`);
  await last50(page);
  await exactKey(page, 'client-004812');
  await expect(page.getByTestId('messages-cost')).toBeVisible();
  await expect(page.getByTestId('messages-where-key')).toHaveCount(0);
});
