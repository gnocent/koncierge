import { test, expect, type Page } from '@playwright/test';
import { issue, login } from './helpers';
import { problems } from './physique-helpers';

// A group whose members are assigned a topic that is written to and that has committed nothing on it (v19, step C5b). `noposition`
// is `small` with commandes.validees.v3, read by three groups (see serve.sh): commandes-notifications has members and never a
// position (the problem), commandes-facturation commits and audit-lecteur reads a silent topic (neither is told). The grace of
// five minutes is counted by the collection on its own clock, which the replay speeds up: the problem comes in about ten seconds.

// Set ASIDE_SHOTS to a folder to keep the captures of the human pass there.
async function shot(page: Page, name: string) {
  const dir = process.env.ASIDE_SHOTS;
  if (dir) await page.screenshot({ path: `${dir}/${name}.png` });
}

test.beforeEach(async ({ page }) => {
  test.setTimeout(150_000);
  await login(page);
});

test('the home names the group without a position and its topic, and not the witnesses', async ({ page }) => {
  await page.goto('/c/noposition');
  const card = issue(page, 'group_no_position');
  await problems(page);
  await expect(card).toHaveCount(1, { timeout: 90_000 });
  if (!(await card.isVisible())) await page.getByTestId('issues-lesser').click();
  await card.click();
  await expect(card).toContainText('1 consumer group n’a commité aucune position');
  const panel = page.getByTestId('issues-panel');
  await expect(panel).toContainText('commandes-notifications');
  await expect(panel).toContainText('commandes.validees.v3');
  await expect(panel).not.toContainText('commandes-facturation');
  await expect(panel).not.toContainText('audit-lecteur');
  await shot(page, '03a-groupe-sans-position-accueil');

  // The group of the problem leads to its page.
  await panel.getByRole('link', { name: /commandes-notifications/ }).click();
  await expect(page).toHaveURL(/\/c\/noposition\/g\/commandes-notifications/);
});

test('opened, the problem says what it is and what to do, and its group leads to its page', async ({ page }) => {
  await page.goto('/c/noposition?focus=group_no_position');
  await expect(issue(page, 'group_no_position')).toHaveCount(1, { timeout: 90_000 });
  await issue(page, 'group_no_position').hover();
  const help = page.getByRole('tooltip');
  await expect(help).toContainText('n’a commité aucune position');
  await expect(help).toContainText('depuis plus de cinq minutes');
  await expect(help).toContainText('supprimé puis recréé');
  await expect(help).toContainText('Redémarrez les consommateurs du consumer group');
  await expect(help).toContainText('signalé aussi');
  const objects = page.locator('.objects');
  await expect(objects).toContainText('commandes-notifications');
  await expect(objects).toContainText('1 topic');
  await expect(objects).not.toContainText('commandes-facturation');
  await expect(objects).not.toContainText('audit-lecteur');
  await shot(page, '03b-groupe-sans-position-deplie');

  await objects.getByRole('link', { name: 'commandes-notifications' }).click();
  await expect(page).toHaveURL(/\/c\/noposition\/g\/commandes-notifications/);
  await expect(page.locator('.entete.objet h1')).toContainText('commandes-notifications');
});
