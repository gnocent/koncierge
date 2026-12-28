import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openPiece } from './messages-ask';
import { piece } from './messages-say';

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
    // The newest come first: the message the group reads next is the oldest of the reading, a button brings it into the list.
    const next = page.getByTestId('messages-next-of-group');
    await expect(next).toContainText('analytics');
    await next.click();
    await expect(page.getByTestId('message-next')).toBeVisible();
    expect(reads.length).toBeGreaterThan(0);
    await expect(page).not.toHaveURL(/wait=/);
  });
});

test.describe('a duration back from now in the address (MSG-22)', () => {
  test('opened with a group, it places the form and neither jumps nor reads', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto(`${GROUP}&from=-PT15M`);
    await expect(piece(page, 'what')).toContainText('depuis');
    await openPiece(page, 'what');
    await expect(page.getByTestId('messages-how-date')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('messages-span')).toContainText('15 minutes');
    await page.waitForTimeout(800);
    expect(reads).toEqual([]);
    const url = new URL(page.url());
    expect(url.searchParams.get('from')).toBe('-PT15M');
    expect(url.searchParams.has('partition')).toBe(false);
    expect(url.searchParams.has('around')).toBe(false);
    // The export waits for a reading: the window is not one yet.
    await expect(page.getByTestId('messages-read')).toBeEnabled();
    await expect(page.getByTestId('messages-export')).toHaveCount(0);
  });

  test('« Lire » counts it from now, writes the dates, and « Suivants » keeps that window', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto('/c/banc/t/clickstream?tab=messages&partition=all&from=-PT15M');
    await openPiece(page, 'what');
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
    await openPiece(page, 'what');
    await expect(page.getByTestId('messages-span')).toBeVisible();
    await page.getByTestId('messages-from').fill('2026-11-15T10:00:00');
    await expect(page.getByTestId('messages-span')).toHaveCount(0);
  });
});

test.describe('the « Aller à » box (ME-W2)', () => {
  const OPEN = '/c/banc/t/orders?tab=messages&partition=all&last=100';
  const param = (page: Page, name: string) => new URL(page.url()).searchParams.get(name);

  test('a partition and an offset: fills the sentence, which says what it understood, and reads at « Lire » only', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto(OPEN);
    await openPiece(page, 'what');
    const before = page.url();
    await page.getByTestId('messages-jump-input').fill('1:5');
    await page.waitForTimeout(500);
    expect(page.url()).toBe(before);
    await page.getByTestId('messages-jump-input').press('Enter');
    await expect(piece(page, 'what')).toContainText('autour de l’offset 5');
    await expect(piece(page, 'partitions')).toContainText('p1');
    expect(param(page, 'partition')).toBe('1');
    expect(param(page, 'around')).toBe('5');
    await page.waitForTimeout(500);
    expect(reads).toEqual([]);
    await page.getByTestId('messages-read').click();
    await expect.poll(() => reads.length).toBe(1);
  });

  test('a bare offset takes the partition of the form; with none chosen on several it asks', async ({ page }) => {
    const reads = watchReads(page);
    await page.goto(OPEN);
    await openPiece(page, 'what');
    const before = page.url();
    await page.getByTestId('messages-jump-input').fill('1420850');
    await expect(page.getByTestId('messages-jump-problem')).toContainText('Sur quelle partition');
    await page.getByTestId('messages-jump-input').press('Enter');
    await page.waitForTimeout(400);
    expect(page.url()).toBe(before);
    expect(reads).toEqual([]);
    await page.goto('/c/banc/t/orders?tab=messages&partition=0&offset=0');
    await openPiece(page, 'what');
    await page.getByTestId('messages-jump-input').fill('7');
    await page.getByTestId('messages-jump-input').press('Enter');
    await expect(piece(page, 'what')).toContainText('autour de l’offset 7');
    expect(param(page, 'partition')).toBe('0');
    expect(param(page, 'around')).toBe('7');
  });

  test('a partition that the topic does not have is refused, a date and a duration fill the dates, a text adds a block', async ({ page }) => {
    const reads = watchReads(page);
    const input = page.getByTestId('messages-jump-input');
    const open = async () => {
      await page.goto(OPEN);
      await openPiece(page, 'what');
    };
    await open();
    await input.fill('99:12');
    await expect(page.getByTestId('messages-jump-problem')).toContainText('La partition 99 n’existe pas');
    await input.fill('2026-11-15 10:30');
    await input.press('Enter');
    await expect(page.getByTestId('messages-how-date')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('messages-from')).toHaveValue(/^2026-11-15T10:30/);
    await expect(piece(page, 'what')).toContainText('depuis');
    expect(param(page, 'from')).not.toBeNull();
    await open();
    reads.length = 0;
    await input.fill('15 min');
    await input.press('Enter');
    await expect(page.getByTestId('messages-span')).toContainText('15 minutes');
    expect(reads).toEqual([]);
    await page.getByTestId('messages-read').click();
    await expect.poll(() => reads.length).toBe(1);
    expect(reads[0]).not.toContain('PT15M');
    await open();
    await input.fill('paiement');
    await input.press('Enter');
    await expect.poll(() => param(page, 'value')).toBe('paiement');
    await expect(piece(page, 'where')).toContainText('paiement');
  });
});
