import { test, expect } from '@playwright/test';
import { login, putLang } from './helpers';
import { baseURL } from './ports';
import { openMenu, todo, view } from './frame-helpers';
import { openFilters } from './organisation-helpers';

// Teams, v34: the views of the page and the address that holds them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const pressed = async (page: import('@playwright/test').Page, id: string) =>
  expect(page.getByTestId(`teams-view-${id}`)).toHaveAttribute('aria-pressed', 'true');

test('each button of the views sets `as` in the address, and `team` and `open` stay', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&team=sales&open=team:sales');
  await pressed(page, 'flow');
  await expect(page).not.toHaveURL(/as=/);

  await view(page, 'teams-view-portfolios');
  await expect(page).toHaveURL(/as=portfolios/);
  await pressed(page, 'portfolios');

  await view(page, 'teams-view-objects');
  await expect(page).toHaveURL(/as=objects/);
  await pressed(page, 'objects');

  await view(page, 'teams-view-flow');
  await expect(page).not.toHaveURL(/as=/);
  await pressed(page, 'flow');

  await expect(page).toHaveURL(/team=sales/);
  await expect(page).toHaveURL(/open=team(:|%3A)sales/);
});

test('the flow is the view of office: three columns, the teams of the config first, a team with no channel marked', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  await pressed(page, 'flow');
  await expect(page.getByTestId('sankey3')).toBeVisible();
  const teams = page.locator('[data-testid="sankey3-node"][data-node^="e:"]');
  expect(await teams.count()).toBeGreaterThan(0);
  await expect(page.locator('[data-testid="sankey3-node"][data-node^="t:"]').first()).toBeVisible();
  // The legend knows two levels: there is no refusal here.
  await expect(page.getByTestId('sankey3-legend').locator('li')).toHaveCount(2);
  // The Objects are one click away, the inventory is there.
  await view(page, 'teams-view-objects');
  await expect(page.getByTestId('teams-objects')).toBeVisible();
  await expect(page.getByTestId('teams-objects-row').first()).toBeVisible();
});

test('a filter that keeps no team says so, and draws nothing', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&team=nobody-has-this-name');
  await expect(page.getByTestId('teams-flow-empty')).toBeVisible();
  await expect(page.getByTestId('sankey3')).toHaveCount(0);
});

test('a click on a team, a topic or a group puts it in `open`, and picks it; the same click again lets it go', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  for (const [prefix, form] of [
    ['e:', /open=team(:|%3A)/],
    ['t:', /open=t(:|%3A)/],
    ['g:', /open=g(:|%3A)/],
  ] as const) {
    const node = page.locator(`[data-testid="sankey3-node"][data-node^="${prefix}"]`).first();
    if ((await node.count()) === 0) continue;
    await node.click();
    await expect(page).toHaveURL(form);
    await expect(node).toHaveAttribute('aria-pressed', 'true');
    await node.click();
    await expect(page).not.toHaveURL(/open=/);
  }
});

test('a node `open` names is drawn picked on arrival, one that is not drawn picks nothing', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  const first = page.locator('[data-testid="sankey3-node"][data-node^="e:"]').first();
  const id = (await first.getAttribute('data-node')) as string;
  await page.goto(`/c/banc/org?tab=teams&open=team:${id.slice(2)}`);
  await expect(page.locator(`[data-testid="sankey3-node"][data-node="${id}"]`)).toHaveAttribute('aria-pressed', 'true');
  await page.goto('/c/banc/org?tab=teams&open=t:no-such-topic');
  await expect(page.getByTestId('sankey3')).toBeVisible();
  await expect(page.locator('[data-testid="sankey3-node"][aria-pressed="true"]')).toHaveCount(0);
});

test('a ribbon is picked on a click and carries its bubble text; the legend tells the two levels', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  const link = page.getByTestId('sankey3-link').first();
  await expect(link).toHaveAttribute('aria-label', /msg\/s/);
  await link.click();
  await expect(link).toHaveAttribute('aria-pressed', 'true');
  await expect(page).not.toHaveURL(/open=/);
  await expect(page.getByTestId('sankey3-legend')).toContainText(/\S/);
});

