import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { rulesTable } from './exploitation-helpers';
import { checkRule, formToRule, ruleToForm, specOfApi } from '../src/lib/ruleEdit';
import { checkEvent, eventSpecOfApi, eventToForm, formToEvent, EVENT_FAMILIES, EVENT_TYPES, toggleFamily, familyState } from '../src/lib/eventEdit';
import type { ClusterEventRule, ClusterRule, RuleCatalog, ShippedThreshold } from '../src/lib/api';

// The rules, second part (v31, lot D2b), by block: the round trip of the forms is proved here on the rules of serve.sh, events
// included; the screens come with the blocks of the steps that draw them.

// The section `alerts` as the settings keep it; the blocks that write put it back as they found it, so that the other specs read the same.
const section = async (page: Page) => (await page.request.get('/api/v1/settings/sections/alerts')).json() as Promise<{ text: string; base_version: number; value: Record<string, unknown> | null }>;
const writeHeaders = async (page: Page) => {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
};
/** Writes the section with its value changed by `change`; returns what the section was, for `restore`. */
async function write(page: Page, change: (value: Record<string, unknown>) => Record<string, unknown>) {
  const before = await section(page);
  const res = await page.request.put('/api/v1/settings/sections/alerts', {
    data: { base_version: before.base_version, value: change({ ...(before.value ?? {}) }), comment: 'test: v31' },
    headers: await writeHeaders(page),
  });
  expect(res.ok()).toBe(true);
  return before;
}
async function restore(page: Page, before: { text: string }) {
  const now = await section(page);
  if (now.text === before.text) return;
  const back = await page.request.put('/api/v1/settings/sections/alerts', {
    data: { base_version: now.base_version, text: before.text, comment: 'test: the section as it was' },
    headers: await writeHeaders(page),
  });
  expect(back.ok()).toBe(true);
}
// A rule is a line of the drawing; what it says in full is in the column once it is chosen.
const lane = (page: Page, id: string) => page.locator(`[data-testid="rules-lane"][data-id="${id}"]`);
const detail = (page: Page) => page.getByTestId('rules-detail');
const field = (page: Page, label: string) => detail(page).locator(`dt:text-is("${label}") + dd`);
async function pick(page: Page, id: string) {
  await lane(page, id).locator('.name').click();
  await expect(lane(page, id).locator('.name')).toHaveAttribute('aria-pressed', 'true');
}
const rulesOf = async (page: Page, cluster: string) => (await (await page.request.get(`/api/v1/clusters/${cluster}/rules`)).json()).items as (ClusterRule | ClusterEventRule)[];

