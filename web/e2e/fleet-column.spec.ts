import { test, expect, type Page } from '@playwright/test';
import { login, putLang } from './helpers';

// The column of the fleet: what to do for every cluster shown, the cluster alone once chosen. Named clusters of serve.sh only.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const column = (page: Page) => page.getByTestId('fleet-points');

/** Nothing in the column overflows its width or is written under 12 px. */
async function fits(page: Page) {
  const side = page.getByTestId('side-panel');
  const bad = await side.evaluate((root) => {
    const out: string[] = [];
    const w = root.getBoundingClientRect().right;
    for (const el of root.querySelectorAll<HTMLElement>('*')) {
      if (!el.childNodes.length || getComputedStyle(el).display === 'none') continue;
      const r = el.getBoundingClientRect();
      const own = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent?.trim());
      if (own && parseFloat(getComputedStyle(el).fontSize) < 12) out.push(`small ${el.tagName} ${el.textContent?.slice(0, 20)}`);
      if (r.width && r.right > w + 1 && !el.closest('svg')) out.push(`over ${el.tagName} ${el.textContent?.slice(0, 20)}`);
    }
    return out;
  });
  expect(bad).toEqual([]);
}

test('the three blocks, and each line leads to where to act (a subject that unfolds is in fleet-sizes)', async ({ page }) => {
  await page.goto('/');
  await expect(column(page)).toBeVisible({ timeout: 60_000 });
  await expect(column(page).getByRole('heading', { name: 'Que faire ?' })).toBeVisible();
  const act = page.getByTestId('fleet-park-act');
  await expect(act).toBeVisible({ timeout: 60_000 });
  await expect(act).toContainText('À traiter maintenant');
  for (const a of await act.locator('a').all()) await expect(a).toHaveAttribute('href', /^\/c\//);
  await expect(page.getByTestId('fleet-state-first')).toHaveAttribute('href', /^\/c\//);
  const watch = page.getByTestId('fleet-park-watch');
  await expect(watch).toContainText('À surveiller');
  await fits(page);
});

test('the filters narrow the column: a name, then an environment', async ({ page }) => {
  test.setTimeout(150_000);
  // the clusters the lines of the column lead to, and those that the drawing holds
  const seen = async () => ({
    drawn: await page.locator('[data-testid^="fleet-block-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.slice('fleet-block-'.length))),
    led: await column(page).locator('a').evaluateAll((els) => [...new Set(els.map((e) => decodeURIComponent(e.getAttribute('href')!.split(/[/?]/)[2])))]),
  });
  await page.goto('/');
  await expect(page.getByTestId('fleet-park-act')).toBeVisible({ timeout: 60_000 });
  const all = (await seen()).drawn.length;
  for (const [query, inside, outside] of [['q=perdu', 'perdu', 'saturation'], ['env=qualification', 'saturation', 'perdu']]) {
    await page.goto(`/?${query}`);
    await expect(page.getByTestId(`fleet-block-${inside}`)).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId(`fleet-block-${outside}`)).toHaveCount(0);
    await expect(column(page).locator('a').first()).toBeVisible({ timeout: 60_000 });
    const now = await seen();
    expect(now.drawn.length).toBeLessThan(all);
    expect(now.led.length).toBeGreaterThan(0);
    expect(now.led.filter((id) => !now.drawn.includes(id)), `led to by ?${query}, and not drawn`).toEqual([]);
  }
});

test('nothing to do says so', async ({ page }) => {
  await page.route((u) => u.pathname === '/api/v1/fleet', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const well = { state: 'ok', level: { state: 'ok' }, counts: { severe: 0, warn: 0, info: 0, upcoming: 0 }, attention: 0 };
    body.items = body.items.filter((c: { id: string }) => c.id === 'banc').map((c: object) => ({ ...c, ...well }));
    body.actions = { items: [], total: 0 };
    await route.fulfill({ response: res, json: body });
  });
  await page.route((u) => u.pathname === '/api/v1/fleet/blocks', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const b of body.blocks) b.lines = [];
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/');
  await expect(page.getByTestId('fleet-park-nothing')).toBeVisible({ timeout: 60_000 });
  await expect(column(page).locator('a, button')).toHaveCount(0);
});

test('a cluster chosen is alone in the column, with its way back', async ({ page }) => {
  await page.goto('/?cluster=flotte');
  const d = page.getByTestId('fleet-detail-flotte');
  await expect(d).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('fleet-points')).toHaveCount(0);
  await expect(page.getByTestId('fleet-back')).toContainText('Tout le parc');
  await expect(page.getByTestId('fleet-back')).toContainText('Échap');
  await expect(page.getByTestId('fleet-detail-topics-flotte')).toHaveText(/\d/, { timeout: 60_000 });
  await expect(page.getByTestId('fleet-detail-enter-flotte')).toHaveAttribute('href', '/c/flotte');
  await expect(page.getByTestId('fleet-detail-alerts-flotte')).toHaveAttribute('href', '/c/flotte/alerts');
  await fits(page);
});

test('an unreachable cluster says why, and leads to its page', async ({ page }) => {
  await page.goto('/?cluster=perdu');
  const d = page.getByTestId('fleet-detail-perdu');
  await expect(d).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('fleet-detail-cause-perdu')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('fleet-detail-open-perdu')).toHaveAttribute('href', /\/c\/perdu$/);
  await page.getByTestId('fleet-back').click();
  const act = page.getByTestId('fleet-park-act');
  await expect(act.locator('a[href="/c/perdu"]')).toBeVisible({ timeout: 60_000 });
});

test('in English the column speaks English, and still fits', async ({ page }) => {
  await putLang(page, 'en');
  try {
    await page.goto('/');
    await expect(column(page).getByRole('heading', { name: 'What to do?' })).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('fleet-park-act')).toContainText('To handle now');
    await fits(page);
    await page.goto('/?cluster=flotte');
    await expect(page.getByTestId('fleet-back')).toContainText('The whole fleet');
    await expect(page.getByTestId('fleet-back')).toContainText('Esc');
  } finally {
    await putLang(page, 'fr');
  }
});
