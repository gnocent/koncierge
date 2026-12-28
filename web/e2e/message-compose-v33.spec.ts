import { test, expect, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { login } from './helpers';
import { problems } from './physique-helpers';
import { composeURL, startComposeServer, type ComposeServer } from './compose-server';

// The composed message (lot J1a of v33). One describe per block of the plan: « photo » is the button of a problem.
// The drafts are the author's and sit in the database of the server of the suite: each test leaves none behind.

const csrf = async (page: Page) => ((await (await page.request.get('/api/v1/session')).json()) as { csrf?: string }).csrf ?? '';

/** Deletes every draft of the signed-in account. */
async function clean(page: Page) {
  const { items } = (await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] };
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
  for (const d of items) await page.request.delete(`/api/v1/messages/drafts/${d.id}`, { headers });
}

test.describe('photo', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('the button of a problem adds its photo to a draft started on the way, and offers only the gestures it can do', async ({ page }) => {
    await page.goto('/c/retard');
    const issue = page.getByTestId('issue-growing_lag');
    // The gestures of a problem are under its line once it is taken, in the column of the problems.
    await problems(page, 'growing_lag');
    await issue.click();
    const row = page.getByTestId('issues-panel');
    const toggle = row.getByTestId('issue-photo-toggle');
    // Beside the line, never inside it, and shut by default.
    await expect(issue.getByTestId('issue-photo-toggle')).toHaveCount(0);
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(page.getByTestId('issue-photo-menu')).toHaveCount(0);
    await toggle.click();
    const menu = row.getByTestId('issue-photo-menu');
    await expect(menu).toBeVisible();
    await expect(menu.getByTestId('issue-photo-add')).toContainText('Ajouter au courrier');
    // The constat text is offered here; the team comes from the alert only.
    await expect(menu.getByTestId('issue-photo-copy')).toBeVisible();
    await expect(menu.getByTestId('issue-photo-notify')).toHaveCount(0);
    await menu.getByTestId('issue-photo-add').click();
    await expect(menu.getByTestId('issue-photo-said')).toContainText('Photo ajoutée au courrier.');
    const { items } = (await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] };
    expect(items).toHaveLength(1);
    const one = (await (await page.request.get(`/api/v1/messages/drafts/${items[0].id}`)).json()) as { pieces?: { kind: string; clusters: string[]; title: string; lines: string[]; link: string }[] };
    const photos = one.pieces ?? [];
    expect(photos).toHaveLength(1);
    expect(photos[0].kind).toBe('issue');
    expect(photos[0].clusters).toEqual(['retard']);
    expect(photos[0].title).not.toBe('');
    expect(photos[0].lines.length).toBeGreaterThan(0);
    // The link carries the date of the reading the photo shows: « Voir à cette date » opens the screen as it was.
    expect(photos[0].link).toBe(`/c/retard?at=${photos[0].at}`);
    // The way to the draft is offered, with the draft's number; Escape shuts the menu.
    await expect(menu.getByTestId('issue-photo-to-draft')).toHaveAttribute('href', `/courriers?draft=${items[0].id}`);
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('issue-photo-menu')).toHaveCount(0);
    // Reopened, the menu says that the object already has a photo.
    await toggle.click();
    await expect(row.getByTestId('issue-photo-add')).toContainText('a déjà 1 photo');
  });
});

test.describe('alerte', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('an alert card adds its photo and opens the mail to the team by a link that carries no text', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    const card = page.getByTestId('alert').first();
    await expect(card).toBeVisible({ timeout: 45_000 });
    await card.click();
    // The photo of the alert is at the end of « Étapes et envois », under the alert chosen.
    const sheet = page.getByTestId('alert-more');
    await sheet.getByTestId('alert-more-course').locator('summary').click();
    const toggle = sheet.getByTestId('alert-photo-toggle');
    await toggle.click();
    const menu = sheet.getByTestId('alert-photo-menu');
    // `banc` has no channel, so no team was told: the gesture has no team name, and leads to the page that asks for one.
    await expect(menu.getByTestId('alert-photo-notify')).toContainText('Prévenir l’équipe');
    const href = (await menu.getByTestId('alert-photo-notify').getAttribute('href')) ?? '';
    const q = new URL(href, 'http://x').searchParams;
    expect(href.startsWith('/courriers?')).toBe(true);
    expect([q.get('tpl'), q.get('cluster')]).toEqual(['incident', 'banc']);
    expect(q.get('episode')).toMatch(/^\d+$/);
    expect([...q.keys()].sort()).toEqual(['at', 'cluster', 'episode', 'tpl']);
    await menu.getByTestId('alert-photo-add').click();
    await expect(menu.getByTestId('alert-photo-said')).toContainText('Photo ajoutée au courrier.');
    const { items } = (await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] };
    expect(items).toHaveLength(1);
    const one = (await (await page.request.get(`/api/v1/messages/drafts/${items[0].id}`)).json()) as { pieces?: { kind: string; clusters: string[]; link: string; at: number }[] };
    expect(one.pieces).toHaveLength(1);
    expect(one.pieces?.[0].kind).toBe('alert');
    expect(one.pieces?.[0].clusters).toEqual(['banc']);
    // The server remakes the link from its white list: the number of the alert and its date (`at`, an integer), never the moment of the click.
    const link = new URL(one.pieces?.[0].link ?? '', 'http://x');
    expect(link.pathname).toBe('/c/banc/alerts');
    expect([...link.searchParams.keys()]).toEqual(['a', 'at']);
    expect(link.searchParams.get('a')).toMatch(/^\d+$/);
    // The date of the photo itself (the facts shown are those of that reading), not the start of the alert: review 2.12 reverses the earlier choice.
    expect(Number(link.searchParams.get('at'))).toBe(one.pieces?.[0].at);
    expect(Number(link.searchParams.get('at'))).toBeGreaterThan(0);
  });
});

