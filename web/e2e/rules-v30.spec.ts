import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { replayTable } from './exploitation-helpers';
import { bestScale, checkRule, durationText, formToRule, parseDuration, ruleToForm, scaledText, scalesOf, specOfApi, startFromGroup, startFromModel, unscaledText, writtenText, MODELS } from '../src/lib/ruleEdit';
import { alertStart } from '../src/lib/ruleLines';
import type { ClusterRule, RuleCatalog } from '../src/lib/api';

// The rules in the database and their editor (v30, lot D2a), by block: the round trip of the form is proved here
// on the rules of serve.sh; the screens come with the blocks of the steps that draw them.

// The section `alerts` as the settings keep it; the blocks that write put it back as they found it, so that the other specs read the same.
const section = async (page: Page) => (await page.request.get('/api/v1/settings/sections/alerts')).json() as Promise<{ text: string; base_version: number; value: Record<string, unknown> | null }>;
async function restore(page: Page, before: { text: string }) {
  const now = await section(page);
  if (now.text === before.text) return;
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const back = await page.request.put('/api/v1/settings/sections/alerts', {
    data: { base_version: now.base_version, text: before.text, comment: 'test: the section as it was' },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
  });
  expect(back.ok()).toBe(true);
}
const savedVersions = async (page: Page): Promise<number> => (await (await page.request.get('/api/v1/settings')).json()).saved;
const shippedOf = async (page: Page, cluster: string, kind: string) =>
  ((await (await page.request.get(`/api/v1/clusters/${cluster}/rules`)).json()).shipped as { kind: string; off_in: string[]; active: boolean }[]).find((r) => r.kind === kind)!;

// A shipped rule is a square of its family: the square opens the family on the right, its line there opens the rule.
async function openShipped(page: Page, kind: string) {
  await page.locator(`[data-testid="rules-square"][data-kind="${kind}"]`).click();
  await page.locator(`[data-testid="rules-family-rule"][data-kind="${kind}"] button`).click();
  await expect(page.getByTestId('rules-detail')).toBeVisible();
}
/** Opens the settings of a shipped rule, under its detail. */
async function tuneShipped(page: Page, kind: string) {
  await openShipped(page, kind);
  await page.getByTestId('rules-detail-tune').click();
}
// A rule of the cluster is a line: the ones past the first are folded.
async function openRule(page: Page, name: string) {
  const line = page.locator(`[data-testid="rules-lane"][data-id="rule:${name}"]`);
  await page.getByTestId('rules-lane').first().waitFor();
  if (!(await line.count())) await page.getByTestId('rules-more-mine').click();
  await line.locator('[role="button"]').click();
}