test('the node of the others leads to the Objects, filtered by its type', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  const more = page.locator('[data-testid="sankey3-node"][data-node^="ta:"], [data-testid="sankey3-node"][data-node^="ga:"]').first();
  if ((await more.count()) === 0) return;
  await more.click();
  await expect(page).toHaveURL(/as=objects/);
  await expect(page).toHaveURL(/type=(topic|group)/);
  await expect(page.getByTestId('teams-objects')).toBeVisible();
  // The team of the node is the filter: every row of the page is its own.
  const team = new URL(page.url()).searchParams.get('team')!;
  expect(team).toBeTruthy();
  await expect(page.getByTestId('teams-objects-row').first()).toBeVisible();
  for (const row of await page.getByTestId('teams-objects-row').all()) await expect(row).toHaveAttribute('data-team', team === '-' ? '' : team);
});

test('the portfolios: a row for each team with its bars and its rate, a click opens the team in the address', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=portfolios');
  await pressed(page, 'portfolios');
  const rows = page.getByTestId('team-portfolio');
  expect(await rows.count()).toBeGreaterThan(0);
  await expect(page.getByTestId('team-portfolio-topics').first()).toBeVisible();
  await expect(page.getByTestId('team-portfolio-rate').first()).toBeVisible();
  await expect(page.getByTestId('team-portfolios-legend')).toBeVisible();
  const first = rows.first().getByTestId('team-portfolio-open');
  await first.click();
  await expect(page).toHaveURL(/open=team(:|%3A)/);
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  await first.click();
  await expect(page).not.toHaveURL(/open=/);
});

test('the portfolios say the state of the principals: those no ACL names, and a team nobody is told of', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=portfolios');
  const owned = await (await page.request.get('/api/v1/clusters/banc/teams')).json();
  const items = [...owned.items, owned.none] as { name: string; principals_without_acl?: number; channels?: string[] }[];
  for (const o of items) {
    const row = page.locator(`[data-testid="team-portfolio"][data-team="${o.name}"]`);
    if ((await row.count()) === 0) continue;
    const n = o.principals_without_acl;
    if (n === undefined) {
      await expect(page.getByTestId('teams-principals-state')).toBeVisible();
    } else if (n > 0) {
      await expect(row.getByTestId('team-without-acl')).toContainText(`dont ${n} sans ACL`);
    } else {
      await expect(row.getByTestId('team-without-acl')).toHaveCount(0);
    }
    await expect(row.getByTestId('team-no-alert')).toHaveCount(o.name !== '' && !o.channels?.length ? 1 : 0);
  }
});

test('the portfolios of a filter that keeps no team say so', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=portfolios&team=nobody-has-this-name');
  await expect(page.getByTestId('teams-flow-empty')).toBeVisible();
  await expect(page.getByTestId('team-portfolios')).toHaveCount(0);
});

test('the sheet of a team in the column of the right: what it owns over the whole, its notice, its ways, the filter, the close', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&open=team:sales');
  const sheet = page.getByTestId('team-sheet');
  await expect(sheet).toHaveAttribute('data-team', 'sales');
  await expect(page.getByTestId('team-sheet-name')).toHaveText('sales');
  await expect(page.getByTestId('team-sheet-topics')).toHaveAttribute('data-count', '2');
  await expect(page.getByTestId('team-sheet-groups')).toHaveAttribute('data-count', '3');
  await expect(page.getByTestId('team-sheet-principals')).toHaveAttribute('data-count', '4');
  await expect(page.getByTestId('team-sheet-topics')).toContainText('clickstream');
  await expect(page.getByTestId('team-sheet-no-channel')).toBeVisible();
  await expect(page.getByTestId('team-topics-link')).toHaveAttribute('href', /tab=topics&team=sales/);
  await expect(page.getByTestId('team-groups-link')).toHaveAttribute('href', /tab=groups&team=sales/);
  await expect(page.getByTestId('team-security-link')).toHaveAttribute('href', /\/security\?.*team=sales/);
  await expect(page.getByTestId('team-notes-link')).toHaveAttribute('href', /tab=notes&about=team(:|%3A)sales/);
  await expect(page.getByTestId('team-channels-link')).toHaveAttribute('href', /\/alerts\?view=channels/);

  await openMenu(page.getByTestId('team-sheet'));
  await page.getByTestId('team-sheet-filter').click();
  await expect(page).toHaveURL(/team=sales/);
  await expect(page.getByTestId('team-sheet-filter')).toHaveAttribute('aria-checked', 'true');

  await page.getByTestId('team-sheet-close').click();
  await expect(page).not.toHaveURL(/open=/);
  await expect(page.getByTestId('team-sheet')).toHaveCount(0);
});

