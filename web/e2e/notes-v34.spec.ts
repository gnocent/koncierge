import { test, expect } from '@playwright/test';
import { login, putLang } from './helpers';
import { view } from './frame-helpers';
import { openFilters } from './organisation-helpers';

// Notes, v34: the views of the page and the address that holds them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const pressed = async (page: import('@playwright/test').Page, id: string) =>
  expect(page.getByTestId(`notes-view-${id}`)).toHaveAttribute('aria-pressed', 'true');

test('each button of the views sets `as` in the address, and `about`, `q` stay; the keywords are the view of office', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&about=general&q=zz');
  await pressed(page, 'keywords');
  await expect(page).not.toHaveURL(/as=/);

  await view(page, 'notes-view-subjects');
  await expect(page).toHaveURL(/as=subjects/);
  await pressed(page, 'subjects');

  await view(page, 'notes-view-list');
  await expect(page).toHaveURL(/as=list/);
  await pressed(page, 'list');

  await view(page, 'notes-view-keywords');
  await expect(page).not.toHaveURL(/as=/);
  await pressed(page, 'keywords');

  await expect(page).toHaveURL(/about=general/);
  await expect(page).toHaveURL(/q=zz/);
});

test('the empty state is shown under the three views', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&q=no-note-has-this-text-zz');
  for (const v of ['keywords', 'subjects', 'list']) {
    await view(page, `notes-view-${v}`);
    await expect(page.getByTestId('notes-nomatch')).toBeVisible();
  }
});

const headers = async (page: import('@playwright/test').Page) => ({ 'X-Requested-With': 'koncierge', 'X-CSRF-Token': ((await (await page.request.get('/api/v1/session')).json()).csrf as string | undefined) ?? '' });

/** A note written behind the interface, to set a test up. */
async function write(page: import('@playwright/test').Page, body: Record<string, unknown>) {
  const r = await page.request.post('/api/v1/notes', { data: { keywords: [], body: '', ...body }, headers: await headers(page) });
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()) as { id: number };
}

test('keywords: a card per keyword, a note under each of its keywords, a long title cut and whole on hover, HTML shown as text', async ({ page }) => {
  const title = `O46 ${'très long titre de fiche '.repeat(8)}`.slice(0, 200);
  expect(title.length).toBe(200);
  const long = await write(page, { title, keywords: ['o46-a', 'o46-b'], body: 'x' });
  await write(page, { title: 'O46 <b>gras</b> <script>alert(1)</script>', keywords: ['o46-a', '<i>o46</i>'] });
  await page.goto('/c/banc/org?tab=notes&as=keywords&q=O46');
  await pressed(page, 'keywords');
  const cardA = page.getByTestId('notes-keyword-card').filter({ has: page.locator('[data-testid="notes-keyword-name"]', { hasText: /^o46-a$/ }) });
  await expect(cardA.getByTestId('note-card-line')).toHaveCount(2);
  await expect(cardA.getByTestId('notes-keyword-count')).toHaveAttribute('data-count', '2');
  const cardB = page.getByTestId('notes-keyword-card').filter({ has: page.locator('[data-testid="notes-keyword-name"]', { hasText: /^o46-b$/ }) });
  const link = cardB.getByTestId('note-card-link');
  await expect(link).toHaveAttribute('title', title);
  expect(await link.evaluate((a) => a.scrollHeight >= a.clientHeight && getComputedStyle(a).overflow === 'hidden')).toBe(true);
  // HTML of a title and of a keyword: text, never built.
  const all = page.getByTestId('notes-keywords');
  await expect(all).toContainText('O46 <b>gras</b> <script>alert(1)</script>');
  await expect(all).toContainText('<i>o46</i>');
  await expect(all.getByTestId('note-card-link').locator('*')).toHaveCount(0);
  await expect(all.getByTestId('notes-keyword-name').locator('*')).toHaveCount(0);
  await link.click();
  await expect(page).toHaveURL(new RegExp(`note=${long.id}`));
  await expect(page.getByTestId('note-heading')).toHaveText(title);
});

