// Helpers of the specs that walk the frame: five domains, a second line of screens with « Écran ▾ », the time band folded in the foot.
import { expect, type Locator, type Page } from '@playwright/test';
import { domaines, ecrans, hrefOf, type Domaine, type Offre } from '../src/lib/tree';

// The domain of each screen, from the table of the tree (`ecrans`): the file it is in.
export const DOMAINS: Domaine[] = domaines;
const domainOfTestid = new Map<string, string>();
for (const e of ecrans) if (e.testid) domainOfTestid.set(e.testid, e.domaine);

/** One example of the table of d0a: a cluster of the simulator, an account, what the cluster offers to that account (the 6 flags), and the conditional entries of line 2 that follow, by domain (their `data-testid`; the entries without `si` are not written here). */
export interface Exemple {
  id: string;
  cluster: string;
  compte: 'admin' | 'lecteur' | 'auteur';
  offre: Required<Offre>;
  conditionnelles: Partial<Record<Domaine, string[]>>;
}

const flags = (schema_registry: boolean, connect: boolean, actions: boolean, approvals: boolean, operates: boolean): Required<Offre> => ({
  schema_registry, connect, actions, teams: true, approvals, operates,
});

// `teams` is the same on every cluster and for every account of the simulator (see the note, part 5): no example offers it not.
export const EXEMPLES: Exemple[] = [
  { id: 'X1', cluster: 'banc', compte: 'admin', offre: flags(false, false, false, false, true), conditionnelles: { exploitation: ['tab-journal'] } },
  { id: 'X2', cluster: 'schemas30', compte: 'admin', offre: flags(true, false, true, false, true), conditionnelles: { donnees: ['tab-schemas'], exploitation: ['tab-replays', 'tab-journal'] } },
  { id: 'X3', cluster: 'histoire', compte: 'admin', offre: flags(false, true, true, false, true), conditionnelles: { consommation: ['tab-connect'], exploitation: ['tab-replays', 'tab-journal'] } },
  { id: 'X4', cluster: 'banc', compte: 'lecteur', offre: flags(false, false, false, false, false), conditionnelles: {} },
  { id: 'X5', cluster: 'approvals', compte: 'auteur', offre: flags(false, false, true, true, true), conditionnelles: { exploitation: ['tab-replays', 'tab-approvals', 'tab-journal'] } },
  { id: 'X6', cluster: 'approvals', compte: 'lecteur', offre: flags(false, false, true, false, false), conditionnelles: { exploitation: ['tab-replays'] } },
];
const exemple = (id: string): Exemple => EXEMPLES.find((x) => x.id === id) as Exemple;

/** An address a proof walks: a line of the table without `lot`, its address on the simulator, and the cluster, the account and the offer of THAT cluster for that account, with the conditional entries expected on line 2 (by domain). `cluster` is `null` outside a cluster. */
export interface ScreenPath {
  /** The `id` of the line of the table. */
  id: string;
  /** `true` for an address added for an example (X2 to X6) of a screen already walked on X1: a proof that does not depend on the offer may keep the entries `exemple: false`. */
  exemple: boolean;
  domaine: Domaine;
  path: string;
  cluster: string | null;
  compte: Exemple['compte'] | 'supa';
  offre: Required<Offre> | null;
  conditionnelles: Exemple['conditionnelles'];
}

/** Whether the address has a line 2 (the group « with line 2 » of the proofs of the stack and of the height): every address of a cluster whose screen is in a domain (the dashboard of a cluster is outside the domains: line 2 has no entry to show, the frame draws none), and a line of the table that names panes. */
/** The screens whose header takes two rows at the width of the proofs (1500 px): the broker, whose name, panes, state and named buttons do not hold on one. */
export const TWO_LINE_HEADER = new Set<string>(['broker']);

/** The screens whose line 2 (Health / Rights, `PanelTabs`) depends on the role, not on the screen: the table cannot say it, only a super administrator has it (H2). */
const LINE2_FOR_SUPER = new Set(['sante', 'droits']);

export const hasLine2 = (p: ScreenPath): boolean =>
  (p.cluster !== null && p.domaine !== 'hors') || (ecrans.find((l) => l.id === p.id)?.volets.length ?? 0) > 0 || (LINE2_FOR_SUPER.has(p.id) && p.compte === 'supa');

/** The lines of the table that name panes (`volets`): the source of the proofs of the panes, none is written by hand elsewhere. */
export const PANE_IDS: string[] = ecrans.filter((l) => l.volets.length > 0).map((l) => l.id);

/** Whether the address is inside a cluster and its screen has panes: its entries sit behind « Écran ▾ ». */
export const hasMenuPanes = (p: ScreenPath): boolean => p.cluster !== null && PANE_IDS.includes(p.id);

