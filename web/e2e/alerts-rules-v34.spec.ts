import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';
import { openSilenceForm, replayTable, rulesTable } from './exploitation-helpers';
import { checkRule, formToRule, ruleToForm, specOfApi } from '../src/lib/ruleEdit';
import type { ClusterRule, RuleCatalog } from '../src/lib/api';

// The v34, lot E1 (AL-10): the rules as cards, with the frieze of 7 days, or as the table of the v33. The rules of serve.sh all name
// `thresholds`; the replay is forced into the answer of the route where a spec needs episodes at known dates (the server's side is proved
// in internal/clusters/rules_test.go).
const CLUSTER = 'thresholds';
const LONG = 'a'.repeat(80);
const URL = `/c/${CLUSTER}/alerts?view=rules`;

interface RuleAnswer {
  name: string;
  replay?: unknown;
}

/** Forces the items of the answer of the route of the rules. */
async function force(page: Page, change: (items: RuleAnswer[]) => RuleAnswer[]) {
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules*`, async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    await route.fulfill({ response: res, json: { ...body, items: change(body.items as RuleAnswer[]) } });
  });
}

const DAY = 86_400_000;
const ok = (episodes: object[], count = episodes.length) => {
  const now = Date.now();
  return { state: 'ok', count, total_ms: 0, from: now - 15 * DAY, to: now, episodes };
};

test.describe('règles, cartes', () => {
  test('the rules open as cards, one for each rule, and the switch leads to the table of the v33, whole', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'supa');
    await page.goto(URL);
    await expect(page.getByTestId('rules-section')).toBeVisible();
    await expect(page.getByTestId('rules-view-cards')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rules-view-table')).toHaveAttribute('aria-pressed', 'false');
    const cards = page.getByTestId('rule-card');
    await expect(cards.first()).toBeVisible();
    await expect(page.getByTestId('rules')).toHaveCount(0);
    const n = await cards.count();
    // The strip of the block is there in both views.
    await expect(page.getByTestId('rules-strip')).toBeVisible();
    // Each card says its name, severity, state, condition and where it applies.
    const first = cards.first();
    await expect(first.getByTestId('rule-edit')).not.toBeEmpty();
    await expect(first.getByTestId('rule-severity')).not.toBeEmpty();
    await expect(first.getByTestId('rule-condition')).not.toBeEmpty();
    await expect(first.getByTestId('rule-state')).not.toBeEmpty();
    await expect(first.getByTestId('rule-clusters')).not.toBeEmpty();

    await page.getByTestId('rules-view-table').click();
    await expect(page.getByTestId('rules-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('rule-card')).toHaveCount(0);
    await expect(page.getByTestId('rules')).toBeVisible();
    await expect(page.getByTestId('rule')).toHaveCount(n);
    // The table keeps its commands: a line opens the editor.
    await page.locator('[data-testid="rule"]').first().getByTestId('rule-edit').click();
    await expect(page.getByTestId('rule-editor')).toHaveAttribute('data-mode', 'edit');
  });

  test('the frieze of a card draws the episodes of the last 7 days, an open one ends in an arrow, and a cut list leaves hatched days', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'supa');
    const now = Date.now();
    const ep = (startAgo: number, endAgo: number | undefined) => ({ start: now - startAgo, end: endAgo === undefined ? undefined : now - endAgo, duration_ms: startAgo - (endAgo ?? 0), objects: 1, top: '1' });
    await force(page, (items) =>
      items.map((r) => {
        if (r.name === 'cpu-hot') return { ...r, replay: ok([ep(3 * DAY, 2 * DAY), ep(2 * 3_600_000, undefined), ep(9 * DAY, 8 * DAY)]) };
        if (r.name === 'rate-orders') return { ...r, replay: ok([ep(2 * DAY, DAY)], 80) };
        return r;
      }),
    );
    await page.goto(URL);
    const hot = page.locator('[data-testid="rule-card"][data-name="cpu-hot"]');
    // The episode of 9 days ago is outside the 7 days: two segments, the second still open.
    await expect(hot.getByTestId('rule-frieze-episode')).toHaveCount(2);
    await expect(hot.getByTestId('rule-count')).toHaveText('Rejeu 7 j : aurait ouvert 2 épisodes');
    await expect(hot.getByTestId('rule-frieze-unknown')).toHaveCount(0);
    await expect(hot.getByTestId('rule-frieze-episode').nth(1)).toHaveClass(/open/);
    const cut = page.locator('[data-testid="rule-card"][data-name="rate-orders"]');
    await expect(cut.getByTestId('rule-frieze-episode')).toHaveCount(1);
    await expect(cut.getByTestId('rule-frieze-unknown')).toHaveCount(1);
  });

  test('a rule with a name of 80 characters is cut in its card, which keeps its width, and the name stays whole in the bubble and the address', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'supa');
    await force(page, (items) => items.map((r, i) => (i === 0 ? { ...r, name: LONG } : r)));
    await page.goto(URL);
    const card = page.locator(`[data-testid="rule-card"][data-name="${LONG}"]`);
    await expect(card).toBeVisible();
    const link = card.getByTestId('rule-edit');
    await expect(link).toHaveAttribute('title', LONG);
    const [cw, lw] = await Promise.all([card.evaluate((e) => e.getBoundingClientRect().width), link.evaluate((e) => e.getBoundingClientRect().width)]);
    expect(lw).toBeLessThanOrEqual(cw);
    // No horizontal scroll of the page for a long name.
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });

  test('without any rule there are no cards and no switch, and the empty state says so', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'supa');
    await force(page, () => []);
    await page.goto(URL);
    await expect(page.getByTestId('rules-empty')).toBeVisible();
    await expect(page.getByTestId('rule-card')).toHaveCount(0);
    await expect(page.getByTestId('rules-view-cards')).toHaveCount(0);
    await expect(page.getByTestId('rules-view-table')).toHaveCount(0);
    // The helper of the specs leaves it as it is.
    await rulesTable(page);
    await expect(page.getByTestId('rules-empty')).toBeVisible();
  });

  test('a reader has the cards and the name that leads to the editor, and no « Modifier »; who writes has it, and it opens the same editor', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'supa');
    await page.goto(URL);
    // Wait for the cards to be laid before counting them: count() does not wait.
    await expect(page.getByTestId('rule-card').first()).toBeVisible();
    await expect(page.getByTestId('rule-card-edit').first()).toBeVisible();
    const total = await page.getByTestId('rule-card').count();
    expect(total).toBeGreaterThan(0);
    await expect(page.getByTestId('rule-card-edit')).toHaveCount(total);
    await page.getByTestId('rule-card-edit').first().click();
    await expect(page.getByTestId('rule-editor')).toHaveAttribute('data-mode', 'edit');

    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto(URL);
    await expect(page.getByTestId('rule-card')).toHaveCount(total);
    await expect(page.getByTestId('rule-card-edit')).toHaveCount(0);
    await page.getByTestId('rule-card').first().getByTestId('rule-edit').click();
    await expect(page.getByTestId('rule-readonly')).toBeVisible();
  });
});

test.describe('règles, rejeu en frise', () => {
  test('the episodes of a replay open as a frieze, the table of the objects is the other view and keeps its identifiers', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'supa');
    const now = Date.now();
    const episodes = [
      { start: now - 2 * DAY, end: now - 2 * DAY + 600_000, duration_ms: 600_000, objects: 2, top: 'alpha.orders', worst: 12 },
      { start: now - 5 * DAY, end: now - 5 * DAY + 300_000, duration_ms: 300_000, objects: 1, top: 'beta.payments', worst: 7 },
    ];
    await page.route('**/rules/replay', async (route) => route.fulfill({ status: 200, contentType: 'application/json', json: ok(episodes) }));
    await page.goto(`/c/${CLUSTER}/alerts?view=rules&new=1&model=lag`);
    await expect(page.getByTestId('rule-replay')).toHaveAttribute('data-state', 'ok', { timeout: 30_000 });
    await expect(page.getByTestId('replay-view-frieze')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('replay-view-table')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('replay-bars')).toBeVisible();
    await expect(page.getByTestId('replay-objects')).toHaveCount(0);
    await replayTable(page);
    await expect(page.getByTestId('replay-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('replay-objects')).toContainText('alpha.orders');
    await expect(page.getByTestId('replay-objects')).toContainText('beta.payments');
    await expect(page.getByTestId('replay-bars')).toHaveCount(0);
    await expect(page.getByTestId('replay-verdict')).toBeVisible();
    await page.getByTestId('replay-view-frieze').click();
    await expect(page.getByTestId('replay-bars')).toBeVisible();
    await expect(page.getByTestId('replay-objects')).toHaveCount(0);
  });
});

// AL-7: the silences on a frieze of 7 days, in the pane of the rules. The silence is set by the API, as `alerts.spec.ts` does, with a name
// of its own so that no other spec's silence is read by mistake.
test.describe('règles, silences en frise', () => {
  const RULES = '/c/banc/alerts?view=rules';

  test('a silence is a line of the frieze with its object and reason in words, and « Lever » takes it off', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
    await page.goto(RULES);
    await expect(page.getByTestId('rules-section')).toBeVisible({ timeout: 45_000 });
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const made = await page.request.post('/api/v1/alerts/silences', {
      data: { cluster: 'banc', object: 'frieze-object', minutes: 60, reason: 'frieze-reason' },
      headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
    });
    expect(made.ok()).toBe(true);
    await page.reload();
    const line = page.getByTestId('silence').filter({ hasText: 'frieze-object' });
    await expect(line).toHaveCount(1);
    await expect(line).toContainText('frieze-reason');
    await expect(line.getByRole('img')).toBeVisible();
    await expect(page.getByTestId('silences-empty')).toHaveCount(0);
    // The form is folded until « Ajouter un silence » opens it.
    await expect(page.getByTestId('silence-object')).toHaveCount(0);
    await line.getByTestId('silence-end').click();
    await expect(line).toHaveCount(0);
  });

  test('« Mettre en sourdine 1 h » silences the whole cluster: a line of the frieze says so, with who and until when, and « Lever » takes it off', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
    await page.goto(RULES);
    await expect(page.getByTestId('rules-section')).toBeVisible({ timeout: 45_000 });
    const before = await page.getByTestId('silence').filter({ hasText: /Tout le cluster|whole cluster/i }).count();
    await page.getByTestId('action-bar').getByTestId('alerts-mute-hour').click();
    await page.getByTestId('mute-yes').click();
    const line = page.getByTestId('silence').filter({ hasText: /Tout le cluster|whole cluster/i });
    await expect(line).toHaveCount(before + 1, { timeout: 15_000 });
    await expect(line.last()).toContainText('admin');
    await line.last().getByTestId('silence-end').click();
    await expect(line).toHaveCount(before);
  });

  test('no silence: the empty line, and « Ajouter un silence » opens the form with the focus on the object', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page);
    await page.route('**/api/v1/alerts?cluster=banc*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, silences: [] } });
    });
    await page.goto(RULES);
    await expect(page.getByTestId('silences-empty')).toBeVisible({ timeout: 45_000 });
    await expect(page.getByTestId('silence')).toHaveCount(0);
    await expect(page.getByTestId('silence-object')).toHaveCount(0);
    await expect(page.getByTestId('silence-add')).toHaveCount(0);
    await openSilenceForm(page);
    await expect(page.getByTestId('silence-object')).toBeFocused();
    await expect(page.getByTestId('silence-reason')).toBeVisible();
    await expect(page.getByTestId('silence-add')).toBeVisible();
  });
});

// The channels as cards (AL-12). `serve.sh` has no channel and gains none: the list of the alerts is posed by the page, as channels-v33.spec.ts
// does. The spec reads the current day of the bars only; the 7 days are proved in Go (internal/store, internal/api) and in channel-sends.spec.ts.
test.describe('canaux, cartes', () => {
  test.beforeEach(() => test.setTimeout(120_000));
  const CHANNELS = '/c/banc/alerts?view=channels';
  const days = (today: { sent: number; failing: boolean }) => [...Array.from({ length: 6 }, () => ({ sent: 0, failing: false })), today];
  const poseList = (page: Page, settings: object[] | null) =>
    page.route('**/api/v1/alerts?*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await route.fulfill({ json: { items: [], silences: [], channels: (settings ?? []).map((c) => (c as { channel: string }).channel), min_duration_ms: 120_000, public_url: '', channel_settings: settings } });
    });

  test('no channel: the panel says it, no card, no command', async ({ page }) => {
    await login(page, 'supa');
    await poseList(page, null);
    await page.goto(CHANNELS);
    await expect(page.getByTestId('alert-channels-panel')).toBeVisible();
    await expect(page.getByTestId('alert-channels-none')).toBeVisible();
    await expect(page.getByTestId('alert-channel')).toHaveCount(0);
    await expect(page.getByTestId('channel-try')).toHaveCount(0);
  });

  test('a failing channel with a long name: the card says it in words and keeps inside its width; the bar of the day is marked', async ({ page }) => {
    await login(page, 'supa');
    const name = `webhook-${'x'.repeat(90)}`;
    await poseList(page, [
      {
        channel: name, kind: 'webhook', destination: `${'h'.repeat(90)}.exemple.local`, min_severity: 'warn', reminder_ms: 900_000, type: 'generic', max_per_hour: 0, header_names: [],
        failing: { since: Date.now() - 600_000, reason: 'timeout', not_reached: 2 }, days: days({ sent: 3, failing: true }),
      },
      { channel: 'mail', kind: 'mail', destination: 'exploitation@exemple.local', min_severity: 'info', reminder_ms: 0, type: 'generic', max_per_hour: 0, header_names: [], days: days({ sent: 0, failing: false }) },
    ]);
    await page.goto(CHANNELS);
    const cards = page.getByTestId('alert-channel');
    await expect(cards).toHaveCount(2);
    const card = page.locator(`[data-testid="alert-channel"][data-channel="${name}"]`);
    await expect(card.getByTestId('channel-state')).toHaveAttribute('data-state', 'failing');
    await expect(card.getByTestId('channel-state')).toContainText('En échec');
    await expect(card.getByTestId('channel-failing')).toContainText('délai dépassé');
    await expect(card.getByTestId('channel-sends-failing')).toContainText('échec en cours');
    const today = card.locator('[data-testid="channel-sends-day"][data-ago="0"]');
    await expect(today).toHaveAttribute('data-sent', '3');
    await expect(today).toHaveAttribute('data-failing', 'true');
    await expect(card.getByTestId('channel-sends-total')).toContainText('3 alertes');
    // `supa` writes the settings and only reads the cluster: she previews the message, the trial is for who operates (alerts-v29.spec.ts).
    await expect(card.getByTestId('channel-try')).toHaveCount(0);
    await expect(card.getByTestId('channel-card-preview')).toBeVisible();
    // Nothing sticks out of the card, and the card does not widen the page.
    const over = await card.evaluate((el) => el.scrollWidth - el.clientWidth);
    expect(over).toBeLessThanOrEqual(1);
    const page_ = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(page_).toBeLessThanOrEqual(1);
    // The calm channel says its state and that it sent nothing.
    const mail = page.locator('[data-testid="alert-channel"][data-channel="mail"]');
    await expect(mail.getByTestId('channel-state')).toHaveAttribute('data-state', 'ok');
    await expect(mail.getByTestId('channel-sends-failing')).toHaveCount(0);
    await expect(mail.getByTestId('channel-sends-total')).toContainText('Aucune alerte');
    await expect(mail.getByTestId('channel-card-preview')).toHaveCount(0);
  });

  test('a reader: the card is read, no command of writing, no test of sending', async ({ page }) => {
    await login(page, 'lecteur');
    await poseList(page, [
      { channel: 'webhook', kind: 'webhook', destination: 'hooks.exemple.local', min_severity: 'severe', reminder_ms: 900_000, type: 'generic', max_per_hour: 0, header_names: [], days: days({ sent: 2, failing: false }) },
    ]);
    await page.goto(CHANNELS);
    const card = page.getByTestId('alert-channel');
    await expect(card).toHaveCount(1);
    await expect(page.getByTestId('alert-channels-readonly')).toBeVisible();
    await expect(card.getByTestId('channel-min-read')).toHaveText('à traiter');
    await expect(card.getByTestId('channel-every-read')).toHaveText('15 min');
    await expect(card.getByTestId('channel-sends-total')).toContainText('2 alertes');
    await expect(card.getByTestId('channel-try')).toHaveCount(0);
    await expect(card.getByTestId('channel-card-preview')).toHaveCount(0);
    await expect(page.getByTestId('channels-public-url')).toHaveCount(0);
  });
});

// The conditions added to a rule (ALR-8, lots R34b): the functions of the editor, then the block of the screen.
test.describe('règles, fonctions des conditions', () => {
  const m = (name: string, scope: string, unit: string) => ({ name, scope, unit, series: true, relative: false, peers: false });
  const catalog = {
    metrics: [m('group.lag_seconds', 'group', 'seconds'), m('group.lag_messages', 'group', 'messages'), m('topic.produced', 'topic', 'bytes/s'), m('host.cpu_busy', 'host', 'ratio'), m('host.fs_used_ratio', 'host', 'ratio')],
    environments: ['prod', 'undeclared'],
    shipped: [],
  } as unknown as RuleCatalog;
  const base = { name: 'retard-reel', metric: 'group.lag_seconds', op: '>', value: 300, for: '10m' };
  const codes = (spec: object) => checkRule(ruleToForm(spec as never), catalog, []).filter((p) => p.field === 'and').map((p) => p.code);

  test('the conditions added are kept as written, and written back in place', () => {
    const spec = { ...base, and: [{ metric: 'group.lag_messages', op: '>', value: 1000 }], severity: 'severe' };
    const form = ruleToForm(spec);
    expect(form.and).toEqual([{ metric: 'group.lag_messages', op: '>', value: '1000' }]);
    expect(form.extra).toEqual({});
    expect(formToRule(form)).toEqual(spec);
    // `and` comes after the threshold and the duration of the reference order, before the unknown keys.
    expect(Object.keys(formToRule({ ...form, extra: { note: 'x' } }))).toEqual(['name', 'metric', 'op', 'value', 'for', 'severity', 'and', 'note']);
    // A rule without conditions writes none.
    expect('and' in formToRule(ruleToForm(base))).toBe(false);
    // The rule of the route reads back as the file writes it.
    const api = { ...base, for: 600_000, and: [{ metric: 'group.lag_messages', op: '>', value: 1000, unit: 'messages' }] } as unknown as ClusterRule;
    expect(specOfApi(api).and).toEqual([{ metric: 'group.lag_messages', op: '>', value: 1000 }]);
  });

  test('a decimal comma is a figure, in the threshold, the floor and the added conditions', () => {
    const form = ruleToForm({ ...base, and: [{ metric: 'group.lag_messages', op: '>', value: 1000 }] });
    form.and[0].value = '0,85';
    expect(codes({ ...base, and: [{ metric: 'group.lag_messages', op: '>', value: '0,85' }] })).toEqual([]);
    expect((formToRule(form).and as { value: number }[])[0].value).toBe(0.85);
    expect(formToRule({ ...form, value: '0,5', floor: '1,5' })).toMatchObject({ value: 0.5, floor: 1.5 });
    expect(checkRule({ ...form, value: '0,5' }, catalog, []).filter((p) => p.field === 'value')).toEqual([]);
  });

  test('the checks say the codes of the server, each once', () => {
    const ok = { metric: 'group.lag_messages', op: '>', value: 1000 };
    expect(codes({ ...base, and: [ok] })).toEqual([]);
    expect(codes({ ...base, and: [ok, { metric: 'group.lag_messages', op: '<', value: 5 }] })).toEqual([]);
    expect(codes({ ...base, and: [ok, { metric: 'group.lag_messages', op: '>=', value: 5 }] })).toEqual(['and_same_condition']);
    expect(codes({ ...base, and: [{ metric: 'group.lag_seconds', op: '>=', value: 5 }] })).toEqual(['and_same_condition']);
    expect(codes({ ...base, and: [ok, { metric: 'group.lag_seconds', op: '<', value: 5 }, { metric: 'group.lag_messages', op: '<', value: 5 }] })).toEqual(['and_too_many']);
    expect(codes({ ...base, and: [{ ...ok, metric: 'group.nothing' }] })).toEqual(['and_unknown_metric']);
    expect(codes({ ...base, and: [{ ...ok, op: '=' }] })).toEqual(['and_bad_op']);
    expect(codes({ ...base, and: [{ ...ok, value: '' }] })).toEqual(['and_value_required']);
    expect(codes({ ...base, and: [{ metric: 'topic.produced', op: '>', value: 1 }] })).toEqual(['and_other_objects']);
    // A machine, a mount point and a disk are three spaces.
    expect(codes({ name: 'x', metric: 'host.cpu_busy', op: '>', value: 0.9, and: [{ metric: 'host.fs_used_ratio', op: '>', value: 0.8 }] })).toEqual(['and_other_objects']);
  });
});

test.describe('règles, conditions', () => {
  test('a condition is added, typed, checked and taken away, and the rule is written with it', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'supa');
    await page.goto(`/c/${CLUSTER}/alerts?view=rules&new=1&model=lag`);
    await expect(page.getByTestId('rule-editor')).toBeVisible();
    await expect(page.getByTestId('rule-and')).toHaveCount(0);
    await page.getByTestId('rule-and-add').click();
    const line = page.getByTestId('rule-and');
    await expect(line).toHaveCount(1);
    // The measures offered are those of the same objects (groups): none of a topic.
    await expect(page.getByTestId('rule-and-metric-0-group.lag_messages')).toBeVisible();
    await expect(page.getByTestId('rule-and-metric-0-topic.produced')).toHaveCount(0);
    await page.getByTestId('rule-and-metric-0-group.lag_messages').click();
    // No value yet: the form says so, and the same measure in the same direction as the main one is refused.
    await expect(page.getByTestId('rule-field-error').filter({ hasText: 'Donnez le seuil de chaque condition' })).toBeVisible();
    await page.getByTestId('rule-and-value-0').fill('1000');
    await expect(page.getByTestId('rule-field-error')).toHaveCount(0);
    await page.getByTestId('rule-and-metric-0-group.lag_seconds').click();
    await expect(page.getByTestId('rule-field-error').filter({ hasText: 'même sens deux fois' })).toBeVisible();
    await expect(page.getByTestId('rule-save')).toBeDisabled();
    await page.getByTestId('rule-and-op-0-<').click();
    await expect(page.getByTestId('rule-field-error')).toHaveCount(0);
    await page.getByTestId('rule-and-op-0->').click();
    await page.getByTestId('rule-and-metric-0-group.lag_messages').click();
    await page.getByTestId('rule-written-toggle').click();
    await expect(page.getByTestId('rule-written')).toContainText('and: [{"metric":"group.lag_messages","op":">","value":1000}]');
    // A second one fills the list: two at most, said, and no third.
    await page.getByTestId('rule-and-add').click();
    await expect(line).toHaveCount(2);
    await expect(page.getByTestId('rule-and-add')).toBeDisabled();
    await expect(page.getByTestId('rule-and-help')).toContainText('Deux conditions ajoutées au plus');
    await page.getByTestId('rule-and-remove-1').click();
    await expect(line).toHaveCount(1);
    await expect(page.getByTestId('rule-and-add')).toBeEnabled();
    // Another kind of object takes the conditions away.
    await page.getByTestId('rule-scope-topic').click();
    await expect(line).toHaveCount(0);
    await expect(page.getByTestId('rule-written')).not.toContainText('and:');
  });

  test('a reader opens a rule and has no command to add or take away a condition', async ({ page }) => {
    test.setTimeout(90_000);
    await login(page, 'lecteur');
    await page.goto(URL);
    await page.getByTestId('rule-card').first().getByTestId('rule-edit').click();
    await expect(page.getByTestId('rule-readonly')).toBeVisible();
    await expect(page.getByTestId('rule-and-add')).toHaveCount(0);
    await expect(page.getByTestId('rule-and-remove-0')).toHaveCount(0);
  });
});

// The replay of a rule with conditions (ALR-8, B17): the cases come from the simulator and the draft route of the server, nothing is posed.
test.describe('règles, rejeu des conditions', () => {
  test('a rule with a condition added is replayed against its main condition alone: « n fois au lieu de m »', async ({ page }) => {
    test.setTimeout(120_000);
    await login(page, 'supa');
    await page.goto(`/c/${CLUSTER}/alerts?view=rules&new=1&model=lag`);
    await expect(page.getByTestId('rule-editor')).toBeVisible();
    await page.getByTestId('rule-name').fill('retard-et-messages');
    await page.getByTestId('rule-and-add').click();
    await page.getByTestId('rule-and-metric-0-group.lag_messages').click();
    await page.getByTestId('rule-and-value-0').fill('1000000000');
    const rp = page.getByTestId('rule-replay');
    await expect(rp).toHaveAttribute('data-state', 'ok', { timeout: 90_000 });
    // No group has a billion messages of lag: the condition added holds back everything the main one alone would have rung.
    const alone = page.getByTestId('replay-alone');
    await expect(alone).toContainText('Avec les conditions ajoutées : 0 fois, au lieu de');
    await expect(alone).toContainText('avec la condition principale seule');
    await expect(page.getByTestId('replay-alone-bars')).toBeVisible();
    // Without condition, nothing to compare.
    await page.getByTestId('rule-and-remove-0').click();
    await expect(page.getByTestId('replay-alone')).toHaveCount(0);
  });

  test('a condition added whose measure keeps no series is named, and saving stays possible', async ({ page }) => {
    test.setTimeout(120_000);
    await login(page, 'supa');
    await page.goto(`/c/${CLUSTER}/alerts?view=rules&new=1&model=lag`);
    await page.getByTestId('rule-scope-topic').click();
    await page.getByTestId('rule-metric-topic.produced').click();
    await page.getByTestId('rule-value').fill('1');
    await page.getByTestId('rule-name').fill('produit-et-plein');
    await page.getByTestId('rule-and-add').click();
    await page.getByTestId('rule-and-metric-0-topic.fill_ratio').click();
    await page.getByTestId('rule-and-value-0').fill('0.5');
    const rp = page.getByTestId('rule-replay');
    await expect(rp).toHaveAttribute('data-state', 'unreplayable', { timeout: 60_000 });
    await expect(page.getByTestId('replay-note')).toContainText('La condition ajoutée sur');
    await expect(page.getByTestId('replay-note')).toContainText('ne garde pas de série');
    await expect(page.getByTestId('replay-alone')).toHaveCount(0);
  });
});

// The sentence, the curve and the bubble of a rule with conditions (ALR-8, B18a): the rule is written by the route of the settings, as the editor does, and read back.
test.describe('règles, phrases des conditions', () => {
  test('a rule with a condition added says it on its card, in the key of the curve and in the bubble, which keeps the line of the main measure', async ({ page }) => {
    test.setTimeout(120_000);
    await login(page, 'supa');
    const headers = async () => ({ 'X-Requested-With': 'koncierge', 'X-CSRF-Token': ((await (await page.request.get('/api/v1/session')).json()).csrf as string) ?? '' });
    const section = async () => (await page.request.get('/api/v1/settings/sections/alerts')).json() as Promise<{ text: string; base_version: number; value: Record<string, unknown> | null }>;
    const before = await section();
    try {
      const rule = { name: 'bruyant-et-gros', metric: 'topic.produced', op: '>', value: 1, and: [{ metric: 'topic.bytes', op: '>', value: 1 }], severity: 'warn', match: '^web\\.pages$' };
      const put = await page.request.put('/api/v1/settings/sections/alerts', {
        data: { base_version: before.base_version, value: { ...(before.value ?? {}), rules: [...((before.value?.rules as unknown[]) ?? []), rule] }, comment: 'test: v34 B18a' },
        headers: await headers(),
      });
      expect(put.ok()).toBe(true);
      await page.goto(URL);
      const card = page.locator('[data-testid="rule-card"][data-name="bruyant-et-gros"]');
      await expect(card.getByTestId('rule-condition')).toContainText('topic.produced > 1 msg/s et topic.bytes > 1');
      await page.goto(`/c/kafka4-replay/t/web.pages?tab=curves&win=24h`);
      const key = page.getByTestId('curve-topic_end').getByTestId('curve-rules').locator('li[data-rule="bruyant-et-gros"]');
      await expect(key).toContainText('et topic.bytes > 1');
      await expect(key).toHaveAttribute('title', /ne sonne que si toutes ses conditions tiennent ensemble sur le même objet ; la ligne tracée est celle de topic\.produced/);
    } finally {
      const now = await section();
      if (now.text !== before.text) {
        const back = await page.request.put('/api/v1/settings/sections/alerts', { data: { base_version: now.base_version, text: before.text, comment: 'test: the section as it was' }, headers: await headers() });
        expect(back.ok()).toBe(true);
      }
    }
  });
});

// The values of each condition on the alert (ALR-8, B18b): the rule rings on the simulator's topics, the server reads each condition on each object, the card says them.
test.describe('règles, alerte', () => {
  test('an alert of a rule with conditions says what each condition reads on its objects', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    const cl = 'kafka4-replay';
    const headers = async () => ({ 'X-Requested-With': 'koncierge', 'X-CSRF-Token': ((await (await page.request.get('/api/v1/session')).json()).csrf as string) ?? '' });
    const section = async () => (await page.request.get('/api/v1/settings/sections/alerts')).json() as Promise<{ text: string; base_version: number; value: Record<string, unknown> | null }>;
    const before = await section();
    try {
      const rule = { name: 'gros-et-vivant', metric: 'topic.bytes', op: '>', value: 1, and: [{ metric: 'topic.produced', op: '>=', value: 0 }], severity: 'warn', clusters: [cl], match: '^web\\.pages$' };
      const put = await page.request.put('/api/v1/settings/sections/alerts', {
        data: { base_version: before.base_version, value: { ...(before.value ?? {}), rules: [...((before.value?.rules as unknown[]) ?? []), rule] }, comment: 'test: v34 B18b' },
        headers: await headers(),
      });
      expect(put.ok()).toBe(true);
      // The live problem carries the value of the added condition on each object.
      await expect
        .poll(async () => {
          const body = await (await page.request.get(`/api/v1/clusters/${cl}/issues`)).json();
          const it = (body.items ?? []).find((i: { id: string }) => i.id === 'rule_crossed:gros-et-vivant');
          return Array.isArray(it?.items?.[0]?.added) && it.rule?.and?.length === 1;
        }, { timeout: 120_000 })
        .toBe(true);
      await page.goto(`/c/${cl}/alerts`);
      const card = page.locator('[data-testid="alert"]').filter({ hasText: 'gros-et-vivant' });
      await expect(card.first().getByTestId('alert-conditions').first()).toBeVisible({ timeout: 120_000 });
      const lines = card.first().getByTestId('alert-condition');
      expect(await lines.count()).toBeGreaterThanOrEqual(2);
      await expect(lines.nth(0)).toContainText('topic.bytes');
      await expect(lines.nth(1)).toContainText('topic.produced');
      await expect(lines.nth(1)).toContainText('(>= 0');
    } finally {
      const now = await section();
      if (now.text !== before.text) {
        const back = await page.request.put('/api/v1/settings/sections/alerts', { data: { base_version: now.base_version, text: before.text, comment: 'test: the section as it was' }, headers: await headers() });
        expect(back.ok()).toBe(true);
      }
    }
  });
});
