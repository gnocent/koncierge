import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs, showColumns, view } from './frame-helpers';

// The tab « Fiches » of the organization: the notes written by an
// operator, read by whoever may see their cluster. Accounts of e2e/serve.sh: `admin` operates
// everything, `lecteur` reads everything, `alice` operates `banc`, reads `demo` and `atelier` and
// has no role on `wide` and `large`. The teams `sales` and `payments` are in the configuration.

const tab = '/c/banc/org?tab=notes';
/** The drawing by subject: a note opened there stands on its sheet, its title whole. */
const bySubject = `${tab}&by=subject`;
/** The list of the notes: the table by subject. */
const listed = `${bySubject}&as=table`;
/** The buttons that would write. « Annoter », at the foot of the column, is there for a reader too, locked and saying why. */
const writeActs = 'main .act:not([data-go]):not(.more):not(.cam):not(.xbtn):not([data-testid="object-annotate-locked"])';

const headers = async (page: Page) => ({ 'X-Requested-With': 'koncierge', 'X-CSRF-Token': ((await (await page.request.get('/api/v1/session')).json()).csrf as string | undefined) ?? '' });

/** A note written behind the interface, to set a test up. */
async function write(page: Page, body: Record<string, unknown>) {
  const r = await page.request.post('/api/v1/notes', { data: { keywords: [], body: '', ...body }, headers: await headers(page) });
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()) as { id: number };
}

async function openFirst(page: Page) {
  await page.goto(bySubject);
  await expect(page.getByTestId('notes')).toBeVisible();
}

const shelf = (page: Page, name: string) => page.getByRole('button', { name: new RegExp(`^${name}, `) });

test('with no note, the tab says so and offers the first one to an operator, and only says it to a reader', async ({ page, browser }) => {
  await login(page);
  // Notes written by the other specs of this run are not what this one is about.
  const all = await (await page.request.get('/api/v1/notes')).json();
  for (const n of all.items ?? []) {
    const r = await page.request.delete(`/api/v1/notes/${n.id}`, { data: {}, headers: await headers(page) });
    expect(r.status()).toBe(204);
  }
  await openFirst(page);
  await expect(page.getByTestId('notes-empty')).toContainText('Rien n’est encore écrit de ce cluster');
  await expect(page.getByTestId('note-first')).toBeVisible();
  await expect(page.getByTestId('org-tab-notes')).toHaveAttribute('aria-current', 'page');

  const reader = await browser.newContext({ locale: 'fr-FR' });
  const rp = await reader.newPage();
  await login(rp, 'lecteur');
  await rp.goto(tab);
  await expect(rp.getByTestId('notes-empty')).toBeVisible();
  await expect(rp.getByTestId('notes-advice-readonly')).toContainText('Un operator peut en écrire.');
  await expect(rp.getByTestId('note-first')).toBeDisabled();
  await expect(rp.getByTestId('notes-readonly')).toHaveText('réservé aux opérateurs');
  await expect(rp.locator(writeActs)).toHaveCount(0);
  await reader.close();
});

