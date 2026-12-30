import { test, expect } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { prefs, screen } from './frame-helpers';
import { eventsList } from './exploitation-helpers';
import { openFilters } from './donnees-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the journal tells an incident, one line per capture and type', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await eventsList(page);
  await expect(page.getByTestId('events')).toBeVisible();

  // The four brokers of the lost machine, on one line.
  const left = page.getByTestId('events-line').and(page.locator('[data-type="broker_left"]'));
  await expect(left).toHaveCount(1);
  await expect(left).toHaveAttribute('data-count', '4');
  await expect(left).toContainText('Broker parti');
  await expect(left).toContainText('à surveiller');
  await left.getByTestId('events-open').click();
  const objects = page.getByTestId('events-objects');
  await expect(objects.getByRole('link')).toHaveCount(4);
  await expect(objects).toContainText('kafka-b');

  // An object of the line opens where it stood.
  const first = objects.getByRole('link').first();
  await first.click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/\\d+\\?at=${s.lost}`));
});

test('the journal filters by level, kind and object', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await eventsList(page);
  await expect(page.getByTestId('events')).toBeVisible();
  const line = (type: string) => page.locator(`[data-testid="events-line"][data-type="${type}"]`);
  await expect(line('isr_expanded').first()).toBeVisible();

  // The choices of the filters are in the drawer of the line « Filtrer » (v34 E2.9); a choice pressed again is put back.
  await openFilters(page);
  await page.getByTestId('events-level-warn').click();
  await expect(page).toHaveURL(/sev=warn/);
  await expect(line('broker_left')).toHaveCount(1);
  await expect(line('isr_expanded')).toHaveCount(0);
  await page.getByTestId('events-level-warn').click();
  await expect(page).not.toHaveURL(/sev=warn/);

  await page.getByTestId('events-kind-brokers').click();
  await expect(line('broker_left')).toHaveCount(1);
  await expect(line('leader_changed')).toHaveCount(0);
  await page.getByTestId('events-kind-brokers').click();
  await expect(page).not.toHaveURL(/kind=brokers/);

  const search = page.getByTestId('events-search');
  await search.fill('clickstream');
  await search.press('Enter');
  await expect(page).toHaveURL(/q=clickstream/);
  await expect(line('broker_left')).toHaveCount(0);
  await expect(line('leader_changed').first()).toBeVisible();
  await page.reload();
  await eventsList(page);
  await expect(search).toHaveValue('clickstream');
  await expect(line('broker_left')).toHaveCount(0);
});

test('the journal of a large incident stays one line at a time', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await eventsList(page);
  const line = page.locator('[data-testid="events-line"][data-type="leader_changed"]').first();
  const count = Number(await line.getAttribute('data-count'));
  expect(count).toBeGreaterThan(10);
  await line.getByTestId('events-open').click();
  await expect(page.getByTestId('events-objects').getByRole('link')).toHaveCount(Math.min(count, 50));
});

test('the chronology of a partition follows its leader and its ISR', async ({ page }) => {
  const s = await scenario(page);
  // A partition led by the lost machine: its leader moved.
  const moved = await (await page.request.get(`/api/v1/clusters/demo/events?from=${s.lost - 1}&to=${s.lost}&types=leader_changed&limit=1`)).json();
  const [topic, partition] = moved.items[0].subject.split('/');
  const r = await page.request.get(`/api/v1/clusters/demo/topics/${topic}/partitions/${partition}/history?from=${s.lost - 600_000}&to=${after(s)}`);
  const states = (await r.json()).items as { from: number; leader: number; isr: number[] }[];
  expect(states.length).toBeGreaterThan(1);

  await page.goto(`/c/demo/t/${topic}?tab=history&partition=${partition}&at=${after(s)}&win=1h`);
  // The old address opens the Historique with the partition chosen: its life is a click away, in the column.
  await page.getByTestId('topic-past-chrono').click();
  await expect(page.getByTestId('chrono')).toBeVisible();
  await expect(page.getByTestId('chrono-state')).toHaveCount(states.length);
  const leaders = new Set(states.map((v) => v.leader).filter((id) => id >= 0));
  for (const id of leaders) await expect(page.getByTestId(`chrono-broker-${id}`).locator('[data-role="leader"]').first()).toBeAttached();

  // The partition is named on its chronology, and another one is chosen among the lines.
  await expect(page.getByTestId('chrono-partition')).toHaveText(`Partition ${partition}`);
  await page.getByTestId('chrono-other').click();
  await page.locator('[data-testid="topic-past-part"][aria-label="partition 1"]').click();
  await expect(page).toHaveURL(/lu=partition(%3A|:)1(&|$)/);
  await expect(page.getByTestId('topic-past-detail')).toContainText('partition 1');
});

test('a partition leads to its history, and a line of the journal too', async ({ page }) => {
  const s = await scenario(page);
  // the history link of a partition is in its detail (the partition chosen in the grid, in the address), the table being folded
  await page.goto(`/c/demo/t/orders?tab=partitions&partition=2&at=${after(s)}`);
  await page.getByTestId('partition-history-2').click();
  await expect(page).toHaveURL(/tab=activity&view=curves&partition=2/);
  // Back from its curves, the partition stays chosen in the Historique, and its life is drawn from there.
  await page.getByTestId('topic-past-curves-back').click();
  await expect(page).toHaveURL(/lu=partition(%3A|:)2(&|$)/);
  await page.getByTestId('topic-past-chrono').click();
  await expect(page.getByTestId('chrono-partition')).toHaveText('Partition 2');
  await expect(page.getByTestId('chrono')).toBeVisible();

  const moved = await (await page.request.get(`/api/v1/clusters/demo/events?from=${s.lost - 1}&to=${s.lost}&types=leader_changed&limit=1`)).json();
  const [topic, partition] = moved.items[0].subject.split('/');
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h&q=${topic}/${partition}`);
  await eventsList(page);
  const line = page.locator('[data-testid="events-line"][data-type="leader_changed"]').first();
  await expect(line).toBeVisible();
  await expect(line).toContainText(`${topic}/${partition}`);
  // The line chosen is told in the column, which leads to the object.
  await line.locator('td').first().click();
  await page.getByTestId('event-sheet-see').click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/t/${topic}\\?.*lu=partition(%3A|:)${partition}(&|$)`));
  await expect(page.getByTestId('topic-past-detail')).toContainText(`partition ${partition}`);
});

test('the reader sees the journal, and the tabs keep the date', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${after(s)}&win=6h`);
  await screen(page, 'tab-events');
  await eventsList(page);
  await expect(page).toHaveURL(new RegExp(`/c/demo/events\\?at=${after(s)}&win=6h`));
  await expect(page.getByTestId('events')).toBeVisible();
});

