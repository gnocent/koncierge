import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';

// The assistant and the security: it reads who may do what with a tool, prepares the ACLs of a
// consumer, or the deletion of some, and the link opens the Security screen of `atelier` with the
// form filled; nothing is written until the person confirms there. A cluster the person does not
// see stays unknown to the tools. The panel talks to the scripted endpoint of fake-llm.mjs.

const aclsOf = async (page: Page, principal: string) =>
  (await (await page.request.get(`/api/v1/clusters/atelier/security/acls?principal=${principal}&limit=1`)).json()).total as number;

async function token(page: Page): Promise<string> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/me/tokens', {
    data: { name: `assistant-security ${Date.now()}` },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
  });
  return (await r.json()).token;
}

/** A tool called over MCP: its error flag, and its text. */
async function tool(page: Page, bearer: string, name: string, args: Record<string, unknown>) {
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const res = (await r.json()).result;
  const text: string = res.content[0].text;
  return { isError: !!res.isError, text, json: res.isError ? null : JSON.parse(text) };
}

test.describe('assistant and security', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 950 });
  });

  test('the panel reads the rights with a tool, then prepares an ACL: its link opens the filled form, the person confirms', async ({ page }) => {
    await login(page);
    await page.goto('/c/atelier');
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Qui peut écrire sur orders ?');
    await page.getByTestId('assistant-input').press('Enter');
    const read = page.getByTestId('assistant-assistant').last();
    await expect(read).toContainText('principaux ont des droits sur topic:orders');
    await expect(read.locator('.step')).toHaveText(['access']);

    await page.getByTestId('assistant-input').fill('Prépare un droit de lecture pour e2e-assistant sur orders');
    await page.getByTestId('assistant-input').press('Enter');
    const plan = page.getByTestId('assistant-assistant').last();

    // The one link opens the Security screen, whose form is filled and previewed; the plan leaves the address.
    await expect(page).toHaveURL(/\/c\/atelier\/security$/);
    await expect(page.getByTestId('action-preview')).toBeVisible();
    // The preview folds the assistant; opened again, it holds the answer and its tool.
    await page.getByTestId('side-assistant-title').click();
    await expect(plan).toContainText('Le plan est prêt');
    await expect(plan.locator('.step')).toHaveText(['plan_acl']);
    await expect(page.getByTestId('acl-who')).toHaveValue('User:e2e-assistant');
    await expect(page.getByTestId('acl-new-consumer')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('acl-topic')).toHaveValue('orders');
    await expect(page.getByTestId('acl-group')).toHaveValue('e2e-assistant-group');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'acl.create');
    await expect(page.getByTestId('plan-acl-binding')).toHaveCount(3);
    await expect(page.locator('[data-testid="plan-rights-row"][data-principal="User:e2e-assistant"][data-gains="Read,Describe"]')).toHaveCount(2);
    await page.screenshot({ path: 'test-results/security/assistant-plan.png' });

    // Nothing ran: the assistant prepared, the person has not confirmed.
    expect(await aclsOf(page, 'e2e-assistant')).toBe(0);
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    expect(await aclsOf(page, 'e2e-assistant')).toBe(3);
  });

  test('a deletion is read as the entries stand, prepared, and opens the deletion of exactly those, which the person confirms', async ({ page }) => {
    await login(page);
    const who = `e2e-gone-${Date.now()}`;
    const acl = (operation: string) => ({ resource_type: 'topic', pattern: 'literal', name: 'orders', principal: `User:${who}`, host: '*', operation, permission: 'allow' });
    await act(page, { kind: 'acl.create', acls: [acl('Read'), acl('Describe')] });
    const bearer = await token(page);

    // The assistant reads the entries before it proposes to delete one: one entry, its two operations.
    const read = await tool(page, bearer, 'acls', { cluster: 'atelier', principal: who });
    expect(read.json.entries).toHaveLength(1);
    expect(read.json.entries[0]).toMatchObject({ resource_type: 'topic', name: 'orders', host: '*', permission: 'allow', operations: ['Read', 'Describe'] });
    const planned = await tool(page, bearer, 'plan_acl', { cluster: 'atelier', action: 'delete', principal: who, resource_type: 'topic', name: 'orders', operations: ['Read'] });
    expect(planned.json.kind).toBe('acl.delete');
    expect(planned.json.acls.total).toBe(1);
    const url = new URL(planned.json.link);
    expect(url.pathname).toBe('/c/atelier/security');

    await page.goto(url.pathname + url.search);
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'acl.delete');
    await expect(page.getByTestId('plan-acl-binding')).toHaveCount(1);
    await expect(page.locator('[data-testid="plan-acl-binding"]')).toHaveAttribute('data-operation', 'Read');
    await expect(page).toHaveURL(/\/c\/atelier\/security$/);
    expect(await aclsOf(page, who)).toBe(2);
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    // Read is gone, Describe stays: exactly what was prepared.
    expect(await aclsOf(page, who)).toBe(1);
  });

  test('a cluster the person does not see is unknown to the tools, and a reader prepares nothing', async ({ page }) => {
    // alice operates banc, reads demo and atelier, and has nothing on large (roles.spec.ts).
    await login(page, 'alice');
    const bearer = await token(page);
    const hidden = await tool(page, bearer, 'access', { cluster: 'large', resource: 'topic:orders' });
    expect(hidden.isError).toBe(true);
    expect(hidden.text).toContain('unknown cluster');
    const missing = await tool(page, bearer, 'access', { cluster: 'nowhere', resource: 'topic:orders' });
    expect(hidden.text).toBe(missing.text);
    expect((await tool(page, bearer, 'list_clusters', {})).text).not.toContain('"id":"large"');

    // Reading the rights of atelier is allowed; preparing an ACL there is not.
    const read = await tool(page, bearer, 'access', { cluster: 'atelier', resource: 'topic:orders' });
    expect(read.isError).toBe(false);
    expect(read.json.principals_total).toBeGreaterThan(0);
    const refused = await tool(page, bearer, 'plan_acl', { cluster: 'atelier', recipe: 'consumer', principal: 'x', topic: 'orders', group: 'g' });
    expect(refused.isError).toBe(true);
    expect(refused.text).toContain('operator role required');
  });
});
