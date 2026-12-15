import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The line « on screen » of the assistant block, and the questions that follow the object.
test.describe('assistant: the object of the screen', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 950 });
    await login(page, 'lecteur');
  });

  test('on a broker, the line names it and the cluster, and an example asks its question', async ({ page }) => {
    await page.goto('/c/demo/b/1');
    await page.getByTestId('assistant-toggle').click();
    const line = page.getByTestId('assistant-screen');
    await expect(line).toContainText('broker 1 · demo');
    await expect(line).toContainText('À l’écran');
    await expect(page.getByTestId('assistant-input')).toHaveAttribute('placeholder', 'Une question sur ce broker…');
    const example = page.getByRole('button', { name: 'Pourquoi est-il plus chargé que les autres ?' });
    await example.click();
    // As the general examples do, it sends the question.
    await expect(page.getByTestId('assistant-user')).toContainText('Pourquoi est-il plus chargé que les autres ?');
    // The line is at the head of the body: before the first exchange in the DOM, the screen it names still given.
    await expect(line).toBeVisible();
    const before = await page.evaluate(() => {
      const l = document.querySelector('[data-testid="assistant-screen"]');
      const x = document.querySelector('[data-testid="assistant-exchange"]');
      return !!l && !!x && !!(l.compareDocumentPosition(x) & Node.DOCUMENT_POSITION_FOLLOWING);
    });
    expect(before).toBe(true);
  });

  test('on a screen without object, no line and the general examples', async ({ page }) => {
    await page.goto('/');
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-notice')).toBeVisible();
    await expect(page.getByTestId('assistant-screen')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Est-ce que tout va bien ?' })).toBeVisible();
    await expect(page.getByTestId('assistant-input')).toHaveAttribute('placeholder', 'Posez une question sur vos clusters…');
  });

  test('changing screen with the assistant open updates the line', async ({ page }) => {
    await page.goto('/c/demo/b/1');
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-screen')).toContainText('broker 1 · demo');
    const go = (path: string) =>
      page.evaluate((p) => {
        history.pushState(null, '', p);
        dispatchEvent(new PopStateEvent('popstate'));
      }, path);
    await go('/c/demo');
    await expect(page.getByTestId('assistant-screen')).toContainText('cluster demo');
    await expect(page.getByTestId('assistant-screen')).not.toContainText('demo · demo');
    await go('/');
    await expect(page.getByTestId('assistant-screen')).toHaveCount(0);
  });
});
