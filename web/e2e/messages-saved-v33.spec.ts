import { test, expect, type Page } from '@playwright/test';
import { act, login, putLang } from './helpers';
import { openFold } from './donnees-helpers';

// v33, lot C4a: saved readings. The readings are kept through the API on a topic made for the spec; nothing is read when they are shown or opened.
const stamp = Date.now().toString(36);
const topic = `savedv33${stamp}`;
const base = `/api/v1/clusters/atelier/topics/${topic}/messages/readings`;

async function keep(page: Page, body: { name: string; shared?: boolean; spec: unknown }) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post(base, { data: body, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()) as { id: number };
}

/** A request that reads messages: under the topic's messages, but not the estimate (it reads nothing), the analysis or the readings. */
function readsOf(page: Page) {
  const reads: string[] = [];
  page.on('request', (r) => {
    const p = new URL(r.url()).pathname;
    const rest = p.split(`/topics/${topic}/messages`)[1];
    if (rest === undefined) return;
    if (/^\/(estimate|analysis|readings)(\/|$)/.test(rest)) return;
    reads.push(`${r.method()} ${p}`);
  });
  return reads;
}

let mine = 0;
let team = 0;
test.describe.configure({ mode: 'serial' });
test.beforeEach(async ({ page }) => {
  await login(page);
});
test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  await login(page);
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  for (let i = 0; i < 6; i++) await act(page, { kind: 'message.produce', topic, partition: i % 3, key: `client-${i % 2}`, value: `{"n":${i}}` });
  mine = (await keep(page, { name: 'Erreurs du client 1', spec: { mode: 'last', partition: 0, window: { last: 50 }, filters: { key: 'client-1' } } })).id;
  team = (await keep(page, { name: 'Tout depuis 24 h', shared: true, spec: { mode: 'date', partition: 'all', window: { from_span: '-PT24H' } } })).id;
  await page.close();
});

test.describe('enregistrées', () => {
  test('enregistrées, lien: a link with only saved=<id> (the one of the assistant) fills the form and reads nothing', async ({ page }) => {
    const reads = readsOf(page);
    await page.goto(`/c/atelier/t/${topic}?tab=messages&saved=${mine}`);
    await openFold(page, 'saved-reads');
    await expect(page.getByTestId('saved-opened')).toContainText('rien n’est lu');
    await expect.poll(() => new URL(page.url()).searchParams.get('key')).toBe('client-1');
    const url = new URL(page.url());
    expect(url.searchParams.get('wait')).toBe('1');
    expect(url.searchParams.get('partition')).toBe('0');
    expect(url.searchParams.get('last')).toBe('50');
    await page.waitForLoadState('networkidle');
    expect(reads).toEqual([]);
  });

  test('enregistrées, ouverture: the readings are drawn, opening fills the address and reads nothing', async ({ page }, testInfo) => {
    const reads = readsOf(page);
    await page.goto(`/c/atelier/t/${topic}?tab=messages`);
    await openFold(page, 'saved-reads');
    await expect(page.getByTestId('saved-reads')).toBeVisible();
    await expect(page.getByTestId(`saved-${mine}`)).toContainText('Erreurs du client 1');
    await expect(page.getByTestId(`saved-${mine}`).getByTestId('saved-line')).toContainText('Partition 0 · 50 derniers · 1 filtre');
    await expect(page.getByTestId(`saved-${team}`).getByTestId('saved-line')).toContainText('Toutes les partitions · depuis 24 h');
    expect(reads).toEqual([]);
    await page.getByTestId(`saved-${mine}`).getByTestId('saved-open').click();
    const url = new URL(page.url());
    expect(url.searchParams.get('wait')).toBe('1');
    expect(url.searchParams.get('saved')).toBe(String(mine));
    expect(url.searchParams.get('partition')).toBe('0');
    expect(url.searchParams.get('key')).toBe('client-1');
    expect(url.searchParams.get('last')).toBe('50');
    await expect(page.getByTestId('saved-opened')).toContainText('rien n’est lu');
    await page.getByTestId(`saved-${team}`).getByTestId('saved-open').click();
    expect(new URL(page.url()).searchParams.get('key')).toBeNull();
    expect(new URL(page.url()).searchParams.get('partition')).toBe('all');
    expect(new URL(page.url()).searchParams.get('from')).toBe('-PT24H');
    // a fact, not a delay: the reading is shown opened for the second one, and every request the click made has answered
    await expect(page.getByTestId('saved-opened')).toContainText('Tout depuis 24 h');
    await page.waitForLoadState('networkidle');
    expect(reads).toEqual([]);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('saved-reads').screenshot({ path: testInfo.outputPath(`c4a-saved-${w}.png`) });
    }
  });

  test('enregistrées, états: none (l), no right (i), masking rules absent (o)', async ({ page }) => {
    for (const [fulfill, testid, text] of [
      [{ json: { items: [] } }, 'saved-empty', 'Faites une lecture'],
      [{ status: 403, json: { code: 'forbidden', error: 'forbidden' } }, 'saved-rights', 'rôle d’opérateur'],
      [{ status: 503, json: { code: 'masking_unavailable', error: 'masking_unavailable' } }, 'saved-closed', 'ne sont pas en vigueur'],
    ] as const) {
      await page.route('**/messages/readings', (route) => route.fulfill(fulfill));
      await page.goto(`/c/atelier/t/${topic}?tab=messages`);
      await openFold(page, 'saved-reads');
      await expect(page.getByTestId(testid)).toContainText(text);
      await page.unrouteAll({ behavior: 'ignoreErrors' });
    }
  });
});

