import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { showColumns } from './frame-helpers';
import { crossingUrl, crossingTab } from './conso-helpers';

// The gestures on a group (lot B2a of the v29), as a person sees them. The cluster `gestes` is the preset gestes: billing-sink, three
// members on three machines, that no longer commits the 19th partition of orders; orders-archive, stopped and behind, is the group the
// forms are opened on. Nothing here confirms an action: the specs read the preview, which writes nothing.
const base = '/c/gestes';

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** What the form sends to ask for its preview: the next request to /actions/plan. */
async function planSent(page: Page, ask: () => Promise<void>): Promise<Record<string, unknown>> {
  const sent = page.waitForRequest((r) => r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST');
  await ask();
  return (await sent).postDataJSON() as Record<string, unknown>;
}

test.describe('relatif', () => {
  test('the relative target goes back or forward by messages, and says what it does', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    // Back by 5 messages: the direction chosen is the agreement to go back.
    await page.getByTestId('offsets-rel-n').fill('5');
    await expect(page.getByTestId('offsets-rel-say')).toContainText('recule de 5 messages');
    const back = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(back).toMatchObject({ kind: 'offsets.reset', group: 'orders-archive', to: 'shift:-5', force: true });
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
    // The group is stopped: nothing blocks, and the preview wrote nothing.
    await expect(page.getByTestId('action-blocker-group_active')).toHaveCount(0);

    // Forward: no force, and a preset fills the number.
    await page.getByTestId('offsets-rel-dir-forward').click();
    await page.getByTestId('offsets-rel-preset-10').click();
    await expect(page.getByTestId('offsets-rel-n')).toHaveValue('10');
    await expect(page.getByTestId('offsets-rel-say')).toContainText('ne les lira jamais');
    const forward = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(forward).toMatchObject({ kind: 'offsets.reset', to: 'shift:+10' });
    expect(forward.force).toBeUndefined();
  });

  test('"N minutes ago" is a date fixed when the preview is asked, and only goes back', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-unit-minutes').click();
    await expect(page.getByTestId('offsets-rel-n')).toBeVisible();
    await page.getByTestId('offsets-rel-preset-60').click();
    await expect(page.getByTestId('offsets-rel-say')).toContainText('premier message d’il y a 60 minutes');
    const before = Date.now();
    const sent = await planSent(page, () => page.getByTestId('action-preview-button').click());
    const at = Number(String(sent.to).replace('date:', ''));
    expect(String(sent.to)).toMatch(/^date:\d+$/);
    expect(Math.abs(before - at - 60 * 60_000)).toBeLessThan(60_000);
    expect(sent.force).toBe(true);
    // Going forward in minutes does not exist: the unit falls back to messages and the choice is gone.
    await page.getByTestId('offsets-rel-dir-forward').click();
    await expect(page.getByTestId('offsets-rel-unit-minutes')).toHaveCount(0);
    await expect(page.getByTestId('offsets-rel-unit-messages')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a number that is not a count of messages gives no preview', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-n').fill('0');
    await expect(page.getByTestId('action-preview-button')).toBeDisabled();
    await page.getByTestId('offsets-rel-n').fill('abc');
    await expect(page.getByTestId('action-preview-button')).toBeDisabled();
    await expect(page.getByTestId('offsets-rel-n')).toHaveAttribute('aria-invalid', 'true');
  });
});

test.describe('plan', () => {
  /** The reset form of orders-archive (stopped, behind on the 24 partitions of orders), on the relative target, asked to go back. */
  async function relative(page: Page, back: string) {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-n').fill(back);
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-table')).toBeVisible();
  }

  test('the plan is a table by partition, folded beyond 8 rows, with its summary and its bars', async ({ page }) => {
    await relative(page, '100');
    await expect(page.getByTestId('plan-table-summary')).toContainText('24 partitions');
    await expect(page.getByTestId('plan-table-summary')).toContainText('2 400 messages relus');
    await expect(page.getByTestId('plan-table-summary')).toContainText('0 message sauté');
    // Nothing to say about any row: the table keeps 4 and sums up the 20 others.
    await expect(page.getByTestId('plan-table-row')).toHaveCount(4);
    await expect(page.getByTestId('plan-table-rest')).toContainText('20 autres partitions');
    await expect(page.getByTestId('plan-table-rest')).toContainText('100 messages relus chacune');
    await page.getByTestId('plan-table-more').click();
    await expect(page.getByTestId('plan-table-row')).toHaveCount(24);
    const row = page.getByTestId('plan-table-row').first();
    expect(Number(await row.getAttribute('data-old')) - Number(await row.getAttribute('data-new'))).toBe(100);
    await page.getByTestId('plan-table-less').click();
    await expect(page.getByTestId('plan-table-row')).toHaveCount(4);
  });

  test('a step back longer than the log is brought to its start, and the row says so', async ({ page }) => {
    await relative(page, '999999999');
    await expect(page.getByTestId('plan-table-row')).toHaveCount(8);
    await expect(page.getByTestId('plan-table-mark').first()).toHaveAttribute('data-mark', 'bounded');
    await expect(page.getByTestId('plan-table-mark').first()).toContainText('ramené au début du log');
    await expect(page.getByTestId('plan-table-mark').first()).toContainText('relus sur 999 999 999 demandés');
  });

  test('going forward, the bars are on the side of the skipped messages', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-dir-forward').click();
    await page.getByTestId('offsets-rel-n').fill('10');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-table-summary')).toContainText('240 messages sautés');
    await expect(page.getByTestId('plan-table-summary')).toContainText('0 message relu');
    await expect(page.getByTestId('plan-table-count').first()).toContainText('10 messages sautés');
  });
});

