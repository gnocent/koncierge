import { test, expect, type Page } from '@playwright/test';
import { login, putLang } from './helpers';

// Security, 0.63: the ACLs by team, the third axis. Read on `banc`, whose teams (sales, payments) take the accounts `orders-*`, `clickstream-*` and
// `payments-*` of the simulator; what the drawing and the column say is what the server computes. Captures in test-results/teams, not committed.

test.beforeEach(async ({ page }) => {
  await login(page);
});

type Teams = {
  state: string;
  topology?: boolean;
  named?: number;
  teamed?: number;
  hint?: { prefix: string; accounts: number; team: string };
  from: { kind: string; name: string; accounts: number }[];
  to: { kind: string; name: string; topics: number }[];
  links: { from: number; to: number; right: string; topics: number }[];
};
const read = async (page: Page, cluster: string, query = ''): Promise<Teams> => (await page.request.get(`/api/v1/clusters/${cluster}/security/teams${query}`)).json();
/** Nothing comes out of the card or of the column, whatever the names: the test reads the boxes, not a picture. */
async function nothingOverflows(page: Page) {
  const out = await page.evaluate(() => {
    const bad: string[] = [];
    for (const sel of ['[data-testid="security-acl-card"]', '[data-testid="team-sheet"]']) {
      const box = document.querySelector(sel);
      if (!box) continue;
      const r = box.getBoundingClientRect();
      if (box.scrollWidth > box.clientWidth + 1) bad.push(`${sel} scrolls sideways`);
      for (const el of box.querySelectorAll('text, li, span, p, h3, a, rect')) {
        const e = el.getBoundingClientRect();
        if (e.width > 0 && (e.right > r.right + 1 || e.left < r.left - 1)) bad.push(`${sel}: ${el.tagName} ${(el.textContent ?? '').slice(0, 30)} out by ${Math.round(Math.max(e.right - r.right, r.left - e.left))}`);
      }
    }
    return bad;
  });
  expect(out).toEqual([]);
}

/** A cluster of the bench whose ACLs name accounts, none of which has a team: found by what the server says of each. */
async function withoutTeams(page: Page): Promise<string | undefined> {
  const items = ((await (await page.request.get('/api/v1/clusters')).json()).items ?? []) as { id: string }[];
  for (const c of items) {
    const r = await read(page, c.id);
    if (r.state === 'ok' && r.topology && (r.named ?? 0) > 0 && r.teamed === 0) return c.id;
  }
  return undefined;
}

test('the third axis draws a box a team on each side and a ribbon a right; a click chooses, a second click opens the page of the team', async ({ page }) => {
  const served = await read(page, 'banc');
  expect(served.state).toBe('ok');
  await page.goto('/c/banc/security?by=team');
  await expect(page.getByTestId('security-by')).toContainText('Par équipe');
  await expect(page.getByTestId('acl-team-link').first()).toBeVisible();
  // Every link served is drawn.
  await expect(page.getByTestId('acl-team-link')).toHaveCount(served.links.length);
  await expect(page.getByTestId('team-sheet')).toBeVisible();
  const sales = page.locator('[data-testid="acl-team-box"][data-side="from"][data-team="sales"]');
  await sales.click();
  await expect(page).toHaveURL(/open=team%3Asales/);
  await expect(page.getByTestId('team-sheet')).toHaveAttribute('data-team', 'sales');
  await expect(page.getByTestId('team-sheet-name')).toHaveText('sales');
  const topics = served.to.find((s) => s.name === 'sales')!.topics;
  await expect(page.getByTestId('team-sheet-topics')).toContainText(String(topics));
  await page.screenshot({ path: 'test-results/teams/teams-fr-chosen.png' });
  await sales.click();
  await expect(page).toHaveURL(/\/org\?.*tab=teams/);
});

test('under a filter, the accounts of a team are not said to have none, the column says that it counts the accounts of the filter', async ({ page }) => {
  // Only the accounts without a team are kept: the boxes of the teams are empty, but the server counts the accounts that have one.
  const none = await read(page, 'banc', '?team=-');
  expect(none.from.some((f) => f.kind === 'team' && f.accounts > 0)).toBe(false);
  expect(none.teamed).toBeGreaterThan(0);
  // The box without a team is the one asked: no team has accounts in this drawing.
  await page.goto('/c/banc/security?by=team&team=-&open=team:-');
  await expect(page.getByTestId('acl-team-link').first()).toBeVisible();
  await expect(page.getByTestId('security-advice-team-declare')).toHaveCount(0);
  await expect(page.getByTestId('team-sheet-filtered')).toBeVisible();
  await page.goto('/c/banc/security?by=team');
  await expect(page.getByTestId('team-sheet-filtered')).toHaveCount(0);
});

