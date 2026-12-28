import { mkdirSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// The cards of the members of a group of the consumer protocol (v0.54): each holds what it holds against the target the group has decided
// for it. The cluster `convergence` (preset of the same name, replayed 15 minutes: `sim_replay`, so the final state is in place at once):
// `orders-enrichment`, three stable members then a fourth arrives at 5 minutes; at the end the third is one epoch behind, keeps one partition
// and must give one back (`to_give_up`), the fourth is up to date, holds nothing and awaits that partition; `payments-ledger-sync`, at rest.
// A classic group (`banc`, `billing`) keeps its tab as it is.

test.beforeEach(async ({ page }) => {
  await login(page);
});

// « Que faire ? » can be folded under a detail or a preview: its button opens it (its content is in the page only open).
async function openTodo(page: Page) {
  const todo = page.getByTestId('side-todo');
  await expect(todo).toBeVisible();
  await expect(todo.locator('.titre')).toBeVisible();
  if (await todo.locator('h2.titre').count()) return; // at the head of the column, always open
  if ((await todo.getByRole('button').first().getAttribute('aria-expanded')) !== 'true') await todo.getByRole('button').first().click();
  await expect(todo.getByRole('button').first()).toHaveAttribute('aria-expanded', 'true');
}

const members = (extra: Record<string, string> = {}) => groupUrl('convergence', 'orders-enrichment', 'members', { sub: 'balance', ...extra });

// 0.57: the card of a member (what it holds against its target) is in the sheet of the member, opened by a click on its row of the balance table.
type Card = { id: string; client: string; behind: string | null; epoch: string; late: boolean; sentence: string; kept: number; give: number; await: number; cells: { kind: string; topic: string; partition: string }[]; arrived: boolean; arrivedText: string; hasTarget: boolean };
async function cards(page: Page, cluster: string, group: string): Promise<Card[]> {
  // A member that holds nothing has no row in the table: every member is opened by the address (`member=`), whose sheet opens on any pane.
  const real = (await (await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}`)).json()) as { group: { members?: { id: string }[] } };
  const ids = (real.group.members ?? []).map((m) => m.id);
  const out: Card[] = [];
  for (const id of ids) {
    await page.goto(groupUrl(cluster, group, 'members', { sub: 'balance', member: id }));
    const sheet = page.locator(`[data-testid="group-member-sheet"][data-member="${id}"]`);
    await expect(sheet).toBeVisible();
    out.push(
      await sheet.evaluate((el, id) => {
        const q = (s: string) => el.querySelector(`[data-testid="${s}"]`);
        const target = q('group-member-target');
        return {
          id,
          client: q('group-member-sheet-client')?.textContent ?? '',
          behind: target?.getAttribute('data-behind') ?? null,
          epoch: q('group-target-epoch')?.textContent ?? '',
          late: q('group-target-epoch')?.classList.contains('late') ?? false,
          sentence: q('group-target-sentence')?.textContent ?? '',
          kept: el.querySelectorAll('[data-kind="kept"]').length,
          give: el.querySelectorAll('[data-kind="give"]').length,
          await: el.querySelectorAll('[data-kind="await"]').length,
          cells: [...el.querySelectorAll('[data-testid="group-target-cell"]')].map((c) => ({ kind: c.getAttribute('data-kind')!, topic: c.getAttribute('data-topic')!, partition: c.getAttribute('data-partition')! })),
          arrived: !!q('group-target-arrived'),
          arrivedText: q('group-target-arrived')?.textContent ?? '',
          hasTarget: !!target,
        };
      }, id),
    );
  }
  return out;
}

test('a group moving its assignment: four members, the one behind is marked, what it gives and what is awaited', async ({ page }) => {
  await page.goto(members());
  // The member that arrived holds nothing: its row is there, empty and marked as idle.
  await expect(page.getByTestId('balance-member')).toHaveCount(4);
  await expect(page.locator('[data-testid="balance-member"][data-idle]')).toHaveCount(1);
  const all = await cards(page, 'convergence', 'orders-enrichment');
  expect(all).toHaveLength(4);
  expect(all.every((c) => c.hasTarget)).toBe(true);
  // The member behind is the only one marked.
  const behinds = all.filter((c) => c.behind === 'yes');
  expect(behinds).toHaveLength(1);
  const behind = behinds[0];
  expect(behind.epoch).toBe('époque 41, en retard d’une époque');
  expect(behind.late).toBe(true);
  // The third keeps one partition and gives one back: its sentence, and never « holds nothing » for a member that holds something.
  expect(behind.sentence).toBe('Tient 2 partitions, doit en rendre 1.');
  expect(behind.kept).toBe(1);
  expect(behind.give).toBe(1);
  const ok = all.filter((c) => c.behind === 'no');
  expect(ok).toHaveLength(3);
  expect(ok.map((c) => c.epoch)).toEqual(['époque 42', 'époque 42', 'époque 42']);
  // What it gives is hatched, what is awaited is dotted, and it is the same partitions: the member that arrived awaits what the other still holds.
  const gave = behind.cells.find((c) => c.kind === 'give')!;
  const awaited = all.flatMap((c) => c.cells.filter((x) => x.kind === 'await'));
  expect(awaited).toHaveLength(1);
  expect(awaited[0].partition).toBe(gave.partition);
  expect(awaited[0].topic).toBe(gave.topic);
  // The member that arrived holds nothing yet, and its sentence says whom it waits for.
  const arrived = ok.filter((c) => c.arrived);
  expect(arrived).toHaveLength(1);
  expect(arrived[0].arrivedText).toMatch(/^Arrivé/);
  expect(arrived[0].sentence).toMatch(/^Attend 1 partition que .+ n’a pas encore rendue\.$/);
  // The partition changing hands is in no assignment the broker tells: the drawing shows the move, not a row of partitions without a reader.
  await page.goto(groupUrl('convergence', 'orders-enrichment', 'members'));
  await expect(page.getByTestId('group-chain').locator('path.move')).toHaveCount(1);
  await expect(page.getByTestId('group-chain')).not.toContainText('partition sans lecteur');
  await expect(page.getByTestId('group-members-verdict')).toContainText('bloque');
});

test('a group at rest: no member behind, no cell to give or awaited, no date of arrival', async ({ page }) => {
  await page.goto(groupUrl('convergence', 'payments-ledger-sync', 'members', { sub: 'balance' }));
  await expect(page.getByTestId('balance-member')).toHaveCount(3);
  const all = await cards(page, 'convergence', 'payments-ledger-sync');
  expect(all.filter((c) => c.hasTarget)).toHaveLength(3);
  expect(all.filter((c) => c.behind === 'yes')).toHaveLength(0);
  for (const c of all) expect(c.epoch).toMatch(/^époque \d+$/);
  expect(all.flatMap((c) => c.cells).filter((x) => x.kind === 'give' || x.kind === 'await')).toHaveLength(0);
  expect(all.filter((c) => c.arrived)).toHaveLength(0);
  expect(all[0].sentence).toContain('dans sa cible');
});

test('a classic group has its members and no card of target in their sheets', async ({ page }) => {
  await page.goto(groupUrl('banc', 'billing', 'members', { sub: 'balance' }));
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
  const all = await cards(page, 'banc', 'billing');
  expect(all.filter((c) => c.hasTarget)).toHaveLength(0);
});

// The captures to look at (set MEMBERS_SHOTS): 1280 px, light theme, outside git.
async function shot(page: Page, name: string) {
  if (!process.env.MEMBERS_SHOTS) return;
  mkdirSync('../captures/v054-membres', { recursive: true });
  await page.setViewportSize({ width: 1280, height: 1100 });
  await page.emulateMedia({ colorScheme: 'light' });
  await page.waitForTimeout(400);
  await page.screenshot({ path: `../captures/v054-membres/${name}.png`, fullPage: true });
}

const noteOfClassic = 'Un consumer group classic n’a ni époque par membre ni affectation cible';

test('the epochs: the verdict counts the members at the epoch of the group, the column marks the one behind', async ({ page }) => {
  await page.goto(members());
  const verdict = page.getByTestId('group-members-verdict');
  await expect(verdict).toContainText('3 membres sur 4 à l’époque 42');
  await expect(verdict).toContainText('bloque');
  await expect(page.getByTestId('balance-member')).toHaveCount(4);
  await expect(page.getByTestId('balance-member').filter({ hasText: '42 ✓' })).toHaveCount(3);
  await expect(page.getByTestId('balance-member').filter({ hasText: 'doit rendre' })).toHaveCount(1);
  await expect(page.getByTestId('balance-member').filter({ hasText: 'doit rendre' })).toContainText('41');
  await expect(page.getByTestId('group-members-since')).toContainText('depuis');
  // The member that holds back a partition is told in « Que faire ? »: the capture shows it.
  await openTodo(page);
  // Said as the partition it holds, then, once it has been waited for a minute, as the member the rebalance waits for: the same member.
  const real = (await (await page.request.get('/api/v1/clusters/convergence/groups/orders-enrichment')).json()) as { group: { members: { client_id: string; to_give_up?: object }[] } };
  const holder = real.group.members.find((m) => m.to_give_up && Object.keys(m.to_give_up).length)!.client_id;
  await expect(page.getByTestId(/^group-advice-(do-holder|member-lagging)$/)).toContainText(holder);
  await shot(page, 'en-mouvement');
});

test('a group at rest: every member at the epoch of the group, nothing to give back', async ({ page }) => {
  await page.goto(groupUrl('convergence', 'payments-ledger-sync', 'members', { sub: 'balance' }));
  await expect(page.getByTestId('group-members-verdict')).toContainText(/3 membres sur 3 à l’époque \d+/);
  await expect(page.getByTestId('balance-member').filter({ hasText: '✓' })).toHaveCount(3);
  await expect(page.getByTestId('balance-member').filter({ hasText: 'doit rendre' })).toHaveCount(0);
  await shot(page, 'stable');
});

test('a classic group: no epoch in the head nor in the table, one note that says why', async ({ page }) => {
  await page.goto(groupUrl('banc', 'billing', 'members', { sub: 'balance' }));
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
  await expect(page.getByTestId('group-members-verdict')).not.toContainText('époque');
  await expect(page.locator('th[data-head="epoch"]')).toHaveCount(0);
  await page.locator('th[data-head="name"]').hover();
  await expect(page.locator('#tip-bubble')).toContainText(noteOfClassic);
  await shot(page, 'classic');
});

// The member that stays behind the epoch for a minute (group_member_lagging): the verdict is « À surveiller », « Que faire ? » names the member
// and the shortcut opens the tab of the members on it. The problem is raised after a minute of delay: the assertions wait for it.
test('a member behind for a minute: the verdict is to watch, the advice names it, the shortcut opens its sheet', async ({ page }) => {
  await page.goto(groupUrl('convergence', 'orders-enrichment'));
  await openTodo(page);
  const advice = page.getByTestId('group-advice-member-lagging');
  await expect(advice).toBeVisible();
  const behindName = (await cards(page, 'convergence', 'orders-enrichment')).find((c) => c.behind === 'yes')?.client;
  expect(behindName).toBeTruthy();
  await page.goto(groupUrl('convergence', 'orders-enrichment'));
  await openTodo(page);
  // The advice names the member, since when, and the partition it must give back (the topic and its number).
  await expect(advice).toContainText(`Le rééquilibrage attend ${behindName!} depuis`);
  await expect(advice).toContainText(/Il tient encore 1 partition qui n’est plus dans sa cible\s: \S+ \d+\./);
  await expect(advice).toContainText('max.poll.interval.ms');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('aria-label', /À surveiller/);
  const link = page.getByTestId('group-advice-member-link');
  await expect(link).toHaveText(/^\s*Membres\s*↗$/);
  await link.click();
  await expect(page).toHaveURL(/view=members/);
  await expect(page).toHaveURL(/lu=member(:|%3A)orders-enrichment-/);
  // The link picks the member: the column shows it.
  const picked = new URL(page.url()).searchParams.get('lu')!.replace(/^member:/, '');
  await expect(page.getByTestId('group-member-sheet')).toHaveAttribute('data-member', picked);
  // The member of the address opens its sheet, beside the balance table.
  await page.goto(members({ member: picked }));
  await expect(page.getByTestId('balance-member')).toHaveCount(4);
  await expect(page.getByTestId('group-member-sheet')).toHaveAttribute('data-member', picked);
  await expect(page.getByTestId('group-member-sheet-client')).toHaveText(behindName!);
});

test('a member named in the address that does not exist is ignored', async ({ page }) => {
  await page.goto(members({ member: 'nobody' }));
  await expect(page.getByTestId('balance-member')).toHaveCount(4);
  await expect(page.getByTestId('group-member-sheet')).toHaveCount(0);
});

test('a group at rest: no member behind, no advice on one', async ({ page }) => {
  await page.goto(groupUrl('convergence', 'payments-ledger-sync'));
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await expect(page.getByTestId('group-advice-member-lagging')).toHaveCount(0);
  await expect(page.getByTestId('state-pill')).not.toHaveAttribute('aria-label', /À surveiller/);
  const todo = page.getByTestId('side-todo');
  if (await todo.count()) await openTodo(page);
  await expect(page.getByTestId('group-advice-member-lagging')).toHaveCount(0);
});

test('a group without member: the balance says so, no row drawn from the positions', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/convergence\/groups\/orders-enrichment(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const d = await res.json();
    d.group.members = [];
    await route.fulfill({ response: res, json: d });
  });
  await page.goto(members());
  await expect(page.getByTestId('group-members-nobody')).toBeVisible();
  await expect(page.getByTestId('balance-member')).toHaveCount(0);
});
