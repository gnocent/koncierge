import { test, expect } from '@playwright/test';
import { login, putLang } from './helpers';
import { baseURL } from './ports';
import { todo, view } from './frame-helpers';

// Teams, v34: the views of the page and the address that holds them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const pressed = async (page: import('@playwright/test').Page, id: string) =>
  expect(page.getByTestId(`teams-view-${id}`)).toHaveAttribute('aria-pressed', 'true');

type FirstPage = import('@playwright/test').Page;

const firstBands = (page: FirstPage) => page.getByTestId('team-band');
// Chosen, a band's name says that a second click shows it alone.
const firstBand = (page: FirstPage, name: string) => page.locator(`[data-testid="team-band"]:is([aria-label="${name}"], [aria-label="${name}, à activer encore pour ne montrer que lui"])`);
const firstRow = (page: FirstPage, team: string) => page.locator(`[data-testid="teams-row"][data-team="${team}"]`);
const firstTeams = async (page: FirstPage) => (await page.request.get('/api/v1/clusters/banc/teams?objects=true')).json();
const firstBubble = (page: FirstPage) => page.locator('.tip-bubble');

test('the axes and the views are in the address: a view keeps the team and the choice, the axis lets go of the team', async ({ page }) => {
  // An address of the old screen is translated on arrival.
  await page.goto('/c/banc/org?tab=teams&team=sales&open=team:sales');
  await expect(page).toHaveURL(/lu=team(:|%3A)sales/);
  await expect(page).not.toHaveURL(/open=/);
  await pressed(page, 'drawing');
  await expect(page).not.toHaveURL(/as=/);

  await view(page, 'teams-view-table');
  await expect(page).toHaveURL(/as=table/);
  await pressed(page, 'table');
  await expect(page).toHaveURL(/team=sales/);
  await expect(page).toHaveURL(/lu=team(:|%3A)sales/);

  await view(page, 'teams-view-drawing');
  await expect(page).not.toHaveURL(/as=/);
  await pressed(page, 'drawing');
  await expect(page).toHaveURL(/team=sales/);

  await view(page, 'teams-object');
  await expect(page).toHaveURL(/by=object/);
  await expect(page).not.toHaveURL(/team=/);
  await expect(page).toHaveURL(/lu=team(:|%3A)sales/);

  await view(page, 'teams-team');
  await expect(page).not.toHaveURL(/by=/);
  await pressed(page, 'drawing');
  await expect(page).toHaveURL(/lu=team(:|%3A)sales/);
});

test('the drawing is the view of office: a band per team, those of the config first, a team with no channel marked', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  await pressed(page, 'drawing');
  const owned = await firstTeams(page);
  const items = owned.items as { name: string; channels?: string[] }[];
  expect(items.length).toBeGreaterThan(0);
  await expect(firstBands(page)).toHaveCount(items.length + 1);
  const drawn = await firstBands(page).evaluateAll((l) => l.map((e) => e.getAttribute('aria-label')));
  expect(drawn).toEqual([...items.map((o) => o.name), 'À personne']);
  await expect(page.getByTestId('team-topic').first()).toBeVisible();
  const silent = items.filter((o) => !o.channels?.length);
  expect(silent.length, 'the bench has a team nobody is told of').toBeGreaterThan(0);
  for (const o of items) {
    if (o.channels?.length) await expect(firstBand(page, o.name)).not.toContainText('aucun canal');
    else await expect(firstBand(page, o.name)).toContainText('aucun canal');
  }
  // The legend knows two levels of reading: there is no refusal here.
  const legend = page.getByTestId('org').locator('ul.legende');
  await expect(legend).toContainText('lu par la même équipe');
  await expect(legend).toContainText('par une autre');
  await expect(legend).not.toContainText(/refus/i);
  // The objects are one click away, the inventory is there.
  await view(page, 'teams-object');
  await expect(page.getByTestId('teams-objects')).toBeVisible();
  await expect(page.getByTestId('teams-objects-row').first()).toBeVisible();
});

test('a search that keeps nothing says so and draws nothing; a team the address names and nobody has hides nothing', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&team=nobody-has-this-name');
  await expect(firstBand(page, 'sales')).toBeVisible();
  await expect(page.getByTestId('teams-opened')).toHaveCount(0);
  await page.getByTestId('org').getByRole('searchbox').fill('nobody-has-this-name');
  await expect(page.getByTestId('teams-nomatch')).toBeVisible();
  await expect(firstBands(page)).toHaveCount(0);
  await page.getByTestId('teams-nomatch-clear').click();
  await expect(firstBand(page, 'sales')).toBeVisible();
});