test.describe('aller-retour', () => {
  test('every rule of serve.sh, events included, comes back the same from its form', async ({ page }) => {
    await login(page, 'supa');
    let thresholds = 0;
    let events = 0;
    for (const cluster of ['thresholds', 'kafka4-replay', 'offsets']) {
      const view = await (await page.request.get(`/api/v1/clusters/${cluster}/rules`)).json();
      for (const r of view.items as (ClusterRule | ClusterEventRule)[]) {
        if (r.kind === 'event') {
          const spec = eventSpecOfApi(r);
          expect(formToEvent(eventToForm(spec)), r.name).toEqual(spec);
          events++;
        } else {
          const spec = specOfApi(r);
          expect(formToRule(ruleToForm(spec)), r.name).toEqual(spec);
          thresholds++;
        }
      }
    }
    expect(thresholds).toBeGreaterThanOrEqual(12);
    expect(events).toBeGreaterThanOrEqual(2);
  });

  test('a rule on events keeps what the form does not know, and says what it adds', async () => {
    const spec = { name: 'a-1', types: ['topic_deleted', 'topic_created'], match: '^prod\\.', except: '^prod\\.tmp-', severity: 'severe', clusters: ['kafka4-replay'], off_in: ['integration', 'development'], future: { a: [1] } };
    expect(formToEvent(eventToForm(spec))).toEqual(spec);
    expect(Object.keys(formToEvent(eventToForm(spec))).slice(-1)).toEqual(['future']);
    // A field left empty is not written.
    expect(formToEvent(eventToForm({ name: 'b', types: ['broker_left'] }))).toEqual({ name: 'b', types: ['broker_left'] });
  });

  test('a rule against the other brokers of the rack comes back the same, and its checks follow the server', async () => {
    const spec = { name: 'p99-vs-rack', metric: 'broker.produce_p99_ms', vs: 'peers', op: '>', value: 80, floor: 20, for: '15m' };
    expect(formToRule(ruleToForm(spec))).toEqual(spec);
    const catalog = {
      metrics: [
        { name: 'broker.produce_p99_ms', scope: 'broker', unit: 'ms', series: true, relative: true, peers: true },
        { name: 'topic.produced', scope: 'topic', unit: 'msg/s', series: true, relative: true, peers: false },
        { name: 'topic.fill_ratio', scope: 'topic', unit: 'ratio', series: false, relative: false, peers: false },
      ],
      environments: ['production', 'undeclared'],
      shipped: [],
    } as unknown as RuleCatalog;
    expect(checkRule(ruleToForm(spec), catalog, [])).toEqual([]);
    expect(checkRule(ruleToForm({ ...spec, metric: 'topic.produced' }), catalog, [])).toEqual([{ field: 'vs', code: 'peers_scope' }]);
    expect(checkRule(ruleToForm({ ...spec, vs: 'week' }), catalog, [])).toEqual([{ field: 'vs', code: 'bad_vs' }]);
  });

  test('the checks of a rule on events follow the server', async () => {
    const good = eventToForm({ name: 'machine-perdue', types: ['broker_left'], severity: 'warn' });
    expect(checkEvent(good, [], ['production', 'undeclared'])).toEqual([]);
    const code = (patch: Partial<typeof good>, others: string[] = []) => checkEvent({ ...good, ...patch }, others, ['production', 'undeclared'], ['offsets']);
    expect(code({ name: 'Bad Name' })).toEqual([{ field: 'name', code: 'bad_name' }]);
    expect(code({}, ['machine-perdue'])).toEqual([{ field: 'name', code: 'duplicate_name' }]);
    expect(code({ types: [] })).toEqual([{ field: 'types', code: 'types_required' }]);
    expect(code({ types: ['broker_left', 'nope'] })).toEqual([{ field: 'types', code: 'unknown_type' }]);
    expect(code({ severity: 'loud' })).toEqual([{ field: 'severity', code: 'bad_severity' }]);
    expect(code({ match: '(' })).toEqual([{ field: 'match', code: 'bad_pattern' }]);
    expect(code({ except: '[' })).toEqual([{ field: 'except', code: 'bad_pattern' }]);
    expect(code({ clusters: ['nowhere'] })).toEqual([{ field: 'clusters', code: 'unknown_cluster' }]);
    expect(code({ offIn: ['moon'] })).toEqual([{ field: 'off_in', code: 'unknown_environment' }]);
    expect(code({ offIn: ['production', 'production'] })).toEqual([{ field: 'off_in', code: 'duplicate_environment' }]);
  });

  test('the families hold the 48 types the server knows, and a family is added or taken out whole', async ({ page }) => {
    expect(EVENT_TYPES).toHaveLength(48);
    expect(new Set(EVENT_TYPES).size).toBe(48);
    expect(Object.keys(EVENT_FAMILIES)).toHaveLength(10);
    expect(Object.values(EVENT_FAMILIES).map((f) => f.length)).toEqual([4, 8, 8, 6, 4, 3, 2, 2, 7, 4]);
    let types = toggleFamily(['broker_left'], 'topics');
    expect(familyState(types, 'topics')).toBe('all');
    expect(familyState(types, 'brokers')).toBe('some');
    expect(familyState(types, 'acl')).toBe('none');
    types = toggleFamily(types, 'topics');
    expect(types).toEqual(['broker_left']);
    // The server refuses a type that is not in its list: the form offers no other.
    await login(page, 'supa');
    const view = await (await page.request.get('/api/v1/clusters/kafka4-replay/rules')).json();
    for (const r of (view.items as ClusterEventRule[]).filter((x) => x.kind === 'event')) for (const t of r.types) expect(EVENT_TYPES).toContain(t);
  });
});

