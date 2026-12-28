import { expect, test } from '@playwright/test';
import { login } from './helpers';

// What a link from another axis reduces the screen to is said in the title, and its cross takes it off.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const critere = (page: import('@playwright/test').Page, param: string) => page.locator(`[data-testid="critere"][data-param="${param}"]`);

test('the alerts of a topic: the pill says it, the cross takes it off', async ({ page }) => {
  await page.goto('/c/banc/alerts?on=topic%3Aorders');
  await expect(critere(page, 'on')).toContainText('orders');
  await page.getByTestId('critere-off-on').click();
  await expect(page).not.toHaveURL(/[?&]on=/);
});

test('the events of a broker: the pill says it, the cross takes subject and of off', async ({ page }) => {
  await page.goto('/c/banc/events?subject=1&of=broker');
  await expect(critere(page, 'subject')).toContainText('broker');
  await page.getByTestId('critere-off-subject').click();
  await expect(page).not.toHaveURL(/subject=|of=/);
});

test('the rights of a topic to the letter, and the accounts of a team', async ({ page }) => {
  await page.goto('/c/banc/security?tab=acls&type=topic&name=clickstream&match=resource');
  await expect(critere(page, 'name')).toContainText('clickstream');
  await page.getByTestId('critere-off-name').click();
  await expect(page).not.toHaveURL(/name=|match=/);
  await page.goto('/c/banc/security?tab=users&team=sales');
  await expect(critere(page, 'team')).toContainText('sales');
  await page.getByTestId('critere-off-team').click();
  await expect(page).not.toHaveURL(/team=/);
});

test('the notes of a team', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&about=team%3Asales');
  await expect(critere(page, 'about')).toContainText('sales');
  await page.getByTestId('critere-off-about').click();
  await expect(page).not.toHaveURL(/about=/);
});

test('the brokers of a rack are told by its name, on the lists as on the flow', async ({ page }) => {
  await page.goto('/c/banc/org?tab=topics&broker=1,2&on=rack%3Ar1');
  await expect(critere(page, 'broker')).toContainText('sur le rack r1');
  await page.getByTestId('critere-off-broker').click();
  await expect(page).not.toHaveURL(/[?&](broker|on)=/);
});

test('the flow of a broker says it in its title, and zooms out of it on the same view', async ({ page }) => {
  await page.goto('/c/banc/flow?view=physical&broker=1');
  const crumbs = page.getByRole('navigation', { name: 'Position dans la hiérarchie' });
  await expect(crumbs).toContainText('broker 1');
  await crumbs.getByRole('link', { name: 'Zoom arrière : Flux', exact: true }).click();
  await expect(page).not.toHaveURL(/broker=/);
  await expect(page).toHaveURL(/view=physical/);
});

test('exchanges reduced to a name that the cluster does not have say it, and give the whole back', async ({ page }) => {
  await page.goto('/c/banc?by=exchanges&family=nowhere');
  await expect(page.getByTestId('board-exchanges-gone')).toContainText('nowhere');
  await page.getByTestId('board-exchanges-all').click();
  await expect(page).not.toHaveURL(/family=/);
  await expect(page.getByTestId('board-exchanges')).toBeVisible();
});