/** The page of the sign-in, rendered apart: without a session, it has no frame. */
export const LOGIN_PATH = '/login';

// Clusters the table of examples does not hold, read in serve.sh and in `offreOf` (frame.svelte.ts): `pilote` declares a simulated Connect (the offer of X3), `suite` and `agents` declare no registry,
// no Connect and no actions, and `admin` operates them: the offer of X1. `streams33` is open to actions (`actions: {enabled: true}`), nothing else: X1 plus the replays.
const OTHER_CLUSTERS: Record<string, Exemple> = {
  suite: { ...exemple('X1'), id: 'suite', cluster: 'suite' },
  agents: { ...exemple('X1'), id: 'agents', cluster: 'agents' },
  pilote: { ...exemple('X3'), id: 'pilote', cluster: 'pilote' },
  streams33: { ...exemple('X2'), id: 'streams33', cluster: 'streams33', offre: flags(false, false, true, false, true), conditionnelles: { exploitation: ['tab-replays', 'tab-journal'] } },
};

// The objects the simulator holds: a topic, a group, a broker, a rack, a machine, an application (the cluster is the one of the other specs).
// The screen of the approvals is on X5: `pages/Cluster.svelte` shows `tab-approvals` on that screen whatever the offer (`approvals: o.approvals || view === 'approvals'`), so only a cluster that offers it keeps the line 2 honest.
const OBJECTS: Record<string, { params: Record<string, string>; on?: Exemple }> = {
  topic: { params: { topic: 'orders' } },
  groupe: { params: { group: 'billing' } },
  croisement: { params: { group: 'billing', topic: 'orders' } },
  broker: { params: { broker: '1' }, on: OTHER_CLUSTERS.agents },
  rack: { params: { rack: 'dc-a' }, on: OTHER_CLUSTERS.suite },
  machine: { params: { machine: 'kafka-a' }, on: OTHER_CLUSTERS.suite },
  stream: { params: { app: 'orders-enricher' }, on: OTHER_CLUSTERS.streams33 },
  streams: { params: {}, on: OTHER_CLUSTERS.streams33 },
  approbations: { params: {}, on: exemple('X5') },
  connecteur: { params: { connect: 'main', connector: 'warehouse-sink' }, on: OTHER_CLUSTERS.pilote },
};

// The screens outside a cluster that show their page to a super administrator only (`isSuper` in Settings.svelte and KonciergeRights.svelte, else « not found »): the account `supa` of serve.sh.
const SUPER_ONLY = new Set(['reglages', 'droits']);

/** Every screen of the table without `lot`, at its address on the simulator (X1 for the screens of a cluster), then, for each other example, the first screen of each domain whose line 2 it changes. The page of the sign-in is `LOGIN_PATH`. */
export function screenPaths(): ScreenPath[] {
  const out: ScreenPath[] = [];
  const add = (id: string, path: string, x: Exemple | null, exemple = false) => {
    const e = ecrans.find((l) => l.id === id)!;
    const compte = SUPER_ONLY.has(id) ? 'supa' : (x?.compte ?? 'admin');
    // The same address on the same cluster for two accounts (X5 and X6) is two examples.
    if (out.some((o) => o.id === id && o.path === path && o.compte === compte)) return;
    out.push({ id, exemple, domaine: e.domaine, path, cluster: x?.cluster ?? null, compte, offre: x?.offre ?? null, conditionnelles: x?.conditionnelles ?? {} });
  };
  for (const e of ecrans) {
    if (e.lot || e.id === 'connexion') continue;
    if (!e.chemin.includes(':cluster')) {
      add(e.id, hrefOf(e, ''), null);
      continue;
    }
    const o = OBJECTS[e.id];
    // A line with a `si` is walked on the first example that offers it (X1 offers neither the registry, nor Connect).
    const x = o?.on ?? (e.si ? (EXEMPLES.find((y) => y.offre[e.si!]) as Exemple) : exemple('X1'));
    add(e.id, hrefOf(e, x.cluster, o?.params), x);
  }
  for (const x of EXEMPLES) {
    if (x.id === 'X1') continue;
    for (const d of Object.keys(x.conditionnelles) as Domaine[]) {
      const first = ecrans.find((e) => !e.lot && e.domaine === d && e.menu && !e.si && e.chemin.includes(':cluster'));
      if (first) add(first.id, hrefOf(first, x.cluster), x, true);
    }
  }
  return out;
}

/** Waits for line 1 (the header of the application, on every connected page): the bar of the domains is drawn after it. */
async function appReady(page: Page): Promise<void> {
  await page.locator('header.ln1 a.brand').waitFor({ state: 'visible' });
}