// The rule machine-perdue (serve.sh) watches broker_left on `offsets`, whose replay loses the machine kafka-b: the four brokers are
// one batch, told 60 s after the first, and the journal marks their line. The tracker sets its place at the end of the journal when
// the server starts and the replay writes the loss after that, so the notification is always to come: the wait is bounded.
test('a line of the journal that notified says the rule', async ({ page }) => {
  test.setTimeout(180_000);
  const read = async () => {
    const now = Date.now();
    const r = await page.request.get(`/api/v1/clusters/offsets/events/groups?from=${now - 3_600_000}&to=${now}&types=broker_left`);
    return ((await r.json()).items ?? []) as { count: number; notified?: { rule: string; events?: number }[] }[];
  };
  await expect.poll(async () => (await read()).some((g) => g.notified?.length), { timeout: 120_000, intervals: [2000] }).toBe(true);
  const [lost] = await read();
  expect(lost.count).toBe(4);
  expect(lost.notified).toMatchObject([{ rule: 'machine-perdue', events: 4 }]);

  await page.goto('/c/offsets/events?win=1h');
  await eventsList(page);
  await expect(page.locator('th[data-head="notified"]')).toHaveText('Notifié');
  const line = page.locator('[data-testid="events-line"][data-type="broker_left"]');
  await expect(line).toHaveCount(1);
  const mark = line.getByTestId('events-notified');
  await expect(mark.getByTestId('events-bell')).toBeVisible();
  await expect(mark.getByTestId('events-notified-rule')).toHaveAttribute('title', 'machine-perdue');
  // A line that did not notify has no mark, and the whole of the batch is not "n of m".
  await expect(mark).not.toContainText('sur');
  await expect(page.getByTestId('events-notified-rule')).toHaveCount(1);

  // A cluster without rule: no line has a bell nor a rule.
  await page.goto('/c/demo/events?win=1h');
  await eventsList(page);
  await expect(page.getByTestId('events')).toBeVisible();
  await expect(page.getByTestId('events-line').first()).toBeVisible();
  await expect(page.getByTestId('events-notified-rule')).toHaveCount(0);
  await expect(page.getByTestId('events-bell')).toHaveCount(0);
});

