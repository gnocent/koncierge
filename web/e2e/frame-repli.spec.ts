import { test, expect } from '@playwright/test';
import { screenPaths } from './frame-helpers';
import { login } from './helpers';

// A1: the line of an object never wraps, nothing of it overflows, its name stands once, and what does not fit is given up in order (`data-n` of the line:
// 0 whole, 1 name capped, 2 compact panes, 3 actions as icons). The level is read from the line, measured on its content: no threshold of width is written
// here, only that it never falls when the room grows.
const LONG_TOPIC =
  'entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes.environnement-production.region-europe-ouest.version-2026-11-majeure.partition-logiques';
const LONG_GROUP = 'application-de-rapprochement-comptable-des-reglements-interbancaires-europe-ouest';

interface Case {
  title: string;
  path: string;
  account: string;
  /** What the object is called: it stands once in the line (never in the way up). */
  name: string;
  tabs: boolean;
}
const cases: Case[] = [];
for (const [id, name, tabs] of [
  ['topic', 'orders', true],
  ['broker', 'broker 1', true],
  ['groupe', 'billing', true],
  ['machine', 'kafka-a', false],
  ['rack', 'dc-a', false],
  ['connecteur', 'warehouse-sink', true],
] as const) {
  const p = screenPaths().find((x) => x.id === id && !x.exemple);
  if (!p) throw new Error(`no address for ${id}`);
  cases.push({ title: `${p.path} (${id})`, path: p.path, account: p.compte === 'supa' ? 'admin' : p.compte, name, tabs });
}
// The names of the preset topics30: a topic of 180 characters and a group of 85.
cases.push({ title: 'the topic of 180 characters (topics30)', path: `/c/topics30/t/${encodeURIComponent(LONG_TOPIC)}`, account: 'admin', name: LONG_TOPIC, tabs: true });
cases.push({ title: 'the group of 85 characters (topics30)', path: `/c/topics30/g/${encodeURIComponent(LONG_GROUP)}`, account: 'admin', name: LONG_GROUP, tabs: true });

for (const c of cases) {
  test(`${c.title}: the line of the object keeps one row, says the name once, and its fold only grows as the room shrinks`, async ({ page }) => {
    test.setTimeout(120_000);
    await login(page, c.account);
    await page.setViewportSize({ width: 1600, height: 900 });
    await page.goto(c.path);
    const line = page.locator('[data-testid="screen"] .entete.objet');
    await expect(line).toHaveCount(1, { timeout: 60_000 });
    if (c.tabs) await expect(page.getByTestId('object-tabs')).toBeVisible();
    // The name is the title of the line; the way up names the parent only.
    await expect(line.locator('h1')).toContainText(c.name.replace(/^broker /, ''));
    expect((await line.locator('.fil').allTextContents()).join(' ')).not.toContain(c.name.replace(/^broker /, ''));
    const levels: number[] = [];
    for (const width of [1600, 1280, 1100, 900]) {
      await page.setViewportSize({ width, height: 900 });
      // Nothing overflows the line, at any level of the fold: the last one cuts, it does not spill.
      await expect.poll(async () => line.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
      const m = await line.evaluate((el) => ({ n: Number((el as HTMLElement).dataset.n), h: el.getBoundingClientRect().height, tabsTop: el.querySelector('[data-testid="object-tabs"]')?.getBoundingClientRect().top }));
      levels.push(m.n);
      expect(m.h, `one row at ${width} px`).toBeLessThanOrEqual(64);
      if (c.tabs) expect(m.tabsTop! - (await line.evaluate((el) => el.getBoundingClientRect().top)), `the tabs stay in the row at ${width} px`).toBeLessThan(m.h);
    }
    for (let i = 1; i < levels.length; i++) expect(levels[i], `levels ${levels}`).toBeGreaterThanOrEqual(levels[i - 1]);
  });
}
