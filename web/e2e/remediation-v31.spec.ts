import { test, expect } from '@playwright/test';
import { during, login, scenario, titleHelpWords } from './helpers';
import { en, fr } from '../src/lib/i18n/remedies';
import { crossingUrl } from './conso-helpers';
import { problems } from './physique-helpers';

/** Takes a problem of the map (the column lists them): its line unfolds, with « what to do » beside it. */
async function take(page: import('@playwright/test').Page, kind: string, timeout = 90_000) {
  await expect(page.getByTestId('issues-panel').or(page.getByTestId('board-elsewhere'))).toBeVisible({ timeout });
  await problems(page, kind);
  const issue = page.getByTestId(`issue-${kind}`);
  await issue.click();
  await expect(issue).toHaveAttribute('aria-pressed', 'true');
  return issue;
}

// "What to do" of v31 (lot D3a), a describe for each step of the interface. `retard` and `saturation` are the clusters of the
// problems that have gestures; nothing a block opens writes on the cluster.

test.describe('catalogue', () => {
  test('every code of the catalog has a sentence in both languages that is not its key', async ({ page }) => {
    await login(page);
    const r = await page.request.get('/api/v1/remedies/catalog');
    expect(r.ok()).toBe(true);
    const { items } = (await r.json()) as { items: { kind: string; entries: { code: string; gesture?: string }[] }[] };
    expect(items.length).toBeGreaterThanOrEqual(47);
    let codes = 0;
    for (const it of items) {
      for (const e of it.entries) {
        codes++;
        const key = `remedy.${e.code}`;
        for (const [lang, cat] of [['fr', fr], ['en', en]] as const) {
          const text = (cat as Record<string, string>)[key];
          expect(text, `${lang} ${key}`).toBeTruthy();
          expect(text, `${lang} ${key}`).not.toBe(key);
          if (e.gesture) expect((cat as Record<string, string>)[`${key}.do`] ?? text, `${lang} ${key}.do`).toBeTruthy();
        }
      }
    }
    expect(codes).toBeGreaterThanOrEqual(110);
  });
});

test.describe('encadré', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
  });

  test('the button next to the line opens the box, folded by default; the line keeps its click', async ({ page }) => {
    await page.goto('/c/retard');
    const issue = await take(page, 'growing_lag');
    await expect(page.getByTestId('remedy-box')).toHaveCount(0);
    const ask = page.getByTestId('issue-ask');
    await expect(ask).toHaveAttribute('aria-expanded', 'false');
    // The button is beside the line, never inside it.
    await expect(issue.getByTestId('issue-ask')).toHaveCount(0);
    const url = page.url();
    await ask.click();
    await expect(page.getByTestId('remedy-box')).toBeVisible();
    expect(page.url()).toBe(url);
    const box = page.getByTestId('remedy-box');
    await expect(box.getByTestId('remedy-class')).toBeVisible();
    await expect(box.getByTestId('remedy-layer').first()).toBeVisible();
    await expect(box.getByTestId('remedy-entry').first()).not.toContainText('remedy.');
    // No procedure of the team is set: the section is not shown, and an administrator who is not a super one is not offered the setting.
    await expect(box.getByTestId('remedy-procedures-title')).toHaveCount(0);
    await expect(box.getByTestId('remedy-no-procedure')).toHaveCount(0);
    // On a cluster closed to actions nothing opens: the gestures say why, with no button at all.
    await expect(box.getByTestId('remedy-prepare')).toHaveCount(0);
    await expect(box.getByTestId('remedy-prepare-off')).toHaveCount(0);
    await ask.click();
    await expect(page.getByTestId('remedy-box')).toHaveCount(0);
  });
});

test.describe('encadré sans procédure', () => {
  test('a super administrator is told where to add one', async ({ page }) => {
    test.setTimeout(150_000);
    await login(page, 'supa');
    await page.goto('/c/retard');
    await take(page, 'growing_lag');
    await page.getByTestId('issue-ask').click();
    const box = page.getByTestId('remedy-box');
    await expect(box.getByTestId('remedy-procedures-title')).toHaveCount(0);
    await expect(box.getByTestId('remedy-no-procedure').getByRole('link')).toHaveAttribute('href', /\/settings\?section=alerts/);
  });
});