test('keywords: no note matching shows the state said, and no card', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&as=keywords&q=no-note-has-this-text-zz');
  await expect(page.getByTestId('notes-nomatch')).toBeVisible();
  await expect(page.getByTestId('notes-keyword-card')).toHaveCount(0);
});

test('subjects: the general notes, those of a team and those of a cluster each stand in their column, under their name', async ({ page }) => {
  await write(page, { title: 'O47 générale', keywords: ['o47'] });
  await write(page, { title: 'O47 équipe', keywords: ['o47'], team: 'payments' });
  await write(page, { title: 'O47 cluster', keywords: ['o47'], cluster: 'banc' });
  await page.goto('/c/banc/org?tab=notes&as=subjects&q=O47');
  await pressed(page, 'subjects');
  await expect(page.getByTestId('notes-subject-general').getByTestId('note-card-link')).toHaveText(['O47 générale']);
  await expect(page.getByTestId('notes-subject-teams').locator('[data-team="payments"]').getByTestId('note-card-link')).toHaveText(['O47 équipe']);
  await expect(page.getByTestId('notes-subject-clusters').locator('[data-cluster="banc"]').getByTestId('note-card-link')).toHaveText(['O47 cluster']);
  await expect(page.getByTestId('notes-subject-teams').locator('h4')).toHaveText(['payments']);
  // A click opens the note; the way back keeps the view.
  await page.getByTestId('notes-subject-teams').getByTestId('note-card-link').click();
  await expect(page.getByTestId('note-heading')).toHaveText('O47 équipe');
  await page.getByTestId('notes-back').click();
  await pressed(page, 'subjects');
});

test('list: keywords as pills, freshness on a gauge; the count is under the three views', async ({ page }) => {
  await write(page, { title: 'O48 fiche', keywords: ['o48-un', 'o48-deux'] });
  await page.goto('/c/banc/org?tab=notes&q=O48');
  const counts: string[] = [];
  for (const v of ['keywords', 'subjects', 'list']) {
    await view(page, `notes-view-${v}`);
    await expect(page.getByTestId('notes-count')).toBeVisible();
    counts.push((await page.getByTestId('notes-count').innerText()).trim());
  }
  expect(new Set(counts).size).toBe(1);
  const row = page.getByTestId('note-row').filter({ hasText: 'O48 fiche' });
  await expect(row.locator('.kw')).toHaveText(['o48-un', 'o48-deux']);
  await expect(row.getByTestId('note-fresh')).toHaveAttribute('data-days', /^\d+$/);
});

test('a note opens in the column of the right and the list stays visible; its shortcuts and its way back', async ({ page }) => {
  const team = await write(page, { title: 'O49 équipe', keywords: ['o49'], team: 'payments', body: '# Titre\n\ntexte' });
  const clu = await write(page, { title: 'O49 cluster', keywords: [], cluster: 'banc' });
  await page.goto(`/c/banc/org?tab=notes&as=list&q=O49&note=${team.id}`);
  const side = page.getByTestId('side-panel');
  await expect(side.getByTestId('note-heading')).toHaveText('O49 équipe');
  await expect(side.getByTestId('note-text')).toContainText('texte');
  await expect(page.getByTestId('note-row').filter({ hasText: 'O49 cluster' })).toHaveCount(1);
  await expect(side.getByTestId('note-team-link')).toHaveAttribute('href', /tab=teams&open=team%3Apayments|tab=teams&open=team:payments/);
  await expect(side.getByTestId('note-journal-link')).toHaveAttribute('href', /\/audit/);
  await expect(side.getByTestId('note-cluster-link')).toHaveCount(0);
  await page.getByTestId('note-row').filter({ hasText: 'O49 cluster' }).getByTestId('note-link').click();
  await expect(side.getByTestId('note-heading')).toHaveText('O49 cluster');
  await expect(side.getByTestId('note-cluster-link')).toHaveAttribute('href', /\/c\/banc/);
  expect(clu.id).toBeGreaterThan(0);
  await side.getByTestId('notes-back').click();
  await expect(page).not.toHaveURL(/note=/);
  await expect(page).toHaveURL(/as=list/);
  await expect(page.getByTestId('note-heading')).toHaveCount(0);
});

