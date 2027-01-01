import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { todo, view, wholeInColumn } from './frame-helpers';
import type { ApprovalRequest } from '../src/lib/api';

// v34, lot E3b: the requests for approval as a table or as a frieze of deadlines, the two views of the switch.
// The list is posed from the real answer (the screen reads it through the API): the cases awkward to make for real (a name too long for its
// line, a list with nothing, every state at once) are the same each time. Nothing here depends on the hour: the checks are on counts,
// attributes and addresses, not on places.
const base = '/c/approvals';
const LONG = 'reconciliation-bancaire.europe-ouest.quotidienne.v33.reprise-incident-2026-11-27.avec-un-suffixe-tres-long';
const HOUR = 3_600_000;
const T0 = Date.now();
const req = (id: number, o: Partial<ApprovalRequest> = {}): ApprovalRequest => ({
  id,
  cluster: 'approvals',
  kind: 'topic.delete',
  target: `topic-${id}`,
  destructive: false,
  author: 'auteur',
  state: 'pending',
  created: T0 - 3 * HOUR,
  expires: T0 + 20 * HOUR,
  ...o,
});
const ALL: ApprovalRequest[] = [
  req(1),
  req(2, { destructive: true, target: LONG, expires: T0 + 30 * 60_000 }),
  req(3, { state: 'executed', decided: T0 - 2 * HOUR, decided_by: 'approbateur' }),
  req(4, { state: 'refused', decided: T0 - HOUR, decided_by: 'approbateur' }),
  req(5, { state: 'withdrawn', decided: T0 - HOUR }),
  req(6, { state: 'expired', created: T0 - 30 * HOUR, expires: T0 - 6 * HOUR }),
  req(7, { state: 'failed', decided: T0 - 2 * HOUR, destructive: true }),
];

/** The request of the list posed that is in this state: found by what it is, not by a number. */
const idOf = (state: string) => ALL.find((r) => r.state === state)!.id;

/** The list of the cluster, as the server gives it with the items put in place: the state asked narrows them, the counts follow. */
async function pose(page: Page, items: ApprovalRequest[]) {
  await page.route(/\/api\/v1\/clusters\/approvals\/approvals(\?.*)?$/, async (route) => {
    const real = await (await route.fetch()).json();
    const state = new URL(route.request().url()).searchParams.get('state') ?? 'pending';
    const counts: Record<string, number> = {};
    for (const r of items) counts[r.state] = (counts[r.state] ?? 0) + 1;
    await route.fulfill({ json: { ...real, items: items.filter((r) => state === 'all' || r.state === state), counts } });
  });
}

test.beforeEach(async ({ page }) => {
  await login(page, 'approbateur');
});

/** What the drawing by deadline holds: the request drawn large (the first), then a line for each other. */
const firstDrawn = (page: Page) => page.locator('[data-testid="approval-open-drawing"], [data-testid^="approval-line-"]');
const firstOne = (page: Page, id: number) => firstDrawn(page).and(page.locator(`[data-id="${id}"]`));
const firstIds = (page: Page) => firstDrawn(page).evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-id'))));

test('a creation that has not run offers no box of the topic', async ({ page }) => {
  await pose(page, [req(1, { kind: 'topic.create', target: 'not-there-yet' })]);
  await page.goto(`${base}/approvals`);
  await expect(page.getByTestId('approvals-block-due')).toBeVisible();
  await expect(firstDrawn(page)).toHaveCount(1);
  await expect(page.getByTestId('around')).toHaveCount(0);
});

test('the deadlines are the view of the screen, the table is the other one, kept in the address', async ({ page }) => {
  await pose(page, ALL);
  await page.goto(`${base}/approvals`);
  await expect(page.getByTestId('approvals-view-due')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('approvals-block-due')).toBeVisible();
  await expect(page.getByTestId('approvals-list')).toHaveCount(0);

  await view(page, 'approvals-view-table');
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('approvals-list')).toBeVisible();
  await expect(page.getByTestId('approvals-block-due')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('approvals-view-table')).toHaveAttribute('aria-pressed', 'true');

  await view(page, 'approvals-view-due');
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('approvals-block-due')).toBeVisible();
});

test('the drawing holds the requests of the state chosen, and marks the destructive ones', async ({ page }) => {
  await pose(page, ALL);
  await page.goto(`${base}/approvals`);
  const rows = firstDrawn(page);
  await expect(rows).toHaveCount(2);
  await expect(rows.first()).toHaveAttribute('data-state', 'pending');
  await expect(page.getByTestId('approval-destructive')).toHaveCount(1);
  // Each request that waits says the time it has left.
  await expect(firstOne(page, 1)).toContainText(/\d+\s*(h|min)/);
  await expect(firstOne(page, 2)).toContainText(/\d+\s*(h|min)/);

  await page.goto(`${base}/approvals?state=all`);
  await expect(rows).toHaveCount(ALL.length);
  await expect(page.getByTestId('approval-destructive')).toHaveCount(2);
  // A closed request says how it ended in words (not only a colour).
  for (const [id, word] of [[3, 'Exécutée'], [4, 'Refusée'], [5, 'Retirée'], [6, 'Expirée'], [7, 'Échouée']] as const) {
    await expect(firstOne(page, id)).toContainText(word);
  }

  await page.goto(`${base}/approvals?state=failed`);
  await expect(rows).toHaveCount(1);
  await expect(rows).toHaveAttribute('data-id', String(idOf('failed')));
});