test.describe('plan modifié', () => {
  const rowOf = (page: Page, partition: number) => page.locator(`[data-testid="plan-table-row"][data-partition="${partition}"]`);

  test('a new position typed by hand is kept in the plan, sent as a line of it, and can be restored', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-n').fill('100');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-table')).toBeVisible();
    await expect(page.getByTestId('action-preview-button')).toContainText('Actualiser l’aperçu');
    const proposed = Number(await rowOf(page, 3).getAttribute('data-new'));
    const mine = String(proposed - 7);
    await rowOf(page, 3).getByTestId('plan-table-input').fill(mine);
    await expect(rowOf(page, 3).getByTestId('plan-table-mark')).toContainText('modifié à la main');
    await expect(rowOf(page, 3).getByTestId('plan-table-revert')).toContainText(`rétablir ${new Intl.NumberFormat('fr-FR').format(proposed)}`);
    // The preview is to be made again, and the draft stays while it is.
    await expect(page.getByTestId('plan-table-stale')).toBeVisible();
    const sent = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(sent).toMatchObject({ kind: 'offsets.reset', to: 'shift:-100', positions: [{ topic: 'orders', partition: 3, offset: Number(mine) }] });
    await expect(page.getByTestId('plan-table-stale')).toHaveCount(0);
    await expect(rowOf(page, 3)).toHaveAttribute('data-new', mine);
    await expect(rowOf(page, 3).getByTestId('plan-table-input')).toHaveValue(mine);
    await expect(rowOf(page, 3).getByTestId('plan-table-revert')).toBeVisible();

    // Only the changed rows: the plan keeps that one and the others do not move.
    await page.getByTestId('plan-only-edited').check();
    const only = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(only).toMatchObject({ kind: 'offsets.reset', to: 'positions', positions: [{ partition: 3 }] });
    await expect(page.getByTestId('plan-table-summary')).toContainText('1 partition');
    await expect(page.getByTestId('plan-table-row')).toHaveCount(1);
    await page.getByTestId('plan-only-edited').uncheck();

    // Restored: the line goes back to what the plan proposed.
    await rowOf(page, 3).getByTestId('plan-table-revert').click();
    const back = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(back.positions).toBeUndefined();
    await expect(rowOf(page, 3)).toHaveAttribute('data-new', String(proposed));
    await expect(page.getByTestId('plan-only-edited')).toBeDisabled();
  });

  test('a position that is not a whole number gives no preview, and one past the end is a blocker that says which line', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-n').fill('100');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-table')).toBeVisible();
    const input = page.locator('[data-testid="plan-table-row"][data-partition="0"]').getByTestId('plan-table-input');
    await input.fill('12x');
    await expect(input).toHaveAttribute('aria-invalid', 'true');
    await expect(page.getByTestId('action-preview-button')).toBeDisabled();
    await input.fill('999999999999');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-blocker-offsets_refused')).toBeVisible();
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
  });

  test('the draft goes when the target changes', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-n').fill('100');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-table')).toBeVisible();
    await page.locator('[data-testid="plan-table-row"][data-partition="0"]').getByTestId('plan-table-input').fill('5');
    await page.getByTestId('offsets-rel-n').fill('200');
    await expect(page.getByTestId('plan-table')).toHaveCount(0);
    await page.getByTestId('action-preview-button').click();
    await expect(page.locator('[data-testid="plan-table-row"][data-partition="0"]').getByTestId('plan-table-mark')).toHaveCount(0);
  });
});

// The crossing of a group and a topic is the tab of the lag of the group, kept to that topic (0.59): a partition is chosen by the address, told
// in the column on the right, and its gestures are there; what blocks is in « Que faire ? ».
const lagOf = (cluster: string, group: string, topic: string, extra = '') => `/c/${cluster}/g/${group}?view=topics&q=${topic}${extra}`;
const sheetOf = (cluster: string, group: string, topic: string, partition: number) => lagOf(cluster, group, topic, `&lu=partition:${topic}/${partition}`);
const lagRows = (page: Page) => page.getByTestId('group-lag-row');

/** Chooses a partition and gives the position of the group on it, as the column says it. */
async function positionOf(page: Page, group: string, topic: string, partition: number): Promise<number> {
  await page.goto(sheetOf('gestes', group, topic, partition));
  const said = page.getByTestId('group-part-sheet-position');
  await expect(said).toHaveText(/\d/, { timeout: 30_000 });
  return Number((await said.innerText()).replace(/\D/g, ''));
}

/** Waits for the blocked partition to be said, then gives the button of its jump. */
async function blockedSkip(page: Page) {
  await expect(page.getByTestId('group-advice-blocked')).toBeVisible({ timeout: 90_000 });
  return page.getByTestId('group-advice-blocked-skip');
}