test.describe('aller-retour', () => {
  test('every rule of serve.sh comes back the same from the form', async ({ page }) => {
    await login(page, 'supa');
    let seen = 0;
    for (const cluster of ['thresholds', 'kafka4-replay']) {
      const view = await (await page.request.get(`/api/v1/clusters/${cluster}/rules`)).json();
      for (const r of (view.items as ClusterRule[]).filter((x) => x.kind !== 'event')) {
        const spec = specOfApi(r);
        expect(formToRule(ruleToForm(spec)), r.name).toEqual(spec);
        seen++;
      }
    }
    expect(seen).toBeGreaterThanOrEqual(12);
  });

  test('what the form does not know is kept, as written', async () => {
    const spec = { name: 'x-1', metric: 'broker.process_cpu', op: '>', value: 0.4, for: '90m', brokers: [1, 4], future_key: { a: [1, 2] }, note: 'kept' };
    const back = formToRule(ruleToForm(spec));
    expect(back).toEqual(spec);
    expect(back.for).toBe('90m');
    expect(back.brokers).toEqual([1, 4]);
    expect(Object.keys(back).slice(-2)).toEqual(['future_key', 'note']);
    // A duration out of the blocks, a field left empty: nothing invented, nothing lost.
    expect(formToRule(ruleToForm({ name: 'y', metric: 'topic.bytes', op: '>', value: 1, for: '1m' }))).toEqual({ name: 'y', metric: 'topic.bytes', op: '>', value: 1, for: '1m' });
    expect(durationText(5_400_000)).toBe('90m');
    expect(durationText(86_400_000)).toBe('24h');
    expect(parseDuration('1h30m')).toBe(5_400_000);
    expect(parseDuration('ten')).toBeUndefined();
  });

  test('the section of the settings gives the same rules back, and the checks follow the server', async ({ page }) => {
    await login(page, 'supa');
    const section = await (await page.request.get('/api/v1/settings/sections/alerts')).json();
    const rules = ((section.value as { rules?: Record<string, unknown>[] } | null)?.rules ?? []) as never[];
    expect(rules.length).toBeGreaterThan(0);
    for (const r of rules) expect(formToRule(ruleToForm(r)), JSON.stringify(r)).toEqual(r);
    const catalog = (await (await page.request.get('/api/v1/rules/catalog')).json()) as RuleCatalog;
    const ok = ruleToForm({ name: 'ok-1', metric: 'group.lag_seconds', op: '>', value: 600, for: '10m' });
    expect(checkRule(ok, catalog, [])).toEqual([]);
    const codes = (patch: Partial<typeof ok>, others: string[] = []) => checkRule({ ...ok, ...patch }, catalog, others).map((p) => `${p.field}:${p.code}`);
    expect(codes({ name: 'Mauvais nom' })).toEqual(['name:bad_name']);
    expect(codes({}, ['ok-1'])).toEqual(['name:duplicate_name']);
    expect(codes({ metric: 'group.nope' })).toEqual(['metric:unknown_metric']);
    expect(codes({ floor: '5' })).toEqual(['floor:floor_needs_vs']);
    expect(codes({ match: '(open' })).toEqual(['match:bad_pattern']);
    expect(codes({ forText: 'dix' })).toEqual(['for:bad_duration']);
    expect(codes({ offIn: ['staging'] })).toEqual(['off_in:unknown_environment']);
    expect(codes({ metric: 'host.net_receive_bytes', vs: '1h' })).toContain('vs:vs_without_series');
    expect(codes({ metric: 'broker.process_cpu', match: '^1' })).toEqual(['match:match_for_broker']);
    // What the server says of the same rules.
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const refused = await page.request.post('/api/v1/clusters/banc/rules/replay', {
      data: { metric: 'topic.bytes', op: '>', value: 1, match: '(open' },
      headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
    });
    expect(refused.status()).toBe(400);
    expect(await refused.json()).toMatchObject({ code: 'invalid_rule', field: 'match', field_code: 'bad_pattern' });
  });

  test('a threshold is typed in the unit that suits it, and the rule keeps its own', async () => {
    const seconds = scalesOf('seconds')!;
    expect(seconds.map((s) => s.key)).toEqual(['s', 'min', 'h']);
    expect(bestScale(seconds, '300').key).toBe('min');
    expect(bestScale(seconds, '7200').key).toBe('h');
    expect(bestScale(seconds, '90').key).toBe('s');
    expect(bestScale(seconds, '').key).toBe('s');
    expect(scaledText('300', 60)).toBe('5');
    expect(unscaledText('5', 60)).toBe('300');
    expect(unscaledText('1,5', 60)).toBe('90');
    expect(unscaledText('0.1', 60)).toBe('6');
    expect(unscaledText('x', 60)).toBe('x');
    expect(scalesOf('bytes/s')!.map((s) => s.key)).toEqual(['B', 'KiB', 'MiB', 'GiB']);
    expect(scalesOf('ratio')).toBeNull();
  });

  test('"Alert here" takes the object of a curve apart: the broker by its number, the machine and its mount point by their name', async () => {
    expect(alertStart('broker_metric', '3|process_cpu', 'process_cpu')).toEqual({ metric: 'broker.process_cpu', scope: 'broker', object: '3' });
    expect(alertStart('host_metric', 'kafka-b|cpu_busy|', 'cpu_busy')).toEqual({ metric: 'host.cpu_busy', scope: 'host', object: 'kafka-b' });
    expect(alertStart('host_metric', 'kafka-b|fs_used_ratio|/data/broker-5', 'fs_used_ratio@/data/broker-5')).toEqual({ metric: 'host.fs_used_ratio', scope: 'host', object: 'kafka-b:/data/broker-5' });
    expect(alertStart('group_behind', 'billing', undefined)).toEqual({ metric: 'group.lag_seconds', scope: 'group', object: 'billing' });
    // What cannot be said is not offered: a network (the rules read the sum of the interfaces), a key that is not of the curve, a mount point lost.
    expect(alertStart('host_metric', 'kafka-b|net_receive_bytes|eth0', 'net_receive_bytes@eth0')).toBeNull();
    expect(alertStart('broker_metric', 'kafka|process_cpu', 'process_cpu')).toBeNull();
    expect(alertStart('broker_metric', '3|bytes_in', 'process_cpu')).toBeNull();
    expect(alertStart('host_metric', 'kafka-b|fs_used_ratio|', 'fs_used_ratio')).toBeNull();
    expect(alertStart('host_metric', 'a|b|c|d', 'cpu_busy')).toBeNull();
  });

  test('the starts give a form to complete, and the text says what will be written', async () => {
    const g = startFromGroup('click.stream');
    // 15 minutes of delay during 10 minutes, whatever the delay of the group.
    expect(g).toMatchObject({ metric: 'group.lag_seconds', value: '900', match: '^click\\.stream$', forText: '10m' });
    for (const m of MODELS) {
      const f = startFromModel(m);
      expect(f.name).toMatch(/^[a-z0-9-]+$/);
      expect(formToRule(ruleToForm(formToRule(f)))).toEqual(formToRule(f));
    }
    expect(writtenText({ name: 'a', metric: 'topic.produced', op: '<', value: -50, vs: '1d', for: '10m', match: '^prod\\.', off_in: ['development'] })).toBe(
      ['- name: a', '  metric: topic.produced', '  op: "<"', '  value: -50', '  vs: 1d', '  for: 10m', '  match: "^prod\\\\."', '  off_in: [development]'].join('\n'),
    );
  });
});