test('a request opened from its line keeps the view (the deadlines carry no mark), and so does the way back', async ({ page }) => {
  await pose(page, ALL);
  await page.goto(`${base}/approvals`);
  await page.getByTestId(`approval-line-${idOf('pending')}`).click();
  await expect(page).toHaveURL(/approval=1/);
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('approval-back')).not.toHaveAttribute('href', /as=/);
});

test('no request: the screen says there is nothing, whatever view the address asks', async ({ page }) => {
  await pose(page, []);
  for (const address of [`${base}/approvals`, `${base}/approvals?as=table`]) {
    await page.goto(address);
    await expect(page.getByTestId('approvals-empty')).toBeVisible();
    // Nothing to view: no switch, no list, no drawing.
    await expect(page.getByTestId('approvals-view-due')).toHaveCount(0);
    await expect(page.getByTestId('approvals-list')).toHaveCount(0);
    await expect(page.getByTestId('approvals-block-due')).toHaveCount(0);
  }
});

test('a name too long for its line is whole and wraps: the page does not scroll sideways', async ({ page }) => {
  await pose(page, ALL);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(`${base}/approvals`);
  const long = firstOne(page, ALL.find((r) => r.destructive && r.state === 'pending')!.id);
  await expect(long).toContainText(LONG);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
});

// --- E3b.3: order of the drawing, sorts of the table, how a request ended, click and keyboard ----

test('the drawing puts the requests that wait first, by deadline, then the closed ones; the table sorts them', async ({ page }) => {
  await pose(page, [
    req(10, { author: 'zoe', created: T0 - HOUR, expires: T0 + 10 * HOUR }),
    req(11, { author: 'alice', created: T0 - 5 * HOUR, expires: T0 + 2 * HOUR }),
    req(12, { author: 'marc', created: T0 - 3 * HOUR, expires: T0 + 20 * HOUR }),
    req(13, { state: 'executed', author: 'zoe', created: T0 - 6 * HOUR, decided: T0 - 4 * HOUR }),
    req(14, { state: 'refused', author: 'alice', created: T0 - 2 * HOUR, decided: T0 - HOUR }),
  ]);
  await page.goto(`${base}/approvals?state=all`);
  await expect.poll(() => firstIds(page)).toEqual([11, 10, 12, 14, 13]);
  await expect(page.getByTestId('approval-state-notmine')).toContainText('3');
  await expect(page.getByTestId('approval-state-executed')).toContainText('1');
  await expect(page.getByTestId('approval-state-refused')).toContainText('1');

  await view(page, 'approvals-view-table');
  const ids = () => page.locator('[data-testid^="approval-row-"]').evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-id'))));
  // The latest asked first, without a click.
  await expect.poll(ids).toEqual([10, 14, 12, 11, 13]);
  await page.getByTestId('approval-sort-author').click();
  await expect.poll(ids).toEqual([14, 11, 12, 13, 10]);
  await page.getByTestId('approval-sort-expires').click();
  await expect.poll(ids).toEqual([11, 10, 14, 13, 12]);
});

test('an expired request says that nobody answered, and when it expired', async ({ page }) => {
  await pose(page, ALL);
  await page.goto(`${base}/approvals?state=expired`);
  const row = firstOne(page, idOf('expired'));
  await expect(row).toHaveAttribute('data-state', 'expired');
  await expect(row).toContainText('Expirée');
  // The instant it expired: with its day when that was not today.
  await expect(row).toContainText(/sans réponse, (le .+ à )?\d{2}:\d{2}/i);
  await expect(firstDrawn(page)).toHaveCount(1);
});

test('a failed request says so, in the red of the failures, among the closed ones', async ({ page }) => {
  await pose(page, ALL);
  await page.goto(`${base}/approvals?state=failed`);
  const row = firstOne(page, idOf('failed'));
  await expect(row.getByRole('heading', { name: 'Échouée' })).toHaveClass(/\bbad\b/);
  await page.goto(`${base}/approvals?state=all`);
  const line = page.getByTestId(`approval-line-${idOf('failed')}`);
  await expect(line.getByText('Échouée', { exact: true })).toHaveClass(/\bbad\b/);
  await expect(line).toContainText(/\d{2}:\d{2}/);
  const order = await firstIds(page);
  expect(order.indexOf(idOf('failed'))).toBeGreaterThan(order.indexOf(idOf('pending')));
});

test('a click on a line opens the request, so does Enter on the focused line or title, and the view (the deadlines carry no mark) stays', async ({ page }) => {
  await pose(page, ALL);
  await page.goto(`${base}/approvals`);
  await page.getByTestId('approval-line-1').click();
  await expect(page).toHaveURL(/approval=1(&|$)/);
  await expect(page).not.toHaveURL(/as=/);

  // The first to expire is drawn large: its title is the link.
  await page.goto(`${base}/approvals`);
  await firstOne(page, 2).locator('h3 a').focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/approval=2(&|$)/);

  await page.goto(`${base}/approvals`);
  await page.getByTestId('approval-line-1').focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/approval=1(&|$)/);
  await expect(page).not.toHaveURL(/as=/);
});