test.describe('sauter', () => {
  test('the blocking message is skipped from the verdict, alone, by N, or up to a message, and the button counts', async ({ page }) => {
    test.setTimeout(150_000);
    const commit = await positionOf(page, 'billing-sink', 'orders', 19);
    const skip = await blockedSkip(page);
    const asked = page.waitForRequest((r) => r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST');
    await skip.click();
    // The blocking message alone: shift:+1 on that one partition.
    expect((await asked).postDataJSON()).toMatchObject({ kind: 'offsets.skip', group: 'billing-sink', parts: [{ topic: 'orders', partitions: [19] }], to: 'shift:+1' });
    await expect(page.getByTestId('skip-where')).toContainText('Partition 19');
    await expect(page.getByTestId('skip-offsets-note')).toContainText('N compte des offsets');
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 1 message');
    // The group still has members: the plan is made, and says it cannot run.
    await expect(page.getByTestId('action-blocker-group_active')).toBeVisible();
    await expect(page.getByTestId('action-confirm')).toBeDisabled();

    // The first N from the blocking one.
    await page.getByTestId('skip-mode-first').click();
    const three = page.waitForRequest((r) => r.url().includes('/actions/plan') && r.postDataJSON()?.to === 'shift:+3');
    await page.getByTestId('skip-n').fill('3');
    await three;
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 3 messages');

    // Up to a message chosen, that one included.
    await page.getByTestId('skip-mode-until').click();
    const upto = page.waitForRequest((r) => r.url().includes('/actions/plan') && r.postDataJSON()?.to === 'positions');
    await page.getByTestId('skip-until').fill(String(commit + 4));
    expect((await upto).postDataJSON()).toMatchObject({ kind: 'offsets.skip', positions: [{ topic: 'orders', partition: 19, offset: commit + 4 }] });
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 5 messages');
    // Before where the group stands: no preview, the field says so.
    await page.getByTestId('skip-until').fill(String(commit - 1));
    await expect(page.getByTestId('skip-until')).toHaveAttribute('aria-invalid', 'true');
  });
});

test.describe('ruban', () => {
  test('the ribbon shows the messages around the blocking one, and a click or Previous and Next move the arrival', async ({ page }) => {
    test.setTimeout(150_000);
    const commit = await positionOf(page, 'billing-sink', 'orders', 19);
    const skip = await blockedSkip(page);
    const reads: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/topics/orders/messages?')) reads.push(r.url());
    });
    await skip.click();
    const msg = (o: number) => page.locator(`[data-testid="skip-msg"][data-offset="${o}"]`);
    // The panel opens and reads nothing: a reading of messages is made on a click, and says it goes to the journal.
    await expect(page.getByTestId('skip-ribbon-read')).toBeVisible();
    await expect(page.getByTestId('skip-ribbon-journal').first()).toContainText('journalisée');
    await page.waitForTimeout(1_200);
    expect(reads).toHaveLength(0);
    await expect(page.getByTestId('skip-msg')).toHaveCount(0);
    await page.getByTestId('skip-ribbon-read').click();
    await expect(msg(commit)).toBeVisible();
    // The reading is bare: no value, no header.
    expect(reads).toHaveLength(1);
    expect(reads[0]).toContain('bare=true');
    expect(reads[0]).toContain(`around=${commit}`);
    // Already processed: before the position, and not to be chosen. The blocking one is the first that is skipped.
    await expect(msg(commit - 1)).toBeDisabled();
    await expect(msg(commit - 1)).toContainText('dernier traité');
    await expect(msg(commit)).toContainText('bloquant présumé');
    await expect(msg(commit)).toHaveAttribute('data-skipped', 'true');
    await expect(msg(commit + 1)).toHaveAttribute('data-skipped', 'false');
    // A click on a message: up to it, included.
    const upto = page.waitForRequest((r) => r.url().includes('/actions/plan') && r.postDataJSON()?.to === 'positions');
    await msg(commit + 3).click();
    expect((await upto).postDataJSON()).toMatchObject({ positions: [{ partition: 19, offset: commit + 3 }] });
    await expect(msg(commit + 3)).toHaveAttribute('data-skipped', 'true');
    await expect(msg(commit + 4)).toHaveAttribute('data-skipped', 'false');
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 4 messages');
    // The window is read again only when the arrival leaves what is read, and once the typing is over: 3 then 30 is one reading, and 5 none.
    await page.getByTestId('skip-mode-first').click();
    await page.getByTestId('skip-n').fill('5');
    await page.waitForTimeout(1_000);
    expect(reads).toHaveLength(1);
    await page.getByTestId('skip-n').pressSequentially('0', { delay: 50 });
    await expect(msg(commit + 40)).toBeVisible();
    await page.waitForTimeout(1_000);
    expect(reads).toHaveLength(2);
    expect(reads[1]).toContain('bare=true');
    await page.getByTestId('skip-mode-until').click();
    await msg(commit + 3).click();
    await page.getByTestId('skip-prev').click();
    await expect(msg(commit + 3)).toHaveAttribute('data-skipped', 'false');
    await expect(msg(commit + 2)).toHaveAttribute('data-skipped', 'true');
    await page.getByTestId('skip-next').click();
    await expect(msg(commit + 3)).toHaveAttribute('data-skipped', 'true');
    // The two messages set apart, and their reading one link away, around the position, one before.
    await page.getByTestId('skip-pair').click();
    const href = (await page.getByTestId('skip-pair-read').getAttribute('href')) ?? '';
    expect(href).toContain(`around=${commit}`);
    expect(href).toContain('before=1');
    expect(href).toContain('after=0');
    expect(href).toContain('partition=19');
  });
});

