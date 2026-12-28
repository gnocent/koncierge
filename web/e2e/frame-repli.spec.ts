import { test, expect } from '@playwright/test';
import { screenPaths, unnamedButtons } from './frame-helpers';
import { login } from './helpers';

// A1: nothing of the line of an object overflows, its name stands once, and what does not fit is given up in order (`data-n` of the line: 0 whole, 1 name
// capped, 2 compact panes, 3 to 5 buttons and way up without drawings or words, 6 two rows, the actions under the rest, 7 three rows). Above 800 px it is
// one row, else two, else three, and a button never loses its name. The level is read from the line, measured on its content: no threshold of width is
// written here, only that it never falls when the room grows.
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
  test(`${c.title}: the line of the object takes the fewest rows, says the name once, and its fold only grows as the room shrinks`, async ({ page }) => {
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
      const m = await line.evaluate((el) => {
        const line = el as HTMLElement;
        const rect = (sel: string) => line.querySelector(sel)?.getBoundingClientRect();
        const n = Number(line.dataset.n);
        const name = rect('h1')!;
        const tabs = rect('[data-testid="object-tabs"]');
        const actions = rect('.actions');
        // Whether the level under this one would not have held: 5 overflows the one row, the first row of 6 takes more than one line.
        let needed = true;
        if (n === 6) {
          line.dataset.n = '5';
          needed = line.scrollWidth > line.clientWidth + 1;
        } else if (n === 7) {
          line.dataset.n = '6';
          const boxes = [...line.children].filter((c) => !c.matches('.actions, .spacer') && c.getClientRects().length).map((c) => c.getBoundingClientRect());
          needed = Math.max(...boxes.map((b) => b.top)) >= Math.min(...boxes.map((b) => b.bottom));
        }
        line.dataset.n = String(n);
        return {
          n,
          needed,
          h: line.getBoundingClientRect().height,
          tabsUnder: tabs ? tabs.top >= name.bottom : false,
          actionsUnder: actions ? actions.top >= (tabs ?? name).bottom - 1 : undefined,
        };
      });
      levels.push(m.n);
      expect(m.needed, `no fewer rows would hold at ${width} px (level ${m.n})`).toBe(true);
      if (m.n < 6) expect(m.h, `one row at ${width} px`).toBeLessThanOrEqual(64);
      else expect(m.h, `${m.n === 6 ? 'two' : 'three'} rows at ${width} px`).toBeLessThanOrEqual(m.n === 6 ? 96 : 150);
      if (c.tabs) expect(m.tabsUnder, `the tabs stand on the row of the name up to level 6, under it at 7 (${width} px, level ${m.n})`).toBe(m.n === 7);
      if (m.actionsUnder !== undefined) expect(m.actionsUnder, `the actions have their own row from level 6 (${width} px, level ${m.n})`).toBe(m.n >= 6);
      expect(await unnamedButtons(line), `buttons without a visible name at ${width} px`).toEqual([]);
    }
    for (let i = 1; i < levels.length; i++) expect(levels[i], `levels ${levels}`).toBeGreaterThanOrEqual(levels[i - 1]);
  });
}

// L0.6e: on two or three rows the actions have the whole width: no name is cut while their row holds in the window.
test('the line of a broker: no name of an action is cut while the row of actions holds', async ({ page }) => {
  test.setTimeout(120_000);
  const c = cases.find((x) => x.name === 'broker 1')!;
  await login(page, c.account);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(c.path);
  const bar = page.locator('[data-testid="screen"] .entete.objet [data-testid="action-bar"]');
  await expect(bar.locator('.act').first()).toBeVisible({ timeout: 60_000 });
  const cut = () =>
    bar.locator('.act').evaluateAll((els) =>
      (els as HTMLElement[])
        .filter((el) => {
          // A cut name ends in « … » and is not the whole one, which the button says in `aria-label`; some names end so by themselves.
          const full = el.getAttribute('aria-label');
          const shown = (el.textContent ?? '').trim();
          return el.scrollWidth > el.clientWidth + 1 || (!!full && shown !== full && shown.endsWith('…'));
        })
        .map((el) => (el.textContent ?? '').trim()),
    );
  const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  for (const width of [1440, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await expect.poll(cut, { message: `names cut at ${width} px` }).toEqual([]);
    expect(await sideways(), `sideways at ${width} px`).toBeLessThanOrEqual(0);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(sideways, { message: 'sideways at 390 px' }).toBeLessThanOrEqual(0);
});