test('a click on a team, a topic or a group picks it and names it in `lu`; Escape lets it go', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  for (const [testid, form] of [
    ['team-band', /lu=team(:|%3A)/],
    ['team-topic', /lu=topic(:|%3A)/],
    ['team-group', /lu=group(:|%3A)/],
  ] as const) {
    // The first band: a team, not what is nobody's, which the screen chooses by itself.
    const node = page.getByTestId(testid).first();
    await node.click();
    await expect(page).toHaveURL(form);
    await expect(node).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/lu=/);
    await expect(node).toHaveAttribute('aria-pressed', 'false');
  }
});

test('an object `lu` names is drawn picked on arrival, one that is not drawn picks nothing', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&lu=team:sales');
  await expect(firstBand(page, 'sales')).toHaveAttribute('aria-pressed', 'true');
  await page.goto('/c/banc/org?tab=teams&lu=topic:no-such-topic');
  await expect(firstBand(page, 'sales')).toBeVisible();
  await expect(page.getByTestId('team-object-gone')).toBeVisible();
  for (const testid of ['team-band', 'team-topic', 'team-group'])
    await expect(page.locator(`[data-testid="${testid}"][aria-pressed="true"]`)).toHaveCount(0);
});

test('the ribbons carry their bubble text, and those of the group picked are outlined; the legend tells them', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  const owned = await firstTeams(page);
  const g = (owned.groups as { name: string; team?: string; reads: { topic: string }[] }[]).find((x) => x.team === 'sales' && x.reads.length)!;
  expect(g, 'a consumer group of sales reads something').toBeTruthy();
  const drawing = page.getByTestId('org');
  const written = drawing.locator('g:has(> path[opacity])').first();
  await written.dispatchEvent('mouseenter');
  await expect(firstBubble(page)).toContainText(/msg\/s\sécrits/);
  await written.dispatchEvent('mouseleave');
  await expect(drawing.locator('path.on')).toHaveCount(0);
  await page.locator(`[data-testid="team-group"][aria-label^="${g.name},"]`).click();
  await expect(drawing.locator('path.on').first()).toBeAttached();
  await drawing.locator('g:has(> path.on)').first().dispatchEvent('mouseenter');
  await expect(firstBubble(page)).toContainText(`${g.name} lit `);
  await expect(drawing.locator('ul.legende')).toContainText('écrit');
});

test('the line of the others leads to the objects, filtered by its team and its type', async ({ page }) => {
  // The bench owns too little for a band to fold: topics are added to the answer of the drawing, and the team is opened (seven lines at most).
  await page.route(/\/api\/v1\/clusters\/banc\/teams(\?.*)?$/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const more = Array.from({ length: 10 }, (_, i) => ({ name: `more-${i}`, team: 'sales', partitions: 1 }));
    await route.fulfill({ response: r, json: { ...body, topics: [...(body.topics ?? []), ...more] } });
  });
  await page.goto('/c/banc/org?tab=teams&team=sales');
  const more = page.locator('[data-testid="team-more-topics"], [data-testid="team-more-groups"]').first();
  await expect(more).toBeVisible();
  await more.click();
  await expect(page).toHaveURL(/by=object/);
  await expect(page).toHaveURL(/type=(topic|group)/);
  await expect(page.getByTestId('teams-objects')).toBeVisible();
  // The team of the line is the filter: every row of the page is its own.
  const url = new URL(page.url()).searchParams;
  const team = url.get('team')!;
  expect(team).toBeTruthy();
  await expect(page.getByTestId('teams-objects-row').first()).toBeVisible();
  for (const row of await page.getByTestId('teams-objects-row').all()) {
    await expect(row).toHaveAttribute('data-team', team === '-' ? '' : team);
    await expect(row).toHaveAttribute('data-type', url.get('type')!);
  }
});