test.describe('zone suspecte', () => {
  test('the zone follows how the group commits: shaded and read in one link, gone with a manual commit', async ({ page }) => {
    test.setTimeout(150_000);
    const commit = await positionOf(page, 'billing-sink', 'orders', 19);
    const skip = await blockedSkip(page);
    await skip.click();
    await page.getByTestId('skip-ribbon-read').click();
    // "I do not know" is where it starts: no hint of the rhythm, the cautious reading.
    await expect(page.getByTestId('skip-commit-unknown')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('skip-zone')).toContainText('500 messages');
    await expect(page.locator(`[data-testid="skip-msg"][data-offset="${commit + 2}"]`)).toHaveAttribute('data-suspect', 'true');
    await expect(page.locator(`[data-testid="skip-msg"][data-offset="${commit - 1}"]`)).toHaveAttribute('data-suspect', 'false');
    const href = (await page.getByTestId('skip-zone-read').getAttribute('href')) ?? '';
    expect(href).toContain(`around=${commit}`);
    expect(href).toContain('before=0');
    expect(href).toContain('after=499');
    // max.poll.records of the application.
    await page.getByTestId('skip-poll').fill('50');
    await expect(page.getByTestId('skip-zone')).toContainText('50 messages');
    expect((await page.getByTestId('skip-zone-read').getAttribute('href')) ?? '').toContain('after=49');
    // A manual commit: the position says what was processed, no zone.
    await page.getByTestId('skip-commit-manual').click();
    await expect(page.getByTestId('skip-zone')).toHaveCount(0);
    await expect(page.locator(`[data-testid="skip-msg"][data-suspect="true"]`)).toHaveCount(0);
    await expect(page.getByTestId('skip-poll')).toHaveCount(0);
  });
});

test.describe('lignes', () => {
  test('a row has the columns of the design, the position and lag curves, and the gestures, put forward on the partition designated', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(lagOf('gestes', 'billing-sink', 'orders', '&form=table'));
    // Since when it stands still is said in « Que faire ? ».
    await expect(page.getByTestId('group-advice-blocked')).toContainText('depuis', { timeout: 90_000 });
    await showColumns(page, 'group-lag-table', 'commit', 'end', 'last');
    await expect(page.getByTestId('group-lag-table').locator('thead th')).toContainText(['Partition', 'Membre', 'Position lue', 'Fin du log', 'Non lus', '24 h', 'Dernière avancée']);
    // Problems first: the partition that stands still is the first row, and says it does.
    const first = lagRows(page).first();
    await expect(first).toHaveAttribute('data-partition', '19');
    await expect(first).toHaveAttribute('data-stuck', 'true');
    await expect(first).toContainText('n’avance plus');
    // Its gestures are words, in the column once it is chosen; the position over time and the pace are there too.
    await first.locator('td').nth(1).click();
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-partition', '19');
    await expect(page.getByTestId('group-part-sheet-skip')).toContainText('Sauter');
    await expect(page.getByTestId('group-part-sheet-reset')).toContainText('Repositionner');
    await page.getByTestId('group-part-sheet-more').locator('summary').click();
    await expect(page.getByTestId('group-part-sheet-corridor')).toBeVisible();
    // A partition that stands still has no pace to draw; one that moves has it.
    await expect(page.getByTestId('group-part-sheet-advance')).toHaveCount(0);
    await page.locator('[data-testid="group-lag-row"][data-partition="2"]').locator('td').nth(1).click();
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-partition', '2');
    const more = page.getByTestId('group-part-sheet-more');
    if ((await more.getAttribute('open')) === null) await more.locator('summary').click();
    await expect(page.getByTestId('group-part-sheet-advance')).toBeVisible();
    await first.locator('td').nth(1).click();
    await expect(page.getByTestId('group-part-sheet')).toHaveAttribute('data-partition', '19');
    // The jump opens on that partition.
    await page.getByTestId('group-part-sheet-skip').click();
    await expect(page.getByTestId('skip-where')).toContainText('Partition 19');
    await page.getByTestId('action-cancel').click();
    // The repositioning opens on that partition alone.
    const asked = page.waitForRequest((r) => r.url().includes('/actions/plan') && r.postDataJSON()?.only !== undefined);
    await page.getByTestId('group-part-sheet-reset').click();
    await page.getByTestId('offsets-to-earliest').click();
    await page.getByTestId('action-preview-button').click();
    expect((await asked).postDataJSON()).toMatchObject({ kind: 'offsets.reset', group: 'billing-sink', only: [19] });
  });
});

test.describe('tri et repli', () => {
  test('the 24 partitions are under their value, the problem first, and fold under its head; the sort can be by partition', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(lagOf('gestes', 'billing-sink', 'orders', '&form=table&by=topic'));
    await expect(page.getByTestId('group-advice-blocked')).toBeVisible({ timeout: 90_000 });
    const rows = lagRows(page);
    await expect(rows).toHaveCount(24);
    await expect(rows.first()).toHaveAttribute('data-partition', '19');
    const table = page.getByTestId('group-lag-table');
    await expect(table.locator('th[data-head="lag"]')).toHaveAttribute('aria-sort', 'descending');
    await page.getByTestId('group-lag-sort-partition').click();
    const by = table.locator('th[data-head="partition"]');
    await expect(by).toHaveAttribute('aria-sort', /ascending|descending/);
    if ((await by.getAttribute('aria-sort')) === 'descending') await page.getByTestId('group-lag-sort-partition').click();
    await expect(rows.first()).toHaveAttribute('data-partition', '0');
    await expect(rows.last()).toHaveAttribute('data-partition', '23');
    await page.getByTestId('lag-table-fold').click();
    await expect(rows).toHaveCount(0);
    await page.getByTestId('lag-table-fold').click();
    await expect(rows).toHaveCount(24);
  });

  test('a topic of 6 partitions is not folded', async ({ page }) => {
    await page.goto(lagOf('gestes', 'billing-sink', 'orders.retry', '&form=table'));
    await expect(lagRows(page)).toHaveCount(6, { timeout: 30_000 });
    await expect(page.getByTestId('lag-table-more')).toHaveCount(0);
  });
});

