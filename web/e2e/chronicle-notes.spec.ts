import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { timeline } from './frame-helpers';
import { topicTab } from './donnees-helpers';

// What a person writes on the chronology (v33, lot D4a). The cluster `chronique` (see serve.sh): `admin` operates it, `lecteur` reads it.
// What is posted is read back from the server, never from the page.

const TOPIC = '/c/chronique/t/payments.orders?tab=curves&win=1h';
/** The window is a day each side of the page's own clock: the server bounds it (7 days) and only the posted note is looked for. */
const notesUrl = () => `/api/v1/clusters/chronique/annotations?from=${Date.now() - 86_400_000}&to=${Date.now() + 86_400_000}`;

async function notes(page: Page): Promise<{ id: number; text: string; scope: string; name: string; nature: string }[]> {
  return (await (await page.request.get(notesUrl())).json()).items;
}

test('an operator annotates the topic: the form is open in place, what is posted is read back from the server', async ({ page }) => {
  await login(page);
  await page.goto(TOPIC);
  const text = `pose du test ${Date.now()}`;
  await page.getByTestId('object-annotate').click();
  await expect(page.getByTestId('note-panel')).toBeVisible();
  await page.getByTestId('note-text').fill(text);
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-says')).toBeVisible();
  await expect(page.getByTestId('note-panel')).toHaveCount(0);
  const made = (await notes(page)).find((n) => n.text === text);
  expect(made).toMatchObject({ scope: 'topic', name: 'payments.orders', nature: 'note' });
  await drop(page, `/api/v1/clusters/chronique/annotations/${made!.id}`);
});

test('an empty text is refused where it is written, and nothing is posted', async ({ page }) => {
  await login(page);
  await page.goto(TOPIC);
  const before = (await notes(page)).length;
  const posts: string[] = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/annotations')) posts.push(r.url()); });
  await page.getByTestId('object-annotate').click();
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-err-text')).toBeVisible();
  await expect(page.getByTestId('note-panel')).toBeVisible();
  expect(posts).toHaveLength(0);
  expect((await notes(page)).length).toBe(before);
});

test('a reader has a grey button that says why: annotating needs the operator role', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto(TOPIC);
  await expect(page.getByTestId('topic-reassign-action').or(page.getByTestId('foot-compare-button')).first()).toBeVisible();
  await expect(page.getByTestId('object-annotate')).toHaveCount(0);
  await expect(page.getByTestId('object-annotate-locked')).toBeDisabled();
  await expect(page.getByTestId('object-annotate-why')).toContainText('rôle d’opérateur');
});