test.describe('enregistrer', () => {
  test('enregistrer: the typed filters are kept (never a message), rename, share, delete, a name taken is refused', async ({ page }) => {
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=1&key=client-0`);
    await openFold(page, 'saved-reads');
    await expect(page.getByTestId('save-read')).toBeVisible();
    await expect(page.getByTestId('save-submit')).toBeDisabled();
    await page.getByTestId('save-name').fill('Clients zéro');
    await expect(page.getByTestId('save-scope-me')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('save-scope-team').click();
    await expect(page.getByTestId('save-scope-team')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('save-submit').click();
    const block = page.getByTestId(/^saved-\d+$/).filter({ hasText: 'Clients zéro' });
    await expect(block.getByTestId('saved-line')).toContainText('Partition 1 · 1 filtre');
    const kept = (await (await page.request.get(base)).json()).items.find((r: { name: string }) => r.name === 'Clients zéro');
    expect(kept.shared).toBe(true);
    expect(kept.spec).toEqual({ partition: 1, filters: { key: 'client-0' } });
    // a name already kept by this account is refused, and says so
    await page.getByTestId('save-name').fill('Clients zéro');
    await page.getByTestId('save-submit').click();
    await expect(page.getByTestId('save-failure')).toHaveText('Une lecture de ce nom existe déjà sur ce topic : choisissez un autre nom.');
    await block.getByTestId('saved-rename').click();
    await block.getByTestId('saved-rename-input').fill('Clients zéro, renommée');
    await block.getByTestId('saved-rename-ok').click();
    const renamed = page.getByTestId(/^saved-\d+$/).filter({ hasText: 'Clients zéro, renommée' });
    await expect(renamed.getByTestId('saved-name')).toHaveText('Clients zéro, renommée');
    await expect(renamed.getByTestId('saved-share')).toHaveText('Ne plus partager');
    await renamed.getByTestId('saved-share').click();
    await expect(renamed.getByTestId('saved-share')).toHaveText('Partager');
    await renamed.getByTestId('saved-delete').click();
    await expect(renamed.getByTestId('saved-delete-yes')).toBeVisible();
    await renamed.getByTestId('saved-delete-yes').click();
    await expect(page.getByText('Clients zéro, renommée')).toHaveCount(0);
    const left = (await (await page.request.get(base)).json()).items.map((r: { id: number }) => r.id).sort();
    expect(left).toEqual([mine, team].sort());
  });
});

test.describe('refus', () => {
  test('enregistrer, refus: the refusal of a name taken is a sentence of the screen in both languages, never the message of the server', async ({ page }) => {
    try {
      await putLang(page, 'en');
      await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=0`);
      await openFold(page, 'saved-reads');
      await page.getByTestId('save-name').fill('Erreurs du client 1');
      await page.getByTestId('save-submit').click();
      await expect(page.getByTestId('save-failure')).toHaveText('A reading of that name already exists on this topic: choose another name.');
    } finally {
      await putLang(page, 'fr');
    }
  });
});

