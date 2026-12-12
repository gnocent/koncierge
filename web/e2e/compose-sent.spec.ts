import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { composeURL, MAIL, startComposeServer, type ComposeServer } from './compose-server';
import { channelName, clustersOf, episodesBehind, failureText, outcomeOf, placesOf, shorten, stillSending, ticksOf } from '../src/lib/sentFrise';
import type { AlertEpisode, MessageSent } from '../src/lib/api';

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
    // The journal gives a reader an empty list, not a refusal: the words cannot say « nothing », only « nothing that you can see ».
    await expect(page.getByTestId('sent-empty')).toContainText('Aucun courrier envoyé sur cette période, ou aucun que vous puissiez voir.');
    await expect(page.getByTestId('sent-frise')).toHaveCount(0);
    for (const span of ['24 h', '7 jours', '30 jours']) await expect(page.getByRole('button', { name: span })).toBeVisible();
    // A reading that fails (the network) is said, with its cause, and the retry reads again.
    let down = true;
    await page.route('**/api/v1/messages/sent*', (route) => (down ? route.abort() : route.continue()));
    await page.getByRole('button', { name: '30 jours' }).click();
    await expect(page.getByTestId('sent-failed')).toContainText('Le journal n’a pas pu être lu');
    down = false;
    await page.getByTestId('sent-retry').click();
    await expect(page.getByTestId('sent-empty')).toBeVisible();
    // The reader of the suite operates nothing: the journal, as the server filters it, holds no line for them (a 403 would be said as reserved).
    const ctx = await browser.newContext({ baseURL: composeURL });
    const reader = await ctx.newPage();
    await login(reader, 'lecteur');
    await reader.goto('/courriers?tab=sent');
    await expect(reader.getByTestId('sent-empty')).toBeVisible();
    await ctx.close();
  });

  test('envoyés : a delivered mail is an envelope on the line of its team; a click reads it as it went, with its text on demand; the keyboard does the same', async ({ page }) => {
    await login(page);
    expect(await sendMail(page, 'Retard de billing-sink', 'team:payments:mail')).toBe('sent');
    await page.goto('/courriers?tab=sent');
    await expect(page.getByTestId('sent-row')).toHaveText('Équipe payments');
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
      const body = mark.locator('rect.w').first();
      const css = await body.evaluate((el) => ({ fill: getComputedStyle(el).fill, stroke: getComputedStyle(el.parentElement!.querySelector('.k')!).stroke }));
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
    await failed.click();
    await expect(page.getByTestId('sent-outcome')).toContainText(`Le relais refuse ${MAIL.sales[0]}`);
    const unknown = marks(page, 'mail').first();
    await expect(unknown).toHaveAttribute('data-state', 'unknown');
    await unknown.click();
    await expect(page.getByTestId('sent-outcome')).toContainText('Peut-être parti.');
    // Each state has its own drawing besides its colour: the failure a warning sign, the unknown fate a question mark.
    await expect(failed.locator('svg')).toHaveCount(2);
    await expect(unknown.locator('text')).toHaveText('?');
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
    // The alerts the server holds for the period are drawn behind (none is invented: the count is the server's, at most eight).
    const now = Date.now();
    const h = (await (await page.request.get(`/api/v1/alerts/history?from=${now - 7 * 86_400_000}&to=${now}`)).json()) as { episodes: unknown[] | null };
    await expect(page.getByTestId('sent-alert')).toHaveCount(Math.min((h.episodes ?? []).length, 8));
  });
});

// The layout of the frise, outside the browser.
const sent = (o: Partial<MessageSent>): MessageSent => ({ id: 1, author: 'a', state: 'sent', at: 1000, subject: 's', text: '', pieces: [], channels: [], recipients: [], clusters: ['banc'], about: [], audit: 0, ...o });
const episode = (o: Partial<AlertEpisode>): AlertEpisode => ({ id: 1, cluster: 'banc', alert: 'a', kind: 'move_paused', opened: 0, closed: 0, ...o }) as AlertEpisode;
const words = (key: string, v: Record<string, string> = {}) => `${key}|${Object.values(v).join(',')}`;

