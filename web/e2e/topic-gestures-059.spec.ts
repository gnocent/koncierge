import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The gestures of the redrawn tabs of a topic (0.59) keep their scope: a rebalance asked from a topic is of that topic alone.
// `split31` is open to actions with no approval, and this topic of it breaks the rule of the racks.
const TOPIC = 'hors-regle.demandes';

test('« Rééquilibrer » from the Partitions tab is of the topic alone, and says so', async ({ page }) => {
  await login(page);
  await page.goto(`/c/split31/t/${TOPIC}?tab=partitions`);
  await page.getByTestId('dist-rebalance-action').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await expect(page.getByTestId('scope-pick-topics')).toBeVisible();
  await expect(page.getByTestId(`scope-topic-${TOPIC}`)).toBeVisible();
  const sent = page.waitForRequest((r) => r.method() === 'POST' && (r.postData() ?? '').includes('placement.rebalance'));
  await page.getByTestId('action-preview-button').click();
  expect((await sent).postDataJSON().within).toEqual({ topics: [TOPIC] });
});