test('the table: a row for each team with its topics, its bar and its rate, a click chooses the team in the address', async ({ page }) => {
  // The address of the portfolios is that of the table now.
  await page.goto('/c/banc/org?tab=teams&as=portfolios');
  await expect(page).toHaveURL(/as=table/);
  await pressed(page, 'table');
  const owned = await firstTeams(page);
  const items = owned.items as { name: string; topics: number; technical?: number; rate?: number; topic_names?: string[] }[];
  await expect(page.getByTestId('teams-row')).toHaveCount(items.length + 1);
  const sales = items.find((o) => o.name === 'sales')!;
  await expect(firstRow(page, 'sales').locator('td[data-col="topics"]')).toHaveText(String(sales.topics));
  await expect(firstRow(page, 'sales').locator('td[data-col="rate"]')).toContainText(/\d/);
  await expect(firstRow(page, 'sales').locator('td[data-col="rate"] .track')).toHaveCount(sales.rate === undefined ? 0 : 1);
  await expect(page.locator('th[data-head="rate"]')).toContainText('Écrit, msg/s');
  // The names of what a team owns are under the pointer.
  await firstRow(page, 'sales').locator('td[data-col="name"]').hover();
  await expect(firstBubble(page)).toContainText(sales.topic_names![0]);

  await firstRow(page, 'sales').click();
  await expect(page).toHaveURL(/lu=team(:|%3A)sales/);
  await expect(firstRow(page, 'sales')).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByTestId('team-sheet')).toHaveAttribute('data-team', 'sales');
  const other = items.find((o) => o.name !== 'sales')!;
  await firstRow(page, other.name).click();
  await expect(firstRow(page, other.name)).toHaveAttribute('aria-selected', 'true');
  await expect(firstRow(page, 'sales')).toHaveAttribute('aria-selected', 'false');
});

test('the table says the state of the principals: those no ACL names, and a team nobody is told of', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=table');
  const owned = await firstTeams(page);
  const items = [...owned.items, owned.none] as { name: string; principals_without_acl?: number; channels?: string[] }[];
  await expect(page.getByTestId('teams-row')).toHaveCount(items.length);
  for (const o of items) {
    const row = firstRow(page, o.name);
    const n = o.principals_without_acl;
    await page.mouse.move(0, 0);
    if (n === undefined) {
      if (owned.principals !== 'ok') await expect((await todo(page)).getByTestId('teams-advice-principals')).toBeVisible();
    } else {
      await row.locator('td[data-col="accounts"]').hover();
      if (n > 0) await expect(firstBubble(page)).toHaveText(`${n} sans aucune ACL.`);
      else await expect(firstBubble(page)).toBeHidden();
    }
    const told = row.locator('td[data-col="told"]');
    if (o.name !== '' && !o.channels?.length) await expect(told).toHaveText('aucun canal');
    else await expect(told).not.toHaveText('aucun canal');
  }
});

test('the table keeps every team when the address names one nobody has', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=table&team=nobody-has-this-name');
  const owned = await firstTeams(page);
  await expect(page.getByTestId('teams-row')).toHaveCount((owned.items as unknown[]).length + 1);
});

test('the sheet of a team in the column of the right: what it owns, its channel, its ways, the search, Escape', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  await firstBand(page, 'sales').click();
  const sheet = page.getByTestId('team-sheet');
  await expect(sheet).toHaveAttribute('data-team', 'sales');
  await expect(page.getByTestId('team-sheet-name')).toHaveText('sales');
  await expect(page.getByTestId('team-sheet-topics')).toHaveText('2');
  await expect(page.getByTestId('team-sheet-groups')).toHaveText('3');
  await expect(page.getByTestId('team-sheet-principals')).toHaveText('4');
  // Its topics are named in its band.
  await expect(page.locator('[data-testid="team-topic"][aria-label="clickstream, sales"]')).toBeVisible();
  await expect(page.getByTestId('team-channels')).toHaveText('aucun canal');
  await expect(page.getByTestId('team-topics-link')).toHaveAttribute('href', /tab=topics&team=sales/);
  await expect(page.getByTestId('team-groups-link')).toHaveAttribute('href', /tab=groups&team=sales/);
  await expect(page.getByTestId('team-security-link')).toHaveAttribute('href', /\/security\?.*team=sales/);
  await expect(page.getByTestId('team-notes-link')).toHaveAttribute('href', /tab=notes&about=team(:|%3A)sales/);
  await expect(page.getByTestId('team-channels-link')).toHaveAttribute('href', /\/alerts\?view=channels/);

  // Escape lets go of the choice: the screen is back to what is nobody's.
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/lu=/);
  await expect(page.getByTestId('team-sheet')).not.toHaveAttribute('data-team', 'sales');
  // The team alone: the search keeps its band and no other.
  await page.getByTestId('org').getByRole('searchbox').fill('sales');
  await expect(firstBand(page, 'sales')).toBeVisible();
  await expect(firstBands(page)).toHaveCount(1);
  // The address of a team opens it, and its chip closes it.
  await page.goto('/c/banc/org?tab=teams&team=sales');
  await expect(sheet).toHaveAttribute('data-team', 'sales');
  await page.getByTestId('teams-opened').click();
  await expect(page).not.toHaveURL(/team=/);
});