test.describe('en-tête', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  for (const width of [1280, 1500]) {
    test(`the camera is always in the header at ${width}, read once, with the count of the mail in progress`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
      // A draft with two photos exists before the page is opened.
      const made = await page.request.post('/api/v1/messages/drafts', { headers, data: { lang: 'fr', template: '' } });
      const id = ((await made.json()) as { id: number }).id;
      for (const title of ['Une', 'Deux']) {
        const r = await page.request.post(`/api/v1/messages/drafts/${id}/pieces`, { headers, data: { kind: 'fleet', clusters: [], object: '', at: Date.now(), title, lines: ['x'], link: '/' } });
        expect(r.ok()).toBe(true);
      }
      let lists = 0;
      page.on('request', (r) => {
        if (new URL(r.url()).pathname === '/api/v1/messages/drafts' && r.method() === 'GET') lists++;
      });
      await page.goto('/c/retard');
      const toggle = page.getByTestId('header-photo-toggle');
      await expect(page.getByTestId('header-photo-count')).toHaveText('2');
      // Read once at the start, whatever the screen mounts (the buttons « Photo » do not read again).
      await problems(page, 'growing_lag');
      await page.getByTestId('issue-growing_lag').click();
      await expect(page.getByTestId('issue-photo-toggle')).toBeVisible();
      expect(lists).toBe(1);
      // An icon of about 40 px, and the header holds on one line: nothing leaves it, nothing sticks out to the right.
      const box = await toggle.boundingBox();
      expect(box?.width).toBeGreaterThanOrEqual(36);
      expect(box?.width).toBeLessThanOrEqual(60);
      const fit = await page.evaluate(() => {
        const h = document.querySelector('header') as HTMLElement;
        const right = h.getBoundingClientRect().right;
        const kids = [...h.children].map((c) => c.getBoundingClientRect()).filter((r) => r.width > 0);
        return { overflow: h.scrollWidth - h.clientWidth, outside: kids.filter((r) => r.right > right + 0.5).length, page: document.documentElement.scrollWidth - innerWidth };
      });
      expect(fit).toEqual({ overflow: 0, outside: 0, page: 0 });
      // The tray: the mail in progress, then a new mail; Escape shuts it.
      await toggle.click();
      const tray = page.getByTestId('header-photo-tray');
      await expect(tray.getByTestId('tray-current')).toHaveAttribute('href', `/courriers?draft=${id}`);
      await expect(tray.getByTestId('tray-current')).toContainText('2 photos');
      await expect(tray.getByTestId('tray-new')).toContainText('Nouveau courrier');
      await page.keyboard.press('Escape');
      await expect(tray).toHaveCount(0);
    });
  }

  test('without a mail in progress the camera is alone, and the page Courriers says it is empty', async ({ page }) => {
    await page.goto('/');
    await expect(page.getByTestId('header-photo-toggle')).toBeVisible();
    await expect(page.getByTestId('header-photo-count')).toHaveCount(0);
    await page.getByTestId('header-photo-toggle').click();
    await expect(page.getByTestId('tray-current')).toHaveCount(0);
    await page.getByTestId('tray-new').click();
    await expect(page).toHaveURL(/\/courriers\?tpl=new$/);
    await expect(page.getByTestId('compose-templates')).toBeVisible();
    // The empty state is the one of the pane of the drafts, not of the choice of a template.
    await page.goto('/courriers?tab=draft');
    await expect(page.getByTestId('compose-empty')).toContainText('Aucun courrier en préparation');
  });
});

/** A draft of the signed-in account with one photo (of the fleet) per title; returns its number. */
async function draftWith(page: Page, titles: string[]): Promise<number> {
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
  const made = await page.request.post('/api/v1/messages/drafts', { headers, data: { lang: 'fr', template: '' } });
  const id = ((await made.json()) as { id: number }).id;
  for (const title of titles) {
    const r = await page.request.post(`/api/v1/messages/drafts/${id}/pieces`, { headers, data: { kind: 'fleet', clusters: [], object: '', at: Date.now(), title, lines: ['une ligne'], link: '/' } });
    expect(r.ok()).toBe(true);
  }
  return id;
}

/** The captures of a screen at the two widths of the review, kept outside the repository (KC_SHOTS names the folder). */
async function shots(page: Page, name: string) {
  const dir = process.env.KC_SHOTS;
  if (!dir) return;
  for (const width of [1280, 1500]) {
    await page.setViewportSize({ width, height: 900 });
    await page.screenshot({ path: `${dir}/${name}-${width}.png`, fullPage: true });
  }
}

type Read = {
  pieces?: { title: string; kept: boolean; note: string; kind: string; object: string; link: string; at: number; bars?: { text: string }[] }[];
  tz?: number;
  rev: number;
  channels: string[];
  about?: { cluster: string; episode: number }[];
};
const readDraft = async (page: Page, id: number) => (await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as Read;

test.describe('photos', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('the photos sit on the left: put in order by the arrows and the keyboard, ticked, commented and removed', async ({ page }) => {
    const id = await draftWith(page, ['Une', 'Deux', 'Trois']);
    await page.goto(`/courriers?draft=${id}`);
    const titles = page.getByTestId('piece-title');
    await expect(titles).toHaveText(['Une', 'Deux', 'Trois']);
    const order = async () => ((await readDraft(page, id)).pieces ?? []).map((p) => p.title);
    await page.getByTestId('piece').first().getByTestId('piece-down').click();
    await expect(titles).toHaveText(['Deux', 'Une', 'Trois']);
    expect(await order()).toEqual(['Deux', 'Une', 'Trois']);
    // The keyboard alone: focus the arrow of the last photo, press Enter; the focus stays on an arrow of the photo that moved.
    await page.getByTestId('piece').nth(2).getByTestId('piece-up').focus();
    await page.keyboard.press('Enter');
    await expect(titles).toHaveText(['Deux', 'Trois', 'Une']);
    await expect(page.getByTestId('piece').nth(1).getByTestId('piece-up')).toBeFocused();
    expect(await order()).toEqual(['Deux', 'Trois', 'Une']);
    // Ticked out, commented, removed.
    await page.getByTestId('piece').first().getByTestId('piece-kept').uncheck();
    await expect(page.getByTestId('piece').first()).toHaveAttribute('data-kept', 'false');
    expect((await readDraft(page, id)).pieces?.[0].kept).toBe(false);
    const note = page.getByTestId('piece').nth(1).getByTestId('piece-note');
    await note.fill('Voir la partition 7');
    await note.press('Tab');
    await expect.poll(async () => (await readDraft(page, id)).pieces?.[1].note).toBe('Voir la partition 7');
    await shots(page, 'courriers-photos');
    await page.getByTestId('piece').nth(2).getByTestId('piece-remove').click();
    await expect(titles).toHaveText(['Deux', 'Trois']);
    expect(await order()).toEqual(['Deux', 'Trois']);
  });

  test('a photo whose role was lowered is said to be removed, shows nothing of its content, and can still be moved or removed', async ({ page }) => {
    const id = await draftWith(page, ['Contenu réservé', 'Autre']);
    // The server masks such a photo (its unit tests lower a role); here the real answer is completed with that mask on the first photo.
    await page.route(`**/api/v1/messages/drafts/${id}`, async (route) => {
      if (route.request().method() !== 'GET') return route.continue();
      const res = await route.fetch();
      const body = (await res.json()) as { pieces: Record<string, unknown>[] };
      body.pieces[0] = { ...body.pieces[0], masked: true, title: '', lines: [], bars: [], clusters: [], hasImage: false, note: '' };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(`/courriers?draft=${id}`);
    const first = page.getByTestId('piece').first();
    await expect(first.getByTestId('piece-title')).toHaveText('Photo retirée');
    await expect(first.getByTestId('piece-masked-why')).toContainText('rôle');
    await expect(first.getByTestId('piece-kept')).toHaveCount(0);
    await expect(first.getByTestId('piece-note')).toHaveCount(0);
    await expect(first.getByTestId('piece-remove')).toBeVisible();
    await expect(page.getByTestId('piece').nth(1).getByTestId('piece-title')).toHaveText('Autre');
    await expect(page.locator('main')).not.toContainText('Contenu réservé');
  });

  test('a draft of one photo says « 1 photo », not « 1 photos »', async ({ page }) => {
    await draftWith(page, ['Seule']);
    await page.goto('/courriers?tab=draft');
    await expect(page.getByTestId('piece-title')).toHaveText(['Seule']);
    await page.getByTestId('header-photo-toggle').click();
    await expect(page.getByTestId('tray-current')).toContainText('1 photo');
    await expect(page.getByTestId('tray-current')).not.toContainText('1 photos');
    await expect(page.getByTestId('header-photo-toggle')).toHaveAttribute('aria-label', /1 photo dans le courrier/);
  });
});

test.describe('modèle', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });
  const count = async (page: Page) => ((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: unknown[] }).items.length;

  test('modèle : the three templates are shown, and nothing is created before the click', async ({ page }) => {
    await page.goto('/courriers?tpl=new');
    await expect(page.getByTestId('compose-templates')).toBeVisible();
    for (const k of ['incident', 'dossier', 'free']) await expect(page.getByTestId(`tpl-${k}`)).toBeVisible();
    await expect(page.getByTestId('tpl-incident')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('tpl-dossier').click();
    await expect(page.getByTestId('tpl-dossier')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('tpl-dossier-note')).toContainText('pas une archive');
    expect(await count(page)).toBe(0);
    await shots(page, 'courriers-modeles');
    // A template that takes photos asks which cluster first (review 3.3): the click is not offered before.
    await expect(page.getByTestId('tpl-start')).toBeDisabled();
    await page.getByTestId('tpl-cluster-retard').click();
    await page.getByTestId('tpl-start').click();
    await expect(page).toHaveURL(/draft=\d+/);
    expect(await count(page)).toBe(1);
  });

  test('modèle : a link describes what it would start and creates nothing until « Commencer ce courrier »; ignoring it creates nothing', async ({ page }) => {
    await page.goto('/courriers?tpl=incident&cluster=banc&episode=7&at=1764576000000');
    await expect(page.getByTestId('compose-link')).toContainText('Constat d’incident');
    await expect(page.getByTestId('compose-link')).toContainText('Rien n’est encore créé');
    expect(await count(page)).toBe(0);
    await page.getByTestId('compose-link-ignore').click();
    await expect(page.getByTestId('compose-link')).toHaveCount(0);
    expect(await count(page)).toBe(0);
    await page.goto('/courriers?tpl=incident&cluster=banc&episode=7&at=1764576000000');
    await page.getByTestId('compose-link-start').click();
    await expect(page).toHaveURL(/draft=\d+/);
    expect(await count(page)).toBe(1);
  });

  test('relecture 4.6 : the first typing after « Commencer ce courrier » on a template that takes photos is not refused as a conflict', async ({ page }) => {
    await page.goto(`/courriers?tpl=dossier&cluster=retard&at=${Date.now()}`);
    await page.getByTestId('compose-link-start').click();
    await expect(page).toHaveURL(/draft=\d+/, { timeout: 60_000 });
    const id = Number(new URL(page.url()).searchParams.get('draft'));
    // A photo is on the draft, added after the sheet was mounted on it.
    await expect.poll(async () => ((await readDraft(page, id)).pieces ?? []).length, { timeout: 60_000 }).toBeGreaterThan(0);
    await expect(page.getByTestId('piece').first()).toBeVisible({ timeout: 60_000 });
    await page.getByTestId('sheet-subject').fill('Saisie après les photos');
    await expect(page.getByTestId('sheet-state')).toHaveText('Enregistré');
    await expect(page.getByTestId('sheet-changed')).toHaveCount(0);
    await expect.poll(async () => ((await readDraft(page, id)) as unknown as { subject: string }).subject).toBe('Saisie après les photos');
  });

  test('modèle : an unknown template in a link creates nothing and says so', async ({ page }) => {
    await page.goto('/courriers?tpl=nimporte');
    await expect(page.getByTestId('compose-link-bad')).toContainText('aucun modèle connu');
    expect(await count(page)).toBe(0);
  });
});