/** Opens a domain of the bar (nothing to do if it is the current one); fails if the bar has no such entry. */
export async function domain(page: Page, id: string): Promise<void> {
  await appReady(page);
  const d = page.getByTestId(`dom-${id}`);
  await d.waitFor({ state: 'visible' });
  if ((await d.getAttribute('aria-current')) !== 'true') await d.click();
}

/** Clicks the entry of a screen (its testid, `tab-alerts`): where it is, else through its domain, then through « Écran ▾ » if it stays hidden. */
export async function screen(page: Page, testid: string): Promise<void> {
  await appReady(page);
  const entry = page.getByTestId(testid);
  if (!(await entry.isVisible())) {
    const id = domainOfTestid.get(testid);
    if (id) await domain(page, id);
  }
  if (!(await entry.isVisible())) {
    const more = page.getByTestId('menu-band').locator('button[aria-haspopup]');
    if ((await more.count()) > 0) await more.first().click();
  }
  await entry.click();
}

/** « Que faire ? » of the column on the right, opened (it is folded where the column carries a detail, rule 20); waits for it to be there. */
export async function todo(page: Page): Promise<Locator> {
  const box = page.getByTestId('side-todo');
  await box.waitFor();
  // Where the column gives the advice first, its title is not a button: there is nothing to open.
  const head = box.locator('button.titre');
  if ((await head.count()) > 0 && (await head.getAttribute('aria-expanded')) !== 'true') await head.click();
  return box;
}

/** What a button of the column on the right opened is seen whole, without scrolling: inside the part that scrolls, and clear of its veils. */
export async function wholeInColumn(what: Locator): Promise<void> {
  await expect
    .poll(() =>
      what.evaluate((el) => {
        const column = el.closest('.fades');
        if (!column) return 'not in a column that scrolls';
        const box = column.getBoundingClientRect();
        const at = el.getBoundingClientRect();
        const veil = 24;
        const top = box.top + (column.hasAttribute('data-over') ? veil : 0);
        const bottom = box.bottom - (column.hasAttribute('data-under') ? veil : 0);
        // One pixel: the browser rounds the place of a box.
        return at.top >= top - 1 && at.bottom <= bottom + 1 ? 'whole' : `${Math.round(at.top)} to ${Math.round(at.bottom)}, seen from ${Math.round(top)} to ${Math.round(bottom)}`;
      }),
    )
    .toBe('whole');
}

/** The time band of the foot, unfolded if it is folded (aria-expanded false on its pill). */
export async function timeline(page: Page): Promise<Locator> {
  const band = page.getByTestId('time-band');
  await band.waitFor();
  const pill = band.locator('[aria-expanded="false"]').first();
  if ((await pill.count()) > 0) await pill.click();
  return band;
}

/** Opens a view of the view switch (its testid), in the page or in a part of it: nothing to do if it is already the pressed one. */
export async function view(scope: Page | Locator, id: string): Promise<void> {
  const button = scope.getByTestId(id);
  await button.waitFor();
  if ((await button.getAttribute('aria-pressed')) !== 'true') await button.click();
}

/** Shows a part of the security in one of its views: the part is a pane of line 2, then its own view; the quotas have one view and the table of their part is that view. */
export async function securityView(scope: Page | Locator, id: string): Promise<void> {
  if (id === 'table') {
    const quotas = scope.getByTestId('security-tab-quotas');
    await quotas.waitFor();
    if ((await quotas.getAttribute('aria-current')) === 'page') return;
    await view(scope, 'security-view-table');
    return;
  }
  await panel(scope, `security-tab-${id === 'flow' ? 'acls' : id === 'accounts' ? 'users' : 'quotas'}`);
  if (id !== 'quotas') await view(scope, `security-view-${id}`);
}

/** Opens a pane of line 2 (its testid), in the page or in a part of it: nothing to do if it already carries aria-current. */
export async function panel(scope: Page | Locator, id: string): Promise<void> {
  const tab = scope.getByTestId(id);
  await tab.waitFor();
  if ((await tab.getAttribute('aria-current')) !== 'page') await tab.click();
}

/**
 * The preferences of line 1: language, theme, time zone. Each control is used where it is, and through the menu of
 * the account when it is not visible: the same calls hold before and after these controls move into that menu.
 */
