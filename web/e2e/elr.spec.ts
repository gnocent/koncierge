import { test, expect } from '@playwright/test';
import { issue, login } from './helpers';
import { problems } from './physique-helpers';

// The eligible leader replicas (ELR, KIP-966) of Kafka 4.x, on the preset kafka4: the topic
// prod.paiements.ordres-v2 (min ISR 2) has its five partitions in the five states of the mock-up.
// A Kafka that has no ELR, and a topic in good health, show none of it.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const ordres = '/c/kafka4/t/prod.paiements.ordres-v2?tab=partitions';

test('the partitions of a topic in trouble say their ELR in their detail, and one sentence each in the table', async ({ page }) => {
  // The ELR of each partition: its brokers, a dash when empty, the last known when it is.
  const elr = ['–', '2', '2 et 3', '(dernier ELR connu : 1)', '3'];
  for (const [p, said] of elr.entries()) {
    await page.goto(`${ordres}&lu=partition:${p}`);
    await expect(page.getByTestId(`partition-detail-${p}`)).toContainText('ELR');
    await expect(page.getByTestId(`partition-elr-${p}`)).toHaveText(said);
  }
  // The sentences.
  await page.goto(`${ordres}&form=table`);
  await expect(page.getByTestId('partition-row-0')).toBeVisible();
  await expect(page.getByTestId('partition-say-0')).toHaveCount(0);
  await expect(page.getByTestId('partition-say-1')).toHaveText('sous le min ISR ; le broker 2 peut reprendre sans perte, sauf après un arrêt brutal');
  await expect(page.getByTestId('partition-say-2')).toHaveText('hors ligne ; le retour de 2 ou 3 la rouvrira sans élection non propre (ELR), sauf après un arrêt brutal');
  await expect(page.getByTestId('partition-say-3')).toHaveText('hors ligne ; seul le broker 1 (dernier ELR connu) ou une élection non propre peut la rouvrir');
  await expect(page.getByTestId('partition-say-4')).toHaveText('hors ligne ; le retour de 3 la rouvrira sans élection non propre (ELR), sauf après un arrêt brutal');
  // Only the last one, with no ELR left, is hard.
  await expect(page.getByTestId('partition-say-3')).toHaveClass(/hard/);
  await expect(page.getByTestId('partition-say-2')).not.toHaveClass(/hard/);
});

test('the ELR are absent from a healthy topic and from a cluster that has no ELR', async ({ page }) => {
  const none = async (path: string) => {
    await page.goto(`${path}?tab=partitions&lu=partition:0`);
    await expect(page.getByTestId('partition-detail-0')).toBeVisible();
    await expect(page.getByTestId('partition-elr-0')).toHaveCount(0);
    await page.goto(`${path}?tab=partitions&form=table`);
    await expect(page.getByTestId('partition-row-0')).toBeVisible();
    await expect(page.locator('[data-testid^="partition-say-"]')).toHaveCount(0);
  };
  // A healthy topic of the same cluster: its ELR is not read.
  await none('/c/kafka4/t/orders');
  // A cluster of Kafka 3.9 (no feature): nothing of it.
  await page.goto('/c/banc');
  const topics = await (await page.request.get('/api/v1/clusters/banc/topics')).json();
  const name = (topics.items ?? topics.topics ?? topics)[0]?.name as string;
  await none(`/c/banc/t/${encodeURIComponent(name)}`);
});

test('the problems of the map add a line on what resumes without loss', async ({ page }) => {
  await page.goto('/c/kafka4');
  const panel = page.getByTestId('issues-panel');
  await problems(page, 'partitions_offline');
  await issue(page, 'partitions_offline').click();
  await expect(panel).toContainText('3 partitions hors ligne, dont 2 peuvent reprendre au retour des brokers 2 ou 3 (ELR)');
  await expect(panel).toContainText('1 ne peut être rouverte que par son dernier leader connu ou une élection non propre');
  await problems(page, 'under_min_isr');
  await issue(page, 'under_min_isr').click();
  await expect(panel).toContainText('1 partition sous min ISR, dont 1 peut reprendre au retour du broker 2 (ELR)');
});

test('a cluster without ELR has the cards it had', async ({ page }) => {
  await page.goto('/c/demo');
  await problems(page);
  const panel = page.getByTestId('issues-panel');
  // A problem says its figures once taken: take each of them.
  const all = panel.locator('button[data-testid^="issue-"][aria-pressed]');
  await expect(all.first()).toBeAttached();
  for (let i = 0; i < (await all.count()); i++) {
    if (!(await all.nth(i).isVisible())) await page.getByTestId('issues-lesser').click();
    await all.nth(i).click();
    await expect(all.nth(i)).toHaveAttribute('aria-pressed', 'true');
    await expect(panel).not.toContainText('(ELR)');
  }
});