// --- E3b.7 and E3b.8: the line « Filtrer » and the view by kind and requester ---------------------------

const MIX: ApprovalRequest[] = [
  req(21, { kind: 'topic.delete', destructive: true, author: 'auteur' }),
  req(22, { kind: 'topic.config', author: 'auteur', state: 'executed', decided: T0 - HOUR, decided_by: 'approbateur' }),
  req(23, { kind: 'acl.create', author: 'zoe', state: 'refused', decided: T0 - HOUR, decided_by: 'approbateur' }),
  req(24, { kind: 'quota.set', author: LONG, state: 'failed', decided: T0 - HOUR }),
];

test('the filters are one choice for the kind and one for the requester, set on the lanes, and the nature', async ({ page }) => {
  await pose(page, MIX.map((r) => (r.id === 21 ? { ...r, can_decide: true } : r)));
  await page.goto(`${base}/approvals?state=all&as=table`);
  const rows = page.locator('[data-testid^="approval-row-"]');
  await expect(rows).toHaveCount(4);
  await expect(page.getByTestId('approvals-filters')).toBeVisible();
  await expect(page.getByTestId('approval-search')).toBeVisible();

  // A click on the name of a lane narrows the screen to it; the chip takes the choice away.
  const choose = async (axis: 'kinds' | 'who', key: string) => {
    // The lanes are drawn: « Dessin » (`approvals-view-due`), then the axis.
    await view(page, 'approvals-view-due');
    await view(page, `approvals-view-${axis}`);
    await page.getByTestId(`approvals-lane-${key}`).click();
    await view(page, 'approvals-view-table');
  };
  await choose('kinds', 'topic');
  await expect(rows).toHaveCount(2);
  await page.getByTestId('approval-genre-topic').click();
  await expect(rows).toHaveCount(4);
  await choose('kinds', 'acl');
  await expect(rows).toHaveCount(2);
  await page.getByTestId('approval-genre-acl').click();
  await choose('who', 'zoe');
  await expect(rows).toHaveCount(1);
  await page.getByTestId('approval-who-zoe').click();
  await expect(rows).toHaveCount(4);

  // The nature: by its figure at the head, and combined with the kind.
  await page.getByTestId('approvals-figure-destructive').click();
  await expect(page).toHaveURL(/nature=destructive/);
  await expect(rows).toHaveCount(1);
  await page.getByTestId('approval-nature-destructive').click();
  await expect(page).not.toHaveURL(/nature=/);
  await page.goto(`${base}/approvals?state=all&as=table&kind=acl&nature=destructive`);
  await expect(page.getByTestId('approvals-nothing')).toBeVisible();
  await expect(rows).toHaveCount(0);
  await page.goto(`${base}/approvals?state=all&as=table&kind=topic&nature=destructive`);
  await expect(rows).toHaveCount(1);
  await expect(page.getByTestId('approval-genre-all')).toHaveCount(0);
});

test('the view by kind and requester: lanes and piles, a click sets the filter and the view stays', async ({ page }) => {
  await pose(page, MIX);
  await page.goto(`${base}/approvals?state=all`);
  await view(page, 'approvals-view-kinds');
  await expect(page).toHaveURL(/by=kind/);
  await expect(page.getByTestId('approvals-kinds')).toBeVisible();
  const topic = page.getByTestId('approvals-lane-topic');
  const chip = page.getByTestId('approval-genre-topic');
  await expect(topic).toHaveAttribute('data-count', '2');
  const pile = topic.locator('xpath=..').getByTestId('approvals-kinds-stack');
  await expect(pile).toHaveAttribute('aria-label', /1 · en attente/);
  await expect(pile).toHaveAttribute('aria-label', /1 destructrice/);
  await expect(page.getByTestId('approvals-lane-acl')).toHaveAttribute('data-count', '2');
  await view(page, 'approvals-view-who');
  await expect(page).toHaveURL(/by=who/);
  await expect(page.getByTestId('approvals-lane-auteur')).toHaveAttribute('data-count', '2');
  // The long name is cut and told whole by its bubble: the page does not scroll sideways.
  await expect(page.getByTestId(`approvals-lane-${LONG}`)).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);

  await view(page, 'approvals-view-kinds');
  await topic.click();
  await expect(page).toHaveURL(/by=kind/);
  await expect(chip).toContainText('Topics');
  await view(page, 'approvals-view-who');
  await expect(page.getByTestId('approvals-lane-auteur')).toBeVisible();
  await expect(page.getByTestId('approvals-lane-zoe')).toHaveCount(0);
  await page.getByTestId('approvals-lane-auteur').click();
  await expect(page.getByTestId('approval-who-auteur')).toBeVisible();
  await view(page, 'approvals-view-kinds');
  await topic.click();
  await expect(chip).toHaveCount(0);
});

