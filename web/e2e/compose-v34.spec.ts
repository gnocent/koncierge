import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// v34, lot H4: the state of the screen « Courriers » (the pill of the header), the messages staying in place. The readings are the real
// ones of the main server, refused or cut by the page's routes; nothing here depends on the hour.
const DRAFTS = '**/api/v1/messages/drafts';
const SENT = '**/api/v1/messages/sent*';

test('the drafts that cannot be read are the state of the screen, in the worst level, and the message stays in place', async ({ page }) => {
  await login(page);
  await page.route(DRAFTS, (route) => (route.request().method() === 'GET' ? route.abort() : route.continue()));
  await page.goto('/courriers');
  await expect(page.getByTestId('compose-unreadable')).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
  await expect(page.getByTestId('state-pill')).toContainText('Brouillons illisibles');
  await page.unroute(DRAFTS);
  await page.getByTestId('compose-retry').click();
  await expect(page.getByTestId('compose-unreadable')).toHaveCount(0);
  await expect(page.getByTestId('state-pill')).toHaveCount(0);
});

test('a journal that cannot be read is the state of the screen, a journal refused to the account is told apart, and each message stays in place', async ({ page }) => {
  await login(page);
  await page.route(SENT, (route) => route.abort());
  await page.goto('/courriers?tab=sent');
  await expect(page.getByTestId('sent-failed')).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
  await expect(page.getByTestId('state-pill')).toContainText('Journal illisible');
  await page.unroute(SENT);
  await page.route(SENT, (route) => route.fulfill({ status: 403, json: { error: 'forbidden' } }));
  await page.getByTestId('sent-retry').click();
  await expect(page.getByTestId('sent-reserved')).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'mute');
  await expect(page.getByTestId('state-pill')).toContainText('Journal réservé');
});

// H4.4: the awkward states of Courriers. The readings are the real ones of the main server, replaced or completed by the page's routes
// where the case needs it; the one real draft of the unknown-draft case is erased at the end. Nothing here depends on the hour.
const noSideScroll = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const csrf = async (page: Page) => ((await (await page.request.get('/api/v1/session')).json()) as { csrf?: string }).csrf ?? '';

test('no draft is said in the frame, nothing is open and the page does not scroll sideways', async ({ page }) => {
  await login(page);
  await page.route(DRAFTS, (route) => (route.request().method() === 'GET' ? route.fulfill({ json: { items: [] } }) : route.continue()));
  await page.goto('/courriers');
  await expect(page.getByTestId('compose-empty')).toContainText('Aucun courrier en préparation');
  await expect(page.getByTestId('compose-work')).toHaveCount(0);
  await expect(page.getByTestId('compose-unreadable')).toHaveCount(0);
  expect(await noSideScroll(page)).toBe(true);
});

test('a draft that is not the person’s is said as an alert, and the current draft stays open', async ({ page }) => {
  await login(page);
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
  const made = await page.request.post('/api/v1/messages/drafts', { headers, data: { lang: 'fr', template: '', subject: 'H4.4 inconnu', channels: [] } });
  const id = ((await made.json()) as { id: number }).id;
  try {
    await page.goto(`/courriers?draft=${id + 100000}`);
    await expect(page.getByTestId('compose-unknown')).toHaveAttribute('role', 'alert');
    await expect(page.getByTestId('compose-work')).toBeVisible();
    expect(await noSideScroll(page)).toBe(true);
  } finally {
    await page.request.delete(`/api/v1/messages/drafts/${id}`, { headers });
  }
});

test('no send is said as such, with the choice of the period kept', async ({ page }) => {
  await login(page);
  await page.route(SENT, (route) => route.fulfill({ json: { items: [] } }));
  await page.goto('/courriers?tab=sent');
  await expect(page.getByTestId('sent-empty')).toContainText('Aucun courrier envoyé sur cette période');
  await expect(page.getByTestId('sent-frise')).toHaveCount(0);
  await expect(page.getByTestId('state-pill')).toHaveCount(0);
  for (const span of ['24 h', '7 jours', '30 jours']) await expect(page.getByRole('button', { name: span })).toBeVisible();
  expect(await noSideScroll(page)).toBe(true);
});

