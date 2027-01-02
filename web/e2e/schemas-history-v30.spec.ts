import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';
import { eventsList } from './exploitation-helpers';
import { openFilters } from './donnees-helpers';

// The v30, lot E2: the Schema Registry read by the collection, the history of a subject, the difference of content between two
// versions, who uses a subject. `schemas30` is `small` with a simulated registry that keeps its history in _schemas, dated over
// twenty months (schema_registry: {sim: true, sim_history: true}), open to actions. The states that a real cluster would need a
// fault for (a refusal on _schemas, a registry that stopped, forty versions) are put by page.route over the real answer; the refusal
// itself and the stop of the registry are proved in Go (internal/schemalog, internal/clusters).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const C = 'schemas30';
const API = `/api/v1/clusters/${C}`;

/** The real answer of a route, changed by `edit` before the page gets it. */
async function patch(page: Page, match: string | RegExp, edit: (body: Record<string, any>, route: Route) => Record<string, any> | void) {
  await page.route(match, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const out = edit(body, route);
    await route.fulfill({ response: res, json: out ?? body });
  });
}

test.describe('the list is the collection (step 22)', () => {
  test('the list says when the registry was read and ties each subject to its topics', async ({ page }) => {
    await page.goto(`/c/${C}/schemas?as=table`);
    await expect(page.getByTestId('schema-row')).toHaveCount(9);
    // When the registry was read is in the bubble of the pill of the screen.
    await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /Lu au registre le \d/);
    await expect(page.getByTestId('schemas-progress')).toHaveCount(0);
    const row = (s: string) => page.locator(`[data-testid="schema-row"][data-subject="${s}"]`);
    await expect(row('orders-value').getByTestId('schema-row-topics')).toHaveAttribute('data-n', '1');
    await expect(row('common-money').getByTestId('schema-row-topics')).toHaveAttribute('data-n', '0');
    // The detail comes from the collection: the API says when each one was read, and nothing is asked of the registry.
    const list = await (await page.request.get(`${API}/schemas`)).json();
    expect(list.listed).toBe(9);
    expect(list.detail_known).toBe(9);
    expect(list.items.every((it: { read_at?: number }) => it.read_at)).toBe(true);
  });

  test('a registry never read says that the first reading is under way', async ({ page }) => {
    await patch(page, new RegExp(`${API}/schemas(\\?|$)`), () => ({ reading: true, total: 0, offset: 0, items: [] }));
    await page.goto(`/c/${C}/schemas?as=table`);
    await expect(page.getByTestId('schemas-first')).toContainText('Première lecture du registre en cours');
    await expect(page.getByTestId('schemas-table')).toHaveCount(0);
  });

  test('a list whose detail is only partly read says it, and the subjects not read say so', async ({ page }) => {
    await patch(page, new RegExp(`${API}/schemas(\\?|$)`), (b) => {
      b.listed = 10412;
      b.detail_known = 3120;
      b.items[1] = { subject: b.items[1].subject, unread: true, topics: 1 };
      return b;
    });
    await page.goto(`/c/${C}/schemas?as=table`);
    await expect(page.getByTestId('schemas-progress')).toContainText('3 120');
    await expect(page.getByTestId('schemas-progress')).toContainText('10 412');
    await expect(page.getByTestId('schemas-progress')).toContainText('Détail des sujets'); // the word of the person, not the one of the registry
    await expect(page.getByTestId('schema-row-unread')).toHaveText('pas encore lu');
    await expect(page.getByTestId('schema-row-read').first()).toBeVisible();
  });
});