test('the view by kind says when nothing matches', async ({ page }) => {
  await pose(page, MIX);
  await page.goto(`${base}/approvals?state=all&as=kinds`);
  await page.getByTestId('approval-search').fill('zzz-nothing');
  await expect(page.getByTestId('approvals-nothing')).toBeVisible();
  await expect(page.getByTestId('approvals-kinds')).toHaveCount(0);
});

test('the balance of a bulk on the sheet of a request: « Réessayer » prepares a request for the refused ones alone, and nothing is sent before the panel', async ({ page }) => {
  // The cluster has no Connect: the request is a real one (a topic deleted), told as an approved bulk of connectors by the answer that carries it.
  const topic = `retry-${Date.now().toString(36)}`;
  const make = { kind: 'topic.create', topic, partitions: 3, replication: 3 };
  const made = await (await actionCall(page, 'plan', make, 'approvals')).json();
  expect((await actionCall(page, 'execute', { ...make, fingerprint: made.fingerprint }, 'approvals')).status()).toBe(200);
  const body = { kind: 'topic.delete', topic };
  const plan = await (await actionCall(page, 'plan', body, 'approvals')).json();
  const sent = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm }, 'approvals');
  expect(sent.status()).toBe(202);
  const id = (await sent.json()).approval.id;
  const result = {
    connect: 'main',
    op: 'pause',
    items: [
      { connector: 'orders-source', outcome: 'done' },
      { connector: 'warehouse-sink', outcome: 'refused', reason: 'rebalancing', status: 409 },
      { connector: 'ledger-sink', outcome: 'refused', reason: 'rebalancing', status: 409 },
    ],
    done: 1,
    refused: 2,
    unknown: 0,
    skipped: 0,
  };
  await page.route(`**/clusters/approvals/approvals/${id}`, async (route) => {
    const response = await route.fetch();
    const d = await response.json();
    await route.fulfill({ response, json: { ...d, kind: 'connector.bulk', state: 'executed', decided: Date.now(), decided_by: 'approbateur', can_decide: false, can_approve: false, result: JSON.stringify(result) } });
  });
  const asked: { url: string; kind?: string; connectors?: string[] }[] = [];
  const executed: string[] = [];
  page.on('request', (r) => {
    if (r.method() !== 'POST') return;
    if (/\/actions\/plan$/.test(r.url())) asked.push({ url: r.url(), ...r.postDataJSON() });
    if (/\/actions\/execute$/.test(r.url())) executed.push(r.url());
  });
  await page.goto(`/c/approvals/approvals?approval=${id}`);
  await expect(page.getByTestId('bulk-result')).toHaveCount(1);
  await expect(page.getByTestId('bulk-result-line')).toHaveCount(2);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await page.getByTestId('bulk-retry').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(1);
  await expect.poll(() => asked.filter((a) => a.kind === 'connector.bulk').length).toBeGreaterThan(0);
  for (const a of asked.filter((a) => a.kind === 'connector.bulk')) expect(a.connectors).toEqual(['warehouse-sink', 'ledger-sink']);
  expect(executed).toEqual([]);
  // Nothing is left to decide for the tests that read the count of the requests after this one.
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const back = await page.request.post(`/api/v1/clusters/approvals/approvals/${id}/withdraw`, { data: {}, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  expect(back.status(), await back.text()).toBe(200);
});

// --- E3b.12: the decision on the sheet of a request (the guards stay the page's) ---------------------------
// The requests are real ones (a topic made, then its deletion asked by `auteur`, decided by `approbateur`). Only the case of a stale
// preview poses an answer: the real approval is replaced by the error that the server gives (409 plan_stale), the rest is not touched.

const apprUrl = '/api/v1/clusters/approvals';
const stamp = Date.now().toString(36);
let serial = 0;

/** A topic made behind the interface, and its deletion asked by the account of the page: [topic, number of the request]. */
async function asked(page: Page): Promise<[string, number]> {
  const topic = `dec-${stamp}-${serial++}`;
  const make = { kind: 'topic.create', topic, partitions: 3, replication: 3 };
  const made = await (await actionCall(page, 'plan', make, 'approvals')).json();
  expect((await actionCall(page, 'execute', { ...make, fingerprint: made.fingerprint }, 'approvals')).status()).toBe(200);
  const body = { kind: 'topic.delete', topic };
  const plan = await (await actionCall(page, 'plan', body, 'approvals')).json();
  const sent = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm }, 'approvals');
  expect(sent.status()).toBe(202);
  return [topic, (await sent.json()).approval.id];
}
const exists = async (page: Page, topic: string) => (await page.request.get(`${apprUrl}/topics/${topic}`)).ok();
async function as(page: Page, user: string) {
  await page.context().clearCookies();
  await login(page, user);
}