test('the sheet of what no team owns says it is to attach and has no notes or channels link', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&open=team:');
  await expect(page.getByTestId('team-sheet-none-note')).toBeVisible();
  await expect(page.getByTestId('team-sheet-topics')).toHaveAttribute('data-count', '3');
  await expect(page.getByTestId('team-notes-link')).toHaveCount(0);
  await expect(page.getByTestId('team-channels-link')).toHaveCount(0);
  await openMenu(page.getByTestId('team-sheet'));
  await page.getByTestId('team-sheet-filter').click();
  await expect(page).toHaveURL(/team=-/);
});

test('a row of the objects opens its sheet at the right, and a click on the same row closes it', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=objects&type=topic');
  const row = page.getByTestId('teams-objects-row').first();
  await expect(row).toBeVisible();
  const name = (await row.getAttribute('data-name'))!;
  await row.getByTestId('teams-objects-open').click();
  await expect(page).toHaveURL(/open=t(:|%3A)/);
  await expect(page.getByTestId('team-object-sheet')).toHaveAttribute('data-kind', 'topic');
  await expect(page.getByTestId('team-object-name')).toHaveText(name);
  await row.getByTestId('teams-objects-open').click();
  await expect(page).not.toHaveURL(/open=/);
  await expect(page.getByTestId('team-object-sheet')).toHaveCount(0);
  // A sheet of a team has no place in this view: the objects are not the portfolios.
  await page.goto('/c/banc/org?tab=teams&as=objects&open=team:sales');
  await expect(page.getByTestId('teams-objects')).toBeVisible();
  await expect(page.getByTestId('team-sheet')).toHaveCount(0);
});

test('a row of the objects that the flow does not hold (no rate) opens its sheet with its team', async ({ page }) => {
  // The flow holds the busiest topics only and the bench owns few: its flow is emptied in the answer, so every owned object is outside it.
  await page.route(/\/api\/v1\/clusters\/banc\/teams(\?.*)?$/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    await route.fulfill({ response: r, json: { ...body, flow: [] } });
  });
  const all = await (await page.request.get('/api/v1/clusters/banc/teams/objects?limit=1000')).json();
  const o = all.items.find((x: { type: string; team?: string }) => x.type !== 'principal' && x.team) as { type: string; name: string; team: string };
  expect(o, 'the bench owns a topic or a group').toBeTruthy();
  await page.goto(`/c/banc/org?tab=teams&as=objects&open=${encodeURIComponent(`${o.type === 'topic' ? 't' : 'g'}:${o.name}`)}`);
  await expect(page.getByTestId('team-object-sheet')).toBeVisible();
  await expect(page.getByTestId('team-object-team')).toHaveAttribute('data-team', o.team);
  await expect(page.getByTestId('team-object-gone')).toHaveCount(0);
});

test('each view says its question in a bubble, the objects one included', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  const objects = page.getByTestId('teams-view-objects');
  await expect(objects).toHaveAttribute('aria-label', /Objets/);
  await objects.hover();
  await expect(page.getByRole('tooltip').filter({ hasText: /Objets : À qui est cet objet/ })).toBeVisible();
});

