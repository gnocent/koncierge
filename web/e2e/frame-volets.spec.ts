import { test, expect } from '@playwright/test';
import { ecrans } from '../src/lib/tree';
import { PANE_IDS, hasMenuPanes, screenPaths } from './frame-helpers';
import { login } from './helpers';

// Line 2 of panes, without a cluster: the page of the bricks (`/_briques`) has no entry of menu, only panes. Line 2 is there all the same,
// with its panes visible, and no « Écran ▾ » (there is no entry to put behind it).
test.describe('line 2 of panes outside a cluster', () => {
  test.use({ viewport: { width: 1500, height: 900 } });

  test('/_briques has a menu band with its panes visible and no « Écran ▾ »', async ({ page }) => {
    await login(page);
    await page.goto('/_briques');
    await expect(page.getByTestId('bricks-title')).toBeVisible();
    await expect(page.getByTestId('menu-band')).toHaveCount(1);
    const band = page.getByTestId('menu-band');
    await expect(band.getByTestId('bricks-pane-main')).toBeVisible();
    await expect(band.getByTestId('bricks-pane-empty')).toBeVisible();
    await expect(band.locator('[aria-haspopup]')).toHaveCount(0);
    await expect(band.locator('a[href]')).toHaveCount(0);
  });
});

// The current element of line 2 is one thing for the focus and for the keeping in sight: with panes, the entry of the screen is `hidden`
// (behind « Écran ▾ »), the target is the pane that is pressed.
test.describe('the current element of line 2', () => {
  for (const width of [1500, 600]) {
    test(`after an internal navigation, the focus is on the pressed pane of line 2, under no fade (${width} px)`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await login(page);
      await page.goto('/_briques');
      await expect(page.getByTestId('bricks-title')).toBeVisible();
      // Leave by an internal link, come back by the history: the screen is drawn again, after another one.
      await page.evaluate(() => {
        const a = document.createElement('a');
        a.href = '/c/atelier';
        a.id = 'hop';
        a.textContent = 'hop';
        document.body.append(a);
      });
      await page.locator('#hop').click();
      await expect(page).toHaveURL(/\/c\/atelier$/);
      await expect(page.getByTestId('menu-band')).toHaveCount(1);
      await page.goBack();
      await expect(page.getByTestId('bricks-title')).toBeVisible();
      const band = page.getByTestId('menu-band');
      const pressed = band.locator('[aria-pressed="true"]');
      await expect(pressed).toBeFocused();
      const fades = await page.evaluate(() => {
        const sc = document.querySelector('[data-testid="menu-scroller"]') as HTMLElement;
        const el = document.activeElement as HTMLElement;
        const r = el.getBoundingClientRect();
        const c = sc.getBoundingClientRect();
        const fl = parseFloat(sc.style.getPropertyValue('--fl')) || 0;
        const fr = parseFloat(sc.style.getPropertyValue('--fr')) || 0;
        return { leftOk: fl === 0 || r.left >= c.left + fl, rightOk: fr === 0 || r.right <= c.right - fr };
      });
      expect(fades).toEqual({ leftOk: true, rightOk: true });
    });
  }
});

// The screens of a cluster that have panes: their entries sit behind « Écran ▾ ». The list is read from the table (`volets` of each line), by `hasMenuPanes`.
// The screens of an object (A1): their panes sit on the line of the object, and line 2 keeps its entries in view, the current one highlighted.
// The screens with panes of Exploitation and Organisation (alerts, operations, security) are laid out the same way (human pass of the frame): entries on line 2, panes on line 3.
const OBJECTS = ['topic', 'broker', 'groupe', 'croisement', 'stream', 'connecteur', 'rack', 'machine', 'alertes', 'operations', 'securite'];
const WITH_PANES = [...new Set(screenPaths().filter(hasMenuPanes).map((p) => p.id))];