test('the name typed again: a wrong name keeps « Approuver » closed, the right one opens it, and the refusal needs its reason', async ({ page }) => {
  await as(page, 'auteur');
  const [topic, id] = await asked(page);
  await as(page, 'approbateur');
  await page.goto(`${base}/approvals?approval=${id}`);
  const approve = page.getByTestId('approval-approve');
  await expect(page.getByTestId('approval-decide')).toBeVisible();
  await expect(approve).toBeDisabled();
  await page.getByTestId('approval-typed').fill(`${topic}-x`);
  await expect(approve).toBeDisabled();
  await page.getByTestId('approval-typed').fill(topic);
  await expect(approve).toBeEnabled();
  await expect(page.getByTestId('approval-refuse')).toBeDisabled();
  await page.getByTestId('approval-refuse-reason').fill('   ');
  // Whoever writes the reason sees the button that sends it.
  await wholeInColumn(page.getByTestId('approval-refuse'));
  await expect(page.getByTestId('approval-refuse')).toBeDisabled();
  await page.getByTestId('approval-refuse-reason').fill('Pas maintenant');
  await expect(page.getByTestId('approval-refuse')).toBeEnabled();
  expect(await exists(page, topic)).toBe(true);
});

test('a preview that moved: « approval-stale » is shown and nothing is run', async ({ page }) => {
  await as(page, 'auteur');
  const [topic, id] = await asked(page);
  await as(page, 'approbateur');
  // The server's own answer when the plan moved between the reading and the click (only this error is posed: the request is the real one).
  await page.route(`**${apprUrl}/approvals/${id}/approve`, (route) => route.fulfill({ status: 409, json: { code: 'plan_stale', error: 'the plan moved' } }));
  const executed: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST' && /\/actions\/execute$/.test(r.url())) executed.push(r.url());
  });
  await page.goto(`${base}/approvals?approval=${id}`);
  await page.getByTestId('approval-typed').fill(topic);
  await page.getByTestId('approval-approve').click();
  await expect(page.getByTestId('approval-stale')).toBeVisible();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'pending');
  expect(executed).toEqual([]);
  expect(await exists(page, topic)).toBe(true);
});

test('an operator who cannot decide the request has neither « Approuver » nor « Refuser », nor « Retirer »', async ({ page }) => {
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await as(page, 'approbateur');
  await page.route(`**${apprUrl}/approvals/${id}`, async (route) => {
    const response = await route.fetch();
    const d = await response.json();
    d.can_decide = false;
    d.can_approve = false;
    delete d.preview_now;
    await route.fulfill({ response, json: d });
  });
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-own')).toBeVisible();
  await expect(page.getByTestId('approval-decide')).toHaveCount(0);
  await expect(page.getByTestId('approval-approve')).toHaveCount(0);
  await expect(page.getByTestId('approval-refuse')).toHaveCount(0);
  await expect(page.getByTestId('approval-withdraw')).toHaveCount(0);
});

test('the author of the request can only withdraw it: no decision, one button', async ({ page }) => {
  await as(page, 'auteur');
  const [topic, id] = await asked(page);
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-mine')).toBeVisible();
  await expect(page.getByTestId('approval-withdraw')).toBeVisible();
  await expect(page.getByTestId('approval-decide')).toHaveCount(0);
  await expect(page.getByTestId('approval-approve')).toHaveCount(0);
  await expect(page.getByTestId('approval-refuse')).toHaveCount(0);
  await expect(page.getByTestId('approval-now')).toHaveCount(0);
  await page.getByTestId('approval-withdraw').click();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'withdrawn');
  expect(await exists(page, topic)).toBe(true);
});

// --- E3b.13: the sheet of a request is in the column of the right, the list stays behind it ---------------------------

test('the list is seen with the sheet open, no identifier is carried twice, and the way back closes the sheet and keeps the view', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [topic, id] = await asked(page);
  await as(page, 'approbateur');
  await page.goto(`${base}/approvals?approval=${id}&as=table`);
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-id', String(id));
  await expect(page.getByTestId('approvals-list')).toBeVisible();
  await expect(page.getByTestId(`approval-row-${id}`)).toBeVisible();
  await expect(page.getByTestId('approvals-indicators')).toBeVisible();
  // Strict mode on each identifier of the sheet: one of them carried by a row of the list as well would be two.
  for (const t of ['approval-detail', 'approval-title', 'approval-state', 'approval-back', 'approval-asked', 'approval-now', 'approval-decide', 'approval-typed', 'approval-approve', 'approval-refuse-reason', 'approval-refuse']) {
    await expect(page.getByTestId(t), t).toHaveCount(1);
  }
  const twice = await page.evaluate(() => {
    const seen = new Map<string, number>();
    for (const e of document.querySelectorAll('[data-testid^="approval-"]')) {
      const k = e.getAttribute('data-testid')!;
      seen.set(k, (seen.get(k) ?? 0) + 1);
    }
    // The ones of a line of the list come once for each line.
    return [...seen].filter(([k, n]) => n > 1 && !/^approval-(open|row-\d+|sort-\w+|genre-|who-|nature-|state-)/.test(k)).map(([k]) => k);
  });
  expect(twice).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);

  await page.getByTestId('approval-back').click();
  await expect(page).not.toHaveURL(/approval=/);
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('approval-detail')).toHaveCount(0);
  await expect(page.getByTestId('approvals-list')).toBeVisible();
  expect(await exists(page, topic)).toBe(true);
});