test.describe('relecture web', () => {
  test('enregistrées, relecture 14: a reading made from « depuis 24 h » is kept with its span, after « Lire » on an address and after opening a saved reading', async ({ page }) => {
    const keptSpec = async (name: string) => (await (await page.request.get(base)).json()).items.find((r: { name: string }) => r.name === name).spec;
    const save = async (name: string) => {
      await page.getByTestId('save-name').fill(name);
      await page.getByTestId('save-submit').click();
      await expect(page.getByTestId(/^saved-\d+$/).filter({ hasText: name })).toBeVisible();
    };
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=all&from=-PT24H`);
    await openFold(page, 'saved-reads');
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('messages-summary')).toBeVisible();
    await save('Après Lire, 24 h');
    expect((await keptSpec('Après Lire, 24 h')).window).toEqual({ from_span: '-PT24H' });
    await page.goto(`/c/atelier/t/${topic}?tab=messages`);
    await openFold(page, 'saved-reads');
    await page.getByTestId(`saved-${team}`).getByTestId('saved-open').click();
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('messages-summary')).toBeVisible();
    await save('Après ouverture, 24 h');
    expect((await keptSpec('Après ouverture, 24 h')).window).toEqual({ from_span: '-PT24H' });
  });

  test('enregistrées, relecture 14 bis: a kept reading of « depuis 24 h » is brought back with its span, and « Lire » reads from 24 h, not from a fixed date', async ({ page }) => {
    // The reads of the topic, with the date they asked from: a span is counted again at each « Lire », so a second reading asks a later date.
    const fromOf: string[] = [];
    // The date is counted to the second: the clock of the page is set forward by an hour before the last reading, rather than waiting for a second to pass.
    await page.clock.install();
    page.on('request', (r) => {
      const u = new URL(r.url());
      if (!u.pathname.includes(`/topics/${topic}/messages`) || /\/(estimate|analysis|readings)/.test(u.pathname)) return;
      const f = u.searchParams.get('from') ?? JSON.stringify((() => { try { return JSON.parse(r.postData() ?? '{}'); } catch { return {}; } })());
      fromOf.push(f);
    });
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=all&from=-PT24H`);
    await openFold(page, 'saved-reads');
    await page.getByTestId('messages-read').click();
    await expect(page.getByTestId('messages-summary')).toBeVisible();
    await page.getByTestId('messages-partition-1').click();
    await page.getByTestId('messages-read').click();
    await expect(page.locator('[data-testid^="last-read-"]')).toHaveCount(2);
    const before = fromOf.length;
    await page.getByTestId('last-read-1').click();
    await expect.poll(() => new URL(page.url()).searchParams.get('from')).toBe('-PT24H');
    expect(fromOf.length).toBe(before);
    await page.clock.fastForward('01:00:00');
    await page.getByTestId('messages-read').click();
    await expect.poll(() => fromOf.length).toBeGreaterThan(before);
    const asked = fromOf[fromOf.length - 1];
    expect(asked, fromOf.join('\n')).not.toContain('-PT24H');
    expect(asked > fromOf[0], fromOf.join('\n')).toBe(true);
  });

  test('enregistrées, relecture 15: a span asked while the strip is at a past date says it is counted from now', async ({ page }) => {
    const at = (await (await page.request.get('/api/v1/clusters/atelier/summary')).json()).at;
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=all&from=-PT24H`);
    await openFold(page, 'saved-reads');
    await expect(page.getByTestId('messages-span')).toBeVisible();
    await expect(page.getByTestId('messages-span')).not.toContainText('date passée');
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=all&from=-PT24H&at=${at}`);
    await openFold(page, 'saved-reads');
    await expect(page.getByTestId('messages-span')).toContainText('date passée');
  });

  test('enregistrer, relecture 18: a filter of more than 256 characters is not sent, and the sentence says the bound', async ({ page }) => {
    let posted = 0;
    page.on('request', (r) => {
      if (r.method() === 'POST' && r.url().endsWith('/messages/readings')) posted++;
    });
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=1&key=${'k'.repeat(300)}`);
    await openFold(page, 'saved-reads');
    await page.getByTestId('save-name').fill('Trop long');
    await page.getByTestId('save-submit').click();
    await expect(page.getByTestId('save-failure')).toContainText('dépasse 256 caractères');
    expect(posted).toBe(0);
  });

  test('enregistrées, relecture 6: opening a saved reading leaves the group of the address', async ({ page }) => {
    await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=1&group=autre`);
    await openFold(page, 'saved-reads');
    await page.getByTestId(`saved-${mine}`).getByTestId('saved-open').click();
    await expect(page.getByTestId('saved-opened')).toBeVisible();
    expect(new URL(page.url()).searchParams.get('group')).toBeNull();
  });

  test('enregistrées, relecture 16: a list that cannot be read says so and offers to try again', async ({ page }) => {
    await page.route(`**/${topic}/messages/readings`, (route) => route.fulfill({ status: 500, json: { code: 'internal', message: 'x' } }));
    await page.goto(`/c/atelier/t/${topic}?tab=messages`);
    await openFold(page, 'saved-reads');
    await expect(page.getByTestId('saved-error')).toContainText('n’ont pas pu être lues');
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await page.getByTestId('saved-retry').click();
    await expect(page.getByTestId(`saved-${mine}`)).toBeVisible();
    await expect(page.getByTestId('saved-error')).toHaveCount(0);
  });

  test('enregistrées, relecture 17: a shared reading of another account can be renamed or deleted by an operator, each step has its « Annuler »', async ({ page }) => {
    await page.route(`**/${topic}/messages/readings`, async (route) => {
      const res = await route.fetch();
      const j = await res.json();
      for (const r of j.items) r.mine = false;
      await route.fulfill({ response: res, json: j });
    });
    await page.goto(`/c/atelier/t/${topic}?tab=messages`);
    await openFold(page, 'saved-reads');
    const shared = page.getByTestId(`saved-${team}`);
    await expect(shared.getByTestId('saved-rename')).toBeVisible();
    await expect(page.getByTestId(`saved-${mine}`).getByTestId('saved-rename')).toHaveCount(0);
    await shared.getByTestId('saved-rename').click();
    await shared.getByTestId('saved-rename-cancel').click();
    await expect(shared.getByTestId('saved-rename-input')).toHaveCount(0);
    await shared.getByTestId('saved-delete').click();
    await shared.getByTestId('saved-delete-cancel').click();
    await expect(shared.getByTestId('saved-delete-yes')).toHaveCount(0);
    await expect(shared.getByTestId('saved-delete')).toBeVisible();
  });
});
