import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { afterAChange } from './donnees-helpers';
import { problems } from './physique-helpers';

// « Just before » on the History tab of a topic and of a group (v33, lot D4a, step 33). The date is taken from the window the page itself asks for, never
// from the clock of the test; the cases of a hole, an empty window and a failure complete or refuse a real answer.

const TAB = '/c/chronique/t/payments.orders?tab=activity&win=1h';

async function theDate(page: Page): Promise<number> {
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto(TAB);
  return Number(new URL((await asked).url()).searchParams.get('to')) - 60_000;
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('an address with before= opens the three steps beside the history, and says that closeness is not cause', async ({ page }) => {
  const before = await afterAChange(page);
  const asked = page.waitForRequest((r) => /\/chronicle\?/.test(r.url()) && r.url().includes('before='));
  await page.goto(`${TAB}&before=${before}`);
  // The neighbours are asked for: without near=near the server counts none, and "next to it" would be a false zero.
  expect(new URL((await asked).url()).searchParams.get('near')).toBe('near');
  await expect(page.getByTestId('just-before')).toBeVisible();
  await expect(page.getByTestId('jb-sub')).toContainText('À proximité, pas forcément lié');
  const lanes = page.locator('[data-testid^="jb-lane-"]');
  await expect(lanes).toHaveCount(3);
  await expect(page.getByTestId('jb-lane-self')).toContainText('payments.orders');
  await expect(page.getByTestId('topic-past')).toBeVisible();
  await expect(page.getByTestId('just-before')).not.toContainText(/cause[sz]? par|à cause/);
});

test('without before= the section is not there', async ({ page }) => {
  await page.goto(TAB);
  await expect(page.getByTestId('topic-past')).toBeVisible();
  await expect(page.getByTestId('just-before')).toHaveCount(0);
});

test('a click on a dot opens what it holds, one at a time, as many rows as it counts', async ({ page }) => {
  // The date is one second after a change that the history really holds on the topic: there is always something just before it.
  await page.goto(`${TAB}&before=${await afterAChange(page)}`);
  const dot = page.getByTestId('jb-pile').or(page.getByTestId('jb-span')).first();
  await expect(dot).toBeVisible();
  const n = Number(await dot.getAttribute('data-count'));
  await dot.click();
  await expect(page.getByTestId('act-item-row')).toHaveCount(n);
});

test('going back asks the server for the longer window', async ({ page }) => {
  const before = await theDate(page);
  await page.goto(`${TAB}&before=${before}`);
  await expect(page.getByTestId('just-before')).toBeVisible();
  const asked = page.waitForRequest((r) => r.url().includes('/chronicle?') && r.url().includes('back=2h'));
  await page.getByTestId('jb-back-2h').click();
  expect(new URL((await asked).url()).searchParams.get('before')).toBe(String(before));
  await expect(page.getByTestId('jb-sub')).toContainText('2 h avant');
});

test('nothing seen says so, says the last change and what Koncierge cannot see', async ({ page }) => {
  const before = await theDate(page);
  await page.route('**/chronicle?*before=*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    await route.fulfill({ response: r, json: { ...body, before: { ...body.before, self: [], near: [], late: [], elsewhere: {}, older: { source: 'event', type: 'topic_config_changed', ts: before - 7_200_000, object: body.object } } } });
  });
  await page.goto(`${TAB}&before=${before}`);
  await expect(page.getByTestId('jb-empty')).toContainText('Rien de constaté dans les 30 min avant');
  await expect(page.getByTestId('jb-last')).toContainText('Dernier changement sur ce topic');
  await expect(page.getByTestId('jb-blind')).toContainText('Koncierge ne voit pas');
  await expect(page.getByTestId('jb-lane-self')).toHaveCount(0);
});

test('a hole in the window is said, and a change read late is drawn as an interval, not as a point', async ({ page }) => {
  const before = await theDate(page);
  await page.route('**/chronicle?*before=*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const b = body.before;
    const late = { source: 'event', type: 'topic_config_changed', ts_lo: b.at - 600_000, ts: b.at + 120_000, object: body.object, relation: 'self', ref: 987654 };
    const gap = { source: 'gap', ts_lo: b.at - 900_000, ts: b.at - 600_000, object: body.object };
    await route.fulfill({ response: r, json: { ...body, before: { ...b, self: [], late: [late], gaps: [gap] } } });
  });
  await page.goto(`${TAB}&before=${before}`);
  await expect(page.getByTestId('jb-partial')).toContainText('Fenêtre lue en partie');
  await expect(page.getByTestId('jb-interval')).toContainText('Changé entre');
  await expect(page.getByTestId('jb-interval')).toContainText('après');
  await expect(page.getByTestId('jb-lane-self').getByTestId('jb-span')).toHaveCount(1);
  await expect(page.getByTestId('jb-lane-self').getByTestId('jb-pile')).toHaveCount(0);
});