test('a request that does not exist is told in the column, with the list behind it', async ({ page }) => {
  await as(page, 'approbateur');
  await page.goto(`${base}/approvals?approval=999999&as=table`);
  await expect(page.getByTestId('approval-missing')).toBeVisible();
  await expect(page.getByTestId('approval-back')).toBeVisible();
  await expect(page.getByTestId('approvals-filters').or(page.getByTestId('approvals-empty'))).toBeVisible();
});

// --- E3b.14: the bar of the screen opens or gives the focus, it never writes ---------------------------------------------

type Row = { id: number; state: string; author: string; created: number; expires: number; can_decide: boolean };
const waitingList = async (page: Page): Promise<Row[]> => ((await (await page.request.get(`${apprUrl}/approvals?state=pending`)).json()).items ?? []) as Row[];
/** Writes sent by the page: any request that is not a read. The login of the test itself (`as()`, when it changes account) is not one of the page. */
function writes(page: Page): string[] {
  const seen: string[] = [];
  page.on('request', (r) => {
    if (r.method() !== 'GET' && r.method() !== 'HEAD' && r.url().includes('/api/') && !r.url().endsWith('/api/v1/login')) seen.push(`${r.method()} ${r.url()}`);
  });
  return seen;
}

test('the bar with a request open gives the focus to its fields, and writes nothing', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await as(page, 'approbateur');
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-decide')).toBeVisible();
  const sent = writes(page);
  await page.getByTestId('approvals-bar-approve').click();
  await expect(page.getByTestId('approval-typed')).toBeFocused();
  await page.getByTestId('approvals-bar-refuse').click();
  await expect(page.getByTestId('approval-refuse-reason')).toBeFocused();
  await expect(page).toHaveURL(new RegExp(`approval=${id}`));
  expect(sent).toEqual([]);
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'pending');
  // Each identifier of the bar comes once, and none is the sheet's.
  for (const t of ['approvals-bar-approve', 'approvals-bar-refuse', 'approvals-bar-withdraw']) await expect(page.getByTestId(t), t).toHaveCount(1);
});

test('the bar never reaches a button that writes: a second Enter after « Approuver… » or « Retirer » writes nothing', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await as(page, 'approbateur');
  // The real answer, with no name to retype: the bar then gives the focus to the section of the decision.
  await page.route(`**${apprUrl}/approvals/${id}`, async (route) => {
    const response = await route.fetch();
    const d = await response.json();
    d.destructive = false;
    if (d.preview_now) d.preview_now.destructive = false;
    await route.fulfill({ response, json: d });
  });
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-decide')).toBeVisible();
  const sent = writes(page);
  const onWriter = () => page.evaluate(() => ['approval-approve', 'approval-withdraw', 'approval-refuse'].includes(document.activeElement?.getAttribute('data-testid') ?? ''));
  const bar = page.getByTestId('approvals-bar-approve');
  await bar.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('approval-decide')).toBeFocused();
  await page.keyboard.press('Enter');
  expect(await onWriter()).toBe(false);
  await page.getByTestId('approvals-bar-refuse').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('approval-refuse-reason')).toBeFocused();
  await page.keyboard.press('Enter');
  expect(await onWriter()).toBe(false);
  expect(sent).toEqual([]);
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'pending');
});

test('a decision under way on A does not reopen A nor show its error when the sheet of B is open', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [topicA, idA] = await asked(page);
  const [topicB, idB] = await asked(page);
  await as(page, 'approbateur');
  let release!: () => void;
  const gate = new Promise<void>((r) => (release = r));
  let held = false;
  // The real answer of the approval of A, held until the sheet of B is open.
  await page.route(`**${apprUrl}/approvals/${idA}/approve`, async (route) => {
    const response = await route.fetch();
    held = true;
    await gate;
    await route.fulfill({ response });
  });
  await page.goto(`${base}/approvals?approval=${idA}&as=due`);
  await page.getByTestId('approval-typed').fill(topicA);
  await page.getByTestId('approval-approve').click();
  await expect.poll(() => held).toBe(true);
  await page.getByTestId(`approval-line-${idB}`).click();
  await expect(page).toHaveURL(new RegExp(`approval=${idB}(&|$)`));
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-id', String(idB));
  release();
  // busy is back to null: the name of B opens its « Approuver », and the sheet stays on B without the error or the stale banner of A.
  await page.getByTestId('approval-typed').fill(topicB);
  await expect(page.getByTestId('approval-approve')).toBeEnabled();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-id', String(idB));
  await expect(page).toHaveURL(new RegExp(`approval=${idB}(&|$)`));
  await expect(page.getByTestId('approval-error')).toHaveCount(0);
  await expect(page.getByTestId('approval-stale')).toHaveCount(0);
  expect(await exists(page, topicB)).toBe(true);
});