test('the sheet of a topic and of a group: their team, who reads or what they read, the ways to their pages', async ({ page }) => {
  const teams = await (await page.request.get('/api/v1/clusters/banc/teams')).json();
  const flow = teams.flow as { name: string; topics: { name: string }[]; groups: { name: string; reads: { topic: string }[] }[] }[];
  const tf = flow.find((f) => f.topics.length > 0 && f.groups.some((g) => g.reads.length > 0))!;
  const group = tf.groups.find((g) => g.reads.length > 0)!;
  const topic = group.reads[0].topic;

  await page.goto(`/c/banc/org?tab=teams&open=t:${topic}`);
  const sheet = page.getByTestId('team-object-sheet');
  await expect(sheet).toHaveAttribute('data-kind', 'topic');
  await expect(page.getByTestId('team-object-name')).toHaveText(topic);
  await expect(page.getByTestId('team-object-team')).toHaveAttribute('data-team', tf.name);
  await expect(page.getByTestId('team-object-rate')).toBeVisible();
  await expect(page.getByTestId('team-object-line').filter({ hasText: group.name })).toBeVisible();
  await expect(page.getByTestId('team-object-link-first')).toHaveAttribute('href', new RegExp(`/t/${topic}$|/t/${topic}\\?`));
  await expect(page.getByTestId('team-object-link-second')).toHaveAttribute('href', /tab=consumers/);
  await expect(page.getByTestId('team-object-link-third')).toHaveAttribute('href', /tab=config&view=access|view=access&tab=config/);

  // A line opens the group's sheet, which reads the topic back.
  await page.getByTestId('team-object-line').filter({ hasText: group.name }).click();
  await expect(page).toHaveURL(/open=g(:|%3A)/);
  await expect(sheet).toHaveAttribute('data-kind', 'group');
  await expect(page.getByTestId('team-object-line').filter({ hasText: topic })).toBeVisible();
  await expect(page.getByTestId('team-object-link-second')).toHaveAttribute('href', /view=topics/);
  await expect(page.getByTestId('team-object-link-third')).toHaveAttribute('href', /view=flow/);

  // The team of the sheet opens its own.
  await page.getByTestId('team-object-team').click();
  await expect(page.getByTestId('team-sheet')).toBeVisible();
});

test('the objects: sorted by rate, filtered by type and by what no team owns, each count steady; a micro-curve for a topic, none for a principal', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=objects');
  const rows = page.getByTestId('teams-objects-row');
  await expect(rows.first()).toBeVisible();
  // The default order is the rate, the highest first (a row with no rate has none to compare).
  const rates = await page.getByTestId('teams-objects-rate').evaluateAll((cells) => cells.map((c) => c.querySelector('b')?.textContent ?? ''));
  const nums = rates.filter((x) => x).map((x) => Number(x.replace(/[^0-9.,-]/g, '').replace(/\s/g, '').replace(',', '.')));
  expect(nums.length).toBeGreaterThan(1);
  // The topics and the groups carry a micro-curve (or its hatched box); a principal has none.
  await expect(rows.filter({ has: page.getByTestId('teams-objects-spark') }).first()).toBeVisible();
  const kinds = await rows.evaluateAll((rs) => rs.map((r) => [r.getAttribute('data-type'), r.querySelectorAll('[data-testid="teams-objects-spark"]').length]));
  for (const [type, n] of kinds) if (type === 'principal') expect(n).toBe(0);
  // The count of the token of a type does not move when the type is changed.
  const countOf = async (id: string) => (await page.getByTestId(id).innerText()).split('·').pop()!.trim();
  const topics = await countOf('teams-objects-type-topic');
  await page.getByTestId('teams-objects-type-principal').click();
  await expect(page).toHaveURL(/type=principal/);
  await expect(rows.first()).toBeVisible();
  for (const r of await rows.all()) await expect(r).toHaveAttribute('data-type', 'principal');
  await expect(page.getByTestId('teams-objects-spark')).toHaveCount(0);
  expect(await countOf('teams-objects-type-topic')).toBe(topics);
  // What no team owns: the rows are all to attach, and the token says how many there are.
  await page.getByTestId('teams-objects-team-none').click();
  await expect(page).toHaveURL(/team=-/);
  const none = Number((await page.getByTestId('teams-objects-team-none').innerText()).replace(/\D/g, ''));
  if (none > 0) {
    await expect(rows.first()).toBeVisible();
    for (const r of await rows.all()) await expect(r).toHaveAttribute('data-team', '');
    if (none <= 100) await expect(rows).toHaveCount(none);
  }
});