test('a long object of a send stays in the column on the right, wrapped', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await login(page);
  const long = `Retard ${'consommateur-orders-billing-'.repeat(12)}fin`;
  const send = {
    id: 1, author: 'admin', state: 'sent', at: Date.now() - 3_600_000, subject: long, text: 'texte', pieces: [],
    channels: ['team:payments:mail'], recipients: ['a@example.test'], clusters: [], about: [], audit: 0,
  };
  await page.route(SENT, (route) => route.fulfill({ json: { items: [send] } }));
  await page.goto('/courriers?tab=sent');
  await page.getByTestId('sent-mark').first().click();
  const line = page.getByTestId('sent-line');
  await expect(line.getByTestId('sent-subject')).toContainText('Retard');
  const m = await line.evaluate((e) => ({ sw: e.scrollWidth, cw: e.clientWidth, out: e.parentElement ? e.getBoundingClientRect().right <= e.parentElement.getBoundingClientRect().right + 1 : true }));
  expect(m.sw, `line scrollWidth ${m.sw} / clientWidth ${m.cw}`).toBeLessThanOrEqual(m.cw);
  expect(m.out, 'the line stays in its column').toBe(true);
  expect(await noSideScroll(page)).toBe(true);
});

// H4.10: the criteria of Courriers at 1440 x 900. The commands are those of the work zone (the screen's own frame); the objects of the
// drawing of the sends are not. The figure is printed for each view (measured on 9/12: drafts 12, sent 5) and the budget of 35 is asserted.
const COMMANDS = 'button:visible, a:visible, input:visible, select:visible, textarea:visible';
const commands = (page: Page) => page.getByTestId('screen').locator(COMMANDS).evaluateAll((els) => els.length);

test.describe('1440 x 900', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });

  test('the drafts view begins on the first screen and holds 35 commands at most, with no sideways scroll', async ({ page }) => {
    test.setTimeout(120_000);
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const made = await page.request.post('/api/v1/messages/drafts', { headers, data: { lang: 'fr', template: '', subject: 'H4.10 critères', channels: [] } });
    const id = ((await made.json()) as { id: number }).id;
    try {
      await page.goto(`/courriers?draft=${id}`);
      const work = page.getByTestId('compose-work');
      await expect(work).toBeVisible();
      expect((await work.boundingBox())!.y, 'the work zone begins on the first screen').toBeLessThan(900);
      const n = await commands(page);
      console.log(`H4.10 commands drafts: ${n}`);
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, 'visible commands').toBeLessThanOrEqual(35);
      expect(await noSideScroll(page)).toBe(true);
    } finally {
      await page.request.delete(`/api/v1/messages/drafts/${id}`, { headers });
    }
  });

  test('the sent view holds 35 commands at most, with no sideways scroll', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/courriers?tab=sent');
    await expect(page.getByTestId('screen')).toBeVisible();
    await expect(page.getByRole('button', { name: '7 jours' })).toBeVisible();
    const n = await commands(page);
    console.log(`H4.10 commands sent: ${n}`);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(await noSideScroll(page)).toBe(true);
  });
});

test('the panes of the screen do not carry the link: Back never brings it back, so a second draft is never started', async ({ page }) => {
  await login(page);
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
  let id = 0;
  try {
    await page.goto(`/courriers?tpl=incident&cluster=banc&at=${Date.now()}`);
    await expect(page.getByTestId('compose-link-start')).toBeVisible();
    await page.getByTestId('compose-tab-sent').click();
    await expect(page).toHaveURL(/tab=sent/);
    expect(page.url()).not.toMatch(/tpl=|cluster=|at=/);
    await page.getByTestId('compose-tab-draft').click();
    expect(page.url()).not.toMatch(/tpl=|cluster=|at=/);
    await page.goBack();
    await page.goBack();
    // Back on the first entry: the link is still there (nothing was made), and the start is the only way to a draft.
    await expect(page.getByTestId('compose-link-start')).toBeVisible();
    await page.getByTestId('compose-link-start').click();
    await expect(page).toHaveURL(/draft=\d+/, { timeout: 60_000 });
    id = Number(new URL(page.url()).searchParams.get('draft'));
    await page.getByTestId('compose-tab-sent').click();
    await page.getByTestId('compose-tab-draft').click();
    await page.goBack();
    await page.goBack();
    await expect(page.getByTestId('compose-work')).toBeVisible();
    await expect(page.getByTestId('compose-link-start')).toHaveCount(0);
  } finally {
    if (id) await page.request.delete(`/api/v1/messages/drafts/${id}`, { headers });
  }
});