test('without a request open, the bar opens the one to decide (the earliest deadline) or the oldest of the account, and writes nothing', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await as(page, 'approbateur');
  const list = await waitingList(page);
  const toDecide = list.filter((r) => r.can_decide).sort((a, b) => (a.expires || Infinity) - (b.expires || Infinity))[0];
  expect(toDecide, 'a request waits that this account may decide').toBeTruthy();
  const sent = writes(page);
  for (const bar of ['approvals-bar-approve', 'approvals-bar-refuse']) {
    await page.goto(`${base}/approvals`);
    await expect(page.getByTestId(bar)).toBeVisible();
    await expect(page.getByTestId(bar)).not.toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId(bar).click();
    await expect(page).toHaveURL(new RegExp(`approval=${toDecide.id}(&|$)`));
    await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-id', String(toDecide.id));
  }
  // The author withdraws: the bar opens the oldest of the waiting requests of this account.
  await as(page, 'auteur');
  const mine = (await waitingList(page)).filter((r) => r.author === 'auteur').sort((a, b) => a.created - b.created)[0];
  expect(mine.id).toBeLessThanOrEqual(id);
  await page.goto(`${base}/approvals`);
  await page.getByTestId('approvals-bar-withdraw').click();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-id', String(mine.id));
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'pending');
  await page.getByTestId('approvals-bar-withdraw').click();
  await expect(page.getByTestId('approval-withdraw-zone')).toBeFocused();
  expect(sent).toEqual([]);
});

test('the bar is closed, with the reason of the sheet, for an account that cannot decide the open request', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-mine')).toBeVisible();
  const sent = writes(page);
  for (const bar of ['approvals-bar-approve', 'approvals-bar-refuse']) {
    const b = page.getByTestId(bar);
    await expect(b).toHaveAttribute('aria-disabled', 'true');
    await b.click({ force: true });
  }
  await expect(page).toHaveURL(new RegExp(`approval=${id}$`));
  // The reason is the sheet's own (`approval-own`), shown in the column beside the closed buttons.
  await expect(page.getByTestId('approval-own')).toBeVisible();
  expect(sent).toEqual([]);
});

test('the bar is closed for a request that the account cannot decide, and for « Approuver » when the button of the sheet has no name to wait for and is closed', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await as(page, 'approbateur');
  // The real answer of the request, changed as the server gives it for the case: first without the right to decide, then deciding with no preview of now.
  let rights: 'none' | 'nopreview' = 'none';
  await page.route(`**${apprUrl}/approvals/${id}`, async (route) => {
    const response = await route.fetch();
    const d = await response.json();
    d.can_approve = false;
    delete d.preview_now;
    if (rights === 'none') d.can_decide = false;
    else d.destructive = false;
    await route.fulfill({ response, json: d });
  });
  const sent = writes(page);
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-own')).toBeVisible();
  for (const bar of ['approvals-bar-approve', 'approvals-bar-refuse']) {
    await expect(page.getByTestId(bar)).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId(bar).click({ force: true });
  }
  rights = 'nopreview';
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-decide')).toBeVisible();
  await expect(page.getByTestId('approval-typed')).toHaveCount(0);
  await expect(page.getByTestId('approval-approve')).toBeDisabled();
  await expect(page.getByTestId('approvals-bar-approve')).toHaveAttribute('aria-disabled', 'true');
  await page.getByTestId('approvals-bar-approve').click({ force: true });
  // « Refuser… » stays open: the reason field is not a closed button.
  await expect(page.getByTestId('approvals-bar-refuse')).not.toHaveAttribute('aria-disabled', 'true');
  await page.getByTestId('approvals-bar-refuse').click();
  await expect(page.getByTestId('approval-refuse-reason')).toBeFocused();
  expect(sent).toEqual([]);
});

// --- E3b.15: the balance of the bulks is on the line of the request, or on the large drawing, which opens the sheet ----------------------------------