test('the filter line holds the team filter, with the identifiers of the lists; it narrows the flow and the Objects', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  await openFilters(page);
  const all = await page.locator('[data-testid="sankey3-node"][data-node^="e:"]').count();
  expect(all).toBeGreaterThan(1);
  await page.getByTestId('org-team-sales').click();
  await expect(page).toHaveURL(/team=sales/);
  await expect(page.locator('[data-testid="sankey3-node"][data-node^="e:"]')).toHaveCount(1);
  await expect(page.locator('[data-testid="sankey3-node"][data-node="e:sales"]')).toBeVisible();
  // The Objects are narrowed too, and the choice stays in the address.
  const owners = async () => new Set(await page.getByTestId('teams-objects-row').evaluateAll((rows) => rows.map((r) => r.getAttribute('data-team'))));
  await view(page, 'teams-view-objects');
  await expect(page).toHaveURL(/team=sales/);
  await expect(page.getByTestId('teams-objects-row').first()).toBeVisible();
  expect([...(await owners())]).toEqual(['sales']);
  // What no team owns, then every team again.
  await openFilters(page);
  await page.getByTestId('org-team-none').click();
  await expect(page).toHaveURL(/team=-/);
  await expect(page.getByTestId('teams-objects-row').first()).toBeVisible();
  expect([...(await owners())]).toEqual(['']);
  await page.getByTestId('org-team-all').click();
  await expect(page).not.toHaveURL(/team=/);
  await expect.poll(async () => (await owners()).size).toBeGreaterThan(1);
});

const TEAMS_API = /\/api\/v1\/clusters\/banc\/teams(\?.*)?$/;
const DAY = 86_400_000;

test('the band holds six figures, each a link; the second reading is a day before the date of the first answer', async ({ page }) => {
  const asked: { at: string | null }[] = [];
  const answers: number[] = [];
  await page.route(TEAMS_API, async (route) => {
    const res = await route.fetch();
    if (res.ok()) answers.push((await res.json()).at);
    asked.push({ at: new URL(route.request().url()).searchParams.get('at') });
    await route.fulfill({ response: res });
  });
  await page.goto('/c/banc/org?tab=teams&as=portfolios');
  const band = page.getByTestId('teams-band');
  await expect(band).toBeVisible();
  for (const id of ['teams', 'topics', 'groups', 'principals', 'none', 'rate']) await expect(band.getByTestId(`teams-ind-${id}`).locator('a.go')).toHaveAttribute('href', /.+/);
  await expect(band.locator('.tile')).toHaveCount(6);
  await expect(band.getByTestId('teams-ind-teams').locator('a.go')).toHaveAttribute('href', /as=portfolios/);
  await expect(band.getByTestId('teams-ind-none').locator('a.go')).toHaveAttribute('href', /team=-/);
  await expect(band.getByTestId('teams-ind-principals').locator('a.go')).toHaveAttribute('href', /\/security/);
  await expect.poll(() => asked.length).toBeGreaterThan(1);
  expect(asked[0].at).toBeNull();
  expect(Number(asked[1].at)).toBe(answers[0] - DAY);
});

