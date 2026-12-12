import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// v32, lot R0: what the form of the messages does with the addresses that place a reading. `banc` is `small`.
const GROUP = '/c/banc/t/orders?tab=messages&group=analytics';

const watchReads = (page: Page) => {
  const reads: string[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (/\/topics\/[^/]+\/messages$/.test(u.pathname)) reads.push(r.url());
  });
  return reads;
};

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.describe('the jump to where a group stopped', () => {
  test('reads at once when the link says no wait, even after a visit with wait=1 (the flow\'s link alone waits)', async ({ page }) => {
    const reads = watchReads(page);
    // The link of the flow: placed, nothing read.
    await page.goto(`${GROUP}&wait=1`);
    await expect(page).toHaveURL(/(around|offset)=/);
    await page.waitForTimeout(800);
    expect(reads).toEqual([]);
    await expect(page).toHaveURL(/wait=1/);
    // The other links to a group (its page, the problems) carry no `wait`: they read, and the address keeps none.
    await page.goto(GROUP);
    await expect(page.getByTestId('message-next')).toBeVisible();
    expect(reads.length).toBeGreaterThan(0);
    await expect(page).not.toHaveURL(/wait=/);
  });
});

test.describe('a duration back from now in the address (MSG-22)', () => {
  test('opened with a group, it places the form and neither jumps nor reads', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto(`${GROUP}&from=-PT15M`);
    await expect(page.getByTestId('messages-body-date')).toBeVisible();
    await expect(page.getByTestId('messages-span')).toContainText('15 minutes');
    await page.waitForTimeout(800);
    expect(reads).toEqual([]);
    const url = new URL(page.url());
    expect(url.searchParams.get('from')).toBe('-PT15M');
    expect(url.searchParams.has('partition')).toBe(false);
    expect(url.searchParams.has('around')).toBe(false);
    // The form's own export waits for a reading: the window is not one yet.
    await expect(page.getByTestId('messages-hint')).toBeVisible();
  });

  test('« Lire » counts it from now, writes the dates, and « Suivants » keeps that window', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto('/c/banc/t/clickstream?tab=messages&partition=all&from=-PT15M');
    await expect(page.getByTestId('messages-span')).toBeVisible();
    const before = Date.now();
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('messages-next')).toBeVisible();
    const from = Number(new URL(page.url()).searchParams.get('from'));
    expect(from).toBeGreaterThan(before - 900_000 - 2000);
    expect(from).toBeLessThan(Date.now() - 900_000 + 2000);
    expect(reads.length).toBe(1);
    // The request is absolute: the server is not asked a duration.
    expect(reads[0]).not.toContain('PT15M');
    await page.getByTestId('messages-next').click();
    await expect.poll(() => reads.length).toBe(2);
    expect(new URL(page.url()).searchParams.get('from')).toBe(String(from));
    expect(reads[1]).toContain(`from=${from}`);
  });

  test('touching the field « Du » replaces the duration', async ({ page }) => {
    await page.goto('/c/banc/t/clickstream?tab=messages&partition=0&from=-PT15M');
    await expect(page.getByTestId('messages-span')).toBeVisible();
    await page.getByTestId('messages-from').fill('2026-11-15T10:00:00');
    await expect(page.getByTestId('messages-span')).toHaveCount(0);
  });
});

test.describe('the « Aller à » box (ME-W2)', () => {
  const OPEN = '/c/banc/t/orders?tab=messages&partition=all&last=100';

  test('a partition and an offset: says what it understood, then fills the form and reads at « Lire » only', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto(OPEN);
    const before = page.url();
    await page.getByTestId('messages-jump-input').fill('1:5');
    await expect(page.getByTestId('messages-jump-says')).toContainText('autour de l’offset 5 de la partition 1');
    await page.waitForTimeout(500);
    expect(page.url()).toBe(before);
    expect(reads).toEqual([]);
    await page.getByTestId('messages-jump-read').click();
    await expect.poll(() => reads.length).toBe(1);
    const u = new URL(page.url());
    expect(u.searchParams.get('partition')).toBe('1');
    expect(u.searchParams.get('around')).toBe('5');
  });

  test('a bare offset takes the partition of the form; with none chosen on several it asks', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto(OPEN);
    await page.getByTestId('messages-jump-input').fill('1420850');
    await expect(page.getByTestId('messages-jump-problem')).toContainText('Sur quelle partition');
    await expect(page.getByTestId('messages-jump-read')).toBeDisabled();
    await page.getByTestId('messages-jump-input').press('Enter');
    await page.waitForTimeout(400);
    expect(reads).toEqual([]);
    await page.goto('/c/banc/t/orders?tab=messages&partition=0&offset=0');
    await page.getByTestId('messages-jump-input').fill('7');
    await expect(page.getByTestId('messages-jump-says')).toContainText('autour de l’offset 7 de la partition 0');
  });

  test('a partition that the topic does not have is refused, a date and a duration fill the dates, a text adds a block', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto(OPEN);
    const input = page.getByTestId('messages-jump-input');
    await input.fill('99:12');
    await expect(page.getByTestId('messages-jump-problem')).toContainText('La partition 99 n’existe pas');
    await input.fill('2026-11-15 10:30');
    await expect(page.getByTestId('messages-jump-says')).toContainText('à partir du');
    await page.getByTestId('messages-jump-read').click();
    await expect(page.getByTestId('messages-body-date')).toBeVisible();
    await expect.poll(() => new URL(page.url()).searchParams.has('from')).toBe(true);
    await page.goto(OPEN);
    reads.length = 0;
    await input.fill('15 min');
    await expect(page.getByTestId('messages-jump-says')).toContainText('15 minutes');
    await page.getByTestId('messages-jump-read').click();
    await expect.poll(() => reads.length).toBe(1);
    expect(reads[0]).not.toContain('PT15M');
    await page.goto(OPEN);
    await input.fill('paiement');
    await expect(page.getByTestId('messages-jump-says')).toContainText('contient « paiement »');
    await page.getByTestId('messages-jump-read').click();
    await expect.poll(() => new URL(page.url()).searchParams.get('value')).toBe('paiement');
  });
});