test.describe('geste', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(240_000);
    await login(page);
  });

  /** The first gesture of a code, read from the last pass, once the cluster has been read. */
  async function gestureOf(page: import('@playwright/test').Page, cluster: string, issue: string, code: string) {
    let found: { item?: string; page?: string } | undefined;
    await expect
      .poll(
        async () => {
          const r = await page.request.get(`/api/v1/clusters/${cluster}/remedies?issue=${issue}`);
          if (!r.ok()) return false;
          const body = (await r.json()) as { entries: { code: string; gestures?: { item?: string; page?: string; body?: unknown }[] }[] };
          found = body.entries.find((e) => e.code === code)?.gestures?.find((g) => g.body);
          return !!found;
        },
        { timeout: 120_000, intervals: [2000] },
      )
      .toBe(true);
    return found!;
  }

  test('the configuration of the topic opens on the proposed retention, and nothing is written', async ({ page }) => {
    const g = await gestureOf(page, 'retard', 'retention_risk', 'retention_risk.extend');
    const topic = g.page!.replace(/^t\//, '');
    // The settings alone: what the answer says of their effect is measured, and moves from one reading to the next.
    const settings = async () => (await (await page.request.get(`/api/v1/clusters/retard/topics/${topic}/config`)).json()).items.map((i: { key: string; value: string; source: string }) => [i.key, i.value, i.source]);
    const before = await settings();
    expect(before.length).toBeGreaterThan(0);
    await page.goto(`/c/retard/${g.page}?remedy=retention_risk.extend&issue=retention_risk&item=${encodeURIComponent(g.item!)}`);
    await expect(page).toHaveURL(/tab=config/);
    await expect(page).not.toHaveURL(/remedy=/);
    await expect(page).not.toHaveURL(/issue=/);
    await expect(page.getByTestId('remedy-origin')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('remedy-origin')).not.toHaveAttribute('data-gone', 'true');
    expect(await settings()).toEqual(before);
  });

  test('more copies open the replication form of the topic, a gesture that is gone says so', async ({ page }) => {
    const g = await gestureOf(page, 'gestes', 'exposed_broker', 'exposed_broker.replication');
    await page.goto(`/c/gestes/${g.page}?remedy=exposed_broker.replication&issue=exposed_broker&item=${encodeURIComponent(g.item!)}`);
    await expect(page.getByTestId('topic-replication-action')).toHaveAttribute('aria-pressed', 'true', { timeout: 30_000 });
    await expect(page).not.toHaveURL(/remedy=/);
    await expect(page.getByTestId('remedy-origin')).toBeVisible();
    // The cluster is open to actions: the form is filled and its preview is there; closing the form takes the banner with it.
    await expect(page.getByTestId('action-preview')).toBeVisible({ timeout: 60_000 });
    await page.getByTestId('action-cancel').click();
    await expect(page.getByTestId('remedy-origin')).toHaveCount(0);
    // An object that is not in the last pass: the page opens without a form, and the banner says why.
    await page.goto('/c/gestes/org?remedy=exposed_broker.replication&issue=exposed_broker&item=no-such-topic');
    await expect(page.getByTestId('remedy-origin')).toHaveAttribute('data-gone', 'true', { timeout: 30_000 });
    await expect(page).not.toHaveURL(/remedy=/);
  });
});