test('when no account has a team, the advice says how many and gives the example of the server, and the left column has no empty team', async ({ page }) => {
  const bare = await withoutTeams(page);
  test.skip(bare === undefined, 'no cluster of the bench has ACL accounts that all lack a team');
  const served = await read(page, bare!);
  await page.goto(`/c/${bare}/security?by=team`);
  const advice = page.getByTestId('security-advice-team-declare');
  await expect(advice).toBeVisible();
  await expect(advice).toContainText(String(served.named));
  if (served.hint) await expect(advice).toContainText(`${served.hint.prefix}*`);
  await expect(page.locator('[data-testid="acl-team-box"][data-side="from"][data-team]:not([data-team="-"]):not([data-team="*"])')).toHaveCount(0);
});

test('a cluster that cannot be read draws no ribbon', async ({ page }) => {
  await page.goto('/c/closed/security?by=team');
  await expect(page.getByTestId('acl-team-link')).toHaveCount(0);
});

test('topics that are not read are said, not drawn', async ({ page }) => {
  const ids = (((await (await page.request.get('/api/v1/clusters')).json()).items ?? []) as { id: string }[]).map((c) => c.id);
  let found: string | undefined;
  for (const id of ids) {
    const r = await read(page, id);
    if (r.state === 'ok' && r.topology === false) {
      found = id;
      break;
    }
  }
  test.skip(found === undefined, 'no cluster of the bench has ACLs read and topics unread');
  await page.goto(`/c/${found}/security?by=team`);
  await expect(page.getByTestId('security-teams-unread')).toBeVisible();
});

test('the table keeps the axis and shows the table of the ACLs', async ({ page }) => {
  await page.goto('/c/banc/security?by=team&as=table');
  await expect(page.getByTestId('security-by-team')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('acl-team-link')).toHaveCount(0);
  await expect(page.getByTestId('acl-row').first()).toBeVisible();
  // An account chosen in the table does not follow on the drawing, which is the one by team; nor does « Qui peut ? ».
  await page.getByTestId('acl-principal').last().click();
  await expect(page).toHaveURL(/open=p/);
  for (const ask of [false, true]) {
    if (ask) {
      await page.goto('/c/banc/security?by=team&as=table&open=who');
      await expect(page.getByTestId('security-principal-input')).toBeVisible();
    }
    await page.getByTestId('security-view-flow').click();
    await expect(page.getByTestId('acl-team-link').first()).toBeVisible();
    await expect(page.getByTestId('team-sheet')).toBeVisible();
    await expect(page).not.toHaveURL(/open=/);
  }
});

// No cluster of the bench hides a topic from Koncierge, nor has a team that goes to another: the answer of the server is given both.
test('what the drawing leaves out is said inside the card, and the rights of the team itself say where they go', async ({ page }) => {
  await page.route('**/api/v1/clusters/banc/security/teams*', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as Teams & { all_topics?: boolean };
    const [from, to] = [body.from.findIndex((s) => s.name === 'sales'), body.to.findIndex((s) => s.name === 'payments')];
    body.all_topics = false;
    body.links.push({ from, to, right: 'write', topics: 1, accounts: 1, who: [{ principal: 'User:orders-app', pattern: 'prefixed', name: 'payments.' }] } as Teams['links'][number]);
    await route.fulfill({ response, json: body });
  });
  await page.goto('/c/banc/security?by=team&open=team:sales');
  const said = page.getByTestId('security-teams-hidden');
  await expect(said).toBeVisible();
  const [card, line] = [(await page.getByTestId('security-acl-card').boundingBox())!, (await said.boundingBox())!];
  expect(line.y + line.height).toBeLessThanOrEqual(card.y + card.height);
  await expect(page.getByTestId('team-sheet-out')).toContainText('payments : elle écrit payments.*, par orders-app');
  // « Qui peut ? » asks of anyone: its sheet takes the column.
  await page.getByTestId('security-who').click();
  await expect(page.getByTestId('security-principal-input')).toBeVisible();
  await expect(page.getByTestId('team-sheet')).toHaveCount(0);
  await expect(page).toHaveURL(/open=who/);
});

for (const lang of ['fr', 'en'] as const) {
  for (const width of [1280, 1920]) {
    test(`capture of the ACLs by team, ${lang}, ${width} px`, async ({ page }) => {
      await putLang(page, lang);
      await page.setViewportSize({ width, height: 1000 });
      await page.goto('/c/banc/security?by=team');
      await expect(page.getByTestId('acl-team-link').first()).toBeVisible();
      await expect(page.getByTestId('team-sheet')).toBeVisible();
      await nothingOverflows(page);
      await page.screenshot({ path: `test-results/teams/teams-${lang}-${width}.png` });
      const bare = await withoutTeams(page);
      if (bare) {
        await page.goto(`/c/${bare}/security?by=team`);
        await expect(page.getByTestId('security-advice-team-declare')).toBeVisible();
        await nothingOverflows(page);
        await page.screenshot({ path: `test-results/teams/teams-none-${lang}-${width}.png` });
      }
    });
  }
}
