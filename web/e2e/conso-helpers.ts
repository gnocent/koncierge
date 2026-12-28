import { expect, type Page } from '@playwright/test';

// Addresses of the consumption domain, for the specs of the lot: one place to change when an address moves (v34, lot C).
// They give the v33 addresses for now; each step that changes an address changes the function with it.
const enc = encodeURIComponent;

function withQuery(path: string, query: Record<string, string | undefined>): string {
  const q = Object.entries(query)
    .filter(([, v]) => v !== undefined && v !== '')
    .map(([k, v]) => `${k}=${enc(v as string)}`)
    .join('&');
  return q ? `${path}?${q}` : path;
}

// The views of a group that the v34 merges into a pane: where each one goes (the table of the redirections of the lot).
const GROUP_VIEW_V34: Record<string, { view: string; sub?: string }> = {
  retention: { view: 'topics', sub: 'trajectory' },
  rebalances: { view: 'activity' },
  history: { view: 'topics', sub: 'trajectory' },
};

/** A group: `view` is a view of the page (`flow`, `topics`, `members`, `access`…) or one the v34 merges (`retention`, `rebalances`, `history`: given its v34 address), `extra` any other parameter. */
export const groupUrl = (cluster: string, group: string, view?: string, extra: Record<string, string> = {}) => {
  const to = view === undefined ? undefined : GROUP_VIEW_V34[view];
  return withQuery(`/c/${enc(cluster)}/g/${enc(group)}`, to ? { view: to.view, sub: to.sub, ...extra } : { view, ...extra });
};

/** A group read on one topic (the crossing). */
export const crossingUrl = (cluster: string, group: string, topic: string, view?: string, extra: Record<string, string> = {}) =>
  withQuery(`/c/${enc(cluster)}/g/${enc(group)}/t/${enc(topic)}`, { ...(view ? CROSSING_VIEW_V34[view] : {}), ...extra });

/** The list of the Connect clusters, or one connector opened beside it. */
export const connectUrl = (cluster: string, connect?: string, connector?: string, extra: Record<string, string> = {}) =>
  withQuery(`/c/${enc(cluster)}/connect`, { connect, connector, ...extra });

/** The sheet of a connector: its own page; `view` is a pane (`history`, the opening one, has none in the address; `summary`, `flow`, `config`). */
export const connectorUrl = (cluster: string, connect: string, connector: string, view?: string, extra: Record<string, string> = {}) =>
  withQuery(`/c/${enc(cluster)}/connect/${enc(connect)}/${enc(connector)}`, { view: view === 'history' ? undefined : view, ...extra });

/** A Streams application: `view` is a pane (`activity`, the opening one, has none in the address; `summary`, `members`). */
export const streamUrl = (cluster: string, app: string, view?: string, extra: Record<string, string> = {}) =>
  withQuery(`/c/${enc(cluster)}/streams/${enc(app)}`, { view: view === 'activity' ? undefined : view, ...extra });

/** Opens the drawer of the filters of the screen, if it has one and it is not open. */
export async function openFilters(page: Page): Promise<void> {
  const open = page.getByTestId('filter-drawer-open');
  if ((await open.count()) > 0 && !(await page.getByTestId('filter-drawer').isVisible())) await open.click();
}

/** Shows a view of the page of a group by its tab: the tab of the pane, then, for a merged view, its sub-view. */
export async function groupTab(page: Page, vue: string): Promise<void> {
  // The tabs are drawn together: once `topics` is there, the others are or are not.
  await page.getByTestId('group-view-topics').first().waitFor({ state: 'visible' });
  const to = GROUP_VIEW_V34[vue] ?? { view: vue };
  await page.getByTestId(`group-view-${to.view}`).click();
  if (!to.sub) return;
  await page.getByTestId(`group-sub-${to.sub}`).click();
}

/** The address shows the view of a group at its v34 address (`view=` of the pane, and `sub=` for a merged view); `group` also checks the page is the group's. */
export async function expectGroupView(page: Page, vue: string, group?: string): Promise<void> {
  const to = GROUP_VIEW_V34[vue] ?? { view: vue };
  await expect(page).toHaveURL((u) => {
    if (group && !u.pathname.endsWith(`/g/${enc(group)}`)) return false;
    return u.searchParams.get('view') === to.view && (to.sub === undefined || u.searchParams.get('sub') === to.sub);
  });
}

/** The page is the sheet of a connector at the address `connectorUrl` gives (`view` and `extra` too); `exact` also refuses any other parameter. */
export async function expectConnectorUrl(page: Page, cluster: string, connect: string, connector: string, view?: string, extra: Record<string, string> = {}, exact = false): Promise<void> {
  const want = new URL(connectorUrl(cluster, connect, connector, view, extra), 'http://x');
  await expect(page).toHaveURL((u) => {
    if (u.pathname !== want.pathname) return false;
    for (const [k, v] of want.searchParams) if (u.searchParams.get(k) !== v) return false;
    return !exact || [...u.searchParams.keys()].every((k) => want.searchParams.has(k));
  });
}