test('the sheet of what no team owns says it is to attach and has no notes or channels link', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&open=team:');
  await expect(page.getByTestId('team-sheet-name')).toContainText('À personne');
  await expect(page.getByTestId('team-channels')).toContainText('personne');
  await expect(page.getByTestId('team-give')).toBeVisible();
  await expect(page.getByTestId('team-sheet-topics')).toContainText('3');
  await expect(page.getByTestId('team-notes-link')).toHaveCount(0);
  await expect(page.getByTestId('team-channels-link')).toHaveCount(0);
  // Its topics are those that no team owns.
  await page.getByTestId('team-topics-link').click();
  await expect(page).toHaveURL(/team=-/);
});

test('a row of the objects opens its sheet at the right, and Escape lets go of it', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&as=objects&type=topic');
  const row = page.getByTestId('teams-objects-row').first();
  await expect(row).toBeVisible();
  const name = (await row.getAttribute('data-name'))!;
  await row.locator('td').nth(1).click();
  await expect(page).toHaveURL(/lu=topic(:|%3A)/);
  await expect(page.getByTestId('team-object-sheet')).toHaveAttribute('data-kind', 'topic');
  await expect(page.getByTestId('team-object-name')).toHaveText(name);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/lu=/);
  // The old address of a team in this view opens the team, beside the objects.
  await page.goto('/c/banc/org?tab=teams&as=objects&open=team:sales');
  await expect(page.getByTestId('teams-objects')).toBeVisible();
  await expect(page).toHaveURL(/lu=team(:|%3A)sales/);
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
  await expect(page.getByTestId('team-object-team')).toHaveText(o.team);
  await expect(page.getByTestId('team-object-gone')).toHaveCount(0);
});

const secondApi = /\/api\/v1\/clusters\/banc\/teams(\?.*)?$/;
const secondDay = 86_400_000;
type SecondPage = import('@playwright/test').Page;

// The answers are those of the server, bent where a case needs it.
const secondBend = async (page: SecondPage, change: (b: any) => void) =>
  page.route(secondApi, async (route) => {
    const res = await route.fetch();
    if (new URL(route.request().url()).searchParams.has('at')) return route.fulfill({ response: res });
    const body = await res.json();
    change(body);
    await route.fulfill({ response: res, json: body });
  });

// The bench is young: the day before is only asked when the history of the cluster goes back that far.
const secondHistory = async (page: SecondPage) =>
  page.route(/\/api\/v1\/clusters(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const c of body.items) c.history_from = Date.now() - 10 * secondDay;
    await route.fulfill({ response: res, json: body });
  });

const secondRead = async (page: SecondPage) => (await page.request.get('/api/v1/clusters/banc/teams?objects=true')).json();

/** By object, narrowed to one name, then its row chosen. */
const secondPick = async (page: SecondPage, type: 'topic' | 'group', name: string) => {
  await page.goto(`/c/banc/org?tab=teams&by=object&type=${type}&q=${encodeURIComponent(name)}`);
  await page.locator(`[data-testid="teams-objects-row"][data-name="${name}"] td`).nth(1).click();
};

test('a row of the objects with no rate opens its sheet with its team, its rate not measured', async ({ page }) => {
  const read = await secondRead(page);
  const o = read.topics.find((x: { team?: string }) => x.team) as { name: string; team: string };
  expect(o, 'the bench owns a topic').toBeTruthy();
  await secondBend(page, (b) => delete b.topics.find((x: { name: string }) => x.name === o.name).rate);
  await secondPick(page, 'topic', o.name);
  await expect(page.getByTestId('team-object-sheet')).toHaveAttribute('data-object', o.name);
  await expect(page.getByTestId('team-object-team')).toHaveText(o.team);
  // Not measured is a dash, never 0.
  await expect(page.getByTestId('team-object-rate')).toHaveText('–');
  await expect(page.getByTestId('team-object-gone')).toHaveCount(0);
});