test('the bar: a reader has none; an operator has the new note, and the two gestures on the note opened, closed with their reason without one', async ({ page, browser }) => {
  const { id } = await write(page, { title: 'O410 fiche', keywords: ['o410'] });
  await page.goto('/c/banc/org?tab=notes&as=list&q=O410');
  await expect(page.getByTestId('note-new')).toBeEnabled();
  await expect(page.getByTestId('note-edit')).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByTestId('note-delete')).toHaveAttribute('aria-disabled', 'true');
  await page.goto(`/c/banc/org?tab=notes&as=list&q=O410&note=${id}`);
  await expect(page.getByTestId('note-edit')).not.toHaveAttribute('aria-disabled', 'true');
  await page.getByTestId('note-delete').click();
  await expect(page.getByTestId('note-ask')).toBeVisible();
  await page.getByRole('button', { name: 'Garder' }).click();
  await expect(page.getByTestId('note-ask')).toHaveCount(0);

  const reader = await browser.newContext({ locale: 'fr-FR' });
  const rp = await reader.newPage();
  await login(rp, 'lecteur');
  await rp.goto(`/c/banc/org?tab=notes&as=list&note=${id}`);
  await expect(rp.getByTestId('note-heading')).toBeVisible();
  for (const k of ['note-new', 'note-edit', 'note-delete']) await expect(rp.getByTestId(k)).toHaveCount(0);
  await reader.close();
});

test('the editor is in the content; its preview, save and cancel are in the column of the right; the count of bytes is a gauge', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&as=list');
  await page.getByTestId('note-new').click();
  const side = page.getByTestId('side-panel');
  await expect(page.getByTestId('note-editor')).toBeVisible();
  for (const id of ['note-preview', 'note-save', 'note-cancel']) {
    await expect(side.getByTestId(id)).toBeAttached();
    await expect(page.getByTestId('note-editor').getByTestId(id)).toHaveCount(0);
  }
  await expect(side.getByTestId('note-save')).toBeDisabled();
  await page.getByTestId('note-title').fill('O411 fiche');
  await page.getByTestId('note-body').fill('# Titre\n\n' + 'a'.repeat(8180));
  await expect(side.getByTestId('note-save')).toBeEnabled();
  await expect(side.getByTestId('note-preview')).toContainText('Titre');
  // O4.12: the gauge holds the bytes of the text over what the server takes, and no `<i>`.
  const gauge = page.getByTestId('note-count-gauge');
  await expect(gauge).toHaveAttribute('role', 'meter');
  await expect(gauge).toHaveAttribute('aria-valuenow', '8189');
  await expect(gauge).toHaveAttribute('aria-valuemax', '16384');
  await expect(page.getByTestId('note-count').locator('i')).toHaveCount(0);
  await page.getByTestId('note-body').fill('b'.repeat(16385));
  await expect(page.getByTestId('note-count')).toHaveAttribute('data-state', 'over');
  await expect(gauge).toHaveAttribute('aria-valuenow', '16384');
  await expect(side.getByTestId('note-save')).toBeDisabled();
  await side.getByTestId('note-cancel').click();
  await expect(page.getByTestId('note-editor')).toHaveCount(0);
});

test('the line Filtrer: the subject and the keyword narrow the notes read, and each is kept in the address', async ({ page }) => {
  await write(page, { title: 'O413 un', keywords: ['o413-a'] });
  await write(page, { title: 'O413 deux', keywords: ['o413-b'] });
  await page.goto('/c/banc/org?tab=notes&as=list&q=O413');
  const rows = page.getByTestId('note-row');
  await expect(rows).toHaveCount(2);
  await openFilters(page);
  await page.getByTestId('notes-kw-o413-a').click();
  await expect(page).toHaveURL(/kw=o413-a/);
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText('O413 un');
  await expect(page.getByTestId('notes-count')).toContainText('1');
  await page.getByTestId('notes-about-team-payments').click();
  await expect(page).toHaveURL(/about=team%3Apayments|about=team:payments/);
  await expect(page.getByTestId('notes-nomatch')).toBeVisible();
  await page.getByTestId('notes-about-all').click();
  await page.getByTestId('notes-kw-all').click();
  await expect(page).not.toHaveURL(/kw=/);
  await expect(rows).toHaveCount(2);
});

