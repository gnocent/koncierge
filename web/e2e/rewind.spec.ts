import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { eventsList } from './exploitation-helpers';
import { view } from './frame-helpers';

// The positions that go back and the positions past the end, in the journal and on the page of a group (v16, point
// C1.3). The cluster `rewind` plays the stream of __consumer_offsets over the preset of the same name: 20 s after the start
// commandes-notifications is put back by 200,000 messages on each of its 6 partitions, from outside Koncierge, and 25 s after
// audit-archivage commits a million messages past the end of its only partition. The spec itself resets `relance`, a group
// without members, through Koncierge: its audit entry is what the line of the journal links to.

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Ev {
  type: string;
  subject: string;
  severity: string;
  details: Record<string, unknown>;
}

const journal = async (page: Page, type: string): Promise<Ev[]> => {
  const now = Date.now();
  const r = await page.request.get(`/api/v1/clusters/rewind/events?from=${now - 3_600_000}&to=${now}&types=${type}&limit=50`);
  return r.ok() ? (((await r.json()).items ?? []) as Ev[]) : [];
};

/** A reset of the positions of `relance` run by Koncierge: the plan, then its execution. */
async function resetByKoncierge(page: Page) {
  const body = { kind: 'offsets.reset', group: 'relance', to: 'earliest', force: true };
  const plan = await (await actionCall(page, 'plan', body, 'rewind')).json();
  const done = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm }, 'rewind');
  expect(done.ok(), await done.text()).toBe(true);
}

test('the rewinds and the position past the end are told in the journal, the reset by Koncierge with the link of its audit entry', async ({ page }) => {
  test.setTimeout(150_000);
  await resetByKoncierge(page);
  // The events wait for the audit entry (10 s), the topology capture and, for the position past the end, two readings.
  await expect.poll(async () => (await journal(page, 'offsets_rewound')).length, { timeout: 100_000, intervals: [1000] }).toBe(2);
  await expect.poll(async () => (await journal(page, 'offset_beyond_end')).length, { timeout: 100_000, intervals: [1000] }).toBe(1);

  await page.goto('/c/rewind/events');
  await eventsList(page);
  const line = (type: string, subject: string) => page.locator(`[data-testid="events-line"][data-type="${type}"]`, { hasText: subject });

  // Outside Koncierge: the number of partitions and of messages to read again, and the line stands out.
  const outside = line('offsets_rewound', 'commandes-notifications');
  await expect(outside).toHaveCount(1);
  await expect(outside.getByTestId('events-sentence')).toHaveText('Positions reculées hors de Koncierge : 6 partitions de commandes.validees.v3, 1 200 000 messages à relire');
  await expect(outside.getByTestId('events-sentence')).toHaveClass(/flag/);
  await expect(outside.locator('.level')).toHaveText('à surveiller');
  await expect(outside.getByTestId('events-audit')).toHaveCount(0);

  // By Koncierge: who, and the way to its entry of the journal of the actions; not an anomaly.
  const mine = line('offsets_rewound', 'relance');
  await expect(mine).toHaveCount(1);
  await expect(mine.getByTestId('events-sentence')).toHaveText(/^Positions reculées par Koncierge \(audit de admin\)\s: 6 partitions de commandes\.validees\.v3, [\d\s]+ messages à relire$/);
  await expect(mine.getByTestId('events-sentence')).not.toHaveClass(/flag/);
  await expect(mine.locator('.level')).toHaveText('pour information');

  // Past the end: where it was committed, the end, the negative lag.
  const beyond = line('offset_beyond_end', 'audit-archivage');
  await expect(beyond).toHaveCount(1);
  await expect(beyond.getByTestId('events-sentence')).toHaveText(
    /^Position au-delà de la fin\s: audit\.evenements partition 0 commitée à [\d\s]+ pour une fin à [\d\s]+ \(retard −[\d\s]+\)\s; le consumer group ne lira rien avant ce point$/,
  );
  await expect(beyond.getByTestId('events-sentence')).toHaveClass(/flag/);

  // The link opens the journal of the actions on the entry, marked.
  await mine.getByTestId('events-audit').click();
  await expect(page).toHaveURL(/\/c\/rewind\/journal\?entry=\d+$/);
  await view(page, 'audit-view-table');
  const entry = new URL(page.url()).searchParams.get('entry');
  const row = page.locator(`[data-testid="journal-entry"][data-id="${entry}"]`);
  await expect(row).toBeVisible();
  await expect(row).toHaveAttribute('data-action', 'action.offsets.reset');
  await expect(row).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByTestId('journal-entry-missing')).toHaveCount(0);
});

test('a position past the end is said, with how far it is, instead of 0', async ({ page }) => {
  test.setTimeout(150_000);
  await expect.poll(async () => (await journal(page, 'offset_beyond_end')).length, { timeout: 100_000, intervals: [1000] }).toBe(1);
  await page.goto('/c/rewind/g/audit-archivage?view=topics');
  // The head of the Lag tab says it first; the column tells the partition, chosen by itself.
  const top = page.getByTestId('group-lag-top');
  await expect(top).toContainText('1 partition sur 1 après la fin du log');
  await expect(top).toContainText('rien n’y sera lu avant');
  const column = page.getByTestId('side-detail');
  await expect(column.locator('dt', { hasText: 'Trop loin de' })).toHaveCount(1);
  const gap = column.getByTestId('group-part-sheet-lag');
  await expect(gap).toHaveClass(/bad/);
  // About a million: the commit is a million past the end, which grows by 2 messages a second.
  const n = Number((await gap.innerText()).replace(/[^\d]/g, ''));
  expect(n).toBeGreaterThan(990_000);
  expect(n).toBeLessThanOrEqual(1_000_000);
  // The group that reads again from where it was put back has an ordinary, positive lag.
  await page.goto('/c/rewind/g/commandes-notifications?view=topics');
  await expect(column.getByTestId('group-part-sheet-lag')).toBeVisible();
  await expect(column.locator('dt', { hasText: 'Non lus' })).toHaveCount(1);
  await expect(column.locator('dt', { hasText: 'Trop loin de' })).toHaveCount(0);
  await expect(top).not.toContainText('après la fin du log');
});
