import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { prefs, showColumns, todo, view } from './frame-helpers';

// Notes: the axes and the views of the page, and the address that holds them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

type P = import('@playwright/test').Page;
const pressed = async (page: P, id: string) => expect(page.getByTestId(`notes-${id}`)).toHaveAttribute('aria-pressed', 'true');

// Names of this run only: the specs share the notes of the server.
const RUN = Date.now().toString(36);

// The views of the screen: an axis (by object, by subject, by keyword) and a view (drawing, table).
const AXES = ['axis-object', 'axis-subject', 'axis-keyword'];
const VIEWS = ['view-drawing', 'view-table'];
const show = async (page: P, axis: string, v: string) => {
  await view(page, `notes-${axis}`);
  await view(page, `notes-${v}`);
};

test('each axis sets `by` and each view sets `as` in the address, and `q` stays; `about` stays from one view to the other; by object and drawn is the view of office', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&q=zz');
  await pressed(page, 'axis-object');
  await pressed(page, 'view-drawing');
  await expect(page).not.toHaveURL(/by=|as=/);

  await view(page, 'notes-axis-subject');
  await expect(page).toHaveURL(/by=subject/);
  await pressed(page, 'axis-subject');

  await view(page, 'notes-view-table');
  await expect(page).toHaveURL(/as=table/);
  await pressed(page, 'view-table');

  await view(page, 'notes-axis-keyword');
  await expect(page).toHaveURL(/by=keyword/);
  await pressed(page, 'axis-keyword');

  await view(page, 'notes-axis-object');
  await view(page, 'notes-view-drawing');
  await expect(page).not.toHaveURL(/by=|as=/);
  await expect(page).toHaveURL(/q=zz/);

  await page.goto('/c/banc/org?tab=notes&by=subject&about=general&q=zz');
  await view(page, 'notes-view-table');
  await expect(page).toHaveURL(/about=general/);
  await expect(page).toHaveURL(/q=zz/);
});

test('the empty state is shown under the three axes and their two views', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&q=no-note-has-this-text-zz');
  for (const a of AXES)
    for (const v of VIEWS) {
      await show(page, a, v);
      await expect(page.getByTestId('notes-nomatch'), `${a} ${v}`).toBeVisible();
    }
});

const headers = async (page: import('@playwright/test').Page) => ({ 'X-Requested-With': 'koncierge', 'X-CSRF-Token': ((await (await page.request.get('/api/v1/session')).json()).csrf as string | undefined) ?? '' });

/** A note written behind the interface, to set a test up. */
async function write(page: import('@playwright/test').Page, body: Record<string, unknown>) {
  const r = await page.request.post('/api/v1/notes', { data: { keywords: [], body: '', ...body }, headers: await headers(page) });
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()) as { id: number };
}

const shelf = (page: P, name: string) => page.getByTestId('notes-shelf').filter({ hasText: name });
const sheets = (page: P) => page.getByTestId('notes-sheet');
// A first click chooses a shelf, a second one narrows to it.
const narrowTo = async (page: P, name: string) => {
  await shelf(page, name).click();
  // Chosen, the shelf says what a second click does in place of its name: it is found by its state.
  await page.locator('[data-testid="notes-shelf"][aria-pressed="true"]').click();
};
const titles = async (page: P) => (await sheets(page).evaluateAll((els) => els.map((e) => e.getAttribute('aria-label')))).sort();