test.describe('feuille', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('feuille : without a mail relay the screen says so, with the way to the settings, instead of asking for a recipient it cannot offer', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('sheet-norelay')).toContainText('Aucun courriel n’est réglé');
    await expect(page.getByTestId('sheet-norelay').getByRole('link')).toHaveAttribute('href', '/settings?section=alerts');
    // The sheet is made all the same: once it is there, what it lacks to leave has been said.
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await expect(page.getByTestId('sheet-need')).toHaveCount(0);
  });

  test('photos : a draft picked in the list shows its own photos at once', async ({ page }) => {
    const first = await draftWith(page, ['Un']);
    const second = await draftWith(page, ['Deux', 'Trois']);
    await page.goto(`/courriers?draft=${first}`);
    await expect(page.getByTestId('piece')).toHaveCount(1);
    await page.getByTestId('compose-draft').and(page.locator(`[data-draft="${second}"]`)).click();
    await expect(page.getByTestId('piece')).toHaveCount(2);
    await expect(page.getByTestId('pieces-empty')).toHaveCount(0);
  });

  test('a draft started from a link keeps the offset of the screen from UTC, in minutes', async ({ page }) => {
    await page.goto('/courriers?tpl=free');
    await page.getByTestId('compose-link-start').click();
    await expect(page).toHaveURL(/draft=\d+/);
    const zone = await page.evaluate(() => 0 - new Date().getTimezoneOffset()); // 0 in UTC, not -0
    const { items } = (await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] };
    expect(items).toHaveLength(1);
    expect((await readDraft(page, items[0].id)).tz).toBe(zone);
    // A change of the draft carries it too.
    await page.getByTestId('sheet-subject').fill('Un sujet');
    await expect.poll(async () => (await readDraft(page, items[0].id)).tz).toBe(zone);
  });
});