test.describe('groupe actif', () => {
  test('a group with members is not repositioned: the way to follow, the members still there, and a button that waits for an empty group', async ({ page }) => {
    await page.goto(`${base}/g/billing-sink?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-earliest').click();
    await page.getByTestId('action-preview-button').click();
    const guide = page.getByTestId('active-guide');
    await expect(guide).toBeVisible();
    await expect(page.getByTestId('active-title')).toContainText('3 membres actifs');
    await expect(guide.locator('[data-testid="active-steps"] li')).toHaveCount(4);
    await expect(page.getByTestId('active-member')).toHaveCount(3);
    await expect(page.getByTestId('active-watch')).toContainText('Surveillé toutes les 5 s');
    await expect(page.getByTestId('active-age')).toBeVisible();
    // The collection still sees members: the button waits, and so does the run.
    await expect(page.getByTestId('active-recheck')).toBeDisabled();
    await expect(page.getByTestId('active-recheck')).toContainText('En attente d’un consumer group vide');
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
    // The guide is the one of the active group only.
    await page.getByTestId('action-cancel').click();
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-earliest').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect(page.getByTestId('active-guide')).toHaveCount(0);
  });
});

test.describe('refus et bilan', () => {
  /** The jump over one partition of orders-archive, opened from its detail. */
  async function jumpOn(page: Page, partition: number) {
    await page.goto(sheetOf('gestes', 'orders-archive', 'orders', partition));
    await page.getByTestId('group-part-sheet-skip').click({ timeout: 30_000 });
  }

  test('a jump that is run says what it did, in one sentence, with the journal and the reading around the new position', async ({ page }) => {
    const commit = await positionOf(page, 'orders-archive', 'orders', 3);
    await page.getByTestId('group-part-sheet-skip').click();
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 1 message');
    await page.getByTestId('action-confirm').click();
    const done = page.getByTestId('action-done');
    await expect(done).toContainText('1 message sauté');
    await expect(done).toContainText(`${new Intl.NumberFormat('fr-FR').format(commit)} → ${new Intl.NumberFormat('fr-FR').format(commit + 1)}`);
    await expect(done).toContainText('Voir au journal');
    const href = (await page.getByTestId('action-done-more').getAttribute('href')) ?? '';
    expect(href).toContain(`around=${commit + 1}`);
    expect(href).toContain('partition=3');
    await expect(page.getByTestId('action-done-more')).toContainText('Lire autour de');
  });

  test('a refusal of Kafka after the launch is said with its code, in words, and with the state that it leaves', async ({ page }) => {
    await page.route(/\/actions\/execute$/, (route) =>
      route.fulfill({ status: 502, contentType: 'application/json', body: JSON.stringify({ code: 'action_failed', error: 'commit offsets of group orders-archive: UNKNOWN_MEMBER_ID: The member id is not recognized.' }) }),
    );
    await jumpOn(page, 4);
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-kafka-refused')).toBeVisible();
    await expect(page.getByTestId('action-kafka-code')).toHaveText('UNKNOWN_MEMBER_ID');
    await expect(page.getByTestId('action-kafka-refused')).toContainText('Le consumer group n’est plus vide');
    await expect(page.getByTestId('action-kafka-state')).toContainText('Rien n’a été écrit');
  });

  test('the refusal of Koncierge itself, before anything is sent, is told apart from a stale preview', async ({ page }) => {
    await page.route(/\/actions\/execute$/, (route) => route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ code: 'plan_blocked', error: 'the plan is blocked' }) }));
    await jumpOn(page, 6);
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-stale')).toHaveAttribute('data-kind', 'blocked');
    await expect(page.getByTestId('action-stale')).toContainText('Rien n’a été envoyé à Kafka');
  });
});

test.describe('approbation et lecteur', () => {
  test('on a cluster that asks a second operator, the button submits and the chain shows where the request is', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'auteur');
    await page.goto(sheetOf('gestes-accord', 'orders-archive', 'orders', 2));
    await page.getByTestId('group-part-sheet-skip').click({ timeout: 30_000 });
    await expect(page.getByTestId('action-confirm')).toContainText('Soumettre pour approbation');
    await expect(page.getByTestId('approval-note')).toContainText('offsets');
    const chain = page.getByTestId('approval-chain');
    await expect(chain.locator('li')).toHaveCount(5);
    await expect(chain.locator('li.here')).toContainText('Soumis');
    await expect(chain.locator('li').nth(2)).toContainText('Accord d’un second opérateur');
    await expect(chain).toContainText('expire 24 h après la demande');
    // The preview is a preview: nothing is submitted here.
  });

  test('a reader sees the gestures off with a lock, and where to find who can do them', async ({ page }) => {
    test.setTimeout(120_000);
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto(`${base}/g/billing-sink?view=topics&lu=partition:orders/19`);
    const skip = page.getByTestId('group-part-sheet-skip');
    await expect(skip).toHaveAttribute('aria-disabled', 'true', { timeout: 90_000 });
    await expect(page.getByTestId('group-part-sheet-reset')).toHaveAttribute('aria-disabled', 'true');
    await skip.hover();
    await expect(page.getByRole('tooltip')).toContainText('ne fait que lire');
    await expect(page.getByRole('tooltip')).toContainText('rôle d’opérateur');
    // Nothing else opens a jump either.
    await expect(page.getByTestId('group-action-reset')).toHaveCount(0);
    await expect(page.getByTestId('group-advice-blocked-skip')).toHaveCount(0);
    await page.getByTestId('group-part-sheet-who').click();
    await expect(page).toHaveURL(/view=access/);
  });
});

test.describe('streams', () => {
  test('a Kafka Streams application is warned about, its command is prepared and never run, and the agreement is what lights the button', async ({ page }) => {
    await page.goto(`${base}/g/billing-aggregator?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-latest').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-blocker-streams_app')).toBeVisible();
    const warning = page.getByTestId('streams-warning');
    await expect(warning).toBeVisible();
    await expect(page.getByTestId('streams-title')).toContainText('application Kafka Streams');
    await expect(page.getByTestId('streams-internal').locator('li')).toHaveCount(2);
    await expect(page.getByTestId('streams-internal')).toContainText('billing-aggregator-totals-store-changelog');
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
    // The official command, with --dry-run, to copy: Koncierge runs nothing.
    await page.getByTestId('streams-command-toggle').click();
    const command = page.getByTestId('streams-command');
    await expect(command).toContainText('kafka-streams-application-reset --application-id billing-aggregator');
    await expect(command).toContainText('--to-latest --dry-run');
    // The agreement goes in the request, and the next preview no longer blocks.
    const sent = await planSent(page, async () => {
      await page.getByTestId('streams-agree').check();
      await page.getByTestId('action-preview-button').click();
    });
    expect(sent).toMatchObject({ kind: 'offsets.reset', group: 'billing-aggregator', streams: true });
    await expect(page.getByTestId('action-blocker-streams_app')).toHaveCount(0);
    await expect(page.getByTestId('action-warning-streams_app')).toBeVisible();
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
  });

  test('a jump on one partition of an application gives the command that reads the file of the plan, and the file', async ({ page }) => {
    await page.goto(`${base}/g/billing-aggregator?view=topics&lu=partition:orders.retry/2`);
    const position = page.getByTestId('group-part-sheet-position');
    await expect(position).toContainText(/\d/);
    const commit = Number((await position.locator('.v, dd').or(position).last().innerText()).replace(/\D/g, ''));
    await page.getByTestId('group-part-sheet-skip').click();
    await expect(page.getByTestId('action-blocker-streams_app')).toBeVisible();
    await page.getByTestId('streams-command-toggle').click();
    const command = page.getByTestId('streams-command');
    // The partial gesture is not "--to-latest": it reads the file, on the topics the application reads of its own (its internal topics are not in it).
    await expect(command).toContainText('--input-topics orders.retry \\');
    await expect(command).toContainText('--from-file billing-aggregator-reset.csv --dry-run');
    await expect(command).not.toContainText('repartition');
    await expect(command).not.toContainText('--to-');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('streams-file').click()]);
    expect(download.suggestedFilename()).toBe('billing-aggregator-reset.csv');
    const lines = readFileSync(await download.path(), 'utf8').trim().split('\n');
    // One line a partition of the topic, the jumped one moved by one, the others where the group stands.
    expect(lines).toHaveLength(6);
    expect(lines[2]).toBe(`orders.retry,2,${commit + 1}`);
    for (const l of lines) expect(l).toMatch(/^orders\.retry,\d+,\d+$/);

    // A whole gesture of the group keeps its own option, and the internal topic is not an input.
    await page.goto(`${base}/g/billing-aggregator?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-latest').click();
    await page.getByTestId('action-preview-button').click();
    await page.getByTestId('streams-command-toggle').click();
    await expect(page.getByTestId('streams-command')).toContainText('--input-topics orders.retry \\');
    await expect(page.getByTestId('streams-command')).toContainText('--to-latest --dry-run');
    await expect(page.getByTestId('streams-file')).toHaveCount(0);
  });

  test('a group that is no application has no warning', async ({ page }) => {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-earliest').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect(page.getByTestId('streams-warning')).toHaveCount(0);
  });
});

test.describe('plan de l’assistant', () => {
  async function token(page: Page): Promise<string> {
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const r = await page.request.post('/api/v1/me/tokens', { data: { name: `gestes ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    return (await r.json()).token;
  }
  async function plan(page: Page, bearer: string, name: string, args: Record<string, unknown>) {
    const r = await page.request.post('/mcp', {
      data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: { cluster: 'gestes', ...args } } },
      headers: { Authorization: `Bearer ${bearer}` },
    });
    const res = (await r.json()).result;
    expect(res.isError ?? false, res.content[0].text).toBe(false);
    const url = new URL(JSON.parse(res.content[0].text).link);
    return url.pathname + url.search;
  }

  test('a jump prepared by the assistant opens on the page of the group, on its partition, filled, and nothing ran', async ({ page }) => {
    const bearer = await token(page);
    const path = await plan(page, bearer, 'plan_group_skip', { group: 'orders-archive', topic: 'orders', partitions: [3], count: 2 });
    expect(path).toMatch(/^\/c\/gestes\/g\/orders-archive\?plan=/);
    await page.goto(path);
    // The jump opens on the page of the group itself.
    await expect(page).toHaveURL(/\/g\/orders-archive(\?|$)/);
    await expect(page.getByTestId('skip-where')).toContainText('Partition 3');
    await expect(page.getByTestId('skip-mode-first')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('skip-n')).toHaveValue('2');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.skip');
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 2 messages');
    // The plan leaves the address once opened.
    await expect(page).not.toHaveURL(/plan=/);
  });

  test('a relative reset prepared by the assistant opens the relative block, filled', async ({ page }) => {
    const bearer = await token(page);
    const path = await plan(page, bearer, 'plan_offsets_reset', { group: 'orders-archive', shift_messages: -50 });
    await page.goto(path);
    await expect(page.getByTestId('offsets-to-relative')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('offsets-rel-n')).toHaveValue('50');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
  });

  test('a plan of the assistant by partitions, or by positions, is opened as it is: the same request, never the end of the log or the whole group', async ({ page }) => {
    const bearer = await token(page);
    const asked: Record<string, unknown>[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST') asked.push(r.postDataJSON() as Record<string, unknown>);
    });
    // The partitions named, with a relative target: the scope is taken as the plan has it.
    await page.goto(await plan(page, bearer, 'plan_offsets_reset', { group: 'orders-archive', shift_messages: -5, parts: [{ topic: 'orders', partitions: [2, 1] }] }));
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
    await expect(page.getByTestId('offsets-fixed-scope')).toContainText('orders (1, 2)');
    expect(asked[0]).toMatchObject({ kind: 'offsets.reset', group: 'orders-archive', to: 'shift:-5', force: true, parts: [{ topic: 'orders', partitions: [1, 2] }] });
    expect(asked[0].topics).toBeUndefined();
    expect(asked[0].only).toBeUndefined();
    await expect(page.getByTestId('plan-table').locator('tbody tr')).toHaveCount(2);

    // Positions alone: only those partitions, to "positions", not "the end of the log".
    asked.length = 0;
    await page.goto(await plan(page, bearer, 'plan_offsets_reset', { group: 'orders-archive', positions: [{ topic: 'orders', partition: 3, offset: 9 }, { topic: 'orders', partition: 0, offset: 4 }] }));
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
    expect(asked[0]).toMatchObject({ to: 'positions', positions: [{ topic: 'orders', partition: 0, offset: 4 }, { topic: 'orders', partition: 3, offset: 9 }] });
    await expect(page.getByTestId('offsets-typed-only')).toContainText('2 positions');
    await expect(page.getByTestId('offsets-to-latest')).toHaveAttribute('aria-pressed', 'false');
    // Asked again, it is the same plan.
    const again = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(again).toMatchObject({ to: 'positions', positions: [{ partition: 0, offset: 4 }, { partition: 3, offset: 9 }] });

    // Positions over a target: they stay in the request after the plan came back.
    asked.length = 0;
    await page.goto(await plan(page, bearer, 'plan_offsets_reset', { group: 'orders-archive', to: 'earliest', positions: [{ topic: 'orders', partition: 1, offset: 12 }] }));
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
    expect(asked[0]).toMatchObject({ to: 'earliest', positions: [{ partition: 1, offset: 12 }] });
    const refreshed = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(refreshed).toMatchObject({ to: 'earliest', positions: [{ partition: 1, offset: 12 }] });
  });

  test('a plan that the form cannot show says so and prepares nothing in its place', async ({ page }) => {
    const bearer = await token(page);
    const asked: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST') asked.push(r.url());
    });
    // A topic that the group does not read: it would have been the whole group, or nothing.
    await page.goto(await plan(page, bearer, 'plan_offsets_reset', { group: 'orders-archive', to: 'latest', topics: ['payments'] }));
    await expect(page.getByTestId('offsets-seed-error')).toContainText('payments');
    await page.waitForTimeout(1_000);
    expect(asked).toHaveLength(0);
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
    // Partitions that the topic does not have.
    await page.goto(await plan(page, bearer, 'plan_offsets_reset', { group: 'orders-archive', to: 'latest', topics: ['orders'], partitions: [1, 99] }));
    await expect(page.getByTestId('offsets-seed-error')).toContainText('orders');
    await page.waitForTimeout(1_000);
    expect(asked).toHaveLength(0);
  });
});