test.describe('« Écran ▾ » of the screens that have panes', () => {
  test.use({ viewport: { width: 1500, height: 900 } });

  test('the list is not empty and each of its lines is an address of screenPaths()', () => {
    expect(WITH_PANES.length).toBeGreaterThan(0);
    for (const id of WITH_PANES) expect(screenPaths().some((p) => p.id === id), id).toBe(true);
  });

  for (const p of screenPaths().filter(hasMenuPanes)) {
    test(`${p.path} (${p.id}, ${p.compte}): the entries are hidden while the menu is closed, visible after a click, none is missing, none is added`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      const band = page.getByTestId('menu-band');
      await expect(band).toHaveCount(1);
      const more = band.locator('button[aria-haspopup]');
      const wanted = [...ecrans.filter((e) => e.domaine === p.domaine && e.menu && e.si === null && e.testid).map((e) => e.testid as string), ...(p.conditionnelles[p.domaine] ?? [])];
      expect(wanted.length).toBeGreaterThan(0);
      if (OBJECTS.includes(p.id)) {
        // A1: the entries stay in view, no « Écran ▾ », the screen the object belongs to is the current one.
        await expect(more).toHaveCount(0);
        for (const id of wanted) await expect(band.getByTestId(id), id).toBeVisible();
        await expect(band.locator('a[aria-current="page"]')).toHaveCount(1);
        if (['alertes', 'operations', 'securite'].includes(p.id)) {
          // What the cluster does not offer does not appear: the entries of line 2 are exactly the expected ones.
          const menuIds = new Set(ecrans.filter((e) => e.menu && e.testid).map((e) => e.testid as string));
          const shown = (await band.locator('a[data-testid]').evaluateAll((els) => els.map((el) => el.getAttribute('data-testid') as string))).filter((i) => menuIds.has(i));
          expect(shown.filter((i) => ecrans.find((e) => e.testid === i)?.domaine === p.domaine).sort()).toEqual([...wanted].sort());
        }
        return;
      }
      await expect(more).toHaveCount(1);
      for (const id of wanted) await expect(band.getByTestId(id), id).toBeHidden();
      await expect(more).toHaveAttribute('aria-expanded', 'false');
      await more.click();
      for (const id of wanted) await expect(band.getByTestId(id), id).toBeVisible();
      // What the cluster does not offer does not appear when the menu opens: the entries of the line are exactly the expected ones.
      const menuIds = new Set(ecrans.filter((e) => e.menu && e.testid).map((e) => e.testid as string));
      const shown = (await band.locator('a[data-testid]').evaluateAll((els) => els.map((el) => el.getAttribute('data-testid') as string))).filter((i) => menuIds.has(i));
      expect(shown.filter((i) => ecrans.find((e) => e.testid === i)?.domaine === p.domaine).sort()).toEqual([...wanted].sort());
    });

    test(`${p.path} (${p.id}, ${p.compte}): after an internal navigation the focus is on the current pane, which is visible`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      await expect(page.getByTestId('menu-band')).toHaveCount(1);
      await page.evaluate(() => {
        const a = document.createElement('a');
        a.href = '/_briques';
        a.id = 'hop';
        a.textContent = 'hop';
        document.body.append(a);
      });
      await page.locator('#hop').click();
      await expect(page.getByTestId('bricks-title')).toBeVisible();
      await page.goBack();
      // The current pane: a pressed button on a v33 screen, the link that carries `aria-current` once the screen has `PanelTabs` (the selector of the frame, `SubMenu.CURRENT`).
      // An object holds its panes on its own line, which must be there; another screen, in the band of line 2.
      const band = OBJECTS.includes(p.id) ? page.getByTestId('object-tabs') : page.getByTestId('menu-band');
      await expect(band).toHaveCount(1);
      const pressed = band.locator('[aria-pressed="true"], [aria-current="page"]:not([hidden])');
      await expect(pressed).toHaveCount(1);
      await expect(pressed).toBeVisible();
      await expect(pressed).toBeFocused();
    });
  }
});