test.describe('livrés', () => {
  test('the zone of the shipped problems says where each is followed, here ringed, and folds the quiet ones', async ({ page }) => {
    await login(page, 'supa');
    const view = await (await page.request.get('/api/v1/clusters/banc/rules')).json();
    // 61 problems (46, the 2 of B3b and the 3 of E3b, future_timestamp of C3b, the 3 of E4, eager_rebalances of R34 B21, group_member_lagging of the 0.54, group_late, network_threads_saturated of the 0.61) and, since the v31 (lot D2b), the 6 shipped thresholds (3, broker_restarts of A2b, and the two of the writes of the 0.61) that the route lists with them.
    expect(view.shipped).toHaveLength(67);
    expect(view.environment).toBe('production');
    await page.goto('/c/banc/alerts?view=rules');
    const squares = page.getByTestId('rules-square');
    await expect(page.getByTestId('rules-families').locator('h3')).toHaveText('Les 67 livrées');
    // The figures count the problems: all of them, and those that do not alert here, left out by alerts.exclude or cut.
    const active = view.shipped.filter((r: { active: boolean }) => r.active).length;
    await expect(page.getByTestId('rules-top-shipped')).toContainText('67 livrées');
    await expect(page.getByTestId('rules-top-muted')).toContainText(`${67 - active} n’alertent pas`);
    // The lines keep the shipped rules that ring; the families hold all of them.
    await expect(squares).toHaveCount(67);
    await expect(page.locator('[data-testid="rules-square"][data-tone="off"], [data-testid="rules-square"][data-tone="hot"]')).toHaveCount(67 - active);
    expect(await page.locator('[data-testid="rules-lane"][data-id^="shipped:"]').count()).toBeLessThan(67);
    // Each family says how many of its rules alerts.exclude leaves out.
    const excluded = (view.shipped as { kind: string; family: string; excluded: boolean }[]).filter((r) => r.excluded);
    expect(excluded.length).toBeGreaterThan(0);
    for (const family of new Set(excluded.map((r) => r.family))) {
      await page.locator(`[data-testid="rules-family"][data-id="${family}"]`).click();
      const n = excluded.filter((r) => r.family === family).length;
      await expect(page.getByTestId('rules-family-detail')).toContainText(`${n} écartée${n > 1 ? 's' : ''} au démarrage`);
    }
    // The group emptied is shipped cut everywhere.
    await openShipped(page, 'group_emptied');
    const detail = page.getByTestId('rules-detail');
    await expect(detail).toContainText('n’alerte pas');
    await expect(detail.locator('[data-env]')).toHaveCount(7);
    await expect(detail.locator('[data-env][data-on="true"]')).toHaveCount(0);
    await expect(detail).toContainText('c’est pourquoi il est livré coupé, à activer là où aucun consumer group ne tourne par lots');
    // Updating without any setting: it is not made, so it is not on the overview of the cluster; the detail says why it is shipped cut.
    await expect(detail).toContainText('sonne donc à chaque fin de traitement par lots');
    const overview = await (await page.request.get('/api/v1/clusters/banc/issues')).json();
    expect((overview.items as { kind: string }[]).some((i) => i.kind === 'group_emptied')).toBe(false);
    // The environment of the cluster is ringed on a rule that is followed.
    await openShipped(page, 'broker_lost');
    await expect(detail.locator('[data-env="production"]')).toHaveAttribute('title', /l’environnement de ce cluster/);
    await expect(detail.locator('[data-env="development"]')).toHaveAttribute('data-on', 'true');
    // What alerts.exclude leaves out says so and sends to the settings.
    await openShipped(page, excluded[0].kind);
    await expect(detail).toContainText('Écartée des alertes au démarrage.');
    await expect(detail.getByRole('link', { name: 'Réglages des alertes' })).toHaveAttribute('href', /\/settings\?section=alerts/);
    // Three problems cannot be cut.
    await tuneShipped(page, 'collection_failed');
    await expect(page.getByTestId('shipped-fixed')).toContainText('ne se coupe pas');
  });

  test('a reader sees the zone too, and on a cluster of development the environment ringed is that one', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/demo/alerts?view=rules');
    await expect(page.getByTestId('rules-families')).toBeVisible();
    await openShipped(page, 'broker_lost');
    const detail = page.getByTestId('rules-detail');
    await expect(detail.locator('[data-env="development"]')).toHaveAttribute('title', /l’environnement de ce cluster/);
    await expect(detail.locator('[data-env="production"]')).not.toHaveAttribute('title', /l’environnement de ce cluster/);
  });
});

test.describe('livré réglé', () => {
  test.describe.configure({ mode: 'serial', timeout: 120_000 });

  test('a super administrator cuts a shipped problem in an environment, it is in force at once, and the default comes back', async ({ page }) => {
    await login(page, 'supa');
    const before = await section(page);
    const versions = await savedVersions(page);
    try {
      expect((await shippedOf(page, 'demo', 'retention_risk')).active).toBe(true);
      await page.goto('/c/banc/alerts?view=rules');
      await tuneShipped(page, 'retention_risk');
      const panel = page.getByTestId('shipped-panel');
      await expect(panel).toBeVisible();
      await expect(panel.getByTestId('shipped-save')).toBeDisabled();
      await expect(panel.getByTestId('shipped-reset')).toBeDisabled();
      await panel.getByTestId('shipped-env-pick-development').click();
      await panel.getByTestId('shipped-save').click();
      await expect(panel.getByTestId('rule-saved')).toContainText('en vigueur sans redémarrage');
      await expect(panel.getByTestId('rule-saved-scope')).toContainText('toute la section alerts');
      // Read by the route at once, without a restart: cut in development (the cluster `demo`), still followed in production.
      expect((await shippedOf(page, 'demo', 'retention_risk')).off_in).toEqual(['development']);
      expect((await shippedOf(page, 'demo', 'retention_risk')).active).toBe(false);
      expect((await shippedOf(page, 'banc', 'retention_risk')).active).toBe(true);
      expect(await savedVersions(page)).toBe(versions + 1);
      await expect(panel.getByTestId('shipped-reset')).toBeEnabled();
      await panel.getByTestId('shipped-reset').click();
      await expect(panel.getByTestId('rule-saved')).toBeVisible();
      expect((await shippedOf(page, 'demo', 'retention_risk')).active).toBe(true);
      // The entry of the problem is gone (the section keeps the entries of the shipped thresholds that serve.sh sets since the v31).
      expect(((await section(page)).value?.shipped as { name: string }[] | undefined)?.find((e) => e.name === 'retention_risk')).toBeUndefined();
    } finally {
      await restore(page, before);
    }
  });

  test('a problem shipped cut is switched on in one environment, and a reader sees the panel without a way to write', async ({ page }) => {
    await login(page, 'supa');
    const before = await section(page);
    try {
      await page.goto('/c/banc/alerts?view=rules');
      await tuneShipped(page, 'group_emptied');
      const panel = page.getByTestId('shipped-panel');
      await expect(panel.locator('[aria-pressed="true"]')).toHaveCount(0);
      await panel.getByTestId('shipped-env-pick-production').click();
      await panel.getByTestId('shipped-save').click();
      await expect(panel.getByTestId('rule-saved')).toBeVisible();
      const entry = ((await section(page)).value?.shipped as { name: string; off_in: string[] }[]).find((e) => e.name === 'group_emptied')!;
      expect(entry.off_in).not.toContain('production');
      expect(entry.off_in).toContain('development');
      expect((await shippedOf(page, 'banc', 'group_emptied')).active).toBe(true);
      expect((await shippedOf(page, 'demo', 'group_emptied')).active).toBe(false);
      // A problem that cannot be cut has nothing to set.
      await panel.getByTestId('shipped-close').click();
      await tuneShipped(page, 'collection_failed');
      await expect(page.getByTestId('shipped-fixed')).toBeVisible();
    } finally {
      await restore(page, before);
    }
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/banc/alerts?view=rules');
    await tuneShipped(page, 'retention_risk');
    await expect(page.getByTestId('shipped-readonly')).toBeVisible();
    await expect(page.getByTestId('shipped-save')).toHaveCount(0);
  });
});