// The send goes through the server of the composed message, whose relay is a real SMTP receiver on 127.0.0.1: the mail that arrives there
// is what a recipient would read.
test.describe('envoi', () => {
  test.use({ baseURL: composeURL });
  let server: ComposeServer;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    server = await startComposeServer();
  });
  test.afterAll(async () => {
    await server?.stop();
  });
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    server.smtp.reset();
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('two moments, read then send; a double click sends one mail, which the receiver of the relay holds', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    // Nothing is offered to send before the second moment.
    await expect(page.getByTestId('send-panel')).toHaveCount(0);
    await shots(page, 'courriers-relire');
    await page.getByTestId('compose-review').click();
    const panel = page.getByTestId('send-panel');
    await expect(panel.getByTestId('send-will')).toContainText('2 personnes recevront 1 photo');
    await expect(panel.getByTestId('send-addresses')).toContainText('paiement-run@example.test, c.durand@example.test');
    await expect(page.getByTestId('sheet-subject')).toBeDisabled();
    await shots(page, 'courriers-envoyer');
    await expect(panel.getByTestId('send-go')).toHaveText('Envoyer à 2 personnes');
    await panel.getByTestId('send-go').dblclick();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    await expect.poll(() => server.smtp.received.length).toBe(1);
    const mail = server.smtp.received[0];
    expect(mail.to.sort()).toEqual(['c.durand@example.test', 'paiement-run@example.test']);
    expect(mail.data).toContain('Retard de billing-sink');
    expect(server.smtp.received).toHaveLength(1);
  });

  test('a change after the reading asks for a new reading before anything is sent', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-go')).toBeVisible();
    // The draft is changed elsewhere: the token of the reading no longer fits.
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const rev = ((await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { rev: number }).rev;
    const r = await page.request.put(`/api/v1/messages/drafts/${id}`, { headers, data: { subject: 'Changé ailleurs', rev } });
    expect(r.ok()).toBe(true);
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-error')).toContainText('Une relecture est nécessaire');
    // Any gap shuts the panel: nothing can be sent again without reading again.
    await expect(page.getByTestId('send-panel')).toHaveCount(0);
    await expect(page.getByTestId('send-go')).toHaveCount(0);
    await expect(page.getByTestId('compose-review')).toBeVisible();
    expect(server.smtp.received).toHaveLength(0);
  });

  test('feuille : the sheet is a frame without script that loads nothing from outside; the text, the copy and the export are there', async ({ page }) => {
    const id = await draftWith(page, ['Retard de billing-sink']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
    // Without a recipient the sheet says what it needs, in words (the server would refuse to make it).
    await expect(page.getByTestId('sheet-need')).toContainText('Choisissez au moins un destinataire');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    const frame = page.getByTestId('sheet-frame');
    await expect(frame).toHaveAttribute('sandbox', '');
    await expect(page.frameLocator('[data-testid=sheet-frame]').locator('body')).toContainText('Retard de billing-sink');
    const srcdoc = (await frame.getAttribute('srcdoc')) ?? '';
    expect(srcdoc).not.toMatch(/<script|<link|@import|url\(\s*["']?https?:/i);
    for (const m of srcdoc.matchAll(/\ssrc\s*=\s*["']([^"']*)/gi)) expect(m[1].startsWith('data:')).toBe(true);
    // The subject was kept on the draft.
    await expect.poll(async () => ((await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { subject: string }).subject).toBe('Retard de billing-sink');
    await page.getByTestId('sheet-tab-text').click();
    await expect(page.getByTestId('sheet-text')).toContainText('Retard de billing-sink');
    await page.getByTestId('sheet-copy').click();
    await expect(page.getByTestId('sheet-said')).toContainText('Texte copié');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('sheet-export').click()]);
    expect(download.suggestedFilename()).toBe(`courrier-${id}.html`);
    const html = readFileSync((await download.path()) ?? '', 'utf8');
    expect(html).toContain('Retard de billing-sink');
    expect(html).not.toMatch(/<script/i);
    await shots(page, 'courriers-feuille');
  });

  /** A draft of one photo, a subject and the team Paiement as recipient, read, with the send panel open. */
  async function readyToSend(page: Page): Promise<number> {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-go')).toBeVisible();
    return id;
  }

  test('résultat : an address the relay refuses is named, nothing goes, and a new reading allows another try', async ({ page }) => {
    server.smtp.refuse('c.durand@example.test');
    await readyToSend(page);
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-error')).toContainText('Rien n’est parti.');
    await expect(page.getByTestId('send-error')).toContainText('c.durand@example.test');
    expect(server.smtp.received).toHaveLength(0);
    // The panel is shut, and says so by what it no longer offers: a second click cannot send what was never read.
    await expect(page.getByTestId('send-go')).toHaveCount(0);
    // The relay is mended: a new reading, then a new send.
    server.smtp.reset();
    await page.getByTestId('compose-review').click();
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    await expect.poll(() => server.smtp.received.length).toBe(1);
  });

  test('résultat : a line cut after the data is « peut-être parti », and the screen offers no second send', async ({ page }) => {
    server.smtp.cutAfterData(true);
    await readyToSend(page);
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-unknown')).toContainText('Peut-être parti.');
    // The server marks the draft (it may have gone): the panel is shut and the sheet is read only, so that no second send is offered.
    await expect(page.getByTestId('send-go')).toHaveCount(0);
    await expect(page.getByTestId('compose-review')).toHaveCount(0);
    await expect(page.getByTestId('sheet-sent')).toBeVisible();
    await expect(page.getByTestId('send-unknown')).toBeVisible();
    expect(server.smtp.received).toHaveLength(1);
  });

  test('envoi : the photos are frozen while the panel is open', async ({ page }) => {
    await readyToSend(page);
    await expect(page.getByTestId('piece-kept').first()).toBeDisabled();
    await expect(page.getByTestId('piece-remove').first()).toBeDisabled();
    await expect(page.getByTestId('piece-note').first()).toBeDisabled();
    await page.getByTestId('send-back').click();
    await expect(page.getByTestId('piece-kept').first()).toBeEnabled();
  });

  test('envoi : the result belongs to its draft, and another draft opened after a send is typeable', async ({ page }) => {
    const other = await draftWith(page, ['Autre']);
    const first = await readyToSend(page);
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    await page.getByTestId(`compose-draft`).and(page.locator(`[data-draft="${other}"]`)).click();
    await expect(page.getByTestId('sheet-subject')).toBeEnabled();
    // The sheet is the other draft's own, made again: nothing of the sent one (its subject, its recipient) is left in the fields.
    await expect(page.getByTestId('sheet-subject')).toHaveValue('');
    await expect(page.getByTestId('sheet-to-team:payments:mail')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('compose-review')).toBeVisible();
    await expect(page.getByTestId('send-result')).toHaveCount(0);
    await page.getByTestId(`compose-draft`).and(page.locator(`[data-draft="${first}"]`)).click();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    expect(server.smtp.received).toHaveLength(1);
  });

  test('envoi : an answer that is not understood is read again on the state of the draft, and posts nothing again: one mail', async ({ page }) => {
    await readyToSend(page);
    let first = true;
    await page.route('**/messages/drafts/*/send', async (route) => {
      if (!first) return route.continue();
      first = false;
      await route.fetch(); // the server really sends; only the answer is lost on the way, as a proxy's 504 would lose it
      await route.fulfill({ status: 504, contentType: 'text/plain', body: 'Gateway Timeout' });
    });
    await page.getByTestId('send-go').click();
    // The state is read at once (nothing is posted again): the server holds the send, the screen says it went.
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    await expect.poll(() => server.smtp.received.length).toBe(1);
    expect(server.smtp.received).toHaveLength(1);
  });

  test('saisie : what is typed is kept for its draft when another one is opened at once', async ({ page }) => {
    const other = await draftWith(page, ['Autre']);
    const first = await draftWith(page, ['Premier']);
    await page.goto(`/courriers?draft=${first}`);
    await page.getByTestId('sheet-subject').fill('Saisi puis quitté');
    await page.getByTestId('compose-draft').and(page.locator(`[data-draft="${other}"]`)).click();
    await expect(page.getByTestId('sheet-subject')).toHaveValue('');
    await expect.poll(async () => ((await (await page.request.get(`/api/v1/messages/drafts/${first}`)).json()) as { subject: string }).subject).toBe('Saisi puis quitté');
  });

  test('saisie : a refused save is not « Enregistré », stays on the screen, and nothing is read on the old text', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Un sujet');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-state')).toHaveText('Enregistré');
    const long = 'x'.repeat(300);
    await page.getByTestId('sheet-subject').fill(long);
    await expect(page.getByTestId('sheet-failure')).toBeVisible();
    await expect(page.getByTestId('sheet-state')).not.toHaveText('Enregistré');
    await expect(page.getByTestId('sheet-subject')).toHaveValue(long);
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-panel')).toHaveCount(0);
    expect(server.smtp.received).toHaveLength(0);
  });

  test('saisie : a save that failed on the way is tried again by « Relire », and the panel opens on the text that was typed', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Un sujet');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-state')).toHaveText('Enregistré');
    let refused = false;
    await page.route(`**/api/v1/messages/drafts/${id}`, async (route) => {
      if (route.request().method() !== 'PUT' || refused) return route.continue();
      refused = true;
      await route.fulfill({ status: 500, contentType: 'text/plain', body: 'boom' });
    });
    await page.getByTestId('sheet-subject').fill('Texte retapé');
    await expect(page.getByTestId('sheet-failure')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-panel')).toBeVisible();
    await expect(page.getByTestId('sheet-failure')).toHaveCount(0);
    expect(((await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { subject: string }).subject).toBe('Texte retapé');
  });

  test('saisie : a gesture on a photo here does not hide a change made in another tab: the next typing is refused and kept on the screen', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('piece')).toHaveCount(1);
    await expect(page.getByTestId('sheet-state')).toHaveText('Enregistré');
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const rev = ((await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { rev: number }).rev;
    expect((await page.request.put(`/api/v1/messages/drafts/${id}`, { headers, data: { subject: 'Ailleurs', rev } })).ok()).toBe(true);
    await page.getByTestId('piece-kept').click();
    await expect.poll(async () => ((await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { pieces: { kept: boolean }[] }).pieces[0].kept).toBe(false);
    await page.getByTestId('sheet-subject').fill('Ici');
    await expect(page.getByTestId('sheet-changed')).toBeVisible();
    await expect(page.getByTestId('sheet-subject')).toHaveValue('Ici');
    expect(((await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { subject: string }).subject).toBe('Ailleurs');
    await page.getByTestId('sheet-keep').click();
    await expect.poll(async () => ((await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { subject: string }).subject).toBe('Ici');
  });

  test('résultat : a reader may compose and export but is told what sending needs, and nothing is offered to send', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Un sujet');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-reader')).toContainText('rôle opérateur');
    await expect(page.getByTestId('send-go')).toBeDisabled();
    expect(server.smtp.received).toHaveLength(0);
  });

  test('résultat : an operator of one cluster is told only the cluster she lacks, and nothing is offered to send', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'alice'); // operator of banc, reader of atelier
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const id = ((await (await page.request.post('/api/v1/messages/drafts', { headers, data: { lang: 'fr', template: '' } })).json()) as { id: number }).id;
    for (const cluster of ['banc', 'atelier']) {
      const r = await page.request.post(`/api/v1/messages/drafts/${id}/pieces`, { headers, data: { kind: 'view', clusters: [cluster], object: '', at: Date.now(), title: cluster, lines: [], link: `/c/${cluster}` } });
      expect(r.ok(), await r.text()).toBe(true);
    }
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Un sujet');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-reader')).toContainText('il vous manque atelier.');
    await expect(page.getByTestId('send-reader')).not.toContainText('banc');
    await expect(page.getByTestId('send-go')).toBeDisabled();
    expect(server.smtp.received).toHaveLength(0);
  });

  test('envoi : a token that is too old is said as such, nothing goes, and the panel asks for a new reading', async ({ page }) => {
    // A real refusal (the token is spoiled on its way), whose code is replaced by the one of a token over 30 minutes old.
    await page.route('**/api/v1/messages/drafts/*/send', async (route) => {
      const real = await route.fetch({ postData: JSON.stringify({ token: 'spoiled' }) });
      await route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ ...(await real.json()), code: 'execution_token_expired' }) });
    });
    await readyToSend(page);
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-error')).toContainText('plus de 30 minutes');
    await expect(page.getByTestId('send-go')).toHaveCount(0);
    expect(server.smtp.received).toHaveLength(0);
  });

  /** A draft of one photo whose channels are the team Paiement and, when asked, a team that the settings no longer have. */
  async function draftWithChannels(page: Page, channels: string[]): Promise<number> {
    const id = await draftWith(page, ['Retard']);
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const rev = (await readDraft(page, id)).rev;
    expect((await page.request.put(`/api/v1/messages/drafts/${id}`, { headers, data: { subject: 'Un sujet', channels, rev } })).ok()).toBe(true);
    return id;
  }

  test('feuille : a channel gone from the settings is shown, and unticking it takes it off the draft', async ({ page }) => {
    const id = await draftWithChannels(page, ['team:payments:mail', 'team:fantome:mail']);
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('sheet-to-team:fantome:mail')).toContainText('retiré des réglages');
    await page.getByTestId('sheet-to-team:fantome:mail').click();
    await expect(page.getByTestId('sheet-to-team:fantome:mail')).toHaveCount(0);
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await expect.poll(async () => (await readDraft(page, id)).channels).toEqual(['team:payments:mail']);
  });

  test('feuille : the links of the sheet cannot be followed', async ({ page }) => {
    const id = await draftWithChannels(page, ['team:payments:mail']);
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('sheet-frame')).toHaveAttribute('srcdoc', /<base target="_blank">/);
    await expect(page.getByTestId('sheet-frame')).toHaveAttribute('srcdoc', /pointer-events:none/);
  });

  test('lien : the team and the alert of a link are put on the draft; a draft that was sent is no longer the mail in progress', async ({ page }) => {
    await page.goto(`/courriers?tpl=incident&cluster=banc&episode=1&team=payments&at=${Date.now()}`);
    await page.getByTestId('compose-link-start').click();
    await expect(page.getByTestId('sheet')).toBeVisible();
    const items = ((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] }).items;
    expect(items).toHaveLength(1);
    const made = await readDraft(page, items[0].id);
    expect(made.channels).toEqual(['team:payments:mail']);
    expect(made.about).toEqual([{ cluster: 'banc', episode: 1 }]);
    // Sent, it stays in the list but the next photo starts another draft.
    await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    // Without a reload: what a send left (the result of the draft) lives in the page.
    await page.evaluate(() => {
      history.pushState({}, '', '/c/banc');
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    await page.getByTestId('header-photo-toggle').click();
    await page.getByTestId('tray-this-view').click();
    await expect.poll(async () => ((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: unknown[] }).items.length).toBe(2);
  });

  /** A draft with a subject and a recipient, ready to be read and sent. */
  async function sendable(page: Page, titles: string[]): Promise<number> {
    const id = await draftWith(page, titles);
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const rev = (await readDraft(page, id)).rev;
    expect((await page.request.put(`/api/v1/messages/drafts/${id}`, { headers, data: { subject: 'Un sujet', channels: ['team:payments:mail'], rev } })).ok()).toBe(true);
    return id;
  }

  /** The send of another tab: a reading, then its token. */
  async function sendByApi(page: Page, id: number) {
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const p = await page.request.post(`/api/v1/messages/drafts/${id}/preview`, { headers, data: { channels: ['team:payments:mail'] } });
    const { token } = (await p.json()) as { token: string };
    expect((await page.request.post(`/api/v1/messages/drafts/${id}/send`, { headers, data: { token } })).ok()).toBe(true);
  }

  test('relecture 2.2 : « Relire » after a send that never reached the server asks the state only, and posts nothing', async ({ page }) => {
    await readyToSend(page);
    let posts = 0;
    await page.route('**/messages/drafts/*/send', (route) => {
      posts++;
      return route.abort();
    });
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-unknown')).toContainText('Peut-être parti.');
    await page.getByTestId('send-back').click();
    await page.getByTestId('compose-review').click();
    // A new reading is offered, and nothing was posted by the reading.
    await expect(page.getByTestId('send-go')).toBeVisible();
    expect(posts).toBe(1);
    expect(server.smtp.received).toHaveLength(0);
  });


  test('relecture 2.1 : a refusal the server codes (422) says « Rien n’est parti », never « peut-être parti »', async ({ page }) => {
    await page.route('**/api/v1/messages/drafts/*/send', async (route) => {
      await route.fulfill({ status: 422, contentType: 'application/json', body: JSON.stringify({ code: 'too_many_recipients', error: 'too many recipients' }) });
    });
    await readyToSend(page);
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-error')).toContainText('Rien n’est parti');
    await expect(page.getByTestId('send-unknown')).toHaveCount(0);
    expect(server.smtp.received).toHaveLength(0);
  });

  test('relecture 2.1 : a draft sent from another tab is read again on « already_sent », and is not shown « peut-être parti »', async ({ page }) => {
    const id = await readyToSend(page);
    await sendByApi(page, id); // the other tab; this one does not know
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('sheet-sent')).toBeVisible();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    await expect(page.getByTestId('send-unknown')).toHaveCount(0);
    expect(server.smtp.received).toHaveLength(1);
  });


  test('relecture 2.5 : a send the server holds as « sending » is followed: said at the loading, and left when the state says nothing went', async ({ page }) => {
    const id = await sendable(page, ['Retard']);
    let sending = true;
    // The real answers, completed with the state of a send in hand (the field `sent_state` is the server's).
    await page.route(/\/api\/v1\/messages\/drafts(\/\d+)?$/, async (route) => {
      if (!sending || route.request().method() !== 'GET') return route.continue();
      const res = await route.fetch();
      const body = (await res.json()) as { items?: object[] };
      const mark = (d: object) => ({ ...d, sent_ms: 1700000000000, sent_id: 1, sent_state: 'sending' });
      await route.fulfill({ response: res, json: body.items ? { ...body, items: body.items.map(mark) } : mark(body) });
    });
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('send-error')).toContainText('Envoi en cours');
    sending = false;
    // The next reading says that no send is on record: the screen says that nothing went (review 4.4: it no longer forgets it) and the sheet is typeable again.
    await expect(page.getByTestId('send-error')).toContainText('Rien n’est parti', { timeout: 30_000 });
    await expect(page.getByTestId('compose-review')).toBeVisible();
  });

  test('relecture 4.3 : a reading that fails while a send is followed does not end the following', async ({ page }) => {
    const id = await sendable(page, ['Retard']);
    let mode: 'sending' | 'cut' | 'free' = 'sending';
    let cuts = 0;
    await page.route(/\/api\/v1\/messages\/drafts(\/\d+)?$/, async (route) => {
      if (mode === 'free' || route.request().method() !== 'GET') return route.continue();
      if (mode === 'cut' && /drafts\/\d+$/.test(route.request().url())) {
        cuts++;
        return route.abort();
      }
      const res = await route.fetch();
      const body = (await res.json()) as { items?: object[] };
      const mark = (d: object) => ({ ...d, sent_ms: 1700000000000, sent_id: 1, sent_state: 'sending' });
      await route.fulfill({ response: res, json: body.items ? { ...body, items: body.items.map(mark) } : mark(body) });
    });
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('send-error')).toContainText('Envoi en cours');
    mode = 'cut';
    await expect.poll(() => cuts, { timeout: 30_000 }).toBeGreaterThan(0);
    mode = 'free'; // the relay refused meanwhile: the server holds nothing sent
    await expect(page.getByTestId('send-error')).toContainText('Rien n’est parti', { timeout: 30_000 });
    await expect(page.getByTestId('compose-review')).toBeVisible();
  });

  test('relecture 4.1 : a 504 without a code, and the state that cannot be read either, is « peut-être parti », never « rien n’est parti »', async ({ page }) => {
    await readyToSend(page);
    let cut = false;
    await page.route('**/api/v1/messages/drafts/*', (route) => (cut && route.request().method() === 'GET' ? route.abort() : route.fallback()));
    await page.route('**/messages/drafts/*/send', async (route) => {
      cut = true;
      await route.fulfill({ status: 504, contentType: 'text/plain', body: 'Gateway Timeout' });
    });
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-unknown')).toContainText('Peut-être parti.');
    await expect(page.getByTestId('send-error')).toHaveCount(0);
  });

  test('relecture 2.5 : a refusal of the relay shown after a send the server holds is replaced by what it holds', async ({ page }) => {
    const id = await sendable(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    // The server really sends; the answer the screen gets is a refusal of the relay (the state it holds says otherwise).
    await page.route('**/messages/drafts/*/send', async (route) => {
      await route.fetch();
      await route.fulfill({ status: 502, contentType: 'application/json', body: JSON.stringify({ code: 'send_failed', error: 'relay (refused)' }) });
    });
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    await expect(page.getByTestId('send-error')).toHaveCount(0);
    expect(server.smtp.received).toHaveLength(1);
  });


  test('relecture 2.3 : the result of a send is seen on the draft that was open, without ?draft= in the address', async ({ page }) => {
    await draftWith(page, ['Autre']);
    const id = await sendable(page, ['Retard']); // the most recent: the current one
    await page.goto('/courriers?tab=draft');
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    await expect(page.getByTestId('sheet-sent')).toBeVisible();
    // The sheet is still the one that was sent (its subject), not the other draft that became the current one.
    await expect(page.getByTestId('sheet-subject')).toHaveValue('Un sujet');
    await expect(page.getByTestId('sheet-sent')).toBeVisible();
    expect(((await readDraft(page, id)) as { rev: number }).rev).toBeGreaterThan(0);
  });

  test('relecture 2.4 : the draft opened after another one was sent shows its own photos', async ({ page }) => {
    await draftWith(page, ['Un']);
    const sent = await sendable(page, ['Deux', 'Trois']);
    await sendByApi(page, sent);
    await page.goto('/courriers?tab=draft');
    await expect(page.getByTestId('piece')).toHaveCount(1);
    await expect(page.getByTestId('pieces-empty')).toHaveCount(0);
  });


  test('relecture 2.6 : coming back to a draft at once opens its sheet on what was typed, and the next typing is not refused', async ({ page }) => {
    const a = await draftWith(page, ['Un']);
    const b = await draftWith(page, ['Deux']);
    await page.goto(`/courriers?draft=${a}`);
    let release = () => {};
    const gate = new Promise<void>((r) => (release = r));
    await page.route(/\/api\/v1\/messages\/drafts\/\d+$/, async (route) => {
      if (route.request().method() === 'PUT') await gate;
      await route.continue();
    });
    await page.getByTestId('sheet-subject').fill('Nouveau');
    await page.getByTestId('compose-draft').and(page.locator(`[data-draft="${b}"]`)).click();
    await page.getByTestId('compose-draft').and(page.locator(`[data-draft="${a}"]`)).click();
    release();
    await expect(page.getByTestId('sheet-subject')).toHaveValue('Nouveau');
    await page.getByTestId('sheet-subject').fill('Nouveau suite');
    await expect.poll(async () => ((await (await page.request.get(`/api/v1/messages/drafts/${a}`)).json()) as { subject: string }).subject).toBe('Nouveau suite');
    await expect(page.getByTestId('sheet-changed')).toHaveCount(0);
  });


  test('relecture 2.10 : when the server names no cluster the reader lacks, the screen names none', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    const id = await draftWith(page, ['Retard']);
    await page.route('**/messages/drafts/*/preview', async (route) => {
      const res = await route.fetch();
      await route.fulfill({ response: res, json: { ...((await res.json()) as object), missing: [], clusters: ['cache-1', 'cache-2'] } });
    });
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Un sujet');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-reader')).toContainText('rôle opérateur');
    await expect(page.getByTestId('send-reader')).not.toContainText('cache-1');
    await expect(page.getByTestId('send-reader')).not.toContainText('il vous manque');
  });


  test('relecture 2.11 : a failed export is said beside its button and does not hold « Relire »', async ({ page }) => {
    const id = await sendable(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.route('**/messages/drafts/*/export', (route) => route.abort());
    await page.getByTestId('sheet-export').click();
    await expect(page.getByTestId('sheet-export-failure')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await expect(page.getByTestId('send-go')).toBeVisible();
  });

  test('relecture 2.11 : a failed erasing is said next to the draft', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.route(/\/api\/v1\/messages\/drafts\/\d+$/, (route) => (route.request().method() === 'DELETE' ? route.abort() : route.continue()));
    await page.getByTestId('compose-erase').click();
    await page.getByTestId('compose-erase-yes').click();
    await expect(page.getByTestId('compose-failure')).toBeVisible();
    await expect(page.getByTestId('sheet-subject')).toBeVisible();
  });


  test('relecture 2.13 : what another tab refused is kept when the page is left, and comes back with the choice', async ({ page }) => {
    const a = await draftWith(page, ['Un']);
    const b = await draftWith(page, ['Deux']);
    await page.goto(`/courriers?draft=${a}`);
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const rev = (await readDraft(page, a)).rev;
    expect((await page.request.put(`/api/v1/messages/drafts/${a}`, { headers, data: { subject: 'Ailleurs', rev } })).ok()).toBe(true);
    await page.getByTestId('sheet-subject').fill('Mien');
    await expect(page.getByTestId('sheet-changed')).toBeVisible();
    await page.getByTestId('compose-draft').and(page.locator(`[data-draft="${b}"]`)).click();
    await page.getByTestId('compose-draft').and(page.locator(`[data-draft="${a}"]`)).click();
    await expect(page.getByTestId('sheet-subject')).toHaveValue('Mien');
    await expect(page.getByTestId('sheet-changed')).toBeVisible();
  });

});


