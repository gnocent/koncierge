import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login, putLang } from './helpers';
import { domain, screen, view } from './frame-helpers';

// Security, 0.63: the rights of an account copied to another, from its sheet. `contractor` of the simulator holds four ACLs (read and describe
// a family, a denial on its first topic, a write from one host). The copy is drawn ACL by ACL; a click takes one out of it, and taking the
// denial out says what the other account would gain; the confirmation writes. Written on `atelier` (actions.security); the names are the test's own.

const given: string[] = [];

test.beforeEach(async ({ page }) => {
  await login(page);
});

// What the tests wrote on `atelier` is taken back: the specs that count its ACLs run on the same server.
test.afterEach(async ({ page }) => {
  for (const to of given.splice(0)) {
    const acls = await aclsOf(page, to);
    if (acls.length) await act(page, { kind: 'acl.delete', acls });
    expect(await aclsOf(page, to)).toHaveLength(0);
  }
});

type ACL = { resource_type: string; name: string; pattern: string; principal: string; host: string; operation: string; permission: string };

async function aclsOf(page: Page, name: string): Promise<ACL[]> {
  const r = await page.request.get(`/api/v1/clusters/atelier/security/acls?principal=User:${name}&limit=50`);
  return ((await r.json()) as { items: ACL[] }).items.filter((a) => a.principal === `User:${name}`);
}

/** The destination already holds the Describe of the source: the drawing says « 1 déjà là ». */
async function holdsDescribe(page: Page, to: string) {
  const describe = (await aclsOf(page, 'contractor')).find((a) => a.operation === 'Describe' && a.permission === 'allow');
  expect(describe, 'the simulator gives contractor a Describe').toBeTruthy();
  given.push(to);
  await act(page, { kind: 'acl.create', acls: [{ ...describe!, principal: `User:${to}` }] });
}

async function openCopy(page: Page, to: string) {
  await page.goto('/c/atelier/security?open=p:User:contractor');
  await page.getByTestId('principal-sheet-copy').click();
  await expect(page.getByTestId('acl-copy-from')).toHaveValue('User:contractor');
  await page.getByTestId('acl-copy-to').fill(`User:${to}`);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('acl-copy')).toBeVisible();
}

test('the rights of contractor are copied, a denial taken out says what it gives, and the confirmation writes', async ({ page }) => {
  const to = `prestataire-${Date.now()}`;
  await holdsDescribe(page, to);
  await openCopy(page, to);

  // Four ACLs of the source: the Describe is held already, the three others are written; the denial goes with them.
  const lines = page.getByTestId('acl-copy-line');
  await expect(lines).toHaveCount(4);
  await expect(page.locator('[data-testid="acl-copy-line"][data-state="held"]')).toHaveCount(1);
  await expect(page.locator('[data-testid="acl-copy-line"][data-permission="deny"]')).toHaveAttribute('data-state', 'create');
  await expect(page.getByTestId('acl-copy-more')).toHaveCount(0);
  // What is not copied is named with its figures, once the accounts and the quotas are read.
  await expect(page.getByTestId('acl-copy-pick')).toContainText('Ne se copient pas : ses quotas');
  await expect(page.getByTestId('acl-copy-pick')).toContainText('1 Mio/s');
  await expect(page.getByTestId('acl-copy-pick')).toContainText('et son mot de passe');
  await page.screenshot({ path: 'test-results/copy/copy-fr.png' });

  // A click on the denial takes it out: the preview follows, and the sentence says what the other account would read.
  await page.locator('[data-testid="acl-copy-line"][data-permission="deny"]').click();
  await expect(page.locator('[data-testid="acl-copy-line"][data-permission="deny"]')).toHaveAttribute('data-state', 'removed');
  await expect(page.getByTestId('acl-copy-more')).toContainText(`Sans ce refus, ${to} lirait`);
  await expect(page.getByTestId('acl-copy-more')).toContainText('interdit à contractor : il aurait plus de droits que lui.');
  // The drawing says it: the panel does not repeat the warning above.
  await expect(page.getByTestId('action-warning-acl_copy_more')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/copy/copy-refus-fr.png' });

  // Put back, then written.
  await page.locator('[data-testid="acl-copy-line"][data-permission="deny"]').click();
  await expect(page.locator('[data-testid="acl-copy-line"][data-permission="deny"]')).toHaveAttribute('data-state', 'create');
  await expect(page.getByTestId('acl-copy-more')).toHaveCount(0);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);

  const items = await aclsOf(page, to);
  expect(items).toHaveLength(4);
  expect(items.filter((a) => a.permission === 'deny')).toHaveLength(1);
});