test('an operator writes, reads, changes, finds and deletes a note', async ({ page }) => {
  await login(page);
  await openFirst(page);
  await page.getByTestId('note-new').click();
  await expect(page.getByTestId('note-editor')).toBeVisible();

  await page.getByTestId('note-title').fill('Procédure : retard du groupe billing.settle');
  await page.getByTestId('note-keywords').fill('Retard, billing, retard');
  await page.getByTestId('note-about-team').click();
  await page.getByTestId('note-team-payments').click();
  await page.getByTestId('note-body').fill('# Quand agir\n\nLe retard dépasse **15 minutes** :\n\n- vérifier les rebalances\n- prévenir `astreinte`\n\nVoir [l’annuaire](https://wiki.example/astreinte).');
  // The preview is the Markdown, drawn.
  const preview = page.getByTestId('note-preview');
  await expect(preview.locator('h3')).toHaveText('Quand agir');
  await expect(preview.locator('li')).toHaveCount(2);
  await expect(preview.locator('strong')).toHaveText('15 minutes');
  await expect(page.getByTestId('note-count-bytes')).toContainText(/\/ 16\s384 octets/);
  await expect(page.getByTestId('note-count')).toHaveAttribute('data-state', 'ok');
  await page.getByTestId('note-save').click();

  // Its own address, and the note as it is read.
  await expect(page).toHaveURL(/tab=notes&by=subject&note=\d+/);
  await expect(page.getByTestId('note-heading')).toHaveText('Procédure : retard du groupe billing.settle');
  await expect(page.getByTestId('note-about')).toHaveText('équipe payments');
  await expect(page.getByTestId('note-by')).toHaveText('admin');
  await expect(page.getByTestId('note-sheet').locator('dt:text-is("Créée") + dd')).toHaveText(/^le \S/);
  await expect(page.getByTestId('notes-pane').locator('.kw li')).toHaveText(['retard', 'billing']);
  const link = page.getByTestId('note-text').getByRole('link', { name: 'l’annuaire' });
  await expect(link).toHaveAttribute('href', 'https://wiki.example/astreinte');
  await expect(link).toHaveAttribute('target', '_blank');
  await expect(link).toHaveAttribute('rel', /noopener/);
  await page.reload();
  await expect(page.getByTestId('note-heading')).toHaveText('Procédure : retard du groupe billing.settle');

  // Change it: the keywords already used are one click away.
  await page.getByTestId('note-edit').click();
  await expect(page.getByTestId('note-title')).toHaveValue('Procédure : retard du groupe billing.settle');
  await expect(page.getByTestId('note-used-billing')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('note-used-billing').click();
  await expect(page.getByTestId('note-keywords')).toHaveValue('retard');
  await page.getByTestId('note-title').fill('Retard de billing.settle : la procédure');
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-heading')).toHaveText('Retard de billing.settle : la procédure');
  await expect(page.getByTestId('notes-pane').locator('.kw li')).toHaveText(['retard']);

  // The list, the search on any word, the filter by what a note is about.
  await view(page, 'notes-view-table');
  await showColumns(page, 'notes-table', 'subject');
  const row = page.getByTestId('note-row').filter({ hasText: 'Retard de billing.settle' });
  await expect(row).toHaveCount(1);
  await expect(row.locator('[data-col="subject"]')).toHaveText('payments');
  await page.getByTestId('notes-search').fill('rebalances astreinte');
  await expect(page).toHaveURL(/q=rebalances/);
  await expect(row).toHaveCount(1);
  await page.getByTestId('notes-search').fill('introuvable-zzz');
  await expect(page.getByTestId('notes-nomatch')).toBeVisible();
  await page.getByTestId('notes-search').fill('');
  await expect(row).toHaveCount(1);
  // A subject with no note has no shelf: its filter is asked by the address.
  await page.goto(`${listed}&about=general`);
  await expect(page.getByTestId('notes-shelf-off')).toContainText('Générales');
  await expect(row).toHaveCount(0);
  await page.getByTestId('notes-shelf-off').click();
  // The shelf of the team, then the list it narrows.
  await view(page, 'notes-view-drawing');
  // A first click chooses the shelf, a second one narrows to it.
  await shelf(page, 'payments').click();
  await shelf(page, 'payments').click();
  await expect(page).toHaveURL(/about=team(:|%3A)payments/);
  await view(page, 'notes-view-table');
  await expect(row).toHaveCount(1);
  await page.goto(`${listed}&about=team:sales`);
  await expect(page.getByTestId('notes-shelf-off')).toContainText('sales');
  await expect(row).toHaveCount(0);
  await page.getByTestId('notes-shelf-off').click();
  await expect(row).toHaveCount(1);

  // Delete, after a confirmation that can be refused.
  await row.getByTestId('note-link').click();
  await page.getByTestId('note-delete').click();
  await expect(page.getByTestId('note-ask')).toContainText('Retard de billing.settle : la procédure');
  await page.getByRole('button', { name: 'Garder' }).click();
  await expect(page.getByTestId('note-ask')).toHaveCount(0);
  await page.getByTestId('note-delete').click();
  await page.getByTestId('note-delete-confirm').click();
  await expect(page).not.toHaveURL(/note=/);
  await expect(page.getByTestId('note-row').filter({ hasText: 'Retard de billing.settle' })).toHaveCount(0);
});

test('the HTML of a note is shown as text, never built', async ({ page }) => {
  const dialogs: string[] = [];
  page.on('dialog', (d) => {
    dialogs.push(d.message());
    void d.dismiss();
  });
  await login(page);
  const body = 'Du texte <script>alert(1)</script> et <img src=x onerror=alert(2)> et <b>gras</b>.\n\n[piège](javascript:alert(3)) et [sain](https://example.org/a?b=1&c=2)\n\n```\n<script>alert(4)</script>\n```';
  const { id } = await write(page, { title: 'Mémo <b>urgent</b> <script>alert(5)</script>', keywords: ['<i>x</i>'], body });

  // In the editor's preview first.
  await openFirst(page);
  await page.goto(`/c/banc/org?tab=notes&note=${id}`);
  await page.getByTestId('note-edit').click();
  for (const where of [page.getByTestId('note-preview'), page.getByTestId('note-editor')]) {
    await expect(where.locator('script, img, b')).toHaveCount(0);
  }
  await expect(page.getByTestId('note-preview')).toContainText('<script>alert(1)</script>');
  await page.getByTestId('note-cancel').click();

  // Then as it is read.
  const text = page.getByTestId('note-text');
  await expect(text).toContainText('<script>alert(1)</script>');
  await expect(text).toContainText('<img src=x onerror=alert(2)>');
  await expect(text).toContainText('<b>gras</b>');
  await expect(text.locator('script, img, b, i')).toHaveCount(0);
  await expect(page.getByTestId('note').locator('script, img, b, i')).toHaveCount(0);
  await expect(page.getByTestId('notes-pane').locator('script, img, b, i')).toHaveCount(0);
  await expect(page.getByTestId('note-heading')).toHaveText('Mémo <b>urgent</b> <script>alert(5)</script>');
  // A link is an http(s) one only; the other stays as text.
  await expect(text.locator('a')).toHaveCount(1);
  await expect(text.locator('a')).toHaveAttribute('href', 'https://example.org/a?b=1&c=2');
  await expect(text).toContainText('[piège](javascript:alert(3))');
  await expect(text.locator('pre code')).toHaveText('<script>alert(4)</script>');

  // In the list, too, and in the column beside it. The names of the rows are bold by the screen: nothing of the title is built in them.
  await page.goto(listed);
  const link = page.getByTestId('note-link').filter({ hasText: 'Mémo <b>urgent</b>' });
  await expect(link).toHaveText('Mémo <b>urgent</b> <script>alert(5)</script>');
  await expect(link.locator('*')).toHaveCount(0);
  await expect(page.getByTestId('notes').locator('script, img, i, b b')).toHaveCount(0);
  await link.click();
  await expect(text).toContainText('<script>alert(1)</script>');
  await expect(page.getByTestId('note').locator('script, img, b, i')).toHaveCount(0);
  await expect(page.getByTestId('note-sheet').locator('script, img, i')).toHaveCount(0);
  expect(dialogs).toEqual([]);
});

test('the count of bytes says when the limit is near, and past it saving is off and the server refuses', async ({ page }) => {
  await login(page);
  await openFirst(page);
  await page.getByTestId('note-new').click();
  await page.getByTestId('note-title').fill('Une fiche longue');
  const count = page.getByTestId('note-count');
  const save = page.getByTestId('note-save');
  await expect(save).toBeEnabled();

  await page.getByTestId('note-body').fill('a'.repeat(15_000));
  await expect(count).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('note-count-rest')).toHaveText(/^1\s384 restants$/);
  await page.getByTestId('note-body').fill('a'.repeat(15_900));
  await expect(count).toHaveAttribute('data-state', 'near');
  // The limit is in bytes: 8,192 « é » are 16,384 of them, exactly what is taken.
  await page.getByTestId('note-body').fill('é'.repeat(8192));
  await expect(page.getByTestId('note-count-bytes')).toHaveText(/^16\s384 \/ 16\s384 octets$/);
  await expect(count).toHaveAttribute('data-state', 'near');
  await expect(save).toBeEnabled();
  await page.getByTestId('note-body').fill('é'.repeat(8193));
  await expect(count).toHaveAttribute('data-state', 'over');
  await expect(page.getByTestId('note-count-rest')).toHaveText('2 en trop');
  await expect(page.getByTestId('note-over')).toContainText('retirez 2 octets');
  await expect(save).toBeDisabled();
  // The text is not cut.
  await expect(page.getByTestId('note-body')).toHaveValue('é'.repeat(8193));

  // The server refuses the same, whatever the interface does.
  const refused = await page.request.post('/api/v1/notes', { data: { title: 'Trop', keywords: [], body: 'é'.repeat(8193) }, headers: await headers(page) });
  expect(refused.status()).toBe(413);
  expect((await refused.json()).code).toBe('too_large');
  const exact = await page.request.post('/api/v1/notes', { data: { title: 'Pile à la limite', keywords: [], body: 'é'.repeat(8192) }, headers: await headers(page) });
  expect(exact.status()).toBe(201);
});