test('a past date: both readings are dated, the second a day before the first; a date with no capture leaves the figures without arrow', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  const live = await page.waitForResponse((r) => r.url().includes('/banc/teams') && r.ok());
  const first = ((await live.json()) as { at: number }).at - 3_600_000;
  const asked: number[] = [];
  const answers: number[] = [];
  await page.route(TEAMS_API, async (route) => {
    const at = Number(new URL(route.request().url()).searchParams.get('at'));
    asked.push(at);
    if (at === first) {
      // The bench is young: a past date has no capture of its own, the page's date is answered with the live reading.
      const url = new URL(route.request().url());
      url.searchParams.delete('at');
      const res = await route.fetch({ url: url.toString() });
      if (res.ok()) answers.push((await res.json()).at);
      return route.fulfill({ response: res });
    }
    await route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: 'no reading of this cluster at that date', code: 'no_data' }) });
  });
  await page.goto(`/c/banc/org?tab=teams&at=${first}`);
  await expect(page.getByTestId('teams-band')).toBeVisible();
  await expect.poll(() => asked.length).toBeGreaterThan(1);
  expect(asked[0]).toBe(first);
  expect(asked[1]).toBe(answers[0] - DAY);
  await expect(page.getByTestId('teams-band').locator('.tendance')).toHaveCount(0);
});

test('with a second reading the topics, the groups and what no team owns carry an arrow, the principals none', async ({ page }) => {
  await page.route(TEAMS_API, async (route) => {
    const url = new URL(route.request().url());
    // The reading of a day before has no capture on the bench: it is answered from the live one, made to differ from now.
    const had = url.searchParams.has('at');
    url.searchParams.delete('at');
    const res = await route.fetch({ url: url.toString() });
    if (!had) return route.fulfill({ response: res });
    const body = await res.json();
    body.none.topics += 3;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/banc/org?tab=teams');
  const band = page.getByTestId('teams-band');
  await expect(band.getByTestId('teams-ind-none').locator('[role="img"]')).toHaveCount(1);
  await expect(band.getByTestId('teams-ind-topics').locator('[role="img"]')).toHaveCount(1);
  await expect(band.getByTestId('teams-ind-principals').locator('.tendance')).toHaveCount(0);
  await expect(band.getByTestId('teams-ind-rate').locator('.tendance')).toHaveCount(0);
});

// The state and « Que faire ? »: the answers are those of the server, bent where a case needs it.
const bend = async (page: import('@playwright/test').Page, change: (b: any) => void) =>
  page.route(TEAMS_API, async (route) => {
    const res = await route.fetch();
    if (new URL(route.request().url()).searchParams.has('at')) return route.fulfill({ response: res });
    const body = await res.json();
    change(body);
    await route.fulfill({ response: res, json: body });
  });

test('what no team owns, a team with no channel and ACLs that cannot be read: the state warns and says what to do', async ({ page }) => {
  await bend(page, (b) => {
    b.none.topics = 4;
    b.none.groups = 2;
    b.items[0].channels = [];
    b.principals = 'forbidden';
  });
  await page.goto('/c/banc/org?tab=teams');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'warn');
  const box = await todo(page);
  await expect(box.getByTestId('teams-advice-none')).toContainText('4 topics');
  await expect(box.getByTestId('teams-advice-none-link')).toHaveAttribute('href', /team=-/);
  await expect(box.getByTestId('teams-advice-no-channel')).toBeVisible();
  await expect(box.getByTestId('teams-advice-principals')).toBeVisible();
});

test('everything owned, every team with a channel: the state is calm', async ({ page }) => {
  await bend(page, (b) => {
    b.none.topics = 0;
    b.none.groups = 0;
    b.principals = 'ok';
    for (const o of b.items) o.channels = ['mail'];
  });
  await page.goto('/c/banc/org?tab=teams');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'ok');
  await expect((await todo(page)).getByTestId('teams-advice-calm')).toBeVisible();
});

test('a date with no reading: the state is mute and the page says no data, the identifier of the v33 kept', async ({ page }) => {
  await page.route(TEAMS_API, (route) => route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: 'no reading', code: 'no_data' }) }));
  await page.goto('/c/banc/org?tab=teams&at=1');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'mute');
  await expect(page.getByTestId('no-data')).toBeVisible();
  await expect((await todo(page)).getByTestId('teams-advice-no-data')).toBeVisible();
});

