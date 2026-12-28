import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The proof that opening is not reading, v29 (C1): a topic opened, an address that carries a partition alone, dates, a filter, « Toutes »,
// the last ones or a follow fills the form and nothing else. No reading, no export, no tail is asked of the server, and none is written to the
// journal of audit: it is where the cost of a reading is told (an estimate), which reads nothing. `banc` is `small`.
test('opening a topic, in any of these ways, asks no reading and writes nothing to the audit trail', async ({ page }) => {
  await login(page);
  const reads: string[] = [];
  page.on('request', (r) => {
    if (/\/topics\/[^/]+\/(messages\?|messages\/export|tail)/.test(r.url())) reads.push(r.url());
  });
  const journalled = async () => {
    const entries = (await (await page.request.get('/api/v1/audit?cluster=banc&limit=500')).json()) as { action: string }[] | null;
    return (entries ?? []).filter((e) => /^messages\.(read|tail|export)/.test(e.action)).length;
  };
  const before = await journalled();

  const now = Date.now();
  const base = '/c/banc/t/clickstream?tab=messages';
  for (const query of [
    '',
    '&partition=3',
    `&partition=3&from=${now - 3_600_000}&until=${now}`,
    '&partition=3&value=a',
    `&partition=3&offset=0&value=a`,
    '&partition=all',
    '&partition=all&last=100',
    `&partition=all&from=${now - 3_600_000}`,
    '&tail=1&partition=3',
    '&tail=1',
    `&where=${encodeURIComponent(JSON.stringify({ and: [{ on: 'key', op: 'eq', value: 'x' }] }))}`,
  ]) {
    await page.goto(base + query);
    const say = page.getByTestId('messages-say');
    await expect(say).toBeVisible();
    // The cost is told: the estimate is asked, and that is all.
    await expect(say).toContainText('au plus');
    await expect(page.getByTestId('messages-top-verdict')).toContainText('Rien n’est lu');
    await page.waitForTimeout(400);
    expect(reads, query || 'no query').toEqual([]);
  }
  expect(await journalled()).toBe(before);
});