test('keywords: a shelf per keyword, a note on each of its shelves, a long title cut on its sheet and whole in the column, HTML shown as text', async ({ page }) => {
  const [a, b, q] = [`o46-a-${RUN}`, `o46-b-${RUN}`, `O46-${RUN}`];
  const title = `${q} ${'très long titre de fiche '.repeat(8)}`.slice(0, 200);
  expect(title.length).toBe(200);
  const long = await write(page, { title, keywords: [a, b], body: 'x' });
  await write(page, { title: `${q} <b>gras</b> <script>alert(1)</script>`, keywords: [a, '<i>o46</i>'] });
  await page.goto(`/c/banc/org?tab=notes&by=keyword&q=${q}`);
  await pressed(page, 'axis-keyword');
  await expect(shelf(page, a).locator('title')).toHaveText(`${a}, 2 fiches`);
  await expect(shelf(page, b).locator('title')).toHaveText(`${b}, 1 fiche`);
  // HTML of a title and of a keyword: text, never built.
  const all = page.locator('section[data-testid="notes"]');
  await expect(all).toContainText(`${q} <b>gras</b> <script>alert(1)</script>`);
  await expect(all).toContainText('<i>o46</i>');
  await expect(all.locator('svg b, svg i, svg script')).toHaveCount(0);
  // A shelf narrows to its notes: the long one is under both of its keywords.
  await narrowTo(page, a);
  await expect(page).toHaveURL(new RegExp(`kw=${a}`));
  await expect(sheets(page)).toHaveCount(2);
  await page.getByTestId('notes-shelf-off').click();
  await narrowTo(page, b);
  await expect(sheets(page)).toHaveCount(1);
  const sheet = sheets(page).first();
  await expect(sheet.locator('title')).toHaveText(title);
  await expect(sheet.locator('text').first()).toContainText('…');
  await sheet.click();
  await expect(page).toHaveURL(new RegExp(`note=${long.id}`));
  // Too long for one line of its column: written whole there, on as many lines as it takes, and inside the column.
  const heading = page.getByTestId('note-heading');
  await expect(heading).toHaveText(title);
  expect(await heading.evaluate((e) => [e.parentElement!, e.closest<HTMLElement>('[data-testid="side-panel"]')!].every((b) => b.scrollWidth <= b.clientWidth))).toBe(true);
});

test('keywords: no note matching shows the state said, and no shelf', async ({ page }) => {
  await page.goto('/c/banc/org?tab=notes&by=keyword&q=no-note-has-this-text-zz');
  await expect(page.getByTestId('notes-nomatch')).toBeVisible();
  await expect(page.getByTestId('notes-shelf')).toHaveCount(0);
  await expect(sheets(page)).toHaveCount(0);
});

test('subjects: the general notes, those of a team and those of a cluster each stand on their shelf, under its name', async ({ page }) => {
  const [general, team, clu] = [`O47-${RUN} générale`, `O47-${RUN} équipe`, `O47-${RUN} cluster`];
  await write(page, { title: general, keywords: ['o47'] });
  await write(page, { title: team, keywords: ['o47'], team: 'payments' });
  await write(page, { title: clu, keywords: ['o47'], cluster: 'banc' });
  await page.goto(`/c/banc/org?tab=notes&by=subject&q=O47-${RUN}`);
  await pressed(page, 'axis-subject');
  await expect(page.getByTestId('notes-shelf')).toHaveCount(3);
  for (const [name, note] of [['Générales', general], ['payments', team], ['banc', clu]]) {
    await narrowTo(page, name);
    await expect.poll(() => titles(page)).toEqual([note]);
    await page.getByTestId('notes-shelf-off').click();
    await expect(sheets(page)).toHaveCount(3);
  }
  // A click opens the note, and the axis stays.
  await page.getByTestId('notes-sheet').and(page.getByRole('button', { name: team })).click();
  await expect(page.getByTestId('note-heading')).toHaveText(team);
  await pressed(page, 'axis-subject');
  // A shelf chosen gives up the note of another one and shows its own; Escape gives the choice back, never the axis.
  await shelf(page, 'banc').click();
  await expect(page.getByTestId('note-heading')).toHaveText(clu);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&](lu|note)=/);
  await page.getByTestId('notes-sheet').and(page.getByRole('button', { name: team })).click();
  await expect(page).toHaveURL(/[?&]note=/);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]note=/);
  await pressed(page, 'axis-subject');
});

test('table: keywords and date of each note; the count of the notes is the same under every view', async ({ page }) => {
  const title = `O48-${RUN} fiche`;
  await write(page, { title, keywords: ['o48-un', 'o48-deux'] });
  await page.goto(`/c/banc/org?tab=notes&q=O48-${RUN}`);
  const counts: string[] = [];
  for (const a of AXES)
    for (const v of VIEWS) {
      await show(page, a, v);
      await expect(page.getByTestId('notes-ind-notes')).toBeVisible();
      counts.push((await page.getByTestId('notes-ind-notes').innerText()).trim());
    }
  expect(new Set(counts).size).toBe(1);
  expect(counts[0]).toMatch(/\d+\s+fiche/);
  await show(page, 'axis-subject', 'view-table');
  await showColumns(page, 'notes-table', 'keywords', 'updated');
  const row = page.getByTestId('note-row').filter({ hasText: title });
  await expect(row).toContainText('o48-un, o48-deux');
  await expect(row).toContainText(/\d{2}\/\d{2}/);
});