test('the line of choice says its question, its two axes and its two views', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams');
  const line = page.getByTestId('teams-line');
  await expect(line).toContainText('À qui');
  await expect(line).toContainText('Par équipe');
  await expect(line).toContainText('Par objet');
  await expect(page.getByTestId('teams-view-drawing')).toHaveAttribute('aria-label', 'Dessin');
  await expect(page.getByTestId('teams-view-table')).toHaveAttribute('aria-label', 'Tableau');
});

test('the sheet of a topic and of a group: their team, who reads or what they read, the ways to their pages', async ({ page }) => {
  const read = await secondRead(page);
  const owned = (n: string) => (read.topics as { name: string; team?: string; rate?: number }[]).find((x) => x.name === n && x.team);
  const group = (read.groups as { name: string; reads: { topic: string }[] }[]).find((g) => g.reads.some((r) => owned(r.topic)))!;
  const topic = owned(group.reads.find((r) => owned(r.topic))!.topic)!;

  await secondPick(page, 'topic', topic.name);
  const sheet = page.getByTestId('team-object-sheet');
  await expect(sheet).toHaveAttribute('data-kind', 'topic');
  await expect(page.getByTestId('team-object-name')).toHaveText(topic.name);
  await expect(page.getByTestId('team-object-team')).toHaveText(topic.team!);
  await expect(page.getByTestId('team-object-rate')).toContainText('msg/s');
  await expect(sheet.locator('dt').filter({ hasText: group.name })).toHaveCount(1);
  await expect(page.getByTestId('team-object-link-first')).toHaveAttribute('href', new RegExp(`/t/${topic.name}$|/t/${topic.name}\\?`));
  await expect(page.getByTestId('team-object-link-second')).toHaveAttribute('href', new RegExp(`tab=groups&topic=${topic.name.replaceAll('.', '\\.')}`));
  await expect(page.getByTestId('team-object-link-third')).toHaveAttribute('href', /\/security\?.*type=topic/);

  // The group's own sheet reads the topic back.
  await secondPick(page, 'group', group.name);
  await expect(page).toHaveURL(/lu=group(:|%3A)/);
  await expect(sheet).toHaveAttribute('data-kind', 'group');
  await expect(sheet.locator('dt').filter({ hasText: topic.name })).toHaveCount(1);
  await expect(page.getByTestId('team-object-link-second')).toHaveAttribute('href', /view=topics/);
  await expect(page.getByTestId('team-object-link-third')).toHaveAttribute('href', /\/flow\?.*group=/);

  // The team of the sheet opens its own.
  await secondPick(page, 'topic', topic.name);
  await sheet.getByRole('link', { name: topic.team!, exact: true }).click();
  await expect(page.getByTestId('team-sheet')).toHaveAttribute('data-team', topic.team!);
});

test('the objects: sorted by rate, filtered by type and by what no team owns, each count steady; the principals are on Security', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&by=object');
  const rows = page.getByTestId('teams-objects-row');
  await expect(rows.first()).toBeVisible();
  await page.getByTestId('sort-rate').click();
  await expect(page).toHaveURL(/sort=rate/);
  await expect(page).toHaveURL(/desc=true/);
  const served = (await (await page.request.get('/api/v1/clusters/banc/teams/objects?type=topic,group&sort=rate&desc=true&limit=1000')).json()).items as { name: string; rate?: number }[];
  const rank = new Map(served.map((o, i) => [o.name, i]));
  expect(served.filter((o) => o.rate !== undefined).length).toBeGreaterThan(1);
  const measured = served.flatMap((o) => (o.rate === undefined ? [] : [o.rate]));
  expect(measured).toEqual([...measured].sort((a, b) => b - a));
  // The rates move between two readings: the table and this answer agree on the first row's side of the list.
  await expect.poll(async () => rank.get((await rows.first().getAttribute('data-name'))!)).toBeLessThan(served.length / 2);
  // The curve is a column folded by default: none is drawn until it is chosen.
  await expect(page.getByTestId('teams-objects-spark')).toHaveCount(0);
  // The count of the token of a type does not move when the type is changed.
  const countOf = async (id: string) => (await page.getByTestId(id).locator('b').innerText()).trim();
  const topics = await countOf('teams-objects-type-topic');
  await page.getByTestId('teams-objects-type-group').click();
  await expect(page).toHaveURL(/type=group/);
  await expect(page.locator('[data-testid="teams-objects-row"][data-type="topic"]')).toHaveCount(0);
  await expect(rows.first()).toBeVisible();
  expect(await countOf('teams-objects-type-topic')).toBe(topics);
  // What no team owns: the rows are all to attach, and the token says how many there are.
  await page.goto('/c/banc/org?tab=teams&by=object');
  await page.getByTestId('org-team-none').click();
  await expect(page).toHaveURL(/team=-/);
  const none = Number((await countOf('org-team-none')).replace(/\D/g, ''));
  if (none > 0) {
    await expect(rows.first()).toBeVisible();
    await expect(page.locator('[data-testid="teams-objects-row"]:not([data-team=""])')).toHaveCount(0);
    if (none <= 100) await expect(rows).toHaveCount(none);
  }
  // An old address of the principals lands on the accounts.
  await page.goto('/c/banc/org?tab=teams&as=objects&type=principal');
  await expect(page).toHaveURL(/\/c\/banc\/security\?.*tab=users/);
});