test.describe('the frise, on its own', () => {
  test('a failure is told in the words of the screen of the send: the class of the cause, the recipients that changed, the refused address; never the raw word', () => {
    expect(failureText({ reason: 'tls' }, words)).toBe('compose.result.failed|al.reason.tls|');
    expect(failureText({ reason: 'zzz' }, words)).toBe('compose.result.failed|al.reason.other|');
    expect(failureText({}, words)).toBe('compose.result.failed|al.reason.other|');
    expect(failureText({ reason: 'changed' }, words)).toBe('compose.result.changed|');
    expect(failureText({ refused: { code: 550, address: 'x@y' } }, words)).toBe('compose.result.failed.title| compose.result.refused|x@y');
  });

  test('a channel is named by its team in the recipients, else by the channel itself; the alerts and the free mail have their own words', () => {
    const rec = [{ channel: 'team:ops:mail', team: 'Operations' }];
    expect(channelName('mail', rec, words)).toBe('compose.to.alerts|');
    expect(channelName('team:ops:mail', rec, words)).toBe('compose.to.team|Operations');
    expect(channelName('team:zz:mail', rec, words)).toBe('compose.to.team|zz');
    expect(channelName('', rec, words)).toBe('—');
  });

  test('what a send came to: the failure in its words, the unknown fate with its advice, else the name of the state', () => {
    expect(outcomeOf(sent({ state: 'failed', reason: 'tls' }), words)).toBe('compose.result.failed|al.reason.tls|');
    expect(outcomeOf(sent({ state: 'unknown' }), words)).toBe('compose.result.unknown.title| compose.result.unknown|');
    expect(outcomeOf(sent({ state: 'sent' }), words)).toBe('compose.state.sent|');
  });

  test('the shortcuts of a send go to the clusters its photos named, once each, and to no other address', () => {
    expect(clustersOf({ clusters: ['demo', 'a b', 'demo', ''] })).toEqual([{ link: '/c/demo', label: 'demo' }, { link: '/c/a%20b', label: 'a b' }]);
    expect(clustersOf({ clusters: [] })).toEqual([]);
  });

  test('a send in progress is read again until none is; nothing else asks for it', () => {
    expect(stillSending([sent({ state: 'sent' }), sent({ id: 2, state: 'sending' })])).toBe(true);
    expect(stillSending([sent({ state: 'failed' }), sent({ id: 2, state: 'unknown' })])).toBe(false);
    expect(stillSending(null)).toBe(false);
  });

  test('over thirty days a tick falls every five days, far enough for the date written at it; a long name is cut, whole in its tip', () => {
    const to = Date.UTC(2026, 10, 30, 12);
    const ticks = ticksOf(to - 30 * 86_400_000, to, '30d', () => 0);
    expect(ticks.length).toBeLessThanOrEqual(7);
    for (let i = 1; i < ticks.length; i++) expect(ticks[i] - ticks[i - 1]).toBe(5 * 86_400_000);
    expect(ticksOf(to - 7 * 86_400_000, to, '7d', () => 0).length).toBeGreaterThanOrEqual(7);
    expect(shorten('Équipe plateforme-paiements-internationale', 22)).toBe('Équipe plateforme-pai…');
    expect(shorten('Équipe payments', 22)).toBe('Équipe payments');
  });

  test('only the alerts a send is about, or that were open in its clusters when it went, stand behind the frise; their names do not touch or leave the drawing', () => {
    const about = episode({ id: 1, opened: 100, closed: 200 });
    const during = episode({ id: 2, opened: 900, closed: 0 });
    const elsewhere = episode({ id: 3, cluster: 'autre', opened: 900, closed: 0 });
    const old = episode({ id: 4, opened: 10, closed: 20 });
    const sends = [sent({ id: 1, at: 1000, about: [{ cluster: 'banc', episode: 1 }] })];
    expect(episodesBehind([about, during, elsewhere, old], sends, 5000).map((e) => e.id).sort()).toEqual([1, 2]);
    const p = placesOf([300, 310, 970], [20, 20, 28]);
    expect(p[1].lane).not.toBe(p[0].lane);
    expect(p[2].anchor).toBe('end');
    expect(p[2].x).toBeLessThanOrEqual(996);
  });
});
