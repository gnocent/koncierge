import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { view } from './frame-helpers';

// The mark "critical" (v29, lot S0): an operator sets it from the page of a topic and from that of a group, it is still there after a
// reload, and a reader sees the badge without the switch. The cluster `banc` is read-only for its actions and the mark writes nothing to
// Kafka; the spec takes its marks off at the end so that the other specs find it as it was.
test.describe.configure({ mode: 'serial' });

// That of a topic is in its Description (0.59).
const topic = '/c/banc/t/orders?tab=description';
// The switch of a consumer group is on its Settings tab (0.59); the mark beside its name is on every tab.
const group = '/c/banc/g/billing?view=access';

async function unmark(page: Page) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  for (const path of ['topics/orders', 'groups/billing']) {
    await page.request.put(`/api/v1/clusters/banc/${path}/critical`, { data: { critical: false }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  }
}

test.afterAll(async ({ browser }) => {
  const page = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
  await login(page, 'admin');
  await unmark(page);
  await page.context().close();
});

for (const [what, path, key] of [
  ['topic', topic, 'topics/orders'],
  ['group', group, 'groups/billing'],
] as const) {
  test(`an operator marks a ${what} critical, and the mark is still there after a reload`, async ({ page }) => {
    await login(page, 'admin');
    await page.goto(path);
    const sw = page.getByTestId('critical-switch');
    await expect(sw).toBeVisible();
    await expect(sw).toHaveAttribute('aria-checked', 'false');
    await expect(page.getByTestId('critical-badge')).toHaveCount(0);

    await sw.click();
    await expect(sw).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('critical-badge')).toBeVisible();
    await expect(page.getByTestId('critical-badge')).toContainText('critique');

    await page.reload();
    await expect(page.getByTestId('critical-switch')).toHaveAttribute('aria-checked', 'true');
    await expect(page.getByTestId('critical-badge')).toBeVisible();
    // The server says it too, on the row and in the list of the marks.
    const marks = await (await page.request.get('/api/v1/clusters/banc/critical')).json();
    expect(marks.items.map((m: { kind: string; name: string }) => `${m.kind}:${m.name}`)).toContain(`${what}:${key.split('/')[1]}`);
  });
}

test('a reader sees the badge and not the switch', async ({ page }) => {
  await login(page, 'lecteur');
  for (const path of [topic, group]) {
    await page.goto(path);
    await expect(page.getByTestId('critical-badge')).toBeVisible();
    await expect(page.getByTestId('critical-switch')).toHaveCount(0);
  }
});

test('the journal says the mark was set on the topic', async ({ page }) => {
  await login(page, 'admin');
  await page.goto('/c/banc/journal');
  await view(page, 'audit-view-table');
  // The line of the table says the action and its target; what was done of the mark is read in the column of the line chosen.
  await page.locator('[data-testid="journal-entry"][data-action="critical.update"][data-target="orders"]').first().click();
  await expect(page.getByTestId('audit-sheet-entry').getByTestId('journal-critical')).toContainText('posée sur un topic');
});

test('an operator takes the mark off, and the badge goes', async ({ page }) => {
  await login(page, 'admin');
  await page.goto(topic);
  await page.getByTestId('critical-switch').click();
  await expect(page.getByTestId('critical-switch')).toHaveAttribute('aria-checked', 'false');
  await expect(page.getByTestId('critical-badge')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('critical-badge')).toHaveCount(0);
});