test('every right that a denial of everything gives back is named, the deletion too', async ({ page }) => {
  const stamp = Date.now();
  const [from, to] = [`source-${stamp}`, `prestataire-${stamp}`];
  given.push(from);
  const acl = { resource_type: 'topic', principal: `User:${from}`, host: '*', operation: 'All' };
  await act(page, {
    kind: 'acl.create',
    acls: [
      { ...acl, pattern: 'prefixed', name: `copy-${stamp}.`, permission: 'allow' },
      { ...acl, pattern: 'literal', name: `copy-${stamp}.v1`, permission: 'deny' },
    ],
  });
  await page.goto(`/c/atelier/security?open=p:User:${from}`);
  await page.getByTestId('principal-sheet-copy').click();
  await page.getByTestId('acl-copy-to').fill(`User:${to}`);
  await page.getByTestId('action-preview-button').click();
  await page.locator('[data-testid="acl-copy-line"][data-permission="deny"]').click();
  const more = page.getByTestId('acl-copy-more');
  await expect(more).toContainText(`Sans ce refus, ${to} lirait copy-${stamp}.v1, écrirait dans copy-${stamp}.v1`);
  for (const op of ['Créer', 'Supprimer', 'Modifier', 'Décrire', 'Lire la configuration', 'Modifier la configuration']) await expect(more).toContainText(`« ${op} »`);
});

test('copying to the same account, or from an account no ACL names, is blocked', async ({ page }) => {
  await page.goto('/c/atelier/security?open=p:User:contractor');
  await page.getByTestId('principal-sheet-copy').click();
  await page.getByTestId('acl-copy-to').fill('User:contractor');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-copy_same')).toBeVisible();
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('acl-copy-from').fill('User:nobody-names-me');
  await page.getByTestId('acl-copy-to').fill('User:other');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-copy_nothing')).toBeVisible();
});

for (const lang of ['fr', 'en'] as const) {
  for (const width of [1280, 1920]) {
    test(`capture of the copy, ${lang}, ${width} px`, async ({ page }) => {
      await putLang(page, lang);
      await page.setViewportSize({ width, height: 1100 });
      const to = `prestataire-${lang}-${width}-${Date.now()}`;
      await holdsDescribe(page, to);
      await openCopy(page, to);
      await page.locator('[data-testid="acl-copy-line"][data-permission="deny"]').click();
      await expect(page.getByTestId('acl-copy-more')).toBeVisible();
      await page.screenshot({ path: `test-results/copy/copy-refus-${lang}-${width}.png` });
    });
  }
}

// --- a copy asked of a second operator, and a copy that is too big -----------------------------------------------------------------------

const ask = 'approvals';
const hold = { 'X-Requested-With': 'koncierge' };
const csrfOf = async (page: Page) => ((await (await page.request.get('/api/v1/session')).json()) as { csrf?: string }).csrf ?? '';

/** Asks, as the account of the page, for a write of ACLs on `approvals`, where the security is submitted: the number of the request. */
async function submitted(page: Page, body: Record<string, unknown>): Promise<number> {
  const plan = await (await actionCall(page, 'plan', body, ask)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, reason: 'test of the copy' }, ask);
  expect(r.status(), await r.text()).toBe(202);
  return ((await r.json()) as { approval: { id: number } }).approval.id;
}

