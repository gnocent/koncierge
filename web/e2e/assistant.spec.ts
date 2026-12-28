import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';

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
    // On the screen of a topic the examples are those of a topic (0.37): the general ones are on a screen without an object.
    await page.goto('/');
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
    // The last block of the column on the right, under the header and within the window.
    await expect(page.getByTestId('side-panel').getByTestId('assistant-panel')).toBeVisible();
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

  test('folding the block does not stop the answer, and keeps the question being typed', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Quel est le plus gros topic, lentement ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-thinking')).toBeVisible();
    await page.getByTestId('assistant-input').fill('La suite de ma question');
    // Folded by its title: the block is gone, the answer goes on.
    await page.getByTestId('side-assistant-title').click();
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await page.getByTestId('side-assistant-title').click();
    await expect(page.getByTestId('assistant-input')).toHaveValue('La suite de ma question');
    await expect(page.getByTestId('assistant-assistant').last()).toContainText('le plus gros topic est clickstream');
    await expect(page.getByTestId('assistant-panel')).not.toContainText('Réponse arrêtée.');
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

  test('a table wider than the panel slides, and no word or number of it is cut', async ({ page }) => {
    await page.goto('/c/demo');
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Fais-moi un large tableau des consumer groups en retard');
    await page.getByTestId('assistant-input').press('Enter');
    const table = page.getByTestId('assistant-assistant').last().locator('table');
    await expect(table.locator('tbody tr')).toHaveCount(2);
    // A piece between two spaces (or hyphens, where a name may go on the next line) is drawn on one line.
    const cut = await table.evaluate((el) => {
      const out: string[] = [];
      const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      while (walk.nextNode()) {
        const n = walk.currentNode as Text;
        for (const m of n.data.matchAll(/[^ -]+/g)) {
          const r = document.createRange();
          r.setStart(n, m.index);
          r.setEnd(n, m.index + m[0].length);
          if (new Set([...r.getClientRects()].filter((q) => q.width > 0).map((q) => Math.round(q.top))).size > 1) out.push(m[0]);
        }
      }
      return out;
    });
    expect(cut).toEqual([]);
    await expect(table.locator('td').nth(1)).toHaveText(/^1.859.677$/);
    const box = await table.evaluate((el) => [el.parentElement!.clientWidth, el.closest('[data-testid="assistant-assistant"]')!.scrollWidth, el.closest('[data-testid="assistant-assistant"]')!.clientWidth]);
    expect(box[1]).toBeLessThanOrEqual(box[2] + 1);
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

  test('at 1280 px the open block does not make the page scroll sideways and leaves it at least 832 px', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/demo');
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('side-panel').getByTestId('assistant-panel')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    const main = await page.locator('main').first().boundingBox();
    expect(main && main.width >= 832, JSON.stringify(main)).toBe(true);
  });

  test('at 1000 px the open block is laid over the page, and the menu of the account opens above it', async ({ page }) => {
    await page.setViewportSize({ width: 1000, height: 900 });
    await page.goto('/c/atelier');
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
    await expect(page.getByTestId('side-panel')).toHaveCSS('position', 'fixed');
    // A click that reaches the zone button proves that nothing of the block covers the menu of the account.
    await prefs(page).zone('utc');
    await expect(page.getByTestId('zone-utc')).toHaveAttribute('aria-pressed', 'true');
    await prefs(page).zone('local');
    await expect(page.getByTestId('zone-local')).toHaveAttribute('aria-pressed', 'true');
  });

  test('on the fleet screen the open block has the height of the column, the list of the screen folded under a title', async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 950 });
    await page.goto('/');
    const detail = page.getByTestId('side-detail');
    await expect(detail).toBeVisible();
    await expect(detail.getByRole('button', { name: 'Détail', exact: true })).toHaveCount(0);
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
    // The list of this screen has no title of its own: left open under the assistant, it took the column and the block had no height.
    const block = await page.getByTestId('side-assistant').boundingBox();
    expect(block && block.height >= 400, JSON.stringify(block)).toBe(true);
    await detail.getByRole('button', { name: 'Détail', exact: true }).click();
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await expect(detail.getByRole('button', { name: 'Détail', exact: true })).toHaveCount(0);
  });

  test('a column with nothing to say stays the rail of 40 px until the assistant is opened, and goes back to it once folded', async ({ page }) => {
    await page.goto('/c/demo/journal');
    const panel = page.getByTestId('side-panel');
    await expect(page.getByTestId('assistant-toggle')).toBeVisible();
    await expect(page.getByTestId('side-preview')).toHaveCount(0);
    await expect(page.getByTestId('side-detail')).toHaveCount(0);
    await expect(page.getByTestId('side-todo')).toHaveCount(0);
    await expect(page.getByTestId('side-assistant')).toHaveCount(0);
    await expect.poll(async () => (await panel.boundingBox())?.width).toBe(40);
    await page.getByTestId('assistant-toggle').click();
    await expect(panel.getByTestId('side-assistant').getByTestId('assistant-panel')).toBeVisible();
    await page.getByTestId('side-assistant-title').click();
    await expect(page.getByTestId('side-assistant')).toHaveCount(0);
    await expect.poll(async () => (await panel.boundingBox())?.width).toBe(40);
  });

  test('the title « Que faire ? » folded under the open assistant carries the count of its tips; nothing once it is open', async ({ page }) => {
    // A screen with a tip: the journal that does not follow the ACLs says so in « Que faire ? ».
    await page.route('**/api/v1/clusters/demo/security', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      body.acls.tracking = { state: 'denied' };
      await route.fulfill({ response: r, json: body });
    });
    await page.goto('/c/demo/events');
    const todo = page.getByTestId('side-todo');
    await expect(todo).toBeVisible();
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
    await expect(page.getByTestId('side-todo-count')).toHaveText(/^\d+ conseils?$/);
    await todo.getByRole('button').first().click();
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await expect(page.getByTestId('side-todo-count')).toHaveCount(0);
  });

  test('without a configured assistant the column is as before: no block, no button, the rail on a screen with nothing to say', async ({ page }) => {
    // The session says what is configured: here it is answered without its assistant.
    await page.route('**/api/v1/session', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      delete body.assistant;
      await route.fulfill({ response: r, json: body });
    });
    await page.goto('/c/demo/journal');
    const panel = page.getByTestId('side-panel');
    await expect(panel).toBeVisible();
    await expect(page.getByTestId('assistant-toggle')).toHaveCount(0);
    await expect(page.getByTestId('side-assistant')).toHaveCount(0);
    await expect.poll(async () => (await panel.boundingBox())?.width).toBe(40);
    // A screen with something to say keeps its sections, without the block.
    await page.goto('/c/demo/b/1');
    await expect(page.getByTestId('side-todo')).toBeVisible();
    await expect(page.getByTestId('side-assistant')).toHaveCount(0);
  });

  test('an object clicked in the page opens its detail and folds the block, the conversation kept', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Qui es-tu ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-assistant')).toContainText('Je suis fake');
    // A line that is not the one the column shows by default.
    const other = page.locator('[data-testid="alert"][data-count="1"][aria-pressed="false"]').first();
    await expect(other).toBeVisible({ timeout: 45_000 });
    const id = (await other.getAttribute('data-ids'))!;
    await page.locator(`[data-testid="alert"][data-ids="${id}"]`).click();
    await expect(page.getByTestId('side-detail').getByTestId('alert-head')).toHaveAttribute('data-id', id);
    await expect(page.getByTestId('side-assistant-title')).toHaveAttribute('aria-expanded', 'false');
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await page.getByTestId('side-assistant-title').click();
    await expect(page.getByTestId('side-assistant-title')).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByTestId('assistant-user')).toHaveCount(1);
    await expect(page.getByTestId('assistant-assistant')).toContainText('Je suis fake');
  });

  // A screen that always draws an object: the click changes it, no detail appears.
  test('another object clicked on a screen that already shows one folds the block; the assistant opened again stays', async ({ page }) => {
    await page.goto('/c/banc/org?tab=topics&as=table');
    await expect(page.getByTestId('side-detail')).toBeVisible();
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
    const row = page.locator('[data-table] tbody tr').nth(3);
    const name = (await row.getByRole('link').first().textContent())!.trim();
    await row.click();
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await expect(page.getByTestId('side-detail')).toContainText(name.slice(0, 8));
    await page.getByTestId('side-assistant-title').click();
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
  });

  // The exchanges fold (v37): a question and its answers under one title, the last one open.
  async function ask(page: Page, question: string) {
    await page.getByTestId('assistant-input').fill(question);
    await page.getByTestId('assistant-input').press('Enter');
  }

  test('the first of two exchanges is folded under its question, the last open; a click on the title opens it, its chart within the block', async ({ page }) => {
    // The curve is read from the past of the demo cluster: two readings at least.
    await expect
      .poll(async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/demo/series?kind=group_total&key=analytics&step=300&from=${now - 3_600_000}&to=${now}`);
        return r.ok() ? ((await r.json()).points?.length ?? 0) : 0;
      }, { timeout: 60_000, intervals: [1000] })
      .toBeGreaterThan(1);
    await page.getByTestId('assistant-toggle').click();
    await ask(page, 'Montre la courbe du retard');
    await expect(page.getByTestId('answer-chart')).toBeVisible();
    await ask(page, 'Qui es-tu ?');
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(2);

    const titles = page.getByTestId('assistant-exchange-title');
    await expect(titles).toHaveCount(2);
    await expect(titles.first()).toHaveAttribute('aria-expanded', 'false');
    await expect(titles.last()).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByTestId('assistant-assistant').first()).toBeHidden();
    await expect(page.getByTestId('assistant-assistant').last()).toBeVisible();

    await titles.first().click();
    await expect(titles.first()).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByTestId('assistant-assistant').first()).toBeVisible();
    const chart = await page.getByTestId('answer-chart').boundingBox();
    const block = await page.getByTestId('side-assistant').boundingBox();
    expect(chart && block && chart.width > 0 && chart.x + chart.width <= block.x + block.width + 1, JSON.stringify({ chart, block })).toBe(true);
  });

  test('the title of the folded block carries the state: the answer in the making, then the count of exchanges; nothing for an empty conversation', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    const state = page.getByTestId('side-assistant-state');
    // Empty conversation, block folded: no state.
    await page.getByTestId('side-assistant-title').click();
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await expect(state).toHaveCount(0);

    await page.getByTestId('side-assistant-title').click();
    await ask(page, 'Quel est le plus gros topic, lentement ?');
    await expect(page.getByTestId('assistant-thinking')).toBeVisible();
    await page.getByTestId('side-assistant-title').click();
    await expect(page.getByTestId('assistant-panel')).toHaveCount(0);
    await expect(state).not.toHaveText('');
    // The answer ends while the block is folded: the state counts the exchanges.
    await expect(state).toContainText('1 échange', { timeout: 15_000 });
  });

  test('the error of the model is in the last exchange, and another model can be asked the question again', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await ask(page, 'Qui es-tu ?');
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(1);
    await ask(page, 'provoque une erreur');
    const error = page.getByTestId('assistant-error');
    await expect(error).toContainText('503');
    await expect(page.getByTestId('assistant-exchange').last().getByTestId('assistant-error')).toBeVisible();
    await expect(page.getByTestId('assistant-exchange').first().getByTestId('assistant-error')).toHaveCount(0);
    // The model that failed is the one chosen: nothing to ask again; with the other chosen, the question can be asked to it.
    await expect(page.getByTestId('assistant-again')).toHaveCount(0);
    await page.getByTestId('assistant-models').getByRole('button').nth(1).click();
    await expect(page.getByTestId('assistant-exchange').last().getByTestId('assistant-again')).toBeVisible();
  });

  test('an exchange that failed keeps its error after other questions', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await ask(page, 'provoque une erreur');
    await expect(page.getByTestId('assistant-error')).toContainText('503');
    await ask(page, 'Qui es-tu ?');
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(1);
    const exchanges = page.getByTestId('assistant-exchange');
    await expect(exchanges).toHaveCount(2);
    await expect(exchanges.first().getByTestId('assistant-error')).toContainText('503');
    await expect(exchanges.last().getByTestId('assistant-error')).toHaveCount(0);
  });

  test('a long question without a space does not widen the block, folded or open, and stays whole once opened', async ({ page }) => {
    const long = `${'q'.repeat(60)} ${'w'.repeat(60)}${'x'.repeat(70)} ${'y'.repeat(40)}`;
    expect(long.length).toBeGreaterThanOrEqual(200);
    await page.getByTestId('assistant-toggle').click();
    const block = page.getByTestId('side-assistant');
    const fits = () => block.evaluate((e) => e.scrollWidth <= e.clientWidth);
    await ask(page, long);
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(1);
    expect(await fits()).toBe(true);
    await ask(page, 'Qui es-tu ?');
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(2);
    // The long exchange is now folded.
    const first = page.getByTestId('assistant-exchange-title').first();
    await expect(first).toHaveAttribute('aria-expanded', 'false');
    expect(await fits()).toBe(true);
    await first.click();
    await expect(first).toHaveAttribute('aria-expanded', 'true');
    expect(await fits()).toBe(true);
    await expect(page.getByTestId('assistant-user').first()).toHaveText(long);
  });

  test('the notice shows in an empty conversation and goes behind its tip after the first exchange', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-notice')).toBeVisible();
    await expect(page.getByTestId('assistant-notice-tip')).toHaveCount(0);
    await ask(page, 'Qui es-tu ?');
    await expect(page.getByTestId('assistant-assistant')).toHaveCount(1);
    await expect(page.getByTestId('assistant-notice')).toHaveCount(0);
    await expect(page.getByTestId('assistant-notice-tip')).toBeVisible();
  });
});
