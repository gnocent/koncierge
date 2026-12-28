import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { todo } from './frame-helpers';

// The icon "where this data comes from" (v29, lot I1, figure 2): absent while every source of the
// cluster is in time, present in the exceptional with its bubble, and leading to the cell of the health page.

test.beforeEach(() => {
  test.setTimeout(150_000);
});

test('no icon on a cluster that is read in time', async ({ page }) => {
  await login(page, 'sain');
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.every((c: { cells: { source: string; state: string }[] }) => c.cells.filter((x) => x.source === 'offsets')[0]?.state === 'ok'), {
      timeout: 90_000,
    })
    .toBe(true);
  await page.goto('/c/banc');
  await expect(page.getByTestId('summary-band')).toBeVisible();
  await expect(page.getByTestId('data-origin')).toHaveCount(0);
});

// v34 P1 a7 (SO-15): on the home the origin is no icon any more, it is in the state and only when abnormal: the advice names the silent brokers and leads to the
// cell of the health page; the bubble of the icon (source, rhythm, cause, last read) is now the bubble of that advice.
test('the state of the home says a mute broker and a silent agent, with the bubble of the origin, and leads to their cell on the health page', async ({ page }) => {
  await login(page, 'ecoute');
  await expect
    .poll(
      async () => {
        const h = await (await page.request.get('/api/v1/koncierge/health')).json();
        const cell = (id: string, src: string) => h.clusters.find((c: { id: string }) => c.id === id)?.cells.find((c: { source: string }) => c.source === src);
        return cell('mute', 'metadata')?.state === 'partial' && cell('agents', 'agents')?.state === 'partial';
      },
      { timeout: 120_000 },
    )
    .toBe(true);
  await page.goto('/c/mute');
  await expect(page.getByTestId('state-pill')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('data-origin')).toHaveCount(0);
  await todo(page);
  await expect(page.getByTestId('phys-home-mute')).toBeVisible();
  await page.getByTestId('phys-home-mute').hover();
  const bubble = page.locator('.tip-bubble');
  await expect(bubble).toContainText('D’où viennent ces données');
  await expect(bubble).toContainText('Source : Métadonnées de Mute');
  await expect(bubble).toContainText('Rythme prévu');
  await expect(bubble).toContainText('Cause connue : broker muet');
  await expect(bubble).toContainText('les derniers lus');
  const link = page.getByTestId('phys-home-origin-link');
  await expect(link).toHaveAttribute('href', /\/koncierge\/health\?cluster=mute&source=metadata$/);
  await link.click();
  await expect(page).toHaveURL(/\/koncierge\/health\?cluster=mute&source=metadata$/);
  await expect(page.getByTestId('health-detail').locator('h4')).toHaveText('Mute');
  await expect(page.getByTestId('health-detail').locator('dd').first()).toHaveText('métadonnées');
  // The cluster whose agents are silent: the state says it, the bubble names the agents, the link leads to the cell of the agents.
  await page.goto('/c/agents');
  await expect(page.getByTestId('state-pill')).toBeVisible({ timeout: 30_000 });
  await todo(page);
  await expect(page.getByTestId('phys-home-agents')).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('phys-home-agents').hover();
  await expect(page.locator('.tip-bubble')).toContainText('Agents de Agents');
  const agentsLink = page.getByTestId('phys-home-origin-link');
  await expect(agentsLink).toHaveAttribute('href', /\/koncierge\/health\?cluster=agents&source=agents$/);
  await agentsLink.click();
  await expect(page).toHaveURL(/\/koncierge\/health\?cluster=agents&source=agents$/);
  await expect(page.getByTestId('health-detail').locator('h4')).toHaveText('Agents');
  await expect(page.getByTestId('health-detail').locator('dd').first()).toHaveText('agents');
});

// v34 D1 a7 (SO-15): on the Topics screen the origin is in the state, only when it is abnormal: the pill is « muette » and the advice leads to the health page.
// v0.59: abnormal is a source that no longer reads the cluster (lost, late, failing, never). A mute broker warns on a fresh reading: the
// screen is not said mute for it; the late source is the health as served, one cell changed.
test('the state of the topics says a silent source', async ({ page }) => {
  await login(page, 'ecoute');
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.find((c: { id: string }) => c.id === 'mute')?.cells.some((x: { level: string }) => x.level === 'warn' || x.level === 'bad'), { timeout: 120_000 })
    .toBe(true);
  await page.goto('/c/mute/org?tab=topics');
  await expect(page.getByTestId('state-pill')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('state-pill')).not.toHaveAttribute('data-niveau', 'mute');
  await expect(page.getByTestId('topics-advice-mute')).toHaveCount(0);
  await page.route('**/api/v1/koncierge/health', async (route) => {
    const answer = await route.fetch();
    const body = await answer.json();
    const cell = body.clusters.find((c: { id: string }) => c.id === 'mute').cells.find((c: { source: string }) => c.source === 'metadata');
    Object.assign(cell, { state: 'late', level: 'warn' });
    await route.fulfill({ response: answer, json: body });
  });
  await page.reload();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'mute', { timeout: 30_000 });
  await expect(page.getByTestId('topics-advice-mute')).toBeVisible();
  await expect(page.getByTestId('topics-advice-mute-link')).toHaveAttribute('href', /\/koncierge\/health\?cluster=mute&source=metadata$/);
});