test.describe('éditeur, champs', () => {
  test('the fields follow the choices, the sentence and the written text with them', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
    const ed = page.getByTestId('rule-editor');
    await expect(ed).toBeVisible();
    await expect(page.getByTestId('rule-sentence')).toContainText('Retard du consumer group en temps');
    await expect(page.getByTestId('rule-sentence')).toContainText('pendant 10 min');
    await expect(page.getByTestId('rule-sentence')).toContainText('sur ce cluster');
    await expect(page.getByTestId('rule-name')).toHaveValue('retard-groupe');
    // The scope changes the measures offered; a topic can be compared with an earlier time, and says its floor.
    await page.getByTestId('rule-scope-topic').click();
    await expect(page.getByTestId('rule-metric-topic.produced')).toBeVisible();
    await expect(page.getByTestId('rule-metric-group.lag_seconds')).toHaveCount(0);
    await page.getByTestId('rule-vs-1d').click();
    await expect(page.getByTestId('rule-floor')).toBeVisible();
    await page.getByTestId('rule-op-<').click();
    await page.getByTestId('rule-value').fill('-50');
    await page.getByTestId('rule-floor').fill('10');
    await page.getByTestId('rule-objects-match').click();
    await page.getByTestId('rule-match').fill('^orders\\.');
    await page.getByTestId('rule-except').fill('-test$');
    await page.getByTestId('rule-for-other').click();
    await page.getByTestId('rule-for-text').fill('90m');
    await page.getByTestId('rule-severity-severe').click();
    await page.getByTestId('rule-clusters-all').click();
    await page.getByTestId('rule-env-development').click();
    await page.getByTestId('rule-name').fill('chute-orders');
    await expect(page.getByTestId('rule-sentence')).toContainText('a chuté de plus de 50 % par rapport à hier');
    await expect(page.getByTestId('rule-sentence')).toContainText('sur tous les clusters');
    await expect(page.getByTestId('rule-sentence')).toContainText('gravité à traiter');
    await page.getByTestId('rule-written-toggle').click();
    await expect(page.getByTestId('rule-written')).toHaveText(
      ['- name: chute-orders', '  metric: topic.produced', '  vs: 1d', '  op: "<"', '  value: -50', '  floor: 10', '  for: 90m', '  severity: severe', '  match: "^orders\\\\."', '  except: "-test$"', '  off_in: [development]'].join('\n'),
    );
    await expect(page.getByTestId('rule-field-error')).toHaveCount(0);
  });

  test('a field that is wrong says so in clear words, and brokers are chosen by number', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/banc/alerts?view=rules&new=1&model=disk');
    await page.getByTestId('rule-name').fill('Mauvais nom');
    await expect(page.getByTestId('rule-field-error').first()).toHaveText('Le nom ne prend que des minuscules sans accent, des chiffres et des tirets.');
    await page.getByTestId('rule-name').fill('disque-b');
    await page.getByTestId('rule-for-other').click();
    await page.getByTestId('rule-for-text').fill('dix');
    await expect(page.getByTestId('rule-field-error').first()).toContainText('Cette durée n’est pas lisible');
    await page.getByTestId('rule-for-15m').click();
    await expect(page.getByTestId('rule-field-error')).toHaveCount(0);
    // The scope Machine can name the machines by their brokers, one block each.
    await page.getByTestId('rule-objects-brokers').click();
    await page.getByTestId('rule-broker-5').click();
    await page.getByTestId('rule-broker-6').click();
    await page.getByTestId('rule-written-toggle').click();
    await expect(page.getByTestId('rule-written')).toContainText('brokers: [5, 6]');
    await page.getByTestId('rule-broker-5').click();
    await expect(page.getByTestId('rule-written')).toContainText('brokers: [6]');
  });

  test('the brokers are blocks, one for each of the cluster, and a broker it has not is kept and said unknown here', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/banc/alerts?view=rules&new=1&metric=broker.process_cpu&scope=broker&object=99&value=0.9');
    await expect(page.getByTestId('rule-objects-brokers')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-broker-1')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('rule-broker-12')).toBeVisible();
    await expect(page.getByTestId('rule-broker-99')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-broker-99')).toContainText('inconnu ici');
    await page.getByTestId('rule-broker-3').click();
    await page.getByTestId('rule-written-toggle').click();
    await expect(page.getByTestId('rule-written')).toContainText('brokers: [3, 99]');
    // The scope Machine says a mount point in its match.
    await page.getByTestId('rule-scope-host').click();
    await page.getByTestId('rule-metric-host.fs_used_ratio').click();
    await page.getByTestId('rule-objects-match').click();
    await expect(page.getByTestId('rule-match')).toBeVisible();
  });

  test('the threshold of a duration is typed in s, min or h, and every unit is in words', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
    await expect(page.getByTestId('rule-value')).toHaveValue('5');
    await expect(page.getByTestId('rule-unit-min')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-sentence')).toContainText('en temps > 5 min');
    await page.getByTestId('rule-unit-h').click();
    await expect(page.getByTestId('rule-value')).toHaveValue('5');
    await expect(page.getByTestId('rule-sentence')).toContainText(/en temps > 5 h/);
    await page.getByTestId('rule-unit-s').click();
    await page.getByTestId('rule-value').fill('90');
    await expect(page.getByTestId('rule-sentence')).toContainText('en temps > 1 min');
    await page.getByTestId('rule-written-toggle').click();
    await expect(page.getByTestId('rule-written')).toContainText('value: 90');
    await page.getByTestId('rule-unit-min').click();
    await page.getByTestId('rule-value').fill('1,5');
    await expect(page.getByTestId('rule-written')).toContainText('value: 90');
    // The units of the other measures are translated: no word of the server's English on the blocks.
    await page.getByTestId('rule-scope-broker').click();
    await expect(page.getByTestId('rule-metric-broker.produce_failed')).toContainText('requêtes/s');
    await expect(page.getByTestId('rule-metric-broker.heap_used_bytes')).toContainText('octets');
    await expect(page.getByTestId('rule-metric-broker.isr_shrinks')).toContainText('événements/s');
    await page.getByTestId('rule-metric-broker.heap_used_bytes').click();
    await expect(page.getByTestId('rule-unit-GiB')).toContainText('Gio');
    await page.getByTestId('rule-metric-broker.produce_failed').click();
    await expect(page.getByTestId('rule-field-threshold')).toContainText('en requêtes/s');
    await expect(page.getByTestId('rule-field-threshold')).not.toContainText('requests');
  });

  test('a rule that exists is read as it is written, and a reader can look but not change', async ({ page }) => {
    await login(page, 'supa');
    const rule = ((await section(page)).value?.rules as Record<string, unknown>[]).find((r) => r.name === 'late-click')!;
    await page.goto('/c/thresholds/alerts?view=rules&edit=late-click');
    await expect(page.getByTestId('rule-name')).toHaveValue('late-click');
    await expect(page.getByTestId('rule-match')).toHaveValue('^click');
    await page.getByTestId('rule-written-toggle').click();
    // The settings give their keys in alphabetical order, the form writes them in the order of the reference: the same rule, in the order of the form.
    await expect(page.getByTestId('rule-written')).toHaveText(writtenText(formToRule(ruleToForm(rule as never))));
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/thresholds/alerts?view=rules&edit=late-click');
    await expect(page.getByTestId('rule-readonly')).toBeVisible();
    await expect(page.getByTestId('rule-name')).toBeDisabled();
    await expect(page.getByTestId('rule-sentence')).toContainText('Retard du consumer group en temps');
  });
});