test.describe('relecture web 11 à 20', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('brouillons : erasing asks first, then erases the draft and its photos', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await expect(page.getByTestId('compose-change-template')).toHaveAttribute('href', '/courriers?tpl=new');
    await page.getByTestId('compose-erase').click();
    await expect(page.getByTestId('compose-erase-ask')).toContainText('Effacer ce brouillon et ses photos ?');
    await page.getByTestId('compose-erase-no').click();
    expect(((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: unknown[] }).items).toHaveLength(1);
    await page.getByTestId('compose-erase').click();
    await page.getByTestId('compose-erase-yes').click();
    await expect(page.getByTestId('compose-empty')).toBeVisible();
    expect(((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: unknown[] }).items).toHaveLength(0);
  });

  test('brouillons : a list that cannot be read is said and nothing is started on it; an unknown draft in the address is said', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.route('**/api/v1/messages/drafts', (route) => (route.request().method() === 'GET' ? route.abort() : route.continue()));
    await page.goto('/courriers?tab=draft');
    await expect(page.getByTestId('compose-unreadable')).toBeVisible();
    await expect(page.getByTestId('compose-empty')).toHaveCount(0);
    await page.unroute('**/api/v1/messages/drafts');
    await page.getByTestId('compose-retry').click();
    await expect(page.getByTestId('sheet')).toBeVisible();
    await page.goto(`/courriers?draft=${id + 1000}`);
    await expect(page.getByTestId('compose-unknown')).toBeVisible();
    expect(((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: unknown[] }).items).toHaveLength(1);
  });

  test('brouillons : the list gives the number of photos, no draft is read one by one', async ({ page }) => {
    await draftWith(page, ['Un']);
    await draftWith(page, ['Deux', 'Trois']);
    await draftWith(page, ['Quatre']);
    const read = new Set<string>();
    page.on('request', (r) => {
      if (r.method() === 'GET' && /\/api\/v1\/messages\/drafts\/\d+$/.test(r.url())) read.add(r.url());
    });
    await page.goto('/courriers?tab=draft');
    await expect(page.getByTestId('compose-draft')).toHaveCount(3);
    await expect(page.getByTestId('compose-draft').first()).toContainText('photo');
    expect(read.size).toBeLessThanOrEqual(1);
  });

  test('brouillons : « Changer de modèle » leads to the templates and keeps the draft', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('compose-change-template').click();
    await expect(page).toHaveURL(/\/courriers\?tpl=new$/);
    await expect(page.getByTestId('compose-templates')).toBeVisible();
    expect(((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: unknown[] }).items).toHaveLength(1);
  });

  /** « Photo de cette vue » on a screen; returns the photo that the draft then holds. */
  async function viewPhoto(page: Page, address: string) {
    await page.goto(address);
    await page.getByTestId('header-photo-toggle').click();
    await page.getByTestId('tray-this-view').click();
    await expect(page.getByTestId('tray-said')).toContainText('Photo ajoutée');
    const items = ((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] }).items;
    return ((await readDraft(page, items[0].id)).pieces ?? [])[0];
  }
  /** Takes a problem of `retard` in the column, the first or the last of its lines: its button « Photo » is then under it. */
  async function takeProblem(page: Page, which: 'first' | 'last' = 'first') {
    await page.goto('/c/retard');
    await problems(page, 'growing_lag');
    const fold = page.getByTestId('issues-lesser');
    if (which === 'last' && (await fold.isVisible()) && !(await fold.evaluate((el) => (el.parentElement as HTMLDetailsElement).open))) await fold.click();
    const lines = page.getByTestId('issues-panel').locator('button[aria-pressed]');
    await (which === 'last' ? lines.last() : page.getByTestId('issue-growing_lag')).click();
  }
  /** The button of the first problem of `retard`; returns the photo it adds. */
  async function issuePhoto(page: Page) {
    await takeProblem(page);
    await page.getByTestId('issue-photo-toggle').first().click();
    await page.getByTestId('issue-photo-add').first().click();
    await expect(page.getByTestId('issue-photo-said')).toContainText('Photo ajoutée');
    const items = ((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] }).items;
    return ((await readDraft(page, items[0].id)).pieces ?? []).find((p) => p.kind === 'issue');
  }

  test('photo : the object of a group page is the group, not the topic of another parameter', async ({ page }) => {
    expect((await viewPhoto(page, '/c/banc/g/billing')).object).toBe('billing');
  });

  test('photo : the link of a view carries the date of the reading', async ({ page }) => {
    const photo = await viewPhoto(page, '/c/banc/g/billing');
    expect(photo.link).toBe(`/c/banc/g/billing?at=${photo.at}`);
  });

  test('photo : the link of a problem carries the date of the reading', async ({ page }) => {
    expect((await issuePhoto(page))?.link).toMatch(/^\/c\/retard\?at=\d+$/);
  });

  test('photo : the bars of a photo carry their figure', async ({ page }) => {
    const bars = (await issuePhoto(page))?.bars ?? [];
    expect(bars.length).toBeGreaterThan(0);
    for (const b of bars) expect(b.text).toMatch(/\d/);
  });

  test('menu : the menu of the last problem is whole in the visible zone at 1280', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await takeProblem(page, 'last');
    await page.getByTestId('issue-photo-toggle').last().click();
    const menu = page.getByTestId('issue-photo-menu');
    await expect(menu).toBeVisible();
    const box = (await menu.boundingBox())!;
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.y + box.height).toBeLessThanOrEqual(720);
    expect(box.x + box.width).toBeLessThanOrEqual(1280);
    // What is seen at the bottom corner of the menu is the menu itself: nothing cuts or covers it.
    const covered = await menu.evaluate((el) => {
      const r = el.getBoundingClientRect();
      const at = document.elementFromPoint(r.right - 4, r.bottom - 4);
      return !!at && el.contains(at);
    });
    expect(covered).toBe(true);
  });

  test('menu : the camera is alone at 1280 so that the line of a problem keeps its width', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await takeProblem(page);
    const toggle = page.getByTestId('issue-photo-toggle').first();
    await expect(page.getByTestId('issue-photo-label').first()).toBeHidden();
    await expect(toggle).toHaveAccessibleName('Photo');
    const box = (await toggle.boundingBox())!;
    expect(box.width).toBeLessThan(40);
  });
});

