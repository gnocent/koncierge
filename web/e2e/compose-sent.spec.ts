import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { composeURL, MAIL, startComposeServer, type ComposeServer } from './compose-server';

// The frise « Envoyés » of the composed message (figure 10, lot J1a of v33), on the real server of the suite whose relay is the local
// receiver of compose-smtp.ts: nothing leaves the machine. The journal belongs to the server, so the tests run in order, serially, and each
// one reads its own send by its subject; each test makes its own draft and sends it by the API, as the screen does (read, then send).
test.describe.configure({ mode: 'serial' });

const csrf = async (page: Page) => ((await (await page.request.get('/api/v1/session')).json()) as { csrf?: string }).csrf ?? '';

/** A draft with one photo, read and sent through the API to the channel; returns the state the send came to (a refusal and a lost answer are errors of the server, told by their code). */
async function sendMail(page: Page, subject: string, channel: string): Promise<string> {
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
  const made = await page.request.post('/api/v1/messages/drafts', { headers, data: { lang: 'fr', template: '', subject, channels: [channel] } });
  const id = ((await made.json()) as { id: number }).id;
  const photo = await page.request.post(`/api/v1/messages/drafts/${id}/pieces`, { headers, data: { kind: 'fleet', clusters: [], object: '', at: Date.now(), title: 'Retard', lines: ['une ligne'], link: '/' } });
  expect(photo.ok()).toBe(true);
  const read = await page.request.post(`/api/v1/messages/drafts/${id}/preview`, { headers, data: { channels: [channel] } });
  const { token } = (await read.json()) as { token: string };
  const sent = await page.request.post(`/api/v1/messages/drafts/${id}/send`, { headers, data: { token } });
  const text = await sent.text();
  await page.request.delete(`/api/v1/messages/drafts/${id}`, { headers });
  return text.includes('message_result_unknown') ? 'unknown' : text.includes('send_failed') ? 'failed' : ((JSON.parse(text) as { state?: string }).state ?? text);
}

/** The captures of the screen at the two widths of the review, kept outside the repository (KC_SHOTS names the folder). */
async function shots(page: Page, name: string) {
  const dir = process.env.KC_SHOTS;
  if (!dir) return;
  for (const theme of ['light', 'dark']) {
    await page.evaluate((v) => document.documentElement.setAttribute('data-theme', v), theme);
    for (const width of [1280, 1500]) {
      await page.setViewportSize({ width, height: 900 });
      await page.screenshot({ path: `${dir}/${name}-${theme}-${width}.png`, fullPage: true });
    }
  }
}

/** The marks of the line of a channel. */
const marks = (page: Page, channel: string) => page.locator(`[data-testid="sent-mark"][data-channel="${channel}"]`);

