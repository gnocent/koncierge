import { test, expect } from '@playwright/test';
import { issue, login } from './helpers';

// The eligible leader replicas (ELR, KIP-966) of Kafka 4.x, on the preset kafka4: the topic
// prod.paiements.ordres-v2 (min ISR 2) has its five partitions in the five states of the mock-up.
// A Kafka that has no ELR, and a topic in good health, show none of it.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const ordres = '/c/kafka4/t/prod.paiements.ordres-v2?tab=partitions&view=table';

test('the grid of placement of a topic in trouble has the legend of the ELR, the table has its own', async ({ page }) => {
  await page.goto('/c/kafka4/t/prod.paiements.ordres-v2?tab=partitions');
  await expect(page.getByTestId('topic-grid')).toBeVisible();
  await expect(page.getByTestId('legend-elr')).toBeVisible();
  await expect(page.getByTestId('table-legend-elr')).toHaveCount(0);
  await page.goto('/c/banc');
  const topics = await (await page.request.get('/api/v1/clusters/banc/topics')).json();
  const name = (topics.items ?? topics.topics ?? topics)[0]?.name as string;
  await page.goto(`/c/banc/t/${encodeURIComponent(name)}?tab=partitions`);
  await expect(page.getByTestId('topic-grid')).toBeVisible();
  await expect(page.getByTestId('legend-elr')).toHaveCount(0);
});

test('the partitions of a topic in trouble have a column ELR, a tint and one sentence each', async ({ page }) => {
  await page.goto(ordres);
  await expect(page.getByTestId('partitions-elr-head')).toContainText('ELR');
  await expect(page.getByTestId('table-legend-elr')).toBeVisible();
  // The ELR of each partition: its brokers, a dash when empty, the last known when it is.
  await expect(page.getByTestId('partition-elr-0')).toHaveText('—');
  await expect(page.getByTestId('partition-elr-1')).toHaveText('2');
  await expect(page.getByTestId('partition-elr-2')).toHaveText('2, 3');
  await expect(page.getByTestId('partition-elr-3')).toContainText('—');
  await expect(page.getByTestId('partition-elr-3')).toContainText('(dernier ELR connu : 1)');
  await expect(page.getByTestId('partition-elr-4')).toHaveText('3');
  // The sentences.
  await expect(page.getByTestId('partition-say-0')).toHaveText('');
  await expect(page.getByTestId('partition-say-1')).toHaveText('sous le min ISR ; le broker 2 peut reprendre sans perte, sauf après un arrêt brutal');
  await expect(page.getByTestId('partition-say-2')).toHaveText('hors ligne ; le retour de 2 ou 3 la rouvrira sans élection non propre (ELR), sauf après un arrêt brutal');
  await expect(page.getByTestId('partition-say-3')).toHaveText('hors ligne ; seul le broker 1 (dernier ELR connu) ou une élection non propre peut la rouvrir');
  await expect(page.getByTestId('partition-say-4')).toHaveText('hors ligne ; le retour de 3 la rouvrira sans élection non propre (ELR), sauf après un arrêt brutal');
  // Only the last one, with no ELR left, is hard.
  await expect(page.getByTestId('partition-say-3')).toHaveClass(/hard/);
  await expect(page.getByTestId('partition-say-2')).not.toHaveClass(/hard/);
  // A replica in the ELR has its own tint, neither in the ISR nor out of it.
  const row1 = page.getByTestId('partition-row-1');
  await expect(row1.locator('[data-broker="1"]')).toHaveAttribute('data-role', 'leader');
  await expect(row1.locator('[data-broker="2"]')).toHaveAttribute('data-role', 'elr');
  await expect(row1.locator('[data-broker="3"]')).toHaveAttribute('data-role', 'out_of_isr');
  const row2 = page.getByTestId('partition-row-2');
  await expect(row2.locator('[data-role="elr"]')).toHaveCount(2);
  await expect(page.getByTestId('partition-row-3').locator('[data-role="elr"]')).toHaveCount(0);
});

test('the ELR column is absent from a healthy topic and from a cluster that has no ELR', async ({ page }) => {
  // A healthy topic of the same cluster: its ELR is not read.
  await page.goto('/c/kafka4/t/orders?tab=partitions&view=table');
  await expect(page.getByTestId('topic-partitions')).toBeVisible();
  await expect(page.getByTestId('partitions-elr-head')).toHaveCount(0);
  await expect(page.getByTestId('table-legend-elr')).toHaveCount(0);
  await expect(page.locator('[data-testid^="partition-say-"]')).toHaveCount(0);
  await expect(page.locator('[data-role="elr"]')).toHaveCount(0);
  // A cluster of Kafka 3.9 (no feature): nothing of it.
  await page.goto('/c/banc');
  const topics = await (await page.request.get('/api/v1/clusters/banc/topics')).json();
  const name = (topics.items ?? topics.topics ?? topics)[0]?.name as string;
  await page.goto(`/c/banc/t/${encodeURIComponent(name)}?tab=partitions&view=table`);
  await expect(page.getByTestId('topic-partitions')).toBeVisible();
  await expect(page.getByTestId('partitions-elr-head')).toHaveCount(0);
  await expect(page.getByTestId('table-legend-elr')).toHaveCount(0);
});

test('the cards of the home page add a line on what resumes without loss', async ({ page }) => {
  await page.goto('/c/kafka4');
  const offline = issue(page, 'partitions_offline');
  await expect(offline).toContainText('3 partitions hors ligne, dont 2 peuvent reprendre au retour des brokers 2 ou 3 (ELR)');
  await expect(offline).toContainText('1 ne peut être rouverte que par son dernier leader connu ou une élection non propre');
  await expect(issue(page, 'under_min_isr')).toContainText('1 partition sous min ISR, dont 1 peut reprendre au retour du broker 2 (ELR)');
});

test('a cluster without ELR has the cards it had', async ({ page }) => {
  await page.goto('/c/demo');
  await expect(page.getByTestId('issues-panel')).not.toContainText('(ELR)');
});