// The channels are not set on the test server (alerts.spec.ts waits for the banner that says so): their words come from an answer of the
// API written by hand here, a rule that went to a webhook and to the channel of a team, another to a mail, a burst of 400 of which 3 notified.
// What the server says of the channels is proved by the tests of the package clusters.
test('the column names the channels as their screen does, in both languages', async ({ page }) => {
  await page.route('**/api/v1/clusters/offsets/events/groups?*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.items = body.items.map((g: { type: string; count: number }) =>
      g.type === 'broker_left'
        ? {
            ...g,
            notified: [
              { rule: 'machine-perdue', events: g.count, channels: [{ kind: 'webhook' }, { kind: 'webhook', team: 'paiements' }] },
              { rule: 'courrier', events: 3, channels: [{ kind: 'mail' }, { kind: 'mail', team: 'paiements' }] },
            ],
          }
        : g,
    );
    await route.fulfill({ response: r, json: body });
  });
  await page.goto('/c/offsets/events?win=1h');
  await eventsList(page);
  const mark = page.locator('[data-testid="events-line"][data-type="broker_left"]').getByTestId('events-notified');
  const rules = mark.getByTestId('events-notified-rule');
  await expect(rules).toHaveCount(2);
  await expect(rules.nth(0)).toHaveAttribute('title', 'machine-perdue');
  await expect(rules.nth(0)).toContainText('Webhook des alertes, paiements');
  await expect(rules.nth(1)).toHaveAttribute('title', 'courrier');
  await expect(rules.nth(1)).toContainText('Destinataires des alertes, paiements (mail)');
  await expect(rules.nth(1)).toContainText('3 sur');

  await prefs(page).lang('en');
  await expect(page.locator('th[data-head="notified"]')).toHaveText('Notified');
  await expect(rules.nth(0)).toContainText('Alert webhook, paiements');
  await expect(rules.nth(1)).toContainText('3 of');
  await prefs(page).lang('fr');
  await expect(page.locator('th[data-head="notified"]')).toHaveText('Notifié');
});