test.describe('envoyés', () => {
  test.use({ baseURL: composeURL });
  let server: ComposeServer;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    server = await startComposeServer();
  });
  test.afterAll(async () => {
    await server?.stop();
  });
  test.beforeEach(async () => {
    test.setTimeout(120_000);
    server.smtp.reset();
  });

  test('envoyés : nothing sent says so, with the three periods; a reader, to whom the journal shows no line, sees none; a journal that cannot be read says why and retries', async ({ page, browser }) => {
    await login(page);
    await page.goto('/courriers?tab=sent');
    // The super administrator who operates every cluster reads the whole journal: nothing is nothing.
    await expect(page.getByTestId('sent-empty')).toContainText('Aucun courrier parti en 7 jours');
    await expect(page.getByTestId('sent-empty')).not.toContainText('puissiez voir');
    await expect(page.getByTestId('sent-frise')).toHaveCount(0);
    for (const span of ['24 h', '7 jours', '30 jours']) await expect(page.getByRole('button', { name: span })).toBeVisible();
    // A reading that fails (the network) is said, with its cause, and the retry reads again.
    let down = true;
    await page.route('**/api/v1/messages/outgoing*', (route) => (down ? route.abort() : route.continue()));
    await page.getByRole('button', { name: '30 jours' }).click();
    await expect(page.getByTestId('sent-failed')).toContainText('Le journal n’a pas pu être lu');
    down = false;
    await page.getByTestId('sent-retry').click();
    await expect(page.getByTestId('sent-empty')).toBeVisible();
    // alice operates one cluster of several: the server leaves lines out without a word, so the screen cannot say « nothing », only « nothing that you can see ».
    const some = await browser.newContext({ baseURL: composeURL });
    const alice = await some.newPage();
    await login(alice, 'alice');
    await alice.goto('/courriers?tab=sent');
    await expect(alice.getByTestId('sent-empty')).toContainText('Aucun courrier parti en 7 jours, ou aucun que vous puissiez voir');
    await some.close();
    // The reader of the suite operates nothing: the journal is not theirs, and the screen says so instead of « nothing sent ».
    const ctx = await browser.newContext({ baseURL: composeURL });
    const reader = await ctx.newPage();
    await login(reader, 'lecteur');
    await reader.goto('/courriers?tab=sent');
    await expect(reader.getByTestId('sent-reserved')).toContainText('Ces envois se lisent avec le rôle opérateur');
    await expect(reader.getByTestId('sent-empty')).toHaveCount(0);
    await ctx.close();
  });

  test('envoyés : a delivered mail is an envelope on the line of its team; a click reads it as it went, with its text on demand; the keyboard does the same', async ({ page }) => {
    await login(page);
    expect(await sendMail(page, 'Retard de billing-sink', 'team:payments:mail')).toBe('sent');
    await page.goto('/courriers?tab=sent');
    // Every channel set has its line, silent or not: that of the team is named after it, with its kind.
    const row = page.locator('[data-testid="sent-row"][data-channel="team:payments:mail"]');
    await expect(row).toContainText('payments');
    await expect(row).toHaveAccessibleName('payments, courriel, 2 adresses');
    const mark = marks(page, 'team:payments:mail').first();
    await expect(mark).toHaveAttribute('data-state', 'sent');
    await mark.click();
    const line = page.getByTestId('sent-line').filter({ hasText: 'Retard de billing-sink' });
    await expect(line.getByTestId('sent-info')).toContainText('par admin');
    await expect(line.getByTestId('sent-info')).toContainText('2 adresses · 1 photo · aucune donnée de message jointe');
    await expect(line.getByTestId('sent-outcome')).toHaveText('Remis au relais');
    // The shortcuts go to the clusters of the send, in the interface.
    await expect(line.getByTestId('sent-object-link').first()).toHaveAttribute('href', /^\/c\/[^/]+$/);
    // The envelope has a body in both themes: a paper and an outline, not the flap alone.
    for (const theme of ['light', 'dark']) {
      await page.evaluate((v) => document.documentElement.setAttribute('data-theme', v), theme);
      const body = mark.locator('rect').first();
      const css = await body.evaluate((el) => ({ fill: getComputedStyle(el).fill, stroke: getComputedStyle(el.parentElement!.querySelector('path')!).stroke }));
      expect(css.fill).not.toBe('none');
      expect(css.stroke).not.toBe('none');
      expect(css.fill).not.toBe(css.stroke);
    }
    await expect(line.getByTestId('sent-text')).toHaveCount(0);
    await line.getByTestId('sent-text-btn').click();
    await expect(line.getByTestId('sent-text')).toContainText('Retard');
    // The keyboard: the mark takes the focus and Enter opens the send; the period changes the reading, not the frise's reach to the send.
    await page.reload();
    await marks(page, 'team:payments:mail').first().focus();
    await page.keyboard.press('Enter');
    await expect(page.getByTestId('sent-line').filter({ hasText: 'Retard de billing-sink' })).toBeVisible();
    await page.getByRole('button', { name: '24 h' }).click();
    await expect(marks(page, 'team:payments:mail').first()).toBeVisible();
  });

  test('envoyés : a refused mail is drawn as failed and tells the address the relay refused; a mail whose answer was lost is « peut-être parti »', async ({ page }) => {
    await login(page);
    server.smtp.refuse(MAIL.sales[0]);
    expect(await sendMail(page, 'Stock bas', 'team:sales:mail')).toBe('failed');
    server.smtp.reset();
    server.smtp.cutAfterData(true);
    expect(await sendMail(page, 'Alerte en copie', 'mail')).toBe('unknown');
    server.smtp.cutAfterData(false);
    await page.goto('/courriers?tab=sent');
    const failed = marks(page, 'team:sales:mail').first();
    await expect(failed).toHaveAttribute('data-state', 'failed');
    // Each state has its own drawing besides its colour: the failure a thicker outline than a mail delivered, the unknown fate a dashed one.
    const outline = (mark: Locator) => mark.locator('rect').first().evaluate((el) => ({ wide: parseFloat(getComputedStyle(el).strokeWidth), dashed: getComputedStyle(el).strokeDasharray !== 'none' }));
    const [gone, no, maybe] = [await outline(marks(page, 'team:payments:mail').first()), await outline(failed), await outline(marks(page, 'mail').first())];
    expect([gone.dashed, no.dashed, maybe.dashed]).toEqual([false, false, true]);
    expect(no.wide).toBeGreaterThan(gone.wide);
    await failed.click();
    await expect(page.getByTestId('sent-outcome')).toContainText(`Le relais refuse ${MAIL.sales[0]}`);
    const unknown = marks(page, 'mail').first();
    await expect(unknown).toHaveAttribute('data-state', 'unknown');
    await unknown.click();
    await expect(page.getByTestId('sent-outcome')).toContainText('Peut-être parti.');
    // One address is « 1 adresse », not « 1 adresses ».
    await expect(page.getByTestId('sent-line').filter({ hasText: 'Alerte en copie' }).getByTestId('sent-info')).toContainText('1 adresse ·');
    await shots(page, 'envoyes-etats');
  });

  test('envoyés : two mails that touch make a stack with its number, which reads both; the alerts of the period stand behind', async ({ page }) => {
    await login(page);
    expect(await sendMail(page, 'Premier point', 'team:payments:mail')).toBe('sent');
    expect(await sendMail(page, 'Second point', 'team:payments:mail')).toBe('sent');
    await page.goto('/courriers?tab=sent');
    const stack = marks(page, 'team:payments:mail').last();
    const n = Number(await stack.getAttribute('data-n'));
    expect(n).toBeGreaterThanOrEqual(2);
    await expect(stack).toHaveAccessibleName(new RegExp(`${n} envois rapprochés`));
    await stack.click();
    await expect(page.getByTestId('sent-line')).toHaveCount(n);
    await expect(page.getByTestId('sent-line').filter({ hasText: 'Premier point' })).toBeVisible();
    await expect(page.getByTestId('sent-line').filter({ hasText: 'Second point' })).toBeVisible();
    await shots(page, 'envoyes-frise');
    // The alerts sent are bars of the same lines (none is invented: each one is of the server's answer, which holds no other).
    const now = Date.now();
    const { alerts } = (await (await page.request.get(`/api/v1/messages/outgoing?from=${now - 7 * 86_400_000}&to=${now}`)).json()) as { alerts?: { id: number }[] };
    const drawn = async () => [...new Set(await page.getByTestId('sent-alert').evaluateAll((l) => l.map((a) => Number(a.getAttribute('data-episode')))))].sort((a, b) => a - b);
    await expect.poll(drawn).toEqual([...new Set((alerts ?? []).map((a) => a.id))].sort((a, b) => a - b));
  });
});

// The layout of the frise, outside the browser.