test.describe('relecture web J1a bis', () => {
  test.use({ baseURL: composeURL });
  let server: ComposeServer;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    server = await startComposeServer();
  });
  test.afterAll(async () => {
    await server?.stop();
  });
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    server.smtp.reset();
    await login(page);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('photo : a live view is dated by the last reading of the cluster that the summary gives, not by the moment of the click', async ({ page }) => {
    const list = (await (await page.request.get('/api/v1/clusters')).json()) as { items: { id: string; read_at?: number }[] };
    const banc = list.items.find((c) => c.id === 'banc');
    expect(banc?.read_at ?? 0).toBeGreaterThan(0);
    await page.goto('/c/banc');
    await page.getByTestId('header-photo-toggle').click();
    await page.getByTestId('tray-this-view').click();
    await expect(page.getByTestId('header-photo-count')).toHaveText('1');
    const drafts = ((await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] }).items;
    const one = (await (await page.request.get(`/api/v1/messages/drafts/${drafts[0].id}`)).json()) as { pieces?: { at: number }[] };
    // The reading of the summary is read again after the click: a later reading may have come, never an earlier one, and never the click's own time.
    expect(one.pieces?.[0].at).toBe(banc!.read_at);
  });

  test('brouillon envoyé : the state is the server\'s, survives a reload, is read only and is no longer the mail in progress', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await page.getByTestId('compose-review').click();
    await page.getByTestId('send-go').click();
    await expect(page.getByTestId('send-result')).toContainText('Remis au relais');
    const made = (await (await page.request.get(`/api/v1/messages/drafts/${id}`)).json()) as { sent_ms?: number; sent_id?: number };
    expect(made.sent_ms ?? 0).toBeGreaterThan(0);
    expect(made.sent_id ?? 0).toBeGreaterThan(0);
    await page.reload();
    await expect(page.getByTestId('sheet-sent')).toBeVisible();
    await expect(page.getByTestId('sheet-subject')).toBeDisabled();
    await expect(page.getByTestId('compose-review')).toHaveCount(0);
    await expect(page.getByTestId('header-photo-count')).toHaveCount(0);
    expect(server.smtp.received).toHaveLength(1);
  });

  test('feuille : without a recipient the sheet and the copy are made all the same, the reason is said and no send is offered', async ({ page }) => {
    const id = await draftWith(page, ['Retard']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Retard de billing-sink');
    await expect(page.getByTestId('sheet-need')).toHaveAttribute('data-reason', 'no_recipient');
    await expect(page.getByTestId('sheet-frame')).toBeVisible();
    await expect(page.getByTestId('sheet-copy')).toBeEnabled();
    await expect(page.getByTestId('compose-review')).toBeDisabled();
    await expect(page.getByTestId('send-go')).toHaveCount(0);
    // Without a subject the reason is the subject's.
    await page.getByTestId('sheet-to-team:payments:mail').click();
    await page.getByTestId('sheet-subject').fill('');
    await expect(page.getByTestId('sheet-need')).toHaveAttribute('data-reason', 'no_subject');
    await expect(page.getByTestId('sheet-copy')).toBeEnabled();
    await expect(page.getByTestId('compose-review')).toBeDisabled();
  });

  test('déconnexion : the next account finds nothing of the drafts, the photos or the subject of the previous one', async ({ page }) => {
    const id = await draftWith(page, ['Retard secret']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Sujet du compte précédent');
    await expect(page.getByTestId('header-photo-count')).toHaveText('1');
    await page.locator('header details.user summary').click();
    await page.getByRole('button', { name: 'Se déconnecter' }).click();
    await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
    // Another account, in the same tab, without a reload: the page keeps nothing of the previous one (the bar of the camera has no count).
    await login(page, 'alice');
    await expect(page.getByTestId('header-photo-count')).toHaveCount(0);
    await page.goto('/courriers?tab=draft');
    await expect(page.getByTestId('header-photo-count')).toHaveCount(0);
    expect(await page.content()).not.toContain('Retard secret');
    expect(await page.content()).not.toContain('Sujet du compte précédent');
  });

  test('déconnexion : when the drafts of the next account cannot be read, nothing of the previous one is shown in their place', async ({ page }) => {
    const id = await draftWith(page, ['Retard secret']);
    await page.goto(`/courriers?draft=${id}`);
    await page.getByTestId('sheet-subject').fill('Sujet du compte précédent');
    await expect(page.getByTestId('header-photo-count')).toHaveText('1');
    // Nothing the signed-out page asks may come back as a refusal (which would also make the page forget): the sign-out alone must do it.
    const quiet = (route: import('@playwright/test').Route) => (/\/api\/v1\/(session|login|logout)$/.test(route.request().url()) ? route.continue() : route.abort());
    await page.route('**/api/v1/**', quiet);
    await page.locator('header details.user summary').click();
    await page.getByRole('button', { name: 'Se déconnecter' }).click();
    await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
    await page.unroute('**/api/v1/**', quiet);
    await page.route('**/api/v1/messages/drafts', (route) => (route.request().method() === 'GET' ? route.abort() : route.continue()));
    await login(page, 'alice');
    // Without a reload, to the page of the mail: the list cannot be read, and what the previous account left is not what is shown.
    await page.evaluate(() => {
      history.pushState({}, '', '/courriers?tab=draft');
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    await expect(page.getByTestId('compose-unreadable')).toBeVisible();
    await expect(page.getByTestId('header-photo-count')).toHaveCount(0);
    expect(await page.content()).not.toContain('Retard secret');
    expect(await page.content()).not.toContain('Sujet du compte précédent');
  });
});