test('a note opens in the column of the right and the list stays visible; its shortcuts', async ({ page }) => {
  const [ofTeam, ofCluster] = [`O49-${RUN} équipe`, `O49-${RUN} cluster`];
  const team = await write(page, { title: ofTeam, keywords: ['o49'], team: 'payments', body: '# Titre\n\ntexte' });
  const clu = await write(page, { title: ofCluster, keywords: [], cluster: 'banc' });
  await page.goto(`/c/banc/org?tab=notes&by=subject&as=table&q=O49-${RUN}&note=${team.id}`);
  const side = page.getByTestId('side-panel');
  await expect(side.getByTestId('note-heading')).toHaveText(ofTeam);
  await expect(side.getByTestId('note-text')).toContainText('texte');
  await expect(page.getByTestId('note-row').filter({ hasText: ofCluster })).toHaveCount(1);
  await expect(side.getByTestId('note-team-link')).toHaveAttribute('href', /tab=teams&lu=team(%3A|:)payments/);
  await expect(side.getByTestId('note-journal-link')).toHaveAttribute('href', /\/audit/);
  await expect(side.getByTestId('note-cluster-link')).toHaveCount(0);
  await page.getByTestId('note-row').filter({ hasText: ofCluster }).getByTestId('note-link').click();
  await expect(side.getByTestId('note-heading')).toHaveText(ofCluster);
  await expect(side.getByTestId('note-cluster-link')).toHaveAttribute('href', /\/c\/banc/);
  await expect(page).toHaveURL(new RegExp(`note=${clu.id}`));
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('note-row').filter({ hasText: ofTeam })).toHaveCount(1);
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

test('the subject and the keyword narrow the notes read, and each is kept in the address', async ({ page }) => {
  const [q, kw, un] = [`O413-${RUN}`, `o413-a-${RUN}`, `O413-${RUN} un`];
  await write(page, { title: un, keywords: [kw] });
  await write(page, { title: `${q} deux`, keywords: [`o413-b-${RUN}`] });
  await page.goto('/c/banc/org?tab=notes&by=keyword&q=' + q);
  await expect(sheets(page)).toHaveCount(2);
  await narrowTo(page, kw);
  await expect(page).toHaveURL(new RegExp(`kw=${kw}`));
  await expect.poll(() => titles(page)).toEqual([un]);
  await view(page, 'notes-view-table');
  const rows = page.getByTestId('note-row');
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText(un);
  await page.getByTestId('notes-shelf-off').click();
  await expect(page).not.toHaveURL(/kw=/);
  await expect(rows).toHaveCount(2);

  await page.goto('/c/banc/org?tab=notes&by=subject&q=' + q);
  await narrowTo(page, 'Générales');
  await expect(page).toHaveURL(/about=general/);
  await expect(sheets(page)).toHaveCount(2);
  // A subject that holds none of them.
  await page.goto(`/c/banc/org?tab=notes&by=subject&as=table&q=${q}&about=team:payments`);
  await expect(page.getByTestId('notes-nomatch')).toBeVisible();
  await page.getByTestId('notes-shelf-off').click();
  await expect(page).not.toHaveURL(/about=/);
  await expect(rows).toHaveCount(2);
});

test('the band: a verdict and five figures at most, each opens its view or sets its filter', async ({ page }) => {
  await write(page, { title: 'O415 fiche', keywords: ['o415'] });
  await page.goto('/c/banc/org?tab=notes');
  const band = page.getByTestId('notes-band');
  await expect(band.getByTestId('notes-ind-notes')).toBeVisible();
  const n = await band.locator('a[data-testid^="notes-ind-"]').count();
  expect(n).toBeGreaterThanOrEqual(3);
  expect(n).toBeLessThanOrEqual(5);
  for (const [id, href] of [
    ['notes', /by=subject&as=table/],
    ['general', /by=subject&as=table&about=general/],
    ['modified', /by=subject&as=table/],
  ] as const) {
    await expect(page.getByTestId(`notes-ind-${id}`)).toHaveAttribute('href', href);
  }
  await page.getByTestId('notes-ind-general').click();
  await expect(page).toHaveURL(/about=general/);
  await pressed(page, 'axis-subject');
  await pressed(page, 'view-table');
});

test('the state and what to do: notes with no keyword stand on their shelf, a reader is told he only reads', async ({ page, browser }) => {
  const title = `O416-${RUN} sans mot clé`;
  await write(page, { title, keywords: [] });
  await page.goto(`/c/banc/org?tab=notes&by=keyword&q=O416-${RUN}`);
  await narrowTo(page, 'sans mot clé');
  await expect(page).toHaveURL(/kw=-/);
  await expect.poll(() => titles(page)).toEqual([title]);
  await expect(page.getByTestId('notes-advice-silent')).toHaveCount(0); // no cluster failed on the bench: the advice is not there
  await expect(page.getByTestId('notes-advice-readonly')).toHaveCount(0);
  const reader = await browser.newContext({ locale: 'fr-FR' });
  const rp = await reader.newPage();
  await login(rp, 'lecteur');
  await rp.goto('/c/banc/org?tab=notes');
  await todo(rp);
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
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, svg, [data-testid="menu-band"], [data-testid="side-panel"]')).length);

  test('1440 x 900: the three axes and their two views keep to 35 commands at most', async ({ page }) => {
    await write(page, { title: 'O421 fiche', keywords: ['o421-a', 'o421-b'], body: 'x' });
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/banc/org?tab=notes');
    for (const a of AXES)
      for (const v of VIEWS) {
        await show(page, a, v);
        await pressed(page, v);
        const n = await commands(page);
        expect(n, `commands on ${a} ${v}`).toBeLessThanOrEqual(35);
        expect(n).toBeGreaterThan(0);
      }
  });

  test('a reader sees the axes, the views and a note, and nothing to change', async ({ browser, page }) => {
    const { id } = await write(page, { title: 'O421 pour le lecteur', keywords: ['o421-r'], body: 'Texte.' });
    const ctx = await browser.newContext({ locale: 'fr-FR' });
    const reader = await ctx.newPage();
    try {
      await login(reader, 'lecteur');
      await reader.goto(`/c/banc/org?tab=notes&note=${id}`);
      for (const v of [...AXES, ...VIEWS]) await expect(reader.getByTestId(`notes-${v}`)).toBeVisible();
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
    await prefs(page).lang('en', { saved: true });
    try {
      await page.goto('/c/banc/org?tab=notes&q=no-note-has-this-text-zz');
      await expect(page.getByTestId('notes-axis-subject')).toContainText('By subject');
      await expect(page.getByTestId('notes-view-table')).toHaveAccessibleName(/Table/);
      await expect(page.getByTestId('notes-nomatch')).not.toContainText(/aucune/i);
    } finally {
      await prefs(page).lang('fr', { saved: true });
    }
  });
});

test('with the assistant unfolded, a note clicked in the list opens its sheet in the column and folds the assistant', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  const noteTitle = `V37-${RUN} fiche`;
  const note = await write(page, { title: noteTitle, keywords: ['v37'], cluster: 'banc', body: 'texte v37' });
  await page.goto('/c/banc/org?tab=notes&as=list&q=V37-' + RUN);
  const side = page.getByTestId('side-panel');
  await page.getByTestId('assistant-toggle').click();
  const title = page.getByTestId('side-assistant-title');
  await expect(title).toHaveAttribute('aria-expanded', 'true');
  await page.getByTestId('note-row').filter({ hasText: noteTitle }).getByTestId('note-link').click();
  await expect(page).toHaveURL(new RegExp(`note=${note.id}`));
  await expect(side.getByTestId('note-heading')).toHaveText(noteTitle);
  await expect(title).toHaveAttribute('aria-expanded', 'false');
  // The sheet is drawn once, in the column: none above the list.
  await expect(page.getByTestId('note-heading')).toHaveCount(1);
  await expect(page.getByTestId('note-row').filter({ hasText: noteTitle })).toHaveCount(1);
});
