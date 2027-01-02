import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// The Settings tab of the page of a consumer group (0.59): two axes, what rings and watches, and who may do what. Clusters of the e2e server only;
// the refusal, the account of several ACLs and the missing authorizer, which no consumer group of a preset shows here, are the real answer of the server, retouched.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const alerts = (page: Page) => page.getByTestId('group-alerts');
const detail = (page: Page) => page.getByTestId('group-settings-detail');
const verdict = (page: Page) => page.getByTestId('group-settings-top-verdict');
const shipped = (page: Page, kind: string) => page.locator(`[data-testid="group-shipped"][data-kind="${kind}"]`);
const over = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
const curve = (page: Page) => alerts(page).locator('.curve svg').first();

test('a late group: the verdict and the box at the left say what rings, the curve is drawn, a rule that watches is chosen and let go', async ({ page }) => {
  test.setTimeout(700_000);
  const group = 'eta-predictor-consumer';
  await expect
    .poll(async () => (await (await page.request.get(`/api/v1/clusters/lente/groups/${group}`)).json()).summary?.lag ?? 0, { timeout: 600_000, intervals: [5_000] })
    .toBeGreaterThan(0);
  await page.goto(groupUrl('lente', group, 'access'));
  // « Rien ne sonne » is what a server that has just started says, until its rules are evaluated.
  await expect(verdict(page)).toHaveText(/^(?!\s*Rien ne sonne).*(sonne|dépassée)/s, { timeout: 300_000 });
  await expect(alerts(page).locator('.ring .box.bad, .ring .box.warn').first()).toBeVisible();
  await expect(curve(page)).toBeVisible();
  // Without a choice, the right column says what rings.
  const title = detail(page).getByTestId('object-detail');
  await expect(title).toBeVisible();
  const ringing = await title.innerText();

  const cell = alerts(page).locator('[data-testid="group-shipped"][data-active="true"]:has(button)').first();
  const button = cell.locator('button');
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => title.innerText()).not.toBe(ringing);
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await expect(button).toHaveAttribute('aria-pressed', 'false');
  await button.focus();
  await page.keyboard.press('Enter');
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await expect(button).toHaveAttribute('aria-pressed', 'false');
});

test('a rule created for a group: its name, its sentence and the way to tune it; a group that no rule aims at says so', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'supa');
  await page.goto(groupUrl('thresholds', 'clickstream-agg', 'access'));
  const late = alerts(page).locator('[data-testid="group-rule"][data-name="late-click"]');
  await expect(late).toContainText('late-click', { timeout: 30_000 });
  await expect(late).toContainText('de retard');
  await expect(late.getByTestId('group-rule-link')).toHaveAttribute('href', /view=rules&edit=late-click/);
  await page.goto(groupUrl('gestes', 'legacy-reporting', 'access'));
  await expect(page.getByTestId('group-no-rule')).toBeVisible({ timeout: 30_000 });
});

for (const [cluster, group] of [['gestes', 'legacy-reporting'], ['verdicts', 'referentiel-clients']]) {
  test(`without a member (${group}): no rule that reads the members says it is calm`, async ({ page }) => {
    await page.goto(groupUrl(cluster, group, 'access'));
    await expect(alerts(page).locator('[data-testid="group-shipped"]').first()).toBeAttached({ timeout: 30_000 });
    for (const kind of ['growing_lag', 'group_stuck']) {
      const rule = shipped(page, kind);
      if ((await rule.getAttribute('data-active')) === 'false') continue;
      await expect(rule).toContainText('Aucun membre');
      await expect(rule).not.toHaveAttribute('title', /calme/);
    }
  });
}

// The e2e server opens an alert at once: the rule past its threshold that has not rung yet is its answer with the alerts taken out.
test('a group that keeps rebalancing: the rule of the rebalances is past, with its curve and its threshold', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/storm\/rules\?/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const s of body.coverage.shipped) delete s.episode;
    return route.fulfill({ response: res, json: body });
  });
  await page.goto(groupUrl('storm', 'stock-reservations', 'access'));
  await expect(verdict(page)).toHaveText(/dépassée/, { timeout: 90_000 });
  await expect(shipped(page, 'group_rebalancing')).toHaveAttribute('data-active', 'true');
  await expect(curve(page)).toBeVisible();
  await expect(alerts(page)).toContainText('Rééquilibrages en boucle');
  await expect(alerts(page)).toContainText(/en une heure, seuil \d+/);
});

test('a silence: an operator sets it an hour from the detail and lifts it; a reader has no gesture', async ({ page }) => {
  await page.goto(groupUrl('storm', 'stock-reservations', 'access'));
  await expect(verdict(page)).toHaveText(/sonne/, { timeout: 90_000 });
  await page.getByTestId('group-mute').click();
  await page.getByTestId('group-mute-yes').click();
  await expect(page.getByTestId('group-silence').first()).toBeVisible();
  await page.getByTestId('group-unmute').click();
  await expect(page.getByTestId('group-silence')).toHaveCount(0);

  await page.context().clearCookies();
  await login(page, 'lecteur');
  await page.goto(groupUrl('storm', 'stock-reservations', 'access'));
  await expect(verdict(page)).toHaveText(/sonne/, { timeout: 90_000 });
  await expect(detail(page).getByTestId('object-detail')).toBeVisible();
  for (const id of ['group-mute', 'group-unmute', 'group-rule-create', 'critical-switch']) await expect(page.getByTestId(id), id).toHaveCount(0);
});

