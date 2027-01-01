import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { problems } from './physique-helpers';

// The photo of a group, of a topic and of a broker, from the header of their screen (lot J1a of v33, step 38), on the real server: the photo that
// reaches the panel of the draft holds the facts of the screen and the link that opens it at the date of the reading. Each test deletes only the draft
// it started (its number is in the link the menu gives), so that the tests of other files, which share the account, are left alone.
const CLUSTER = 'retard';

const csrf = async (page: Page) => ((await (await page.request.get('/api/v1/session')).json()) as { csrf?: string }).csrf ?? '';
type Photo = { kind: string; clusters: string[]; object: string; at: number; title: string; lines: string[]; link: string };

/** Takes the photo from the button of the object, and returns what the draft holds. */
async function take(page: Page, path: string, testid: string): Promise<{ photo: Photo; draft: number }> {
  await page.goto(path);
  const toggle = page.getByTestId(`${testid}-toggle`);
  await expect(toggle).toBeVisible({ timeout: 90_000 });
  await toggle.click();
  await page.getByTestId(`${testid}-add`).click();
  await expect(page.getByTestId(`${testid}-said`)).toContainText('Photo ajoutée au courrier.');
  const href = (await page.getByTestId(`${testid}-to-draft`).getAttribute('href')) ?? '';
  const draft = Number(href.split('draft=')[1]);
  const one = (await (await page.request.get(`/api/v1/messages/drafts/${draft}`)).json()) as { pieces?: Photo[] };
  expect(one.pieces).toHaveLength(1);
  return { photo: (one.pieces as Photo[])[0], draft };
}

async function drop(page: Page, id: number) {
  if (id > 0) await page.request.delete(`/api/v1/messages/drafts/${id}`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) } });
}

test.describe('photo of an object', () => {
  let draft = 0;
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    draft = 0;
    await login(page);
  });
  test.afterEach(async ({ page }) => {
    await drop(page, draft);
  });

  test('a group: its name, its state and the link of its screen reach the draft', async ({ page }) => {
    const groups = (await (await page.request.get(`/api/v1/clusters/${CLUSTER}/groups`)).json()) as { items?: { name: string }[] };
    const name = groups.items?.[0]?.name ?? '';
    expect(name).not.toBe('');
    const r = await take(page, `/c/${CLUSTER}/g/${encodeURIComponent(name)}`, 'group-photo');
    draft = r.draft;
    expect(r.photo).toMatchObject({ kind: 'group', clusters: [CLUSTER], object: name, title: name });
    // The link carries the date of the reading, live or not: opened the next day, it shows the group as it was.
    expect(r.photo.link).toBe(`/c/${CLUSTER}/g/${encodeURIComponent(name)}?at=${r.photo.at}`);
    expect(r.photo.lines[0]).toMatch(/^État .+, \d+ membres?\.$/);
  });

  test('a topic: its shape reaches the draft, with the link of its screen', async ({ page }) => {
    const topics = (await (await page.request.get(`/api/v1/clusters/${CLUSTER}/topics`)).json()) as { items?: { name: string }[] };
    const name = topics.items?.[0]?.name ?? '';
    expect(name).not.toBe('');
    const r = await take(page, `/c/${CLUSTER}/t/${encodeURIComponent(name)}`, 'topic-photo');
    draft = r.draft;
    expect(r.photo).toMatchObject({ kind: 'topic', clusters: [CLUSTER], object: name, title: name });
    expect(r.photo.link).toBe(`/c/${CLUSTER}/t/${encodeURIComponent(name)}?at=${r.photo.at}`);
    expect(r.photo.lines[0]).toMatch(/^\d+ partitions?, réplication \d+, ISR minimal \d+\.$/);
  });

  test('a broker: where it is and what it carries reach the draft, with the link of its screen', async ({ page }) => {
    const r = await take(page, `/c/${CLUSTER}/b/1`, 'broker-photo');
    draft = r.draft;
    expect(r.photo).toMatchObject({ kind: 'broker', clusters: [CLUSTER], object: '1', title: 'Broker 1' });
    expect(r.photo.link).toBe(`/c/${CLUSTER}/b/1?at=${r.photo.at}`);
    expect(r.photo.lines[0]).toMatch(/^\S+:\d+, \d+ réplicas dont \d+ meneurs\.$/);
  });
});

