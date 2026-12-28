import { test, expect, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { actionCall, login } from './helpers';
import { view } from './frame-helpers';
import { eventsList } from './exploitation-helpers';
import { openFilters } from './organisation-helpers';

// The journal, the events, the approvals and the security (v28, lot 6 bis, T18.29 to T18.31, C22.5, C22.7), on `atelier` (an ACL
// written by the form is told as "par admin (Koncierge)", the reads of messages are audited), on `approvals` and on `banc`.
const stamp = Date.now();

async function download(page: Page) {
  const [d] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  return { name: d.suggestedFilename(), text: readFileSync(await d.path(), 'utf8') };
}

test('the link to the audit is for an operator, a reader is told who did it without it', async ({ page, browser }) => {
  test.setTimeout(90_000);
  await login(page);
  const resource = `e2e-v28-${stamp}`;
  const acls = [{ resource_type: 'topic', pattern: 'literal', name: resource, principal: `User:${resource}`, host: '*', operation: 'Read', permission: 'allow' }];
  const plan = await (await actionCall(page, 'plan', { kind: 'acl.create', acls })).json();
  const r = await actionCall(page, 'execute', { kind: 'acl.create', acls, fingerprint: plan.fingerprint, confirm: plan.confirm });
  expect(r.ok(), await r.text()).toBe(true);

  const events = `/c/atelier/events?win=1h&kind=acl&q=${resource}`;
  const line = (p: Page) => p.locator('[data-testid="events-line"][data-type="acl_added"]').first();
  const waitFor = async (p: Page) => {
    await p.goto(events);
    await eventsList(p);
    await expect(async () => {
      await p.reload();
      await eventsList(p);
      await expect(line(p)).toBeVisible({ timeout: 2000 });
    }).toPass({ timeout: 45_000 });
  };
  await waitFor(page);
  await expect(line(page).getByTestId('events-origin')).toContainText('par admin (Koncierge)');
  await expect(line(page).getByTestId('events-audit')).toHaveText('audit de admin');

  const other = await browser.newContext({ locale: 'fr-FR', viewport: { width: 1500, height: 950 } });
  try {
    const reader = await other.newPage();
    await login(reader, 'lecteur');
    await waitFor(reader);
    await expect(line(reader).getByTestId('events-origin')).toContainText('par admin (Koncierge)');
    await expect(line(reader).getByTestId('events-audit')).toHaveCount(0);
    // Since the v30 (lot E1) the entry of the audit trail is kept from a reader: who did it is said above, not the entry.
    await expect(line(reader).getByTestId('events-audit-text')).toHaveCount(0);
  } finally {
    await other.close();
  }
});

test('the journal shows the actions or the reads, and is exported as it is shown', async ({ page }) => {
  await login(page);
  // A read of messages (audited) and an action, so that both kinds are there.
  const read = await page.request.get('/api/v1/clusters/atelier/topics/orders/messages?partition=0&offset=10&limit=2');
  expect(read.ok()).toBe(true);
  const topic = `e2e-j28-${stamp}`;
  const body = { kind: 'topic.create', topic, partitions: 1, replication: 1 };
  const plan = await (await actionCall(page, 'plan', body)).json();
  expect((await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint })).ok()).toBe(true);

  await page.goto('/c/atelier/journal');
  await view(page, 'audit-view-table');
  const rows = page.getByTestId('journal-entry');
  await expect(rows.first()).toBeVisible();
  const isRead = (a: string) => a.startsWith('messages.') || a === 'assistant.tool';
  const actions = async () => rows.evaluateAll((els) => els.map((e) => e.getAttribute('data-action') ?? ''));
  const all = await actions();
  expect(all.some((a) => a.startsWith('messages.'))).toBe(true);
  expect(all.some((a) => a.startsWith('action.'))).toBe(true);

  // On the table, the nature is chosen in the drawer of the filters.
  const nature = async (id: string) => {
    await openFilters(page);
    await page.getByTestId(`audit-nature-${id}`).click();
    await page.keyboard.press('Escape');
  };
  await nature('reads');
  await expect.poll(async () => (await actions()).length > 0 && (await actions()).every(isRead)).toBe(true);
  await nature('actions');
  await expect.poll(async () => (await actions()).length > 0 && !(await actions()).some(isRead)).toBe(true);
  expect(await actions()).toContain('action.topic.create');
  await page.getByTestId('audit-nature-actions-retirer').click();
  await expect.poll(async () => (await actions()).length).toBeGreaterThanOrEqual(all.length);

  // The file is the whole journal, read by the id of the last line, with the filter of the screen.
  await nature('reads');
  await expect(page).toHaveURL(/show=reads/);
  await page.getByTestId('export-button').click();
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-atelier-journal-.*\.csv$/);
  expect(file.text).toContain('# filters={"show":"reads"}');
  const lines = file.text.trim().split('\r\n').filter((l) => !l.startsWith('#'));
  expect(lines[0]).toBe('id,ts,actor,action,target,details');
  expect(lines.length).toBeGreaterThan(1);
  expect(lines.slice(1).every((l) => /,(messages\.[a-z]+|assistant\.tool),/.test(l))).toBe(true);
});