// One line of sub-menu: every pane of a screen is in the band of line 2, none stays in the content. The screens are the lines of the table that name panes (`PANE_IDS`).
// `Blocks` and `.viewbar .tabs` of Operations and of the mails are not `.row.tabs`: for them the check is on the identifiers.
const PANES: Record<string, { prefix: string; rowTabs?: boolean; except?: string }> = {
  topic: { prefix: 'topic-tab-', rowTabs: true },
  broker: { prefix: 'broker-tab-' },
  groupe: { prefix: 'group-view-', rowTabs: true },
  croisement: { prefix: 'group-view-', rowTabs: true },
  stream: { prefix: 'stream-tab-', rowTabs: true },
  connecteur: { prefix: 'connector-tab-' },
  operations: { prefix: 'operations-block-' },
  alertes: { prefix: 'alerts-tab-' },
  courriers: { prefix: 'compose-tab-' },
  rack: { prefix: 'rack-pane-' },
  machine: { prefix: 'machine-pane-' },
  reglages: { prefix: 'settings-view-' },
  // `security-tab-principal` is the button of the search of a principal, in the content: it is not a pane.
  securite: { prefix: 'security-tab-', except: 'security-tab-principal' },
};

test.describe('a single line of sub-menu', () => {
  test.use({ viewport: { width: 1500, height: 900 } });

  // The lines with a `lot` (« versions ») have no address yet: they are not in `screenPaths()`.
  const CHECKED = PANE_IDS.filter((id) => id !== 'bricks' && screenPaths().some((x) => x.id === id));

  test('every line of the table that names panes and has an address is checked, but the page of the bricks', () => {
    expect([...CHECKED].sort()).toEqual(Object.keys(PANES).sort());
  });

  for (const id of CHECKED) {
    const p = screenPaths().find((x) => x.id === id && !x.exemple);
    if (!p) throw new Error(`no address for ${id}`);
    test(`${p.path} (${id}): its panes are on the line of the object (A1) or under the band of line 2, none is left in the content`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      const band = page.getByTestId('menu-band');
      await expect(band).toHaveCount(1);
      const contenu = page.locator('[data-testid="screen"] .contenu');
      await expect(contenu).toHaveCount(1);
      const { prefix, rowTabs, except } = PANES[id];
      const own = (l: import('@playwright/test').Locator) => (except ? l.and(page.locator(`:not([data-testid="${except}"])`)) : l);
      // An object (A1) holds its panes on its own line, an other screen in the band of line 2.
      const inBand = own(OBJECTS.includes(id) ? page.getByTestId('object-tabs').locator(`[data-testid^="${prefix}"]`) : band.locator(`[data-testid^="${prefix}"]`));
      const total = await own(page.locator(`[data-testid^="${prefix}"]`)).count();
      expect(total, `${prefix}* on the page`).toBeGreaterThan(0);
      expect(await inBand.count(), `${prefix}* under the band`).toBe(total);
      await expect(own(contenu.locator(`[data-testid^="${prefix}"]`))).toHaveCount(0);
      if (rowTabs) await expect(contenu.locator('.row.tabs')).toHaveCount(0);
    });
  }
});

// Human pass of the frame: Exploitation and Organisation lay out their 2nd and 3rd levels like the other domains. Line 2 holds the entries of the domain
// (none behind « Écran ▾ ») and the panes (3rd level) stand on the line right under it, the line of the header.
test.describe('Exploitation and Organisation: entries on line 2, panes on line 3', () => {
  test.use({ viewport: { width: 1500, height: 900 } });
  for (const id of ['alertes', 'operations', 'securite']) {
    const p = screenPaths().find((x) => x.id === id && !x.exemple);
    if (!p) throw new Error(`no address for ${id}`);
    test(`${p.path} (${id}): no « Écran ▾ », the entries are on line 2, the panes are on line 3 under it`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      const band = page.getByTestId('menu-band');
      await expect(band).toHaveCount(1);
      await expect(band.locator('button[aria-haspopup]')).toHaveCount(0);
      await expect(band.locator('a[aria-current="page"]')).toHaveCount(1);
      const tabs = page.getByTestId('object-tabs');
      await expect(tabs).toHaveCount(1);
      await expect(tabs.locator('[aria-current="page"], [aria-pressed="true"]').first()).toBeVisible();
      const line2 = await band.boundingBox();
      const line3 = await tabs.boundingBox();
      if (!line2 || !line3) throw new Error('nothing drawn');
      expect(line3.y).toBeGreaterThanOrEqual(line2.y + line2.height - 1);
      // The panes are not in line 2.
      await expect(band.getByTestId('object-tabs')).toHaveCount(0);
    });
  }
});