test('a history that does not answer is said, the rest of the tab stays, and a retry reads again', async ({ page }) => {
  const before = await theDate(page);
  let fail = true;
  await page.route('**/chronicle?*before=*', async (route) => {
    if (fail) return route.fulfill({ status: 502, json: { error: 'down' } });
    await route.continue();
  });
  await page.goto(`${TAB}&before=${before}`);
  await expect(page.getByTestId('jb-error')).toContainText('Non lu');
  await expect(page.getByTestId('topic-past')).toBeVisible();
  fail = false;
  await page.getByTestId('jb-retry').click();
  await expect(page.getByTestId('jb-error')).toHaveCount(0);
  await expect(page.getByTestId('jb-sub')).toBeVisible();
});

test('the tab of a group opens the same section', async ({ page }) => {
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto('/c/kafka4/g/prod-paiements-ordres-enrichment-app?view=activity');
  const to = Number(new URL((await asked).url()).searchParams.get('to'));
  await page.goto(`/c/kafka4/g/prod-paiements-ordres-enrichment-app?view=activity&before=${to - 60_000}`);
  await expect(page.getByTestId('just-before')).toBeVisible();
  // The seeded history may hold nothing around this group at that date: either answer is the section, none is a failure.
  await expect(page.getByTestId('jb-sub')).toBeVisible();
  await expect(page.getByTestId('jb-lane-self').or(page.getByTestId('jb-empty'))).toBeVisible();
  await expect(page.getByTestId('jb-error')).toHaveCount(0);
});

test('the detail of an alert holds the section on a full-width line, dated from the opening of the episode', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/c/banc/alerts');
  const first = page.getByTestId('alert').first();
  await expect(first).toBeVisible({ timeout: 45_000 });
  const ids = await first.getAttribute('data-ids');
  const card = page.locator(`[data-testid="alert"][data-ids="${ids}"]`);
  const asked = page.waitForRequest((r) => r.url().includes('/chronicle?') && r.url().includes('before='));
  await card.click();
  const column = page.getByTestId('side-detail');
  await column.getByTestId('alert-more-why').locator('summary').click();
  const section = column.getByTestId('just-before');
  await expect(section).toBeVisible();
  await expect(column.getByTestId('jb-sub')).toContainText('À proximité, pas forcément lié');
  expect(Number(new URL((await asked).url()).searchParams.get('before'))).toBeGreaterThan(0);
  const [wide, detail] = await Promise.all([section.boundingBox(), column.getByTestId('alert-detail').boundingBox()]);
  expect(wide!.width).toBeGreaterThan(detail!.width - 40);
  await expect(section).not.toContainText(/à cause|cause[sz]? par/);
});

test('the problems panel reads just before only when a problem asks for it, and opens three counts with the way to the drawing', async ({ page }) => {
  test.setTimeout(120_000);
  let reads = 0;
  page.on('request', (r) => {
    if (r.url().includes('/chronicle?') && r.url().includes('before=')) reads++;
  });
  await page.goto('/c/retard');
  await problems(page);
  const issue = page.getByTestId('issue-growing_lag');
  await expect(issue).toBeAttached({ timeout: 90_000 });
  if (!(await issue.isVisible())) await page.getByTestId('issues-lesser').click();
  // The gestures of a problem are under the one chosen, and choosing it reads nothing yet.
  await issue.click();
  const line = page.getByTestId('issues-panel');
  await expect(line.getByTestId('issue-before')).toBeVisible();
  expect(reads).toBe(0);
  await line.getByTestId('issue-before').click();
  const counts = line.getByTestId('jb-counts');
  await expect(counts).toBeVisible();
  await expect(counts.getByTestId('jbc-sub')).toContainText('À proximité, pas forcément lié');
  await expect(counts.locator('[data-testid^="jbc-"][data-count]')).toHaveCount(3);
  await expect(counts.getByTestId('jbc-see')).toHaveAttribute('href', /before=\d+/);
  expect(reads).toBe(1);
  await expect(issue).toHaveAttribute('aria-expanded', 'true');
});

test('a click on a point of a curve keeps it marked, shows three counts and annotate-here, and does not move the page', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/c/chronique/t/payments.orders?tab=curves&win=1h');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve).toBeVisible({ timeout: 45_000 });
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 60_000 }).toBeGreaterThan(1);
  const plot = curve.locator('svg[role="img"]');
  const url = page.url();
  await plot.click();
  const acts = page.getByTestId('curve-acts').first();
  await expect(acts).toBeVisible();
  await expect(acts.getByTestId('jb-counts')).toBeVisible();
  await expect(acts.getByTestId('jbc-see')).toHaveAttribute('href', /before=\d+/);
  expect(page.url()).toBe(url);
  await acts.getByTestId('object-annotate').click();
  await expect(acts.getByTestId('note-panel')).toBeVisible();
  // The point is let go by its own button, not by a second click at a place that a new reading may have moved.
  await acts.getByTestId('curve-acts-close').click();
  await expect(page.getByTestId('curve-acts')).toHaveCount(0);
});