test.describe('alerte', () => {
  test('the sheet of an alert holds the box, in the column on the right, without overflowing it', async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    await page.goto('/c/banc/alerts');
    const card = page.getByTestId('alert').first();
    await expect(card).toBeVisible({ timeout: 90_000 });
    await card.click();
    const sheet = page.getByTestId('side-panel');
    // The remedy is in the section folded under the alert chosen.
    await sheet.getByTestId('alert-more-why').locator('summary').click();
    const column = sheet.getByTestId('alert-remedies');
    await expect(column.getByTestId('remedy-box')).toBeVisible();
    const [boxed, sheeted] = await Promise.all([column.getByTestId('remedy-box').boundingBox(), sheet.boundingBox()]);
    expect(boxed && sheeted && boxed.x + boxed.width <= sheeted.x + sheeted.width + 1).toBe(true);
    await expect(column.getByTestId('remedy-layer').first()).toBeVisible({ timeout: 30_000 });
    await expect(column.getByTestId('remedy-entry').first()).not.toContainText('remedy.');
  });
});

test.describe('états', () => {
  test.beforeEach(async () => {
    test.setTimeout(240_000);
  });

  test('a reader sees the gestures and the reason why none opens', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/gestes');
    await take(page, 'exposed_broker', 120_000);
    await page.getByTestId('issue-ask').click();
    await expect(page.getByTestId('remedy-cant')).toHaveAttribute('data-reason', 'role', { timeout: 30_000 });
    await expect(page.getByTestId('remedy-prepare')).toHaveCount(0);
    await expect(page.getByTestId('remedy-prepare-off').first()).toBeVisible();
  });

  test('at a past date the box holds the text alone, read from the catalog', async ({ page }) => {
    await login(page);
    const s = await scenario(page);
    const asked: string[] = [];
    page.on('request', (r) => asked.push(new URL(r.url()).pathname));
    await page.goto(`/c/demo?at=${during(s)}&win=1h`);
    await take(page, 'machine_lost', 60_000);
    await page.getByTestId('issue-ask').click();
    await expect(page.getByTestId('remedy-past')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('remedy-entry').first()).toBeVisible();
    await expect(page.getByTestId('remedy-prepare')).toHaveCount(0);
    expect(asked.some((p) => p === '/api/v1/remedies/catalog')).toBe(true);
    expect(asked.some((p) => /\/clusters\/demo\/remedies$/.test(p))).toBe(false);
  });

  test('a reading that fails says so and tries again on a click', async ({ page }) => {
    await login(page);
    await page.route(/\/clusters\/retard\/remedies\?/, (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"x","code":"internal"}' }));
    await page.goto('/c/retard');
    await take(page, 'growing_lag', 120_000);
    await page.getByTestId('issue-ask').click();
    await expect(page.getByTestId('remedy-failed')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('remedy-failed')).not.toContainText('internal');
    await page.unroute(/\/clusters\/retard\/remedies\?/);
    await page.getByTestId('remedy-retry').click();
    await expect(page.getByTestId('remedy-layer').first()).toBeVisible({ timeout: 30_000 });
  });
});

test.describe('piste', () => {
  test('in the detail of the stuck partition, the shortcuts of the trail: no message is read, the jump keeps its button', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page);
    const reads: string[] = [];
    page.on('request', (r) => {
      if (/\/topics\/[^/]+\/messages(\/|\?|$)/.test(new URL(r.url()).pathname + new URL(r.url()).search)) reads.push(r.url());
    });
    // The partition that the verdict names, and the date from which it stands still: the window of the events must end there.
    const { verdict } = (await (await page.request.get('/api/v1/clusters/gestes/groups/billing-sink/topics/orders')).json()) as { verdict: { partition: number; since: number } };
    expect(verdict.since).toBeGreaterThan(0);
    // The crossing is the group page filtered on the topic: the detail of the partition that the verdict names holds the trail.
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await page.getByRole('button', { name: `orders · p${verdict.partition}`, exact: true }).click({ timeout: 120_000 });
    const trail = page.getByTestId('group-part-sheet');
    await expect(trail).toHaveAttribute('data-partition', String(verdict.partition));
    // The address of the message is filled: its partition and its offset.
    const href = await trail.locator(`a[href*="/messages?"][href*="offset="]`).first().getAttribute('href', { timeout: 30_000 });
    expect(href).toMatch(/topic=orders/);
    expect(href).toMatch(new RegExp(`partition=${verdict.partition}(&|$)`));
    expect(href).toMatch(/offset=\d+/);
    // The events page shows [at - win, at]: the hour that ends at the stop, not centred around it.
    const ev = (await trail.getByTestId('group-part-sheet-cause').locator('a[href*="/events?"]').getAttribute('href', { timeout: 30_000 })) ?? '';
    expect(ev).toMatch(/\/c\/gestes\/events\?at=\d+&win=1h/);
    expect(Number(new URL(ev, 'http://x').searchParams.get('at'))).toBe(verdict.since);
    // Who to warn, and the jump, which keeps its button.
    await expect(trail.getByTestId('group-part-sheet-team')).toBeVisible();
    await expect(trail.getByTestId('group-part-sheet-skip')).toBeVisible();
    expect(reads).toEqual([]);
  });
});

