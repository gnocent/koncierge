import { test, expect } from '@playwright/test';
import { issue, login } from './helpers';
import { problems } from './physique-helpers';

// A dedicated KRaft controller that does not answer is its own problem, not a lost broker (v17, B5, B8):
// a warning while the voters that answer are the majority, severe once they are not. The presets
// controllers-down (3002 silent, one of three) and controllers-down2 (3001 and 3002, two of three).

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('one silent controller of three: a warning, the quorum holds', async ({ page }) => {
  await page.goto('/c/controllers-down');
  await problems(page, 'controller_lost');
  const card = issue(page, 'controller_lost');
  await expect(card).toHaveCount(1);
  await expect(card).toContainText('Contrôleur 3002 muet');
  await expect(card).toHaveClass(/warn/);
  await expect(page.getByTestId('summary-band-verdict')).not.toHaveAttribute('data-niveau', 'bad');
  // A controller is no broker: nothing says it is lost, and the map does not draw it.
  await expect(issue(page, 'broker_lost')).toHaveCount(0);
  await expect(page.locator('[data-testid^="map-broker-300"]')).toHaveCount(0);
  // Taken, the line says its figures, what it means in its bubble, and names the controller without a link to a topic.
  await card.click();
  await expect(page.getByTestId('issues-panel')).toContainText('le quorum tient avec 2 votants sur 3');
  await card.hover();
  await expect(page.getByRole('tooltip')).toContainText('ni création de topic, ni élection de leader');
  await expect(page.getByTestId('issue-controller')).toHaveText('3002');
  // The simulator dates no fetch of a controller that is down: no date is told, none is invented.
  await expect(page.getByTestId('issue-controller-since')).toHaveCount(0);
  await expect(page.getByTestId('issue-controller')).not.toHaveAttribute('href', /.*/);
  await expect(page.getByTestId('issues-panel').getByRole('link', { name: /3002/ })).toHaveCount(0);
});

test('two silent controllers of three: severe, the quorum no longer answers', async ({ page }) => {
  // A real cluster does not answer the reading of the quorum once it has lost its majority: the
  // simulator does the same, and the card says the quorum no longer answers, not "1 voter out of 3".
  await page.goto('/c/controllers-down2');
  await problems(page, 'controller_lost');
  const card = issue(page, 'controller_lost');
  await expect(card).toHaveCount(1);
  await expect(card).toContainText('Le quorum des contrôleurs ne répond plus');
  await expect(card).toHaveClass(/severe/);
  await expect(page.getByTestId('summary-band-verdict')).toHaveAttribute('data-niveau', 'bad');
  await expect(issue(page, 'broker_lost')).toHaveCount(0);
  await expect(page.locator('[data-testid^="map-broker-300"]')).toHaveCount(0);
  // Taken, it names the controllers that were silent before the loss.
  await card.click();
  const panel = page.getByTestId('issues-panel');
  await expect(panel).toContainText('le quorum ne répond plus (3 votants connus) : plus aucun changement de métadonnées');
  await expect(panel).not.toContainText('1 votant sur 3');
  await expect(page.getByTestId('issue-controller')).toHaveText(['3001', '3002']);
  await card.hover();
  await expect(page.getByRole('tooltip')).toContainText('ni création de topic, ni élection de leader');
});

test('a cluster whose controllers all answer raises nothing', async ({ page }) => {
  await page.goto('/c/kafka4');
  await expect(page.getByTestId('summary-band-verdict')).toBeVisible();
  await expect(issue(page, 'controller_lost')).toHaveCount(0);
});
