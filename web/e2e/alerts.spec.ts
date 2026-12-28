import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { screen } from './frame-helpers';
import { openSilenceForm } from './exploitation-helpers';

test('the problems of a cluster are followed, and a silence can be set and lifted', async ({ page }) => {
  test.setTimeout(90_000);
  await login(page);
  await page.goto('/c/banc/alerts');
  await expect(page.getByTestId('alerts-no-channel')).toBeVisible();
  // The follow-up runs every 30 s: the first problems come within that.
  await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 45_000 });
  // The state is said by the alert chosen, the first line by default, in the column.
  await expect(page.getByTestId('alert-head')).toHaveAttribute('data-state', /waiting|notified/);
  // What is excluded by default is not followed.
  await expect(page.locator('[data-testid="alert"][data-kind="no_reader"]')).toHaveCount(0);

  // The silences are on the alerts going on, in the column: the form is folded: « Ajouter un silence » of the bar opens it.
  await openSilenceForm(page);
  // The duration is a block among four: one hour by default, a click takes another.
  await expect(page.getByTestId('silence-minutes-60')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('silence-minutes-240').click();
  await expect(page.getByTestId('silence-minutes-240')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('silence-minutes-60')).toHaveAttribute('aria-pressed', 'false');
  await page.getByTestId('silence-object').fill('legacy-events');
  await page.getByTestId('silence-reason').fill('migration');
  await page.getByTestId('silence-add').click();
  // The column shuts once the silence is added: opened again, it lists it with its reason.
  await expect(page.getByTestId('silence-panel')).toHaveCount(0);
  await openSilenceForm(page);
  const line = page.getByTestId('silence').filter({ hasText: 'legacy-events' });
  await expect(line).toContainText('migration');

  await line.getByTestId('silence-end').click();
  await expect(line).toHaveCount(0);
});

test('a reader reads the alerts and sets no silence', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto('/c/banc/alerts');
  await expect(page.getByTestId('alerts-no-channel')).toBeVisible();
  await expect(page.getByTestId('silence-open')).toHaveCount(0);
  await expect(page.getByTestId('silence-add')).toHaveCount(0);
  await page.getByTestId('alerts-rules-link').click();
  await expect(page.getByTestId('rules-board')).toBeVisible();
  await expect(page.getByTestId('silence-add')).toHaveCount(0);
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/alerts/silences', {
    data: { cluster: 'banc', minutes: 60 },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
  });
  expect(r.status()).toBe(403);
});

test('the tabs lead to the alerts', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc');
  await screen(page, 'tab-alerts');
  await expect(page).toHaveURL(/\/c\/banc\/alerts/);
});

// A confirmed alert carries its diagnosis under its line, then the comment of the
// assistant, signed with its model (the scripted endpoint of fake-llm.mjs, the
// alerts of serve.sh being confirmed at the first reading that sees them).
test('a confirmed alert shows its diagnosis, then the comment of the assistant', async ({ page }) => {
  test.setTimeout(150_000);
  await login(page);
  await page.goto('/c/banc/alerts');
  // The diagnosis and the comment are folded under the alert chosen, the first line by default, in the column on the right.
  await expect(page.getByTestId('alert').first()).toBeVisible({ timeout: 100_000 });
  await page.getByTestId('alert-more-why').locator('summary').click();
  const why = page.getByTestId('alert-more').getByTestId('alert-why');
  await expect(why).toBeVisible({ timeout: 100_000 });
  await expect(why.getByTestId('alert-summary')).not.toBeEmpty();
  await expect(why.getByTestId('alert-fact').first()).toBeVisible();
  // Its links are buttons to the screens: the first is the problem on the cluster.
  const problem = why.getByTestId('alert-link').first();
  await expect(problem).toHaveText(/^\s*Problem\s*↗$/);
  expect(await problem.getAttribute('href')).toMatch(/^\/c\/banc\?focus=/);

  // The comment follows the diagnosis.
  const comment = why.getByTestId('alert-comment');
  await expect(comment.getByTestId('alert-comment-by')).toHaveText('Assistant · Modèle A', { timeout: 30_000 });
  const text = comment.getByTestId('alert-comment-text');
  await expect(text).toContainText('Commentaire de test', { timeout: 30_000 });
  // The link it was given is a button; the one it invented is only words.
  await expect(text.getByRole('link')).toHaveCount(1);
  await expect(text.getByRole('link')).toHaveText('le cluster');
  await expect(text).toContainText('ailleurs');
  await text.getByRole('link').click();
  await expect(page).toHaveURL(/\/c\/banc/);
  await expect(page).not.toHaveURL(/alerts/);
});