test.describe('rack', () => {
  test('a rule against the other brokers of the rack is told so in the view and on the curve, and draws no reference', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    const peers = { name: 'cpu-vs-rack', metric: 'broker.process_cpu', vs: 'peers', op: '>', value: 50, floor: 0.05, for: '5m', clusters: ['thresholds'] };
    const before = await write(page, (v) => ({ ...v, rules: [...((v.rules as { name: string }[]) ?? []).filter((r) => r.name !== peers.name), peers] }));
    try {
      await expect.poll(async () => (await rulesOf(page, 'thresholds')).some((r) => r.name === 'cpu-vs-rack'), { timeout: 30_000 }).toBe(true);
      const mine = (await rulesOf(page, 'thresholds')).find((r) => r.name === 'cpu-vs-rack') as ClusterRule;
      expect(mine.vs).toBe('peers');
      const catalog = (await (await page.request.get('/api/v1/rules/catalog')).json()) as RuleCatalog;
      expect(catalog.metrics.find((m) => m.name === 'broker.process_cpu')?.peers).toBe(true);
      expect(catalog.metrics.find((m) => m.name === 'topic.produced')?.peers).toBe(false);
      expect(formToRule(ruleToForm(specOfApi(mine)))).toEqual(specOfApi(mine));

      const sentence = 'broker.process_cpu a augmenté de plus de 50 % par rapport aux autres brokers du rack · pendant 5 min';
      // By its address: among more than eight rules of one's own, only those that ring have a line.
      await page.goto('/c/thresholds/alerts?view=rules&lu=rule:cpu-vs-rack');
      await expect(detail(page).getByTestId('rules-text')).toHaveText(sentence);

      await page.goto('/c/thresholds/b/4?tab=health&win=1h&view=curves');
      const curve = page.getByTestId('curve-broker_metric-process_cpu');
      await expect(curve.getByTestId('curve-rules')).toContainText('cpu-vs-rack');
      await expect(curve.getByTestId('curve-rules').locator('li[data-rule="cpu-vs-rack"]')).toHaveAttribute('title', new RegExp('par rapport aux autres brokers du rack'));
      await expect(curve.getByTestId('curve-rules')).toContainText(sentence);
      // No earlier time to draw: neither the reference, nor the limit, nor a line at the value.
      for (const id of ['curve-ref-cpu-vs-rack', 'curve-lim-cpu-vs-rack', 'curve-rel-cpu-vs-rack', 'curve-rule-cpu-vs-rack']) await expect(curve.getByTestId(id)).toHaveCount(0);
    } finally {
      await restore(page, before);
    }
  });
});

const thresholdsOf = async (page: Page, cluster: string) => ((await (await page.request.get(`/api/v1/clusters/${cluster}/rules`)).json()).shipped as (ShippedThreshold | { kind: string })[]).filter((r): r is ShippedThreshold => r.kind === 'threshold');
const savedVersions = async (page: Page): Promise<number> => (await (await page.request.get('/api/v1/settings')).json()).saved;