// The screens headed by a verdict and figures: what they say reaches the draft in lines, with no bar nor image, under its own kind.
test.describe('photo of a screen', () => {
  let draft = 0;
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    draft = 0;
    await login(page);
  });
  test.afterEach(async ({ page }) => {
    await drop(page, draft);
  });

  const SCREENS: [string, string, string][] = [
    ['home', '/?cluster=banc', 'fleet-photo'],
    ['Streams', '/c/streams/streams', 'cluster-photo'],
    ['a Streams application', '/c/streams/streams/orders-enricher', 'group-photo'],
    ['the map', '/c/atelier', 'cluster-photo'],
    ['a rack', '/c/demo/rack/dc-a', 'cluster-photo'],
    ['a machine', '/c/agents/m/kafka-b', 'cluster-photo'],
    ['the health of a machine', '/c/agents/m/kafka-b?pane=health', 'cluster-photo'],
    ['the approvals', '/c/approvals/approvals', 'approvals-photo'],
    ['the events', '/c/demo/events', 'events-photo'],
    ['a connector', '/c/pilote/connect/main/audit-sink', 'connector-photo'],
    ['Connect', '/c/atelier/connect', 'connect-photo'],
    ['the replays', '/c/atelier/replays', 'cluster-photo'],
    ['the reassignments', '/c/atelier/moves', 'moves-photo'],
    ['the schemas', '/c/schemas59/schemas', 'schemas-photo'],
  ];
  const check = async (page: Page, path: string, testid: string) => {
    const r = await take(page, path, testid);
    draft = r.draft;
    expect(r.photo.kind).toBe('screen');
    expect(r.photo.lines.length).toBeGreaterThan(0);
    expect(r.photo.link).toMatch(/^\/c\//);
  };
  for (const [screen, path, testid] of SCREENS) {
    test(`${screen}: its lines reach the draft`, async ({ page }) => {
      await check(page, path, testid);
    });
  }

  test('a subject of the schemas: its lines reach the draft', async ({ page }) => {
    const list = (await (await page.request.get('/api/v1/clusters/schemas59/schemas')).json()) as { items: { subject: string }[] };
    await check(page, `/c/schemas59/schemas?subject=${encodeURIComponent(list.items[0].subject)}`, 'schemas-photo');
  });
});

test.describe('failure of the button', () => {
  test('a photo that fails after the menu is shut says so beside the button, not only when the menu opens again', async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await page.goto(`/c/${CLUSTER}/b/1`);
    await expect(page.getByTestId('broker-photo-toggle')).toBeVisible({ timeout: 90_000 });
    // The answer of the server is held until the menu is shut, then the draft is refused: nothing is created.
    let release: () => void = () => {};
    const held = new Promise<void>((r) => (release = r));
    await page.route('**/api/v1/messages/drafts', async (route) => {
      if (route.request().method() !== 'POST') return route.continue();
      await held;
      await route.abort();
    });
    await page.getByTestId('broker-photo-toggle').click();
    await page.getByTestId('broker-photo-add').click();
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('broker-photo-menu')).toHaveCount(0);
    release();
    await expect(page.getByTestId('broker-photo-fail')).toContainText('La photo n’a pas pu être ajoutée');
    // Opened again, the menu still says it.
    await page.getByTestId('broker-photo-toggle').click();
    await expect(page.getByTestId('broker-photo-said')).toContainText('La photo n’a pas pu être ajoutée');
  });
});