test('the band: six figures, each opens its view or sets its filter', async ({ page }) => {
  await write(page, { title: 'O415 fiche', keywords: ['o415'] });
  await page.goto('/c/banc/org?tab=notes');
  const band = page.getByTestId('notes-band');
  await expect(band.locator('a')).toHaveCount(6);
  for (const [id, href] of [
    ['notes', /as=list/],
    ['keywords', /^((?!as=).)*$/],
    ['general', /as=list&about=general|about=general&as=list/],
    ['team', /as=subjects/],
    ['cluster', /as=subjects/],
    ['modified', /as=list/],
  ] as const) {
    await expect(page.getByTestId(`notes-ind-${id}`).locator("a.go")).toHaveAttribute('href', href);
  }
  await page.getByTestId('notes-ind-general').click();
  await expect(page).toHaveURL(/about=general/);
  await pressed(page, 'list');
});

test('the state and what to do: notes with no keyword are said, the help is in a bubble, a reader is told he only reads', async ({ page, browser }) => {
  await write(page, { title: 'O416 sans mot clé', keywords: [] });
  await page.goto('/c/banc/org?tab=notes');
  await expect(page.getByTestId('notes-advice-no-keyword')).toBeVisible();
  await expect(page.getByTestId('notes-advice-silent')).toHaveCount(0); // no cluster failed on the bench: the advice is not there
  await expect(page.getByTestId('notes-advice-no-keyword-link')).toHaveAttribute('href', /tab=notes/);
  await expect(page.getByTestId('notes-advice-readonly')).toHaveCount(0);
  const reader = await browser.newContext({ locale: 'fr-FR' });
  const rp = await reader.newPage();
  await login(rp, 'lecteur');
  await rp.goto('/c/banc/org?tab=notes');
  await expect(rp.getByTestId('notes-advice-readonly')).toBeVisible();
  await reader.close();
});

test('the advice that the notes stay readable is shown when a cluster could not start, and says so', async ({ page }) => {
  const real = (await (await page.request.get('/api/v1/clusters')).json()) as { items: Record<string, unknown>[] };
  await page.route(/\/api\/v1\/clusters(\?|$)/, (route) => route.fulfill({ json: { ...real, items: real.items.map((c, i) => (i === 0 ? { ...c, failed: true } : c)) } }));
  await page.goto('/c/banc/org?tab=notes');
  const advice = page.getByTestId('notes-advice-silent');
  await expect(advice).toBeVisible();
  await expect(advice).toContainText('Les fiches sont gardées par Koncierge : elles restent lisibles.');
});

