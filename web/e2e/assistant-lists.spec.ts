import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { view } from './frame-helpers';
import { openFilters } from './donnees-helpers';
import { openFilters as openSecurityFilters } from './organisation-helpers';

// The assistant opens a list with its filters: the model gives typed
// filters, the server builds the address, the panel opens it, and the list shown is what the API answers
// at the same parameters. `banc` runs `sim: small` with the two teams of e2e/serve.sh; the scripted
// endpoint of fake-llm.mjs picks the screen and the filters from the words of the question.

type Row = { name: string };

const route = (path: string) => `/api/v1/clusters/banc/${path}`;

/** What the API answers to a list at some parameters. */
const listed = async (page: Page, path: string): Promise<Row[]> => (await (await page.request.get(route(`${path}${path.includes('?') ? '&' : '?'}limit=1000`))).json()).items ?? [];

async function ask(page: Page, text: string) {
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill(text);
  await page.getByTestId('assistant-input').press('Enter');
  return page.getByTestId('assistant-assistant').last();
}

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page);
  await page.goto('/c/banc');
});

test('the topics nobody reads: the panel opens the list at its filters, and the list is the API’s', async ({ page }) => {
  const api = (await listed(page, 'topics?readers=none&min_bytes=1')).map((r) => r.name).sort();
  expect(api.length).toBeGreaterThan(0);
  const answer = await ask(page, 'Ouvre la liste des topics sans lecteur');
  await expect(answer).toContainText(`Voici la liste : ${api.length} éléments.`);
  await expect(answer.locator('.step')).toHaveText(['open_screen']);
  // The tab first, then the filters in the order of the list: the address that the model never wrote.
  await expect(page).toHaveURL(/\/c\/banc\/org\?tab=topics&readers=none&min_bytes=1$/);
  const tiles = page.locator('[data-testid^="org-topic-"]');
  // The map tiles what has the room for it (a family too small for a tile is named by its header, the rest of a family is merged in « N autres »): every tile is a topic of the API, and every topic of the API is on the map.
  await expect
    .poll(async () => {
      const names = (await tiles.evaluateAll((l) => l.map((e) => e.getAttribute('data-testid')!.slice('org-topic-'.length)))).sort();
      const text = (await page.getByTestId('org-blocks').textContent()) ?? '';
      return names.every((n) => api.includes(n)) && api.every((n) => text.includes(n));
    })
    .toBe(true);
  // The filters are those of the address: they are on the screen, and come off by hand.
  await expect(page.getByTestId('filter-line')).toContainText('Sans lecteur');
  await openFilters(page);
  await expect(page.getByTestId('org-readers-none')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('filter-clear').click();
  await expect(page).not.toHaveURL(/readers=|min_bytes=/);
});

test('the groups that are late: the list opened is the API’s at the same threshold', async ({ page }) => {
  const api = (await listed(page, 'groups?min_lag=100')).map((r) => r.name).sort();
  expect(api.length).toBeGreaterThan(0);
  const answer = await ask(page, 'Ouvre la liste des groupes en retard');
  await expect(answer).toContainText('Voici la liste : ');
  await expect(page).toHaveURL(/\/c\/banc\/org\?tab=groups&min_lag=100$/);
  const tiles = page.locator('[data-testid^="org-group-"]');
  await expect.poll(async () => (await tiles.evaluateAll((l) => l.map((e) => e.getAttribute('data-testid')!.slice('org-group-'.length)))).sort()).toEqual(api);
  await openFilters(page);
  await expect(page.getByTestId('org-min-lag-words')).toContainText('≥ 100');
});

test('the ACLs of a team: the list of the Security opens at the team, with the rows of the API', async ({ page }) => {
  const api = (await listed(page, 'security/acls?team=sales')) as unknown as { principal: string }[];
  expect(api.length).toBeGreaterThan(0);
  const answer = await ask(page, 'Ouvre la liste des ACL de sales');
  await expect(answer).toContainText(`Voici la liste : ${api.length} éléments.`);
  await expect(page).toHaveURL(/\/c\/banc\/security\?tab=acls&team=sales&as=table$/);
  await view(page, 'security-view-table');
  const rows = page.getByTestId('acl-row');
  await expect.poll(() => rows.count()).toBe(api.length);
  await openSecurityFilters(page);
  await expect(page.getByTestId('security-team-sales')).toHaveAttribute('aria-pressed', 'true');
});

test('a filter that means nothing is refused to the model: no screen opens, the answer says why', async ({ page }) => {
  const answer = await ask(page, 'Ouvre la liste des topics en alerte');
  await expect(answer).toContainText('health must be one of');
  await expect(answer.locator('.step')).toHaveText(['open_screen']);
  await expect(page).toHaveURL(/\/c\/banc$/);
});