// The ACLs that appeared or went (v17): the server of the test has no ACL changed outside Koncierge (the simulator has none), so the lines
// come from answers of the API written by hand here; what the collection writes, and the link of an ACL written by the form to its entry
// of the audit trail, are proved by security-actions.spec.ts and by the tests of the packages collector and clusters.
test('an ACL changed outside Koncierge stands out, one made by Koncierge links its audit entry, a burst says how many more', async ({ page }) => {
  const now = Date.now();
  const acl = (id: number, type: string, ago: number, severity: string, subject: string, details: Record<string, unknown>) => ({
    id,
    ts_lo: 0,
    ts_hi: now - ago * 60_000,
    type,
    severity,
    subject,
    details: { permission: 'allow', operation: 'Read', resource_type: 'topic', resource_name: subject, pattern: 'literal', host: '*', ...details },
  });
  const events = [
    acl(1, 'acl_added', 5, 'info', 'prod.paiements.ordres-v2', { principal: 'User:appli-a', by: 'koncierge', actor: 'alice', audit_id: 42 }),
    acl(2, 'acl_removed', 10, 'warn', 'prod.logistique.colis-v1', { principal: 'User:batch-nuit', operation: 'Write', by: 'outside' }),
    acl(3, 'acl_added', 15, 'warn', 'billing', { principal: 'User:ext', resource_type: 'group', pattern: 'prefixed', operation: 'Describe', permission: 'deny', host: '10.0.0.7', by: 'outside' }),
    acl(4, 'acl_added', 20, 'warn', 'User:ops', { principal: 'User:ops', resource_type: 'cluster', resource_name: 'kafka-cluster', operation: 'Alter', by: 'outside' }),
    acl(5, 'acl_added', 25, 'warn', 'kafka-cluster', { others: 200, by: 'outside' }),
  ];
  await page.route('**/api/v1/clusters/atelier/events/groups?*', (route) =>
    route.fulfill({ json: { items: events.map((e) => ({ ts_lo: 0, ts_hi: e.ts_hi, type: e.type, severity: e.severity, count: 1, subject: e.subject })) } }),
  );
  await page.route('**/api/v1/clusters/atelier/events?*', (route) => route.fulfill({ json: { items: events } }));
  await page.goto('/c/atelier/events?win=1h&kind=acl');
  await eventsList(page);
  const sentence = (n: number) => page.getByTestId('events-line').nth(n).getByTestId('events-sentence');
  // The object of a line is reached from the column, once the line is chosen.
  const see = async (n: number) => {
    await page.getByTestId('events-line').nth(n).locator('td').first().click();
    await expect(page.getByTestId('event-sheet-severity')).toBeVisible();
    return page.getByTestId('event-sheet-see');
  };

  // By Koncierge: who, and the link to the entry of the audit trail; not flagged.
  await expect(sentence(0)).toContainText('ACL ajoutée : User:appli-a Allow Read sur Topic prod.paiements.ordres-v2');
  await expect(sentence(0).getByTestId('events-origin')).toContainText('par alice (Koncierge)');
  await expect(sentence(0).getByTestId('events-audit')).toHaveText('audit de alice');
  await expect(sentence(0).getByTestId('events-audit')).toHaveAttribute('href', /\/c\/atelier\/journal\?.*entry=42/);
  await expect(sentence(0)).not.toHaveClass(/flag/);
  await expect(await see(0)).toHaveAttribute('href', /\/c\/atelier\/t\/prod\.paiements\.ordres-v2/);

  // Outside: said, and what the eye lands on.
  await expect(sentence(1)).toContainText('ACL retirée : User:batch-nuit Allow Write sur Topic prod.logistique.colis-v1');
  await expect(sentence(1).getByTestId('events-origin')).toHaveText('hors de Koncierge');
  await expect(sentence(1)).toHaveClass(/flag/);

  // A prefix, a denial, a host; the object is the group.
  await expect(sentence(2)).toContainText('ACL ajoutée : User:ext Deny Describe sur Group billing (préfixe) depuis 10.0.0.7');
  await expect(page.getByTestId('events-line').nth(2)).toContainText('billing');
  await expect(await see(2)).toHaveAttribute('href', /\/c\/atelier\/g\/billing/);

  // An ACL of the cluster: the object is the principal, and leads to what it may do.
  await expect(sentence(3)).toContainText('ACL ajoutée : User:ops Allow Alter sur Cluster kafka-cluster');
  await expect(page.getByTestId('events-line').nth(3)).toContainText('User:ops');
  await expect(await see(3)).toHaveAttribute('href', /\/c\/atelier\/security\?.*tab=principal.*principal=User%3Aops/);

  // The event of a burst that was bound.
  await expect(sentence(4)).toContainText('et 200 autres ACL ajoutées');
  await expect(sentence(4).getByTestId('events-origin')).toHaveText('hors de Koncierge');
  await page.screenshot({ path: 'test-results/events/acl.png' });

  await prefs(page).lang('en');
  await expect(sentence(1)).toContainText('ACL removed: User:batch-nuit Allow Write on Topic prod.logistique.colis-v1');
  await expect(sentence(1).getByTestId('events-origin')).toHaveText('outside Koncierge');
  await expect(sentence(2)).toContainText('(prefix) from 10.0.0.7');
  await expect(sentence(0).getByTestId('events-origin')).toContainText('by alice (Koncierge)');
  await expect(sentence(4)).toContainText('and 200 other ACLs added');
  await prefs(page).lang('fr');
});

// The ACLs that are not followed are said on the journal as on the security screen, and nothing is said when they are. The simulated
// cluster is followed: the other states are answers written by hand (what makes them come is proved by the tests of the package collector).
test('the journal says when the ACLs are not followed, and says nothing when they are', async ({ page }) => {
  await page.goto('/c/demo/events');
  await eventsList(page);
  await expect(page.getByTestId('events')).toBeVisible();
  await expect(page.getByTestId('events-tracking-denied')).toHaveCount(0);
  await expect(page.getByTestId('events-tracking-unsupported')).toHaveCount(0);
  for (const [state, words] of [
    ['denied', 'n’a pas le droit Describe sur Cluster'],
    ['unsupported', 'ne connaît pas la lecture des ACL'],
  ]) {
    const p = await page.context().newPage();
    await p.route('**/api/v1/clusters/demo/security', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      body.acls.tracking = { state };
      await route.fulfill({ response: r, json: body });
    });
    await p.goto('/c/demo/events');
    // Said in « Que faire ? » of the column (open: no mark is), with the identifier of the banner of v33.
    const banner = p.getByTestId('side-todo').getByTestId(`events-tracking-${state}`);
    await expect(banner).toContainText('ACL non suivies');
    await expect(banner).toContainText(words);
    await p.close();
  }
});
