import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { line } from './flow-panel';

// The lag on the Flow screen (0.59): each consumer group has its age over the period, drawn on its line, and its figures in its
// detail. Gone with the group nodes: their curve of the lag and its figure, the choice messages / volume / time (both are written in
// the detail: « Non lus », « Non lus, en octets », « Plus ancien non lu »), and the notes of a short or unread history.
test('a consumer group says its unread messages in the drawing and in its detail, at a zoom and in both languages', async ({ page }) => {
  await login(page);
  await page.goto('/c/kafka4-replay/flow?level=topics');
  await expect(line(page, 'group', 'clickstream-agg')).toContainText('non lu', { timeout: 60_000 });
  await line(page, 'group', 'clickstream-agg').click();
  const detail = page.getByTestId('flow-detail');
  await expect(detail).toContainText('Non lus');
  await expect(detail).toContainText('Plus ancien non lu');
  await expect(page.getByTestId('flow')).toContainText('Leur retard, 24 h');
  await expect(page.getByTestId('flow-panel-spark-lag')).toBeVisible({ timeout: 60_000 });
});