test('the balance of the bulks: the counts of each bulk that ran, no second « bulk-result », a click opens the sheet; nothing without a bulk', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await as(page, 'approbateur');
  // Nothing is rendered while no request is a bulk that ran.
  await page.goto(`${base}/approvals?state=all`);
  await expect(page.getByTestId('approvals-indicators')).toBeVisible();
  await expect(page.getByTestId('approvals-block-due')).toBeVisible();
  await expect(page.getByTestId('approvals-bulk-line')).toHaveCount(0);

  // The real request of the list, told as a bulk of connectors that ran: its `result` is the one the server keeps for such a request.
  const result = {
    connect: 'main',
    op: 'pause',
    items: [
      { connector: 'orders-source', outcome: 'done' },
      { connector: 'warehouse-sink', outcome: 'refused', reason: 'rebalancing', status: 409 },
      { connector: 'ledger-sink', outcome: 'refused', reason: 'rebalancing', status: 409 },
      { connector: 'audit-sink', outcome: 'unknown' },
    ],
    done: 1,
    refused: 2,
    unknown: 1,
    skipped: 0,
  };
  await page.route(/\/api\/v1\/clusters\/approvals\/approvals(\?.*)?$/, async (route) => {
    const asking = new URL(route.request().url());
    const state = asking.searchParams.get('state') ?? 'pending';
    // Every request is read, then narrowed here: the one told as executed still waits for the server.
    asking.searchParams.set('state', 'all');
    const real = await (await route.fetch({ url: asking.toString() })).json();
    const items = (real.items ?? []).map((r: ApprovalRequest) => (r.id === id ? { ...r, kind: 'connector.bulk', state: 'executed', decided: Date.now(), decided_by: 'approbateur', result: JSON.stringify(result) } : r));
    await route.fulfill({ json: { ...real, items: items.filter((r: ApprovalRequest) => state === 'all' || r.state === state) } });
  });
  const sent = writes(page);
  await page.goto(`${base}/approvals?state=all`);
  const lines = page.getByTestId('approvals-bulk-line');
  await expect(lines).toHaveCount(1);
  await expect(lines).toHaveAttribute('data-id', String(id));
  await expect(lines).toHaveAttribute('data-done', '1');
  await expect(lines).toHaveAttribute('data-refused', '2');
  await expect(lines).toHaveAttribute('data-failed', '1');
  // The three counts are read in words, and the sheet's own balance is not in the list.
  for (const t of ['Faits 1', 'Refusés 2', 'En échec 1']) await expect(lines).toContainText(new RegExp(t, 'i'));
  await expect(page.getByTestId('bulk-result')).toHaveCount(0);
  // Among the executed ones alone it is the latest: drawn large, it keeps its balance.
  await page.goto(`${base}/approvals?state=executed`);
  const drawn = page.getByTestId('approval-open-drawing');
  await expect(drawn).toHaveAttribute('data-id', String(id));
  await expect(drawn.getByTestId('approvals-bulk-line')).toHaveAttribute('data-refused', '2');
  await drawn.locator('h3 a').click();
  await expect(page).toHaveURL(new RegExp(`approval=${id}(&|$)`));
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-id', String(id));
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  expect(sent).toEqual([]);
});

// --- E3b.16: the state, « Que faire ? », the help in a bubble -------------------------------------------------------------

test.describe('critères de l’écran', () => {
  const open = async (page: Page) => {
    // The two requests that wait are the ones this account may decide (the figures count on `can_decide`).
    await pose(page, ALL.map((r) => (r.state === 'pending' ? { ...r, can_decide: true } : r)));
    await page.goto(`${base}/approvals`);
    await expect(page.getByTestId('action-bar')).toBeVisible();
    await expect(page.getByTestId('approvals-block-due')).toBeVisible();
  };

  test('the state and « Que faire ? » say what waits and which families ask for an approval; the help is a bubble, not a section', async ({ page }) => {
    await as(page, 'approbateur');
    await open(page);
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    const box = await todo(page);
    await expect(box.getByTestId('approvals-advice-todecide')).toContainText('2 demandes');
    await expect(box.getByTestId('approvals-advice-failed')).toContainText('1 demande');
    await expect(box.getByTestId('approvals-advice-failed-link')).toContainText('en échec ou à vérifier');
    await expect(box.getByTestId('approvals-families')).toBeVisible();
    await box.getByTestId('approvals-advice-failed-link').click();
    await expect(page).toHaveURL(/state=failed/);
    await expect(page.locator('[data-testid="screen"] .entete .info').first()).toHaveAttribute('aria-label', /Les demandes qui attendent un second opérateur/);
    await expect(page.locator('details.help')).toHaveCount(0);
  });

  test('an account that is not an operator has the sentence in « Que faire ? » and no screen behind it', async ({ page }) => {
    await as(page, 'lecteur');
    await page.goto(`${base}/approvals`);
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'warn');
    await expect((await todo(page)).getByTestId('approvals-operators')).toBeVisible();
    await expect(page.getByTestId('approvals-indicators')).toHaveCount(0);
  });

  test('1440 x 900: the bar is wholly in the first screen, the drawing starts in it, 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await as(page, 'approbateur');
    await open(page);
    const bar = (await page.getByTestId('action-bar').boundingBox())!;
    const drawing = (await page.getByTestId('approvals-block-due').boundingBox())!;
    expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(900);
    expect(drawing.y, 'top of the drawing').toBeLessThan(900);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="approvals-block-due"], [data-testid="around"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('1280 px: no horizontal scroll of the page', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await as(page, 'approbateur');
    await open(page);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });
});

// --- v037: the assistant is the last block of the column; the bar folds it before it gives the focus ------------------------

test('with the assistant unfolded, « Approuver… » and « Refuser… » fold it and give the focus to the sheet', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await as(page, 'auteur');
  const [, id] = await asked(page);
  await as(page, 'approbateur');
  await page.goto(`${base}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-decide')).toBeVisible();
  const title = page.getByTestId('side-assistant-title');
  await page.getByTestId('assistant-toggle').click();
  await expect(title).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByTestId('approval-decide')).toHaveCount(0);
  await page.getByTestId('approvals-bar-approve').click();
  await expect(title).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByTestId('approval-typed')).toBeFocused();

  await page.getByTestId('assistant-toggle').click();
  await expect(title).toHaveAttribute('aria-expanded', 'true');
  await page.getByTestId('approvals-bar-refuse').click();
  await expect(title).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByTestId('approval-refuse-reason')).toBeFocused();
});