export function prefs(page: Page) {
  const account = page.locator('header.ln1 details.user > summary');
  const langButton = page.locator('header.ln1').getByRole('button', { name: /^(English|Français)$/ });
  const themeButton = page.locator('header.ln1').getByRole('button', { name: /^(Thème\s: |Theme: )/ });
  /** Opens the menu of the account if the control is not on line 1; says whether it opened it. */
  const reveal = async (control: Locator): Promise<boolean> => {
    await appReady(page);
    if (await control.isVisible()) return false;
    await account.click();
    await control.waitFor({ state: 'visible' });
    return true;
  };
  return {
    /**
     * Sets the language; clicks only if it is not already the one asked for (the button names the other language).
     * With `saved`, a click also waits for the profile of the account to have taken it (PUT /me/prefs).
     */
    async lang(l: 'en' | 'fr', opts: { saved?: boolean } = {}): Promise<void> {
      const opened = await reveal(langButton);
      const other = (await langButton.innerText()).trim();
      if (other === (l === 'en' ? 'English' : 'Français')) {
        const put = opts.saved ? page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT') : null;
        await langButton.click();
        await put;
        if (opened) await account.click();
      } else if (opened) await account.click();
    },
    /** One step of the theme (automatic, light, dark). */
    async theme(): Promise<void> {
      const opened = await reveal(themeButton);
      await themeButton.click();
      if (opened) await account.click();
    },
    /** Chooses a time zone (`local`, `utc`): clicks `zone-<id>`. */
    async zone(id: string): Promise<void> {
      const z = page.getByTestId(`zone-${id}`);
      await reveal(z);
      await z.click();
    },
    /** Makes the choice of the zone visible (`zone-pick`, `zone-<id>`), without choosing. */
    async openZone(): Promise<void> {
      await reveal(page.getByTestId('zone-pick'));
    },
  };
}

/** A name taken as it is written in a regular expression. */
const escapeRe = (s: string): string => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

/** The list `name` (« Groupes », « Topics »…): its link in the trail while it carries it, else in line 2, where it is the link or, closed behind « Écran ▾ », the button that says it; a count after the title is tolerated. */
export function listLevel(page: Page, name: string): Locator {
  return page
    .locator('nav.crumbs, [data-testid="menu-band"]')
    .getByRole('link', { name: new RegExp(`^${escapeRe(name)}(\\s*\\d+)?$`) })
    .or(page.getByTestId('menu-band').getByRole('button', { name: new RegExp(`^${escapeRe(name)}\\s*▾$`) }))
    .first();
}

/** Goes to the list `name` from line 2, opening « Écran ▾ » first when its entries are behind it. */
export async function goList(page: Page, name: string): Promise<void> {
  const link = page.getByTestId('menu-band').getByRole('link', { name: new RegExp(`^${escapeRe(name)}(\\s*\\d+)?$`) });
  if (!(await link.first().isVisible())) await page.getByTestId('menu-band').getByRole('button', { name: /▾$/ }).click();
  await link.first().click();
}

/**
 * Opens the menu of a detail (« Autres actions ▾ ») inside `scope` (the detail aimed at: where several details are on the page, the page
 * is not a scope): waits for its button, clicks it unless the menu is already open, and waits for the menu to be drawn. Fails when the
 * detail has no menu or when nothing opens.
 */
export async function openMenu(scope: Locator): Promise<void> {
  const more = scope.locator('[data-menu-more]:visible').first();
  const unfolded = scope.locator('[data-menu="here"]:visible, [data-menu="open"]:visible').first();
  // An unfolded menu (the panel of the flow) has no button: its entries are already in the detail.
  await more.or(unfolded).first().waitFor({ state: 'visible' });
  if (!(await more.isVisible())) return;
  if ((await more.getAttribute('aria-expanded')) !== 'true') await more.click();
  await expect(scope.locator('[role="menu"]:popover-open').first()).toBeVisible();
}

/** The buttons of a bar whose name is not in sight: the text of each, measured (a name taken out of sight has no width or lies outside its button or the window). */
export const unnamedButtons = (bar: Locator): Promise<(string | null)[]> =>
  bar.locator('.act').evaluateAll((els) =>
    els
      .filter((e) => e.getClientRects().length)
      .filter((e) => {
        const box = e.getBoundingClientRect();
        const texts = [...e.childNodes].filter((n) => n.textContent?.trim());
        return !texts.some((n) => {
          const range = document.createRange();
          range.selectNodeContents(n);
          const r = range.getBoundingClientRect();
          return r.width > 0 && r.left >= box.left - 1 && r.right <= box.right + 1 && box.right <= document.documentElement.clientWidth + 1;
        });
      })
      .map((e) => e.getAttribute('data-testid')),
  );

/** Ticks columns in the list of columns of a table: those it keeps folded are in the page, not seen. The choice stays in the browser. */
export async function showColumns(page: Page, testid: string, ...ids: string[]): Promise<void> {
  await page.getByTestId(`${testid}-columns`).click();
  for (const id of ids) {
    const box = page.getByTestId(`${testid}-column-${id}`);
    // A box that is ticked before anyone asked only says that its column fits for now: asked, the column stays when the words grow.
    if (await box.isChecked()) await box.uncheck();
    await box.check();
  }
  await page.keyboard.press('Escape');
}