test.describe('seuils livrés', () => {
  test('the four shipped thresholds are cards with their threshold, say where they are not measured, and are set from the panel', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    const all = await thresholdsOf(page, 'thresholds');
    expect(all.map((r) => r.name)).toEqual(['produce_failures', 'fetch_failures', 'file_descriptors', 'broker_restarts', 'writes_throttled', 'slow_writes']);
    let produce = all[0];
    // The simulator makes brokers 2 and 6 fail at 25 %: the rule rings once the readings have come in.
    await expect.poll(async () => (await thresholdsOf(page, 'thresholds'))[0].state, { timeout: 120_000 }).toBe('crossed');
    await expect.poll(async () => (await thresholdsOf(page, 'thresholds'))[2].state, { timeout: 120_000 }).toBe('crossed');
    // The brokers 7 and 8 give no total of requests (and 3 is silent): the threshold is measured on fewer than all.
    produce = (await thresholdsOf(page, 'thresholds'))[0];
    expect(produce.measured).toBeGreaterThan(0);
    expect(produce.measured).toBeLessThan(produce.brokers);

    await page.goto('/c/thresholds/alerts?view=rules');
    await rulesTable(page);
    await expect(lane(page, 'shipped:file_descriptors')).toBeVisible();
    await pick(page, 'shipped:produce_failures');
    // A rule that rings says its threshold and its state on its lane, not a second time in the column.
    await expect(lane(page, 'shipped:produce_failures')).toContainText('10 %');
    await expect(lane(page, 'shipped:produce_failures')).toContainText('sonne');
    await expect(field(page, 'Brokers mesurés')).toHaveText(`${produce.measured} sur ${produce.brokers}`);
    await expect(detail(page).getByTestId('rules-text')).toContainText('TotalProduceRequestsPerSec');

    const before = await write(page, (v) => v);
    const saved = await savedVersions(page);
    try {
      await detail(page).getByTestId('rules-detail-tune').click();
      const panel = page.getByTestId('shipped-panel');
      await expect(panel).toHaveAttribute('data-kind', 'produce_failures');
      await expect(panel.getByTestId('shipped-help')).toContainText('TotalProduceRequestsPerSec');
      await expect(panel.getByTestId('shipped-help')).not.toContainText('redémarrage');
      await expect(panel.getByTestId('shipped-replay')).toBeVisible();
      await panel.getByTestId('shipped-value').fill('30');
      await panel.getByTestId('shipped-save').click();
      await expect.poll(async () => (await thresholdsOf(page, 'thresholds'))[0].value, { timeout: 30_000 }).toBeCloseTo(0.3, 6);
      expect(await savedVersions(page)).toBe(saved + 1);
      // 25 % no longer crosses 30 %: the problem ends, and the rule is calm.
      await expect.poll(async () => (await thresholdsOf(page, 'thresholds'))[0].state, { timeout: 30_000 }).toBe('calm');
      await expect(field(page, 'État')).toHaveText(/calme$/, { timeout: 30_000 });
      const section30 = await section(page);
      expect((section30.value?.shipped as { name: string; value?: number }[]).find((e) => e.name === 'produce_failures')?.value).toBeCloseTo(0.3, 6);
      // Restored to the default: the entry keeps nothing of the value.
      await page.getByTestId('shipped-reset').click();
      await expect.poll(async () => (await thresholdsOf(page, 'thresholds'))[0].value, { timeout: 30_000 }).toBeCloseTo(0.1, 6);
    } finally {
      await restore(page, before);
    }
  });

  test('the same view is read, not written, by a reader', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/thresholds/alerts?view=rules');
    await rulesTable(page);
    await pick(page, 'shipped:produce_failures');
    await detail(page).getByTestId('rules-detail-tune').click();
    await expect(page.getByTestId('shipped-panel')).toBeVisible();
    await expect(page.getByTestId('shipped-value')).toHaveCount(0);
    await expect(page.getByTestId('shipped-readonly')).toBeVisible();
  });
});