/** Approves a request as the account of the page, on the preview of now. */
async function approve(page: Page, id: number) {
  const detail = (await (await page.request.get(`/api/v1/clusters/${ask}/approvals/${id}`)).json()) as { preview_now: { fingerprint: string } };
  const r = await page.request.post(`/api/v1/clusters/${ask}/approvals/${id}/approve`, { data: { fingerprint: detail.preview_now.fingerprint }, headers: { ...hold, 'X-CSRF-Token': await csrfOf(page) } });
  expect(r.status(), await r.text()).toBe(200);
}

const contractor = (page: Page) => page.request.get(`/api/v1/clusters/${ask}/security/acls?principal=User:contractor&limit=50`).then((r) => r.json() as Promise<{ items: ACL[] }>);

test('a copy asked on approvals says its two ends in the list, is found by its source, and says why it is blocked once the source changed', async ({ page }) => {
  // Five sign-ins, each slow on purpose.
  test.setTimeout(150_000);
  const to = `prestataire-${Date.now()}`;
  await page.context().clearCookies();
  await login(page, 'auteur');
  const id = await submitted(page, { kind: 'acl.create', copy: { from: 'User:contractor', to: `User:${to}` } });
  const extra: ACL = { resource_type: 'topic', name: `copy-${Date.now()}`, pattern: 'literal', principal: 'User:contractor', host: '*', operation: 'Read', permission: 'allow' };
  let extraId = 0;
  try {
    await page.context().clearCookies();
    await login(page, 'approbateur');
    await page.goto(`/c/${ask}`);
    await domain(page, 'exploitation');
    await screen(page, 'tab-approvals');
    await view(page, 'approvals-view-table');
    // The search finds the request by the account that the copy comes from, and the column names the account it goes to.
    await page.getByTestId('approval-search').fill('contractor');
    await expect(page.getByTestId(`approval-row-${id}`)).toContainText(to);
    await expect(page.getByTestId(`approval-row-${id}`)).not.toContainText('User:');
    await page.getByTestId(`approval-row-${id}`).getByTestId('approval-open').click();
    await expect(page.getByTestId('approval-title')).toContainText('Copier les droits de contractor vers');
    await page.screenshot({ path: 'test-results/copy/e-demande-fr.png' });

    // The ACLs of the source change (written, as approved, by the other operator): the request is blocked and says why.
    await page.context().clearCookies();
    await login(page, 'auteur');
    extraId = await submitted(page, { kind: 'acl.create', acls: [extra] });
    await page.context().clearCookies();
    await login(page, 'approbateur');
    await approve(page, extraId);
    await page.goto(`/c/${ask}`);
    await domain(page, 'exploitation');
    await screen(page, 'tab-approvals');
    await view(page, 'approvals-view-table');
    await page.getByTestId(`approval-row-${id}`).getByTestId('approval-open').click();
    // The gates of the request are drawn in the drawing view, under the request that is open.
    await view(page, 'approvals-view-due');
    await expect(page.getByTestId('approval-open-why')).toContainText('contractor');
  } finally {
    // Taken back: what was written on the source is deleted, as approved; the request still waiting is withdrawn.
    await page.context().clearCookies();
    await login(page, 'auteur');
    if ((await contractor(page)).items.some((a) => a.name === extra.name)) {
      const del = await submitted(page, { kind: 'acl.delete', acls: [extra] });
      await page.context().clearCookies();
      await login(page, 'approbateur');
      await approve(page, del);
      await page.context().clearCookies();
      await login(page, 'auteur');
    }
    await page.request.post(`/api/v1/clusters/${ask}/approvals/${id}/withdraw`, { headers: { ...hold, 'X-CSRF-Token': await csrfOf(page) } });
  }
});