// v34 O4.21: the screen against the criteria of the lot: 35 commands at most beside the frame in 1440 x 900, a reader, the note of a
// cluster the person does not see, the 16 KiB, English.
test.describe('critères O4 : Fiches', () => {
  const commands = (page: import('@playwright/test').Page) =>
    page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="notes-keywords"], [data-testid="notes-subjects"], [data-testid="menu-band"], [data-testid="side-panel"]')).length);

  test('1440 x 900: the three views keep to 35 commands at most', async ({ page }) => {
    await write(page, { title: 'O421 fiche', keywords: ['o421-a', 'o421-b'], body: 'x' });
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/banc/org?tab=notes');
    for (const v of ['keywords', 'subjects', 'list']) {
      await view(page, `notes-view-${v}`);
      await pressed(page, v);
      const n = await commands(page);
      expect(n, `commands on ${v}`).toBeLessThanOrEqual(35);
      expect(n).toBeGreaterThan(0);
    }
  });

  test('a reader sees the three views and a note, and nothing to change', async ({ browser, page }) => {
    const { id } = await write(page, { title: 'O421 pour le lecteur', keywords: ['o421-r'], body: 'Texte.' });
    const ctx = await browser.newContext({ locale: 'fr-FR' });
    const reader = await ctx.newPage();
    try {
      await login(reader, 'lecteur');
      await reader.goto(`/c/banc/org?tab=notes&note=${id}`);
      for (const v of ['keywords', 'subjects', 'list']) await expect(reader.getByTestId(`notes-view-${v}`)).toBeVisible();
      await expect(reader.getByTestId('note-heading')).toHaveText('O421 pour le lecteur');
      await expect(reader.getByTestId('action-bar').locator('button:visible')).toHaveCount(0);
    } finally {
      await ctx.close();
    }
  });

  test('the note of a cluster the person does not see is gone for her, in the three views and by its address', async ({ browser, page }) => {
    const hidden = await write(page, { title: 'O421 secrète de wide', keywords: ['o421-w'], cluster: 'wide' });
    const ctx = await browser.newContext({ locale: 'fr-FR' });
    const ap = await ctx.newPage();
    try {
      await login(ap, 'alice');
      for (const v of ['keywords', 'subjects', 'list']) {
        await ap.goto(`/c/banc/org?tab=notes&as=${v}&q=O421`);
        await expect(ap.getByTestId('screen')).not.toContainText('secrète de wide');
      }
      await ap.goto(`/c/banc/org?tab=notes&note=${hidden.id}`);
      await expect(ap.getByTestId('note-gone')).toBeVisible();
    } finally {
      await ctx.close();
    }
  });

  test('the 16 KiB are the limit of the text: over it the editor refuses, and says by how much', async ({ page }) => {
    await page.goto('/c/banc/org?tab=notes');
    await page.getByTestId('note-new').click();
    await page.getByTestId('note-title').fill('O421 trop longue');
    await page.getByTestId('note-body').fill('é'.repeat(8192));
    await expect(page.getByTestId('note-save')).toBeEnabled();
    await page.getByTestId('note-body').fill('é'.repeat(8193));
    await expect(page.getByTestId('note-count')).toHaveAttribute('data-state', 'over');
    await expect(page.getByTestId('note-over')).toContainText('2 octets');
    await expect(page.getByTestId('note-save')).toBeDisabled();
  });

  test('in English the views and the state are in English', async ({ page }) => {
    await page.goto('/c/banc/org?tab=notes');
    await putLang(page, 'en');
    try {
      await page.goto('/c/banc/org?tab=notes&q=no-note-has-this-text-zz');
      await expect(page.getByTestId('notes-view-subjects')).toHaveAttribute('aria-label', /Subjects/i);
      await expect(page.getByTestId('notes-view-list')).toHaveAttribute('aria-label', /List/i);
      await expect(page.getByTestId('notes-nomatch')).not.toContainText(/aucune/i);
    } finally {
      await putLang(page, 'fr');
    }
  });
});

test('with the assistant unfolded, a note clicked in the list opens its sheet in the column and folds the assistant', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  const note = await write(page, { title: 'V37 fiche', keywords: ['v37'], cluster: 'banc', body: 'texte v37' });
  await page.goto('/c/banc/org?tab=notes&as=list&q=V37');
  const side = page.getByTestId('side-panel');
  await page.getByTestId('assistant-toggle').click();
  const title = page.getByTestId('side-assistant-title');
  await expect(title).toHaveAttribute('aria-expanded', 'true');
  await page.getByTestId('note-row').filter({ hasText: 'V37 fiche' }).getByTestId('note-link').click();
  await expect(page).toHaveURL(new RegExp(`note=${note.id}`));
  await expect(side.getByTestId('note-heading')).toHaveText('V37 fiche');
  await expect(title).toHaveAttribute('aria-expanded', 'false');
  // The sheet is drawn once, in the column: none above the list.
  await expect(page.getByTestId('note-heading')).toHaveCount(1);
  await expect(page.getByTestId('note-row').filter({ hasText: 'V37 fiche' })).toHaveCount(1);
});