test.describe('éditeur, ouverture', () => {
  test('a line of the table opens the editor, the button of the empty state opens a new one', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/banc/alerts?view=rules');
    await expect(page.getByTestId('rules-empty')).toContainText('Aucune règle à vous.');
    await page.getByTestId('rules-empty-new').click();
    await expect(page).toHaveURL(/new=1/);
    await expect(page.getByTestId('rule-editor')).toHaveAttribute('data-mode', 'new');
    await page.getByTestId('rule-back').click();
    await expect(page.getByTestId('rules-empty')).toBeVisible();
    await page.goto('/c/thresholds/alerts?view=rules');
    await openRule(page, 'late-click');
    await page.getByTestId('rules-detail-edit').click();
    await expect(page).toHaveURL(/edit=late-click/);
    await expect(page.getByTestId('rule-editor')).toHaveAttribute('data-mode', 'edit');
    await page.getByTestId('rule-back').click();
    await expect(page.getByTestId('rules-board')).toBeVisible();
    await page.getByTestId('rules-new').click();
    await expect(page).toHaveURL(/new=1/);
  });

  test('a start from a group fills the form, and a reader has no button to create', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/thresholds/alerts?view=rules&new=1&group=click.stream');
    await expect(page.getByTestId('rule-from')).toHaveText('depuis le consumer group click.stream');
    await expect(page.getByTestId('rule-name')).toHaveValue('retard-click-stream');
    // 900 s whatever the delay: shown as 15, in the block min.
    await expect(page.getByTestId('rule-value')).toHaveValue('15');
    await expect(page.getByTestId('rule-unit-min')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-objects-one')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-one')).toHaveValue('click.stream');
    await page.goto('/c/thresholds/alerts?view=rules&new=1&metric=topic.bytes&scope=topic&object=orders&value=2000000000');
    await expect(page.getByTestId('rule-from')).toHaveText('depuis la courbe topic.bytes de orders');
    await expect(page.getByTestId('rule-one')).toHaveValue('orders');
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/thresholds/alerts?view=rules');
    await expect(page.getByTestId('rules-new')).toHaveCount(0);
  });
});

test.describe('rejeu, états', () => {
  test('a draft like web-bruyant would have rung, and says on which topic and when', async ({ page }) => {
    test.setTimeout(300_000);
    await login(page, 'supa');
    await expect
      .poll(async () => ((await (await page.request.get('/api/v1/clusters/kafka4-replay/rules')).json()).items as { name: string; replay?: { state: string; from?: number; to?: number } }[]).find((r) => r.name === 'chute-production')?.replay?.state, {
        timeout: 240_000,
        intervals: [2000],
      })
      .toBe('ok');
    await page.goto('/c/kafka4-replay/alerts?view=rules&new=1&model=peak');
    await page.getByTestId('rule-vs-value').click();
    await page.getByTestId('rule-value').fill('118');
    await page.getByTestId('rule-objects-match').click();
    await page.getByTestId('rule-match').fill('^web\\.pages$');
    await page.getByTestId('rule-for-at').click();
    await expect(page.getByTestId('rule-replay')).toHaveAttribute('data-state', 'ok', { timeout: 120_000 });
    await expect(page.getByTestId('replay-verdict')).toContainText('aurait sonné');
    await expect(page.getByTestId('replay-bars').locator('i')).toHaveCount(15);
    await replayTable(page);
    await expect(page.getByTestId('replay-objects')).toContainText('web.pages');
    // A threshold that cannot be crossed says so, and a measure that keeps no series cannot be replayed.
    await page.getByTestId('rule-value').fill('1000000000000');
    await expect(page.getByTestId('replay-verdict')).toContainText('N’aurait jamais sonné');
    await page.getByTestId('rule-scope-host').click();
    await page.getByTestId('rule-metric-host.net_receive_bytes').click();
    await page.getByTestId('rule-value').fill('1000000000');
    await expect(page.getByTestId('rule-replay')).toHaveAttribute('data-state', 'unreplayable', { timeout: 60_000 });
    // A rule that does not hold together is not asked for: the replay waits for the fields.
    await page.getByTestId('rule-value').fill('');
    await expect(page.getByTestId('rule-replay')).toHaveAttribute('data-state', 'invalid');
  });

  test('a long wait, a full queue and a failed computation are said, and the save stays possible', async ({ page }) => {
    await login(page, 'supa');
    await page.clock.install();
    let mode: 'pending' | 'busy' | 'failed' = 'pending';
    await page.route('**/rules/replay', async (route) => {
      if (mode === 'busy') return route.fulfill({ status: 429, contentType: 'application/json', body: JSON.stringify({ code: 'busy', error: 'busy' }) });
      const body = mode === 'failed' ? { state: 'failed', reason: 'timeout' } : { state: 'pending' };
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
    const replay = page.getByTestId('rule-replay');
    await page.clock.fastForward(1000);
    await expect(replay).toHaveAttribute('data-state', 'pending');
    await expect(page.getByTestId('replay-note')).toContainText('Calcul en cours sur l’historique de banc');
    await page.clock.fastForward(61_000);
    await expect(replay).toHaveAttribute('data-state', 'long');
    await expect(page.getByTestId('replay-note')).toContainText('Le calcul est long');
    mode = 'busy';
    await page.getByTestId('rule-value').fill('301');
    await page.clock.fastForward(1000);
    await expect(replay).toHaveAttribute('data-state', 'busy');
    await expect(page.getByTestId('replay-note')).toContainText('Les calculs de ce cluster sont tous pris');
    mode = 'failed';
    await page.getByTestId('rule-value').fill('302');
    await page.clock.fastForward(1000);
    await expect(replay).toHaveAttribute('data-state', 'failed');
    await expect(page.getByTestId('replay-note')).toContainText('il a dépassé la durée permise (10 min)');
  });
});

test.describe('rejeu, mots du serveur et cluster muet', () => {
  test('a computation that cannot be asked for is said in words, never in the English of the server', async ({ page }) => {
    await login(page, 'supa');
    await page.route('**/rules/replay', async (route) => route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ code: 'internal', error: 'raw english boom' }) }));
    await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
    await expect(page.getByTestId('rule-replay')).toHaveAttribute('data-state', 'error');
    await expect(page.getByTestId('replay-note')).toContainText('Le rejeu n’a pas pu être demandé : une erreur de Koncierge.');
    await expect(page.getByTestId('replay-note')).not.toContainText('boom');
  });

  test('a cluster that no longer answers says since when, and that the replay is of the history kept up to then', async ({ page }) => {
    await login(page, 'supa');
    const silent = Date.now() - 3_600_000;
    await page.route(/\/api\/v1\/clusters\/banc\/rules(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      await route.fulfill({ response: res, json: { ...(await res.json()), silent_since: silent } });
    });
    await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
    await expect(page.getByTestId('rule-silent')).toContainText('banc ne répond plus depuis');
    await expect(page.getByTestId('rule-silent')).toContainText('l’historique gardé jusqu’à');
    await page.unroute(/\/api\/v1\/clusters\/banc\/rules(\?.*)?$/);
    await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
    await expect(page.getByTestId('rule-editor')).toBeVisible();
    await expect(page.getByTestId('rule-silent')).toHaveCount(0);
  });
});