test.describe('photo of a curve', () => {
  let draft = 0;
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    draft = 0;
    await login(page);
  });
  test.afterEach(async ({ page }) => {
    await drop(page, draft);
  });

  test('a marked point offers the button; the photo holds the PNG the curve draws and the screen of the topic at that point', async ({ page }) => {
    await page.goto('/c/chronique/t/payments.orders?tab=curves&win=1h');
    const curve = page.getByTestId('curve-topic_end');
    await expect(curve).toBeVisible({ timeout: 90_000 });
    await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 60_000 }).toBeGreaterThan(1);
    // Nothing is drawn nor offered before a point is marked.
    await expect(page.getByTestId('curve-photo-toggle')).toHaveCount(0);
    await curve.locator('svg[role="img"]').click();
    const acts = page.getByTestId('curve-acts').first();
    await acts.getByTestId('curve-photo-toggle').click();
    await acts.getByTestId('curve-photo-add').click();
    await expect(acts.getByTestId('curve-photo-said')).toContainText('Photo ajoutée au courrier.');
    draft = Number(((await acts.getByTestId('curve-photo-to-draft').getAttribute('href')) ?? '').split('draft=')[1]);
    const one = (await (await page.request.get(`/api/v1/messages/drafts/${draft}`)).json()) as { pieces?: { id: number; kind: string; object: string; at: number; link: string; lines: string[] }[] };
    expect(one.pieces).toHaveLength(1);
    const p = (one.pieces ?? [])[0];
    expect(p).toMatchObject({ kind: 'curve', object: 'payments.orders' });
    // The title names the object: curves of two topics are not the same photo.
    expect((p as { title?: string }).title).toContain('payments.orders');
    expect(p.link).toBe(`/c/chronique/t/payments.orders?at=${p.at}`);
    expect(p.lines.length).toBeGreaterThan(1);
    const image = await page.request.get(`/api/v1/messages/drafts/${draft}/pieces/${p.id}/image`);
    expect(image.ok()).toBe(true);
    expect([...(await image.body()).subarray(0, 4)]).toEqual([0x89, 0x50, 0x4e, 0x47]);
  });
});

