import { test, expect } from '@playwright/test';
import { act, login } from './helpers';

// Data › Messages › Produire on `atelier`, with a topic of its own. Nothing is produced here.
const TOPIC = `produce059.${Date.now().toString(36)}`;
const on = (query = '') => `/c/atelier/messages?mode=produce${query && `&${query}`}`;

let seeded: Promise<void> | undefined;
test.beforeEach(async ({ page }) => {
  await login(page);
  seeded ??= act(page, { kind: 'topic.create', topic: TOPIC, partitions: 3, replication: 3 }).then(() => {});
  await seeded;
});

test('« Produire » is at the title: the sentence, the three steps, one message as a text beside its way', async ({ page }) => {
  await page.goto(on(`topic=${TOPIC}`));
  await expect(page.getByTestId('object-tabs').getByTestId('messages-mode-produce')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('messages-say-topic')).toContainText(TOPIC);
  await expect(page.getByTestId('messages-say-partition')).toContainText('celle de la clé');
  await expect(page.getByTestId('produce-step-write')).toHaveAttribute('aria-current', 'step');
  await expect(page.getByTestId('produce-value')).toBeVisible();
  await expect(page.getByTestId('produce-partition-2')).toBeVisible();
});

test('without a topic, the topics are offered', async ({ page }) => {
  await page.goto(on());
  await expect(page.getByTestId('messages-pick')).toBeVisible();
  await expect(page.getByTestId('produce-value')).toHaveCount(0);
});

test('the panels of the sentence: a chosen partition, the format of the value', async ({ page }) => {
  await page.goto(on(`topic=${TOPIC}`));
  await page.getByTestId('messages-say-partition').click();
  await page.getByTestId('produce-pick-1').click();
  await expect(page.getByTestId('messages-say-partition')).toContainText('partition 1');
  await expect(page.getByTestId('produce-partition-1')).toHaveAttribute('data-hits', '1');
  await page.getByTestId('messages-say-format').click();
  await page.getByTestId('produce-value-format-json').click();
  await expect(page.getByTestId('messages-say-format')).toContainText('JSON');
});