test.describe('verdict', () => {
  const crossing = (topic: string) => crossingUrl('gestes', 'billing-sink', topic, 'tiles');
  const chosen = (group: string, topic: string, partition: number) => `${base}/g/${group}?view=topics&lu=partition:${topic}/${partition}`;

  test('the crossing designates the partition that the group no longer commits, with the date and what the others say', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto(chosen('billing-sink', 'orders', 19));
    // The advances are read from the stream, which needs the replay of the preset to have passed.
    const advice = page.getByTestId('group-advice-blocked');
    await expect(advice).toContainText('partition 19', { timeout: 90_000 });
    await expect(advice).toContainText('Arrêtée depuis');
    await expect(page.getByTestId('group-part-sheet-commit')).toContainText('n’avance plus');
    await expect(page.getByTestId('group-part-sheet-others')).toContainText('Les 23 autres partitions', { timeout: 30_000 });
    // The hypotheses that hold are not set aside.
    await expect(page.getByTestId('group-part-sheet-cause').locator('[data-code="stalled"]')).toHaveCount(0);
    // The API says the same, and no partition but the 19th stands still.
    const api = await (await page.request.get('/api/v1/clusters/gestes/groups/billing-sink/topics/orders')).json();
    expect(api.verdict).toMatchObject({ kind: 'blocked', partition: 19, blocked: 1 });
    const still = (api.positions as { partition: number; stalled_since?: number }[]).filter((p) => p.stalled_since !== undefined);
    expect(still.map((p) => p.partition)).toEqual([19]);
  });

  test('a group that is stopped gets no verdict and says why, never "no partition in cause"', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto(chosen('orders-archive', 'orders', 0));
    const why = page.getByTestId('group-part-sheet-noverdict');
    await expect(why).toContainText('Pas de verdict', { timeout: 90_000 });
    await expect(why).toContainText('ne lit rien');
    await expect(page.getByTestId('group-part-sheet')).not.toContainText('Aucune partition en cause');
    await expect(page.getByTestId('group-part-sheet-cause')).toHaveCount(0);
    const api = await (await page.request.get('/api/v1/clusters/gestes/groups/orders-archive/topics/orders')).json();
    expect(api.verdict).toMatchObject({ kind: 'unknown', reason: 'stopped' });
  });

  test('the headers of the curves follow the period of the band', async ({ page }) => {
    const header = (name: string) => page.getByTestId('group-lag-table').getByRole('columnheader', { name, exact: true });
    await page.goto(crossingUrl('gestes', 'orders-archive', 'orders', 'partitions'));
    await expect(header('24 h')).toBeVisible();
    await page.goto(crossingUrl('gestes', 'orders-archive', 'orders', 'partitions', { win: '6h' }));
    await expect(header('6 h')).toBeVisible();
    await page.goto(crossingUrl('gestes', 'orders-archive', 'orders', 'partitions', { win: '7d' }));
    await expect(header('7 j')).toBeVisible();
  });

  test('a topic where every partition moves says what it checked and set aside, and names no partition', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto(crossing('orders.retry'));
    const ruled = page.getByTestId('group-part-sheet-cause');
    await expect(ruled.locator('[data-code="stalled"]')).toContainText('Écarté : partition bloquée', { timeout: 90_000 });
    await expect(ruled).not.toContainText('undefined');
    await expect(page.getByTestId('group-part-sheet-others')).toHaveCount(0);
  });
});