test('Access: the axis in the address, a line per account, the super users, the way to the ACLs, the chosen account', async ({ page }) => {
  await page.goto(groupUrl('banc', 'billing', 'access'));
  await expect(alerts(page)).toBeVisible();
  await expect(page.getByTestId('access')).toHaveCount(0);
  await page.getByTestId('group-settings-axis-access').click();
  await expect(page).toHaveURL(/axe=access/);
  await expect(alerts(page)).toHaveCount(0);
  const ops = page.locator('[data-testid="access-principal"][data-principal="User:ops"]');
  await expect(ops).toBeVisible();
  const line = ops.locator('xpath=..');
  await expect(line.locator('[data-op="Describe"]')).toHaveAttribute('data-state', 'allow');
  await expect(line.locator('[data-op="Read"]')).toHaveAttribute('data-state', 'none');
  await expect(page.getByTestId('access-supers')).toContainText('koncierge');
  await expect(page.getByTestId('access-acls')).toHaveAttribute('href', /type=group&name=billing&match=resource/);
  await ops.click();
  await expect(ops).toHaveAttribute('aria-pressed', 'true');
  await expect(detail(page)).toContainText('User:ops');
  await expect(detail(page).getByTestId('access-read')).toBeVisible();
});

test('Access: a refusal is said on its account, the ACLs of one account are in one line', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/banc\/security\/access\?/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const acl = (operation: string, permission: string) => ({ resource_type: 'group', pattern: 'literal', name: 'billing', principal: 'User:contractor', host: '*', operation, permission });
    body.resource.principals.push({
      principal: 'User:contractor',
      rights: [
        { operation: 'Read', effect: 'deny', acls: [acl('Read', 'deny')] },
        { operation: 'Describe', effect: 'allow', acls: [acl('Describe', 'allow')] },
      ],
    });
    return route.fulfill({ response: res, json: body });
  });
  await page.goto(groupUrl('banc', 'billing', 'access', { axe: 'access' }));
  const account = page.locator('[data-testid="access-principal"][data-principal="User:contractor"]');
  await expect(account).toHaveCount(1);
  const line = account.locator('xpath=..');
  await expect(line.locator('[data-op="Read"]')).toHaveAttribute('data-state', 'deny');
  await expect(line.locator('[data-op="Read"]')).toContainText('refusé');
  await expect(line.locator('.acl')).toHaveCount(2);
});

// Every consumer group of `wide`, the cluster without an authorizer, is too large for this tab (it keeps the screen of before): the answer is told so.
test('Access on a cluster without an authorizer says so', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/banc\/security\/access\?/, async (route) => {
    const res = await route.fetch();
    const { resource, ...body } = await res.json();
    return route.fulfill({ response: res, json: { ...body, state: 'no_authorizer' } });
  });
  await page.goto(groupUrl('banc', 'billing', 'access', { axe: 'access' }));
  await expect(page.getByTestId('security-state-no_authorizer')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('access-principal')).toHaveCount(0);
});

test('the switch « critical »: the mark comes beside the name and stays on Lag, then goes', async ({ page }) => {
  await page.goto(groupUrl('banc', 'analytics', 'access'));
  const sw = page.getByTestId('critical-switch');
  await expect(sw).toHaveAttribute('aria-checked', 'false', { timeout: 30_000 });
  await sw.click();
  await expect(sw).toHaveAttribute('aria-checked', 'true');
  await expect(page.getByTestId('critical-badge')).toBeVisible();
  await page.getByTestId('group-view-topics').click();
  await expect(page.getByTestId('critical-badge')).toBeVisible();
  await page.getByTestId('group-view-access').click();
  await sw.click();
  await expect(sw).toHaveAttribute('aria-checked', 'false');
  await expect(page.getByTestId('critical-badge')).toHaveCount(0);
});

test('at a past date: the unread messages of then, no rule, the access still read', async ({ page }) => {
  const at = (await (await page.request.get('/api/v1/clusters/lente/summary')).json()).at - 3_600_000;
  await page.goto(groupUrl('lente', 'eta-predictor-consumer', 'access', { at: String(at) }));
  await expect(page.getByTestId('group-settings-past')).toBeVisible({ timeout: 90_000 });
  await expect(curve(page)).toBeVisible();
  for (const id of ['group-rule', 'group-shipped', 'group-rule-create', 'group-silence', 'group-mute']) await expect(page.getByTestId(id), id).toHaveCount(0);
  await page.getByTestId('group-settings-axis-access').click();
  await expect(page.getByTestId('access-acls')).toBeVisible();
  await expect(page.getByTestId('access-principal').first()).toBeVisible();
});

test('the screen holds at 1440 x 900 on both axes, and nothing overflows sideways at 390 px', async ({ page }) => {
  for (const axe of ['alerts', 'access']) {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(groupUrl('banc', 'billing', 'access', axe === 'access' ? { axe } : {}));
    const card = page.getByTestId(axe === 'access' ? 'access' : 'group-alerts');
    await expect(card.locator(axe === 'access' ? '[data-testid="access-principal"]' : '[data-testid="group-shipped"]').first()).toBeAttached({ timeout: 30_000 });
    const box = (await card.boundingBox())!;
    const band = (await page.getByTestId('time-band').boundingBox())!;
    expect(box.y + box.height, `${axe}: the card ends above the foot`).toBeLessThanOrEqual(band.y + 1);
    await page.setViewportSize({ width: 390, height: 844 });
    await expect.poll(() => over(page), { message: `${axe}: sideways at 390 px` }).toBeLessThanOrEqual(0);
  }
});

test('a filter posed on another tab is said here, and taken off', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'access', { q: 'orders' }));
  await page.getByTestId('group-settings-zoom-out').click();
  await expect(page).not.toHaveURL(/[?&]q=/);
});