test('a refusal of the server is told on the screen, and the text stays', async ({ page }) => {
  await login(page);
  await openFirst(page);
  await page.getByTestId('note-new').click();
  await page.getByTestId('note-title').fill('Refusée');
  await page.getByTestId('note-body').fill('Mon texte à garder');
  for (const [status, code, said] of [
    [403, 'forbidden', 'vous n’êtes pas operator du cluster concerné'],
    [413, 'too_large', 'dépasse 16 384 octets'],
  ] as const) {
    await page.route('**/api/v1/notes', (route) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify({ code, error: 'refused' }) }));
    await page.getByTestId('note-save').click();
    await expect(page.getByTestId('note-error')).toHaveAttribute('data-status', String(status));
    await expect(page.getByTestId('note-error')).toContainText(`Le serveur a répondu ${status}`);
    await expect(page.getByTestId('note-error')).toContainText(said);
    await expect(page.getByTestId('note-body')).toHaveValue('Mon texte à garder');
    await page.unroute('**/api/v1/notes');
  }
  await page.getByTestId('note-cancel').click();
  await expect(page.getByTestId('note-editor')).toHaveCount(0);
});

test('a title that is very long is whole in the list, on hover and in the note', async ({ page }) => {
  await login(page);
  const title = 'Reprise après une perte complète du datacenter dc2 : ordre de redémarrage des brokers, vérification des ISR, relecture des groupes de consommateurs et communication aux équipes métiers';
  expect(title.length).toBeLessThanOrEqual(200);
  const { id } = await write(page, { title, keywords: ['dc2'], cluster: 'banc' });
  await page.goto(listed);
  const link = page.locator(`[data-testid="note-row"][data-id="${id}"]`).getByTestId('note-link');
  await expect(link).toHaveAttribute('title', title);
  await expect(link).toHaveText(title);
  // It wraps: the table keeps within its box.
  expect(await page.getByTestId('notes-table').evaluate((t) => t.scrollWidth <= t.parentElement!.clientWidth)).toBe(true);
  await link.click();
  await view(page, 'notes-view-drawing');
  await expect(page.getByTestId('note-heading')).toHaveText(title);
  await expect(page.getByTestId('note-about')).toHaveText('cluster banc');
});