test.describe('trouver le saut', () => {
  test('the page of the group says the blocked partition at its top, and its button opens the preview of the jump on it', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(`${base}/g/billing-sink`);
    const alert = page.getByTestId('group-advice-blocked');
    await expect(alert).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('group-advice-blocked')).toHaveCount(1);
    await expect(alert).toContainText(/la partition 19 de orders/);
    await expect(alert).toContainText(/Arrêtée depuis .+\. Retard\s: [\d\s]+\./);
    // The blocking messages are said before any other advice.
    await expect(page.locator('[data-testid^="group-advice-"]').first()).toHaveAttribute('data-testid', /^group-advice-blocked/);

    // The button opens the jump on partition 19, on the page of the group: the preview only, nothing is run.
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() === 'POST' && r.url().includes('/clusters/gestes/actions/')) writes.push(r.url());
    });
    const asked = page.waitForRequest((r) => r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST');
    await page.getByTestId('group-advice-blocked-skip').click();
    expect((await asked).postDataJSON()).toMatchObject({ kind: 'offsets.skip', group: 'billing-sink', parts: [{ topic: 'orders', partitions: [19] }] });
    await expect(page).toHaveURL((u) => u.pathname.endsWith('/g/billing-sink') && !u.searchParams.has('skip'));
    await expect(page.getByTestId('skip-where')).toContainText('Partition 19');
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
    expect(writes.filter((u) => !u.endsWith('/actions/plan'))).toEqual([]);
  });

  test('"see the crossing" opens the partitions, and a group with nothing blocked has no alert', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(`${base}/g/billing-sink`);
    const alert = page.getByTestId('group-advice-blocked');
    await expect(alert).toBeVisible({ timeout: 90_000 });
    await page.getByRole('link', { name: 'Retard', exact: true }).last().click();
    await expect(page).toHaveURL(/view=topics/);
    await expect(page.getByTestId('skip-where')).toHaveCount(0);
    await page.goto(`${base}/g/orders-archive`);
    await expect(page.getByTestId('state-pill')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('group-advice-blocked')).toHaveCount(0);
  });

  test('the partitions open the crossing of a blocked verdict, unless the address asks for another tab', async ({ page }) => {
    test.setTimeout(150_000);
    const at = (topic: string, view: string) => (u: URL) =>
      u.pathname.endsWith('/g/billing-sink') && u.searchParams.get('view') === view && u.searchParams.get('q') === topic && u.searchParams.get('lu') === `topic:${topic}`;
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page).toHaveURL(at('orders', 'topics'));
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'members'));
    await expect(page).toHaveURL(at('orders', 'members'));
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders.retry'));
    await expect(page).toHaveURL(at('orders.retry', 'topics'));
  });

  test('the tab chosen at the opening is not taken back: a click on the flow stays on the flow', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('group-advice-blocked')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-view-flow').click();
    // Flux is the opening tab of a group: its address carries no view.
    const onFlow = (u: URL) => !u.searchParams.has('view');
    await expect(page).toHaveURL(onFlow);
    await page.waitForTimeout(3000);
    await expect(page).toHaveURL(onFlow);
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page');
  });
});