test('the team filter: a team opened on the drawing, the boxes of the list by object', async ({ page }) => {
  await page.goto('/c/banc/org?tab=teams&team=sales');
  await expect(page.getByTestId('teams-opened')).toContainText('sales');
  await expect(page.getByTestId('team-band').first()).toHaveAttribute('aria-label', 'sales');
  await page.getByTestId('teams-opened').click();
  await expect(page).not.toHaveURL(/team=/);

  await page.goto('/c/banc/org?tab=teams&by=object');
  const rows = page.getByTestId('teams-objects-row');
  const owners = async () => new Set(await rows.evaluateAll((rs) => rs.map((r) => r.getAttribute('data-team'))));
  await expect(rows.first()).toBeVisible();
  await page.getByTestId('org-team-sales').click();
  await expect(page).toHaveURL(/team=sales/);
  await expect.poll(async () => [...(await owners())]).toEqual(['sales']);
  // What no team owns, then every team again.
  await page.getByTestId('org-team-sales').click();
  await page.getByTestId('org-team-none').click();
  await expect(page).toHaveURL(/team=-/);
  await expect.poll(async () => [...(await owners())]).toEqual(['']);
  await page.getByTestId('org-team-none').click();
  await expect(page).not.toHaveURL(/team=/);
  await expect.poll(async () => (await owners()).size).toBeGreaterThan(1);
});

test('the band holds the verdict and five figures, each a link; the second reading is a day before the date of the first answer', async ({ page }) => {
  await secondHistory(page);
  const asked: { at: string | null }[] = [];
  const answers: number[] = [];
  await page.route(secondApi, async (route) => {
    const res = await route.fetch();
    if (res.ok()) answers.push((await res.json()).at);
    asked.push({ at: new URL(route.request().url()).searchParams.get('at') });
    await route.fulfill({ response: res });
  });
  await page.goto('/c/banc/org?tab=teams&as=table');
  const band = page.getByTestId('teams-band');
  await expect(band.getByTestId('teams-band-verdict')).toContainText(/topic|consumer group/);
  await expect(band.locator('.figure')).toHaveCount(5);
  for (const [id, to] of [['teams', /as=table/], ['late', /as=table/], ['lent', /\/org\?/], ['principals', /\/security/], ['rate', /by=object/]] as const)
    await expect(band.getByTestId(`summary-${id}`)).toHaveAttribute('href', to);
  await expect.poll(() => asked.length).toBeGreaterThan(1);
  expect(asked[0].at).toBeNull();
  expect(Number(asked[1].at)).toBe((Math.floor(answers[0] / 1000) - 86400) * 1000);
});

test('a past date: both readings are dated, the second a day before the first; a date with no capture says nothing of the day before', async ({ page }) => {
  await secondHistory(page);
  await page.goto('/c/banc/org?tab=teams');
  const live = await page.waitForResponse((r) => r.url().includes('/banc/teams') && r.ok());
  const first = ((await live.json()) as { at: number }).at - 3_600_000;
  // The live screen is left first: its own reading of yesterday must not be counted.
  await page.goto('about:blank');
  const asked: number[] = [];
  await page.route(secondApi, async (route) => {
    const at = Number(new URL(route.request().url()).searchParams.get('at'));
    asked.push(at);
    if (at === first) {
      // The bench is young: a past date has no capture of its own, the page's date is answered with the live reading.
      const url = new URL(route.request().url());
      url.searchParams.delete('at');
      return route.fulfill({ response: await route.fetch({ url: url.toString() }) });
    }
    await route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: 'no reading of this cluster at that date', code: 'no_data' }) });
  });
  await page.goto(`/c/banc/org?tab=teams&at=${first}&lu=team:sales`);
  await expect(page.getByTestId('teams-band')).toBeVisible();
  await expect.poll(() => asked.length).toBeGreaterThan(1);
  expect(asked[0]).toBe(first);
  expect(asked[1]).toBe((Math.floor(first / 1000) - 86400) * 1000);
  await expect(page.getByTestId('team-sheet-rate')).toContainText('msg/s');
  await expect(page.getByTestId('team-sheet-rate')).not.toContainText('→');
});