// « Commencer ce courrier » on a link of a constat (step 37): the draft is made, its subject set, its photos taken at the date of the link.
test.describe('constat by a link', () => {
  let draft = 0;
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    draft = 0;
    await login(page);
  });
  test.afterEach(async ({ page }) => {
    await drop(page, draft);
  });
  const start = async (page: Page) => {
    await page.goto(`/courriers?tpl=incident&cluster=${CLUSTER}&at=${Date.now()}`);
    await page.getByTestId('compose-link-start').click();
    await expect(page).toHaveURL(/draft=\d+/, { timeout: 60_000 });
    draft = Number(new URL(page.url()).searchParams.get('draft'));
  };

  test('the click makes the draft, sets its subject and takes its photos; nothing exists before the click', async ({ page }) => {
    await page.goto(`/courriers?tpl=incident&cluster=${CLUSTER}&at=${Date.now()}`);
    await expect(page.getByTestId('compose-link-start')).toBeVisible();
    const before = (await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] };
    await start(page);
    expect(before.items.some((d) => d.id === draft)).toBe(false);
    // The address leaves the link as soon as the draft exists (a failure never starts a second one): the subject, then the photos, are added after, so they are waited for.
    type One = { subject: string; pieces?: { kind: string; clusters: string[] }[] };
    const read = async () => (await (await page.request.get(`/api/v1/messages/drafts/${draft}`)).json()) as One;
    await expect.poll(async () => (await read()).subject, { timeout: 60_000 }).not.toBe('');
    await expect.poll(async () => ((await read()).pieces ?? []).length, { timeout: 60_000 }).toBeGreaterThan(0);
    const one = await read();
    expect((one.pieces ?? []).every((p) => p.clusters.includes(CLUSTER))).toBe(true);
  });

  test('a photo the server refuses is said in the band of the page, not lost in silence', async ({ page }) => {
    await page.route('**/api/v1/messages/drafts/*/pieces', (route) => (route.request().method() === 'POST' ? route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ error: 'too many', code: 'too_many_pieces' }) }) : route.continue()));
    await start(page);
    await expect(page.getByTestId('compose-failure')).toContainText('pas pu être ajoutées au courrier');
  });

  test('a click on another draft while the photos are taken: the photos go to the draft made, and what was typed meanwhile is kept (review 3.15)', async ({ page }) => {
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
    const other = ((await (await page.request.post('/api/v1/messages/drafts', { headers, data: { lang: 'fr', template: '' } })).json()) as { id: number }).id;
    try {
      let release: () => void = () => {};
      const held = new Promise<void>((r) => (release = r));
      let reached: () => void = () => {};
      const first = new Promise<void>((r) => (reached = r));
      await page.route(/\/api\/v1\/messages\/drafts\/\d+\/pieces$/, async (route) => {
        if (route.request().method() !== 'POST') return route.continue();
        reached();
        await held;
        await route.continue();
      });
      await page.goto(`/courriers?tpl=dossier&cluster=${CLUSTER}&at=${Date.now()}`);
      await page.getByTestId('compose-link-start').click();
      await first;
      await expect(page).toHaveURL(/draft=\d+/);
      draft = Number(new URL(page.url()).searchParams.get('draft'));
      // The sheet of the draft being filled waits for its subject and photos: nothing can be typed there to be overwritten.
      await expect(page.getByTestId('sheet-body')).toHaveCount(0);
      await page.getByTestId('compose-draft').and(page.locator(`[data-draft="${other}"]`)).click();
      await expect(page).toHaveURL(new RegExp(`draft=${other}`));
      await page.getByTestId('sheet-body').fill('Texte tapé pendant la prise');
      release();
      await expect.poll(async () => (((await (await page.request.get(`/api/v1/messages/drafts/${draft}`)).json()) as { pieces?: unknown[] }).pieces ?? []).length, { timeout: 60_000 }).toBeGreaterThan(0);
      await expect.poll(async () => ((await (await page.request.get(`/api/v1/messages/drafts/${other}`)).json()) as { body: string }).body).toBe('Texte tapé pendant la prise');
      const theirs = (await (await page.request.get(`/api/v1/messages/drafts/${other}`)).json()) as { pieces?: unknown[] };
      expect(theirs.pieces ?? []).toHaveLength(0);
    } finally {
      await drop(page, other);
    }
  });

  test('a dossier by a link keeps its events and its changes on the real server, and the new mail without a cluster asks for one (review 3.1, 3.3)', async ({ page }) => {
    await page.goto(`/courriers?tpl=dossier&cluster=${CLUSTER}&at=${Date.now()}`);
    await page.getByTestId('compose-link-start').click();
    await expect(page).toHaveURL(/draft=\d+/, { timeout: 60_000 });
    draft = Number(new URL(page.url()).searchParams.get('draft'));
    // The link is left as soon as the draft exists.
    expect(new URL(page.url()).searchParams.get('tpl')).toBeNull();
    await expect(page.getByTestId('compose-work')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('compose-failure')).toHaveCount(0);
    const one = (await (await page.request.get(`/api/v1/messages/drafts/${draft}`)).json()) as { subject: string; pieces?: { kind: string }[] };
    expect(one.subject).toContain(CLUSTER);
    expect((one.pieces ?? []).map((p) => p.kind)).toContain('issue');
    // The server accepts the two kinds the template makes by itself.
    for (const kind of ['events', 'config']) {
      const r = await page.request.post(`/api/v1/messages/drafts/${draft}/pieces`, {
        data: { kind, clusters: [CLUSTER], object: '', at: Date.now(), title: kind, lines: ['08:50 x'] },
        headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) },
      });
      expect(r.status()).toBe(201);
    }
    await page.goto('/courriers?tpl=new');
    await page.getByTestId('tpl-incident').click();
    await expect(page.getByTestId('tpl-pick')).toBeVisible();
    await expect(page.getByTestId('tpl-start')).toBeDisabled();
  });
});