test('a copy of more than 500 ACLs keeps its drawing, the recipient has no « then », and taking one ACL out lets it go', async ({ page }) => {
  const from = `volumineux-${Date.now()}`;
  const to = `destinataire-${Date.now()}`;
  const acl = (i: number): ACL => ({ resource_type: 'topic', name: `plafond-${from}-${i}`, pattern: 'literal', principal: `User:${from}`, host: '*', operation: 'Read', permission: 'allow' });
  const made = Array.from({ length: 501 }, (_, i) => acl(i));
  try {
    // Two calls: a request takes 500 ACLs at most.
    await act(page, { kind: 'acl.create', acls: made.slice(0, 300) });
    await act(page, { kind: 'acl.create', acls: made.slice(300) });
    given.push(to);
    for (const lang of ['fr', 'en'] as const) {
      for (const width of [1280, 1920]) {
        await putLang(page, lang);
        await page.setViewportSize({ width, height: 1100 });
        await page.goto(`/c/atelier/security?open=p:User:${from}`);
        await page.getByTestId('principal-sheet-copy').click();
        await page.getByTestId('acl-copy-to').fill(`User:${to}`);
        await page.getByTestId('action-preview-button').click();
        await expect(page.getByTestId('action-blocker-copy_too_many')).toContainText(lang === 'fr' ? /501 ACL à créer.*s’arrête à 500/ : /501 ACLs to create: a copy stops at 500/);
        await expect(page.getByTestId('acl-copy')).toBeVisible();
        await expect(page.getByTestId('acl-copy-end-to')).not.toContainText(/puis|then/);
        await expect(page.getByTestId('action-confirm')).toBeDisabled();
        await page.screenshot({ path: `test-results/copy/e-plafond-${lang}-${width}.png` });
      }
    }
    // One ACL taken out: 500 are left, the drawing follows and the confirmation is open.
    await page.locator('[data-testid="acl-copy-line"]').first().click();
    await expect(page.getByTestId('action-blocker-copy_too_many')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
  } finally {
    // Nothing stays on atelier: the ACLs of the source are deleted, a page of 50 at a time.
    for (let n = 0; n < 12; n++) {
      const left = await aclsOf(page, from);
      if (!left.length) break;
      await act(page, { kind: 'acl.delete', acls: left });
    }
    expect(await aclsOf(page, from)).toHaveLength(0);
  }
});

test('a click on an ACL keeps the list where it was and the focus on the button, and the confirmation waits for the new preview', async ({ page }) => {
  const from = `liste-${Date.now()}`;
  const to = `vers-${Date.now()}`;
  const made: ACL[] = Array.from({ length: 30 }, (_, i) => ({ resource_type: 'topic', name: `liste-${from}-${String(i).padStart(2, '0')}`, pattern: 'literal', principal: `User:${from}`, host: '*', operation: 'Read', permission: 'allow' }));
  try {
    await act(page, { kind: 'acl.create', acls: made });
    given.push(to);
    await page.goto(`/c/atelier/security?open=p:User:${from}`);
    await page.getByTestId('principal-sheet-copy').click();
    await page.getByTestId('acl-copy-to').fill(`User:${to}`);
    await page.getByTestId('action-preview-button').click();
    const list = page.getByTestId('acl-copy-list');
    await expect(list).toBeVisible();
    await list.evaluate((el) => (el.scrollTop = 200));
    const before = await list.evaluate((el) => el.scrollTop);
    expect(before).toBeGreaterThan(0);
    // Slow the next preview so that the time of the calculation can be seen.
    await page.route('**/actions/plan', async (route) => {
      await new Promise((r) => setTimeout(r, 1200));
      await route.continue();
    });
    const box = page.locator('[data-testid="acl-copy-line"]').nth(10);
    await box.focus();
    await box.click();
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
    await expect(page.getByTestId('action-preview')).toBeVisible();
    expect(await list.evaluate((el) => el.scrollTop)).toBe(before);
    await expect(box).toBeFocused();
    await expect(page.locator('[data-testid="acl-copy-line"]').nth(10)).toHaveAttribute('data-state', 'removed');
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
    expect(await list.evaluate((el) => el.scrollTop)).toBe(before);
  } finally {
    await page.unroute('**/actions/plan');
    for (let n = 0; n < 2; n++) {
      const left = await aclsOf(page, from);
      if (!left.length) break;
      await act(page, { kind: 'acl.delete', acls: left });
    }
  }
});