test('a reader sees the notes and no button to write one, and the API refuses him', async ({ page, browser }) => {
  await login(page);
  const { id } = await write(page, { title: 'Fiche lue par un reader', keywords: ['lecture'], body: 'Un texte.' });

  const reader = await browser.newContext({ locale: 'fr-FR' });
  const rp = await reader.newPage();
  await login(rp, 'lecteur');
  await rp.goto(listed);
  await expect(rp.getByTestId('note-row').filter({ hasText: 'Fiche lue par un reader' })).toHaveCount(1);
  await expect(rp.locator(writeActs)).toHaveCount(0);
  await expect(rp.getByTestId('note-new')).toHaveCount(0);
  await rp.goto(`/c/banc/org?tab=notes&note=${id}`);
  await expect(rp.getByTestId('note-heading')).toHaveText('Fiche lue par un reader');
  await expect(rp.getByTestId('note-readonly')).toContainText('Lecture seule');
  await expect(rp.locator(writeActs)).toHaveCount(0);
  await expect(rp.getByTestId('note-edit')).toHaveCount(0);
  await expect(rp.getByTestId('note-delete')).toHaveCount(0);
  const put = await rp.request.put(`/api/v1/notes/${id}`, { data: { title: 'Changée', keywords: [], body: '' }, headers: await headers(rp) });
  expect(put.status()).toBe(403);
  const post = await rp.request.post('/api/v1/notes', { data: { title: 'Écrite', keywords: [], body: '' }, headers: await headers(rp) });
  expect(post.status()).toBe(403);
  await reader.close();
});

