import { test, expect } from '@playwright/test';
import { issue, login } from './helpers';
import { problems } from './physique-helpers';

// The panel of a cluster and the lots of the home screen of the fleet (v29, lot A1). `flotte` is the preset fleet, replayed: its
// leaders are away from their preferred replica, its registry answers 401, a move does not end under a limit of rate.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('flotte: the leaders away from their preferred replica and the registry that answers 401 are problems of the panel', async ({ page }) => {
  await page.goto('/c/flotte');
  await problems(page);
  // The ten minutes of the cluster pass in the replay: the problem comes with the second pass of the memo.
  await expect(issue(page, 'leaders_not_preferred')).toBeVisible({ timeout: 90_000 });
  await expect(issue(page, 'leaders_not_preferred')).toContainText('menées par un autre broker que leur préféré');
  await expect(issue(page, 'registry_unreachable')).toContainText('Registre de schémas joint mais inutilisable (HTTP 401)');
  // the reassignment stays a problem of the panel
  await problems(page, 'reassignment');
  await expect(issue(page, 'reassignment')).toBeVisible();
});

test('the link of the problem opens the election of the preferred leaders', async ({ page }) => {
  await page.goto('/c/flotte');
  await problems(page);
  await expect(issue(page, 'leaders_not_preferred')).toBeVisible({ timeout: 90_000 });
  await issue(page, 'leaders_not_preferred').click();
  await page.getByTestId('issue-leaders-link').click();
  await expect(page.getByTestId('cluster-leaders-action')).toHaveAttribute('aria-pressed', 'true');
  // the address is consumed: the form that closes does not open again
  await expect(page).not.toHaveURL(/act=leaders/);
  await page.getByTestId('cluster-leaders-action').click();
  await expect(page.getByTestId('cluster-leaders-action')).toHaveAttribute('aria-pressed', 'false');
  await page.waitForTimeout(1500);
  await expect(page.getByTestId('cluster-leaders-action')).toHaveAttribute('aria-pressed', 'false');
});

test('a link with act=leaders opens the election once, and is rid of it', async ({ page }) => {
  await page.goto('/c/flotte?act=leaders');
  await expect(page.getByTestId('cluster-leaders-action')).toHaveAttribute('aria-pressed', 'true');
  await expect(page).not.toHaveURL(/act=leaders/);
});

test('the operations are lines under the pad of the panel: the reassignment under way and the limit of rate', async ({ page }) => {
  await page.goto('/c/flotte');
  await problems(page);
  await expect(page.getByTestId('issue-op-reassignment')).toContainText('Réassignation en cours : 1 partition');
  await expect(page.getByTestId('issue-op-throttle')).toContainText('sur les brokers 1, 2, 3');
});

// v34, review of P1: at a past date an address that carries act=leaders is consumed without opening the form (kept behind the date, it
// would come up by itself on the way back to the present). The link « Élire » of a problem reads the same guard as the bar (`shut`).
test('at a past date act=leaders opens nothing, and is rid of it', async ({ page }) => {
  await page.goto(`/c/flotte?act=leaders&at=${Date.now()}`);
  await expect(page.getByTestId('actions-past')).toBeVisible();
  await expect(page).not.toHaveURL(/act=leaders/);
  await expect(page.getByTestId('cluster-leaders-action')).toHaveCount(0);
});