test.describe('the registry stopped answering, try again (step 22)', () => {
  test('what was read stays, with its age and its reason, and try again asks for a pass', async ({ page }) => {
    const since = Date.now() - 20 * 60_000;
    await patch(page, new RegExp(`${API}/schemas(\\?|$)`), (b) => ({ ...b, stale_since: since, stale_reason: 'unreachable' }));
    let asked = 0;
    await page.route(`**${API}/schemas/refresh`, async (route) => {
      asked++;
      await route.fulfill({ status: 200, json: { done_at: Date.now(), stale_since: since, stale_reason: 'unreachable' } });
    });
    // The drawing of the cut link stands over the subjects, not over the table.
    await page.goto(`/c/${C}/schemas`);
    await expect(page.getByTestId('schemas-down')).toBeVisible();
    await expect(page.getByTestId('schemas-indicators-verdict')).toContainText('Registre injoignable');
    await expect(page.getByTestId('schemas-indicators-verdict')).toContainText('il ne répond pas');
    await expect(page.getByTestId('schema-row')).toHaveCount(9); // what was read stays
    await page.getByTestId('schemas-refresh').click();
    await expect(page.getByTestId('schemas-refresh-failed')).toContainText('ne répond toujours pas');
    expect(asked).toBe(1);
  });

  test('a second try within ten seconds is told to wait', async ({ page }) => {
    await patch(page, new RegExp(`${API}/schemas(\\?|$)`), (b) => ({ ...b, stale_since: Date.now() - 60_000, stale_reason: 'refused' }));
    await page.route(`**${API}/schemas/refresh`, (route) => route.fulfill({ status: 429, json: { error: 'the registry was just read again', code: 'throttled', retry_after_ms: 7000 } }));
    await page.goto(`/c/${C}/schemas`);
    await expect(page.getByTestId('schemas-down')).toBeVisible();
    await expect(page.getByTestId('schemas-indicators-verdict')).toContainText('accès refusé');
    await page.getByTestId('schemas-refresh').click();
    await expect(page.getByTestId('schemas-refresh')).toContainText('dans');
    await expect(page.getByTestId('schemas-refresh')).toBeDisabled();
  });

  test('the real route lets one pass through per ten seconds and says how long to wait', async ({ page }) => {
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const post = () => page.request.post(`${API}/schemas/refresh`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    await post();
    const again = await post();
    expect(again.status()).toBe(429);
    const body = await again.json();
    expect(body.code).toBe('throttled');
    expect(body.retry_after_ms).toBeGreaterThan(0);
    expect(body.retry_after_ms).toBeLessThanOrEqual(10_000);
  });
});

const HISTORY = new RegExp(`${API}/schemas/[^/]+/history$`);
const subjectUrl = (s: string, q = '') => `/c/${C}/schemas?subject=${s}${q}`;

test.describe('the sub-views of a subject (step 23)', () => {
  test('a subject opens on the difference; the schema, its text and its history are views of their own', async ({ page }) => {
    await page.goto(subjectUrl('orders-value'));
    await expect(page.getByTestId('schema-view-diff')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('schema-changes')).toBeVisible();
    await expect(page.getByTestId('schema-history')).toHaveCount(0);
    await page.getByTestId('schema-view-text').click();
    await expect(page).toHaveURL(/view=text/);
    await expect(page.getByTestId('schema-diff')).toBeVisible();
    await page.getByTestId('schema-version-2').click();
    await expect(page.getByTestId('schema-text')).toContainText('"name": "channel"');
    await page.getByTestId('schema-view-history').click();
    await expect(page).toHaveURL(/view=history/);
    await expect(page.getByTestId('schema-history')).toBeVisible();
  });

  test('a version in the address opens Texte, a comparison opens Différence', async ({ page }) => {
    await page.goto(subjectUrl('orders-value', '&v=1'));
    await expect(page.getByTestId('schema-view-text')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('schema-text')).not.toContainText('channel');
    await page.goto(subjectUrl('orders-value', '&v=2&with=1'));
    await expect(page.getByTestId('schema-view-diff')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('schema-changes')).toBeVisible();
    await page.goto(subjectUrl('orders-value', '&view=text&v=2&with=1'));
    await expect(page.getByTestId('schema-diff')).toHaveAttribute('data-from', '1');
    await page.goto(subjectUrl('orders-value', '&view=usage'));
    await expect(page.getByTestId('schema-view-full')).toHaveAttribute('aria-pressed', 'true');
    await expect(page).toHaveURL(/view=full/);
  });

  test('without a choice the Différence compares the last two; one version only: nothing to compare', async ({ page }) => {
    await page.goto(subjectUrl('orders-value', '&view=diff'));
    await expect(page.getByTestId('schema-changes')).toBeVisible();
    await page.goto(subjectUrl('audit-log-value', '&view=diff'));
    await expect(page.getByTestId('schema-detail')).toContainText('Une seule version, rien à comparer');
  });
});

test.describe('the history of a subject (step 24)', () => {
  test('the versions are dated by the topic, exactly, and the source says so', async ({ page }) => {
    await page.goto(subjectUrl('orders-value', '&view=history'));
    await expect(page.getByTestId('schema-source-live')).toContainText('Daté par le topic _schemas');
    await expect(page.getByTestId('schema-source-live')).toContainText('2 versions, dont 2 à date exacte');
    await expect(page.getByTestId('schema-source-live')).toContainText('Apicurio et Redpanda : non vérifié');
    const changes = page.getByTestId('schema-change');
    await expect(changes).toHaveCount(2);
    await expect(changes.nth(0)).toHaveAttribute('data-version', '2'); // the newest first
    await expect(changes.nth(0)).toHaveAttribute('data-precision', 'exact');
    await expect(changes.nth(0)).toHaveAttribute('data-source', 'topic');
    await expect(changes.nth(0).getByTestId('schema-change-summary')).toContainText('1 champ ajouté');
    await expect(changes.nth(0).getByTestId('schema-change-summary')).toContainText('channel');
    await expect(changes.nth(1).getByTestId('schema-change-compare')).toHaveCount(0); // v1 has nothing before it
    await expect(page.getByTestId('schema-start')).toBeVisible();
    await page.screenshot({ path: 'test-results/schemas-history/history.png' });
    // Comparer à v1 opens the difference of v2 with v1; a version opens it in Version.
    await changes.nth(0).getByTestId('schema-change-compare').click();
    await expect(page).toHaveURL(/view=diff&v=2&with=1|view=diff&with=1/);
    await expect(page.getByTestId('schema-changes')).toBeVisible();
    await page.goBack();
    await page.getByTestId('schema-change').nth(1).getByTestId('schema-change-open').click();
    await expect(page.getByTestId('schema-view-text')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a gesture of Koncierge, dated at last by the topic, keeps its signature and its journal; a reader sees the author, not the entry of the journal', async ({ page, browser }) => {
    test.setTimeout(90_000); // the poll below waits up to 30 s, and the test has 30 s by default
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const schema = (extra: string) => `{"type":"record","name":"Hist","namespace":"e2e","fields":[{"name":"id","type":"string"}${extra}]}`;
    const run = async (body: Record<string, unknown>) => {
      const h = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
      const plan = await (await page.request.post(`${API}/actions/plan`, { data: body, headers: h })).json();
      const r = await page.request.post(`${API}/actions/execute`, { data: { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, headers: h });
      expect(r.ok(), await r.text()).toBe(true);
    };
    const subject = 'e2e-hist-value';
    try {
      await run({ kind: 'schema.register', subject, schema: schema(''), schema_type: 'AVRO' });
      await run({ kind: 'schema.register', subject, schema: schema(',{"name":"note","type":["null","string"],"default":null}'), schema_type: 'AVRO' });
      // The topic dates the two versions by itself some seconds after the gestures: wait for that final state, on the API.
      await expect
        .poll(async () => {
          const h = await (await page.request.get(`${API}/schemas/${subject}/history`)).json();
          return (h.changes ?? []).map((c: { source: string }) => c.source).join(',');
        }, { timeout: 30_000 })
        .toBe('topic,topic');
      await page.goto(subjectUrl(subject, '&view=history'));
      const changes = page.getByTestId('schema-change');
      await expect(changes).toHaveCount(2);
      await expect(changes.nth(0)).toHaveAttribute('data-source', 'topic');
      await expect(changes.nth(0)).toHaveAttribute('data-precision', 'exact');
      await expect(changes.nth(0).getByTestId('schema-change-gesture')).toBeVisible();
      await expect(changes.nth(0).getByTestId('schema-change-actor')).toContainText('par admin');
      await expect(changes.nth(0).getByTestId('schema-change-summary')).toContainText('note');
      await expect(changes.nth(0).getByTestId('schema-change-journal')).toBeVisible(); // an operator, the author is kept once the topic dated it
      const lecteur = await browser.newContext({ locale: 'fr-FR', viewport: { width: 1500, height: 950 } });
      const other = await lecteur.newPage();
      await login(other, 'lecteur');
      await other.goto(subjectUrl(subject, '&view=history'));
      await expect(other.getByTestId('schema-change').nth(0).getByTestId('schema-change-actor')).toContainText('par admin');
      await expect(other.getByTestId('schema-change-journal')).toHaveCount(0);
      const raw = await (await other.request.get(`${API}/schemas/${subject}/history`)).json();
      expect(JSON.stringify(raw)).not.toContain('"journal"');
      await lecteur.close();
    } finally {
      for (const permanent of [false, true]) await run({ kind: 'schema.delete', subject, scope: 'subject', permanent }).catch(() => {});
    }
  });

  test('the periods keep the recent changes', async ({ page }) => {
    await page.goto(subjectUrl('orders-value', '&view=history'));
    await expect(page.getByTestId('schema-change')).toHaveCount(2);
    await page.getByTestId('schema-period-30d').click();
    await expect(page.getByTestId('schema-change')).toHaveCount(0);
    await expect(page.getByTestId('schema-history-hidden')).toBeVisible();
    await page.getByTestId('schema-period-all').click();
    await expect(page.getByTestId('schema-change')).toHaveCount(2);
  });
});

test.describe('the states of the source of the dates (step 24)', () => {
  const topic = (page: Page, t: Record<string, unknown>) => patch(page, HISTORY, (b) => ({ ...b, topic: { ...b.topic, ...t } }));

  test('a refusal on the topic says so, gives the line to copy and the way out', async ({ page }) => {
    await topic(page, { state: 'denied', denied_since: Date.now() - 300_000, copy: ["kafka-acls.sh --bootstrap-server '<broker:port>' --command-config admin.properties --add --allow-principal 'User:<compte>' --operation Describe --operation Read --topic _schemas"] });
    await page.goto(subjectUrl('orders-value', '&view=history'));
    const box = page.getByTestId('schema-source-denied');
    await expect(box).toContainText('refus (le cluster ne dit pas si le topic existe)');
    await expect(page.getByTestId('schema-source-acl')).toContainText('--topic _schemas');
    await expect(page.getByTestId('schema-source-rights')).toHaveCount(0);
    await expect(page.getByTestId('schema-source-clear')).toContainText('vider le réglage');
    await page.getByTestId('schema-source-copy').click();
    await expect(page.getByTestId('schema-source-copy')).toHaveText('Copiée');
  });

  test('a reading under way says how far, a cluster that does not answer and a missing topic say so', async ({ page }) => {
    await topic(page, { state: 'reading', start: 0, next: 25300, end: 61840 });
    await page.goto(subjectUrl('orders-value', '&view=history'));
    await expect(page.getByTestId('schema-source-reading')).toContainText('41 %');
    await expect(page.getByTestId('schema-source-reading')).toContainText('25');
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    const since = new Date();
    since.setHours(9, 58, 0, 0);
    await topic(page, { state: 'failing', error: 'dial tcp 10.0.0.1:9092: connection refused', host: 'schemas30', failing_since: since.getTime() });
    await page.goto(subjectUrl('orders-value', '&view=history'));
    await expect(page.getByTestId('schema-source-failing')).toContainText('interrompue depuis 09:58');
    await expect(page.getByTestId('schema-source')).not.toContainText('dial tcp'); // no raw error on the screen
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await topic(page, { state: 'off' });
    await page.goto(subjectUrl('orders-value', '&view=history'));
    await expect(page.getByTestId('schema-source-off')).toContainText('Aucun topic de registre lu');
    await expect(page.getByTestId('schema-source-set')).toBeVisible();
  });

  test('a topic that the cluster says it does not have is said so, not as a cluster that did not answer', async ({ page }) => {
    await topic(page, { state: 'absent', topic: '_schemas', host: 'schemas30', error: 'the topic does not exist: _schemas' });
    await page.goto(subjectUrl('orders-value', '&view=history'));
    const box = page.getByTestId('schema-source-absent');
    await expect(box).toContainText('Aucun topic de registre de ce nom');
    await expect(box).toContainText('_schemas n’existe pas sur le cluster schemas30');
    await expect(page.getByTestId('schema-source-set')).toBeVisible();
    await expect(page.getByTestId('schema-source')).not.toContainText('répond');
    await expect(page.getByTestId('schema-source')).not.toContainText('does not exist'); // no raw error on the screen
  });

  test('records of the topic that are not of this registry are counted and said', async ({ page }) => {
    await topic(page, { foreign: 1284 });
    await page.goto(subjectUrl('orders-value', '&view=history'));
    await expect(page.getByTestId('schema-source-foreign')).toContainText('1 284 enregistrements');
  });

  test('versions that no source dates are told together, before the date of the following', async ({ page }) => {
    await patch(page, HISTORY, (b) => ({
      ...b,
      since_ms: Date.UTC(2026, 10, 12),
      changes: [1, 2, 3, 5].map((v) => ({ kind: 'registered', version: v, schema_id: 100 + v, precision: 'unknown', source: 'before' })).concat([{ kind: 'soft_deleted', version: 4, schema_id: 104, precision: 'unknown', source: 'before' }] as never),
    }));
    await page.goto(subjectUrl('orders-value', '&view=history'));
    const line = page.getByTestId('schema-undated');
    await expect(line).toContainText('v1, v2, v3, v5');
    await expect(line).toContainText('v4');
    await expect(line).toContainText('supprimée en douceur');
    await expect(line).toContainText('dates inconnues');
  });
});

test.describe('the timeline (step 25)', () => {
  test('the versions are marks one after the other with the real gap written, and the level under them, hatched where it is not known', async ({ page }) => {
    await page.goto(subjectUrl('orders-value', '&view=history'));
    const line = page.getByTestId('schema-timeline');
    await expect(line).toBeVisible();
    await expect(page.getByTestId('schema-timeline-mark')).toHaveCount(2);
    await expect(page.getByTestId('schema-timeline-mark').nth(0)).toHaveAttribute('data-version', '1'); // the oldest first, on the line
    await expect(page.getByTestId('schema-timeline-gap')).toHaveCount(1);
    await expect(page.getByTestId('schema-timeline-gap')).toContainText('mois');
    const bands = page.getByTestId('schema-timeline-level');
    await expect(bands.first()).toHaveAttribute('data-known', 'false');
    await expect(bands.last()).toHaveAttribute('data-known', 'true');
    await expect(page.getByTestId('schema-timeline-note')).toContainText('niveau inconnu');
    // A mark is a click on the version.
    await page.getByTestId('schema-timeline-mark').nth(0).click();
    await expect(page).toHaveURL(/view=text/);
    await expect(page.getByTestId('schema-text')).not.toContainText('channel');
  });

  test('forty versions: twelve marks, the oldest folded into one that opens', async ({ page }) => {
    const first = Date.UTC(2025, 0, 10);
    await patch(page, HISTORY, (b) => ({
      ...b,
      since_ms: Date.UTC(2026, 10, 12),
      changes: Array.from({ length: 40 }, (_, i) => ({
        kind: 'registered',
        version: 40 - i,
        schema_id: 500 + 40 - i,
        at_ms: first + (39 - i) * 12 * 86_400_000,
        precision: 'exact',
        source: 'topic',
      })),
    }));
    await page.goto(subjectUrl('orders-value', '&view=history'));
    await expect(page.getByTestId('schema-timeline-mark')).toHaveCount(11);
    await expect(page.getByTestId('schema-timeline-group')).toContainText('29');
    await expect(page.getByTestId('schema-timeline')).toHaveAttribute('data-folded', '29');
    await page.getByTestId('schema-timeline-group').click();
    await expect(page.getByTestId('schema-timeline-mark')).toHaveCount(40);
    await expect(page.getByTestId('schema-timeline-fold')).toBeVisible();
    await page.screenshot({ path: 'test-results/schemas-history/timeline-40.png' });
    await page.getByTestId('schema-timeline-fold').click();
    await expect(page.getByTestId('schema-timeline-mark')).toHaveCount(11);
    // A period reduces the line too.
    await page.getByTestId('schema-period-30d').click();
    await expect(page.getByTestId('schema-timeline-group')).toHaveCount(0);
  });
});

/** A gesture on schemas30, through the API (the preview, then the execution). */
async function gesture(page: Page, body: Record<string, unknown>) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const h = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
  const plan = await (await page.request.post(`${API}/actions/plan`, { data: body, headers: h })).json();
  const r = await page.request.post(`${API}/actions/execute`, { data: { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, headers: h });
  expect(r.ok(), await r.text()).toBe(true);
}

test.describe('the difference of content (step 26)', () => {
  test('the field that a version adds is named, with the levels that it respects and the verdict at the level of the subject', async ({ page }) => {
    await page.goto(subjectUrl('orders-value', '&view=diff&v=2&with=1'));
    const changes = page.getByTestId('schema-changes');
    await expect(changes).toHaveAttribute('data-judged', 'true');
    // Each side of the drawing says its own count.
    await expect(changes).toContainText('4 champs');
    await expect(changes).toContainText('5 champs');
    const item = page.locator('[data-testid="schema-change-item"][data-path="channel"]');
    await expect(item).toHaveAttribute('data-kind', 'field_added');
    // The directions are judged for the pair, under « Qui relit quoi »; both is FULL.
    for (const l of ['backward', 'forward']) await expect(page.getByTestId(`schema-level-${l}`)).toHaveClass(/ok/);
    await expect(page.getByTestId('schemas-indicators-verdict')).toContainText('v2 relit v1 dans les deux sens');
    await expect(page.getByTestId('schema-verdict')).toHaveAttribute('data-holds', 'true');
    await expect(page.getByTestId('schema-verdict')).toContainText('compatible d’après la lecture de Koncierge');
    await page.screenshot({ path: 'test-results/schemas-history/diff.png' });
    await page.getByTestId('schema-test-open').click();
    await expect(page.getByTestId('schema-test')).toBeVisible();
  });

  test('a change that breaks a level shows which one, and the verdict says it', async ({ page }) => {
    await patch(page, new RegExp(`${API}/schemas/orders-value/diff`), (b) => ({
      ...b,
      changes: [{ path: 'legacy_ref', kind: 'field_removed', old: 'string' }],
      fields: [{ state: 'removed', old: { path: 'legacy_ref', type: 'string' }, why: ['forward:field_without_default'], changes: [{ path: 'legacy_ref', kind: 'field_removed', old: 'string' }] }],
      verdict: { backward: true, forward: false, full: false, breaks: [{ path: 'legacy_ref', why: 'forward:field_without_default' }] },
    }));
    await page.goto(subjectUrl('orders-value', '&view=diff&v=2&with=1'));
    const item = page.locator('[data-testid="schema-change-item"][data-path="legacy_ref"]');
    await expect(item).toHaveAttribute('data-kind', 'field_removed');
    await expect(page.getByTestId('schema-level-backward')).toHaveClass(/ok/);
    await expect(page.getByTestId('schema-level-forward')).toHaveClass(/no/);
    // The level of orders-value is BACKWARD: the verdict at that level holds, whatever FORWARD says.
    await expect(page.getByTestId('schema-verdict')).toHaveAttribute('data-holds', 'true');
  });

  test('Protobuf: the changes are listed and no verdict by level is given', async ({ page }) => {
    const subject = 'e2e-hist-proto-value';
    const proto = (extra: string) => `syntax = "proto3";\nmessage Payment {\n  string id = 1;${extra}\n}\n`;
    try {
      await gesture(page, { kind: 'schema.register', subject, schema: proto(''), schema_type: 'PROTOBUF' });
      await gesture(page, { kind: 'schema.register', subject, schema: proto('\n  string refund_of = 2;'), schema_type: 'PROTOBUF' });
      await page.goto(subjectUrl(subject, '&view=diff&v=2&with=1'));
      await expect(page.getByTestId('schema-changes')).toHaveAttribute('data-judged', 'false');
      await expect(page.locator('[data-testid="schema-change-item"]').filter({ hasText: 'refund_of' })).toHaveCount(1);
      await expect(page.getByTestId('schema-level-unjudged')).toContainText('non jugé');
      await expect(page.getByTestId('schema-verdict')).toHaveCount(0);
      await expect(page.getByTestId('schema-verdict-asked')).toContainText('demandé au registre');
    } finally {
      for (const permanent of [false, true]) await gesture(page, { kind: 'schema.delete', subject, scope: 'subject', permanent }).catch(() => {});
    }
  });

  test('a registry that does not answer for a text never read says so, with no raw error', async ({ page }) => {
    await page.route(new RegExp(`${API}/schemas/orders-value/diff`), (route) => route.fulfill({ status: 502, json: { error: 'dial tcp 10.1.1.1:8081: connection refused', code: 'schema_registry_unreachable' } }));
    await page.goto(subjectUrl('orders-value', '&view=diff&v=2&with=1'));
    await expect(page.getByTestId('schema-changes-failed')).toContainText('attend son retour');
    await expect(page.getByTestId('schema-changes')).not.toContainText('dial tcp');
  });
});

test.describe('used by (step 27)', () => {
  test('the topic of the subject, the groups that read it with their state, and the shortcuts', async ({ page }) => {
    test.setTimeout(420_000);
    await page.goto(subjectUrl('orders-value'));
    // The block says how many, once the collection tells it.
    await expect(page.getByTestId('schema-groups')).toContainText('2 consumer groups');
    await expect(page.getByTestId('schema-groups')).toContainText('lisent ce topic');
    await page.getByTestId('schema-view-full').click();
    await expect(page).toHaveURL(/view=full/);
    const topic = page.getByTestId('schema-usage-topic');
    await expect(topic).toHaveCount(1);
    await expect(topic).toHaveAttribute('data-topic', 'orders');
    await expect(topic).toHaveAttribute('data-match', 'topic_name');
    await expect(topic.getByTestId('schema-usage-topic-open')).toHaveAttribute('href', `/c/${C}/t/orders`);
    await expect(topic.getByTestId('schema-usage-flow')).toHaveAttribute('href', new RegExp(`/c/${C}/flow\\?topic=orders`));
    await expect(topic.getByTestId('schema-usage-messages')).toHaveAttribute('href', new RegExp(`/c/${C}/messages\\?topic=orders`));
    const readers = page.getByTestId('schema-usage-reader');
    await expect(readers).toHaveCount(2);
    await expect(page.locator('[data-testid="schema-usage-reader"][data-group="billing"]')).toHaveAttribute('data-health', 'ok');
    // A group more than five minutes behind is red. This one stopped when the server started: on a server younger than that, it is waited for.
    await expect(async () => {
      await page.reload();
      await expect(page.locator('[data-testid="schema-usage-reader"][data-group="analytics"]')).toHaveAttribute('data-health', 'bad');
    }).toPass({ timeout: 360_000, intervals: [10_000] });
    await expect(page.getByTestId('schema-usage-noref')).toContainText('Aucun schéma ne le référence');
    await page.screenshot({ path: 'test-results/schemas-history/usage.png' });
  });

  test('a subject with no topic says why; the schemas that refer to it lead to them', async ({ page }) => {
    await page.goto(subjectUrl('common-money', '&view=full'));
    // Its name says no topic: not known by the name, which is not the same as no topic.
    await expect(page.getByTestId('schema-groups')).toContainText('Topic inconnu');
    await expect(page.getByTestId('schema-usage-none')).toContainText('Aucun topic ne porte ce nom');
    const ref = page.getByTestId('schema-usage-ref');
    await expect(ref).toHaveCount(1);
    await expect(ref).toContainText('payments-value');
    await expect(ref).toContainText('common/money.proto');
    await expect(page.getByTestId('schema-usage-scope')).toContainText('dernière version');
    await ref.locator('a').click();
    await expect(page.getByTestId('schema-subject')).toHaveText('payments-value');
  });
});

test.describe('the setting and the events (step 28)', () => {
  test('the events of the registry have a family of their own, and lead to the history of the subject', async ({ page }) => {
    const subject = 'e2e-hist-events-value';
    const schema = (extra: string) => `{"type":"record","name":"Ev","namespace":"e2e","fields":[{"name":"id","type":"string"}${extra}]}`;
    try {
      await gesture(page, { kind: 'schema.register', subject, schema: schema(''), schema_type: 'AVRO' });
      const types = 'schema.registered,schema.deleted,schema.level_changed,schema.mode_changed';
      await expect
        .poll(async () => {
          const now = Date.now();
          const r = await page.request.get(`${API}/events?from=${now - 3_600_000}&to=${now + 60_000}&types=${types}&limit=50`);
          return r.ok() ? ((await r.json()).items ?? []).filter((e: { subject: string }) => e.subject === subject).length : 0;
        }, { timeout: 20_000 })
        .toBeGreaterThan(0);
      // A level of the registry as a whole is an event of the subject `*`.
      await patch(page, new RegExp(`${API}/events/groups`), (b) => {
        const now = Date.now();
        b.items = [{ ts_lo: now, ts_hi: now, type: 'schema.level_changed', severity: 'info', count: 1, subject: '*' }, ...(b.items ?? [])];
        return b;
      });
      await page.goto(`/c/${C}/events`);
      await eventsList(page);
      await openFilters(page);
      await page.getByTestId('events-kind-schema').click();
      await expect(page).toHaveURL(/kind=schema/);
      const lines = page.getByTestId('events-line');
      await expect(lines.filter({ hasText: 'Version de schéma enregistrée' }).first()).toBeVisible();
      const mine = lines.filter({ hasText: subject }).first();
      // The object of a line is reached from the column, once the line is chosen.
      const see = page.getByTestId('event-sheet-see');
      await mine.locator('td').first().click();
      await expect(see).toHaveAttribute('href', new RegExp(`/c/${C}/schemas\\?subject=${subject}&view=history`));
      const global = lines.filter({ hasText: 'niveau global' }).first();
      await expect(global).toContainText('Niveau de compatibilité changé');
      await global.locator('td').first().click();
      await expect(see).toHaveAttribute('href', `/c/${C}/schemas`);
      await page.screenshot({ path: 'test-results/schemas-history/events.png' });
    } finally {
      for (const permanent of [false, true]) await gesture(page, { kind: 'schema.delete', subject, scope: 'subject', permanent }).catch(() => {});
    }
  });

  test('the family Schémas is only offered by a cluster that declares a registry', async ({ page }) => {
    await page.goto('/c/banc/events');
    await openFilters(page);
    await expect(page.getByTestId('events-kind-brokers')).toBeVisible();
    await expect(page.getByTestId('events-kind-schema')).toHaveCount(0);
  });

  test('the form of the cluster draws the topic of the registry and the cluster that holds it (nothing is saved)', async ({ browser }) => {
    const context = await browser.newContext({ locale: 'fr-FR', viewport: { width: 1500, height: 950 } });
    const page = await context.newPage();
    await login(page, 'supa');
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const list = (await (await page.request.get('/api/v1/settings/sections/clusters', { headers: { 'X-CSRF-Token': csrf ?? '' } })).json()).value as { id: string }[];
    const index = list.findIndex((c) => c.id === 'closed');
    await page.goto('/settings?section=clusters');
    await page.goto('/settings?section=clusters&edit=closed');
    await page.getByTestId('settings-cluster-group:registry').click();
    await page.getByTestId(`settings-add:[${index}].schema_registry.urls`).click();
    await page.getByTestId(`settings-field:[${index}].schema_registry.urls[0]`).fill('https://registry.example:8081');
    const path = `[${index}].schema_registry.history_topic`;
    await expect(page.getByTestId(`settings-toggle:${path}:default`)).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId(`settings-toggle:${path}:none`).click();
    await expect(page.getByTestId(`settings-toggle:${path}:none`)).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId(`settings-toggle:${path}:other`).click();
    await expect(page.getByTestId(`settings-field:${path}`)).toHaveValue('_schemas');
    await page.getByTestId(`settings-field:${path}`).fill('registry-store');
    await page.getByTestId(`settings-toggle:${path}:default`).click();
    await expect(page.getByTestId(`settings-field:${path}`)).toHaveCount(0);
    // The other clusters are the blocks of the one that holds the topic; "celui-ci" is the default.
    const host = `[${index}].schema_registry.history_cluster`;
    await expect(page.getByTestId(`settings-toggle:${host}:`)).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId(`settings-toggle:${host}:atelier`)).toBeVisible();
    await context.close();
  });
});

test.describe('the subjects of a topic while the registry is read (step 22)', () => {
  const TOPIC = new RegExp(`${API}/topics/orders/schemas$`);
  const open = (page: Page) => page.goto(`/c/${C}/t/orders?tab=schemas`);

  test('a registry never read says that the reading is under way, not that it has no subject', async ({ page }) => {
    await patch(page, TOPIC, () => ({ reading: true, items: [] }));
    await open(page);
    await expect(page.getByTestId('topic-schemas-reading')).toContainText('Lecture en cours');
    await expect(page.getByTestId('topic-schemas-none')).toHaveCount(0);
  });

  test('a subject whose detail is not read yet says so, without a version', async ({ page }) => {
    await patch(page, TOPIC, () => ({ items: [{ role: 'value', subject: 'orders-value', unread: true }] }));
    await open(page);
    const item = page.getByTestId('topic-schema');
    await expect(item).toHaveCount(1);
    await expect(page.getByTestId('topic-schema-unread')).toHaveText('pas encore détaillé');
    await expect(item).not.toContainText('v0');
    await expect(page.getByTestId('topic-schema-level')).toHaveCount(0);
  });
});
