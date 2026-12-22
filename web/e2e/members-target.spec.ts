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
  await expect(todo.getByRole('button').first()).toBeVisible();
  if ((await todo.getByRole('button').first().getAttribute('aria-expanded')) !== 'true') await todo.getByRole('button').first().click();
  await expect(todo.getByRole('button').first()).toHaveAttribute('aria-expanded', 'true');
}

const members = (extra: Record<string, string> = {}) => groupUrl('convergence', 'orders-enrichment', 'members', { sub: 'balance', ...extra });

// 0.57: the card of a member (what it holds against its target) is in the sheet of the member, opened by a click on its row of the balance table.
type Card = { id: string; client: string; token: string | null; behind: string | null; epoch: string; late: boolean; sentence: string; kept: number; give: number; await: number; cells: { kind: string; topic: string; partition: string }[]; arrived: boolean; arrivedText: string; hasTarget: boolean };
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
          token: q('group-target-token')?.textContent ?? null,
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
  // The tokens are numbered 1 to 4 and the member behind is the only one marked.
  expect(all.map((c) => c.token).sort()).toEqual(['1', '2', '3', '4']);
  const behinds = all.filter((c) => c.behind === 'yes');
  expect(behinds).toHaveLength(1);
  const behind = behinds[0];
  expect(behind.epoch).toBe('époque 41, en retard d’une époque');
  expect(behind.late).toBe(true);
  expect(behind.token).toBe('3');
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
  await expect(page.getByTestId('group-target-legend').first()).toContainText('tenue, mais plus dans la cible');
  // The member that arrived holds nothing yet, and its sentence says whom it waits for.
  const arrived = ok.filter((c) => c.arrived);
  expect(arrived).toHaveLength(1);
  expect(arrived[0].arrivedText).toMatch(/^Arrivé/);
  expect(arrived[0].sentence).toMatch(/^Attend 1 partition que .+ n’a pas encore rendue\.$/);
  // The partition changing hands is in no assignment the broker tells: the zone says so, and does not say that nobody reads it.
  await expect(page.getByTestId('group-orphans')).toHaveAttribute('data-handover', '');
  await expect(page.getByTestId('group-orphans')).toContainText('Partitions en cours de transfert');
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

test('the rail of the epochs: the member behind sits to the left of the epoch of the group, the state line and the balance tile say the same', async ({ page }) => {
  await page.goto(members());
  await expect(page.getByTestId('group-epoch')).toHaveText('époque 42');
  const rail = page.getByTestId('group-epoch-rail');
  await expect(rail).toHaveAttribute('data-stable', 'no');
  await expect(page.getByTestId('group-epoch-token')).toHaveCount(4);
  const late = page.locator('[data-testid="group-epoch-token"][data-behind="yes"]');
  await expect(late).toHaveCount(1);
  await expect(page.getByTestId('group-epoch-rail-text')).toContainText('3 membres sur 4 ont rejoint l’époque 42');
  await expect(page.getByTestId('group-epoch-rail-text')).toContainText('doit encore rendre 1 partition');
  await expect(page.getByTestId('group-epoch-rail-since')).toContainText('En retard depuis');
  await expect(page.getByTestId('group-epoch-rail-legend')).toContainText('3 membres à jour · 1 en retard');
  // A rail is not a link: nothing in it leaves the tab.
  await expect(rail.locator('a')).toHaveCount(0);
  // The tile Équilibre tells what each member holds, with the hatched and dotted segments.
  await expect(page.getByTestId('group-summary-balance')).toContainText(' · ');
  await expect(page.getByTestId('group-balance-eq')).toBeVisible();
  expect(await page.locator('[data-testid="group-balance-eq"] [data-kind="give"]').count()).toBeGreaterThan(0);
  expect(await page.locator('[data-testid="group-balance-eq"] [data-kind="await"]').count()).toBeGreaterThan(0);
  // The member behind is told in « Que faire ? » once the minute of delay has passed: the capture shows it.
  await openTodo(page);
  await expect(page.getByTestId('group-advice-member-lagging')).toBeVisible();
  await shot(page, 'en-mouvement');
});

test('a group at rest: one line for the rail, the tile Équilibre as it was', async ({ page }) => {
  await page.goto(groupUrl('convergence', 'payments-ledger-sync', 'members', { sub: 'balance' }));
  await expect(page.getByTestId('group-epoch')).toHaveText(/^époque \d+$/);
  await expect(page.getByTestId('group-epoch-rail')).toHaveAttribute('data-stable', 'yes');
  await expect(page.getByTestId('group-epoch-rail-text')).toContainText('Tous les membres sont à l’époque');
  await expect(page.getByTestId('group-epoch-token')).toHaveCount(0);
  await expect(page.getByTestId('group-balance-eq')).toHaveCount(0);
  await shot(page, 'stable');
});

test('a classic group: no epoch pill, no rail, one note that says why', async ({ page }) => {
  await page.goto(groupUrl('banc', 'billing', 'members', { sub: 'balance' }));
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
  await expect(page.getByTestId('group-epoch')).toHaveCount(0);
  await expect(page.getByTestId('group-epoch-rail')).toHaveCount(0);
  await expect(page.getByTestId('group-target-note')).toHaveCount(1);
  await expect(page.getByTestId('group-target-note')).toHaveAttribute('data-why', 'classic');
  await expect(page.getByTestId('group-target-note')).toContainText('Un groupe classic n’a ni époque par membre ni cible');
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
  await expect(advice).toContainText(/Il tient encore 1 partition qui n’est plus dans sa cible : \S+ \d+\./);
  await expect(advice).toContainText('max.poll.interval.ms');
  await expect(page.getByTestId('state-pill')).toContainText('À surveiller');
  const link = page.getByTestId('group-advice-member-link');
  await expect(link.locator('[data-testid="group-advice-member-icon"]')).toHaveAttribute('data-icon', 'people');
  await link.click();
  await expect(page).toHaveURL(/view=members/);
  await expect(page).toHaveURL(/member=orders-enrichment-/);
  // The member of the address opens its sheet, beside the balance table.
  const picked = new URL(page.url()).searchParams.get('member')!;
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
  await expect(page.getByTestId('state-pill')).not.toContainText('À surveiller');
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
  await expect(page.getByTestId('balance-empty')).toBeVisible();
  await expect(page.getByTestId('balance-member')).toHaveCount(0);
});