test('a note about a cluster is not there for who has no role on it, and its writer may only choose the clusters he operates', async ({ page, browser }) => {
  await login(page);
  const hidden = await write(page, { title: 'Secrète de wide', keywords: ['wide'], cluster: 'wide', body: 'Pas pour alice.' });
  const shared = await write(page, { title: 'Ouverte à tous', keywords: [], body: 'Pour tous.' });

  const ctx = await browser.newContext({ locale: 'fr-FR' });
  const ap = await ctx.newPage();
  await login(ap, 'alice');
  const list = await (await ap.request.get('/api/v1/notes')).json();
  const ids = (list.items as { id: number }[]).map((n) => n.id);
  expect(ids).toContain(shared.id);
  expect(ids).not.toContain(hidden.id);
  // As if it did not exist.
  expect((await ap.request.get(`/api/v1/notes/${hidden.id}`)).status()).toBe(404);
  expect((await ap.request.get('/api/v1/notes?cluster=wide')).status()).toBe(404);
  await ap.goto(listed);
  await expect(ap.getByTestId('note-row').filter({ hasText: 'Ouverte à tous' })).toHaveCount(1);
  await expect(ap.getByTestId('note-row').filter({ hasText: 'Secrète de wide' })).toHaveCount(0);
  await view(ap, 'notes-view-drawing');
  await expect(shelf(ap, 'Générales')).toBeVisible();
  await expect(shelf(ap, 'wide')).toHaveCount(0);
  await ap.goto(`/c/banc/org?tab=notes&note=${hidden.id}`);
  await expect(ap.getByTestId('note-gone')).toBeVisible();

  // She operates banc and reads demo: she writes, and can tie a note to banc only.
  await ap.goto('/c/demo/org?tab=notes');
  await ap.getByTestId('note-new').click();
  await ap.getByTestId('note-about-cluster').click();
  await expect(ap.getByTestId('note-cluster-banc')).toHaveAttribute('aria-pressed', 'true');
  await expect(ap.getByTestId('note-cluster-demo')).toHaveCount(0);
  await expect(ap.getByTestId('note-cluster-atelier')).toHaveCount(0);
  await ap.getByTestId('note-title').fill('Fiche de banc');
  await ap.getByTestId('note-save').click();
  await expect(ap.getByTestId('note-about')).toHaveText('cluster banc');
  // A note of demo, where she only reads, is hers to read and not to change.
  const demo = await write(page, { title: 'Fiche de demo', cluster: 'demo' });
  await ap.goto(`/c/demo/org?tab=notes&note=${demo.id}`);
  await expect(ap.getByTestId('note-readonly')).toContainText('vous êtes reader sur demo');
  await expect(ap.getByTestId('note-edit')).toHaveCount(0);
  await ctx.close();
});

test('the tab and the screen speak English as well', async ({ page }) => {
  await login(page);
  await write(page, { title: 'A note in English mode', keywords: ['en'] });
  await openFirst(page);
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('en');
  await saved;
  try {
    await expect(page.getByTestId('org-tab-notes')).toHaveText('Notes');
    await expect(page.getByTestId('note-new')).toContainText('New note');
    await expect(page.getByTestId('notes-search')).toHaveAttribute('placeholder', 'Object, text…');
    await page.getByTestId('note-new').click();
    await expect(page.getByTestId('note-count-bytes')).toContainText('bytes');
  } finally {
    const back = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
    await prefs(page).lang('fr');
    await back;
  }
});