test.describe('événements, champs', () => {
  test('a rule on events opens in the editor, by families, with its sentence and what it keeps', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    await page.goto('/c/kafka4-replay/alerts?view=rules');
    await rulesTable(page);
    await pick(page, 'rule:topics-prod-recrees');
    await detail(page).getByTestId('rules-detail-edit').click();
    const editor = page.getByTestId('rule-editor');
    await expect(editor).toHaveAttribute('data-mode', 'edit');
    await expect(editor.getByTestId('rule-scope-events')).toHaveAttribute('aria-pressed', 'true');
    // A rule that exists keeps its kind: no other way to say what it is about.
    await expect(editor.getByTestId('rule-scope-topic')).toHaveCount(0);
    await expect(editor.getByTestId('rule-sentence')).toContainText('« Topic supprimé » ou « Topic créé »');
    await expect(editor.getByTestId('rule-sentence')).toContainText('^prod\\.');
    // The family that holds a type is open, the others are folded with their count.
    await expect(editor.getByTestId('event-family')).toHaveCount(1);
    await expect(editor.getByTestId('rule-type-topic_deleted')).toHaveAttribute('aria-pressed', 'true');
    await expect(editor.getByTestId('rule-type-topic_config_changed')).toHaveAttribute('aria-pressed', 'false');
    await expect(editor.getByTestId('event-more')).toContainText('Brokers et quorum (8), Partitions (8), Consumer groups (6), Collecte (4), Positions (3), Droits (2), Répertoires de logs (2), Connect (7), Schémas (4)');
    await editor.getByTestId('event-more').click();
    await expect(editor.getByTestId('event-family')).toHaveCount(10);
    // Taking a type out of the last family refuses the rule in the field, and the save.
    await editor.getByTestId('rule-type-topic_deleted').click();
    await editor.getByTestId('rule-type-topic_created').click();
    await expect(editor.locator('[data-testid="rule-field-error"][data-field="types"]')).toHaveText('Choisissez au moins un type d’événement.');
    await expect(editor.getByTestId('rule-save')).toBeDisabled();
    await expect(editor.getByTestId('rule-sentence')).toContainText('choisissez au moins un type d’événement');
    // A whole family at once; an expression that is not one is said at its field.
    await editor.locator('[data-testid="event-family"][data-family="acl"]').getByTestId('event-family-all').click();
    await expect(editor.getByTestId('rule-type-acl_added')).toHaveAttribute('aria-pressed', 'true');
    await expect(editor.getByTestId('rule-type-acl_removed')).toHaveAttribute('aria-pressed', 'true');
    await editor.getByTestId('rule-except').fill('(');
    await expect(editor.locator('[data-testid="rule-field-error"][data-field="objects"]')).toHaveText('Cette expression régulière n’est pas valide.');
    await editor.getByTestId('rule-except').fill('^prod\\.tmp-');
    await expect(editor.getByTestId('rule-save')).toBeEnabled();
    await expect(editor.getByTestId('rule-sentence')).toContainText('sauf ^prod\\.tmp-');
    // What will be written says the rule as `alerts.events` keeps it.
    await editor.getByTestId('rule-written-toggle').click();
    await expect(editor.getByTestId('rule-written')).toContainText('types: [acl_added, acl_removed]');
    await expect(editor.getByTestId('rule-written')).toContainText('except: "^prod\\\\.tmp-"');
  });

  test('a new rule starts on a measure, and becomes one on events with its name and clusters kept', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/offsets/alerts?view=rules&new=1');
    const editor = page.getByTestId('rule-editor');
    await editor.getByTestId('rule-name').fill('brokers-partis');
    await editor.getByTestId('rule-scope-events').click();
    await expect(editor.getByTestId('event-fields')).toBeVisible();
    await expect(editor.getByTestId('rule-name')).toHaveValue('brokers-partis');
    await expect(editor.getByTestId('rule-sentence')).toContainText('choisissez au moins un type d’événement');
    await expect(editor.getByTestId('rule-save')).toBeDisabled();
    await expect(editor.getByTestId('event-family')).toHaveCount(0);
    await editor.getByTestId('event-more').click();
    await editor.getByTestId('rule-type-broker_left').click();
    await expect(editor.getByTestId('rule-sentence')).toContainText('« Broker parti »');
    await expect(editor.getByTestId('rule-sentence')).toContainText('sur ce cluster');
    await expect(editor.getByTestId('rule-save')).toBeEnabled();
    // Back to a measure: the name is kept.
    await editor.getByTestId('rule-scope-topic').click();
    await expect(editor.getByTestId('rule-name')).toHaveValue('brokers-partis');
    await expect(editor.getByTestId('event-fields')).toHaveCount(0);
  });

  test('a rule on events has its editor for a reader too, read only, at its address', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/offsets/alerts?view=rules');
    await rulesTable(page);
    await pick(page, 'rule:machine-perdue');
    await expect(field(page, 'Événements')).not.toBeEmpty();
    await expect(detail(page).getByTestId('rules-detail-edit')).toHaveCount(0);
    await page.goto('/c/offsets/alerts?view=rules&edit=machine-perdue');
    await expect(page.getByTestId('rule-editor')).toHaveAttribute('data-mode', 'edit');
    await expect(page.getByTestId('rule-readonly')).toBeVisible();
    await expect(page.getByTestId('rule-save')).toHaveCount(0);
  });
});