// Step 37: the Events screen. The annotations are lines of their own, « Annoter » opens the form there (the object is chosen, not fixed), `before=`
// opens « just before » on the subject, and the link that plan_annotation returns opens the form filled without writing anything.

const EVENTS = '/c/chronique/events?win=1h';
const NOTES = '/api/v1/clusters/chronique/annotations';
async function hdr(page: Page) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
}

test('the events open just before on their subject when the address carries before=, and not without it', async ({ page }) => {
  const at = await afterAChange(page);
  await page.goto(`${EVENTS}&subject=payments.orders&of=topic&before=${at}`);
  await expect(page.getByTestId('just-before')).toBeVisible();
  await expect(page.getByTestId('jb-lane-self')).toContainText('payments.orders');
  await page.goto(EVENTS);
  await expect(page.getByTestId('events-annotate')).toBeVisible();
  await expect(page.getByTestId('just-before')).toHaveCount(0);
});

test('an annotation of the period is a line of its own across the page, with its author and its reference', async ({ page }) => {
  const text = `ligne des événements ${Date.now()}`;
  const made = await page.request.post(NOTES, { data: { nature: 'note', scope: 'topic', name: 'payments.orders', from: Date.now() - 120_000, to: 0, text, ref: 'INC-37' }, headers: await hdr(page) });
  expect(made.ok()).toBeTruthy();
  const id = (await made.json()).id;
  try {
    await page.goto(`${EVENTS}&as=table`);
    const line = page.getByTestId('events-note').filter({ hasText: text });
    await expect(line).toBeVisible();
    await expect(line).toContainText('INC-37');
    await expect(line).toContainText('payments.orders');
    const [box, section] = [await line.boundingBox(), await page.getByTestId('events-notes').boundingBox()];
    expect(box!.width).toBeGreaterThan(section!.width - 40);
  } finally {
    expect((await page.request.delete(`${NOTES}/${id}`, { headers: await hdr(page) })).ok()).toBe(true);
  }
});

test('the link that plan_annotation returns opens the form filled and writes nothing until the click', async ({ page }) => {
  const posts: string[] = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/annotations')) posts.push(r.url()); });
  const from = Date.now() - 300_000;
  const text = `déploiement préparé ${Date.now()}`;
  const q = new URLSearchParams({ annotate: '1', nature: 'change', scope: 'broker', name: '2', from: String(from), to: String(from + 600_000), text, ref: 'CHG-9' });
  await page.goto(`/c/chronique/events?win=1h&${q}`);
  await expect(page.getByTestId('note-panel')).toBeVisible();
  await expect(page.getByTestId('note-text')).toHaveValue(text);
  await expect(page.getByTestId('note-ref')).toHaveValue('CHG-9');
  await expect(page.getByTestId('note-nature-change')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('note-scope-broker')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('note-name-picked')).toContainText('2');
  await expect(page.getByTestId('note-date')).toHaveValue(/^\d{4}-\d\d-\d\dT/);
  await expect(page.getByTestId('note-until')).toHaveValue(/^\d{4}-\d\d-\d\dT/);
  expect(posts).toHaveLength(0);
  expect((await (await page.request.get(`${NOTES}?from=${from - 1000}&to=${from + 1000}`)).json()).items.filter((n: { text: string }) => n.text === text)).toHaveLength(0);
  await page.getByTestId('note-save').click();
  await expect(page.getByTestId('note-says')).toBeVisible();
  expect(posts).toHaveLength(1);
  const made = (await (await page.request.get(`${NOTES}?from=${from - 1000}&to=${from + 1000}`)).json()).items.filter((n: { text: string }) => n.text === text);
  expect(made).toHaveLength(1);
  expect(made[0]).toMatchObject({ nature: 'change', scope: 'broker', name: '2', ref: 'CHG-9' });
  expect((await page.request.delete(`${NOTES}/${made[0].id}`, { headers: await hdr(page) })).ok()).toBe(true);
});

test('an address that asks for a scope the form does not know is read as the cluster, and the form still waits for the click', async ({ page }) => {
  await page.goto(`/c/chronique/events?win=1h&annotate=1&scope=planet&name=x&text=abc`);
  await expect(page.getByTestId('note-scope-cluster')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('note-text')).toHaveValue('abc');
});

test('a point chosen on a curve is let go when the window changes', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/c/chronique/t/payments.orders?tab=curves&win=1h');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve).toBeVisible({ timeout: 45_000 });
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 60_000 }).toBeGreaterThan(1);
  // A change of window must not break the page: the detail of the column is between two readings at that moment.
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await curve.locator('svg[role="img"]').click();
  await expect(page.getByTestId('curve-acts').first()).toBeVisible();
  await page.evaluate(() => {
    history.pushState({}, '', '/c/chronique/t/payments.orders?tab=curves&win=6h');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await expect(page.getByTestId('curve-acts')).toHaveCount(0);
  expect(errors).toEqual([]);
});