test.describe('enregistrer', () => {
  test.describe.configure({ mode: 'serial', timeout: 120_000 });

  test('a rule is created, in force without a restart, changed and deleted; the section comes back as it was', async ({ page }) => {
    await login(page, 'supa');
    const before = await section(page);
    const versions = await savedVersions(page);
    try {
      await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
      await page.getByTestId('rule-name').fill('test-d2a-retard');
      await page.getByTestId('rule-save').click();
      await expect(page.getByTestId('rule-saved')).toContainText('en vigueur sans redémarrage');
      await expect(page.getByTestId('rule-saved-diff')).toHaveAttribute('href', /view=versions&version=\d+/);
      await expect(page.getByTestId('rule-saved-scope')).toContainText('toute la section alerts');
      expect(await savedVersions(page)).toBe(versions + 1);
      const rules = async () => ((await (await page.request.get('/api/v1/clusters/banc/rules')).json()).items as { name: string; value: number; clusters?: string[] }[]) ?? [];
      const made = (await rules()).find((r) => r.name === 'test-d2a-retard')!;
      expect(made).toMatchObject({ value: 300, clusters: ['banc'] });
      // The same editor now changes it.
      await expect(page.getByTestId('rule-editor')).toHaveAttribute('data-mode', 'edit');
      await page.getByTestId('rule-value').fill('7'); // 7 min: the duration is typed in the unit it is shown in
      await page.getByTestId('rule-save').click();
      await expect(page.getByTestId('rule-saved')).toContainText('en vigueur');
      expect((await rules()).find((r) => r.name === 'test-d2a-retard')!.value).toBe(420);
      expect(await savedVersions(page)).toBe(versions + 2);
      // Back at the table, the line is there; deleting asks first.
      await page.getByTestId('rule-back').click();
      await openRule(page, 'test-d2a-retard');
      await page.getByTestId('rules-detail-edit').click();
      await page.getByTestId('rule-delete').click();
      await expect(page.getByTestId('rule-delete-ask')).toContainText('sans aucun message');
      await page.getByTestId('rule-delete-confirm').click();
      await expect(page.getByTestId('rule-deleted')).toBeVisible();
      expect((await rules()).some((r) => r.name === 'test-d2a-retard')).toBe(false);
      expect((await section(page)).value).toEqual(before.value);
    } finally {
      await restore(page, before);
    }
  });
});