test('with a second reading the rate of a team says that of the day before; the accounts and the band carry no arrow', async ({ page }) => {
  await secondHistory(page);
  await page.route(secondApi, async (route) => {
    const url = new URL(route.request().url());
    // The reading of a day before has no capture on the bench: it is answered from the live one, made to differ from now.
    const had = url.searchParams.has('at');
    url.searchParams.delete('at');
    const res = await route.fetch({ url: url.toString() });
    if (!had) return route.fulfill({ response: res });
    const body = await res.json();
    body.items.find((o: { name: string }) => o.name === 'sales').rate = 123456;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/banc/org?tab=teams&lu=team:sales');
  await expect(page.getByTestId('team-sheet-rate')).toContainText('→');
  await expect(page.getByTestId('team-sheet-rate')).toContainText(/123/);
  await expect(page.getByTestId('team-sheet-principals')).not.toContainText('→');
  await expect(page.getByTestId('teams-band').locator('[role="img"]')).toHaveCount(0);
});

test('what no team owns, a team with no channel and ACLs that cannot be read: the state warns and says what to do', async ({ page }) => {
  await secondBend(page, (b) => {
    Object.assign(b.summary, { none: 6, none_topics: 4, none_groups: 2 });
    Object.assign(b.none, { topics: 4, groups: 2 });
    delete b.none.worst;
    b.items[0].channels = [];
    b.principals = 'forbidden';
  });
  await page.goto('/c/banc/org?tab=teams');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'warn');
  await expect(page.getByTestId('teams-band-verdict')).toContainText('6 à personne');
  await expect(page.getByTestId('teams-band-verdict')).toContainText('4 topics');
  const box = await todo(page);
  await expect(box.getByTestId('teams-advice-none')).toContainText('6 objets');
  await expect(box.getByTestId('teams-advice-none-link')).toHaveAttribute('href', /lu=team(:|%3A)-/);
  await expect(box.getByTestId('teams-advice-no-channel')).toBeVisible();
  await expect(box.getByTestId('teams-advice-principals')).toBeVisible();
});

test('everything owned, every team with a channel: the state is calm', async ({ page }) => {
  await secondBend(page, (b) => {
    Object.assign(b.summary, { none: 0, none_topics: 0, none_groups: 0, no_channel: 0 });
    Object.assign(b.none, { topics: 0, groups: 0 });
    delete b.none.lag_unknown;
    b.principals = 'ok';
    for (const o of b.items) {
      o.channels = ['mail'];
      delete o.lag_unknown;
    }
  });
  await page.goto('/c/banc/org?tab=teams');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'ok');
  await expect((await todo(page)).getByTestId('teams-advice-calm')).toBeVisible();
});

test('a date with no reading: the state is mute and the page says no data, the identifier of the v33 kept', async ({ page }) => {
  await page.route(secondApi, (route) => route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: 'no reading', code: 'no_data' }) }));
  await page.goto('/c/banc/org?tab=teams&at=1');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'mute');
  await expect(page.getByTestId('no-data')).toBeVisible();
  await expect((await todo(page)).getByTestId('teams-advice-no-data')).toBeVisible();
});