for (const width of [1280, 1500]) {
  test(`the panel opens under the header, in full width, with no horizontal scrollbar at ${width}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await login(page);
    await page.goto(TOPIC);
    await page.getByTestId('object-annotate').click();
    const panel = page.getByTestId('note-panel');
    await expect(panel).toBeVisible();
    await expect(page.locator('.head [data-testid="note-panel"]')).toHaveCount(0);
    // The button stands at the foot of the column; the form opens under the title of the page.
    const title = (await page.getByRole('heading', { level: 1 }).boundingBox())!;
    const box = (await panel.boundingBox())!;
    expect(box.y).toBeGreaterThanOrEqual(title.y + title.height);
    expect(box.width).toBeGreaterThan(width * 0.6);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    await page.screenshot({ path: test.info().outputPath(`note-panel-${width}.png`) });
  });
}

// The form is written in the page wherever its button stands: it was in the column of the right on two screens, and nowhere on the journal.
for (const [name, path] of [['the journal', '/c/chronique/journal'], ['the checks', '/c/chronique/checks'], ['the approvals', '/c/approvals/approvals'], ['a broker', '/c/chronique/b/1']] as const) {
  test(`on ${name} the form opens in the page, and the drawing under it keeps a height one can read`, async ({ page }) => {
    await login(page);
    await page.goto(path);
    await page.getByTestId('object-annotate').click();
    const panel = page.getByTestId('note-panel');
    await expect(panel).toBeVisible();
    expect((await panel.boundingBox())!.width).toBeGreaterThan(700);
    if (name === 'a broker') expect((await page.getByTestId('broker-description-card').boundingBox())!.height).toBeGreaterThan(300);
    await page.getByTestId('note-cancel').click();
    await expect(panel).toHaveCount(0);
  });
}

test('a date and a duration are posted as written; an end before the start is refused at its field', async ({ page }) => {
  await login(page);
  await page.goto(TOPIC);
  await page.getByTestId('object-annotate').click();
  const text = `date du test ${Date.now()}`;
  await page.getByTestId('note-text').fill(text);
  await page.getByTestId('note-when-date').click();
  await page.getByTestId('note-date').fill('2026-11-30T13:48:00');
  await page.getByTestId('note-span-30').click();
  await expect(page.getByTestId('note-preview')).toContainText('payments.orders');
  await page.getByTestId('note-span-until').click();
  await page.getByTestId('note-until').fill('2026-11-30T13:00:00');
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-err-until')).toBeVisible();
  await expect(page.getByTestId('note-panel')).toBeVisible();
  await page.getByTestId('note-span-30').click();
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-panel')).toHaveCount(0);
  const got = await (await page.request.get('/api/v1/clusters/chronique/annotations?from=0&to=' + (Date.now() + 86_400_000 * 365 * 5))).json();
  const made = got.items.find((n: { text: string }) => n.text === text);
  expect(made ? made.to - made.from : -1).toBe(30 * 60_000);
  if (made) await drop(page, `/api/v1/clusters/chronique/annotations/${made.id}`);
});

// The card of an annotation, read in the bubble of its mark (step 25). Each test posts its own note through the API and removes it.
const LONG = 'Bascule réseau du datacenter B, prévue, avec coupure possible des liens inter-sites pendant la fenêtre de maintenance annoncée aux équipes. '.repeat(3);
const MARKED = '/c/chronique/t/payments.orders?tab=curves&win=1h&marks=self';

async function hdr(page: Page) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
}

/** A cleaning delete is a real one: the CSRF header is sent and the answer is checked, or the note stays and the next test reads it. */
async function drop(page: Page, url: string) {
  const r = await page.request.delete(url, { headers: await hdr(page) });
  expect(r.ok(), `delete ${url}`).toBe(true);
}

async function post(page: Page, text: string, minutes = 5): Promise<{ id: number; updated: number }> {
  const at = Date.now() - minutes * 60_000;
  const r = await page.request.post('/api/v1/clusters/chronique/annotations', { data: { nature: 'note', scope: 'topic', name: 'payments.orders', from: at, to: 0, text, ref: 'TCK-42' }, headers: await hdr(page) });
  expect(r.status()).toBe(201);
  return r.json();
}

/** Opens the bubble of the first mark that is an annotation, and waits for its card. */
async function openCard(page: Page, text: string) {
  await page.goto(MARKED);
  await page.locator('[data-testid="curve-mark-foot"][data-kind="note"]').first().click();
  await expect(page.getByTestId('note-card-text').filter({ hasText: text.slice(0, 20) })).toBeVisible();
}

test('a long text is cut at two lines and opens with "read more"; the reference and the author are said', async ({ page }) => {
  await login(page);
  const made = await post(page, LONG);
  try {
    await openCard(page, LONG);
    await expect(page.getByTestId('note-card-text')).toHaveClass(/clamp/);
    await expect(page.getByTestId('note-card-ref')).toHaveText('TCK-42');
    await expect(page.getByTestId('note-card-by')).toContainText('admin');
    await page.getByTestId('note-card-more').click();
    await expect(page.getByTestId('note-card-text')).not.toHaveClass(/clamp/);
    for (const width of [1280, 1500]) {
      await page.setViewportSize({ width, height: 900 });
      await page.screenshot({ path: test.info().outputPath(`note-card-${width}.png`) });
    }
  } finally {
    await drop(page, `/api/v1/clusters/chronique/annotations/${made.id}`);
  }
});

test('an operator changes the text and the server holds it; then removes it, and it is gone from the server', async ({ page }) => {
  await login(page);
  const made = await post(page, 'avant la modification');
  try {
    await openCard(page, 'avant la modification');
    await page.getByTestId('note-edit').click();
    await page.getByTestId('note-text').fill('après la modification');
    await page.getByTestId('note-card-save').click();
    await expect(page.getByTestId('note-card-text')).toHaveText('après la modification');
    expect((await notes(page)).find((n) => n.id === made.id)?.text).toBe('après la modification');
    await page.getByTestId('note-remove').click();
    await page.getByTestId('note-remove-yes').click();
    expect((await notes(page)).some((n) => n.id === made.id)).toBe(false);
    // The marks of the curve are read again at once: the removed note leaves the curve without the minute of the page.
    await expect(page.locator('[data-testid="curve-mark-foot"][data-kind="note"]')).toHaveCount(0);
  } finally {
    // Already removed when the test passes: the answer is not checked. Left there, it would pile up with the note of the next test.
    await page.request.delete(`/api/v1/clusters/chronique/annotations/${made.id}`, { headers: await hdr(page) });
  }
});

for (const choice of ['take', 'keep'] as const) {
  test(`a change made meanwhile is refused with its text shown; "${choice}" ends it`, async ({ page }) => {
    await login(page);
    const made = await post(page, 'texte du départ');
    try {
      await openCard(page, 'texte du départ');
      await page.getByTestId('note-edit').click();
      await page.getByTestId('note-text').fill('mon texte');
      // Somebody else changes it first, with the stamp that was read.
      const row = (await notes(page)).find((n) => n.id === made.id) as unknown as { nature: string; scope: string; name: string; from: number; to: number; ref: string; updated: number };
      const other = await page.request.put(`/api/v1/clusters/chronique/annotations/${made.id}`, { data: { nature: row.nature, scope: row.scope, name: row.name, from: row.from, to: row.to, text: 'texte de Léa', ref: row.ref, updated: row.updated }, headers: await hdr(page) });
      expect(other.status()).toBe(200);
      await page.getByTestId('note-card-save').click();
      await expect(page.getByTestId('note-conflict')).toContainText('texte de Léa');
      // The refusal says who changed it and when, and the typed text stays in the form until the person chooses.
      await expect(page.getByTestId('note-conflict')).toContainText('admin');
      await expect(page.getByTestId('note-text')).toHaveValue('mon texte');
      await page.getByTestId(`note-${choice}`).click();
      const want = choice === 'take' ? 'texte de Léa' : 'mon texte';
      await expect(page.getByTestId('note-card-text')).toHaveText(want);
      expect((await notes(page)).find((n) => n.id === made.id)?.text).toBe(want);
    } finally {
      await drop(page, `/api/v1/clusters/chronique/annotations/${made.id}`);
    }
  });
}

test('a reader reads the card and has neither change nor removal', async ({ page }) => {
  await login(page);
  const made = await post(page, 'lisible par tous');
  try {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await openCard(page, 'lisible par tous');
    await expect(page.getByTestId('note-card-text')).toHaveText('lisible par tous');
    await expect(page.getByTestId('note-edit')).toHaveCount(0);
    await expect(page.getByTestId('note-remove')).toHaveCount(0);
  } finally {
    await page.context().clearCookies();
    await login(page);
    await drop(page, `/api/v1/clusters/chronique/annotations/${made.id}`);
  }
});

test('an operator annotates a group from its header; the server holds a note of scope group', async ({ page }) => {
  await login(page);
  await page.goto('/c/atelier/g/billing?view=messages');
  await page.getByTestId('object-annotate').click();
  const text = `groupe du test ${Date.now()}`;
  await page.getByTestId('note-text').fill(text);
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-panel')).toHaveCount(0);
  const got = await (await page.request.get(`/api/v1/clusters/atelier/annotations?from=${Date.now() - 86_400_000}&to=${Date.now() + 86_400_000}`)).json();
  const made = got.items.find((n: { text: string }) => n.text === text);
  expect(made).toMatchObject({ scope: 'group', name: 'billing' });
  if (made) await drop(page, `/api/v1/clusters/atelier/annotations/${made.id}`);
});

const FEET = '[data-testid="curve-mark-foot"][data-kind="note"]';

test('a note posted from the header is on the curve at once, without waiting for the next reading of the page', async ({ page }) => {
  await login(page);
  await page.goto(MARKED);
  await expect(page.getByTestId('object-annotate')).toBeVisible();
  const text = `repère immédiat ${Date.now()}`;
  await page.getByTestId('object-annotate').click();
  await page.getByTestId('note-text').fill(text);
  // The chronicle is asked again by the save itself (the page reads it once a minute): the answer carries the note just posted.
  const startedAt = Date.now();
  const again = page.waitForResponse((r) => r.url().includes('/chronicle') && r.request().method() === 'GET');
  await page.getByTestId('note-save').click();
  const answer = await (await again).json();
  expect(answer.items.some((i: { source: string; ts: number }) => i.source === 'annotation' && i.ts >= startedAt)).toBe(true);
  await expect(page.getByTestId('note-panel')).toHaveCount(0);
  const made = (await notes(page)).find((n) => n.text === text);
  expect(made).toBeTruthy();
  await drop(page, `/api/v1/clusters/chronique/annotations/${made!.id}`);
});

test('an operator annotates a broker from its header; the server holds a note of scope broker', async ({ page }) => {
  await login(page);
  await page.goto('/c/atelier/b/1');
  await page.getByTestId('object-annotate').click();
  const text = `broker du test ${Date.now()}`;
  await page.getByTestId('note-text').fill(text);
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-panel')).toHaveCount(0);
  const got = await (await page.request.get(`/api/v1/clusters/atelier/annotations?from=${Date.now() - 86_400_000}&to=${Date.now() + 86_400_000}`)).json();
  const made = got.items.find((n: { text: string }) => n.text === text);
  expect(made).toMatchObject({ scope: 'broker', name: '1' });
  if (made) await drop(page, `/api/v1/clusters/atelier/annotations/${made.id}`);
});

test('a group that no longer exists says so, and that its annotations stay readable', async ({ page }) => {
  await login(page);
  await page.goto('/c/atelier/g/groupe-disparu');
  await expect(page.getByTestId('group-gone-note')).toContainText('n’existe plus');
  await expect(page.getByTestId('group-gone-note')).toContainText('l’annotation reste lisible');
});

// The rail under the time band (step 27): it shows what the cluster says in the window, and nothing else.
test('the rail of the band carries a posted note, its card opens under it and edits it; a click on the mark again closes it', async ({ page }) => {
  await login(page);
  const text = `rail du test ${Date.now()}`;
  const made = await post(page, text);
  try {
    await page.goto('/c/chronique/t/payments.orders?tab=curves&win=1h');
    await timeline(page);
    const mark = page.getByTestId(`rail-mark-${made.id}`);
    await expect(mark).toBeVisible();
    await expect(page.getByTestId('rail-card')).toHaveCount(0);
    await mark.click();
    await expect(page.getByTestId('rail-card').getByTestId('note-card-text')).toContainText(text);
    await expect(page.getByTestId('rail-card').getByTestId('note-edit')).toBeVisible();
    for (const width of [1280, 1500]) {
      await page.setViewportSize({ width, height: 900 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      await page.screenshot({ path: `test-results/rail-${width}.png` });
    }
    await mark.click();
    await expect(page.getByTestId('rail-card')).toHaveCount(0);
  } finally {
    await drop(page, `/api/v1/clusters/chronique/annotations/${made.id}`);
  }
  await page.reload();
  await timeline(page);
  await expect(page.getByTestId(`rail-mark-${made.id}`)).toHaveCount(0);
});

test('an annotation that cannot be read is not said to be removed, and is read again on request', async ({ page }) => {
  await login(page);
  const made = await post(page, 'illisible un instant');
  try {
    let fail = true;
    await page.route(new RegExp(`/annotations/${made.id}$`), (route) => (route.request().method() === 'GET' && fail ? route.fulfill({ status: 500, json: { error: 'down' } }) : route.continue()));
    await page.goto(MARKED);
    await page.locator('[data-testid="curve-mark-foot"][data-kind="note"]').first().click();
    await expect(page.getByTestId('note-card-unread')).toBeVisible();
    await expect(page.getByTestId('note-card-gone')).toHaveCount(0);
    fail = false;
    await page.getByTestId('note-card-retry').click();
    await expect(page.getByTestId('note-card-text')).toHaveText('illisible un instant');
  } finally {
    await drop(page, `/api/v1/clusters/chronique/annotations/${made.id}`);
  }
});

test('from broker 1 to broker 2 inside the page, the form is the one of broker 2 and the note goes to broker 2', async ({ page }) => {
  await login(page);
  await page.goto('/c/chronique/b/1');
  await page.getByTestId('object-annotate').click();
  await expect(page.getByTestId('note-panel')).toContainText('Annoter le broker 1');
  // The address changes without a reload of the page, as a click on a link of the page does.
  await page.evaluate(() => {
    history.pushState({}, '', '/c/chronique/b/2');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await expect(page.getByTestId('note-panel')).toHaveCount(0);
  await page.getByTestId('object-annotate').click();
  await expect(page.getByTestId('note-panel')).toContainText('Annoter le broker 2');
  const text = `broker deux ${Date.now()}`;
  await page.getByTestId('note-text').fill(text);
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-says')).toBeVisible();
  const made = (await notes(page)).find((n) => n.text === text);
  expect(made).toMatchObject({ scope: 'broker', name: '2' });
  await drop(page, `/api/v1/clusters/chronique/annotations/${made!.id}`);
});

test('the list of clusters read again every 20 s does not overwrite the text corrected in a prepared form', async ({ page }) => {
  await page.clock.install();
  await login(page);
  await page.goto('/c/chronique/events?win=1h&annotate=1&scope=topic&name=payments.orders&text=preparee');
  await expect(page.getByTestId('note-text')).toHaveValue('preparee');
  await page.getByTestId('note-text').fill('corrigee');
  await page.clock.runFor(65_000);
  await expect(page.getByTestId('note-text')).toHaveValue('corrigee');
  // A change of address (a new window) makes a new prepared draft for the page: the corrected text is still not overwritten.
  await page.evaluate(() => {
    history.pushState({}, '', '/c/chronique/events?win=2h&annotate=1&scope=topic&name=payments.orders&text=preparee');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await expect(page).toHaveURL(/win=2h/);
  await page.clock.runFor(1_000);
  await expect(page.getByTestId('note-text')).toHaveValue('corrigee');
});

test('the card of the rail follows the mark that is clicked: the draft of one note never reaches another', async ({ page }) => {
  await login(page);
  const a = await post(page, `première du rail ${Date.now()}`, 5);
  const b = await post(page, `seconde du rail ${Date.now()}`, 30);
  try {
    await page.goto('/c/chronique/t/payments.orders?tab=curves&win=1h');
    await timeline(page);
    await page.getByTestId(`rail-mark-${a.id}`).click();
    await page.getByTestId('rail-card').getByTestId('note-edit').click();
    await page.getByTestId('note-text').fill('brouillon de la première');
    await page.getByTestId(`rail-mark-${b.id}`).click();
    await expect(page.getByTestId('rail-card').getByTestId('note-card-text')).toContainText('seconde du rail');
    await expect(page.getByTestId('note-text')).toHaveCount(0);
  } finally {
    await drop(page, `/api/v1/clusters/chronique/annotations/${a.id}`);
    await drop(page, `/api/v1/clusters/chronique/annotations/${b.id}`);
  }
});

test('a note being written in the bubble stays when another foot is clicked', async ({ page }) => {
  await login(page);
  const a = await post(page, `première de la bulle ${Date.now()}`, 5);
  const b = await post(page, `seconde de la bulle ${Date.now()}`, 30);
  try {
    await page.goto(MARKED);
    const feet = page.locator('[data-testid="curve-mark-foot"][data-kind="note"]');
    await expect(feet.nth(1)).toBeVisible();
    await feet.nth(1).click();
    await page.getByTestId('note-edit').click();
    await page.getByTestId('note-text').fill('texte en cours');
    await feet.nth(0).click({ force: true });
    await expect(page.getByTestId('note-text')).toHaveValue('texte en cours');
  } finally {
    await drop(page, `/api/v1/clusters/chronique/annotations/${a.id}`);
    await drop(page, `/api/v1/clusters/chronique/annotations/${b.id}`);
  }
});

test('a note being written in the bubble stays when the address changes its comparison', async ({ page }) => {
  await login(page);
  const a = await post(page, `première de la comparaison ${Date.now()}`, 5);
  try {
    await page.goto(MARKED);
    const foot = page.locator('[data-testid="curve-mark-foot"][data-kind="note"]').first();
    await foot.click();
    await page.getByTestId('note-edit').click();
    await page.getByTestId('note-text').fill('texte en cours');
    // The comparison of a curve is chosen in the address, as the partition is: the page must not read the marks again for it.
    await page.evaluate(() => {
      history.pushState({}, '', `${location.pathname}${location.search}&cmp=1d`);
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    await expect(page).toHaveURL(/cmp=1d/);
    await page.waitForTimeout(1_500);
    await expect(page.getByTestId('note-text')).toHaveValue('texte en cours');
  } finally {
    await drop(page, `/api/v1/clusters/chronique/annotations/${a.id}`);
  }
});

/** The card of one annotation in the column of the tab History, found by its words. */
const historyCard = (page: Page, text: string) => page.getByTestId('topic-past-notes').locator(':scope > div').filter({ hasText: text });

/** A card is built when its date is clicked: every one is opened, the words being in the card. */
async function openNotes(page: Page) {
  const shut = page.getByTestId('topic-past-notes').locator('.open-note[aria-expanded="false"]');
  await shut.first().waitFor();
  while (await shut.count()) await shut.first().click();
}

/** How many annotations the drawing of History says it marks. */
async function marked(page: Page): Promise<number> {
  return Number((await page.getByTestId('topic-past-show-notes').innerText()).match(/\d+/)![0]);
}

test('an annotation removed from a card of History leaves the drawing at once, not at the next reading', async ({ page }) => {
  await login(page);
  const text = `retirée depuis Historique ${Date.now()}`;
  const a = await post(page, text, 37);
  let gone = false;
  try {
    await page.goto('/c/chronique/t/payments.orders?tab=activity&win=1h');
    await openNotes(page);
    const card = historyCard(page, text);
    await expect(card).toBeVisible();
    const before = await marked(page);
    await card.getByTestId('note-remove').click();
    await card.getByTestId('note-remove-yes').click();
    gone = true;
    // Well under the minute of the next reading of the page.
    await expect(card).toHaveCount(0);
    await expect.poll(() => marked(page)).toBe(before - 1);
  } finally {
    if (!gone) await drop(page, `/api/v1/clusters/chronique/annotations/${a.id}`);
  }
});

test('a note being written in the bubble survives a new mark that joins its pile at the next reading', async ({ page }) => {
  await login(page);
  const a = await post(page, `seule dans sa pile ${Date.now()}`, 5);
  const header = `repère du relevé suivant ${Date.now()}`;
  let join = false;
  // A real answer, completed: a twin of the first note, two seconds earlier, so that it falls in the same pile.
  await page.route('**/chronicle?*', async (route) => {
    const r = await route.fetch();
    if (!join) return route.fulfill({ response: r });
    const j = await r.json();
    const own = j.items.find((e: { ref?: number }) => e.ref === a.id);
    await route.fulfill({ response: r, json: { ...j, items: [...j.items, { ...own, key: 'annotation:twin', ref: a.id + 100_000, ts: own.ts - 2_000 }] } });
  });
  try {
    await page.goto(MARKED);
    const foot = page.locator('[data-testid="curve-mark-foot"][data-kind="note"]').first();
    await foot.click();
    const bubble = page.getByTestId('mark-bubble');
    await bubble.getByTestId('note-edit').click();
    await bubble.getByTestId('note-text').fill('texte en cours');
    join = true;
    // The next reading is asked by a save from the header of the page; its answer carries the twin.
    await page.getByTestId('object-annotate').click();
    await page.getByTestId('note-panel').getByTestId('note-text').fill(header);
    await page.getByTestId('note-save').click();
    await expect(page.getByTestId('note-panel')).toHaveCount(0);
    await expect(page.locator('[data-testid="curve-mark-foot"][data-kind="note"][data-count="2"][aria-expanded="true"]')).toBeVisible();
    await expect(bubble).toBeVisible();
    await expect(bubble.getByTestId('note-text')).toHaveValue('texte en cours');
  } finally {
    const mine = (await notes(page)).find((n) => n.text === header);
    if (mine) await drop(page, `/api/v1/clusters/chronique/annotations/${mine.id}`);
    await drop(page, `/api/v1/clusters/chronique/annotations/${a.id}`);
  }
});

test('an annotation removed from History is gone from the rail of the curves tab reached inside the page', async ({ page }) => {
  await login(page);
  const text = `retirée avant la rampe ${Date.now()}`;
  const a = await post(page, text, 37);
  let gone = false;
  try {
    await page.goto(TOPIC);
    await timeline(page);
    await expect(page.getByTestId(`rail-mark-${a.id}`)).toBeVisible();
    // The tab opens on its curves at this address: back to the drawing, inside the page.
    await page.getByTestId('topic-past-curves-back').click();
    await openNotes(page);
    const card = historyCard(page, text);
    await card.getByTestId('note-remove').click();
    await card.getByTestId('note-remove-yes').click();
    gone = true;
    await expect(card).toHaveCount(0);
    // The band unfolded lies over the foot of the column, where the way to the curves stands: folded for the press, unfolded after it.
    await page.getByTestId('time-band').locator('[aria-expanded="true"]').first().click();
    await topicTab(page, 'curves');
    await expect(page).toHaveURL(/(?=.*tab=activity)(?=.*view=curves)/);
    await timeline(page);
    await expect(page.getByTestId(`rail-mark-${a.id}`)).toHaveCount(0);
  } finally {
    if (!gone) await drop(page, `/api/v1/clusters/chronique/annotations/${a.id}`);
  }
});