test.describe('procédures', () => {
  test('a link added in the settings shows in the box without a restart, then is taken back', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    const call = async (method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) => {
      const { csrf } = await (await page.request.get('/api/v1/session')).json();
      return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    };
    const baseline = ((await (await call('GET', '/settings')).json()) as { saved: number }).saved;
    try {
      await page.goto('/settings?section=alerts&edit=1');
      await expect(page.getByTestId('settings-form')).toBeVisible();
      await page.getByTestId('settings-group:procedures').locator('summary').click();
      await page.getByTestId('settings-procedure-add').click();
      await page.getByTestId('settings-field:procedures[0].label').fill('Wiki e2e');
      await page.getByTestId('settings-field:procedures[0].url').fill('https://wiki.example.local/kafka-e2e');
      await page.getByTestId('settings-form-diff').click();
      await expect(page.getByTestId('settings-valid')).toBeVisible();
      await page.getByLabel('Commentaire').fill('e2e: a procedure of the team');
      await page.getByRole('button', { name: `Enregistrer la version ${baseline + 1}` }).click();
      await expect(page.getByTestId('settings-saved')).toBeVisible();
      // Read without a restart: the route of the remedies serves it, for any kind of problem.
      await expect
        .poll(async () => JSON.stringify(await (await call('GET', '/remedies/catalog')).json()).length > 0 && ((await (await call('GET', '/clusters/banc/remedies?issue=disk_full')).json()) as { procedures?: { label: string }[] }).procedures?.map((p) => p.label), { timeout: 30_000 })
        .toContain('Wiki e2e');
    } finally {
      const now = ((await (await call('GET', '/settings')).json()) as { saved: number }).saved;
      if (now !== baseline) {
        const body = { base_version: now, comment: 'e2e: back to the version found' };
        const shown = await (await call('POST', `/settings/versions/${baseline}/rollback`, { ...body, dry_run: true })).json();
        const r = await call('POST', `/settings/versions/${baseline}/rollback`, { ...body, confirm_weaker: true, confirmed: shown.weaker ?? [] });
        expect(r.status(), await r.text()).toBe(200);
      }
    }
  });
});

test.describe('aide', () => {
  test('the screens say how to read them', async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
    // Alerts and events say it in the bubble of the title (the other screens still have their section).
    await page.goto('/c/banc/alerts');
    await expect.poll(() => titleHelpWords(page), { timeout: 90_000 }).toMatch(/Que faire\s\?/);
    await expect(page.locator('details.help')).toHaveCount(0);
    // The events too (the other screens still have their section).
    await page.goto('/c/banc/events');
    await expect.poll(() => titleHelpWords(page), { timeout: 90_000 }).toMatch(/Ce qui s’est passé/);
    await expect(page.locator('details.help')).toHaveCount(0);
    // The screen of the crossing is gone with its help: its address lands on the group page, which folds no section either.
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByRole('heading', { level: 1, name: 'billing-sink' })).toBeVisible({ timeout: 90_000 });
    await expect(page.locator('details.help')).toHaveCount(0);
    await page.goto('/c/banc/approvals');
    await expect.poll(() => titleHelpWords(page), { timeout: 90_000 }).toMatch(/Les demandes qui attendent un second opérateur/);
    await expect(page.locator('details.help')).toHaveCount(0);
  });
});