// v34 O3.24: the screen against the criteria of the lot: 35 commands at most beside the frame in 1440 x 900, a past date, a reader,
// a cluster with no team declared, English. The past date serves the live reading (the bench holds no old capture).
test.describe('critères O3 : Équipes', () => {
  // The commands of the lines of a repeated list (rows of a table, bands and tiles of the drawing) do not count.
  const commands = (page: SecondPage) =>
    page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, svg, [data-testid="menu-band"], [data-testid="side-panel"]')).length);
  const forms = [
    ['', 'teams-band'],
    ['&as=table', 'org-teams'],
    ['&by=object', 'teams-objects'],
  ] as const;

  test('1440 x 900: the drawing, the Tableau and the list by object keep to 35 commands at most, the drawing wholly in the first screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/banc/org?tab=teams');
    const drawing = page.getByTestId('org').locator('svg.draw');
    await expect(drawing).toBeVisible();
    const box = (await drawing.boundingBox())!;
    expect(box.y, 'top of the drawing').toBeLessThan(900);
    expect(box.y + box.height, 'bottom of the drawing').toBeLessThanOrEqual(900);
    for (const [form, shown] of forms) {
      await page.goto(`/c/banc/org?tab=teams${form}`);
      await expect(page.getByTestId(shown)).toBeVisible();
      const n = await commands(page);
      expect(n, `commands on ${form || 'the drawing'}`).toBeLessThanOrEqual(35);
      expect(n).toBeGreaterThan(0);
    }
  });

  test('a past date: the drawing, the Tableau and the list by object answer, and the date stays in the address', async ({ page }) => {
    await page.goto('/c/banc/org?tab=teams');
    const live = await page.waitForResponse((r) => r.url().includes('/banc/teams') && r.ok());
    const first = ((await live.json()) as { at: number }).at - 3_600_000;
    await page.route(/\/api\/v1\/clusters\/banc\/teams(\/objects)?(\?.*)?$/, async (route) => {
      const url = new URL(route.request().url());
      url.searchParams.delete('at');
      await route.fulfill({ response: await route.fetch({ url: url.toString() }) });
    });
    await page.goto(`/c/banc/org?tab=teams&at=${first}`);
    await expect(page.getByTestId('org').locator('svg.draw')).toBeVisible();
    await view(page, 'teams-view-table');
    await expect(page.getByTestId('teams-row').first()).toBeVisible();
    await page.getByTestId('teams-object').click();
    await expect(page.getByTestId('teams-objects-row').first()).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`at=${first}`));
  });

  test('a reader sees the drawing, the Tableau, the list by object and the sheet of a team, and nothing to change', async ({ browser }) => {
    const ctx = await browser.newContext({ baseURL, locale: 'fr-FR' });
    const reader = await ctx.newPage();
    try {
      await login(reader, 'lecteur');
      await reader.goto('/c/banc/org?tab=teams&lu=team:sales');
      for (const id of ['teams-view-drawing', 'teams-view-table', 'teams-object']) await expect(reader.getByTestId(id)).toBeVisible();
      await expect(reader.getByTestId('team-sheet')).toHaveAttribute('data-team', 'sales');
      await expect(reader.getByTestId('org').locator('svg.draw')).toBeVisible();
      // The one gesture left narrows the drawing to the team: it changes nothing.
      await expect(reader.getByTestId('team-sheet').locator('button:enabled:not([data-testid="team-sheet-filter"])')).toHaveCount(0);
      // What nobody owns: the gesture is shut, with its reason.
      const none = (await secondRead(reader)).summary.none as number;
      expect(none, 'the bench has something nobody owns').toBeGreaterThan(0);
      await reader.goto('/c/banc/org?tab=teams&lu=team:-');
      await expect(reader.getByTestId('team-give')).toBeDisabled();
    } finally {
      await ctx.close();
    }
  });

  test('a cluster with no team declared says so in each form and draws nothing', async ({ page }) => {
    await secondBend(page, (b) => (b.items = []));
    for (const [form] of forms) {
      await page.goto(`/c/banc/org?tab=teams${form}`);
      await expect(page.getByTestId('teams-plain')).toBeVisible();
      await expect(page.getByTestId('team-band')).toHaveCount(0);
      await expect(page.getByTestId('team-tile')).toHaveCount(0);
      await expect(page.getByTestId('org-teams')).toHaveCount(0);
      await expect(page.getByTestId('teams-objects')).toHaveCount(0);
    }
  });

  test('in English the views and the state are in English', async ({ page }) => {
    await page.goto('/c/banc/org?tab=teams');
    await putLang(page, 'en');
    try {
      await page.goto('/c/banc/org?tab=teams');
      await expect(page.getByTestId('teams-view-drawing')).toHaveAttribute('aria-label', 'Drawing');
      await expect(page.getByTestId('teams-view-table')).toHaveAttribute('aria-label', 'Table');
      await expect(page.getByTestId('summary-teams')).toContainText(/teams/);
      await expect(page.getByTestId('teams-band')).not.toContainText(/équipes/);
      await page.getByTestId('org').getByRole('searchbox').fill('nobody-has-this-name');
      await expect(page.getByTestId('teams-nomatch')).toContainText('Nothing matches');
    } finally {
      await putLang(page, 'fr');
    }
  });
});