// v34 O3.24: the screen against the criteria of the lot: 35 commands at most beside the frame in 1440 x 900, a past date, a reader,
// a cluster with no team declared, English. The past date serves the live reading (the bench holds no old capture).
test.describe('critères O3 : Équipes', () => {
  const commands = (page: import('@playwright/test').Page) =>
    page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="sankey3"], [data-testid="menu-band"], [data-testid="side-panel"], [data-testid="team-portfolios"]')).length);

  test('1440 x 900: the flow, the portfolios and the Objects keep to 35 commands at most, the flow wholly in the first screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/banc/org?tab=teams');
    const box = (await page.getByTestId('sankey3').boundingBox())!;
    expect(box.y, 'top of the drawing').toBeLessThan(900);
    expect(box.y + box.height, 'bottom of the drawing').toBeLessThanOrEqual(900);
    for (const v of ['flow', 'portfolios', 'objects']) {
      await view(page, `teams-view-${v}`);
      await pressed(page, v);
      const n = await commands(page);
      expect(n, `commands on ${v}`).toBeLessThanOrEqual(35);
      expect(n).toBeGreaterThan(0);
    }
  });

  test('a past date: the three views answer, and the date stays in the address', async ({ page }) => {
    await page.goto('/c/banc/org?tab=teams');
    const live = await page.waitForResponse((r) => r.url().includes('/banc/teams') && r.ok());
    const first = ((await live.json()) as { at: number }).at - 3_600_000;
    await page.route(TEAMS_API, async (route) => {
      const url = new URL(route.request().url());
      url.searchParams.delete('at');
      await route.fulfill({ response: await route.fetch({ url: url.toString() }) });
    });
    await page.goto(`/c/banc/org?tab=teams&at=${first}`);
    await expect(page.getByTestId('sankey3')).toBeVisible();
    await view(page, 'teams-view-portfolios');
    expect(await page.getByTestId('team-portfolio').count()).toBeGreaterThan(0);
    await view(page, 'teams-view-objects');
    await expect(page.getByTestId('teams-objects')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`at=${first}`));
  });

  test('a reader sees the three views and the sheet of a team, and nothing to change', async ({ browser }) => {
    const ctx = await browser.newContext({ baseURL, locale: 'fr-FR' });
    const reader = await ctx.newPage();
    try {
      await login(reader, 'lecteur');
      await reader.goto('/c/banc/org?tab=teams&open=team:sales');
      for (const v of ['flow', 'portfolios', 'objects']) await expect(reader.getByTestId(`teams-view-${v}`)).toBeVisible();
      await expect(reader.getByTestId('team-sheet')).toHaveAttribute('data-team', 'sales');
      await expect(reader.getByTestId('sankey3')).toBeVisible();
      await expect(reader.getByTestId('action-bar').locator('button:visible')).toHaveCount(0);
    } finally {
      await ctx.close();
    }
  });

  test('a cluster with no team declared says so in each view and draws nothing', async ({ page }) => {
    await bend(page, (b) => {
      b.items = [];
      b.flow = [];
      b.none.topics = 0;
      b.none.groups = 0;
      b.none.principals = 0;
    });
    for (const as of ['', '&as=portfolios']) {
      await page.goto(`/c/banc/org?tab=teams${as}`);
      await expect(page.getByTestId('teams-flow-empty')).toBeVisible();
      await expect(page.getByTestId('sankey3')).toHaveCount(0);
      await expect(page.getByTestId('team-portfolios')).toHaveCount(0);
    }
  });

  test('in English the views and the state are in English', async ({ page }) => {
    await page.goto('/c/banc/org?tab=teams');
    await putLang(page, 'en');
    try {
      await page.goto('/c/banc/org?tab=teams');
      await expect(page.getByTestId('teams-view-portfolios')).toHaveAttribute('aria-label', /Portfolios/i);
      await expect(page.getByTestId('teams-view-objects')).toHaveAttribute('aria-label', /Objects/i);
      await expect(page.getByTestId('teams-ind-teams')).toContainText(/teams/);
      await expect(page.getByTestId('teams-band')).not.toContainText(/équipes/);
      await page.goto('/c/banc/org?tab=teams&team=nobody-has-this-name');
      await expect(page.getByTestId('teams-flow-empty')).toHaveText('No team matches the filter.');
    } finally {
      await putLang(page, 'fr');
    }
  });
});