test.describe('refus', () => {
  test.describe.configure({ mode: 'serial', timeout: 120_000 });

  test('what the server refuses is said at its field, and someone who saved meanwhile is a conflict that keeps the typing', async ({ page }) => {
    await login(page, 'supa');
    const before = await section(page);
    try {
      await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
      await page.getByTestId('rule-name').fill('test-d2a-refus');
      // A pattern that a browser reads and the server does not (a look-ahead): the form lets it through, the server says where.
      await page.getByTestId('rule-objects-match').click();
      await page.getByTestId('rule-match').fill('(?=a)b');
      await page.getByTestId('rule-save').click();
      await expect(page.getByTestId('rule-refused')).toContainText('La règle est refusée : Cette expression régulière n’est pas valide.');
      await expect(page.locator('[data-testid="rule-field-error"][data-field="objects"]').first()).toContainText('Cette expression régulière n’est pas valide.');
      await page.getByTestId('rule-match').fill('^click');
      // Someone saves meanwhile.
      const now = await section(page);
      const { csrf } = await (await page.request.get('/api/v1/session')).json();
      const other = await page.request.put('/api/v1/settings/sections/alerts', {
        data: { base_version: now.base_version, value: { ...now.value, shipped: [{ name: 'group_emptied', off_in: ['development'] }] }, comment: 'test: someone else' },
        headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
      });
      expect(other.ok()).toBe(true);
      await page.getByTestId('rule-save').click();
      await expect(page.getByTestId('rule-outcome')).toHaveAttribute('data-kind', 'conflict');
      await expect(page.getByTestId('rule-outcome')).toContainText('Quelqu’un a enregistré entre-temps');
      await expect(page.getByTestId('rule-conflict-diff')).toHaveAttribute('href', /\/settings\?.*view=versions&version=\d+/);
      await expect(page.getByTestId('rule-name')).toHaveValue('test-d2a-refus');
      await page.getByTestId('rule-take').click();
      await expect(page.getByTestId('rule-outcome')).toHaveCount(0);
      await page.getByTestId('rule-save').click();
      await expect(page.getByTestId('rule-saved')).toBeVisible();
      expect(((await section(page)).value?.shipped as unknown[]).length).toBe(1);
    } finally {
      await restore(page, before);
    }
  });

  test('a version written that could not be put in force is said in words, without the English of the server', async ({ page }) => {
    await login(page, 'supa');
    await page.route('**/api/v1/settings/sections/alerts', async (route) => {
      if (route.request().method() !== 'PUT') return route.continue();
      return route.fulfill({ json: { status: 'saved', applies: 'failed', apply_error: 'boom english: rules did not compile', version: { id: 987 } } });
    });
    await page.goto('/c/banc/alerts?view=rules&new=1&model=lag');
    await page.getByTestId('rule-name').fill('test-d2a-non-appliquee');
    await page.getByTestId('rule-save').click();
    await expect(page.getByTestId('rule-outcome')).toHaveAttribute('data-kind', 'not_applied');
    await expect(page.getByTestId('rule-outcome')).toContainText('Enregistré (version 987) mais pas mis en vigueur');
    await expect(page.getByTestId('rule-outcome')).not.toContainText('boom');
  });

  test('a reader or an administrator cannot write, a section kept by the file says so', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/thresholds/alerts?view=rules&edit=late-click');
    await expect(page.getByTestId('rule-save')).toHaveCount(0);
    await expect(page.getByTestId('rule-delete')).toHaveCount(0);
    await expect(page.getByTestId('rule-copy')).toBeVisible();
    await page.getByTestId('rule-back').click();
    await expect(page.getByTestId('rules-new')).toHaveCount(0);
    await page.context().clearCookies();
    await login(page, 'admin');
    await page.goto('/c/thresholds/alerts?view=rules');
    await expect(page.getByTestId('rules-new')).toHaveCount(0);
    await page.context().clearCookies();
    await login(page, 'supa');
    await page.route('**/api/v1/settings/sections/alerts', async (route) => {
      if (route.request().method() !== 'GET') return route.continue();
      const res = await route.fetch();
      const json = await res.json();
      json.section = { ...json.section, read_only: true, reason: 'secret_inline' };
      return route.fulfill({ response: res, json });
    });
    await page.goto('/c/thresholds/alerts?view=rules&edit=late-click');
    await expect(page.getByTestId('rule-file')).toContainText('tenus par le fichier de configuration');
    await expect(page.getByTestId('rule-save')).toHaveCount(0);
  });
});

test.describe('groupe', () => {
  test('the page of a group says which rules watch it here, and starts a rule from its delay', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/thresholds/g/clickstream-agg?view=access');
    const zone = page.getByTestId('group-alerts');
    await expect(zone).toBeVisible();
    await expect(page.locator('h1', { hasText: 'clickstream-agg' }).first()).toBeVisible();
    await expect(page.getByTestId('group-settings-axis-alerts')).toHaveAttribute('aria-pressed', 'true');
    const late = zone.locator('[data-testid="group-rule"][data-name="late-click"]');
    await late.getByRole('button', { name: 'late-click' }).click();
    await expect(page.getByTestId('group-settings-detail')).toContainText('Retard du consumer group en temps');
    await expect(late.getByTestId('group-rule-link')).toHaveAttribute('href', /view=rules&edit=late-click/);
    await expect(zone.locator('[data-testid="group-shipped"][title]').first()).toHaveAttribute('title', /règle livrée/);
    await expect(zone.locator('[data-testid="group-rule"][data-name="backlog-bill"]')).toHaveCount(0);
    await zone.getByTestId('group-rule-create').click();
    await expect(page.getByTestId('rule-from')).toHaveText('depuis le consumer group clickstream-agg');
    await expect(page.getByTestId('rule-one')).toHaveValue('clickstream-agg');
    // A group that no created rule aims at says so; a reader has no button to create.
    await page.goto('/c/thresholds/g/billing?view=access');
    await expect(page.locator('[data-testid="group-rule"][data-name="backlog-bill"]')).toBeVisible();
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/thresholds/g/clickstream-agg?view=access');
    await expect(page.getByTestId('group-alerts')).toBeVisible();
    await expect(page.getByTestId('group-rule-create')).toHaveCount(0);
  });
});

test.describe('courbe', () => {
  // Since 0.59 the sheet of an ordinary consumer group draws no curve: its Settings tab says what the rule reads and starts one on the unread messages.
  test('the bubble of a threshold says what the rule reads, and "Alert here" opens the editor for the group', async ({ page }) => {
    await login(page, 'supa');
    await page.goto('/c/thresholds/g/clickstream-agg?view=access');
    const late = page.locator('[data-testid="group-rule"][data-name="late-click"]');
    await expect(late).toHaveAttribute('title', /âge du plus ancien message non lu du consumer group/);
    await expect(late).not.toHaveAttribute('title', /alerts\.rules/);
    const here = page.getByTestId('group-settings-detail').getByRole('link', { name: 'Alerter' });
    await expect(here).toHaveAttribute('href', /metric=group\.lag_messages&scope=group&object=clickstream-agg/);
    await here.click();
    await expect(page.getByTestId('rule-from')).toContainText('depuis la courbe group.lag_messages de clickstream-agg');
    await expect(page.getByTestId('rule-one')).toHaveValue('clickstream-agg');
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/thresholds/g/clickstream-agg?view=access');
    await expect(late).toBeVisible();
    await expect(page.getByTestId('group-settings-detail')).toBeVisible();
    await expect(here).toHaveCount(0);
  });
});

