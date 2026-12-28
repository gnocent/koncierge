import { test, expect, type Page } from '@playwright/test';
import { prefs } from './frame-helpers';
import { login } from './helpers';

// The screens of the schemas on `schemas59`: twenty simulated subjects, four changed in the last week, one of them unreadable by its
// new version. The names come from the topics of the simulated cluster, so they are asked of the API. (e2e/serve.sh)

const BASE = '/c/schemas59/schemas';
const API = '/api/v1/clusters/schemas59/schemas';

test.beforeEach(async ({ page }) => {
  await login(page);
});

const card = (page: Page, subject: string) => page.locator(`[data-testid="schema-row"][data-subject="${subject}"]`);
const subjects = async (page: Page, query: string): Promise<string[]> => {
  const list = await (await page.request.get(`${API}?limit=1000&${query}`)).json();
  return (list.items ?? []).map((i: { subject: string }) => i.subject);
};
/** The one subject whose new version does not read the previous one. */
const broken = async (page: Page) => {
  const found = await subjects(page, 'only=broken');
  expect(found).toHaveLength(1);
  return found[0];
};

test('the changed subjects are cards, the one that no longer reads in red, chosen from the start', async ({ page }) => {
  const red = await broken(page);
  const changed = await subjects(page, 'only=changed');
  expect(changed).toHaveLength(4);
  await page.goto(BASE);
  for (const s of changed) await expect(card(page, s)).toBeVisible();
  await expect(card(page, red).locator('rect.card.red')).toHaveCount(1);
  await expect(page.locator('[data-testid="schema-row"] rect.card.red')).toHaveCount(1);
  // With nothing chosen, the column speaks of the one in red.
  await expect(page.getByTestId('side-panel')).toContainText(red.replace(/-(key|value)$/, ''));
});

test('a card is chosen with the keyboard, a second Enter opens it, and so does the column', async ({ page }) => {
  const red = await broken(page);
  const other = (await subjects(page, 'only=changed')).find((s) => s !== red)!;
  await page.goto(BASE);
  await card(page, other).focus();
  await page.keyboard.press('Enter');
  await expect(card(page, other)).toHaveAttribute('aria-pressed', 'true');
  await expect(card(page, red)).toHaveAttribute('aria-pressed', 'false');
  await expect(page).toHaveURL(/lu=subject/);
  // As every box that has a page in the same menu: a second one opens it. The column has the same way in, written.
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('schema-subject')).toHaveAttribute('title', other);
  await page.goBack();
  await expect(card(page, other)).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('schema-detail-open').click();
  await expect(page.getByTestId('schema-subject')).toHaveAttribute('title', other);
});

test('the old addresses of a view are rewritten, the rest of them kept', async ({ page }) => {
  const red = await broken(page);
  for (const [old, now] of [['version', 'text'], ['usage', 'full']]) {
    await page.goto(`${BASE}?subject=${red}&v=1&view=${old}`);
    await expect(page).toHaveURL(new RegExp(`view=${now}`));
    await expect(page).toHaveURL(new RegExp(`subject=${red}`));
    await expect(page).toHaveURL(/[?&]v=1(&|$)/);
    await expect(page.getByTestId(`schema-view-${now}`)).toHaveAttribute('aria-pressed', 'true');
  }
});

test('the arrows of the difference step one side at a time', async ({ page }) => {
  // The subject of thirty versions.
  const list = await (await page.request.get(`${API}?limit=1000`)).json();
  const long: string = list.items.find((i: { versions: number }) => i.versions === 30).subject;
  await page.goto(`${BASE}?subject=${long}`);
  await expect(page.getByTestId('schema-version-30')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-version-29')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('schema-old-prev').click();
  await expect(page).toHaveURL(/with=28/);
  await expect(page.getByTestId('schema-version-28')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-version-30')).toHaveAttribute('aria-pressed', 'true');
  // The newer side goes down, the older one stays.
  await page.getByTestId('schema-new-prev').click();
  await expect(page).toHaveURL(/[?&]v=29(&|$)/);
  await expect(page).toHaveURL(/with=28/);
});

test('a dated view shows the subjects and closes the writes', async ({ page }) => {
  const red = await broken(page);
  await page.goto(`${BASE}?at=${Date.now() - 120_000}`);
  await expect(card(page, red)).toBeVisible();
  // `schemas59` is read-only, its writes are absent: the closing of the writes is seen on `atelier`, open to actions.
  await page.goto(`/c/atelier/schemas?at=${Date.now() - 120_000}`);
  await expect(page.getByTestId('actions-past')).toBeVisible();
  await expect(page.getByTestId('schemas-global-action')).toHaveAttribute('aria-disabled', 'true');
});

test('the list and a subject in English', async ({ page }) => {
  const red = await broken(page);
  await page.goto(BASE);
  await expect(card(page, red)).toBeVisible();
  await prefs(page).lang('en', { saved: true });
  await expect(page.getByTestId('schemas-filter')).toHaveAttribute('placeholder', 'Filter…');
  await page.goto(`${BASE}?subject=${red}`);
  await expect(page.getByTestId('schema-view-diff')).toHaveText('Difference');
  await expect(page.getByTestId('schema-view-full')).toHaveText('Whole schema');
  // Back to French: the language stays in the account.
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('fr');
  await saved;
});