// « Copier le constat » (figure 8) on a problem and on an alert: the text read from the clipboard, on the real server. It carries what the screen
// says and the date of the reading, what the box « Que faire » says to check; never `detail`, never a cause.
test.describe('constat copied', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  });

  /** What no copied text may carry: the raw detail of any problem of the cluster, and any word that says a cause. */
  const never = async (page: Page, cluster: string): Promise<string[]> => {
    const r = (await (await page.request.get(`/api/v1/clusters/${cluster}/issues`)).json()) as { items?: { detail?: string }[] };
    return (r.items ?? []).map((i) => i.detail ?? '').filter((d) => d !== '');
  };
  const CAUSE = /caus[ée]|à cause|because|due to|provoqu/i;

  test('a problem: the title, the facts, where to look next and the date of the reading; the chronicle is read at the first gesture, never `detail`', async ({ page }) => {
    const chronicle: string[] = [];
    page.on('request', (r) => /\/chronicle\b/.test(r.url()) && chronicle.push(r.url()));
    await page.goto(`/c/${CLUSTER}`);
    const issue = page.getByTestId('issue-growing_lag');
    await problems(page);
    await expect(issue).toBeAttached({ timeout: 90_000 });
    await problems(page, 'growing_lag');
    await issue.click();
    // The gestures of the problem taken unfold under its title, in the list.
    const row = page.getByTestId('issues-panel');
    const before = chronicle.length;
    await row.getByTestId('issue-photo-toggle').click();
    await row.getByTestId('issue-photo-copy').click();
    await expect(row.getByTestId('issue-photo-said')).toContainText('copié');
    expect(chronicle.length).toBeGreaterThan(before);
    const text = await page.evaluate(() => navigator.clipboard.readText());
    expect(text).toMatch(new RegExp(`^\\[(GRAVE|ALERTE|INFO|À SURVEILLER)\\] ${CLUSTER} : `));
    expect(text.replace(/\u00a0/g, ' ')).toContain((await issue.innerText()).replace(/\u00a0/g, ' ').split('\n')[0].slice(0, 12));
    expect(text).toContain('Où regarder ensuite :');
    expect(text).toMatch(/\n1\. \S/);
    expect(text).toMatch(/\nRelevé du \d\d\/\d\d\/\d{4} \d\d:\d\d \(UTC/);
    for (const d of await never(page, CLUSTER)) expect(text).not.toContain(d);
    expect(text).not.toMatch(CAUSE);
  });

  test('an alert: the title, the date of the reading and the checks; never `detail`, never a cause', async ({ page }) => {
    await page.goto('/c/banc/alerts');
    const card = page.getByTestId('alert').first();
    await expect(card).toBeVisible({ timeout: 45_000 });
    await card.click();
    const sheet = page.getByTestId('side-detail');
    // « kind · subject », the last line of the row (its label is above it).
    const title = (await sheet.getByTestId('alert-title').innerText()).trim().split('\n').pop()!;
    await sheet.getByTestId('alert-more-course').locator('summary').click();
    await sheet.getByTestId('alert-photo-toggle').click();
    await sheet.getByTestId('alert-photo-copy').click();
    await expect(sheet.getByTestId('alert-photo-said')).toContainText('copié');
    const text = await page.evaluate(() => navigator.clipboard.readText());
    expect(text).toMatch(/^\[(GRAVE|ALERTE|INFO|À SURVEILLER)\] banc : /);
    expect(text.replace(/\u00a0/g, ' ')).toContain(title.replace(/\u00a0/g, ' '));
    expect(text).toMatch(/\nRelevé du \d\d\/\d\d\/\d{4} \d\d:\d\d \(UTC/);
    for (const d of await never(page, 'banc')) expect(text).not.toContain(d);
    expect(text).not.toMatch(CAUSE);
  });
});
