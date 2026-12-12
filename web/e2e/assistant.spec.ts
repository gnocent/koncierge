import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The chat panel, on the scripted endpoint of fake-llm.mjs.
test.describe('assistant panel', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 950 });
    await login(page, 'lecteur');
  });

  test('answers with the link of a screen, which opens it, the conversation kept', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    const panel = page.getByTestId('assistant-panel');
    await expect(panel).toBeVisible();
    await expect(page.getByTestId('assistant-notice')).toContainText('jamais');

    await page.getByTestId('assistant-input').fill('Quel est le plus gros topic du cluster demo ?');
    await page.getByTestId('assistant-input').press('Enter');
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer).toContainText('Le plus gros topic est');
    await expect(answer.locator('.step')).toHaveText(['list_topics']);
    const link = answer.getByRole('link');
    const href = await link.getAttribute('href');
    expect(href).toMatch(/^\/c\/demo\/t\/[\w.-]+$/);

    // A short answer with one link opens its screen; the panel stays, with
    // its conversation.
    await expect(page).toHaveURL(new RegExp(`${href}$`));
    await expect(panel).toBeVisible();
    await expect(page.getByTestId('assistant-user')).toHaveCount(1);
    await page.reload();
    await expect(page.getByTestId('assistant-assistant')).toContainText('Le plus gros topic est');

    await page.getByTestId('assistant-new').click();
    await expect(page.getByTestId('assistant-user')).toHaveCount(0);
    await page.getByRole('button', { name: 'Est-ce que tout va bien ?' }).click();
    await expect(page.getByTestId('assistant-assistant')).toContainText('Tout va bien sur');
  });

  test('reads the registry and Kafka Connect with tools that only read: the schema of a topic, why a connector fails', async ({ page }) => {
    await page.goto('/c/atelier');
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Quel schéma pour orders ?');
    await page.getByTestId('assistant-input').press('Enter');
    const schema = page.getByTestId('assistant-assistant').last();
    await expect(schema).toContainText('orders est écrit avec orders-key et orders-value');
    await expect(schema.locator('.step')).toHaveText(['schemas']);
    // The one link of the answer is the Schemas tab of the topic.
    await expect(page).toHaveURL(/\/c\/atelier\/t\/orders\?tab=config&view=schemas$/);

    await page.getByTestId('assistant-input').fill('Pourquoi le connecteur audit-sink est en échec ?');
    await page.getByTestId('assistant-input').press('Enter');
    const connector = page.getByTestId('assistant-assistant').last();
    await expect(connector).toContainText('Le connecteur audit-sink échoue : org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded');
    await expect(connector).toContainText('Schema 7 not found');
    await expect(connector.locator('.step')).toHaveText(['connectors']);
    await expect(page).toHaveURL(/\/c\/atelier\/connect\/main\/audit-sink$/);

    // Nothing ran: the task is still failed, as the API says it.
    const detail = await (await page.request.get('/api/v1/clusters/atelier/connect/main/audit-sink')).json();
    expect(detail.tasks.map((t: { state: string }) => t.state)).toEqual(['RUNNING', 'FAILED']);
  });

  test('writes the answer as it comes, a mark moving while it looks, its links as buttons', async ({ page }) => {
    await page.goto('/c/demo');
    await page.getByTestId('assistant-toggle').click();
    // Laid on the screens, apart from the top and the edge, within the window.
    const box = await page.getByTestId('assistant-panel').boundingBox();
    const header = await page.locator('header').first().boundingBox();
    expect(box && header && box.y > header.y + header.height && box.x + box.width <= 1500 - 8 && box.y + box.height <= 950 - 8).toBe(true);

    await page.getByTestId('assistant-input').fill('Quel est le plus gros topic, lentement ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-thinking')).toContainText('consulte Koncierge');
    await expect(page.getByTestId('assistant-thinking').locator('.dots i')).toHaveCount(3);
    // The first words show before the answer is over.
    await expect(page.getByTestId('assistant-live')).toContainText('Après examen');
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(0);
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer).toContainText('l’essentiel des données');
    await expect(page.getByTestId('assistant-live')).toHaveCount(0);
    // Two links: nothing opens by itself; a link is a button that answers the hover.
    await expect(page).toHaveURL(/\/c\/demo$/);
    const link = answer.getByRole('link').first();
    const still = await link.evaluate((a) => getComputedStyle(a).backgroundColor);
    await link.hover();
    await expect.poll(() => link.evaluate((a) => getComputedStyle(a).backgroundColor)).not.toBe(still);
  });

  test('an answer in the making can be stopped: the button Arrêter takes the place of Envoyer, nothing is added, the panel says so', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Quel est le plus gros topic, lentement ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-thinking')).toBeVisible();
    await page.getByTestId('assistant-stop').click();
    await expect(page.getByTestId('assistant-panel')).toContainText('Réponse arrêtée.');
    await expect(page.getByTestId('assistant-thinking')).toHaveCount(0);
    await expect(page.getByTestId('assistant-stop')).toHaveCount(0);
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(0);
    // The question stays; the next one is answered.
    await expect(page.getByTestId('assistant-user')).toHaveCount(1);
    await page.getByTestId('assistant-input').fill('Quel est le plus gros topic du cluster demo ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-assistant').last()).toContainText('Le plus gros topic est');
  });

  test('one link opens its screen whatever the length of the answer; a link to no screen stays text', async ({ page }) => {
    await page.goto('/c/demo');
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Une réponse longue, stp');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-assistant').last()).toContainText('Voir orders');
    await expect(page).toHaveURL(/\/c\/demo\/t\/orders$/);

    // Links a model wrote itself, to no screen: text; the one real link opens.
    await page.getByTestId('assistant-input').fill('Un lien inventé');
    await page.getByTestId('assistant-input').press('Enter');
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer).toContainText('Voir orders, le broker et le cluster');
    await expect(answer.getByRole('link')).toHaveCount(1);
    await expect(answer.getByRole('link')).toHaveAttribute('href', '/c/demo');
    await expect(page).toHaveURL(/\/c\/demo$/);
  });

  test('a table of an answer is a table, a block of code in a fixed font', async ({ page }) => {
    await page.goto('/c/demo');
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Fais-moi un tableau des topics lus par plusieurs groupes');
    await page.getByTestId('assistant-input').press('Enter');
    const answer = page.getByTestId('assistant-assistant').last();
    const table = answer.locator('table');
    await expect(table.locator('th')).toHaveText(['Topic', 'Groupes', 'Retard']);
    await expect(table.locator('tbody tr')).toHaveCount(2);
    await expect(table.locator('tbody tr').first().getByRole('link')).toHaveAttribute('href', '/c/demo/t/orders');
    await expect(table.locator('td').nth(2)).toHaveCSS('text-align', 'right');
    await expect(answer.locator('pre code')).toContainText('kafka-consumer-groups.sh --describe');
    expect(await answer.locator('pre').evaluate((e) => getComputedStyle(e).fontFamily)).toMatch(/mono/i);
    await expect(answer).not.toContainText('|---|');
  });

  test('with several models, the person picks one, sees which answered, and asks another the same question', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    const models = page.getByTestId('assistant-models').getByRole('button');
    await expect(models).toHaveText(['Modèle A', 'Modèle B']);
    await expect(models.first()).toHaveAttribute('aria-pressed', 'true');

    await page.getByTestId('assistant-input').fill('Qui es-tu ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-assistant')).toContainText('Je suis fake, après 0 réponse.');
    await expect(page.getByTestId('assistant-by')).toHaveText('Modèle A');
    await expect(page.getByTestId('assistant-again')).toHaveCount(0);

    // Another model: the same question, without the answer of the first.
    await models.nth(1).click();
    await expect(models.nth(1)).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('assistant-again').click();
    const answers = page.getByTestId('assistant-assistant');
    await expect(answers).toHaveCount(2);
    await expect(answers.last()).toContainText('Je suis fake-b, après 0 réponse.');
    await expect(page.getByTestId('assistant-by')).toHaveText(['Modèle A', 'Modèle B']);
    await expect(page.getByTestId('assistant-user')).toHaveCount(1);
    await expect(page.getByTestId('assistant-again')).toHaveCount(0);

    // The next question goes with one answer per question: the last one.
    await page.getByTestId('assistant-input').fill('Qui es-tu encore ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(answers).toHaveCount(3);
    await expect(answers.last()).toContainText('Je suis fake-b, après 1 réponse.');

    // The choice outlives the page.
    await page.reload();
    await expect(page.getByTestId('assistant-models').getByRole('button').nth(1)).toHaveAttribute('aria-pressed', 'true');
  });

  test('says when the endpoint fails, and shows no foreign markup or link', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('provoque une erreur');
    await page.getByRole('button', { name: 'Envoyer' }).click();
    await expect(page.getByTestId('assistant-error')).toContainText('503');

    await page.getByTestId('assistant-input').fill('un piège');
    await page.getByRole('button', { name: 'Envoyer' }).click();
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer).toContainText('Voir ailleurs, là, encore et ici');
    await expect(answer.locator('img')).toHaveCount(0);
    await expect(answer.getByRole('link')).toHaveCount(1);
    await expect(answer.getByRole('link')).toHaveAttribute('href', '/c/demo');
    expect(await page.evaluate(() => (window as unknown as { pwned?: number }).pwned)).toBeUndefined();
  });
});