test.describe('courbe, broker et machine', () => {
  test('"Alert here" on the CPU of a broker names the broker, on a machine its name, on a mount point the mount point; a network has none', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    await page.goto('/c/thresholds/b/4?tab=health&win=1h&view=sat');
    const cpu = page.getByTestId('curve-broker_metric-process_cpu');
    await expect(cpu.getByTestId('curve-alert-here')).toHaveAttribute('href', /metric=broker\.process_cpu&scope=broker&object=4(&|$)/);
    await cpu.getByTestId('curve-alert-here').click();
    await expect(page.getByTestId('rule-from')).toContainText('depuis la courbe broker.process_cpu de 4');
    await expect(page.getByTestId('rule-objects-brokers')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-broker-4')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-broker-3')).toHaveAttribute('aria-pressed', 'false');
    await page.getByTestId('rule-written-toggle').click();
    await expect(page.getByTestId('rule-written')).toContainText('brokers: [4]');
    await expect(page.getByTestId('rule-written')).not.toContainText('match:');

    await page.goto('/c/thresholds/m/kafka-b?win=1h&pane=health&view=curves');
    const machine = page.getByTestId('curve-host_metric-cpu_busy');
    await expect(machine.getByTestId('curve-alert-here')).toHaveAttribute('href', /metric=host\.cpu_busy&scope=host&object=kafka-b(&|$)/);
    await machine.getByTestId('curve-alert-here').click();
    await expect(page.getByTestId('rule-scope-host')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-match')).toHaveValue('^kafka-b$');

    await page.goto('/c/thresholds/m/kafka-b?win=1h&pane=health&view=curves');
    const fs = page.getByTestId('curve-host_metric-fs_used_ratio@/data/broker-5');
    await expect(fs).toBeVisible();
    await fs.getByTestId('curve-alert-here').click();
    await expect(page.getByTestId('rule-from')).toContainText('host.fs_used_ratio');
    await expect(page.getByTestId('rule-metric-host.fs_used_ratio')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-match')).toHaveValue('^kafka-b:/data/broker-5$');

    await page.goto('/c/thresholds/m/kafka-b?win=1h&pane=health&view=curves');
    await expect(page.getByTestId('curve-host_metric-cpu_busy')).toBeVisible();
    await expect(page.locator('[data-testid^="curve-host_metric-net_"] [data-testid="curve-alert-here"]')).toHaveCount(0);
  });
});

test.describe('historique et réglages', () => {
  test('an episode closed because its rule was cut says so, and the form of the alerts points to the rules', async ({ page }) => {
    await login(page, 'supa');
    const now = Date.now();
    await page.route('**/api/v1/alerts/history*', async (route) => {
      await route.fulfill({
        json: {
          from: now - 86_400_000,
          to: now,
          truncated: false,
          episodes: [
            {
              id: 9101, ref: 'a-9101', cluster: 'banc', alert: 'x9101', kind: 'rule_crossed', severity: 'warn', subject: 'retard-groupe', items: ['retard-groupe'], total: 1, total_peak: 1,
              opened: now - 3 * 3_600_000, notified: now - 3 * 3_600_000, closed: now - 3_600_000, status: 'closed', resolved_alone: false, closed_by: 'rule_cut', seen: [], deliveries: [],
            },
          ],
        },
      });
    });
    // The period of the history is the one of the foot of the screen.
    await page.goto('/c/banc/alerts?view=history&win=24h');
    await page.getByTestId('alerts-view-table').click();
    await expect(page.getByTestId('alert-history-row').getByTestId('alert-outcome')).toHaveText('règle coupée, jamais vue');
    await expect(page.getByTestId('alert-history-row')).toHaveAttribute('data-outcome', 'cut');
    // Never "cleared by itself": the bands, the bubble and the course of the detail say that the rule was cut.
    await page.getByTestId('alerts-view-graph').click();
    const band = page.getByTestId('lane-mark');
    await expect(band).toHaveCount(1);
    expect(await band.getAttribute('aria-label')).toContain('règle coupée');
    expect(await band.getAttribute('aria-label')).not.toContain('résorbée seule');
    await expect(band.locator('.bar')).not.toHaveClass(/alone/);
    await page.getByTestId('alerts-view-table').click();
    await page.unroute('**/api/v1/alerts/history*');
    await page.route('**/api/v1/alerts/episodes/9101*', async (route) => {
      await route.fulfill({
        json: {
          id: 9101, ref: 'a-9101', cluster: 'banc', alert: 'x9101', kind: 'rule_crossed', severity: 'warn', subject: 'retard-groupe', items: ['retard-groupe'], total: 1, total_peak: 1,
          opened: now - 3 * 3_600_000, notified: now - 3 * 3_600_000, closed: now - 3_600_000, status: 'closed', resolved_alone: false, closed_by: 'rule_cut', seen: [], deliveries: [],
        },
      });
    });
    await page.goto('/c/banc/alerts?a=9101');
    await page.getByTestId('alert-more-why').locator('summary').click();
    await expect(page.getByTestId('alert-course')).toContainText('règle coupée');
    await expect(page.getByTestId('alert-course')).not.toContainText('résorbée seule');
    await page.unroute('**/api/v1/alerts/episodes/9101*');
    await page.route('**/api/v1/alerts/history*', async (route) => route.fulfill({ json: { from: now - 86_400_000, to: now, truncated: false, episodes: [] } }));
    await page.unroute('**/api/v1/alerts/history*');
    // The drawing counts the rules and leads to them; the form says it in a sentence.
    await page.goto('/settings?section=alerts');
    await expect(page.getByTestId('settings-alerts-rules-link')).toHaveAttribute('href', /\/alerts\?view=rules/);
    await page.goto('/settings?section=alerts&edit=1');
    await expect(page.getByTestId('settings-alerts-rules-note')).toContainText('se règlent dans Alertes › Règles');
    await expect(page.getByTestId('settings-alerts-rules-link')).toHaveAttribute('href', /\/alerts\?view=rules/);
  });
});