test.describe('événements, enregistrer', () => {
  test('a rule on events is written from the editor, is in force without a restart, and is deleted from it', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    const before = await section(page);
    const saved = await savedVersions(page);
    try {
      await page.goto('/c/offsets/alerts?view=rules&new=1');
      const editor = page.getByTestId('rule-editor');
      await editor.getByTestId('rule-name').fill('brokers-partis');
      await editor.getByTestId('rule-scope-events').click();
      await editor.getByTestId('event-more').click();
      await editor.getByTestId('rule-type-broker_left').click();
      // The replay reads the journal kept, with its own words.
      await expect(editor.getByRole('heading', { name: /derniers jours du journal de offsets/ })).toBeVisible();
      await expect(editor.getByTestId('replay-noread')).toContainText('jamais le cluster');
      await editor.getByTestId('rule-save').click();
      await expect(editor.getByTestId('rule-saved')).toContainText('en vigueur sans redémarrage', { timeout: 30_000 });
      expect(await savedVersions(page)).toBe(saved + 1);
      // In force at once: the route of the rules lists it, with what the form wrote.
      const mine = (await rulesOf(page, 'offsets')).find((r) => r.name === 'brokers-partis') as ClusterEventRule;
      expect(mine).toMatchObject({ kind: 'event', types: ['broker_left'] });
      expect((await section(page)).text).toContain('brokers-partis');
      // And it comes back the same from its own editor.
      expect(formToEvent(eventToForm(eventSpecOfApi(mine)))).toEqual(eventSpecOfApi(mine));
      await editor.getByTestId('rule-delete').click();
      await editor.getByTestId('rule-delete-confirm').click();
      await expect(editor.getByTestId('rule-deleted')).toContainText('brokers-partis');
      await expect.poll(async () => (await rulesOf(page, 'offsets')).some((r) => r.name === 'brokers-partis'), { timeout: 30_000 }).toBe(false);
    } finally {
      await restore(page, before);
    }
    expect((await section(page)).text).toBe(before.text);
  });

  test('a name used by a rule on a measure is refused for a rule on events, at its field', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/thresholds/alerts?view=rules&new=1');
    const editor = page.getByTestId('rule-editor');
    await editor.getByTestId('rule-scope-events').click();
    await editor.getByTestId('rule-name').fill('cpu-hot');
    await editor.getByTestId('event-more').click();
    await editor.getByTestId('rule-type-broker_left').click();
    await expect(editor.locator('[data-testid="rule-field-error"][data-field="name"]')).toHaveText('Une autre règle porte déjà ce nom.');
    await expect(editor.getByTestId('rule-save')).toBeDisabled();
  });
});

test.describe('autre cluster et courbe', () => {
  test('a rule of every cluster is replayed on the cluster picked, and the curve of the most touched object is drawn', async ({ page }) => {
    test.setTimeout(300_000);
    await login(page, 'supa');
    await page.goto('/c/banc/alerts?view=rules&new=1');
    const editor = page.getByTestId('rule-editor');
    await editor.getByTestId('rule-scope-topic').click();
    await editor.getByTestId('rule-metric-topic.produced').click();
    await editor.getByTestId('rule-objects-match').click();
    await editor.getByTestId('rule-match').fill('^web\\.pages$');
    await editor.getByTestId('rule-value').fill('118');
    await editor.getByTestId('rule-name').fill('essai-autre-cluster');
    // A rule of this cluster alone is replayed here only; made for every cluster, the others of its scope are offered.
    await expect(editor.getByTestId('replay-cluster-pick')).toHaveCount(0);
    await editor.getByTestId('rule-clusters-all').click();
    await expect(editor.getByTestId('replay-cluster-pick')).toBeVisible();
    // More than six clusters on serve.sh: a choice in a list, as the figure says.
    await editor.getByTestId('replay-cluster-select').selectOption('kafka4-replay');
    await expect(editor.getByTestId('rule-replay').getByRole('heading', { name: /derniers jours de kafka4-replay/ })).toBeVisible();
    // The preset makes web.pages cross 118 msg/s near its daily peak: the replay says so, and draws the curve of that topic.
    await expect(editor.getByTestId('replay-verdict')).toContainText(/aurait sonné \d+ fois/, { timeout: 180_000 });
    await expect(editor.getByTestId('replay-cluster-note')).toContainText('Rejoué sur kafka4-replay');
    const top = editor.getByTestId('replay-top');
    await expect(top).toHaveAttribute('data-object', 'web.pages');
    const points = Number(await top.getAttribute('data-points'));
    expect(points).toBeGreaterThan(100);
    expect(points).toBeLessThanOrEqual(4320);
    await expect(top.getByTestId('replay-top-threshold')).toHaveCount(1);
    expect(await top.getByTestId('replay-top-zone').count()).toBeGreaterThan(0);
  });
});