/** What the `href` of a link to the sheet of a connector starts with (to be given to `toHaveAttribute('href', …)`). */
export const connectorHref = (cluster: string, connect: string, connector: string): RegExp =>
  new RegExp(connectorUrl(cluster, connect, connector).replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));

/** Shows a pane of the sheet of a connector (`summary`, `flow`, `config`, `history`) by its tab; the panel of v33 still has its two views (`now`, `history`) until it goes. */
export async function connectorPane(page: Page, pane: 'summary' | 'flow' | 'config' | 'history'): Promise<void> {
  const tab = page.getByTestId(`connector-tab-${pane}`);
  const old = page.getByTestId(pane === 'history' ? 'connector-view-history' : 'connector-view-now');
  await expect(tab.or(old)).toBeVisible();
  await ((await tab.count()) > 0 ? tab : old).click();
}

// The places of the crossing in the page of the group (v34): each v33 view of the crossing goes to a pane and, but for the opening one, a sub-view.
// `tiles` is the opening view of the pane Retard with a topic open (the v33 `partitions` is then the sub-view « Tableau »). Written for the switch
// of the product (C3b.17).
const CROSSING_VIEW_V34: Record<string, { view: string; sub?: string }> = {
  tiles: { view: 'topics' },
  partitions: { view: 'topics', sub: 'messages' },
  flow: { view: 'topics', sub: 'flow' },
  timeline: { view: 'topics', sub: 'time' },
  retention: { view: 'topics', sub: 'retention' },
  history: { view: 'topics', sub: 'curves' },
  heatmap: { view: 'topics', sub: 'heatmap' },
  rebalances: { view: 'activity' },
  members: { view: 'members' },
  access: { view: 'access' },
};

/** Shows a view of a crossing by its tab: `crossing-view-<vue>` while the page has it, otherwise the pane of the group, then its sub-view (`group-sub-*`). */
export async function crossingTab(page: Page, vue: string): Promise<void> {
  await page.getByTestId('group-view-topics').first().waitFor({ state: 'visible' });
  const to = CROSSING_VIEW_V34[vue];
  if (!to) throw new Error(`crossingTab: unknown view ${vue}`);
  // The pane of the group, then its sub-view; with a topic open the block reads under them. Clicks only: each place is proved reachable by the tabs.
  const tab = page.getByTestId(`group-view-${to.view}`);
  if (!to.sub || (await tab.getAttribute('aria-current')) !== 'page') await tab.click();
  if (vue === 'flow') {
    // The switch of the block (tiles / flow) is drawn on its tiles and its flow only.
    const sw = page.getByTestId('crossing-sub-flow');
    if (!(await sw.isVisible())) await page.getByTestId('group-sub-treemap').click();
    await sw.click();
    return;
  }
  if (vue === 'tiles') {
    await page.getByTestId('group-sub-treemap').click();
    return;
  }
  if (to.sub) await page.getByTestId(`group-sub-${to.sub}`).click();
}

/** The view of a crossing is the shown one: its tab pressed (page of the crossing), or the address at its v34 place (page of the group). */
export async function expectCrossingView(page: Page, vue: string, opts?: { timeout?: number }): Promise<void> {
  await page.getByTestId('group-view-topics').first().waitFor({ state: 'visible' });
  const to = CROSSING_VIEW_V34[vue];
  if (!to) throw new Error(`expectCrossingView: unknown view ${vue}`);
  // The opening view of the pane Retard is the absence of view: the address of a block read as it opens carries none, and its sub-view `treemap` is the same place.
  const opening = to.view === 'topics' && !to.sub;
  await expect(page).toHaveURL((u) => (u.searchParams.get('view') === to.view || (opening && !u.searchParams.has('view'))) && (u.searchParams.get('sub') ?? null) === ((opening ? (u.searchParams.get('sub') === 'treemap' ? 'treemap' : null) : to.sub) ?? null), opts);
}

/** Makes the real answer of a group read a second topic (its positions and topics copied under another name): Retard › Par topic shows its map only from two topics. */
export async function readsTwoTopics(page: Page, cluster: string, group: string): Promise<void> {
  await page.route(new RegExp(`/clusters/${cluster}/groups/${group}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const copy = (x: { topic: string }) => ({ ...x, topic: `${x.topic}-second` });
    body.positions = [...(body.positions ?? []), ...(body.positions ?? []).map(copy)];
    body.topics = [...(body.topics ?? []), ...(body.topics ?? []).map(copy)];
    await route.fulfill({ response: res, json: body });
  });
}

/** Opens the choice of what to delete on a group: its deletions are not in the page before. */
export async function openRemoval(page: Page): Promise<void> {
  await page.getByTestId('group-action-remove').click();
  await expect(page.getByTestId('group-action-remove')).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('menu')).toBeVisible();
}