test('the approvals can be filtered on what is running, and are exported', async ({ page }) => {
  await login(page, 'auteur');
  // A request of its own: a topic made behind the interface, then its deletion submitted to a second operator.
  const topic = `e2e-appr28-${stamp}`;
  const made = { kind: 'topic.create', topic, partitions: 1, replication: 1 };
  const creation = await (await actionCall(page, 'plan', made, 'approvals')).json();
  expect((await actionCall(page, 'execute', { ...made, fingerprint: creation.fingerprint }, 'approvals')).ok()).toBe(true);
  const gone = { kind: 'topic.delete', topic };
  const deletion = await (await actionCall(page, 'plan', gone, 'approvals')).json();
  const asked = await actionCall(page, 'execute', { ...gone, fingerprint: deletion.fingerprint, confirm: deletion.confirm }, 'approvals');
  expect(asked.status(), await asked.text()).toBe(202);

  const states: string[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.pathname === '/api/v1/clusters/approvals/approvals') states.push(u.searchParams.get('state') ?? '');
  });
  await page.goto('/c/approvals/approvals');
  await view(page, 'approvals-view-table');
  const mine = page.locator(`[data-testid^="approval-row-"][data-target$="${topic}"]`);
  // One's own request waits under the pill « yours », pending all the same (the default view holds what is to be decided, and all that
  // waits only when there is nothing to decide). In progress is another state of the server: it is not there.
  await page.getByTestId('approval-state-mine').click();
  await expect(mine).toHaveCount(1);
  // A state with no request has no pill: it is asked by the address, and its pill is then there, pressed.
  await page.goto('/c/approvals/approvals?state=running&as=table');
  await expect(page.getByTestId('approval-state-running')).toContainText('En cours');
  await expect(page.getByTestId('approval-state-running')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => states).toContain('running');
  await expect(mine).toHaveCount(0);
  await expect(page.getByTestId('approvals-empty')).toBeVisible();
  // Every state: asked by the address, no pill offers it.
  await page.goto('/c/approvals/approvals?state=all&as=table');
  await expect(page.locator(`[data-testid^="approval-row-"][data-target$="${topic}"]`)).toHaveCount(1);
  await page.getByTestId('export-button').click();
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-approvals-approvals-.*\.csv$/);
  expect(file.text).toContain('id,kind,target,destructive,author');
  expect(file.text).toMatch(new RegExp(`topic\\.delete,${topic},true,auteur`));
});

test('the team of a principal leads to what that team owns in the part', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/security?tab=acls&principal=payments-');
  await view(page, 'security-view-table');
  const team = page.getByTestId('acl-team').first();
  await expect(team).toHaveAttribute('href', /\/c\/banc\/security\?.*team=payments/);
  await team.click();
  await expect(page).toHaveURL(/team=payments/);
  await view(page, 'security-view-table');
  await expect(page.getByTestId('acl-row').first()).toBeVisible();
  await page.goto('/c/banc/security?tab=users');
  await view(page, 'security-view-table');
  await page.locator('[data-testid="user-row"][data-user="orders-consumer"] [data-testid="user-team"]').click();
  await expect(page).toHaveURL(/tab=users.*team=sales|team=sales.*tab=users/);
});
